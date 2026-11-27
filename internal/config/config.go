package config

import (
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

type Config struct {
	Server struct {
		Listen       string `toml:"listen"`
		PublicOrigin string `toml:"public_origin"`
		BasePath     string `toml:"base_path"`
	} `toml:"server"`
	Gitea struct {
		BaseURL string `toml:"base_url"`
	} `toml:"gitea"`
	OAuth struct {
		ClientID         string `toml:"client_id"`
		ClientSecretFile string `toml:"client_secret_file"`
		SessionKeyFile   string `toml:"session_key_file"`
	} `toml:"oauth"`
	Invites struct {
		Enabled                     bool   `toml:"enabled"`
		AdminTokenFile              string `toml:"admin_token_file"`
		RegistrationPolicyConfirmed bool   `toml:"registration_policy_confirmed"`
	} `toml:"invites"`
	Storage struct {
		Database string `toml:"database"`
	} `toml:"storage"`
	Landing struct {
		Title   string `toml:"title"`
		Intro   string `toml:"intro"`
		Website string `toml:"website"`
	} `toml:"landing"`
	Stats struct {
		MaxRepositories int `toml:"max_repositories"`
		MaxPagesPerRepo int `toml:"max_pages_per_repo"`
		TimeoutSeconds  int `toml:"timeout_seconds"`
	} `toml:"stats"`
}

func Load(path string) (Config, error) {
	var c Config
	md, err := toml.DecodeFile(path, &c)
	if err != nil {
		return c, fmt.Errorf("read config: %w", err)
	}
	if keys := md.Undecoded(); len(keys) != 0 {
		return c, fmt.Errorf("unknown configuration keys: %v", keys)
	}
	if err := c.Validate(); err != nil {
		return c, err
	}
	return c, nil
}

func (c Config) Validate() error {
	host, _, err := net.SplitHostPort(c.Server.Listen)
	if err != nil || net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback() {
		return fmt.Errorf("server.listen must be a loopback IP and port")
	}
	u, err := url.Parse(c.Server.PublicOrigin)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("server.public_origin must be an HTTPS origin")
	}
	if c.Server.BasePath != "/-/plus" {
		return fmt.Errorf("only server.base_path /-/plus is currently supported")
	}
	u, err = url.Parse(c.Gitea.BaseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.Trim(u.Path, "/") != "" {
		return fmt.Errorf("gitea.base_url must be an HTTP(S) origin without a path")
	}
	if c.Invites.Enabled {
		ip := net.ParseIP(u.Hostname())
		if ip == nil || !ip.IsLoopback() || !c.Invites.RegistrationPolicyConfirmed || c.Invites.AdminTokenFile == "" || c.OAuth.ClientID == "" {
			return fmt.Errorf("invitations require loopback Gitea, OAuth, an admin token file and confirmed registration policy")
		}
	}
	if c.Storage.Database == "" || c.Storage.Database == ":memory:" {
		return fmt.Errorf("storage.database must be a persistent database path")
	}
	if c.OAuth.ClientID != "" || c.OAuth.ClientSecretFile != "" || c.OAuth.SessionKeyFile != "" {
		if c.OAuth.ClientID == "" || c.OAuth.ClientSecretFile == "" || c.OAuth.SessionKeyFile == "" {
			return fmt.Errorf("oauth requires client_id, client_secret_file and session_key_file")
		}
	}
	if c.Landing.Website != "" {
		u, err := url.Parse(c.Landing.Website)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
			return fmt.Errorf("landing.website must be an HTTPS URL")
		}
	}
	if c.Stats.MaxRepositories < 0 || c.Stats.MaxRepositories > 100 ||
		c.Stats.MaxPagesPerRepo < 0 || c.Stats.MaxPagesPerRepo > 100 ||
		c.Stats.TimeoutSeconds < 0 || c.Stats.TimeoutSeconds > 120 {
		return fmt.Errorf("stats limits exceed allowed bounds")
	}
	return nil
}

// HTTPTimeout bounds upstream compatibility checks.
const HTTPTimeout = 10 * time.Second
