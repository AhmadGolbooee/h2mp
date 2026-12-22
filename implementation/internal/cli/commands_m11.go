package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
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
	case "help", "-h", "--help":
		_, _ = fmt.Fprintln(ctx.stdout, "Usage: h2mp update verify --bundle <dir> --public-key <file> | status | apply (use h2mp-helper upgrade)")
		return nil
	default:
		return usageErr("unknown update subcommand %q", action)
	}
}
