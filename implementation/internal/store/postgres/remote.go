package postgres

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
	var lastSeen, revokedAt, decommissionedAt sql.NullTime
	var revokedReason, coreAgentVersion sql.NullString
	var kind, status string
	if err := row.Scan(&out.ID, &out.TenantID, &out.Name, &out.Location, &tags, &kind, &status,
		&out.DesiredGeneration, &out.ObservedGeneration, &coreAgentVersion, &lastSeen, &labels,
		&revokedAt, &revokedReason, &decommissionedAt, &out.CreatedAt, &out.UpdatedAt, &out.Version); err != nil {
		return out, store.MapError(err)
	}
	out.Kind = domain.ServerKind(kind)
	out.Status = domain.ServerStatus(status)
	if err := json.Unmarshal([]byte(tags), &out.Tags); err != nil {
		return out, fmt.Errorf("decode server tags: %w", err)
	}
	out.Labels = labels
	out.LastSeenAt = pgNullTimePtr(lastSeen)
	out.RevokedAt = pgNullTimePtr(revokedAt)
	out.DecommissionedAt = pgNullTimePtr(decommissionedAt)
	out.RevokedReason = pgNullStringPtr(revokedReason)
	if coreAgentVersion.Valid {
		out.CoreAgentVersion = coreAgentVersion.String
	}
	out.CreatedAt = out.CreatedAt.UTC()
	out.UpdatedAt = out.UpdatedAt.UTC()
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
		VALUES ($1,$2,$3,$4,$5::jsonb,$6,$7,$8,$9,$10,$11,$12::jsonb,$13,$14,$15,$16,$17,$18)`,
		string(server.ID), string(server.TenantID), server.Name, server.Location, string(tags), string(server.Kind), string(server.Status),
		server.DesiredGeneration, server.ObservedGeneration, pgStringValue(server.CoreAgentVersion), pgTimePtr(server.LastSeenAt), server.Labels,
		pgTimePtr(server.RevokedAt), pgStringValuePtr(server.RevokedReason), pgTimePtr(server.DecommissionedAt),
		server.CreatedAt.UTC(), server.UpdatedAt.UTC(), server.Version)
	return store.MapError(err)
}

func pgStringValue(v string) any {
	if strings.TrimSpace(v) == "" {
		return nil
	}
	return v
}

func pgStringValuePtr(v *string) any {
	if v == nil {
		return nil
	}
	return *v
}

func (r serverRepo) Get(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.Server, error) {
	if err := scope.Validate(); err != nil {
		return domain.Server{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+serverColumns+` FROM servers WHERE tenant_id = $1 AND id = $2`, string(scope.TenantID), string(id))
	return scanServer(row)
}

func (r serverRepo) GetByName(ctx context.Context, scope domain.TenantScope, name string) (domain.Server, error) {
	if err := scope.Validate(); err != nil {
		return domain.Server{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+serverColumns+` FROM servers WHERE tenant_id = $1 AND name = $2`, string(scope.TenantID), strings.TrimSpace(name))
	return scanServer(row)
}

func (r serverRepo) List(ctx context.Context, scope domain.TenantScope, limit int) ([]domain.Server, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 1000 {
		limit = 1000
	}
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+serverColumns+` FROM servers WHERE tenant_id = $1 ORDER BY created_at ASC, id ASC LIMIT $2`, string(scope.TenantID), limit)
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
		name = $1, location = $2, tags = $3::jsonb, status = $4, desired_generation = $5, observed_generation = $6,
		core_agent_version = $7, last_seen_at = $8, labels = $9::jsonb, revoked_at = $10, revoked_reason = $11,
		decommissioned_at = $12, updated_at = $13, version = version + 1
		WHERE tenant_id = $14 AND id = $15 AND version = $16`,
		server.Name, server.Location, string(tags), string(server.Status), server.DesiredGeneration, server.ObservedGeneration,
		pgStringValue(server.CoreAgentVersion), pgTimePtr(server.LastSeenAt), server.Labels,
		pgTimePtr(server.RevokedAt), pgStringValuePtr(server.RevokedReason), pgTimePtr(server.DecommissionedAt),
		server.UpdatedAt.UTC(), string(scope.TenantID), string(server.ID), server.Version)
	if err != nil {
		return store.MapError(err)
	}
	if err := requireAffected(res); err != nil {
		return domain.ConflictError("server changed concurrently")
	}
	return nil
}

const serverCredentialColumns = `id, tenant_id, server_id, agent_id, kind, token_hash, used_at, cert_serial, cert_fingerprint_sha256, not_before, expires_at, revoked_at, revoked_reason, issued_by, last_used_at, rotated_from, created_at`

type agentCredentialRepo struct{ s *Store }

func (s *Store) AgentCredentials() store.AgentCredentialRepository {
	return agentCredentialRepo{s: s}
}

func scanServerCredential(row interface{ Scan(...any) error }) (domain.ServerCredential, error) {
	var out domain.ServerCredential
	var agentID, tokenHash, certSerial, fingerprint, issuedBy, revokedReason, rotatedFrom sql.NullString
	var usedAt, notBefore, expiresAt, revokedAt, lastUsedAt sql.NullTime
	var kind string
	if err := row.Scan(&out.ID, &out.TenantID, &out.ServerID, &agentID, &kind, &tokenHash, &usedAt, &certSerial,
		&fingerprint, &notBefore, &expiresAt, &revokedAt, &revokedReason, &issuedBy, &lastUsedAt, &rotatedFrom, &out.CreatedAt); err != nil {
		return out, store.MapError(err)
	}
	out.Kind = domain.ServerCredentialKind(kind)
	if agentID.Valid {
		id := domain.ID(agentID.String)
		out.AgentID = &id
	}
	out.TokenHash = pgNullStringPtr(tokenHash)
	out.CertSerial = pgNullStringPtr(certSerial)
	out.CertFingerprintSHA256 = pgNullStringPtr(fingerprint)
	out.IssuedBy = pgNullStringPtr(issuedBy)
	out.RevokedReason = pgNullStringPtr(revokedReason)
	if rotatedFrom.Valid {
		id := domain.ID(rotatedFrom.String)
		out.RotatedFrom = &id
	}
	out.UsedAt = pgNullTimePtr(usedAt)
	out.NotBefore = pgNullTimePtr(notBefore)
	out.ExpiresAt = pgNullTimePtr(expiresAt)
	out.RevokedAt = pgNullTimePtr(revokedAt)
	out.LastUsedAt = pgNullTimePtr(lastUsedAt)
	out.CreatedAt = out.CreatedAt.UTC()
	return out, nil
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
		VALUES ($1,$2,$3,NULL,$4,$5,NULL,NULL,NULL,NULL,$6,NULL,NULL,$7,NULL,NULL,$8)`,
		string(cred.ID), string(cred.TenantID), string(cred.ServerID), string(cred.Kind), pgStringValuePtr(cred.TokenHash),
		pgTimePtr(cred.ExpiresAt), pgStringValuePtr(cred.IssuedBy), cred.CreatedAt.UTC())
	return store.MapError(err)
}

func (r agentCredentialRepo) GetByTokenHash(ctx context.Context, tokenHash string) (domain.ServerCredential, error) {
	row := r.s.q().QueryRowContext(ctx, `SELECT `+serverCredentialColumns+` FROM server_credentials WHERE token_hash = $1`, strings.TrimSpace(tokenHash))
	return scanServerCredential(row)
}

func (r agentCredentialRepo) ConsumeEnrollmentToken(ctx context.Context, scope domain.TenantScope, id domain.ID, usedAt time.Time) (bool, error) {
	if err := scope.Validate(); err != nil {
		return false, err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE server_credentials SET used_at = $1 WHERE tenant_id = $2 AND id = $3 AND kind = 'enrollment_token' AND used_at IS NULL`, usedAt.UTC(), string(scope.TenantID), string(id))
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
	row := r.s.q().QueryRowContext(ctx, `SELECT `+serverCredentialColumns+` FROM server_credentials WHERE tenant_id = $1 AND id = $2`, string(scope.TenantID), string(id))
	return scanServerCredential(row)
}

func (r agentCredentialRepo) GetByFingerprint(ctx context.Context, scope domain.TenantScope, fingerprintSHA256 string) (domain.ServerCredential, error) {
	if err := scope.Validate(); err != nil {
		return domain.ServerCredential{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+serverCredentialColumns+` FROM server_credentials WHERE tenant_id = $1 AND cert_fingerprint_sha256 = $2`, string(scope.TenantID), strings.ToLower(strings.TrimSpace(fingerprintSHA256)))
	return scanServerCredential(row)
}

func (r agentCredentialRepo) ListByServer(ctx context.Context, scope domain.TenantScope, serverID domain.ID) ([]domain.ServerCredential, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+serverCredentialColumns+` FROM server_credentials WHERE tenant_id = $1 AND server_id = $2 ORDER BY created_at DESC, id DESC`, string(scope.TenantID), string(serverID))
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
		VALUES ($1,$2,$3,$4,$5,NULL,NULL,$6,$7,$8,$9,NULL,NULL,$10,NULL,$11,$12)`,
		string(cred.ID), string(cred.TenantID), string(cred.ServerID), nullablePGIDPtr(cred.AgentID), string(cred.Kind),
		pgStringValuePtr(cred.CertSerial), pgStringValuePtr(cred.CertFingerprintSHA256),
		pgTimePtr(cred.NotBefore), pgTimePtr(cred.ExpiresAt), pgStringValuePtr(cred.IssuedBy),
		nullablePGIDPtr(cred.RotatedFrom), cred.CreatedAt.UTC())
	return store.MapError(err)
}

func nullablePGIDPtr(v *domain.ID) any {
	if v == nil {
		return nil
	}
	return string(*v)
}

func (r agentCredentialRepo) MarkUsed(ctx context.Context, scope domain.TenantScope, id domain.ID, usedAt time.Time) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE server_credentials SET last_used_at = $1 WHERE tenant_id = $2 AND id = $3`, usedAt.UTC(), string(scope.TenantID), string(id))
	if err != nil {
		return store.MapError(err)
	}
	return requireAffected(res)
}

func (r agentCredentialRepo) SetExpiry(ctx context.Context, scope domain.TenantScope, id domain.ID, expiresAt time.Time) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE server_credentials SET expires_at = $1 WHERE tenant_id = $2 AND id = $3`, expiresAt.UTC(), string(scope.TenantID), string(id))
	if err != nil {
		return store.MapError(err)
	}
	return requireAffected(res)
}

func (r agentCredentialRepo) Revoke(ctx context.Context, scope domain.TenantScope, id domain.ID, revokedAt time.Time, reason string) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE server_credentials SET revoked_at = $1, revoked_reason = $2 WHERE tenant_id = $3 AND id = $4 AND revoked_at IS NULL`, revokedAt.UTC(), strings.TrimSpace(reason), string(scope.TenantID), string(id))
	if err != nil {
		return store.MapError(err)
	}
	return requireAffected(res)
}

func (r agentCredentialRepo) RevokeAllForServer(ctx context.Context, scope domain.TenantScope, serverID domain.ID, revokedAt time.Time, reason string) (int64, error) {
	if err := scope.Validate(); err != nil {
		return 0, err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE server_credentials SET revoked_at = $1, revoked_reason = $2 WHERE tenant_id = $3 AND server_id = $4 AND revoked_at IS NULL`, revokedAt.UTC(), strings.TrimSpace(reason), string(scope.TenantID), string(serverID))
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
		if err := tx.q().QueryRowContext(ctx, `SELECT kind FROM servers WHERE tenant_id = $1 AND id = $2`, string(scope.TenantID), string(serverID)).Scan(&kind); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return domain.NotFoundError("server not found")
			}
			return store.MapError(err)
		}
		if kind != string(domain.ServerKindRemote) {
			return domain.ConflictError("only a remote server can be enrolled")
		}
		var existing string
		if err := tx.q().QueryRowContext(ctx, `SELECT id FROM server_agents WHERE tenant_id = $1 AND server_id = $2`, string(scope.TenantID), string(serverID)).Scan(&existing); err == nil {
			return domain.ConflictError("server already has an Agent identity")
		} else if !errors.Is(err, sql.ErrNoRows) {
			return store.MapError(err)
		}
		if _, err := tx.q().ExecContext(ctx, `INSERT INTO server_agents
			(id, tenant_id, server_id, status, protocol_version, agent_version, capabilities, last_heartbeat_at, clock_offset_ms, buffer_depth_bytes, os, arch, created_at, updated_at)
			VALUES ($1,$2,$3,'pending',$4,$5,$6::jsonb,NULL,NULL,0,$7,$8,$9,$9)`,
			string(agentID), string(scope.TenantID), string(serverID), protocolVersion, agentVersion, string(caps), osName, arch, at.UTC()); err != nil {
			return store.MapError(err)
		}
		row := tx.q().QueryRowContext(ctx, `SELECT `+localAgentColumns+` FROM servers s JOIN server_agents a ON a.server_id = s.id AND a.tenant_id = s.tenant_id WHERE s.tenant_id = $1 AND s.id = $2`, string(scope.TenantID), string(serverID))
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
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		string(record.TenantID), record.Kind, record.ID, record.Status, record.Payload,
		record.CreatedAt.UTC(), record.UpdatedAt.UTC(), record.Version)
	return store.MapError(err)
}

func (r remoteLifecycleRepo) Get(ctx context.Context, scope domain.TenantScope, kind, id string) (domain.RemoteLifecycleRecord, error) {
	if err := scope.Validate(); err != nil {
		return domain.RemoteLifecycleRecord{}, err
	}
	var out domain.RemoteLifecycleRecord
	row := r.s.q().QueryRowContext(ctx, `SELECT tenant_id, kind, id, status, payload, created_at, updated_at, version
		FROM remote_lifecycle_records WHERE tenant_id = $1 AND kind = $2 AND id = $3`,
		string(scope.TenantID), strings.TrimSpace(kind), strings.TrimSpace(id))
	if err := row.Scan(&out.TenantID, &out.Kind, &out.ID, &out.Status, &out.Payload, &out.CreatedAt, &out.UpdatedAt, &out.Version); err != nil {
		return out, store.MapError(err)
	}
	out.CreatedAt = out.CreatedAt.UTC()
	out.UpdatedAt = out.UpdatedAt.UTC()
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
		SET status = $1, payload = $2, updated_at = $3, version = version + 1
		WHERE tenant_id = $4 AND kind = $5 AND id = $6 AND version = $7`,
		record.Status, record.Payload, record.UpdatedAt.UTC(),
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
		FROM remote_lifecycle_records WHERE tenant_id = $1`
	args := []any{string(scope.TenantID)}
	if strings.TrimSpace(kind) != "" {
		query += ` AND kind = $2`
		args = append(args, strings.TrimSpace(kind))
	}
	query += ` ORDER BY updated_at DESC, id DESC`
	rows, err := r.s.q().QueryContext(ctx, pgRebind(query), args...)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.RemoteLifecycleRecord
	for rows.Next() {
		var item domain.RemoteLifecycleRecord
		if err := rows.Scan(&item.TenantID, &item.Kind, &item.ID, &item.Status, &item.Payload, &item.CreatedAt, &item.UpdatedAt, &item.Version); err != nil {
			return nil, store.MapError(err)
		}
		item.CreatedAt = item.CreatedAt.UTC()
		item.UpdatedAt = item.UpdatedAt.UTC()
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r remoteLifecycleRepo) List(ctx context.Context, scope domain.TenantScope, kind string, limit int) ([]domain.RemoteLifecycleRecord, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	limit = pgLimit(limit, 50, 200)
	query := `SELECT tenant_id, kind, id, status, payload, created_at, updated_at, version
		FROM remote_lifecycle_records WHERE tenant_id = $1`
	args := []any{string(scope.TenantID)}
	if strings.TrimSpace(kind) != "" {
		query += ` AND kind = $2`
		args = append(args, strings.TrimSpace(kind))
		query += ` ORDER BY updated_at DESC, id DESC LIMIT $3`
		args = append(args, limit)
	} else {
		query += ` ORDER BY updated_at DESC, id DESC LIMIT $2`
		args = append(args, limit)
	}
	rows, err := r.s.q().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.RemoteLifecycleRecord
	for rows.Next() {
		var item domain.RemoteLifecycleRecord
		if err := rows.Scan(&item.TenantID, &item.Kind, &item.ID, &item.Status, &item.Payload, &item.CreatedAt, &item.UpdatedAt, &item.Version); err != nil {
			return nil, store.MapError(err)
		}
		item.CreatedAt = item.CreatedAt.UTC()
		item.UpdatedAt = item.UpdatedAt.UTC()
		out = append(out, item)
	}
	return out, rows.Err()
}
