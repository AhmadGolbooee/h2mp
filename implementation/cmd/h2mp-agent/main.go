package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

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
		case "serve", "version":
			sub = args[0]
			rest = args[1:]
		}
	}
	switch sub {
	case "version":
		_, _ = fmt.Fprintln(stdout, agent.Version)
		return 0
	default:
		return runServe(rest, stdout, stderr)
	}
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
