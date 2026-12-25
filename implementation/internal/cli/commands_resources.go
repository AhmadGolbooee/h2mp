package cli

import (
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"h2mp.local/h2mp/internal/clientconfig"
)

// --- instance ---

func runInstance(ctx *commandContext, args []string) error {
	if len(args) == 0 {
		return usageErr("instance requires a subcommand: list, create, show, delete, start, stop, restart, status")
	}
	action := args[0]
	fs := newFlagSet(ctx, "instance "+action)
	id := fs.String("id", "", "instance id")
	limit := fs.Int("limit", 0, "page size (1-200)")
	cursor := fs.String("cursor", "", "pagination cursor")
	sortFlag := fs.String("sort", "", "sort: created_at_desc (default), created_at")
	status := fs.String("status", "", "filter by status")
	serverID := fs.String("server-id", "", "filter by server id, or server id for create")
	enabled := fs.String("enabled", "", "filter by enabled=true|false")
	name := fs.String("name", "", "instance name")
	configFile := fs.String("config-file", "", "path to Hysteria 2 config JSON/YAML (or '-' for stdin)")
	if err := parseFlags(fs, args[1:]); err != nil {
		return err
	}
	if err := ensureNoArgs(fs, "instance "+action); err != nil {
		return err
	}
	client, err := ctx.client()
	if err != nil {
		return err
	}
	instancePath := func() string {
		return "/api/v1/instances/" + url.PathEscape(strings.TrimSpace(*id))
	}
	switch action {
	case "list", "ls":
		q := queryValues()
		if *limit > 0 {
			q.Set("limit", fmt.Sprintf("%d", *limit))
		}
		setNonEmpty(q, "cursor", *cursor)
		setNonEmpty(q, "sort", *sortFlag)
		setNonEmpty(q, "status", *status)
		setNonEmpty(q, "server_id", *serverID)
		setNonEmpty(q, "enabled", *enabled)
		resp, reqErr := client.request(http.MethodGet, "/api/v1/instances", q, nil, nil)
		if reqErr != nil {
			return reqErr
		}
		return ctx.output(resp)
	case "create":
		if strings.TrimSpace(*name) == "" {
			return usageErr("--name is required")
		}
		cfg, loadErr := loadConfigFile(*configFile)
		if loadErr != nil {
			return loadErr
		}
		body := map[string]any{"name": strings.TrimSpace(*name), "config": cfg}
		if strings.TrimSpace(*serverID) != "" {
			body["server_id"] = strings.TrimSpace(*serverID)
		}
		resp, reqErr := client.request(http.MethodPost, "/api/v1/instances", nil, body, nil)
		if reqErr != nil {
			return reqErr
		}
		return ctx.output(resp)
	case "show", "get":
		if strings.TrimSpace(*id) == "" {
			return usageErr("--id is required")
		}
		resp, reqErr := client.request(http.MethodGet, instancePath(), nil, nil, nil)
		if reqErr != nil {
			return reqErr
		}
		return ctx.output(resp)
	case "delete", "revoke":
		if strings.TrimSpace(*id) == "" {
			return usageErr("--id is required")
		}
		if err := ctx.confirm("Decommission instance " + strings.TrimSpace(*id) + "?"); err != nil {
			return err
		}
		resp, reqErr := client.request(http.MethodDelete, instancePath(), nil, nil, nil)
		if reqErr != nil {
			return reqErr
		}
		if len(resp.body) == 0 {
			return ctx.outputValue(map[string]any{"deleted": true, "id": strings.TrimSpace(*id)})
		}
		return ctx.output(resp)
	case "start", "stop", "restart":
		if strings.TrimSpace(*id) == "" {
			return usageErr("--id is required")
		}
		resp, reqErr := client.request(http.MethodPost, instancePath()+"/actions/"+action, nil, map[string]any{}, nil)
		if reqErr != nil {
			return reqErr
		}
		if opID := extractOperationID(resp.body); ctx.globals.wait && opID != "" {
			task, waitErr := ctx.waitOperation(client, opID)
			if waitErr != nil {
				return waitErr
			}
			return ctx.outputValue(task)
		}
		return ctx.output(resp)
	case "status":
		if strings.TrimSpace(*id) == "" {
			return usageErr("--id is required")
		}
		resp, reqErr := client.request(http.MethodGet, instancePath()+"/status", nil, nil, nil)
		if reqErr != nil {
			return reqErr
		}
		return ctx.output(resp)
	case "help", "-h", "--help":
		_, _ = fmt.Fprintln(ctx.stdout, "Usage: h2mp instance list|create --name <name> --config-file <path>|show --id <id>|delete --id <id> [--yes]|start|stop|restart|status --id <id> [--wait]")
		return nil
	default:
		return usageErr("unknown instance subcommand %q", action)
	}
}

// --- config ---

func runConfig(ctx *commandContext, args []string) error {
	if len(args) == 0 {
		return usageErr("config requires a subcommand: show, validate, diff, rollback, apply")
	}
	action := args[0]
	fs := newFlagSet(ctx, "config "+action)
	instanceID := fs.String("instance", "", "instance id")
	file := fs.String("file", "", "config JSON/YAML file (or '-' for stdin)")
	against := fs.String("against", "", "base revision: active, latest or generation number")
	generation := fs.Int64("generation", 0, "config generation")
	if err := parseFlags(fs, args[1:]); err != nil {
		return err
	}
	if err := ensureNoArgs(fs, "config "+action); err != nil {
		return err
	}
	if strings.TrimSpace(*instanceID) == "" {
		return usageErr("--instance is required")
	}
	client, err := ctx.client()
	if err != nil {
		return err
	}
	base := "/api/v1/instances/" + url.PathEscape(strings.TrimSpace(*instanceID)) + "/config"
	switch action {
	case "show":
		resp, reqErr := client.request(http.MethodGet, base, nil, nil, nil)
		if reqErr != nil {
			return reqErr
		}
		return ctx.output(resp)
	case "validate", "diff":
		cfg, loadErr := loadConfigFile(*file)
		if loadErr != nil {
			return loadErr
		}
		values := queryValues()
		target := strings.TrimSpace(*against)
		if action == "diff" && target == "" {
			target = "active"
		}
		setNonEmpty(values, "against", target)
		resp, reqErr := client.request(http.MethodPost, base+"/validate", values, cfg, nil)
		if reqErr != nil {
			return reqErr
		}
		return ctx.output(resp)
	case "rollback", "apply":
		if *generation < 1 {
			return usageErr("--generation must be >= 1")
		}
		label := "Apply"
		if action == "rollback" {
			label = "Roll back"
		}
		if err := ctx.confirm(fmt.Sprintf("%s instance %s to config generation %d?", label, strings.TrimSpace(*instanceID), *generation)); err != nil {
			return err
		}
		resp, reqErr := client.request(http.MethodPost, base+"/"+action, nil, map[string]any{"generation": *generation}, nil)
		if reqErr != nil {
			return reqErr
		}
		if opID := extractOperationID(resp.body); ctx.globals.wait && opID != "" {
			task, waitErr := ctx.waitOperation(client, opID)
			if waitErr != nil {
				return waitErr
			}
			return ctx.outputValue(task)
		}
		return ctx.output(resp)
	case "help", "-h", "--help":
		_, _ = fmt.Fprintln(ctx.stdout, "Usage: h2mp config show --instance <id> | validate|diff --instance <id> --file <path> [--against active|latest|N] | rollback|apply --instance <id> --generation <n> [--yes] [--wait]")
		return nil
	default:
		return usageErr("unknown config subcommand %q", action)
	}
}

// --- user ---

func runUser(ctx *commandContext, args []string) error {
	if len(args) == 0 {
		return usageErr("user requires a subcommand: list, show, create, update, enable, disable, delete, rotate-credential, kick")
	}
	action := args[0]
	fs := newFlagSet(ctx, "user "+action)
	id := fs.String("id", "", "user id")
	limit := fs.Int("limit", 0, "page size")
	cursor := fs.String("cursor", "", "pagination cursor")
	sortFlag := fs.String("sort", "", "sort")
	status := fs.String("status", "", "status filter")
	accessProfileFilter := fs.String("access-profile-id", "", "filter by access profile id")
	username := fs.String("username", "", "username")
	displayName := fs.String("display-name", "", "display name")
	profileID := fs.String("profile-id", "", "access profile id")
	policyID := fs.String("policy-id", "", "auth policy id")
	notes := fs.String("notes", "", "notes")
	tags := fs.String("tags", "", "comma-separated tags")
	credentialKind := fs.String("credential-kind", "", "credential kind: userpass|proxy_password")
	expiresAt := fs.String("expires-at", "", "RFC3339 expiry time")
	clearExpires := fs.Bool("clear-expires-at", false, "clear expiry")
	version := fs.Uint64("version", 0, "expected resource version (If-Match)")
	passwordEnv := fs.String("password-env", "", "environment variable containing password (for userpass credential)")
	passwordFD := fs.Int("password-fd", 0, "file descriptor containing password")
	passwordStdin := fs.Bool("password-stdin", false, "read password from stdin")
	secretFD := fs.Int("secret-fd", 0, "write one-time secret to this file descriptor")
	if err := parseFlags(fs, args[1:]); err != nil {
		return err
	}
	if err := ensureNoArgs(fs, "user "+action); err != nil {
		return err
	}
	ctx.secretFD = *secretFD
	client, err := ctx.client()
	if err != nil {
		return err
	}
	userPath := func() string { return "/api/v1/users/" + url.PathEscape(strings.TrimSpace(*id)) }
	requireID := func() error {
		if strings.TrimSpace(*id) == "" {
			return usageErr("--id is required")
		}
		return nil
	}
	switch action {
	case "list", "ls":
		q := queryValues()
		if *limit > 0 {
			q.Set("limit", fmt.Sprintf("%d", *limit))
		}
		setNonEmpty(q, "cursor", *cursor)
		setNonEmpty(q, "sort", *sortFlag)
		setNonEmpty(q, "status", *status)
		setNonEmpty(q, "access_profile_id", *accessProfileFilter)
		resp, reqErr := client.request(http.MethodGet, "/api/v1/users", q, nil, nil)
		if reqErr != nil {
			return reqErr
		}
		return ctx.output(resp)
	case "show", "get":
		if err := requireID(); err != nil {
			return err
		}
		resp, reqErr := client.request(http.MethodGet, userPath(), nil, nil, nil)
		if reqErr != nil {
			return reqErr
		}
		return ctx.output(resp)
	case "create":
		if strings.TrimSpace(*username) == "" {
			return usageErr("--username is required")
		}
		if strings.TrimSpace(*profileID) == "" {
			return usageErr("--profile-id is required")
		}
		body := map[string]any{"username": strings.TrimSpace(*username), "access_profile_id": strings.TrimSpace(*profileID)}
		setMap(body, "display_name", *displayName)
		setMap(body, "status", *status)
		setMap(body, "auth_policy_id", *policyID)
		setMap(body, "notes", *notes)
		setMap(body, "credential_kind", *credentialKind)
		setMap(body, "expires_at", *expiresAt)
		if list := splitCSV(*tags); list != nil {
			body["tags"] = list
		}
		if *passwordEnv != "" || *passwordFD > 0 || *passwordStdin {
			password, secretErr := readSecret(ctx.stderr, "User password", *passwordEnv, *passwordFD, *passwordStdin, false)
			if secretErr != nil {
				return usageErr("%v", secretErr)
			}
			if password != "" {
				body["password"] = password
			}
		}
		resp, reqErr := client.request(http.MethodPost, "/api/v1/users", nil, body, nil)
		if reqErr != nil {
			return reqErr
		}
		raw, secretErr := ctx.deliverSecretBody(resp.body, "secret", "warning: generated credential secret is shown only once")
		if secretErr != nil {
			return secretErr
		}
		return writeAPIOutput(ctx.stdout, ctx.globals.output, &apiResponse{status: resp.status, headers: resp.headers, body: raw})
	case "update":
		if err := requireID(); err != nil {
			return err
		}
		if *version == 0 {
			return usageErr("--version is required for update")
		}
		body := map[string]any{}
		if isFlagSet(fs, "display-name") {
			body["display_name"] = *displayName
		}
		if isFlagSet(fs, "status") {
			body["status"] = *status
		}
		if isFlagSet(fs, "expires-at") {
			body["expires_at"] = *expiresAt
		}
		if *clearExpires {
			body["clear_expires_at"] = true
		}
		if isFlagSet(fs, "profile-id") {
			body["access_profile_id"] = *profileID
		}
		if isFlagSet(fs, "policy-id") {
			body["auth_policy_id"] = *policyID
		}
		if isFlagSet(fs, "notes") {
			body["notes"] = *notes
		}
		if isFlagSet(fs, "tags") {
			body["tags"] = splitCSV(*tags)
		}
		resp, reqErr := client.request(http.MethodPatch, userPath(), nil, body, versionHeader(*version))
		if reqErr != nil {
			return reqErr
		}
		return ctx.output(resp)
	case "enable", "disable":
		if err := requireID(); err != nil {
			return err
		}
		resp, reqErr := client.request(http.MethodPost, userPath()+"/"+action, nil, nil, nil)
		if reqErr != nil {
			return reqErr
		}
		return ctx.output(resp)
	case "delete":
		if err := requireID(); err != nil {
			return err
		}
		if err := ctx.confirm("Soft-delete user " + strings.TrimSpace(*id) + "?"); err != nil {
			return err
		}
		resp, reqErr := client.request(http.MethodDelete, userPath(), nil, nil, nil)
		if reqErr != nil {
			return reqErr
		}
		if len(resp.body) == 0 {
			return ctx.outputValue(map[string]any{"deleted": true, "id": strings.TrimSpace(*id)})
		}
		return ctx.output(resp)
	case "rotate-credential":
		if err := requireID(); err != nil {
			return err
		}
		if err := ctx.confirm("Rotate credential for user " + strings.TrimSpace(*id) + "?"); err != nil {
			return err
		}
		body := map[string]any{}
		setMap(body, "kind", *credentialKind)
		setMap(body, "expires_at", *expiresAt)
		if *passwordEnv != "" || *passwordFD > 0 || *passwordStdin {
			password, secretErr := readSecret(ctx.stderr, "User password", *passwordEnv, *passwordFD, *passwordStdin, false)
			if secretErr != nil {
				return usageErr("%v", secretErr)
			}
			if password != "" {
				body["password"] = password
			}
		}
		resp, reqErr := client.request(http.MethodPost, userPath()+"/credentials/rotate", nil, body, nil)
		if reqErr != nil {
			return reqErr
		}
		raw, secretErr := ctx.deliverSecretBody(resp.body, "secret", "warning: rotated credential secret is shown only once")
		if secretErr != nil {
			return secretErr
		}
		return writeAPIOutput(ctx.stdout, ctx.globals.output, &apiResponse{status: resp.status, headers: resp.headers, body: raw})
	case "kick":
		if err := requireID(); err != nil {
			return err
		}
		if err := ctx.confirm("Disconnect all connections for user " + strings.TrimSpace(*id) + "?"); err != nil {
			return err
		}
		resp, reqErr := client.request(http.MethodPost, userPath()+"/kick", nil, nil, nil)
		if reqErr != nil {
			return reqErr
		}
		return ctx.output(resp)
	case "help", "-h", "--help":
		_, _ = fmt.Fprintln(ctx.stdout, "Usage: h2mp user list|show|create|update|enable|disable|delete|rotate-credential|kick [options]")
		return nil
	default:
		return usageErr("unknown user subcommand %q", action)
	}
}

func setMap(body map[string]any, key, value string) {
	if strings.TrimSpace(value) != "" {
		body[key] = strings.TrimSpace(value)
	}
}

func isFlagSet(fs *flag.FlagSet, name string) bool {
	found := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == name {
			found = true
		}
	})
	return found
}

// --- subscription ---

func runSubscription(ctx *commandContext, args []string) error {
	if len(args) == 0 {
		return usageErr("subscription requires a subcommand: list, show, create, update, delete, rotate, render")
	}
	action := args[0]
	fs := newFlagSet(ctx, "subscription "+action)
	id := fs.String("id", "", "subscription id")
	userID := fs.String("user-id", "", "client user id")
	formats := fs.String("formats", "", "comma-separated formats: uri,clash,singbox,json,xray,singbox-full,mihomo")
	expiresAt := fs.String("expires-at", "", "RFC3339 expiry timestamp")
	clearExpires := fs.Bool("clear-expires-at", false, "clear independent subscription expiry")
	version := fs.Uint64("version", 0, "expected subscription version (If-Match)")
	limit := fs.Int("limit", 0, "page size")
	cursor := fs.String("cursor", "", "pagination cursor")
	sortFlag := fs.String("sort", "", "sort")
	status := fs.String("status", "", "status filter")
	format := fs.String("format", "", "render format: uri|clash|singbox|json|xray|singbox-full|mihomo")
	qr := fs.String("qr", "", "output a QR code instead of text: png|svg")
	qrSize := fs.Int("qr-size", 256, "QR code size in pixels")
	secretFD := fs.Int("secret-fd", 0, "write one-time token to this file descriptor")
	if err := parseFlags(fs, args[1:]); err != nil {
		return err
	}
	if err := ensureNoArgs(fs, "subscription "+action); err != nil {
		return err
	}
	ctx.secretFD = *secretFD
	client, err := ctx.client()
	if err != nil {
		return err
	}
	subPath := func() string { return "/api/v1/subscriptions/" + url.PathEscape(strings.TrimSpace(*id)) }
	requireID := func() error {
		if strings.TrimSpace(*id) == "" {
			return usageErr("--id is required")
		}
		return nil
	}
	switch action {
	case "list", "ls":
		q := queryValues()
		if *limit > 0 {
			q.Set("limit", fmt.Sprintf("%d", *limit))
		}
		setNonEmpty(q, "cursor", *cursor)
		setNonEmpty(q, "sort", *sortFlag)
		setNonEmpty(q, "status", *status)
		setNonEmpty(q, "user_id", *userID)
		resp, reqErr := client.request(http.MethodGet, "/api/v1/subscriptions", q, nil, nil)
		if reqErr != nil {
			return reqErr
		}
		return ctx.output(resp)
	case "show", "get":
		if err := requireID(); err != nil {
			return err
		}
		resp, reqErr := client.request(http.MethodGet, subPath(), nil, nil, nil)
		if reqErr != nil {
			return reqErr
		}
		return ctx.output(resp)
	case "create":
		if strings.TrimSpace(*userID) == "" {
			return usageErr("--user-id is required")
		}
		body := map[string]any{"user_id": strings.TrimSpace(*userID)}
		if list := splitCSV(*formats); list != nil {
			body["formats"] = list
		}
		setMap(body, "expires_at", *expiresAt)
		resp, reqErr := client.request(http.MethodPost, "/api/v1/subscriptions", nil, body, nil)
		if reqErr != nil {
			return reqErr
		}
		raw, secretErr := ctx.deliverSecretBody(resp.body, "token", "warning: subscription token is shown only once; store it securely")
		if secretErr != nil {
			return secretErr
		}
		return writeAPIOutput(ctx.stdout, ctx.globals.output, &apiResponse{status: resp.status, headers: resp.headers, body: raw})
	case "update":
		if err := requireID(); err != nil {
			return err
		}
		if *version == 0 {
			return usageErr("--version is required for update")
		}
		body := map[string]any{}
		if isFlagSet(fs, "formats") {
			body["formats"] = splitCSV(*formats)
		}
		if isFlagSet(fs, "expires-at") {
			body["expires_at"] = strings.TrimSpace(*expiresAt)
		}
		if *clearExpires {
			body["clear_expires_at"] = true
		}
		resp, reqErr := client.request(http.MethodPatch, subPath(), nil, body, versionHeader(*version))
		if reqErr != nil {
			return reqErr
		}
		return ctx.output(resp)
	case "delete", "revoke":
		if err := requireID(); err != nil {
			return err
		}
		if err := ctx.confirm("Revoke subscription " + strings.TrimSpace(*id) + "? The token will stop working immediately."); err != nil {
			return err
		}
		resp, reqErr := client.request(http.MethodDelete, subPath(), nil, nil, nil)
		if reqErr != nil {
			return reqErr
		}
		if len(resp.body) == 0 {
			return ctx.outputValue(map[string]any{"revoked": true, "id": strings.TrimSpace(*id)})
		}
		return ctx.output(resp)
	case "rotate":
		if err := requireID(); err != nil {
			return err
		}
		body := map[string]any{}
		if isFlagSet(fs, "expires-at") {
			body["expires_at"] = strings.TrimSpace(*expiresAt)
		}
		if *clearExpires {
			body["clear_expires_at"] = true
		}
		headers := map[string]string{}
		if *version > 0 {
			headers = versionHeader(*version)
		}
		resp, reqErr := client.request(http.MethodPost, subPath()+"/rotate", nil, body, headers)
		if reqErr != nil {
			return reqErr
		}
		raw, secretErr := ctx.deliverSecretBody(resp.body, "token", "warning: rotated subscription token is shown only once; the old token is now invalid")
		if secretErr != nil {
			return secretErr
		}
		return writeAPIOutput(ctx.stdout, ctx.globals.output, &apiResponse{status: resp.status, headers: resp.headers, body: raw})
	case "render":
		if err := requireID(); err != nil {
			return err
		}
		q := queryValues()
		setNonEmpty(q, "format", *format)
		resp, reqErr := client.request(http.MethodGet, subPath()+"/render", q, nil, nil)
		if reqErr != nil {
			return reqErr
		}
		if strings.TrimSpace(*qr) != "" {
			mode := strings.ToLower(strings.TrimSpace(*qr))
			if mode != "png" && mode != "svg" {
				return usageErr("--qr must be png or svg")
			}
			payload := string(resp.body)
			var data []byte
			var qrErr error
			if mode == "svg" {
				data, qrErr = clientconfig.QRSVG(payload, *qrSize)
			} else {
				data, qrErr = clientconfig.QRPNG(payload, *qrSize)
			}
			if qrErr != nil {
				return &cliError{message: fmt.Sprintf("generate QR: %v", qrErr), exit: 1}
			}
			if _, err := ctx.stdout.Write(data); err != nil {
				return err
			}
			return nil
		}
		if _, err := ctx.stdout.Write(resp.body); err != nil {
			return err
		}
		return nil
	case "help", "-h", "--help":
		_, _ = fmt.Fprintln(ctx.stdout, "Usage: h2mp subscription list|show --id <id>|create --user-id <id> [--formats uri,clash,singbox,json,xray,singbox-full,mihomo]|update --id <id> --version <n>|delete --id <id> [--yes]|rotate --id <id>|render --id <id> [--format uri|clash|singbox|json|xray|singbox-full|mihomo] [--qr png|svg]")
		return nil
	default:
		return usageErr("unknown subscription subcommand %q", action)
	}
}

// --- operation ---

func runOperation(ctx *commandContext, args []string) error {
	if len(args) == 0 {
		return usageErr("operation requires a subcommand: list, show, cancel, retry")
	}
	action := args[0]
	fs := newFlagSet(ctx, "operation "+action)
	id := fs.String("id", "", "operation id")
	limit := fs.Int("limit", 0, "page size")
	cursor := fs.String("cursor", "", "pagination cursor")
	sortFlag := fs.String("sort", "", "sort")
	status := fs.String("status", "", "status filter")
	taskType := fs.String("type", "", "operation type filter")
	targetID := fs.String("target-id", "", "target id filter")
	if err := parseFlags(fs, args[1:]); err != nil {
		return err
	}
	if err := ensureNoArgs(fs, "operation "+action); err != nil {
		return err
	}
	client, err := ctx.client()
	if err != nil {
		return err
	}
	opPath := func() string { return "/api/v1/operations/" + url.PathEscape(strings.TrimSpace(*id)) }
	switch action {
	case "list", "ls":
		q := queryValues()
		if *limit > 0 {
			q.Set("limit", fmt.Sprintf("%d", *limit))
		}
		setNonEmpty(q, "cursor", *cursor)
		setNonEmpty(q, "sort", *sortFlag)
		setNonEmpty(q, "status", *status)
		setNonEmpty(q, "type", *taskType)
		setNonEmpty(q, "target_id", *targetID)
		resp, reqErr := client.request(http.MethodGet, "/api/v1/operations", q, nil, nil)
		if reqErr != nil {
			return reqErr
		}
		return ctx.output(resp)
	case "show", "get":
		if strings.TrimSpace(*id) == "" {
			return usageErr("--id is required")
		}
		resp, reqErr := client.request(http.MethodGet, opPath(), nil, nil, nil)
		if reqErr != nil {
			return reqErr
		}
		return ctx.output(resp)
	case "cancel":
		if strings.TrimSpace(*id) == "" {
			return usageErr("--id is required")
		}
		if err := ctx.confirm("Cancel operation " + strings.TrimSpace(*id) + "?"); err != nil {
			return err
		}
		resp, reqErr := client.request(http.MethodPost, opPath()+"/cancel", nil, map[string]any{}, nil)
		if reqErr != nil {
			return reqErr
		}
		return ctx.output(resp)
	case "retry":
		if strings.TrimSpace(*id) == "" {
			return usageErr("--id is required")
		}
		if err := ctx.confirm("Retry operation " + strings.TrimSpace(*id) + "?"); err != nil {
			return err
		}
		resp, reqErr := client.request(http.MethodPost, opPath()+"/retry", nil, map[string]any{}, nil)
		if reqErr != nil {
			return reqErr
		}
		if opID := extractOperationID(resp.body); ctx.globals.wait && opID != "" {
			task, waitErr := ctx.waitOperation(client, opID)
			if waitErr != nil {
				return waitErr
			}
			return ctx.outputValue(task)
		}
		return ctx.output(resp)
	case "help", "-h", "--help":
		_, _ = fmt.Fprintln(ctx.stdout, "Usage: h2mp operation list [filters]|show --id <id>|cancel --id <id> [--yes]|retry --id <id> [--yes] [--wait]")
		return nil
	default:
		return usageErr("unknown operation subcommand %q", action)
	}
}

// --- audit ---

func runAudit(ctx *commandContext, args []string) error {
	if len(args) == 0 {
		return usageErr("audit requires a subcommand: list")
	}
	if args[0] != "list" && args[0] != "ls" {
		return usageErr("unknown audit subcommand %q", args[0])
	}
	fs := newFlagSet(ctx, "audit list")
	actorType := fs.String("actor-type", "", "actor type filter")
	actorID := fs.String("actor-id", "", "actor id filter")
	action := fs.String("action", "", "action filter")
	resourceType := fs.String("resource-type", "", "resource type filter")
	resourceID := fs.String("resource-id", "", "resource id filter")
	outcome := fs.String("outcome", "", "outcome filter")
	from := fs.String("from", "", "from timestamp")
	to := fs.String("to", "", "to timestamp")
	limit := fs.Int("limit", 0, "page size")
	cursor := fs.String("cursor", "", "pagination cursor")
	if err := parseFlags(fs, args[1:]); err != nil {
		return err
	}
	if err := ensureNoArgs(fs, "audit list"); err != nil {
		return err
	}
	client, err := ctx.client()
	if err != nil {
		return err
	}
	q := queryValues()
	setNonEmpty(q, "actor_type", *actorType)
	setNonEmpty(q, "actor_id", *actorID)
	setNonEmpty(q, "action", *action)
	setNonEmpty(q, "resource_type", *resourceType)
	setNonEmpty(q, "resource_id", *resourceID)
	setNonEmpty(q, "outcome", *outcome)
	setNonEmpty(q, "from", *from)
	setNonEmpty(q, "to", *to)
	setNonEmpty(q, "cursor", *cursor)
	if *limit > 0 {
		q.Set("limit", fmt.Sprintf("%d", *limit))
	}
	resp, err := client.request(http.MethodGet, "/api/v1/audit-events", q, nil, nil)
	if err != nil {
		return err
	}
	return ctx.output(resp)
}

// --- apikey ---

func runAPIKey(ctx *commandContext, args []string) error {
	if len(args) == 0 {
		return usageErr("apikey requires a subcommand: list, show, create, rotate, revoke")
	}
	action := args[0]
	fs := newFlagSet(ctx, "apikey "+action)
	id := fs.String("id", "", "API key id")
	name := fs.String("name", "", "API key name")
	scopes := fs.String("scopes", "", "comma-separated permission scopes")
	expiresAt := fs.String("expires-at", "", "RFC3339 expiry time")
	secretFD := fs.Int("secret-fd", 0, "write one-time API key to this file descriptor")
	if err := parseFlags(fs, args[1:]); err != nil {
		return err
	}
	if err := ensureNoArgs(fs, "apikey "+action); err != nil {
		return err
	}
	ctx.secretFD = *secretFD
	client, err := ctx.client()
	if err != nil {
		return err
	}
	keyPath := func() string { return "/api/v1/api-keys/" + url.PathEscape(strings.TrimSpace(*id)) }
	switch action {
	case "list", "ls":
		resp, reqErr := client.request(http.MethodGet, "/api/v1/api-keys", nil, nil, nil)
		if reqErr != nil {
			return reqErr
		}
		return ctx.output(resp)
	case "show", "get":
		if strings.TrimSpace(*id) == "" {
			return usageErr("--id is required")
		}
		resp, reqErr := client.request(http.MethodGet, keyPath(), nil, nil, nil)
		if reqErr != nil {
			return reqErr
		}
		return ctx.output(resp)
	case "create":
		if strings.TrimSpace(*name) == "" {
			return usageErr("--name is required")
		}
		scopeList := splitCSV(*scopes)
		if len(scopeList) == 0 {
			return usageErr("--scopes is required")
		}
		body := map[string]any{"name": strings.TrimSpace(*name), "scopes": scopeList}
		setMap(body, "expires_at", *expiresAt)
		resp, reqErr := client.request(http.MethodPost, "/api/v1/api-keys", nil, body, nil)
		if reqErr != nil {
			return reqErr
		}
		raw, secretErr := ctx.deliverSecretBody(resp.body, "key", "warning: API key is shown only once; store it securely")
		if secretErr != nil {
			return secretErr
		}
		return writeAPIOutput(ctx.stdout, ctx.globals.output, &apiResponse{status: resp.status, headers: resp.headers, body: raw})
	case "rotate":
		if strings.TrimSpace(*id) == "" {
			return usageErr("--id is required")
		}
		if err := ctx.confirm("Rotate API key " + strings.TrimSpace(*id) + "? The previous key will stop working."); err != nil {
			return err
		}
		resp, reqErr := client.request(http.MethodPost, keyPath()+"/rotate", nil, nil, nil)
		if reqErr != nil {
			return reqErr
		}
		raw, secretErr := ctx.deliverSecretBody(resp.body, "key", "warning: rotated API key is shown only once")
		if secretErr != nil {
			return secretErr
		}
		return writeAPIOutput(ctx.stdout, ctx.globals.output, &apiResponse{status: resp.status, headers: resp.headers, body: raw})
	case "revoke", "delete":
		if strings.TrimSpace(*id) == "" {
			return usageErr("--id is required")
		}
		if err := ctx.confirm("Revoke API key " + strings.TrimSpace(*id) + "?"); err != nil {
			return err
		}
		resp, reqErr := client.request(http.MethodDelete, keyPath(), nil, nil, nil)
		if reqErr != nil {
			return reqErr
		}
		if len(resp.body) == 0 {
			return ctx.outputValue(map[string]any{"revoked": true, "id": strings.TrimSpace(*id)})
		}
		return ctx.output(resp)
	case "help", "-h", "--help":
		_, _ = fmt.Fprintln(ctx.stdout, "Usage: h2mp apikey list|show --id <id>|create --name <name> --scopes a,b|rotate --id <id> [--yes]|revoke --id <id> [--yes]")
		return nil
	default:
		return usageErr("unknown apikey subcommand %q", action)
	}
}

// --- profile ---

func runProfile(ctx *commandContext, args []string) error {
	if len(args) == 0 {
		return usageErr("profile requires a subcommand: list, show, create, update, delete")
	}
	action := args[0]
	fs := newFlagSet(ctx, "profile "+action)
	id := fs.String("id", "", "profile id")
	name := fs.String("name", "", "profile name")
	description := fs.String("description", "", "profile description")
	templateFile := fs.String("template-file", "", "client template JSON/YAML file (allowlisted non-secret keys only)")
	formats := fs.String("formats", "", "comma-separated subscription formats")
	instanceIDs := fs.String("instance-ids", "", "ordered comma-separated linked instance ids")
	isDefault := fs.Bool("default", false, "mark as default profile")
	version := fs.Uint64("version", 0, "expected profile version (If-Match)")
	if err := parseFlags(fs, args[1:]); err != nil {
		return err
	}
	if err := ensureNoArgs(fs, "profile "+action); err != nil {
		return err
	}
	client, err := ctx.client()
	if err != nil {
		return err
	}
	profilePath := func() string { return "/api/v1/access-profiles/" + url.PathEscape(strings.TrimSpace(*id)) }
	loadTemplate := func() (any, error) {
		if !isFlagSet(fs, "template-file") {
			return nil, nil
		}
		if strings.TrimSpace(*templateFile) == "" {
			return nil, nil
		}
		tmpl, loadErr := loadConfigFile(*templateFile)
		if loadErr != nil {
			return nil, loadErr
		}
		return tmpl, nil
	}
	switch action {
	case "list", "ls":
		resp, reqErr := client.request(http.MethodGet, "/api/v1/access-profiles", nil, nil, nil)
		if reqErr != nil {
			return reqErr
		}
		return ctx.output(resp)
	case "show", "get":
		if strings.TrimSpace(*id) == "" {
			return usageErr("--id is required")
		}
		resp, reqErr := client.request(http.MethodGet, profilePath(), nil, nil, nil)
		if reqErr != nil {
			return reqErr
		}
		return ctx.output(resp)
	case "create":
		if strings.TrimSpace(*name) == "" {
			return usageErr("--name is required")
		}
		body := map[string]any{"name": strings.TrimSpace(*name)}
		if isFlagSet(fs, "description") {
			body["description"] = *description
		}
		if tmpl, tmplErr := loadTemplate(); tmplErr != nil {
			return tmplErr
		} else if tmpl != nil {
			body["client_template"] = tmpl
		}
		if isFlagSet(fs, "formats") {
			body["subscription_formats"] = splitCSV(*formats)
		}
		if isFlagSet(fs, "instance-ids") {
			body["instance_ids"] = splitCSV(*instanceIDs)
		}
		if *isDefault {
			body["is_default"] = true
		}
		resp, reqErr := client.request(http.MethodPost, "/api/v1/access-profiles", nil, body, nil)
		if reqErr != nil {
			return reqErr
		}
		return ctx.output(resp)
	case "update":
		if strings.TrimSpace(*id) == "" {
			return usageErr("--id is required")
		}
		if *version == 0 {
			return usageErr("--version is required for update")
		}
		body := map[string]any{}
		if isFlagSet(fs, "name") {
			body["name"] = strings.TrimSpace(*name)
		}
		if isFlagSet(fs, "description") {
			body["description"] = *description
		}
		if tmpl, tmplErr := loadTemplate(); tmplErr != nil {
			return tmplErr
		} else if tmpl != nil {
			body["client_template"] = tmpl
		}
		if isFlagSet(fs, "formats") {
			body["subscription_formats"] = splitCSV(*formats)
		}
		if isFlagSet(fs, "instance-ids") {
			body["instance_ids"] = splitCSV(*instanceIDs)
		}
		if isFlagSet(fs, "default") {
			body["is_default"] = *isDefault
		}
		resp, reqErr := client.request(http.MethodPatch, profilePath(), nil, body, versionHeader(*version))
		if reqErr != nil {
			return reqErr
		}
		return ctx.output(resp)
	case "delete":
		if strings.TrimSpace(*id) == "" {
			return usageErr("--id is required")
		}
		if err := ctx.confirm("Delete access profile " + strings.TrimSpace(*id) + "?"); err != nil {
			return err
		}
		resp, reqErr := client.request(http.MethodDelete, profilePath(), nil, nil, nil)
		if reqErr != nil {
			return reqErr
		}
		if len(resp.body) == 0 {
			return ctx.outputValue(map[string]any{"deleted": true, "id": strings.TrimSpace(*id)})
		}
		return ctx.output(resp)
	case "help", "-h", "--help":
		_, _ = fmt.Fprintln(ctx.stdout, "Usage: h2mp profile list|show --id <id>|create --name <name>|update --id <id> --version <n>|delete --id <id> [--yes]")
		return nil
	default:
		return usageErr("unknown profile subcommand %q", action)
	}
}
