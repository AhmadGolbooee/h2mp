package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

type platformRepo struct{ s *Store }

func (s *Store) Preferences() store.PreferencesRepository { return platformRepo{s} }
func (s *Store) UserAdmin() store.UserAdminRepository     { return platformRepo{s} }
func (s *Store) Plans() store.PlansRepository             { return platformRepo{s} }
func (s *Store) Alerts() store.AlertsRepository           { return platformRepo{s} }
func (s *Store) Templates() store.TemplatesRepository     { return platformRepo{s} }
func (s *Store) Monitoring() store.MonitoringRepository   { return platformRepo{s} }
func (s *Store) Backups() store.BackupsRepository         { return platformRepo{s} }
func (s *Store) Jobs() store.JobsRepository               { return platformRepo{s} }
func (s *Store) Search() store.SearchRepository           { return platformRepo{s} }

var (
	_ store.PreferencesRepository = platformRepo{}
	_ store.UserAdminRepository   = platformRepo{}
	_ store.PlansRepository       = platformRepo{}
	_ store.AlertsRepository      = platformRepo{}
	_ store.TemplatesRepository   = platformRepo{}
	_ store.MonitoringRepository  = platformRepo{}
	_ store.BackupsRepository     = platformRepo{}
	_ store.JobsRepository        = platformRepo{}
	_ store.SearchRepository      = platformRepo{}
)

func likePattern(q string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + strings.ToLower(r.Replace(strings.TrimSpace(q))) + "%"
}

func platformLimit(limit, def, max int) int {
	if limit <= 0 {
		return def
	}
	if limit > max {
		return max
	}
	return limit
}

// --- preferences / saved views ---

func (r platformRepo) GetAdminPreference(ctx context.Context, scope domain.TenantScope, administratorID domain.ID) (domain.AdminPreference, error) {
	var p domain.AdminPreference
	if err := scope.Validate(); err != nil {
		return p, err
	}
	var updated string
	err := r.s.q().QueryRowContext(ctx, `SELECT administrator_id, tenant_id, dashboard, refresh_seconds, updated_at
		FROM admin_preferences WHERE tenant_id=? AND administrator_id=?`, string(scope.TenantID), string(administratorID)).
		Scan(&p.AdministratorID, &p.TenantID, &p.Dashboard, &p.RefreshSeconds, &updated)
	if err != nil {
		return p, store.MapError(err)
	}
	p.UpdatedAt, err = parseTS(updated)
	if err != nil {
		return p, err
	}
	return p, nil
}

func (r platformRepo) UpsertAdminPreference(ctx context.Context, scope domain.TenantScope, pref domain.AdminPreference) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if pref.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "preference tenant does not match scope")
	}
	if err := pref.Validate(); err != nil {
		return err
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO admin_preferences
		(administrator_id, tenant_id, dashboard, refresh_seconds, updated_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(administrator_id) DO UPDATE SET dashboard=excluded.dashboard, refresh_seconds=excluded.refresh_seconds, updated_at=excluded.updated_at`,
		string(pref.AdministratorID), string(pref.TenantID), pref.Dashboard, pref.RefreshSeconds, formatTS(pref.UpdatedAt))
	return store.MapError(err)
}

const savedViewColumns = `id, tenant_id, administrator_id, resource, name, filters, sort, columns, page_size, is_default, created_at, updated_at`

func scanSavedView(row interface{ Scan(...any) error }) (domain.SavedView, error) {
	var v domain.SavedView
	var isDefault int
	var created, updated string
	if err := row.Scan(&v.ID, &v.TenantID, &v.AdministratorID, &v.Resource, &v.Name, &v.Filters, &v.Sort, &v.Columns, &v.PageSize, &isDefault, &created, &updated); err != nil {
		return v, store.MapError(err)
	}
	v.IsDefault = isDefault != 0
	var err error
	if v.CreatedAt, err = parseTS(created); err != nil {
		return v, err
	}
	if v.UpdatedAt, err = parseTS(updated); err != nil {
		return v, err
	}
	return v, nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (r platformRepo) ListSavedViews(ctx context.Context, scope domain.TenantScope, administratorID domain.ID, resource string) ([]domain.SavedView, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	query := `SELECT ` + savedViewColumns + ` FROM saved_views WHERE tenant_id=? AND administrator_id=?`
	args := []any{string(scope.TenantID), string(administratorID)}
	if strings.TrimSpace(resource) != "" {
		query += ` AND resource=?`
		args = append(args, strings.TrimSpace(resource))
	}
	query += ` ORDER BY resource ASC, name ASC`
	rows, err := r.s.q().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.SavedView
	for rows.Next() {
		item, scanErr := scanSavedView(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r platformRepo) GetSavedView(ctx context.Context, scope domain.TenantScope, administratorID, id domain.ID) (domain.SavedView, error) {
	if err := scope.Validate(); err != nil {
		return domain.SavedView{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+savedViewColumns+` FROM saved_views WHERE tenant_id=? AND administrator_id=? AND id=?`,
		string(scope.TenantID), string(administratorID), string(id))
	return scanSavedView(row)
}

func (r platformRepo) CreateSavedView(ctx context.Context, scope domain.TenantScope, view domain.SavedView) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if view.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "saved view tenant does not match scope")
	}
	if err := view.Validate(); err != nil {
		return err
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO saved_views
		(id, tenant_id, administrator_id, resource, name, filters, sort, columns, page_size, is_default, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		string(view.ID), string(view.TenantID), string(view.AdministratorID), view.Resource, strings.TrimSpace(view.Name),
		view.Filters, view.Sort, view.Columns, view.PageSize, boolInt(view.IsDefault), formatTS(view.CreatedAt), formatTS(view.UpdatedAt))
	if err != nil && store.IsUniqueViolation(err) {
		return domain.ConflictError("saved view name already exists for this resource")
	}
	return store.MapError(err)
}

func (r platformRepo) UpdateSavedView(ctx context.Context, scope domain.TenantScope, view domain.SavedView) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if view.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "saved view tenant does not match scope")
	}
	if err := view.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE saved_views SET name=?, filters=?, sort=?, columns=?, page_size=?, is_default=?, updated_at=?
		WHERE tenant_id=? AND administrator_id=? AND id=?`,
		strings.TrimSpace(view.Name), view.Filters, view.Sort, view.Columns, view.PageSize, boolInt(view.IsDefault), formatTS(view.UpdatedAt),
		string(scope.TenantID), string(view.AdministratorID), string(view.ID))
	if err != nil {
		if store.IsUniqueViolation(err) {
			return domain.ConflictError("saved view name already exists for this resource")
		}
		return store.MapError(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.NotFoundError("saved view not found")
	}
	return nil
}

func (r platformRepo) DeleteSavedView(ctx context.Context, scope domain.TenantScope, administratorID, id domain.ID) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `DELETE FROM saved_views WHERE tenant_id=? AND administrator_id=? AND id=?`,
		string(scope.TenantID), string(administratorID), string(id))
	if err != nil {
		return store.MapError(err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return domain.NotFoundError("saved view not found")
	}
	return nil
}

func (r platformRepo) ClearDefaultSavedViews(ctx context.Context, scope domain.TenantScope, administratorID domain.ID, resource string, exceptID domain.ID) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	_, err := r.s.q().ExecContext(ctx, `UPDATE saved_views SET is_default=0 WHERE tenant_id=? AND administrator_id=? AND resource=? AND id<>?`,
		string(scope.TenantID), string(administratorID), resource, string(exceptID))
	return store.MapError(err)
}

// --- user groups / notes ---

const userGroupColumns = `id, tenant_id, name, description, created_at, updated_at, version`

func scanUserGroup(row interface{ Scan(...any) error }) (domain.UserGroup, error) {
	var g domain.UserGroup
	var created, updated string
	var version int64
	if err := row.Scan(&g.ID, &g.TenantID, &g.Name, &g.Description, &created, &updated, &version); err != nil {
		return g, store.MapError(err)
	}
	g.Version = domain.Version(version)
	var err error
	if g.CreatedAt, err = parseTS(created); err != nil {
		return g, err
	}
	if g.UpdatedAt, err = parseTS(updated); err != nil {
		return g, err
	}
	return g, nil
}

func (r platformRepo) CreateUserGroup(ctx context.Context, scope domain.TenantScope, group domain.UserGroup) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if group.TenantID == "" {
		group.TenantID = scope.TenantID
	}
	if group.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "group tenant does not match scope")
	}
	if err := group.Validate(); err != nil {
		return err
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO user_groups (id, tenant_id, name, description, created_at, updated_at, version)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, string(group.ID), string(group.TenantID), strings.TrimSpace(group.Name), group.Description,
		formatTS(group.CreatedAt), formatTS(group.UpdatedAt), int(group.Version))
	if err != nil && store.IsUniqueViolation(err) {
		return domain.ConflictError("group name already exists")
	}
	return store.MapError(err)
}

func (r platformRepo) GetUserGroup(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.UserGroup, error) {
	if err := scope.Validate(); err != nil {
		return domain.UserGroup{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+userGroupColumns+` FROM user_groups WHERE tenant_id=? AND id=?`, string(scope.TenantID), string(id))
	return scanUserGroup(row)
}

func (r platformRepo) GetUserGroupByName(ctx context.Context, scope domain.TenantScope, name string) (domain.UserGroup, error) {
	if err := scope.Validate(); err != nil {
		return domain.UserGroup{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+userGroupColumns+` FROM user_groups WHERE tenant_id=? AND name=?`, string(scope.TenantID), strings.TrimSpace(name))
	return scanUserGroup(row)
}

func (r platformRepo) ListUserGroups(ctx context.Context, scope domain.TenantScope, limit int) ([]domain.UserGroup, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+userGroupColumns+` FROM user_groups WHERE tenant_id=? ORDER BY name ASC LIMIT ?`,
		string(scope.TenantID), platformLimit(limit, 100, 500))
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.UserGroup
	for rows.Next() {
		item, scanErr := scanUserGroup(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r platformRepo) UpdateUserGroup(ctx context.Context, scope domain.TenantScope, group domain.UserGroup) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if group.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "group tenant does not match scope")
	}
	if err := group.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE user_groups SET name=?, description=?, updated_at=?, version=version+1
		WHERE tenant_id=? AND id=? AND version=?`, strings.TrimSpace(group.Name), group.Description, formatTS(group.UpdatedAt),
		string(scope.TenantID), string(group.ID), int(group.Version))
	if err != nil {
		if store.IsUniqueViolation(err) {
			return domain.ConflictError("group name already exists")
		}
		return store.MapError(err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return domain.ConflictError("group version conflict")
	}
	return nil
}

func (r platformRepo) DeleteUserGroup(ctx context.Context, scope domain.TenantScope, id domain.ID) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	return r.s.WithTx(ctx, func(txStore store.Store) error {
		tx := txStore.(*Store)
		var tenantID string
		if err := tx.q().QueryRowContext(ctx, `SELECT tenant_id FROM user_groups WHERE tenant_id=? AND id=?`, string(scope.TenantID), string(id)).Scan(&tenantID); err != nil {
			return store.MapError(err)
		}
		if _, err := tx.q().ExecContext(ctx, `DELETE FROM user_group_members WHERE group_id=?`, string(id)); err != nil {
			return store.MapError(err)
		}
		if _, err := tx.q().ExecContext(ctx, `DELETE FROM user_groups WHERE tenant_id=? AND id=?`, string(scope.TenantID), string(id)); err != nil {
			return store.MapError(err)
		}
		return nil
	})
}

func (r platformRepo) ListGroupMemberIDs(ctx context.Context, scope domain.TenantScope, groupID domain.ID) ([]domain.ID, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	var exists string
	if err := r.s.q().QueryRowContext(ctx, `SELECT id FROM user_groups WHERE tenant_id=? AND id=?`, string(scope.TenantID), string(groupID)).Scan(&exists); err != nil {
		return nil, store.MapError(err)
	}
	rows, err := r.s.q().QueryContext(ctx, `SELECT user_id FROM user_group_members WHERE group_id=? ORDER BY user_id ASC`, string(groupID))
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.ID
	for rows.Next() {
		var id domain.ID
		if err := rows.Scan(&id); err != nil {
			return nil, store.MapError(err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func (r platformRepo) ReplaceGroupMembers(ctx context.Context, scope domain.TenantScope, groupID domain.ID, userIDs []domain.ID, now time.Time) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if len(userIDs) > 1000 {
		return domain.ValidationError("user_ids", "too many group members")
	}
	return r.s.WithTx(ctx, func(txStore store.Store) error {
		tx := txStore.(*Store)
		var tenantID string
		if err := tx.q().QueryRowContext(ctx, `SELECT tenant_id FROM user_groups WHERE tenant_id=? AND id=?`, string(scope.TenantID), string(groupID)).Scan(&tenantID); err != nil {
			return store.MapError(err)
		}
		if _, err := tx.q().ExecContext(ctx, `DELETE FROM user_group_members WHERE group_id=?`, string(groupID)); err != nil {
			return store.MapError(err)
		}
		seen := map[domain.ID]bool{}
		for _, userID := range userIDs {
			if seen[userID] {
				continue
			}
			seen[userID] = true
			var userTenant string
			if err := tx.q().QueryRowContext(ctx, `SELECT tenant_id FROM users WHERE tenant_id=? AND id=?`, string(scope.TenantID), string(userID)).Scan(&userTenant); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return domain.ValidationError("user_ids", "user not found")
				}
				return store.MapError(err)
			}
			if _, err := tx.q().ExecContext(ctx, `INSERT INTO user_group_members (group_id, user_id, created_at) VALUES (?, ?, ?)`,
				string(groupID), string(userID), formatTS(now)); err != nil {
				return store.MapError(err)
			}
		}
		return nil
	})
}

func (r platformRepo) ListGroupsForUser(ctx context.Context, scope domain.TenantScope, userID domain.ID) ([]domain.UserGroup, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.s.q().QueryContext(ctx, `SELECT g.id, g.tenant_id, g.name, g.description, g.created_at, g.updated_at, g.version
		FROM user_groups g JOIN user_group_members m ON m.group_id=g.id
		WHERE g.tenant_id=? AND m.user_id=? ORDER BY g.name ASC`, string(scope.TenantID), string(userID))
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.UserGroup
	for rows.Next() {
		item, scanErr := scanUserGroup(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

const userNoteColumns = `id, tenant_id, user_id, author_id, body, created_at, updated_at, version`

func scanUserNote(row interface{ Scan(...any) error }) (domain.UserNote, error) {
	var n domain.UserNote
	var created, updated string
	var version int64
	if err := row.Scan(&n.ID, &n.TenantID, &n.UserID, &n.AuthorID, &n.Body, &created, &updated, &version); err != nil {
		return n, store.MapError(err)
	}
	n.Version = domain.Version(version)
	var err error
	if n.CreatedAt, err = parseTS(created); err != nil {
		return n, err
	}
	if n.UpdatedAt, err = parseTS(updated); err != nil {
		return n, err
	}
	return n, nil
}

func (r platformRepo) ListUserNotes(ctx context.Context, scope domain.TenantScope, userID domain.ID, limit int) ([]domain.UserNote, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+userNoteColumns+` FROM user_notes WHERE tenant_id=? AND user_id=?
		ORDER BY created_at DESC, id DESC LIMIT ?`, string(scope.TenantID), string(userID), platformLimit(limit, 50, 200))
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.UserNote
	for rows.Next() {
		item, scanErr := scanUserNote(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r platformRepo) GetUserNote(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.UserNote, error) {
	if err := scope.Validate(); err != nil {
		return domain.UserNote{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+userNoteColumns+` FROM user_notes WHERE tenant_id=? AND id=?`, string(scope.TenantID), string(id))
	return scanUserNote(row)
}

func (r platformRepo) CreateUserNote(ctx context.Context, scope domain.TenantScope, note domain.UserNote) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if note.TenantID == "" {
		note.TenantID = scope.TenantID
	}
	if note.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "note tenant does not match scope")
	}
	if err := note.Validate(); err != nil {
		return err
	}
	var userTenant string
	if err := r.s.q().QueryRowContext(ctx, `SELECT tenant_id FROM users WHERE tenant_id=? AND id=?`, string(scope.TenantID), string(note.UserID)).Scan(&userTenant); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.NotFoundError("user not found")
		}
		return store.MapError(err)
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO user_notes (id, tenant_id, user_id, author_id, body, created_at, updated_at, version)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, string(note.ID), string(note.TenantID), string(note.UserID), string(note.AuthorID),
		strings.TrimSpace(note.Body), formatTS(note.CreatedAt), formatTS(note.UpdatedAt), int(note.Version))
	return store.MapError(err)
}

func (r platformRepo) UpdateUserNote(ctx context.Context, scope domain.TenantScope, note domain.UserNote) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if note.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "note tenant does not match scope")
	}
	if err := note.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE user_notes SET body=?, updated_at=?, version=version+1 WHERE tenant_id=? AND id=? AND version=?`,
		strings.TrimSpace(note.Body), formatTS(note.UpdatedAt), string(scope.TenantID), string(note.ID), int(note.Version))
	if err != nil {
		return store.MapError(err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return domain.ConflictError("note version conflict")
	}
	return nil
}

func (r platformRepo) DeleteUserNote(ctx context.Context, scope domain.TenantScope, id domain.ID) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `DELETE FROM user_notes WHERE tenant_id=? AND id=?`, string(scope.TenantID), string(id))
	if err != nil {
		return store.MapError(err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return domain.NotFoundError("note not found")
	}
	return nil
}

// --- subscription plans / delivery stats ---

const subscriptionPlanColumns = `id, tenant_id, name, description, access_profile_id, formats, expires_in_days, quotas, created_at, updated_at, version`

func scanSubscriptionPlan(row interface{ Scan(...any) error }) (domain.SubscriptionPlan, error) {
	var p domain.SubscriptionPlan
	var formats, quotas, created, updated string
	var expires sql.NullInt64
	var version int64
	if err := row.Scan(&p.ID, &p.TenantID, &p.Name, &p.Description, &p.AccessProfileID, &formats, &expires, &quotas, &created, &updated, &version); err != nil {
		return p, store.MapError(err)
	}
	if err := json.Unmarshal([]byte(formats), &p.Formats); err != nil {
		return p, domain.ValidationError("formats", "stored plan formats are invalid")
	}
	if err := json.Unmarshal([]byte(quotas), &p.Quotas); err != nil {
		return p, domain.ValidationError("quotas", "stored plan quotas are invalid")
	}
	if expires.Valid {
		v := int(expires.Int64)
		p.ExpiresInDays = &v
	}
	p.Version = domain.Version(version)
	var err error
	if p.CreatedAt, err = parseTS(created); err != nil {
		return p, err
	}
	if p.UpdatedAt, err = parseTS(updated); err != nil {
		return p, err
	}
	return p, nil
}

func (r platformRepo) CreateSubscriptionPlan(ctx context.Context, scope domain.TenantScope, plan domain.SubscriptionPlan) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if plan.TenantID == "" {
		plan.TenantID = scope.TenantID
	}
	if plan.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "plan tenant does not match scope")
	}
	if err := plan.Validate(); err != nil {
		return err
	}
	formats, _ := domain.SubscriptionFormatsJSON(plan.Formats, false)
	quotas, _ := json.Marshal(plan.Quotas)
	var expires any
	if plan.ExpiresInDays != nil {
		expires = *plan.ExpiresInDays
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO subscription_plans
		(id, tenant_id, name, description, access_profile_id, formats, expires_in_days, quotas, created_at, updated_at, version)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, string(plan.ID), string(plan.TenantID), strings.TrimSpace(plan.Name), plan.Description,
		string(plan.AccessProfileID), formats, expires, string(quotas), formatTS(plan.CreatedAt), formatTS(plan.UpdatedAt), int(plan.Version))
	if err != nil && store.IsUniqueViolation(err) {
		return domain.ConflictError("plan name already exists")
	}
	return store.MapError(err)
}

func (r platformRepo) GetSubscriptionPlan(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.SubscriptionPlan, error) {
	if err := scope.Validate(); err != nil {
		return domain.SubscriptionPlan{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+subscriptionPlanColumns+` FROM subscription_plans WHERE tenant_id=? AND id=?`, string(scope.TenantID), string(id))
	return scanSubscriptionPlan(row)
}

func (r platformRepo) GetSubscriptionPlanByName(ctx context.Context, scope domain.TenantScope, name string) (domain.SubscriptionPlan, error) {
	if err := scope.Validate(); err != nil {
		return domain.SubscriptionPlan{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+subscriptionPlanColumns+` FROM subscription_plans WHERE tenant_id=? AND name=?`, string(scope.TenantID), strings.TrimSpace(name))
	return scanSubscriptionPlan(row)
}

func (r platformRepo) ListSubscriptionPlans(ctx context.Context, scope domain.TenantScope, limit int) ([]domain.SubscriptionPlan, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+subscriptionPlanColumns+` FROM subscription_plans WHERE tenant_id=? ORDER BY name ASC LIMIT ?`,
		string(scope.TenantID), platformLimit(limit, 100, 500))
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.SubscriptionPlan
	for rows.Next() {
		item, scanErr := scanSubscriptionPlan(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r platformRepo) UpdateSubscriptionPlan(ctx context.Context, scope domain.TenantScope, plan domain.SubscriptionPlan) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if plan.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "plan tenant does not match scope")
	}
	if err := plan.Validate(); err != nil {
		return err
	}
	formats, _ := domain.SubscriptionFormatsJSON(plan.Formats, false)
	quotas, _ := json.Marshal(plan.Quotas)
	var expires any
	if plan.ExpiresInDays != nil {
		expires = *plan.ExpiresInDays
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE subscription_plans SET name=?, description=?, access_profile_id=?, formats=?, expires_in_days=?, quotas=?,
		updated_at=?, version=version+1 WHERE tenant_id=? AND id=? AND version=?`,
		strings.TrimSpace(plan.Name), plan.Description, string(plan.AccessProfileID), formats, expires, string(quotas), formatTS(plan.UpdatedAt),
		string(scope.TenantID), string(plan.ID), int(plan.Version))
	if err != nil {
		if store.IsUniqueViolation(err) {
			return domain.ConflictError("plan name already exists")
		}
		return store.MapError(err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return domain.ConflictError("plan version conflict")
	}
	return nil
}

func (r platformRepo) DeleteSubscriptionPlan(ctx context.Context, scope domain.TenantScope, id domain.ID) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `DELETE FROM subscription_plans WHERE tenant_id=? AND id=?`, string(scope.TenantID), string(id))
	if err != nil {
		return store.MapError(err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return domain.NotFoundError("subscription plan not found")
	}
	return nil
}

func (r platformRepo) IncrementDeliveryStat(ctx context.Context, scope domain.TenantScope, subscriptionID domain.ID, bucketStart time.Time, format, outcome string, now time.Time) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if !domain.ValidDeliveryFormat(format) || (outcome != "success" && outcome != "denied") {
		return domain.ValidationError("delivery_stat", "invalid format or outcome")
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO subscription_delivery_stats
		(tenant_id, subscription_id, bucket_start, format, outcome, count, updated_at) VALUES (?, ?, ?, ?, ?, 1, ?)
		ON CONFLICT(tenant_id, subscription_id, bucket_start, format, outcome) DO UPDATE SET count=count+1, updated_at=excluded.updated_at`,
		string(scope.TenantID), string(subscriptionID), formatTS(bucketStart), format, outcome, formatTS(now))
	return store.MapError(err)
}

func (r platformRepo) ListDeliveryStats(ctx context.Context, scope domain.TenantScope, filter store.DeliveryStatsFilter) ([]domain.SubscriptionDeliveryStat, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	query := `SELECT tenant_id, subscription_id, bucket_start, format, outcome, count, updated_at
		FROM subscription_delivery_stats WHERE tenant_id=?`
	args := []any{string(scope.TenantID)}
	if filter.SubscriptionID != nil {
		query += ` AND subscription_id=?`
		args = append(args, string(*filter.SubscriptionID))
	}
	if filter.From != nil {
		query += ` AND bucket_start>=?`
		args = append(args, formatTS(*filter.From))
	}
	if filter.To != nil {
		query += ` AND bucket_start<?`
		args = append(args, formatTS(*filter.To))
	}
	if filter.Format != "" {
		query += ` AND format=?`
		args = append(args, filter.Format)
	}
	if filter.Outcome != "" {
		query += ` AND outcome=?`
		args = append(args, filter.Outcome)
	}
	query += ` ORDER BY bucket_start ASC, subscription_id ASC, format ASC, outcome ASC LIMIT ?`
	args = append(args, platformLimit(filter.Limit, 5000, 20000))
	rows, err := r.s.q().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.SubscriptionDeliveryStat
	for rows.Next() {
		var item domain.SubscriptionDeliveryStat
		var bucket, updated string
		if err := rows.Scan(&item.TenantID, &item.SubscriptionID, &bucket, &item.Format, &item.Outcome, &item.Count, &updated); err != nil {
			return nil, store.MapError(err)
		}
		var parseErr error
		if item.BucketStart, parseErr = parseTS(bucket); parseErr != nil {
			return nil, parseErr
		}
		if item.UpdatedAt, parseErr = parseTS(updated); parseErr != nil {
			return nil, parseErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// --- alerts ---

const alertRuleColumns = `id, tenant_id, name, category, metric, comparator, threshold, window_seconds,
	evaluation_interval_seconds, cooldown_seconds, severity, enabled, params, created_at, updated_at, version`

func scanAlertRule(row interface{ Scan(...any) error }) (domain.AlertRule, error) {
	var r domain.AlertRule
	var enabled int
	var created, updated string
	var version int64
	if err := row.Scan(&r.ID, &r.TenantID, &r.Name, &r.Category, &r.Metric, &r.Comparator, &r.Threshold, &r.WindowSeconds,
		&r.EvaluationIntervalSecs, &r.CooldownSeconds, &r.Severity, &enabled, &r.Params, &created, &updated, &version); err != nil {
		return r, store.MapError(err)
	}
	r.Enabled = enabled != 0
	r.Version = domain.Version(version)
	var err error
	if r.CreatedAt, err = parseTS(created); err != nil {
		return r, err
	}
	if r.UpdatedAt, err = parseTS(updated); err != nil {
		return r, err
	}
	return r, nil
}

func (r platformRepo) CreateAlertRule(ctx context.Context, scope domain.TenantScope, rule domain.AlertRule) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if rule.TenantID == "" {
		rule.TenantID = scope.TenantID
	}
	if rule.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "rule tenant does not match scope")
	}
	if err := rule.Validate(); err != nil {
		return err
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO alert_rules
		(id, tenant_id, name, category, metric, comparator, threshold, window_seconds, evaluation_interval_seconds, cooldown_seconds, severity, enabled, params, created_at, updated_at, version)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		string(rule.ID), string(rule.TenantID), strings.TrimSpace(rule.Name), rule.Category, rule.Metric, rule.Comparator, rule.Threshold,
		rule.WindowSeconds, rule.EvaluationIntervalSecs, rule.CooldownSeconds, rule.Severity, boolInt(rule.Enabled), rule.Params,
		formatTS(rule.CreatedAt), formatTS(rule.UpdatedAt), int(rule.Version))
	if err != nil && store.IsUniqueViolation(err) {
		return domain.ConflictError("alert rule name already exists")
	}
	return store.MapError(err)
}

func (r platformRepo) GetAlertRule(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.AlertRule, error) {
	if err := scope.Validate(); err != nil {
		return domain.AlertRule{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+alertRuleColumns+` FROM alert_rules WHERE tenant_id=? AND id=?`, string(scope.TenantID), string(id))
	return scanAlertRule(row)
}

func (r platformRepo) GetAlertRuleByName(ctx context.Context, scope domain.TenantScope, name string) (domain.AlertRule, error) {
	if err := scope.Validate(); err != nil {
		return domain.AlertRule{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+alertRuleColumns+` FROM alert_rules WHERE tenant_id=? AND name=?`, string(scope.TenantID), strings.TrimSpace(name))
	return scanAlertRule(row)
}

func (r platformRepo) ListAlertRules(ctx context.Context, scope domain.TenantScope, limit int) ([]domain.AlertRule, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+alertRuleColumns+` FROM alert_rules WHERE tenant_id=? ORDER BY name ASC LIMIT ?`,
		string(scope.TenantID), platformLimit(limit, 100, 500))
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.AlertRule
	for rows.Next() {
		item, scanErr := scanAlertRule(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r platformRepo) UpdateAlertRule(ctx context.Context, scope domain.TenantScope, rule domain.AlertRule) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if rule.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "rule tenant does not match scope")
	}
	if err := rule.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE alert_rules SET name=?, category=?, metric=?, comparator=?, threshold=?, window_seconds=?,
		evaluation_interval_seconds=?, cooldown_seconds=?, severity=?, enabled=?, params=?, updated_at=?, version=version+1
		WHERE tenant_id=? AND id=? AND version=?`,
		strings.TrimSpace(rule.Name), rule.Category, rule.Metric, rule.Comparator, rule.Threshold, rule.WindowSeconds, rule.EvaluationIntervalSecs,
		rule.CooldownSeconds, rule.Severity, boolInt(rule.Enabled), rule.Params, formatTS(rule.UpdatedAt),
		string(scope.TenantID), string(rule.ID), int(rule.Version))
	if err != nil {
		if store.IsUniqueViolation(err) {
			return domain.ConflictError("alert rule name already exists")
		}
		return store.MapError(err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return domain.ConflictError("alert rule version conflict")
	}
	return nil
}

func (r platformRepo) DeleteAlertRule(ctx context.Context, scope domain.TenantScope, id domain.ID) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `DELETE FROM alert_rules WHERE tenant_id=? AND id=?`, string(scope.TenantID), string(id))
	if err != nil {
		return store.MapError(err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return domain.NotFoundError("alert rule not found")
	}
	return nil
}

const alertColumns = `id, tenant_id, rule_id, server_id, instance_id, fingerprint, severity, status, summary, details,
	starts_at, last_evaluated_at, acknowledged_by, acknowledged_at, silenced_until, resolved_at`

func scanAlert(row interface{ Scan(...any) error }) (domain.Alert, error) {
	var a domain.Alert
	var serverID, instanceID, ackBy, ackAt, silenced, resolved sql.NullString
	var starts, lastEval string
	if err := row.Scan(&a.ID, &a.TenantID, &a.RuleID, &serverID, &instanceID, &a.Fingerprint, &a.Severity, &a.Status, &a.Summary, &a.Details,
		&starts, &lastEval, &ackBy, &ackAt, &silenced, &resolved); err != nil {
		return a, store.MapError(err)
	}
	if serverID.Valid {
		id := domain.ID(serverID.String)
		a.ServerID = &id
	}
	if instanceID.Valid {
		id := domain.ID(instanceID.String)
		a.InstanceID = &id
	}
	if ackBy.Valid {
		v := ackBy.String
		a.AcknowledgedBy = &v
	}
	var err error
	if a.AcknowledgedAt, err = nullTimePtr(ackAt); err != nil {
		return a, err
	}
	if a.SilencedUntil, err = nullTimePtr(silenced); err != nil {
		return a, err
	}
	if a.ResolvedAt, err = nullTimePtr(resolved); err != nil {
		return a, err
	}
	if a.StartsAt, err = parseTS(starts); err != nil {
		return a, err
	}
	if a.LastEvaluatedAt, err = parseTS(lastEval); err != nil {
		return a, err
	}
	return a, nil
}

func (r platformRepo) FindOpenAlertByFingerprint(ctx context.Context, scope domain.TenantScope, fingerprint string) (domain.Alert, error) {
	if err := scope.Validate(); err != nil {
		return domain.Alert{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+alertColumns+` FROM alerts
		WHERE tenant_id=? AND fingerprint=? AND status IN ('firing','acknowledged','silenced')`, string(scope.TenantID), fingerprint)
	return scanAlert(row)
}

func (r platformRepo) LatestAlertByFingerprint(ctx context.Context, scope domain.TenantScope, fingerprint string) (domain.Alert, error) {
	if err := scope.Validate(); err != nil {
		return domain.Alert{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+alertColumns+` FROM alerts
		WHERE tenant_id=? AND fingerprint=? ORDER BY starts_at DESC, id DESC LIMIT 1`, string(scope.TenantID), fingerprint)
	return scanAlert(row)
}

func (r platformRepo) CreateAlert(ctx context.Context, scope domain.TenantScope, alert domain.Alert) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if alert.TenantID == "" {
		alert.TenantID = scope.TenantID
	}
	if alert.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "alert tenant does not match scope")
	}
	if err := alert.Validate(); err != nil {
		return err
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO alerts
		(id, tenant_id, rule_id, server_id, instance_id, fingerprint, severity, status, summary, details, starts_at, last_evaluated_at, acknowledged_by, acknowledged_at, silenced_until, resolved_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		string(alert.ID), string(alert.TenantID), alert.RuleID, nullableIDPtr(alert.ServerID), nullableIDPtr(alert.InstanceID), alert.Fingerprint,
		alert.Severity, alert.Status, alert.Summary, alert.Details, formatTS(alert.StartsAt), formatTS(alert.LastEvaluatedAt),
		nullableStringPtr(alert.AcknowledgedBy), formatNullableTS(alert.AcknowledgedAt), formatNullableTS(alert.SilencedUntil), formatNullableTS(alert.ResolvedAt))
	if err != nil && store.IsUniqueViolation(err) {
		return domain.ConflictError("open alert fingerprint already exists")
	}
	return store.MapError(err)
}

func (r platformRepo) GetAlert(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.Alert, error) {
	if err := scope.Validate(); err != nil {
		return domain.Alert{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+alertColumns+` FROM alerts WHERE tenant_id=? AND id=?`, string(scope.TenantID), string(id))
	return scanAlert(row)
}

func (r platformRepo) UpdateAlert(ctx context.Context, scope domain.TenantScope, alert domain.Alert) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if alert.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "alert tenant does not match scope")
	}
	if err := alert.Validate(); err != nil {
		return err
	}
	_, err := r.s.q().ExecContext(ctx, `UPDATE alerts SET rule_id=?, server_id=?, instance_id=?, severity=?, status=?, summary=?, details=?,
		starts_at=?, last_evaluated_at=?, acknowledged_by=?, acknowledged_at=?, silenced_until=?, resolved_at=? WHERE tenant_id=? AND id=?`,
		alert.RuleID, nullableIDPtr(alert.ServerID), nullableIDPtr(alert.InstanceID), alert.Severity, alert.Status, alert.Summary, alert.Details,
		formatTS(alert.StartsAt), formatTS(alert.LastEvaluatedAt), nullableStringPtr(alert.AcknowledgedBy), formatNullableTS(alert.AcknowledgedAt),
		formatNullableTS(alert.SilencedUntil), formatNullableTS(alert.ResolvedAt), string(scope.TenantID), string(alert.ID))
	return store.MapError(err)
}

func (r platformRepo) ListAlertsForAdmin(ctx context.Context, scope domain.TenantScope, administratorID domain.ID, filter store.AlertFilter) ([]domain.AlertWithState, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	query := `SELECT a.id, a.tenant_id, a.rule_id, a.server_id, a.instance_id, a.fingerprint, a.severity, a.status, a.summary, a.details,
		a.starts_at, a.last_evaluated_at, a.acknowledged_by, a.acknowledged_at, a.silenced_until, a.resolved_at, s.read_at, s.dismissed_at
		FROM alerts a LEFT JOIN alert_user_states s ON s.tenant_id=a.tenant_id AND s.alert_id=a.id AND s.administrator_id=?
		LEFT JOIN alert_rules r ON r.tenant_id=a.tenant_id AND r.id=a.rule_id
		WHERE a.tenant_id=?`
	args := []any{string(administratorID), string(scope.TenantID)}
	if filter.Status != nil {
		query += ` AND a.status=?`
		args = append(args, *filter.Status)
	}
	if filter.Severity != nil {
		query += ` AND a.severity=?`
		args = append(args, *filter.Severity)
	}
	if filter.Category != nil {
		query += ` AND r.category=?`
		args = append(args, *filter.Category)
	}
	if filter.From != nil {
		query += ` AND a.starts_at>=?`
		args = append(args, formatTS(*filter.From))
	}
	if filter.To != nil {
		query += ` AND a.starts_at<?`
		args = append(args, formatTS(*filter.To))
	}
	if !filter.IncludeDismissed {
		query += ` AND s.dismissed_at IS NULL`
	}
	if filter.BeforeTS != nil && filter.BeforeID != nil {
		query += ` AND (a.starts_at<? OR (a.starts_at=? AND a.id<?))`
		ts := formatTS(*filter.BeforeTS)
		args = append(args, ts, ts, string(*filter.BeforeID))
	}
	query += ` ORDER BY a.starts_at DESC, a.id DESC LIMIT ?`
	args = append(args, platformLimit(filter.Limit, 50, 200))
	rows, err := r.s.q().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.AlertWithState
	for rows.Next() {
		var item domain.AlertWithState
		var serverID, instanceID, ackBy, ackAt, silenced, resolved, readAt, dismissedAt sql.NullString
		var starts, lastEval string
		if err := rows.Scan(&item.ID, &item.TenantID, &item.RuleID, &serverID, &instanceID, &item.Fingerprint, &item.Severity, &item.Status,
			&item.Summary, &item.Details, &starts, &lastEval, &ackBy, &ackAt, &silenced, &resolved, &readAt, &dismissedAt); err != nil {
			return nil, store.MapError(err)
		}
		if serverID.Valid {
			id := domain.ID(serverID.String)
			item.ServerID = &id
		}
		if instanceID.Valid {
			id := domain.ID(instanceID.String)
			item.InstanceID = &id
		}
		if ackBy.Valid {
			v := ackBy.String
			item.AcknowledgedBy = &v
		}
		var parseErr error
		if item.StartsAt, parseErr = parseTS(starts); parseErr != nil {
			return nil, parseErr
		}
		if item.LastEvaluatedAt, parseErr = parseTS(lastEval); parseErr != nil {
			return nil, parseErr
		}
		if item.AcknowledgedAt, parseErr = nullTimePtr(ackAt); parseErr != nil {
			return nil, parseErr
		}
		if item.SilencedUntil, parseErr = nullTimePtr(silenced); parseErr != nil {
			return nil, parseErr
		}
		if item.ResolvedAt, parseErr = nullTimePtr(resolved); parseErr != nil {
			return nil, parseErr
		}
		item.Read = readAt.Valid
		item.Dismissed = dismissedAt.Valid
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r platformRepo) CountUnreadAlerts(ctx context.Context, scope domain.TenantScope, administratorID domain.ID) (int, error) {
	if err := scope.Validate(); err != nil {
		return 0, err
	}
	var count int
	err := r.s.q().QueryRowContext(ctx, `SELECT COUNT(*) FROM alerts a
		LEFT JOIN alert_user_states s ON s.tenant_id=a.tenant_id AND s.alert_id=a.id AND s.administrator_id=?
		WHERE a.tenant_id=? AND a.status<>'resolved' AND s.dismissed_at IS NULL AND s.read_at IS NULL`,
		string(administratorID), string(scope.TenantID)).Scan(&count)
	return count, store.MapError(err)
}

func (r platformRepo) UpsertAlertUserState(ctx context.Context, scope domain.TenantScope, state domain.AlertUserState) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if state.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "alert state tenant does not match scope")
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO alert_user_states (tenant_id, alert_id, administrator_id, read_at, dismissed_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(tenant_id, alert_id, administrator_id) DO UPDATE SET read_at=COALESCE(excluded.read_at, alert_user_states.read_at),
		dismissed_at=COALESCE(excluded.dismissed_at, alert_user_states.dismissed_at)`,
		string(state.TenantID), string(state.AlertID), string(state.AdministratorID), formatNullableTS(state.ReadAt), formatNullableTS(state.DismissedAt))
	return store.MapError(err)
}

func (r platformRepo) DeleteOldResolvedAlerts(ctx context.Context, scope domain.TenantScope, cutoff time.Time) (int64, error) {
	if err := scope.Validate(); err != nil {
		return 0, err
	}
	if _, err := r.s.q().ExecContext(ctx, `DELETE FROM alert_user_states WHERE tenant_id=? AND alert_id IN
		(SELECT id FROM alerts WHERE tenant_id=? AND status='resolved' AND resolved_at IS NOT NULL AND resolved_at<?)`,
		string(scope.TenantID), string(scope.TenantID), formatTS(cutoff)); err != nil {
		return 0, store.MapError(err)
	}
	res, err := r.s.q().ExecContext(ctx, `DELETE FROM alerts WHERE tenant_id=? AND status='resolved' AND resolved_at IS NOT NULL AND resolved_at<?`,
		string(scope.TenantID), formatTS(cutoff))
	if err != nil {
		return 0, store.MapError(err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// --- operation templates ---

const operationTemplateColumns = `id, tenant_id, name, description, operation_type, parameters, requires_confirmation, created_at, updated_at, version`

func scanOperationTemplate(row interface{ Scan(...any) error }) (domain.OperationTemplate, error) {
	var t domain.OperationTemplate
	var req int
	var created, updated string
	var version int64
	if err := row.Scan(&t.ID, &t.TenantID, &t.Name, &t.Description, &t.OperationType, &t.Parameters, &req, &created, &updated, &version); err != nil {
		return t, store.MapError(err)
	}
	t.RequiresConfirmation = req != 0
	t.Version = domain.Version(version)
	var err error
	if t.CreatedAt, err = parseTS(created); err != nil {
		return t, err
	}
	if t.UpdatedAt, err = parseTS(updated); err != nil {
		return t, err
	}
	return t, nil
}

func (r platformRepo) CreateOperationTemplate(ctx context.Context, scope domain.TenantScope, template domain.OperationTemplate) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if template.TenantID == "" {
		template.TenantID = scope.TenantID
	}
	if template.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "template tenant does not match scope")
	}
	if err := template.Validate(); err != nil {
		return err
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO operation_templates
		(id, tenant_id, name, description, operation_type, parameters, requires_confirmation, created_at, updated_at, version)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, string(template.ID), string(template.TenantID), strings.TrimSpace(template.Name),
		template.Description, template.OperationType, template.Parameters, boolInt(template.RequiresConfirmation),
		formatTS(template.CreatedAt), formatTS(template.UpdatedAt), int(template.Version))
	if err != nil && store.IsUniqueViolation(err) {
		return domain.ConflictError("operation template name already exists")
	}
	return store.MapError(err)
}

func (r platformRepo) GetOperationTemplate(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.OperationTemplate, error) {
	if err := scope.Validate(); err != nil {
		return domain.OperationTemplate{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+operationTemplateColumns+` FROM operation_templates WHERE tenant_id=? AND id=?`, string(scope.TenantID), string(id))
	return scanOperationTemplate(row)
}

func (r platformRepo) GetOperationTemplateByName(ctx context.Context, scope domain.TenantScope, name string) (domain.OperationTemplate, error) {
	if err := scope.Validate(); err != nil {
		return domain.OperationTemplate{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+operationTemplateColumns+` FROM operation_templates WHERE tenant_id=? AND name=?`, string(scope.TenantID), strings.TrimSpace(name))
	return scanOperationTemplate(row)
}

func (r platformRepo) ListOperationTemplates(ctx context.Context, scope domain.TenantScope, limit int) ([]domain.OperationTemplate, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+operationTemplateColumns+` FROM operation_templates WHERE tenant_id=? ORDER BY name ASC LIMIT ?`,
		string(scope.TenantID), platformLimit(limit, 100, 500))
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.OperationTemplate
	for rows.Next() {
		item, scanErr := scanOperationTemplate(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r platformRepo) UpdateOperationTemplate(ctx context.Context, scope domain.TenantScope, template domain.OperationTemplate) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if template.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "template tenant does not match scope")
	}
	if err := template.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE operation_templates SET name=?, description=?, operation_type=?, parameters=?, requires_confirmation=?,
		updated_at=?, version=version+1 WHERE tenant_id=? AND id=? AND version=?`,
		strings.TrimSpace(template.Name), template.Description, template.OperationType, template.Parameters, boolInt(template.RequiresConfirmation),
		formatTS(template.UpdatedAt), string(scope.TenantID), string(template.ID), int(template.Version))
	if err != nil {
		if store.IsUniqueViolation(err) {
			return domain.ConflictError("operation template name already exists")
		}
		return store.MapError(err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return domain.ConflictError("operation template version conflict")
	}
	return nil
}

func (r platformRepo) DeleteOperationTemplate(ctx context.Context, scope domain.TenantScope, id domain.ID) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `DELETE FROM operation_templates WHERE tenant_id=? AND id=?`, string(scope.TenantID), string(id))
	if err != nil {
		return store.MapError(err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return domain.NotFoundError("operation template not found")
	}
	return nil
}

// --- monitoring metrics ---

const metricColumns = `id, tenant_id, server_id, instance_id, metric_name, labels, ts, value, granularity, created_at`

func scanMetric(row interface{ Scan(...any) error }) (domain.MonitoringMetric, error) {
	var m domain.MonitoringMetric
	var tenant, server, instance sql.NullString
	var ts, created string
	if err := row.Scan(&m.ID, &tenant, &server, &instance, &m.MetricName, &m.Labels, &ts, &m.Value, &m.Granularity, &created); err != nil {
		return m, store.MapError(err)
	}
	if tenant.Valid {
		id := domain.ID(tenant.String)
		m.TenantID = &id
	}
	if server.Valid {
		id := domain.ID(server.String)
		m.ServerID = &id
	}
	if instance.Valid {
		id := domain.ID(instance.String)
		m.InstanceID = &id
	}
	var err error
	if m.TS, err = parseTS(ts); err != nil {
		return m, err
	}
	if m.CreatedAt, err = parseTS(created); err != nil {
		return m, err
	}
	return m, nil
}

func (r platformRepo) InsertMetrics(ctx context.Context, scope domain.TenantScope, metrics []domain.MonitoringMetric) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if len(metrics) == 0 {
		return nil
	}
	if len(metrics) > 2000 {
		return domain.ValidationError("metrics", "too many metrics in one batch")
	}
	return r.s.WithTx(ctx, func(txStore store.Store) error {
		tx := txStore.(*Store)
		for _, m := range metrics {
			if m.TenantID == nil {
				id := scope.TenantID
				m.TenantID = &id
			}
			if *m.TenantID != scope.TenantID {
				return domain.ValidationError("tenant_id", "metric tenant does not match scope")
			}
			if err := m.Validate(); err != nil {
				return err
			}
			_, err := tx.q().ExecContext(ctx, `INSERT INTO monitoring_metrics
				(id, tenant_id, server_id, instance_id, metric_name, labels, ts, value, granularity, created_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				string(m.ID), nullableIDPtr(m.TenantID), nullableIDPtr(m.ServerID), nullableIDPtr(m.InstanceID), m.MetricName, m.Labels,
				formatTS(m.TS), m.Value, m.Granularity, formatTS(m.CreatedAt))
			if err != nil {
				return store.MapError(err)
			}
		}
		return nil
	})
}

func (r platformRepo) QueryMetrics(ctx context.Context, scope domain.TenantScope, filter store.MetricFilter) ([]domain.MonitoringMetric, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	query := `SELECT ` + metricColumns + ` FROM monitoring_metrics WHERE tenant_id=?`
	args := []any{string(scope.TenantID)}
	if filter.ServerID != nil {
		query += ` AND server_id=?`
		args = append(args, string(*filter.ServerID))
	}
	if filter.InstanceID != nil {
		query += ` AND instance_id=?`
		args = append(args, string(*filter.InstanceID))
	}
	if len(filter.MetricNames) > 0 {
		placeholders := make([]string, len(filter.MetricNames))
		for i, name := range filter.MetricNames {
			placeholders[i] = "?"
			args = append(args, name)
		}
		query += ` AND metric_name IN (` + strings.Join(placeholders, ",") + `)`
	}
	if filter.From != nil {
		query += ` AND ts>=?`
		args = append(args, formatTS(*filter.From))
	}
	if filter.To != nil {
		query += ` AND ts<?`
		args = append(args, formatTS(*filter.To))
	}
	if filter.Granularity != "" {
		query += ` AND granularity=?`
		args = append(args, filter.Granularity)
	}
	query += ` ORDER BY ts ASC, metric_name ASC, id ASC LIMIT ?`
	args = append(args, platformLimit(filter.Limit, 2000, 5000))
	rows, err := r.s.q().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.MonitoringMetric
	for rows.Next() {
		item, scanErr := scanMetric(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r platformRepo) ListMetricNames(ctx context.Context, scope domain.TenantScope, serverID *domain.ID) ([]string, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	query := `SELECT DISTINCT metric_name FROM monitoring_metrics WHERE tenant_id=?`
	args := []any{string(scope.TenantID)}
	if serverID != nil {
		query += ` AND server_id=?`
		args = append(args, string(*serverID))
	}
	query += ` ORDER BY metric_name ASC LIMIT 200`
	rows, err := r.s.q().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, store.MapError(err)
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

func (r platformRepo) DeleteMetricsBefore(ctx context.Context, scope domain.TenantScope, cutoff time.Time) (int64, error) {
	if err := scope.Validate(); err != nil {
		return 0, err
	}
	res, err := r.s.q().ExecContext(ctx, `DELETE FROM monitoring_metrics WHERE tenant_id=? AND ts<?`, string(scope.TenantID), formatTS(cutoff))
	if err != nil {
		return 0, store.MapError(err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

func (r platformRepo) LatestMetricTime(ctx context.Context, scope domain.TenantScope, serverID *domain.ID) (*time.Time, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	query := `SELECT MAX(ts) FROM monitoring_metrics WHERE tenant_id=?`
	args := []any{string(scope.TenantID)}
	if serverID != nil {
		query += ` AND server_id=?`
		args = append(args, string(*serverID))
	}
	var latest sql.NullString
	if err := r.s.q().QueryRowContext(ctx, query, args...).Scan(&latest); err != nil {
		return nil, store.MapError(err)
	}
	if !latest.Valid {
		return nil, nil
	}
	t, err := parseTS(latest.String)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// --- backups / restores ---

const backupColumns = `id, tenant_id, scope, server_id, instance_id, status, storage, location, encryption, key_fingerprint,
	manifest_sha256, size_bytes, schema_version, platform_version, created_by, created_at, verified_at, expires_at, failure_reason`

func scanBackup(row interface{ Scan(...any) error }) (domain.Backup, error) {
	var b domain.Backup
	var serverID, instanceID, createdBy, verifiedAt, expiresAt, failureReason sql.NullString
	var created string
	if err := row.Scan(&b.ID, &b.TenantID, &b.Scope, &serverID, &instanceID, &b.Status, &b.Storage, &b.Location, &b.Encryption,
		&b.KeyFingerprint, &b.ManifestSHA256, &b.SizeBytes, &b.SchemaVersion, &b.PlatformVersion, &createdBy, &created, &verifiedAt, &expiresAt, &failureReason); err != nil {
		return b, store.MapError(err)
	}
	if serverID.Valid {
		id := domain.ID(serverID.String)
		b.ServerID = &id
	}
	if instanceID.Valid {
		id := domain.ID(instanceID.String)
		b.InstanceID = &id
	}
	if createdBy.Valid {
		v := createdBy.String
		b.CreatedBy = &v
	}
	var err error
	if b.CreatedAt, err = parseTS(created); err != nil {
		return b, err
	}
	if b.VerifiedAt, err = nullTimePtr(verifiedAt); err != nil {
		return b, err
	}
	if b.ExpiresAt, err = nullTimePtr(expiresAt); err != nil {
		return b, err
	}
	if failureReason.Valid {
		v := failureReason.String
		b.FailureReason = &v
	}
	return b, nil
}

func (r platformRepo) CreateBackup(ctx context.Context, scope domain.TenantScope, backup domain.Backup) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if backup.TenantID == "" {
		backup.TenantID = scope.TenantID
	}
	if backup.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "backup tenant does not match scope")
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO backups
		(id, tenant_id, scope, server_id, instance_id, status, storage, location, encryption, key_fingerprint, manifest_sha256, size_bytes, schema_version, platform_version, created_by, created_at, verified_at, expires_at, failure_reason)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		string(backup.ID), string(backup.TenantID), backup.Scope, nullableIDPtr(backup.ServerID), nullableIDPtr(backup.InstanceID), backup.Status,
		backup.Storage, backup.Location, backup.Encryption, backup.KeyFingerprint, backup.ManifestSHA256, backup.SizeBytes, backup.SchemaVersion,
		backup.PlatformVersion, nullableStringPtr(backup.CreatedBy), formatTS(backup.CreatedAt), formatNullableTS(backup.VerifiedAt),
		formatNullableTS(backup.ExpiresAt), nullableStringPtr(backup.FailureReason))
	return store.MapError(err)
}

func (r platformRepo) GetBackup(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.Backup, error) {
	if err := scope.Validate(); err != nil {
		return domain.Backup{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+backupColumns+` FROM backups WHERE tenant_id=? AND id=?`, string(scope.TenantID), string(id))
	return scanBackup(row)
}

func (r platformRepo) ListBackups(ctx context.Context, scope domain.TenantScope, filter store.BackupFilter) ([]domain.Backup, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	query := `SELECT ` + backupColumns + ` FROM backups WHERE tenant_id=?`
	args := []any{string(scope.TenantID)}
	if filter.Status != "" {
		query += ` AND status=?`
		args = append(args, filter.Status)
	}
	if filter.Scope != "" {
		query += ` AND scope=?`
		args = append(args, filter.Scope)
	}
	if filter.BeforeTS != nil && filter.BeforeID != nil {
		query += ` AND (created_at<? OR (created_at=? AND id<?))`
		ts := formatTS(*filter.BeforeTS)
		args = append(args, ts, ts, string(*filter.BeforeID))
	}
	query += ` ORDER BY created_at DESC, id DESC LIMIT ?`
	args = append(args, platformLimit(filter.Limit, 50, 200))
	rows, err := r.s.q().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.Backup
	for rows.Next() {
		item, scanErr := scanBackup(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r platformRepo) UpdateBackup(ctx context.Context, scope domain.TenantScope, backup domain.Backup) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if backup.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "backup tenant does not match scope")
	}
	_, err := r.s.q().ExecContext(ctx, `UPDATE backups SET status=?, location=?, key_fingerprint=?, manifest_sha256=?, size_bytes=?, schema_version=?,
		platform_version=?, verified_at=?, expires_at=?, failure_reason=? WHERE tenant_id=? AND id=?`,
		backup.Status, backup.Location, backup.KeyFingerprint, backup.ManifestSHA256, backup.SizeBytes, backup.SchemaVersion, backup.PlatformVersion,
		formatNullableTS(backup.VerifiedAt), formatNullableTS(backup.ExpiresAt), nullableStringPtr(backup.FailureReason),
		string(scope.TenantID), string(backup.ID))
	return store.MapError(err)
}

const restoreColumns = `id, tenant_id, backup_id, target_server_id, status, operation_task_id, pre_restore_backup_id, plan, result, performed_by, started_at, completed_at`

func scanRestore(row interface{ Scan(...any) error }) (domain.RestoreOperation, error) {
	var op domain.RestoreOperation
	var taskID, preBackup, performedBy, startedAt, completedAt sql.NullString
	if err := row.Scan(&op.ID, &op.TenantID, &op.BackupID, &op.TargetServerID, &op.Status, &taskID, &preBackup, &op.Plan, &op.Result, &performedBy, &startedAt, &completedAt); err != nil {
		return op, store.MapError(err)
	}
	if taskID.Valid {
		id := domain.ID(taskID.String)
		op.OperationTaskID = &id
	}
	if preBackup.Valid {
		id := domain.ID(preBackup.String)
		op.PreRestoreBackupID = &id
	}
	if performedBy.Valid {
		v := performedBy.String
		op.PerformedBy = &v
	}
	var err error
	if op.StartedAt, err = nullTimePtr(startedAt); err != nil {
		return op, err
	}
	if op.CompletedAt, err = nullTimePtr(completedAt); err != nil {
		return op, err
	}
	return op, nil
}

func (r platformRepo) CreateRestoreOperation(ctx context.Context, scope domain.TenantScope, op domain.RestoreOperation) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if op.TenantID == "" {
		op.TenantID = scope.TenantID
	}
	if op.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "restore tenant does not match scope")
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO restore_operations
		(id, tenant_id, backup_id, target_server_id, status, operation_task_id, pre_restore_backup_id, plan, result, performed_by, started_at, completed_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, string(op.ID), string(op.TenantID), string(op.BackupID), string(op.TargetServerID),
		op.Status, nullableIDPtr(op.OperationTaskID), nullableIDPtr(op.PreRestoreBackupID), op.Plan, op.Result, nullableStringPtr(op.PerformedBy),
		formatNullableTS(op.StartedAt), formatNullableTS(op.CompletedAt))
	return store.MapError(err)
}

func (r platformRepo) GetRestoreOperation(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.RestoreOperation, error) {
	if err := scope.Validate(); err != nil {
		return domain.RestoreOperation{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+restoreColumns+` FROM restore_operations WHERE tenant_id=? AND id=?`, string(scope.TenantID), string(id))
	return scanRestore(row)
}

func (r platformRepo) ListRestoreOperations(ctx context.Context, scope domain.TenantScope, filter store.RestoreFilter) ([]domain.RestoreOperation, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	query := `SELECT ` + restoreColumns + ` FROM restore_operations WHERE tenant_id=?`
	args := []any{string(scope.TenantID)}
	if filter.Status != "" {
		query += ` AND status=?`
		args = append(args, filter.Status)
	}
	if filter.BeforeTS != nil && filter.BeforeID != nil {
		query += ` AND (COALESCE(started_at, completed_at)<? OR (COALESCE(started_at, completed_at)=? AND id<?))`
		ts := formatTS(*filter.BeforeTS)
		args = append(args, ts, ts, string(*filter.BeforeID))
	}
	query += ` ORDER BY COALESCE(started_at, completed_at) DESC, id DESC LIMIT ?`
	args = append(args, platformLimit(filter.Limit, 50, 200))
	rows, err := r.s.q().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.RestoreOperation
	for rows.Next() {
		item, scanErr := scanRestore(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r platformRepo) UpdateRestoreOperation(ctx context.Context, scope domain.TenantScope, op domain.RestoreOperation) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if op.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "restore tenant does not match scope")
	}
	_, err := r.s.q().ExecContext(ctx, `UPDATE restore_operations SET status=?, operation_task_id=?, pre_restore_backup_id=?, plan=?, result=?, performed_by=?, started_at=?, completed_at=?
		WHERE tenant_id=? AND id=?`, op.Status, nullableIDPtr(op.OperationTaskID), nullableIDPtr(op.PreRestoreBackupID), op.Plan, op.Result,
		nullableStringPtr(op.PerformedBy), formatNullableTS(op.StartedAt), formatNullableTS(op.CompletedAt), string(scope.TenantID), string(op.ID))
	return store.MapError(err)
}

// --- scheduled jobs ---

const jobColumns = `id, tenant_id, name, kind, schedule_cron, timezone, enabled, payload, next_run_at, last_run_at, last_status, lease_owner, lease_expires_at, created_at, updated_at, version`

func scanJob(row interface{ Scan(...any) error }) (domain.ScheduledJob, error) {
	var j domain.ScheduledJob
	var tenant, nextRun, lastRun, lastStatus, leaseOwner, leaseExpires sql.NullString
	var enabled int
	var created, updated string
	var version int64
	if err := row.Scan(&j.ID, &tenant, &j.Name, &j.Kind, &j.ScheduleCron, &j.Timezone, &enabled, &j.Payload, &nextRun, &lastRun, &lastStatus, &leaseOwner, &leaseExpires, &created, &updated, &version); err != nil {
		return j, store.MapError(err)
	}
	if tenant.Valid {
		id := domain.ID(tenant.String)
		j.TenantID = &id
	}
	j.Enabled = enabled != 0
	j.Version = domain.Version(version)
	var err error
	if j.NextRunAt, err = nullTimePtr(nextRun); err != nil {
		return j, err
	}
	if j.LastRunAt, err = nullTimePtr(lastRun); err != nil {
		return j, err
	}
	if lastStatus.Valid {
		v := lastStatus.String
		j.LastStatus = &v
	}
	if leaseOwner.Valid {
		v := leaseOwner.String
		j.LeaseOwner = &v
	}
	if j.LeaseExpiresAt, err = nullTimePtr(leaseExpires); err != nil {
		return j, err
	}
	if j.CreatedAt, err = parseTS(created); err != nil {
		return j, err
	}
	if j.UpdatedAt, err = parseTS(updated); err != nil {
		return j, err
	}
	return j, nil
}

func (r platformRepo) CreateScheduledJob(ctx context.Context, scope domain.TenantScope, job domain.ScheduledJob) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if job.TenantID == nil {
		id := scope.TenantID
		job.TenantID = &id
	}
	if *job.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "job tenant does not match scope")
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO scheduled_jobs
		(id, tenant_id, name, kind, schedule_cron, timezone, enabled, payload, next_run_at, last_run_at, last_status, lease_owner, lease_expires_at, created_at, updated_at, version)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, string(job.ID), string(*job.TenantID), strings.TrimSpace(job.Name), job.Kind,
		job.ScheduleCron, job.Timezone, boolInt(job.Enabled), job.Payload, formatNullableTS(job.NextRunAt), formatNullableTS(job.LastRunAt),
		nullableStringPtr(job.LastStatus), nullableStringPtr(job.LeaseOwner), formatNullableTS(job.LeaseExpiresAt), formatTS(job.CreatedAt), formatTS(job.UpdatedAt), int(job.Version))
	if err != nil && store.IsUniqueViolation(err) {
		return domain.ConflictError("scheduled job name already exists")
	}
	return store.MapError(err)
}

func (r platformRepo) GetScheduledJob(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.ScheduledJob, error) {
	if err := scope.Validate(); err != nil {
		return domain.ScheduledJob{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+jobColumns+` FROM scheduled_jobs WHERE tenant_id=? AND id=?`, string(scope.TenantID), string(id))
	return scanJob(row)
}

func (r platformRepo) GetScheduledJobByName(ctx context.Context, scope domain.TenantScope, name string) (domain.ScheduledJob, error) {
	if err := scope.Validate(); err != nil {
		return domain.ScheduledJob{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+jobColumns+` FROM scheduled_jobs WHERE tenant_id=? AND name=?`, string(scope.TenantID), strings.TrimSpace(name))
	return scanJob(row)
}

func (r platformRepo) ListScheduledJobs(ctx context.Context, scope domain.TenantScope, limit int) ([]domain.ScheduledJob, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+jobColumns+` FROM scheduled_jobs WHERE tenant_id=? ORDER BY name ASC LIMIT ?`,
		string(scope.TenantID), platformLimit(limit, 100, 500))
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.ScheduledJob
	for rows.Next() {
		item, scanErr := scanJob(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r platformRepo) UpdateScheduledJob(ctx context.Context, scope domain.TenantScope, job domain.ScheduledJob) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if job.TenantID == nil || *job.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "job tenant does not match scope")
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE scheduled_jobs SET name=?, kind=?, schedule_cron=?, timezone=?, enabled=?, payload=?, next_run_at=?, updated_at=?, version=version+1
		WHERE tenant_id=? AND id=? AND version=?`, strings.TrimSpace(job.Name), job.Kind, job.ScheduleCron, job.Timezone, boolInt(job.Enabled), job.Payload,
		formatNullableTS(job.NextRunAt), formatTS(job.UpdatedAt), string(scope.TenantID), string(job.ID), int(job.Version))
	if err != nil {
		if store.IsUniqueViolation(err) {
			return domain.ConflictError("scheduled job name already exists")
		}
		return store.MapError(err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return domain.ConflictError("scheduled job version conflict")
	}
	return nil
}

func (r platformRepo) DeleteScheduledJob(ctx context.Context, scope domain.TenantScope, id domain.ID) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `DELETE FROM scheduled_jobs WHERE tenant_id=? AND id=?`, string(scope.TenantID), string(id))
	if err != nil {
		return store.MapError(err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return domain.NotFoundError("scheduled job not found")
	}
	return nil
}

func (r platformRepo) ListDueScheduledJobs(ctx context.Context, now time.Time, limit int) ([]domain.ScheduledJob, error) {
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+jobColumns+` FROM scheduled_jobs
		WHERE enabled=1 AND next_run_at IS NOT NULL AND next_run_at<=? AND (lease_expires_at IS NULL OR lease_expires_at<=?)
		ORDER BY next_run_at ASC LIMIT ?`, formatTS(now), formatTS(now), platformLimit(limit, 20, 100))
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.ScheduledJob
	for rows.Next() {
		item, scanErr := scanJob(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r platformRepo) TryLeaseScheduledJob(ctx context.Context, id domain.ID, owner string, now, leaseExpires time.Time) (bool, error) {
	res, err := r.s.q().ExecContext(ctx, `UPDATE scheduled_jobs SET lease_owner=?, lease_expires_at=? WHERE id=? AND enabled=1 AND (lease_expires_at IS NULL OR lease_expires_at<=?)`,
		owner, formatTS(leaseExpires), string(id), formatTS(now))
	if err != nil {
		return false, store.MapError(err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (r platformRepo) CompleteScheduledJob(ctx context.Context, id domain.ID, owner string, lastRun time.Time, nextRun *time.Time, status string) error {
	_, err := r.s.q().ExecContext(ctx, `UPDATE scheduled_jobs SET last_run_at=?, next_run_at=?, last_status=?, lease_owner=NULL, lease_expires_at=NULL, updated_at=?
		WHERE id=? AND lease_owner=?`, formatTS(lastRun), formatNullableTS(nextRun), status, formatTS(lastRun), string(id), owner)
	return store.MapError(err)
}

// --- search ---

func (r platformRepo) SearchUsers(ctx context.Context, scope domain.TenantScope, query string, limit int) ([]domain.ClientUser, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	pattern := likePattern(query)
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+clientUserColumns+` FROM users WHERE tenant_id=?
		AND (LOWER(username) LIKE ? ESCAPE '\' OR LOWER(display_name) LIKE ? ESCAPE '\' OR LOWER(notes) LIKE ? ESCAPE '\')
		ORDER BY created_at DESC, id DESC LIMIT ?`, string(scope.TenantID), pattern, pattern, pattern, platformLimit(limit, 10, 50))
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.ClientUser
	for rows.Next() {
		item, scanErr := scanClientUser(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r platformRepo) SearchSubscriptions(ctx context.Context, scope domain.TenantScope, query string, limit int) ([]domain.Subscription, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	pattern := likePattern(query)
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+subscriptionColumns+` FROM subscriptions WHERE tenant_id=?
		AND (token_prefix LIKE ? ESCAPE '\' OR user_id IN (SELECT id FROM users WHERE tenant_id=? AND LOWER(username) LIKE ? ESCAPE '\'))
		ORDER BY created_at DESC, id DESC LIMIT ?`, string(scope.TenantID), pattern, string(scope.TenantID), pattern, platformLimit(limit, 10, 50))
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.Subscription
	for rows.Next() {
		item, scanErr := scanSubscription(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r platformRepo) SearchInstances(ctx context.Context, scope domain.TenantScope, query string, limit int) ([]domain.HysteriaInstance, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	pattern := likePattern(query)
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+instanceColumns+` FROM hysteria_instances WHERE tenant_id=?
		AND (LOWER(name) LIKE ? ESCAPE '\' OR LOWER(status) LIKE ? ESCAPE '\') ORDER BY created_at DESC, id DESC LIMIT ?`,
		string(scope.TenantID), pattern, pattern, platformLimit(limit, 10, 50))
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.HysteriaInstance
	for rows.Next() {
		item, scanErr := scanHysteriaInstance(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r platformRepo) SearchOperations(ctx context.Context, scope domain.TenantScope, query string, limit int) ([]domain.OperationTask, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	pattern := likePattern(query)
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+taskColumns+` FROM operation_tasks WHERE tenant_id=?
		AND (LOWER(type) LIKE ? ESCAPE '\' OR LOWER(target_id) LIKE ? ESCAPE '\' OR LOWER(status) LIKE ? ESCAPE '\')
		ORDER BY created_at DESC, id DESC LIMIT ?`, string(scope.TenantID), pattern, pattern, pattern, platformLimit(limit, 10, 50))
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.OperationTask
	for rows.Next() {
		item, scanErr := scanTask(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r platformRepo) SearchAudit(ctx context.Context, scope domain.TenantScope, query string, limit int) ([]domain.AuditEvent, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	pattern := likePattern(query)
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+auditColumns+` FROM audit_events WHERE tenant_id=?
		AND (LOWER(action) LIKE ? ESCAPE '\' OR LOWER(resource_type) LIKE ? ESCAPE '\' OR LOWER(COALESCE(resource_id,'')) LIKE ? ESCAPE '\' OR LOWER(metadata) LIKE ? ESCAPE '\')
		ORDER BY ts DESC, id DESC LIMIT ?`, string(scope.TenantID), pattern, pattern, pattern, pattern, platformLimit(limit, 10, 50))
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.AuditEvent
	for rows.Next() {
		item, scanErr := scanAuditEvent(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}
