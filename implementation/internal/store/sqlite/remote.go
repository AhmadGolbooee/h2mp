package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

type serverRepo struct{ s *Store }

func (s *Store) Servers() store.ServerRepository { return serverRepo{s: s} }

const serverColumns = `id, tenant_id, name, location, tags, kind, status, desired_generation, observed_generation, core_agent_version, last_seen_at, labels, revoked_at, revoked_reason, decommissioned_at, created_at, updated_at, version`

func scanServer(row interface{ Scan(...any) error }) (domain.Server, error) {
	var out domain.Server
	var tags, labels string
	var lastSeen, revokedAt, decommissionedAt sql.NullString
	var revokedReason, coreAgentVersion sql.NullString
	var created, updated string
	var kind, status string
	if err := row.Scan(&out.ID, &out.TenantID, &out.Name, &out.Location, &tags, &kind, &status,
		&out.DesiredGeneration, &out.ObservedGeneration, &coreAgentVersion, &lastSeen, &labels,
		&revokedAt, &revokedReason, &decommissionedAt, &created, &updated, &out.Version); err != nil {
		return out, store.MapError(err)
	}
	out.Kind = domain.ServerKind(kind)
	out.Status = domain.ServerStatus(status)
	if err := json.Unmarshal([]byte(tags), &out.Tags); err != nil {
		return out, fmt.Errorf("decode server tags: %w", err)
	}
	out.Labels = labels
	var err error
	if out.LastSeenAt, err = nullTimePtr(lastSeen); err != nil {
		return out, err
	}
	if out.RevokedAt, err = nullTimePtr(revokedAt); err != nil {
		return out, err
	}
	if out.DecommissionedAt, err = nullTimePtr(decommissionedAt); err != nil {
		return out, err
	}
	out.RevokedReason = nullStringPtr(revokedReason)
	if coreAgentVersion.Valid {
		out.CoreAgentVersion = coreAgentVersion.String
	}
	if out.CreatedAt, err = parseTS(created); err != nil {
		return out, err
	}
	if out.UpdatedAt, err = parseTS(updated); err != nil {
		return out, err
	}
	if out.Tags == nil {
		out.Tags = []string{}
	}
	return out, nil
}

func (r serverRepo) Create(ctx context.Context, scope domain.TenantScope, server domain.Server) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if server.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "does not match scope")
	}
	if err := server.Validate(); err != nil {
		return err
	}
	tags, err := json.Marshal(server.Tags)
	if err != nil {
		return domain.ValidationError("tags", "invalid")
	}
	_, err = r.s.q().ExecContext(ctx, `INSERT INTO servers
		(id, tenant_id, name, location, tags, kind, status, desired_generation, observed_generation, core_agent_version, last_seen_at, labels, revoked_at, revoked_reason, decommissioned_at, created_at, updated_at, version)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		string(server.ID), string(server.TenantID), server.Name, server.Location, string(tags), string(server.Kind), string(server.Status),
		server.DesiredGeneration, server.ObservedGeneration, nullableString(server.CoreAgentVersion), formatNullableTS(server.LastSeenAt), server.Labels,
		formatNullableTS(server.RevokedAt), nullableStringPtr(server.RevokedReason), formatNullableTS(server.DecommissionedAt),
		formatTS(server.CreatedAt), formatTS(server.UpdatedAt), server.Version)
	return store.MapError(err)
}

func (r serverRepo) Get(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.Server, error) {
	if err := scope.Validate(); err != nil {
		return domain.Server{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+serverColumns+` FROM servers WHERE tenant_id = ? AND id = ?`, string(scope.TenantID), string(id))
	return scanServer(row)
}

func (r serverRepo) GetByName(ctx context.Context, scope domain.TenantScope, name string) (domain.Server, error) {
	if err := scope.Validate(); err != nil {
		return domain.Server{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+serverColumns+` FROM servers WHERE tenant_id = ? AND name = ?`, string(scope.TenantID), strings.TrimSpace(name))
	return scanServer(row)
}

func (r serverRepo) List(ctx context.Context, scope domain.TenantScope, limit int) ([]domain.Server, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 1000 {
		limit = 1000
	}
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+serverColumns+` FROM servers WHERE tenant_id = ? ORDER BY created_at ASC, id ASC LIMIT ?`, string(scope.TenantID), limit)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.Server
	for rows.Next() {
		srv, scanErr := scanServer(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, srv)
	}
	return out, rows.Err()
}

func (r serverRepo) Update(ctx context.Context, scope domain.TenantScope, server domain.Server) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if server.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "does not match scope")
	}
	if err := server.Validate(); err != nil {
		return err
	}
	tags, err := json.Marshal(server.Tags)
	if err != nil {
		return domain.ValidationError("tags", "invalid")
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE servers SET
		name = ?, location = ?, tags = ?, status = ?, desired_generation = ?, observed_generation = ?,
		core_agent_version = ?, last_seen_at = ?, labels = ?, revoked_at = ?, revoked_reason = ?,
		decommissioned_at = ?, updated_at = ?, version = version + 1
		WHERE tenant_id = ? AND id = ? AND version = ?`,
		server.Name, server.Location, string(tags), string(server.Status), server.DesiredGeneration, server.ObservedGeneration,
		nullableString(server.CoreAgentVersion), formatNullableTS(server.LastSeenAt), server.Labels,
		formatNullableTS(server.RevokedAt), nullableStringPtr(server.RevokedReason), formatNullableTS(server.DecommissionedAt),
		formatTS(server.UpdatedAt), string(scope.TenantID), string(server.ID), server.Version)
	if err != nil {
		return store.MapError(err)
	}
	if err := requireAffected(res); err != nil {
		return domain.ConflictError("server changed concurrently")
	}
	return nil
}

// serverCredentialColumns intentionally excludes the raw token; callers never
// receive plaintext enrollment material from the database.
const serverCredentialColumns = `id, tenant_id, server_id, agent_id, kind, token_hash, used_at, cert_serial, cert_fingerprint_sha256, not_before, expires_at, revoked_at, revoked_reason, issued_by, last_used_at, rotated_from, created_at`

type agentCredentialRepo struct{ s *Store }

func (s *Store) AgentCredentials() store.AgentCredentialRepository {
	return agentCredentialRepo{s: s}
}

func scanServerCredential(row interface{ Scan(...any) error }) (domain.ServerCredential, error) {
	var out domain.ServerCredential
	var agentID, tokenHash, certSerial, fingerprint, issuedBy, revokedReason, rotatedFrom sql.NullString
	var usedAt, notBefore, expiresAt, revokedAt, lastUsedAt sql.NullString
	var kind, created string
	if err := row.Scan(&out.ID, &out.TenantID, &out.ServerID, &agentID, &kind, &tokenHash, &usedAt, &certSerial,
		&fingerprint, &notBefore, &expiresAt, &revokedAt, &revokedReason, &issuedBy, &lastUsedAt, &rotatedFrom, &created); err != nil {
		return out, store.MapError(err)
	}
	out.Kind = domain.ServerCredentialKind(kind)
	if agentID.Valid {
		id := domain.ID(agentID.String)
		out.AgentID = &id
	}
	out.TokenHash = nullStringPtrValue(tokenHash)
	out.CertSerial = nullStringPtrValue(certSerial)
	out.CertFingerprintSHA256 = nullStringPtrValue(fingerprint)
	out.IssuedBy = nullStringPtrValue(issuedBy)
	out.RevokedReason = nullStringPtrValue(revokedReason)
	if rotatedFrom.Valid {
		id := domain.ID(rotatedFrom.String)
		out.RotatedFrom = &id
	}
	var err error
	if out.UsedAt, err = nullTimePtr(usedAt); err != nil {
		return out, err
	}
	if out.NotBefore, err = nullTimePtr(notBefore); err != nil {
		return out, err
	}
	if out.ExpiresAt, err = nullTimePtr(expiresAt); err != nil {
		return out, err
	}
	if out.RevokedAt, err = nullTimePtr(revokedAt); err != nil {
		return out, err
	}
	if out.LastUsedAt, err = nullTimePtr(lastUsedAt); err != nil {
		return out, err
	}
	if out.CreatedAt, err = parseTS(created); err != nil {
		return out, err
	}
	return out, nil
}

func nullStringPtrValue(v sql.NullString) *string {
	if !v.Valid {
		return nil
	}
	s := v.String
	return &s
}

func (r agentCredentialRepo) CreateEnrollmentToken(ctx context.Context, scope domain.TenantScope, cred domain.ServerCredential) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if cred.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "does not match scope")
	}
	if err := cred.Validate(); err != nil {
		return err
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO server_credentials
		(id, tenant_id, server_id, agent_id, kind, token_hash, used_at, cert_serial, cert_fingerprint_sha256, not_before, expires_at, revoked_at, revoked_reason, issued_by, last_used_at, rotated_from, created_at)
		VALUES (?, ?, ?, NULL, ?, ?, NULL, NULL, NULL, NULL, ?, NULL, NULL, ?, NULL, NULL, ?)`,
		string(cred.ID), string(cred.TenantID), string(cred.ServerID), string(cred.Kind), nullableStringPtr(cred.TokenHash),
		formatNullableTS(cred.ExpiresAt), nullableStringPtr(cred.IssuedBy), formatTS(cred.CreatedAt))
	return store.MapError(err)
}

func (r agentCredentialRepo) GetByTokenHash(ctx context.Context, tokenHash string) (domain.ServerCredential, error) {
	row := r.s.q().QueryRowContext(ctx, `SELECT `+serverCredentialColumns+` FROM server_credentials WHERE token_hash = ?`, strings.TrimSpace(tokenHash))
	return scanServerCredential(row)
}

func (r agentCredentialRepo) ConsumeEnrollmentToken(ctx context.Context, scope domain.TenantScope, id domain.ID, usedAt time.Time) (bool, error) {
	if err := scope.Validate(); err != nil {
		return false, err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE server_credentials SET used_at = ? WHERE tenant_id = ? AND id = ? AND kind = 'enrollment_token' AND used_at IS NULL`, formatTS(usedAt), string(scope.TenantID), string(id))
	if err != nil {
		return false, store.MapError(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, store.MapError(err)
	}
	return n == 1, nil
}

func (r agentCredentialRepo) GetByID(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.ServerCredential, error) {
	if err := scope.Validate(); err != nil {
		return domain.ServerCredential{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+serverCredentialColumns+` FROM server_credentials WHERE tenant_id = ? AND id = ?`, string(scope.TenantID), string(id))
	return scanServerCredential(row)
}

func (r agentCredentialRepo) GetByFingerprint(ctx context.Context, scope domain.TenantScope, fingerprintSHA256 string) (domain.ServerCredential, error) {
	if err := scope.Validate(); err != nil {
		return domain.ServerCredential{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+serverCredentialColumns+` FROM server_credentials WHERE tenant_id = ? AND cert_fingerprint_sha256 = ?`, string(scope.TenantID), strings.ToLower(strings.TrimSpace(fingerprintSHA256)))
	return scanServerCredential(row)
}

func (r agentCredentialRepo) ListByServer(ctx context.Context, scope domain.TenantScope, serverID domain.ID) ([]domain.ServerCredential, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+serverCredentialColumns+` FROM server_credentials WHERE tenant_id = ? AND server_id = ? ORDER BY created_at DESC, id DESC`, string(scope.TenantID), string(serverID))
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.ServerCredential
	for rows.Next() {
		cred, scanErr := scanServerCredential(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, cred)
	}
	return out, rows.Err()
}

func (r agentCredentialRepo) CreateClientCertificate(ctx context.Context, scope domain.TenantScope, cred domain.ServerCredential) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if cred.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "does not match scope")
	}
	if err := cred.Validate(); err != nil {
		return err
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO server_credentials
		(id, tenant_id, server_id, agent_id, kind, token_hash, used_at, cert_serial, cert_fingerprint_sha256, not_before, expires_at, revoked_at, revoked_reason, issued_by, last_used_at, rotated_from, created_at)
		VALUES (?, ?, ?, ?, ?, NULL, NULL, ?, ?, ?, ?, NULL, NULL, ?, NULL, ?, ?)`,
		string(cred.ID), string(cred.TenantID), string(cred.ServerID), nullableIDPtr(cred.AgentID), string(cred.Kind),
		nullableStringPtr(cred.CertSerial), nullableStringPtr(cred.CertFingerprintSHA256),
		formatNullableTS(cred.NotBefore), formatNullableTS(cred.ExpiresAt), nullableStringPtr(cred.IssuedBy),
		nullableIDPtr(cred.RotatedFrom), formatTS(cred.CreatedAt))
	return store.MapError(err)
}

func (r agentCredentialRepo) MarkUsed(ctx context.Context, scope domain.TenantScope, id domain.ID, usedAt time.Time) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE server_credentials SET last_used_at = ? WHERE tenant_id = ? AND id = ?`, formatTS(usedAt), string(scope.TenantID), string(id))
	if err != nil {
		return store.MapError(err)
	}
	return requireAffected(res)
}

func (r agentCredentialRepo) SetExpiry(ctx context.Context, scope domain.TenantScope, id domain.ID, expiresAt time.Time) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE server_credentials SET expires_at = ? WHERE tenant_id = ? AND id = ?`, formatTS(expiresAt), string(scope.TenantID), string(id))
	if err != nil {
		return store.MapError(err)
	}
	return requireAffected(res)
}

func (r agentCredentialRepo) Revoke(ctx context.Context, scope domain.TenantScope, id domain.ID, revokedAt time.Time, reason string) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE server_credentials SET revoked_at = ?, revoked_reason = ? WHERE tenant_id = ? AND id = ? AND revoked_at IS NULL`, formatTS(revokedAt), strings.TrimSpace(reason), string(scope.TenantID), string(id))
	if err != nil {
		return store.MapError(err)
	}
	return requireAffected(res)
}

func (r agentCredentialRepo) RevokeAllForServer(ctx context.Context, scope domain.TenantScope, serverID domain.ID, revokedAt time.Time, reason string) (int64, error) {
	if err := scope.Validate(); err != nil {
		return 0, err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE server_credentials SET revoked_at = ?, revoked_reason = ? WHERE tenant_id = ? AND server_id = ? AND revoked_at IS NULL`, formatTS(revokedAt), strings.TrimSpace(reason), string(scope.TenantID), string(serverID))
	if err != nil {
		return 0, store.MapError(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, store.MapError(err)
	}
	return n, nil
}

func (r agentCredentialRepo) CreateAgent(ctx context.Context, scope domain.TenantScope, serverID, agentID domain.ID, protocolVersion, agentVersion, osName, arch string, capabilities []string, at time.Time) (domain.LocalAgent, error) {
	if err := scope.Validate(); err != nil {
		return domain.LocalAgent{}, err
	}
	if capabilities == nil {
		capabilities = []string{}
	}
	caps, err := json.Marshal(capabilities)
	if err != nil {
		return domain.LocalAgent{}, domain.ValidationError("capabilities", "invalid")
	}
	var out domain.LocalAgent
	err = r.s.WithTx(ctx, func(txStore store.Store) error {
		tx := txStore.(*Store)
		var kind string
		if err := tx.q().QueryRowContext(ctx, `SELECT kind FROM servers WHERE tenant_id = ? AND id = ?`, string(scope.TenantID), string(serverID)).Scan(&kind); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return domain.NotFoundError("server not found")
			}
			return store.MapError(err)
		}
		if kind != string(domain.ServerKindRemote) {
			return domain.ConflictError("only a remote server can be enrolled")
		}
		var existing string
		if err := tx.q().QueryRowContext(ctx, `SELECT id FROM server_agents WHERE tenant_id = ? AND server_id = ?`, string(scope.TenantID), string(serverID)).Scan(&existing); err == nil {
			return domain.ConflictError("server already has an Agent identity")
		} else if !errors.Is(err, sql.ErrNoRows) {
			return store.MapError(err)
		}
		if _, err := tx.q().ExecContext(ctx, `INSERT INTO server_agents
			(id, tenant_id, server_id, status, protocol_version, agent_version, capabilities, last_heartbeat_at, clock_offset_ms, buffer_depth_bytes, os, arch, created_at, updated_at)
			VALUES (?, ?, ?, 'pending', ?, ?, ?, NULL, NULL, 0, ?, ?, ?, ?)`,
			string(agentID), string(scope.TenantID), string(serverID), protocolVersion, agentVersion, string(caps), osName, arch, formatTS(at), formatTS(at)); err != nil {
			return store.MapError(err)
		}
		row := tx.q().QueryRowContext(ctx, `SELECT `+localAgentColumns+` FROM servers s JOIN server_agents a ON a.server_id = s.id AND a.tenant_id = s.tenant_id WHERE s.tenant_id = ? AND s.id = ?`, string(scope.TenantID), string(serverID))
		var scanErr error
		out, scanErr = scanLocalAgent(row)
		return scanErr
	})
	return out, err
}

type remoteLifecycleRepo struct{ s *Store }

func (s *Store) RemoteLifecycle() store.RemoteLifecycleRepository {
	return remoteLifecycleRepo{s: s}
}

func (r remoteLifecycleRepo) Create(ctx context.Context, scope domain.TenantScope, record domain.RemoteLifecycleRecord) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if record.TenantID == "" {
		record.TenantID = scope.TenantID
	}
	if record.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "record tenant does not match scope")
	}
	if err := record.Validate(); err != nil {
		return err
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO remote_lifecycle_records
		(tenant_id, kind, id, status, payload, created_at, updated_at, version)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		string(record.TenantID), record.Kind, record.ID, record.Status, record.Payload,
		formatTS(record.CreatedAt), formatTS(record.UpdatedAt), record.Version)
	return store.MapError(err)
}

func (r remoteLifecycleRepo) Get(ctx context.Context, scope domain.TenantScope, kind, id string) (domain.RemoteLifecycleRecord, error) {
	if err := scope.Validate(); err != nil {
		return domain.RemoteLifecycleRecord{}, err
	}
	var out domain.RemoteLifecycleRecord
	var created, updated string
	row := r.s.q().QueryRowContext(ctx, `SELECT tenant_id, kind, id, status, payload, created_at, updated_at, version
		FROM remote_lifecycle_records WHERE tenant_id = ? AND kind = ? AND id = ?`,
		string(scope.TenantID), strings.TrimSpace(kind), strings.TrimSpace(id))
	if err := row.Scan(&out.TenantID, &out.Kind, &out.ID, &out.Status, &out.Payload, &created, &updated, &out.Version); err != nil {
		return out, store.MapError(err)
	}
	var err error
	if out.CreatedAt, err = parseTS(created); err != nil {
		return out, err
	}
	if out.UpdatedAt, err = parseTS(updated); err != nil {
		return out, err
	}
	return out, nil
}

func (r remoteLifecycleRepo) Update(ctx context.Context, scope domain.TenantScope, record domain.RemoteLifecycleRecord) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if record.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "record tenant does not match scope")
	}
	if err := record.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE remote_lifecycle_records
		SET status = ?, payload = ?, updated_at = ?, version = version + 1
		WHERE tenant_id = ? AND kind = ? AND id = ? AND version = ?`,
		record.Status, record.Payload, formatTS(record.UpdatedAt),
		string(scope.TenantID), record.Kind, record.ID, record.Version)
	if err != nil {
		return store.MapError(err)
	}
	if err := requireAffected(res); err != nil {
		return domain.ConflictError("remote lifecycle record changed concurrently")
	}
	return nil
}

func (r remoteLifecycleRepo) ListAll(ctx context.Context, scope domain.TenantScope, kind string) ([]domain.RemoteLifecycleRecord, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	query := `SELECT tenant_id, kind, id, status, payload, created_at, updated_at, version
		FROM remote_lifecycle_records WHERE tenant_id = ?`
	args := []any{string(scope.TenantID)}
	if strings.TrimSpace(kind) != "" {
		query += ` AND kind = ?`
		args = append(args, strings.TrimSpace(kind))
	}
	query += ` ORDER BY updated_at DESC, id DESC`
	rows, err := r.s.q().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.RemoteLifecycleRecord
	for rows.Next() {
		var item domain.RemoteLifecycleRecord
		var created, updated string
		if err := rows.Scan(&item.TenantID, &item.Kind, &item.ID, &item.Status, &item.Payload, &created, &updated, &item.Version); err != nil {
			return nil, store.MapError(err)
		}
		if item.CreatedAt, err = parseTS(created); err != nil {
			return nil, err
		}
		if item.UpdatedAt, err = parseTS(updated); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r remoteLifecycleRepo) List(ctx context.Context, scope domain.TenantScope, kind string, limit int) ([]domain.RemoteLifecycleRecord, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	query := `SELECT tenant_id, kind, id, status, payload, created_at, updated_at, version
		FROM remote_lifecycle_records WHERE tenant_id = ?`
	args := []any{string(scope.TenantID)}
	if strings.TrimSpace(kind) != "" {
		query += ` AND kind = ?`
		args = append(args, strings.TrimSpace(kind))
	}
	query += ` ORDER BY updated_at DESC, id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := r.s.q().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.RemoteLifecycleRecord
	for rows.Next() {
		var item domain.RemoteLifecycleRecord
		var created, updated string
		if err := rows.Scan(&item.TenantID, &item.Kind, &item.ID, &item.Status, &item.Payload, &created, &updated, &item.Version); err != nil {
			return nil, store.MapError(err)
		}
		if item.CreatedAt, err = parseTS(created); err != nil {
			return nil, err
		}
		if item.UpdatedAt, err = parseTS(updated); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}
