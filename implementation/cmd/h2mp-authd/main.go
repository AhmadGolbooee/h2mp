package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"os/user"
	"strconv"
	"strings"
	"syscall"

	"h2mp.local/h2mp/internal/authd"
	"h2mp.local/h2mp/internal/logging"
)

func main() {
	os.Exit(Main(os.Args[1:], os.Stdout, os.Stderr))
}

// Main executes the h2mp-authd command line.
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
		_, _ = fmt.Fprintln(stdout, authd.Version)
		return 0
	default:
		return runServe(rest, stdout, stderr)
	}
}

func runServe(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", authd.DefaultConfigPath, "strict JSON authd configuration file")
	allowedUser := fs.String("control-allowed-user", "", "OS user allowed to push state on the authd control socket")
	allowedUID := fs.String("control-allowed-uid", "", "numeric OS UID allowed to push state on the authd control socket")
	logLevel := fs.String("log-level", "", "optional log level override: debug, info, warn, error")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintln(stderr, "error: unexpected positional arguments")
		return 2
	}
	cfg, err := authd.LoadConfig(*configPath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	var uid *uint32
	uidRaw := strings.TrimSpace(*allowedUID)
	if userValue := strings.TrimSpace(*allowedUser); userValue != "" {
		if uidRaw != "" {
			_, _ = fmt.Fprintln(stderr, "error: specify either control-allowed-user or control-allowed-uid, not both")
			return 2
		}
		account, err := user.Lookup(userValue)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "error: lookup control allowed user: %v\n", err)
			return 2
		}
		uidRaw = account.Uid
	}
	if uidRaw != "" {
		parsed, err := strconv.ParseUint(uidRaw, 10, 32)
		if err != nil {
			_, _ = fmt.Fprintln(stderr, "error: control-allowed-uid must be a non-negative integer")
			return 2
		}
		v := uint32(parsed)
		uid = &v
	}
	level := cfg.LogLevel
	if *logLevel != "" {
		level = *logLevel
	}
	logger, err := logging.New(stderr, logging.Options{Level: level, Service: "h2mp-authd", Version: authd.Version})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	daemon, err := authd.New(cfg, authd.Options{Logger: logger, ControlAllowedUID: uid})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := daemon.Run(ctx); err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	_ = stdout
	return 0
}
