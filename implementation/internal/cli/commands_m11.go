package cli

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"

	"h2mp.local/h2mp/internal/install"
)

func readBackupRecoveryKey(ctx *commandContext, purpose, envName string, fd int, useStdin, required bool) (string, error) {
	if envName != "" || fd > 0 || useStdin {
		return readSecret(ctx.stderr, purpose, envName, fd, useStdin, required)
	}
	if required {
		return readSecret(ctx.stderr, purpose, "", 0, false, true)
	}
	return "", nil
}

func runBackup(ctx *commandContext, args []string) error {
	if len(args) == 0 {
		return usageErr("backup requires a subcommand: list, show, create, verify, preview, restore, delete, restore-history")
	}
	action := args[0]
	fs := newFlagSet(ctx, "backup "+action)
	id := fs.String("id", "", "backup id")
	scope := fs.String("scope", "control_plane", "backup scope")
	status := fs.String("status", "", "status filter")
	limit := fs.Int("limit", 0, "limit")
	recoveryEnv := fs.String("recovery-key-env", "", "environment variable containing the backup recovery key")
	recoveryFD := fs.Int("recovery-key-fd", 0, "file descriptor containing the backup recovery key")
	recoveryStdin := fs.Bool("recovery-key-stdin", false, "read the backup recovery key from stdin")
	confirm := fs.String("confirm", "", "exact confirmation text for restore (RESTORE <backup-id>)")
	serverID := fs.String("server-id", "", "remote server id for node backup operations")
	if err := parseFlags(fs, args[1:]); err != nil {
		return err
	}
	if err := ensureNoArgs(fs, "backup "+action); err != nil {
		return err
	}
	client, err := ctx.client()
	if err != nil {
		return err
	}
	backupPath := func() string { return "/api/v1/backups/" + url.PathEscape(strings.TrimSpace(*id)) }
	requireID := func() error {
		if strings.TrimSpace(*id) == "" {
			return usageErr("--id is required")
		}
		return nil
	}
	switch action {
	case "list", "ls":
		q := queryValues()
		setNonEmpty(q, "scope", *scope)
		setNonEmpty(q, "status", *status)
		if *limit > 0 {
			q.Set("limit", fmt.Sprintf("%d", *limit))
		}
		resp, reqErr := client.request(http.MethodGet, "/api/v1/backups", q, nil, nil)
		if reqErr != nil {
			return reqErr
		}
		return ctx.output(resp)
	case "show", "get":
		if err := requireID(); err != nil {
			return err
		}
		resp, reqErr := client.request(http.MethodGet, backupPath(), nil, nil, nil)
		if reqErr != nil {
			return reqErr
		}
		return ctx.output(resp)
	case "create":
		key, keyErr := readBackupRecoveryKey(ctx, "Backup recovery key", *recoveryEnv, *recoveryFD, *recoveryStdin, true)
		if keyErr != nil {
			return usageErr("%v", keyErr)
		}
		body := map[string]any{"scope": strings.TrimSpace(*scope), "recovery_key": key}
		resp, reqErr := client.request(http.MethodPost, "/api/v1/backups", nil, body, nil)
		if reqErr != nil {
			return reqErr
		}
		return ctx.output(resp)
	case "verify":
		if err := requireID(); err != nil {
			return err
		}
		key, keyErr := readBackupRecoveryKey(ctx, "Backup recovery key", *recoveryEnv, *recoveryFD, *recoveryStdin, false)
		if keyErr != nil {
			return usageErr("%v", keyErr)
		}
		body := map[string]any{}
		if key != "" {
			body["recovery_key"] = key
		}
		resp, reqErr := client.request(http.MethodPost, backupPath()+"/verify", nil, body, nil)
		if reqErr != nil {
			return reqErr
		}
		return ctx.output(resp)
	case "preview":
		if err := requireID(); err != nil {
			return err
		}
		key, keyErr := readBackupRecoveryKey(ctx, "Backup recovery key", *recoveryEnv, *recoveryFD, *recoveryStdin, false)
		if keyErr != nil {
			return usageErr("%v", keyErr)
		}
		body := map[string]any{}
		if key != "" {
			body["recovery_key"] = key
		}
		resp, reqErr := client.request(http.MethodPost, backupPath()+"/restore/preview", nil, body, nil)
		if reqErr != nil {
			return reqErr
		}
		return ctx.output(resp)
	case "restore":
		if err := requireID(); err != nil {
			return err
		}
		expected := "RESTORE " + strings.TrimSpace(*id)
		if strings.TrimSpace(*confirm) != expected {
			return usageErr("restore requires --confirm %q (isolated restore workspace; live DB is not overwritten)", expected)
		}
		key, keyErr := readBackupRecoveryKey(ctx, "Backup recovery key", *recoveryEnv, *recoveryFD, *recoveryStdin, false)
		if keyErr != nil {
			return usageErr("%v", keyErr)
		}
		body := map[string]any{"confirmation": expected}
		if key != "" {
			body["recovery_key"] = key
		}
		resp, reqErr := client.request(http.MethodPost, backupPath()+"/restore", nil, body, nil)
		if reqErr != nil {
			return reqErr
		}
		return ctx.output(resp)
	case "delete":
		if err := requireID(); err != nil {
			return err
		}
		if err := ctx.confirm("Delete backup archive metadata and file " + strings.TrimSpace(*id) + "?"); err != nil {
			return err
		}
		resp, reqErr := client.request(http.MethodDelete, backupPath(), nil, nil, nil)
		if reqErr != nil {
			return reqErr
		}
		if len(resp.body) == 0 {
			return ctx.outputValue(map[string]any{"deleted": true, "id": strings.TrimSpace(*id)})
		}
		return ctx.output(resp)
	case "restore-history":
		q := queryValues()
		if *limit > 0 {
			q.Set("limit", fmt.Sprintf("%d", *limit))
		}
		setNonEmpty(q, "status", *status)
		resp, reqErr := client.request(http.MethodGet, "/api/v1/restore-operations", q, nil, nil)
		if reqErr != nil {
			return reqErr
		}
		return ctx.output(resp)
	case "create-remote":
		if strings.TrimSpace(*serverID) == "" {
			return usageErr("--server-id is required")
		}
		resp, reqErr := client.request(http.MethodPost, "/api/v1/servers/"+url.PathEscape(strings.TrimSpace(*serverID))+"/backups", nil, map[string]any{}, nil)
		if reqErr != nil {
			return reqErr
		}
		return ctx.output(resp)
	case "list-remote":
		if strings.TrimSpace(*serverID) == "" {
			return usageErr("--server-id is required")
		}
		q := queryValues()
		if *limit > 0 {
			q.Set("limit", fmt.Sprintf("%d", *limit))
		}
		resp, reqErr := client.request(http.MethodGet, "/api/v1/servers/"+url.PathEscape(strings.TrimSpace(*serverID))+"/backups", q, nil, nil)
		if reqErr != nil {
			return reqErr
		}
		return ctx.output(resp)
	case "restore-remote":
		if err := requireID(); err != nil {
			return err
		}
		expected := "RESTORE " + strings.TrimSpace(*id)
		if strings.TrimSpace(*confirm) != expected {
			return usageErr("remote restore requires --confirm %q", expected)
		}
		body := map[string]any{"confirmation": expected}
		resp, reqErr := client.request(http.MethodPost, backupPath()+"/restore-remote", nil, body, nil)
		if reqErr != nil {
			return reqErr
		}
		return ctx.output(resp)
	default:
		return usageErr("unknown backup subcommand %q", action)
	}
}

// runRestore is the local break-glass offline restore-to-DB workflow. It
// refuses to run while H2MP services are active.
func runRestore(ctx *commandContext, args []string) error {
	fs := newFlagSet(ctx, "restore")
	backupPath := fs.String("backup", "", "encrypted .h2mpbak archive path")
	dbPath := fs.String("db", install.DefaultDBPath, "target SQLite database path")
	masterKey := fs.String("master-key", install.DefaultMasterKeyPath, "master key file path (required for automated archives and DB secret decryption)")
	recoveryEnv := fs.String("recovery-key-env", "", "environment variable containing the backup recovery key")
	recoveryFD := fs.Int("recovery-key-fd", 0, "file descriptor containing the backup recovery key")
	recoveryStdin := fs.Bool("recovery-key-stdin", false, "read the backup recovery key from stdin")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if err := ensureNoArgs(fs, "restore"); err != nil {
		return err
	}
	if strings.TrimSpace(*backupPath) == "" {
		return usageErr("--backup is required")
	}
	if err := ctx.confirm("Restore backup into the offline database " + strings.TrimSpace(*dbPath) + "? Existing database will be preserved under a timestamped name."); err != nil {
		return err
	}
	key, keyErr := readBackupRecoveryKey(ctx, "Backup recovery key", *recoveryEnv, *recoveryFD, *recoveryStdin, false)
	if keyErr != nil {
		return usageErr("%v", keyErr)
	}
	opts := install.DefaultOptions()
	opts.BackupPath = strings.TrimSpace(*backupPath)
	opts.DBPath = strings.TrimSpace(*dbPath)
	opts.MasterKeyPath = strings.TrimSpace(*masterKey)
	opts.RecoveryKey = key
	result, err := install.RestoreOffline(context.Background(), opts)
	if err != nil {
		return &cliError{message: fmt.Sprintf("offline restore failed: %v", err), exit: 1}
	}
	return ctx.outputValue(result)
}

func runUpdate(ctx *commandContext, args []string) error {
	if len(args) == 0 {
		return usageErr("update requires a subcommand: verify, status, apply")
	}
	action := args[0]
	switch action {
	case "verify":
		fs := newFlagSet(ctx, "update verify")
		bundle := fs.String("bundle", "", "release bundle directory")
		publicKey := fs.String("public-key", "", "trusted release public key file")
		if err := parseFlags(fs, args[1:]); err != nil {
			return err
		}
		if err := ensureNoArgs(fs, "update verify"); err != nil {
			return err
		}
		if strings.TrimSpace(*bundle) == "" || strings.TrimSpace(*publicKey) == "" {
			return usageErr("--bundle and --public-key are required")
		}
		verified, err := install.VerifyBundle(strings.TrimSpace(*bundle), strings.TrimSpace(*publicKey))
		if err != nil {
			return &cliError{message: fmt.Sprintf("release verification failed: %v", err), exit: 1}
		}
		return ctx.outputValue(map[string]any{
			"ok": true, "version": verified.Manifest.Version, "commit": verified.Manifest.Commit,
			"os": verified.Manifest.OS, "arch": verified.Manifest.Arch,
			"manifest_sha256": verified.ManifestHash, "core_sha256": verified.Manifest.CoreSHA256,
			"artifacts": len(verified.Artifacts),
		})
	case "status":
		fs := newFlagSet(ctx, "update status")
		if err := parseFlags(fs, args[1:]); err != nil {
			return err
		}
		if err := ensureNoArgs(fs, "update status"); err != nil {
			return err
		}
		client, err := ctx.client()
		if err != nil {
			return err
		}
		resp, err := client.request(http.MethodGet, "/api/v1/system/info", nil, nil, nil)
		if err != nil {
			return err
		}
		var info map[string]any
		if json.Unmarshal(resp.body, &info) == nil {
			out := map[string]any{"installed_version": info["version"], "build": info["build"], "schema_version": info["schema_version"], "deployment_mode": info["deployment_mode"]}
			return ctx.outputValue(out)
		}
		return ctx.output(resp)
	case "apply":
		return usageErr("update apply is a privileged local operation: run `sudo h2mp-helper upgrade --bundle <dir> --public-key <key>`")
	case "upload-bundle":
		fs := newFlagSet(ctx, "update upload-bundle")
		archivePath := fs.String("archive", "", "signed Agent-only release .tar.gz")
		pubHex := fs.String("public-key-hex", "", "trusted Ed25519 release public key hex")
		if err := parseFlags(fs, args[1:]); err != nil {
			return err
		}
		if err := ensureNoArgs(fs, "update upload-bundle"); err != nil {
			return err
		}
		if strings.TrimSpace(*archivePath) == "" || strings.TrimSpace(*pubHex) == "" {
			return usageErr("--archive and --public-key-hex are required")
		}
		info, statErr := os.Stat(strings.TrimSpace(*archivePath))
		if statErr != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > 64*1024*1024 {
			return usageErr("archive must be a regular file up to 64 MiB")
		}
		raw, readErr := os.ReadFile(strings.TrimSpace(*archivePath))
		if readErr != nil {
			return &cliError{message: "read update archive failed", exit: 1}
		}
		client, err := ctx.client()
		if err != nil {
			return err
		}
		body := map[string]any{
			"public_key_hex": strings.TrimSpace(*pubHex),
			"archive_base64": base64.StdEncoding.EncodeToString(raw),
		}
		resp, reqErr := client.request(http.MethodPost, "/api/v1/updates/bundles", nil, body, nil)
		if reqErr != nil {
			return reqErr
		}
		return ctx.output(resp)
	case "bundles":
		fs := newFlagSet(ctx, "update bundles")
		limit := fs.Int("limit", 50, "limit")
		if err := parseFlags(fs, args[1:]); err != nil {
			return err
		}
		if err := ensureNoArgs(fs, "update bundles"); err != nil {
			return err
		}
		client, err := ctx.client()
		if err != nil {
			return err
		}
		q := queryValues()
		q.Set("limit", fmt.Sprintf("%d", *limit))
		resp, reqErr := client.request(http.MethodGet, "/api/v1/updates/bundles", q, nil, nil)
		if reqErr != nil {
			return reqErr
		}
		return ctx.output(resp)
	case "plan":
		fs := newFlagSet(ctx, "update plan")
		artifactID := fs.String("artifact-id", "", "uploaded artifact id")
		canaryPercent := fs.Int("canary-percent", 10, "percentage wave size")
		healthGate := fs.Int("health-gate-seconds", 300, "health gate timeout")
		serverIDs := fs.String("server-ids", "", "comma-separated server ids (default all active remote agents)")
		if err := parseFlags(fs, args[1:]); err != nil {
			return err
		}
		if err := ensureNoArgs(fs, "update plan"); err != nil {
			return err
		}
		if strings.TrimSpace(*artifactID) == "" {
			return usageErr("--artifact-id is required")
		}
		body := map[string]any{"artifact_id": strings.TrimSpace(*artifactID), "canary_percent": *canaryPercent, "health_gate_seconds": *healthGate}
		if values := splitCSV(*serverIDs); len(values) > 0 {
			body["server_ids"] = values
		}
		client, err := ctx.client()
		if err != nil {
			return err
		}
		resp, reqErr := client.request(http.MethodPost, "/api/v1/updates/plans", nil, body, nil)
		if reqErr != nil {
			return reqErr
		}
		return ctx.output(resp)
	case "plans":
		fs := newFlagSet(ctx, "update plans")
		limit := fs.Int("limit", 50, "limit")
		if err := parseFlags(fs, args[1:]); err != nil {
			return err
		}
		if err := ensureNoArgs(fs, "update plans"); err != nil {
			return err
		}
		client, err := ctx.client()
		if err != nil {
			return err
		}
		q := queryValues()
		q.Set("limit", fmt.Sprintf("%d", *limit))
		resp, reqErr := client.request(http.MethodGet, "/api/v1/updates/plans", q, nil, nil)
		if reqErr != nil {
			return reqErr
		}
		return ctx.output(resp)
	case "plan-status":
		fs := newFlagSet(ctx, "update plan-status")
		id := fs.String("id", "", "update plan id")
		if err := parseFlags(fs, args[1:]); err != nil {
			return err
		}
		if err := ensureNoArgs(fs, "update plan-status"); err != nil {
			return err
		}
		if strings.TrimSpace(*id) == "" {
			return usageErr("--id is required")
		}
		client, err := ctx.client()
		if err != nil {
			return err
		}
		resp, reqErr := client.request(http.MethodGet, "/api/v1/updates/plans/"+url.PathEscape(strings.TrimSpace(*id)), nil, nil, nil)
		if reqErr != nil {
			return reqErr
		}
		return ctx.output(resp)
	case "plan-abort":
		fs := newFlagSet(ctx, "update plan-abort")
		id := fs.String("id", "", "update plan id")
		reason := fs.String("reason", "operator_abort", "abort reason")
		if err := parseFlags(fs, args[1:]); err != nil {
			return err
		}
		if err := ensureNoArgs(fs, "update plan-abort"); err != nil {
			return err
		}
		if strings.TrimSpace(*id) == "" {
			return usageErr("--id is required")
		}
		client, err := ctx.client()
		if err != nil {
			return err
		}
		resp, reqErr := client.request(http.MethodPost, "/api/v1/updates/plans/"+url.PathEscape(strings.TrimSpace(*id))+"/abort", nil, map[string]any{"reason": strings.TrimSpace(*reason)}, nil)
		if reqErr != nil {
			return reqErr
		}
		return ctx.output(resp)
	case "help", "-h", "--help":
		_, _ = fmt.Fprintln(ctx.stdout, "Usage: h2mp update verify|status|apply | upload-bundle|bundles|plan|plans|plan-status|plan-abort")
		return nil
	default:
		return usageErr("unknown update subcommand %q", action)
	}
}
