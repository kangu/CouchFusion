//go:build linux || darwin

// Command couchfusion-server runs the managed Go control plane. It is built
// separately from the desktop CLI, with no embedded local setup routes.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"syscall"

	"github.com/nuxt-apps/couchfusion/internal/managed"
	"github.com/nuxt-apps/couchfusion/internal/managed/config"
	"github.com/nuxt-apps/couchfusion/internal/managed/state"
)

// Set by server/release-go.sh so an operator can distinguish the candidate.
var version = "go-dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() > 0 {
			os.Exit(exit.ExitCode())
		}
		fmt.Fprintln(os.Stderr, "couchfusion-server:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, out io.Writer) error {
	usage := errors.New("usage: couchfusion-server {serve|login-url|doctor} --config PATH | agent-runner --app SITE")
	if len(args) == 1 {
		switch args[0] {
		case "--version", "-V":
			_, err := fmt.Fprintln(out, "couchfusion-server", version)
			return err
		case "--help", "-h":
			_, err := fmt.Fprintln(out, usage)
			return err
		}
	}
	if len(args) > 0 && args[0] == "agent-runner" {
		f := flag.NewFlagSet(args[0], flag.ContinueOnError)
		f.SetOutput(io.Discard)
		app := f.String("app", "", "site id")
		spec := f.String("spec-dir", "/run/couchfusion/agent", "agent run specs")
		workspace := f.String("workspace", "/srv/couchfusion/workspace", "workspace root")
		codex := f.String("codex", "/opt/couchfusion/toolchain/bin/codex", "Codex executable")
		if f.Parse(args[1:]) != nil || f.NArg() != 0 || *app == "" {
			return usage
		}
		return managed.RunAgent(ctx, *app, *spec, *workspace, *codex, out)
	}
	if len(args) == 0 || (args[0] != "serve" && args[0] != "login-url" && args[0] != "doctor") {
		return usage
	}
	f := flag.NewFlagSet(args[0], flag.ContinueOnError)
	f.SetOutput(io.Discard)
	// While both implementations ship, don't accidentally point a candidate at
	// /etc/couchfusion/server.toml just by running it without arguments.
	file := f.String("config", "", "operator configuration")
	if f.Parse(args[1:]) != nil || *file == "" || f.NArg() != 0 {
		return usage
	}
	cfg, err := config.Load(*file)
	if err != nil {
		return err
	}
	if args[0] == "doctor" {
		fmt.Fprintln(out, "ok   config", *file)
		return managed.Doctor(ctx, cfg, out)
	}
	db, err := state.Open(cfg.Server.StateDir)
	if err != nil {
		return err
	}
	defer db.Close()
	if args[0] == "login-url" {
		if !cfg.Server.TCPListeners {
			return errors.New("tunnel listener disabled")
		}
		token, err := db.IssueLogin(ctx)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(out, "http://localhost:%d/auth/exchange?token=%s\n", cfg.Server.ControlPort, token)
		return err
	}
	return managed.Serve(ctx, cfg, db)
}
