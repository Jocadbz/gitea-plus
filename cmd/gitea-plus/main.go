package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"gitea-plus/internal/config"
	"gitea-plus/internal/frontend"
	"gitea-plus/internal/generator"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "gitea-plus:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "help" {
		fmt.Println("Usage: gitea-plus <generate|install|version> [--config PATH]")
		return nil
	}
	if args[0] == "version" {
		fmt.Println("gitea-plus 0.2.0-dev")
		return nil
	}
	if args[0] != "generate" && args[0] != "install" {
		return fmt.Errorf("unknown command %q", args[0])
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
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
	cfg, err := config.Load(*path)
	if err != nil {
		return err
	}
	if args[0] == "install" {
		if err := frontend.Install(cfg.Gitea.CustomDir); err != nil {
			return err
		}
		fmt.Println("Frontend assets and Gitea template hook installed.")
		return nil
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := generator.Run(ctx, cfg); err != nil {
		return err
	}
	fmt.Println("Public statistics generated.")
	if err := frontend.HookInstalled(cfg.Gitea.CustomDir); err != nil {
		fmt.Fprintln(os.Stderr, "WARNING:", err)
		fmt.Fprintln(os.Stderr, "WARNING: Gitea must be restarted once after the install command for the profile hook to load.")
	}
	return nil
}
