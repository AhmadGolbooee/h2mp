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

type stringListFlag []string

func (f *stringListFlag) String() string { return strings.Join(*f, ",") }
func (f *stringListFlag) Set(value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return fmt.Errorf("value must not be empty")
	}
	*f = append(*f, value)
	return nil
}

func runServe(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", authd.DefaultConfigPath, "strict JSON authd configuration file")
	var allowedUsers stringListFlag
	fs.Var(&allowedUsers, "control-allowed-user", "OS user allowed to push state on the authd control socket (repeatable)")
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
	var uids []uint32
	uidRaw := strings.TrimSpace(*allowedUID)
	if len(allowedUsers) > 0 {
		if uidRaw != "" {
			_, _ = fmt.Fprintln(stderr, "error: specify either control-allowed-user or control-allowed-uid, not both")
			return 2
		}
		seen := map[uint32]struct{}{}
		for _, userValue := range allowedUsers {
			account, err := user.Lookup(strings.TrimSpace(userValue))
			if err != nil {
				_, _ = fmt.Fprintf(stderr, "error: lookup control allowed user: %v\n", err)
				return 2
			}
			parsed, err := strconv.ParseUint(account.Uid, 10, 32)
			if err != nil {
				_, _ = fmt.Fprintln(stderr, "error: control allowed user has invalid UID")
				return 2
			}
			v := uint32(parsed)
			if _, ok := seen[v]; !ok {
				seen[v] = struct{}{}
				uids = append(uids, v)
			}
		}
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
	daemon, err := authd.New(cfg, authd.Options{Logger: logger, ControlAllowedUID: uid, ControlAllowedUIDs: uids})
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
