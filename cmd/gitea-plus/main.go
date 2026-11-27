package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"gitea-plus/internal/config"
	"gitea-plus/internal/gitea"
	"gitea-plus/internal/invites"
	"gitea-plus/internal/store"
	"gitea-plus/internal/web"
)

const version = "0.1.0-dev"

func main() {
	if err := run(os.Args[1:]); err != nil {
		slog.Error("command failed", "error", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		fmt.Println("Usage: gitea-plus <serve|migrate|doctor|version> [--config PATH]")
		return nil
	}
	if args[0] == "version" {
		fmt.Println(version)
		return nil
	}
	command := args[0]
	if command != "serve" && command != "migrate" && command != "doctor" {
		return fmt.Errorf("unknown command %q", command)
	}
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	path := flags.String("config", "/etc/gitea-plus/config.toml", "configuration file")
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	c, err := config.Load(*path)
	if err != nil {
		return err
	}
	if command == "doctor" {
		return doctor(c)
	}
	db, err := store.Open(c.Storage.Database)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer db.Close()
	if err := store.Migrate(context.Background(), db); err != nil {
		return fmt.Errorf("migrate database: %w", err)
	}
	if command == "migrate" {
		fmt.Println("Migrations applied.")
		return nil
	}
	if _, err := (invites.Store{DB: db}).RecoverInterrupted(context.Background()); err != nil {
		return fmt.Errorf("recover interrupted invitations: %w", err)
	}
	upstream, err := gitea.NewPublicClient(c.Gitea.BaseURL)
	if err != nil {
		return err
	}
	landing := web.Landing{Title: c.Landing.Title, Intro: c.Landing.Intro, Website: c.Landing.Website, InvitesEnabled: c.Invites.Enabled}
	handler := web.HandlerWithLanding(db, upstream, landing)
	if c.OAuth.ClientID != "" {
		secret, err := os.ReadFile(c.OAuth.ClientSecretFile)
		if err != nil {
			return errors.New("cannot read OAuth client secret file")
		}
		key, err := os.ReadFile(c.OAuth.SessionKeyFile)
		if err != nil || len(key) != 32 || len(strings.TrimSpace(string(secret))) == 0 {
			return errors.New("invalid OAuth secret or session key file")
		}
		provisioningToken := ""
		if c.Invites.Enabled {
			token, err := os.ReadFile(c.Invites.AdminTokenFile)
			if err != nil || strings.TrimSpace(string(token)) == "" {
				return errors.New("invalid provisioning token file")
			}
			provisioningToken = strings.TrimSpace(string(token))
		}
		handler, err = web.HandlerWithOAuth(db, upstream, web.OAuthConfig{
			PublicOrigin: strings.TrimSuffix(c.Server.PublicOrigin, "/"),
			Upstream:     strings.TrimSuffix(c.Gitea.BaseURL, "/"),
			ClientID:     c.OAuth.ClientID, ClientSecret: strings.TrimSpace(string(secret)), Key: key,
			ProvisioningToken: provisioningToken,
		}, landing)
		if err != nil {
			return err
		}
	}
	srv := &http.Server{
		Addr: c.Server.Listen, Handler: handler,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second,
		WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second,
		MaxHeaderBytes: 1 << 20,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := store.Cleanup(ctx, db, time.Now()); err != nil {
		return fmt.Errorf("clean expired data: %w", err)
	}
	go func() {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				if err := store.Cleanup(ctx, db, now); err != nil && ctx.Err() == nil {
					slog.Error("cleanup failed")
				}
			}
		}
	}()
	done := make(chan error, 1)
	go func() { done <- srv.ListenAndServe() }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdown); err != nil {
			return err
		}
		err := <-done
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

func doctor(c config.Config) error {
	client := &http.Client{
		Timeout:       config.HTTPTimeout,
		Transport:     &http.Transport{Proxy: nil, DialContext: (&net.Dialer{Timeout: config.HTTPTimeout}).DialContext},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Get(c.Gitea.BaseURL + "/api/v1/version")
	if err != nil {
		return errors.New("Gitea version endpoint unavailable; live compatibility unverified")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errors.New("Gitea version endpoint returned a non-success status; live compatibility unverified")
	}
	var v struct {
		Version string `json:"version"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&v); err != nil || v.Version == "" {
		return errors.New("Gitea version response invalid; live compatibility unverified")
	}
	fmt.Printf("Gitea reports version: %s\n", v.Version)
	fmt.Println("WARNING: API, templates, OAuth, ingress and registration compatibility are not yet checked.")
	return nil
}
