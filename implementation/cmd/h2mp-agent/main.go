package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"h2mp.local/h2mp/internal/agent"
	"h2mp.local/h2mp/internal/logging"
)

func main() {
	os.Exit(Main(os.Args[1:], os.Stdout, os.Stderr))
}

// Main executes the h2mp-agent command line.
func Main(args []string, stdout, stderr io.Writer) int {
	sub := "serve"
	rest := args
	if len(args) > 0 {
		switch args[0] {
		case "serve", "version", "rotate":
			sub = args[0]
			rest = args[1:]
		}
	}
	switch sub {
	case "version":
		_, _ = fmt.Fprintln(stdout, agent.Version)
		return 0
	case "rotate":
		return runRotate(rest, stdout, stderr)
	default:
		return runServe(rest, stdout, stderr)
	}
}

func runRotate(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("rotate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", agent.DefaultConfigPath, "strict JSON Agent configuration file")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintln(stderr, "error: unexpected positional arguments")
		return 2
	}
	cfg, err := agent.LoadConfig(*configPath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := agent.RotateRemoteCredential(ctx, cfg); err != nil {
		_, _ = fmt.Fprintf(stderr, "error: credential rotation failed: %v\n", err)
		return 1
	}
	_, _ = fmt.Fprintln(stdout, "Agent certificate rotated; old certificate remains valid only for the configured overlap window.")
	return 0
}

func runServe(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", agent.DefaultConfigPath, "strict JSON Agent configuration file")
	logLevel := fs.String("log-level", "", "optional log level override: debug, info, warn, error")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintln(stderr, "error: unexpected positional arguments")
		return 2
	}
	cfg, err := agent.LoadConfig(*configPath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	level := cfg.LogLevel
	if *logLevel != "" {
		level = *logLevel
	}
	logger, err := logging.New(stderr, logging.Options{Level: level, Service: "h2mp-agent", Version: agent.Version})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	if cfg.IsRemote() {
		if _, statErr := os.Stat(cfg.TLSCertFile); statErr != nil {
			if cfg.EnrollmentTokenFile == "" {
				_, _ = fmt.Fprintln(stderr, "error: remote Agent certificate is missing and no enrollment_token_file is configured")
				return 1
			}
			enrollCtx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			enrollment, enrollErr := agent.EnrollRemote(enrollCtx, cfg)
			cancel()
			if enrollErr != nil {
				_, _ = fmt.Fprintf(stderr, "error: remote enrollment failed: %v\n", enrollErr)
				return 1
			}
			logger.Info("agent_enrolled", "agent_id", enrollment.AgentID, "server_id", enrollment.ServerID, "control_plane_url", cfg.ControlPlaneURL)
		}
	}
	runtime, err := agent.NewRuntime(agent.Options{Config: cfg, Logger: logger})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := runtime.Run(ctx); err != nil {
		logger.Error("agent_exited_with_error", "reason", "runtime_failed")
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	_ = stdout
	return 0
}
