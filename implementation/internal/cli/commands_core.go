package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/server"
)

func newFlagSet(ctx *commandContext, name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(ctx.stderr)
	return fs
}

func ensureNoArgs(fs *flag.FlagSet, name string) error {
	if fs.NArg() != 0 {
		return usageErr("unexpected positional arguments for %s", name)
	}
	return nil
}

func parseFlags(fs *flag.FlagSet, args []string) error {
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return &cliError{exit: 0}
		}
		return usageErr("%v", err)
	}
	return nil
}

func splitCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func (c *commandContext) confirm(prompt string) error {
	if c.globals.yes {
		return nil
	}
	if !isTTY(os.Stdin) {
		return usageErr("%s requires confirmation: pass --yes in non-interactive mode", prompt)
	}
	_, _ = fmt.Fprintf(c.stderr, "%s [y/N]: ", prompt)
	line, err := readLine(os.Stdin)
	if err != nil {
		return err
	}
	answer := strings.ToLower(strings.TrimSpace(line))
	if answer != "y" && answer != "yes" {
		return usageErr("operation aborted")
	}
	return nil
}

func (c *commandContext) client() (*apiClient, error) {
	rc, err := resolveContext(c.globals)
	if err != nil {
		return nil, err
	}
	return newAPIClient(rc, false)
}

func (c *commandContext) output(resp *apiResponse) error {
	return writeAPIOutput(c.stdout, c.globals.output, resp)
}

func (c *commandContext) outputValue(value any) error {
	return writeObjectOutput(c.stdout, c.globals.output, value)
}

func queryValues() url.Values { return url.Values{} }

func setNonEmpty(q url.Values, key, value string) {
	if strings.TrimSpace(value) != "" {
		q.Set(key, strings.TrimSpace(value))
	}
}

func loadConfigFile(path string) (map[string]any, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, usageErr("--file is required")
	}
	var raw []byte
	var err error
	if path == "-" {
		raw, err = io.ReadAll(io.LimitReader(os.Stdin, 2<<20))
	} else {
		raw, err = os.ReadFile(path)
	}
	if err != nil {
		return nil, usageErr("read config file: %v", err)
	}
	var doc any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, usageErr("parse config file: %v", err)
	}
	normalized, err := json.Marshal(doc)
	if err != nil {
		return nil, usageErr("config file is not representable as JSON")
	}
	var obj map[string]any
	if err := json.Unmarshal(normalized, &obj); err != nil || obj == nil {
		return nil, usageErr("config file must be a mapping/object")
	}
	return obj, nil
}

// --- init ---

func runInit(ctx *commandContext, args []string) error {
	fs := newFlagSet(ctx, "init")
	dbPath := fs.String("db", "", "SQLite database path")
	masterKey := fs.String("master-key", crypto.DefaultMasterKeyPath, "master key file path (must already exist)")
	tenantSlug := fs.String("tenant-slug", "default", "default tenant slug")
	tenantName := fs.String("tenant-name", "", "tenant display name")
	username := fs.String("username", "owner", "initial Owner username")
	displayName := fs.String("display-name", "", "initial Owner display name")
	email := fs.String("email", "", "initial Owner email")
	instanceName := fs.String("instance-name", "", "installation display name")
	secretFD := fs.Int("secret-fd", 0, "write the one-time password to this file descriptor")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if err := ensureNoArgs(fs, "init"); err != nil {
		return err
	}
	if *secretFD < 0 {
		return usageErr("--secret-fd must be a non-negative descriptor")
	}
	ctx.secretFD = *secretFD
	if *secretFD == 0 && (!isTTY(os.Stdin) || !isTTY(os.Stdout)) {
		return usageErr("init is local-only and requires an interactive TTY, or --secret-fd <fd> for one-time password delivery")
	}
	if *secretFD == 0 {
		if err := ctx.confirm("Initialize the local H2MP installation now?"); err != nil {
			return err
		}
	}
	timeoutCtx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	result, err := server.Bootstrap(timeoutCtx, server.BootstrapConfig{
		DBPath: *dbPath, MasterKeyPath: *masterKey, TenantSlug: *tenantSlug, TenantName: *tenantName,
		AdminUsername: *username, AdminDisplayName: *displayName, AdminEmail: *email, InstanceName: *instanceName,
	})
	if err != nil {
		return &cliError{message: fmt.Sprintf("bootstrap failed: %v", err), exit: 1}
	}
	if err := ctx.deliverStandaloneSecret(result.OneTimePassword); err != nil {
		return err
	}
	return ctx.outputValue(map[string]any{
		"installation_id": string(result.InstallationID),
		"tenant_id":       string(result.TenantID),
		"tenant_slug":     result.TenantSlug,
		"admin_username":  result.AdminUsername,
		"expires_at":      result.ExpiresAt.UTC().Format(time.RFC3339),
		"secret_shown":    true,
	})
}

// --- status/doctor ---

func runStatus(ctx *commandContext, args []string) error {
	fs := newFlagSet(ctx, "status")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if err := ensureNoArgs(fs, "status"); err != nil {
		return err
	}
	client, err := ctx.client()
	if err != nil {
		return err
	}
	resp, err := client.request(http.MethodGet, "/api/v1/system/health", nil, nil, nil)
	if err != nil {
		return err
	}
	return ctx.output(resp)
}

type doctorCheck struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

func runDoctor(ctx *commandContext, args []string) error {
	fs := newFlagSet(ctx, "doctor")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if err := ensureNoArgs(fs, "doctor"); err != nil {
		return err
	}
	checks := []doctorCheck{}
	rc, err := resolveContext(ctx.globals)
	if err != nil {
		checks = append(checks, doctorCheck{Name: "context", OK: false, Detail: err.Error()})
		_ = ctx.outputValue(map[string]any{"ok": false, "checks": checks})
		return &cliError{message: "doctor checks failed", exit: 1}
	}
	checks = append(checks, doctorCheck{Name: "context", OK: true, Detail: "context " + rc.name + " loaded"})
	base, err := validateBaseURL(rc.entry.URL)
	if err != nil {
		checks = append(checks, doctorCheck{Name: "url", OK: false, Detail: err.Error()})
	} else {
		checks = append(checks, doctorCheck{Name: "url", OK: true, Detail: base.Scheme + "://" + base.Host + " (TLS verification enabled)"})
	}
	client, clientErr := newAPIClient(rc, false)
	if clientErr != nil {
		checks = append(checks, doctorCheck{Name: "authentication", OK: false, Detail: clientErr.Error()})
	} else {
		method := "session"
		if client.token != "" {
			method = "bearer-api-key"
		}
		checks = append(checks, doctorCheck{Name: "authentication", OK: true, Detail: method + " configured (redacted)"})
		resp, reqErr := client.request(http.MethodGet, "/api/v1/system/health", nil, nil, nil)
		if reqErr != nil {
			checks = append(checks, doctorCheck{Name: "system_health", OK: false, Detail: reqErr.Error()})
		} else {
			checks = append(checks, doctorCheck{Name: "system_health", OK: resp.status == http.StatusOK, Detail: fmt.Sprintf("HTTP %d", resp.status)})
		}
		if resp, reqErr := client.request(http.MethodGet, "/api/v1/servers", nil, nil, nil); reqErr != nil {
			detail := reqErr.Error()
			ok := false
			checks = append(checks, doctorCheck{Name: "local_server", OK: ok, Detail: detail})
		} else {
			checks = append(checks, doctorCheck{Name: "local_server", OK: resp.status == http.StatusOK, Detail: fmt.Sprintf("HTTP %d", resp.status)})
		}
	}
	allOK := true
	for _, check := range checks {
		if !check.OK {
			allOK = false
		}
	}
	_ = ctx.outputValue(map[string]any{"ok": allOK, "checks": checks})
	if clientErr != nil || !allOK {
		return &cliError{message: "doctor checks failed", exit: 1}
	}
	return nil
}

// --- auth ---

func runAuth(ctx *commandContext, args []string) error {
	if len(args) == 0 {
		return usageErr("auth requires a subcommand: login, logout, me, change-password, step-up")
	}
	action := args[0]
	switch action {
	case "login":
		return runAuthLogin(ctx, args[1:])
	case "logout":
		return runAuthLogout(ctx, args[1:])
	case "me":
		return runAuthMe(ctx, args[1:])
	case "change-password":
		return runAuthChangePassword(ctx, args[1:])
	case "step-up":
		return runAuthStepUp(ctx, args[1:])
	case "help", "-h", "--help":
		_, _ = fmt.Fprintln(ctx.stdout, "Usage: h2mp auth login|logout|me|change-password|step-up [options]")
		return nil
	default:
		return usageErr("unknown auth subcommand %q", action)
	}
}

func runAuthLogin(ctx *commandContext, args []string) error {
	fs := newFlagSet(ctx, "auth login")
	rawURL := fs.String("url", "", "control plane base URL (https, or http for loopback only)")
	username := fs.String("username", "", "administrator username")
	tenantSlug := fs.String("tenant-slug", "", "tenant slug (default: default)")
	passwordEnv := fs.String("password-env", "", "environment variable containing password")
	passwordFD := fs.Int("password-fd", 0, "file descriptor containing password")
	passwordStdin := fs.Bool("password-stdin", false, "read password from stdin")
	totpEnv := fs.String("totp-env", "", "environment variable containing TOTP code")
	totpFD := fs.Int("totp-fd", 0, "file descriptor containing TOTP code")
	totpStdin := fs.Bool("totp-stdin", false, "read TOTP code from stdin")
	caFile := fs.String("ca-file", "", "PEM CA bundle for the control plane TLS certificate")
	secretFD := fs.Int("secret-fd", 0, "unused; accepted for global option parity")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	_ = secretFD
	if err := ensureNoArgs(fs, "auth login"); err != nil {
		return err
	}
	if strings.TrimSpace(*username) == "" {
		return usageErr("--username is required")
	}
	configFile, err := configPath(ctx.globals.configPath)
	if err != nil {
		return configErr("%v", err)
	}
	cf, err := loadContextFile(configFile)
	if err != nil {
		return configErr("%v", err)
	}
	name := strings.TrimSpace(ctx.globals.contextName)
	if name == "" {
		name = strings.TrimSpace(os.Getenv("H2MP_CONTEXT"))
	}
	if name == "" {
		name = cf.CurrentContext
	}
	if name == "" {
		name = "default"
	}
	if !validContextName(name) {
		return usageErr("invalid context name %q", name)
	}
	entry := cf.Contexts[name]
	if strings.TrimSpace(*rawURL) != "" {
		entry.URL = strings.TrimSpace(*rawURL)
	}
	if strings.TrimSpace(*tenantSlug) != "" {
		entry.TenantSlug = strings.TrimSpace(*tenantSlug)
	}
	if strings.TrimSpace(*caFile) != "" {
		entry.CAFile = strings.TrimSpace(*caFile)
	}
	if entry.URL == "" {
		return usageErr("--url is required for a new context")
	}
	// Persist context before login so TLS/context resolution uses the same entry.
	cf.Contexts[name] = entry
	cf.CurrentContext = name
	if err := saveContextFile(configFile, cf); err != nil {
		return configErr("%v", err)
	}
	rc := resolvedContext{configFile: configFile, name: name, entry: entry, sessionPath: defaultSessionPath(configFile, name)}
	client, err := newAPIClient(rc, true)
	if err != nil {
		return err
	}
	password, err := readSecret(ctx.stderr, "Password", *passwordEnv, *passwordFD, *passwordStdin, true)
	if err != nil {
		return usageErr("%v", err)
	}
	slug := entry.TenantSlug
	if slug == "" {
		slug = "default"
	}
	resp, err := client.doRaw(http.MethodPost, "/api/v1/auth/login", nil, map[string]any{
		"tenant_slug": slug, "username": strings.TrimSpace(*username), "password": password,
	}, nil, false)
	if err != nil {
		return err
	}
	body := resp.body
	var parsed map[string]any
	_ = json.Unmarshal(body, &parsed)
	if parsed["totp_required"] == true {
		challengeID, _ := parsed["challenge_id"].(string)
		code, codeErr := readSecret(ctx.stderr, "TOTP code", *totpEnv, *totpFD, *totpStdin, true)
		if codeErr != nil {
			return usageErr("%v", codeErr)
		}
		resp, err = client.doRaw(http.MethodPost, "/api/v1/auth/totp/verify", nil, map[string]any{
			"challenge_id": challengeID, "code": code,
		}, nil, false)
		if err != nil {
			return err
		}
		body = resp.body
	}
	sessionToken := cookieValue(resp.cookies, "h2mp_session")
	csrfToken := cookieValue(resp.cookies, "h2mp_csrf")
	if sessionToken == "" || csrfToken == "" {
		return &cliError{message: "login response did not set session cookies", exit: 1}
	}
	entry.SessionFile = rc.sessionPath
	cf.Contexts[name] = entry
	cf.CurrentContext = name
	if err := saveContextFile(configFile, cf); err != nil {
		return configErr("%v", err)
	}
	if err := saveSession(rc.sessionPath, sessionFile{SessionToken: sessionToken, CSRFToken: csrfToken}); err != nil {
		return &cliError{message: fmt.Sprintf("save session file: %v", err), exit: 1}
	}
	return writeAPIOutput(ctx.stdout, ctx.globals.output, &apiResponse{status: resp.status, headers: resp.headers, body: body})
}

func runAuthLogout(ctx *commandContext, args []string) error {
	fs := newFlagSet(ctx, "auth logout")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if err := ensureNoArgs(fs, "auth logout"); err != nil {
		return err
	}
	rc, err := resolveContext(ctx.globals)
	if err != nil {
		return err
	}
	if rc.session == nil {
		return &cliError{message: "no saved session to log out; bearer tokens are revoked via apikey revoke", code: "unauthenticated", exit: 3}
	}
	client, err := newAPIClient(rc, false)
	if err != nil {
		return err
	}
	resp, err := client.request(http.MethodPost, "/api/v1/auth/logout", nil, nil, nil)
	if err != nil {
		return err
	}
	removeSession(rc.sessionPath)
	if len(bytes.TrimSpace(resp.body)) == 0 {
		return ctx.outputValue(map[string]any{"logged_out": true})
	}
	return ctx.output(resp)
}

func runAuthMe(ctx *commandContext, args []string) error {
	fs := newFlagSet(ctx, "auth me")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if err := ensureNoArgs(fs, "auth me"); err != nil {
		return err
	}
	client, err := ctx.client()
	if err != nil {
		return err
	}
	resp, err := client.request(http.MethodGet, "/api/v1/auth/me", nil, nil, nil)
	if err != nil {
		return err
	}
	return ctx.output(resp)
}

func runAuthChangePassword(ctx *commandContext, args []string) error {
	fs := newFlagSet(ctx, "auth change-password")
	currentEnv := fs.String("current-env", "", "environment variable containing current password")
	currentFD := fs.Int("current-fd", 0, "file descriptor containing current password")
	currentStdin := fs.Bool("current-stdin", false, "read current password from stdin")
	newEnv := fs.String("new-env", "", "environment variable containing new password")
	newFD := fs.Int("new-fd", 0, "file descriptor containing new password")
	newStdin := fs.Bool("new-stdin", false, "read new password from stdin")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if err := ensureNoArgs(fs, "auth change-password"); err != nil {
		return err
	}
	rc, err := resolveContext(ctx.globals)
	if err != nil {
		return err
	}
	client, err := newAPIClient(rc, false)
	if err != nil {
		return err
	}
	current, err := readSecret(ctx.stderr, "Current password", *currentEnv, *currentFD, *currentStdin, true)
	if err != nil {
		return usageErr("%v", err)
	}
	newPassword, err := readSecret(ctx.stderr, "New password", *newEnv, *newFD, *newStdin, true)
	if err != nil {
		return usageErr("%v", err)
	}
	resp, err := client.request(http.MethodPost, "/api/v1/auth/password/change", nil, map[string]any{
		"current_password": current, "new_password": newPassword,
	}, nil)
	if err != nil {
		return err
	}
	if rc.session != nil {
		sessionToken := cookieValue(resp.cookies, "h2mp_session")
		csrfToken := cookieValue(resp.cookies, "h2mp_csrf")
		if sessionToken != "" && csrfToken != "" {
			_ = saveSession(rc.sessionPath, sessionFile{SessionToken: sessionToken, CSRFToken: csrfToken})
		}
	}
	return ctx.output(resp)
}

func runAuthStepUp(ctx *commandContext, args []string) error {
	fs := newFlagSet(ctx, "auth step-up")
	passwordEnv := fs.String("password-env", "", "environment variable containing current password")
	passwordFD := fs.Int("password-fd", 0, "file descriptor containing current password")
	passwordStdin := fs.Bool("password-stdin", false, "read current password from stdin")
	codeEnv := fs.String("code-env", "", "environment variable containing TOTP code (when enabled)")
	codeFD := fs.Int("code-fd", 0, "file descriptor containing TOTP code")
	codeStdin := fs.Bool("code-stdin", false, "read TOTP code from stdin")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if err := ensureNoArgs(fs, "auth step-up"); err != nil {
		return err
	}
	rc, err := resolveContext(ctx.globals)
	if err != nil {
		return err
	}
	client, err := newAPIClient(rc, false)
	if err != nil {
		return err
	}
	password, err := readSecret(ctx.stderr, "Current password", *passwordEnv, *passwordFD, *passwordStdin, true)
	if err != nil {
		return usageErr("%v", err)
	}
	body := map[string]any{"current_password": password}
	if *codeEnv != "" || *codeFD > 0 || *codeStdin {
		code, codeErr := readSecret(ctx.stderr, "TOTP code", *codeEnv, *codeFD, *codeStdin, false)
		if codeErr != nil {
			return usageErr("%v", codeErr)
		}
		body["code"] = code
	}
	resp, err := client.request(http.MethodPost, "/api/v1/auth/step-up", nil, body, nil)
	if err != nil {
		return err
	}
	return ctx.output(resp)
}

// --- server ---

func runServer(ctx *commandContext, args []string) error {
	if len(args) == 0 {
		return usageErr("server requires a subcommand: list, add, show, health, agent, token, revoke, remove, operations")
	}
	action := args[0]
	fs := newFlagSet(ctx, "server "+action)
	id := fs.String("id", "", "server id")
	name := fs.String("name", "", "remote server name")
	location := fs.String("location", "", "remote server location")
	tags := fs.String("tags", "", "comma-separated tags")
	ttl := fs.Int("ttl-seconds", 900, "enrollment token TTL (60-86400 seconds)")
	reason := fs.String("reason", "", "revocation/decommission reason token")
	limit := fs.Int("limit", 100, "operation history limit")
	if err := parseFlags(fs, args[1:]); err != nil {
		return err
	}
	if err := ensureNoArgs(fs, "server "+action); err != nil {
		return err
	}
	client, err := ctx.client()
	if err != nil {
		return err
	}
	var resp *apiResponse
	switch action {
	case "list", "ls":
		resp, err = client.request(http.MethodGet, "/api/v1/servers", nil, nil, nil)
	case "add":
		if strings.TrimSpace(*name) == "" {
			return usageErr("--name is required")
		}
		body := map[string]any{"name": strings.TrimSpace(*name)}
		if strings.TrimSpace(*location) != "" {
			body["location"] = strings.TrimSpace(*location)
		}
		if values := splitCSV(*tags); len(values) > 0 {
			body["tags"] = values
		}
		resp, err = client.request(http.MethodPost, "/api/v1/servers", nil, body, nil)
	case "show", "get":
		if strings.TrimSpace(*id) == "" {
			return usageErr("--id is required")
		}
		resp, err = client.request(http.MethodGet, "/api/v1/servers/"+url.PathEscape(strings.TrimSpace(*id)), nil, nil, nil)
	case "health":
		if strings.TrimSpace(*id) == "" {
			return usageErr("--id is required")
		}
		resp, err = client.request(http.MethodGet, "/api/v1/servers/"+url.PathEscape(strings.TrimSpace(*id))+"/health", nil, nil, nil)
	case "agent":
		if strings.TrimSpace(*id) == "" {
			return usageErr("--id is required")
		}
		resp, err = client.request(http.MethodGet, "/api/v1/servers/"+url.PathEscape(strings.TrimSpace(*id))+"/agent", nil, nil, nil)
	case "token":
		if strings.TrimSpace(*id) == "" {
			return usageErr("--id is required")
		}
		resp, err = client.request(http.MethodPost, "/api/v1/servers/"+url.PathEscape(strings.TrimSpace(*id))+"/enrollment-tokens", nil, map[string]any{"ttl_seconds": *ttl}, nil)
	case "revoke":
		if strings.TrimSpace(*id) == "" {
			return usageErr("--id is required")
		}
		if err := ctx.confirm("Revoke all Agent credentials for server " + strings.TrimSpace(*id) + "?"); err != nil {
			return err
		}
		body := map[string]any{}
		if strings.TrimSpace(*reason) != "" {
			body["reason"] = strings.TrimSpace(*reason)
		}
		resp, err = client.request(http.MethodPost, "/api/v1/servers/"+url.PathEscape(strings.TrimSpace(*id))+"/agent/revoke", nil, body, nil)
	case "remove", "delete":
		if strings.TrimSpace(*id) == "" {
			return usageErr("--id is required")
		}
		if err := ctx.confirm("Decommission remote server " + strings.TrimSpace(*id) + " and revoke credentials?"); err != nil {
			return err
		}
		body := map[string]any{}
		if strings.TrimSpace(*reason) != "" {
			body["reason"] = strings.TrimSpace(*reason)
		}
		resp, err = client.request(http.MethodDelete, "/api/v1/servers/"+url.PathEscape(strings.TrimSpace(*id)), nil, body, nil)
	case "operations":
		if strings.TrimSpace(*id) == "" {
			return usageErr("--id is required")
		}
		q := queryValues()
		q.Set("limit", strconv.Itoa(*limit))
		resp, err = client.request(http.MethodGet, "/api/v1/servers/"+url.PathEscape(strings.TrimSpace(*id))+"/operations", q, nil, nil)
	case "help", "-h", "--help":
		_, _ = fmt.Fprintln(ctx.stdout, "Usage: h2mp server list|add --name <name>|show --id <id>|health --id <id>|agent --id <id>|token --id <id> [--ttl-seconds N]|revoke --id <id>|remove --id <id>|operations --id <id>")
		return nil
	default:
		return usageErr("unknown server subcommand %q", action)
	}
	if err != nil {
		return err
	}
	return ctx.output(resp)
}

// --- operation wait helper ---

func (c *commandContext) waitOperation(client *apiClient, operationID string) (map[string]any, error) {
	if !c.globals.wait || operationID == "" {
		return nil, nil
	}
	deadline := time.Now().Add(60 * time.Second)
	for {
		resp, err := client.request(http.MethodGet, "/api/v1/operations/"+url.PathEscape(operationID), nil, nil, nil)
		if err != nil {
			return nil, err
		}
		var task map[string]any
		if err := json.Unmarshal(resp.body, &task); err != nil {
			return nil, err
		}
		status, _ := task["status"].(string)
		switch status {
		case "succeeded", "failed", "cancelled", "rolled_back", "failed_rollback":
			return task, nil
		}
		if time.Now().After(deadline) {
			return nil, &cliError{message: fmt.Sprintf("operation %s did not finish before timeout (last status %s)", operationID, status), exit: 1}
		}
		time.Sleep(250 * time.Millisecond)
	}
}

func extractOperationID(raw []byte) string {
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return ""
	}
	for _, key := range []string{"operation_id", "id"} {
		if value, ok := obj[key].(string); ok && value != "" {
			return value
		}
	}
	return ""
}

func intFlagValue(v int) string { return strconv.Itoa(v) }
