package app

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"runtime/debug"
	"sort"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/config"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/schedule"
	"h2mp.local/h2mp/internal/store"
	"h2mp.local/h2mp/internal/store/migrations"
	"h2mp.local/h2mp/internal/version"
)

func adminIDFromPrincipal(principal *Principal) (domain.ID, error) {
	if principal == nil || principal.AdministratorID == nil {
		return "", domain.NewError(domain.ProblemForbidden, "administrator session required")
	}
	return *principal.AdministratorID, nil
}

// --- dashboard preferences and saved views ---

type DashboardPreferenceView struct {
	AdministratorID domain.ID       `json:"administrator_id"`
	Dashboard       json.RawMessage `json:"dashboard"`
	RefreshSeconds  int             `json:"refresh_seconds"`
	UpdatedAt       *time.Time      `json:"updated_at,omitempty"`
}

func defaultDashboardConfig(principal *Principal) json.RawMessage {
	widgets := []string{"total_users", "active_users", "total_instances", "instance_health", "traffic_usage", "active_alerts"}
	if principal != nil && !principal.HasPermission("monitoring:read") {
		widgets = []string{"total_users", "active_users", "total_instances", "instance_health", "traffic_usage"}
	}
	raw, _ := json.Marshal(map[string]any{
		"widgets": widgets,
		"hidden":  []string{},
		"order":   widgets,
		"layout":  "grid",
	})
	return raw
}

func (s *Service) GetDashboardPreference(ctx context.Context, principal *Principal) (DashboardPreferenceView, error) {
	adminID, err := adminIDFromPrincipal(principal)
	if err != nil {
		return DashboardPreferenceView{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return DashboardPreferenceView{}, err
	}
	pref, err := s.store.Preferences().GetAdminPreference(ctx, scope, adminID)
	if err != nil {
		if !domain.IsCode(err, domain.ProblemNotFound) {
			return DashboardPreferenceView{}, err
		}
		return DashboardPreferenceView{
			AdministratorID: adminID, Dashboard: defaultDashboardConfig(principal), RefreshSeconds: 30,
		}, nil
	}
	updated := pref.UpdatedAt
	return DashboardPreferenceView{
		AdministratorID: adminID, Dashboard: json.RawMessage(pref.Dashboard), RefreshSeconds: pref.RefreshSeconds, UpdatedAt: &updated,
	}, nil
}

type UpdateDashboardPreferenceInput struct {
	Dashboard      json.RawMessage
	RefreshSeconds *int
}

func (s *Service) UpdateDashboardPreference(ctx context.Context, principal *Principal, input UpdateDashboardPreferenceInput) (DashboardPreferenceView, error) {
	adminID, err := adminIDFromPrincipal(principal)
	if err != nil {
		return DashboardPreferenceView{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return DashboardPreferenceView{}, err
	}
	if len(input.Dashboard) == 0 || len(input.Dashboard) > 32768 || !json.Valid(input.Dashboard) {
		return DashboardPreferenceView{}, domain.ValidationError("dashboard", "must be valid JSON up to 32 KiB")
	}
	var doc map[string]any
	if err := json.Unmarshal(input.Dashboard, &doc); err != nil || doc == nil {
		return DashboardPreferenceView{}, domain.ValidationError("dashboard", "must be a JSON object")
	}
	refresh := 30
	if existing, err := s.store.Preferences().GetAdminPreference(ctx, scope, adminID); err == nil {
		refresh = existing.RefreshSeconds
	}
	if input.RefreshSeconds != nil {
		if *input.RefreshSeconds < 5 || *input.RefreshSeconds > 600 {
			return DashboardPreferenceView{}, domain.ValidationError("refresh_seconds", "must be between 5 and 600")
		}
		refresh = *input.RefreshSeconds
	}
	now := s.now()
	pref := domain.AdminPreference{AdministratorID: adminID, TenantID: principal.TenantID, Dashboard: string(input.Dashboard), RefreshSeconds: refresh, UpdatedAt: now}
	if err := pref.Validate(); err != nil {
		return DashboardPreferenceView{}, err
	}
	if err := s.store.Preferences().UpsertAdminPreference(ctx, scope, pref); err != nil {
		return DashboardPreferenceView{}, err
	}
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
		Action: "preferences.dashboard.updated", ResourceType: "admin_preference", ResourceID: stringPtr(string(adminID)),
		Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"refresh_seconds": refresh, "widgets": doc["widgets"]}),
	})
	return s.GetDashboardPreference(ctx, principal)
}

type SavedViewInput struct {
	Resource  string
	Name      string
	Filters   json.RawMessage
	Sort      string
	Columns   json.RawMessage
	PageSize  int
	IsDefault bool
}

func savedViewFilters(raw json.RawMessage) string {
	if len(raw) == 0 || !json.Valid(raw) {
		return "{}"
	}
	return string(raw)
}

func savedViewColumns(raw json.RawMessage) string {
	if len(raw) == 0 || !json.Valid(raw) {
		return "[]"
	}
	return string(raw)
}

func (s *Service) ListSavedViews(ctx context.Context, principal *Principal, resource string) ([]domain.SavedView, error) {
	adminID, err := adminIDFromPrincipal(principal)
	if err != nil {
		return nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	resource = strings.TrimSpace(resource)
	if resource != "" && !domain.ValidSavedViewResource(resource) {
		return nil, domain.ValidationError("resource", "unsupported saved view resource")
	}
	items, err := s.store.Preferences().ListSavedViews(ctx, scope, adminID, resource)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []domain.SavedView{}
	}
	return items, nil
}

func (s *Service) CreateSavedView(ctx context.Context, principal *Principal, input SavedViewInput) (domain.SavedView, error) {
	adminID, err := adminIDFromPrincipal(principal)
	if err != nil {
		return domain.SavedView{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return domain.SavedView{}, err
	}
	id, err := s.nextID()
	if err != nil {
		return domain.SavedView{}, err
	}
	now := s.now()
	view := domain.SavedView{
		ID: id, TenantID: principal.TenantID, AdministratorID: adminID, Resource: strings.TrimSpace(input.Resource),
		Name: strings.TrimSpace(input.Name), Filters: savedViewFilters(input.Filters), Sort: strings.TrimSpace(input.Sort),
		Columns: savedViewColumns(input.Columns), PageSize: input.PageSize, IsDefault: input.IsDefault, CreatedAt: now, UpdatedAt: now,
	}
	if view.PageSize == 0 {
		view.PageSize = 50
	}
	if err := view.Validate(); err != nil {
		return domain.SavedView{}, err
	}
	if err := s.store.WithTx(ctx, func(tx store.Store) error {
		if view.IsDefault {
			if err := tx.Preferences().ClearDefaultSavedViews(ctx, scope, adminID, view.Resource, view.ID); err != nil {
				return err
			}
		}
		if err := tx.Preferences().CreateSavedView(ctx, scope, view); err != nil {
			return err
		}
		_, err := s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "saved_view.created", ResourceType: "saved_view", ResourceID: stringPtr(string(view.ID)),
			Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"resource": view.Resource, "name": view.Name}),
		})
		return err
	}); err != nil {
		return domain.SavedView{}, err
	}
	return view, nil
}

func (s *Service) UpdateSavedView(ctx context.Context, principal *Principal, id domain.ID, input SavedViewInput) (domain.SavedView, error) {
	adminID, err := adminIDFromPrincipal(principal)
	if err != nil {
		return domain.SavedView{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return domain.SavedView{}, err
	}
	var out domain.SavedView
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		view, err := tx.Preferences().GetSavedView(ctx, scope, adminID, id)
		if err != nil {
			return err
		}
		if input.Resource != "" {
			view.Resource = strings.TrimSpace(input.Resource)
		}
		if input.Name != "" {
			view.Name = strings.TrimSpace(input.Name)
		}
		if len(input.Filters) > 0 {
			view.Filters = savedViewFilters(input.Filters)
		}
		if input.Sort != "" {
			view.Sort = strings.TrimSpace(input.Sort)
		}
		if len(input.Columns) > 0 {
			view.Columns = savedViewColumns(input.Columns)
		}
		if input.PageSize > 0 {
			view.PageSize = input.PageSize
		}
		view.IsDefault = input.IsDefault
		view.UpdatedAt = s.now()
		if err := view.Validate(); err != nil {
			return err
		}
		if view.IsDefault {
			if err := tx.Preferences().ClearDefaultSavedViews(ctx, scope, adminID, view.Resource, view.ID); err != nil {
				return err
			}
		}
		if err := tx.Preferences().UpdateSavedView(ctx, scope, view); err != nil {
			return err
		}
		out = view
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "saved_view.updated", ResourceType: "saved_view", ResourceID: stringPtr(string(view.ID)),
			Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"resource": view.Resource, "name": view.Name}),
		})
		return err
	})
	return out, err
}

func (s *Service) DeleteSavedView(ctx context.Context, principal *Principal, id domain.ID) error {
	adminID, err := adminIDFromPrincipal(principal)
	if err != nil {
		return err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return err
	}
	return s.store.WithTx(ctx, func(tx store.Store) error {
		if err := tx.Preferences().DeleteSavedView(ctx, scope, adminID, id); err != nil {
			return err
		}
		_, err := s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "saved_view.deleted", ResourceType: "saved_view", ResourceID: stringPtr(string(id)),
			Outcome: domain.AuditSuccess, Metadata: `{}`,
		})
		return err
	})
}

// --- user groups and notes ---

type UserGroupInput struct {
	Name        string
	Description string
}

func (s *Service) CreateUserGroup(ctx context.Context, principal *Principal, input UserGroupInput) (domain.UserGroup, error) {
	if err := s.Authorize(ctx, principal, "user:write"); err != nil {
		return domain.UserGroup{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return domain.UserGroup{}, err
	}
	id, err := s.nextID()
	if err != nil {
		return domain.UserGroup{}, err
	}
	now := s.now()
	group := domain.UserGroup{ID: id, TenantID: principal.TenantID, Name: strings.TrimSpace(input.Name), Description: strings.TrimSpace(input.Description), CreatedAt: now, UpdatedAt: now, Version: 1}
	if err := group.Validate(); err != nil {
		return domain.UserGroup{}, err
	}
	if err := s.store.WithTx(ctx, func(tx store.Store) error {
		if err := tx.UserAdmin().CreateUserGroup(ctx, scope, group); err != nil {
			return err
		}
		_, err := s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "user_group.created", ResourceType: "user_group", ResourceID: stringPtr(string(id)),
			Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"name": group.Name}),
		})
		return err
	}); err != nil {
		return domain.UserGroup{}, err
	}
	return group, nil
}

func (s *Service) ListUserGroups(ctx context.Context, principal *Principal, limit int) ([]domain.UserGroup, error) {
	if err := s.Authorize(ctx, principal, "user:read"); err != nil {
		return nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	items, err := s.store.UserAdmin().ListUserGroups(ctx, scope, limit)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []domain.UserGroup{}
	}
	return items, nil
}

func (s *Service) GetUserGroup(ctx context.Context, principal *Principal, id domain.ID) (domain.UserGroup, []domain.ID, error) {
	if err := s.Authorize(ctx, principal, "user:read"); err != nil {
		return domain.UserGroup{}, nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return domain.UserGroup{}, nil, err
	}
	group, err := s.store.UserAdmin().GetUserGroup(ctx, scope, id)
	if err != nil {
		return domain.UserGroup{}, nil, err
	}
	members, err := s.store.UserAdmin().ListGroupMemberIDs(ctx, scope, id)
	if err != nil {
		return domain.UserGroup{}, nil, err
	}
	if members == nil {
		members = []domain.ID{}
	}
	return group, members, nil
}

func (s *Service) UpdateUserGroup(ctx context.Context, principal *Principal, id domain.ID, input UserGroupInput, expectedVersion *domain.Version) (domain.UserGroup, error) {
	if err := s.Authorize(ctx, principal, "user:write"); err != nil {
		return domain.UserGroup{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return domain.UserGroup{}, err
	}
	var out domain.UserGroup
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		group, err := tx.UserAdmin().GetUserGroup(ctx, scope, id)
		if err != nil {
			return err
		}
		if expectedVersion != nil && group.Version != *expectedVersion {
			return domain.NewError(domain.ProblemPreconditionFailed, "group version conflict")
		}
		if input.Name != "" {
			group.Name = strings.TrimSpace(input.Name)
		}
		group.Description = strings.TrimSpace(input.Description)
		group.UpdatedAt = s.now()
		if err := group.Validate(); err != nil {
			return err
		}
		if err := tx.UserAdmin().UpdateUserGroup(ctx, scope, group); err != nil {
			return err
		}
		group.Version++
		out = group
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "user_group.updated", ResourceType: "user_group", ResourceID: stringPtr(string(group.ID)),
			Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"name": group.Name, "version": group.Version}),
		})
		return err
	})
	return out, err
}

func (s *Service) DeleteUserGroup(ctx context.Context, principal *Principal, id domain.ID) error {
	if err := s.Authorize(ctx, principal, "user:write"); err != nil {
		return err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return err
	}
	return s.store.WithTx(ctx, func(tx store.Store) error {
		if err := tx.UserAdmin().DeleteUserGroup(ctx, scope, id); err != nil {
			return err
		}
		_, err := s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "user_group.deleted", ResourceType: "user_group", ResourceID: stringPtr(string(id)),
			Outcome: domain.AuditSuccess, Metadata: `{}`,
		})
		return err
	})
}

func (s *Service) ReplaceUserGroupMembers(ctx context.Context, principal *Principal, groupID domain.ID, userIDs []string) ([]domain.ID, error) {
	if err := s.Authorize(ctx, principal, "user:write"); err != nil {
		return nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	parsed := make([]domain.ID, 0, len(userIDs))
	seen := map[domain.ID]bool{}
	for _, raw := range userIDs {
		id, err := domain.ParseID(strings.TrimSpace(raw))
		if err != nil {
			return nil, domain.ValidationError("user_ids", "invalid user id")
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		parsed = append(parsed, id)
	}
	now := s.now()
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		if err := tx.UserAdmin().ReplaceGroupMembers(ctx, scope, groupID, parsed, now); err != nil {
			return err
		}
		_, err := s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "user_group.members_updated", ResourceType: "user_group", ResourceID: stringPtr(string(groupID)),
			Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"member_count": len(parsed)}),
		})
		return err
	})
	return parsed, err
}

type UserNoteInput struct {
	Body string
}

func (s *Service) ListUserNotes(ctx context.Context, principal *Principal, userID domain.ID, limit int) ([]domain.UserNote, error) {
	if err := s.Authorize(ctx, principal, "user:read"); err != nil {
		return nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	if _, err := s.store.Users().Get(ctx, scope, userID); err != nil {
		return nil, err
	}
	items, err := s.store.UserAdmin().ListUserNotes(ctx, scope, userID, limit)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []domain.UserNote{}
	}
	return items, nil
}

func (s *Service) CreateUserNote(ctx context.Context, principal *Principal, userID domain.ID, input UserNoteInput) (domain.UserNote, error) {
	if err := s.Authorize(ctx, principal, "user:write"); err != nil {
		return domain.UserNote{}, err
	}
	adminID, err := adminIDFromPrincipal(principal)
	if err != nil {
		return domain.UserNote{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return domain.UserNote{}, err
	}
	id, err := s.nextID()
	if err != nil {
		return domain.UserNote{}, err
	}
	now := s.now()
	note := domain.UserNote{ID: id, TenantID: principal.TenantID, UserID: userID, AuthorID: adminID, Body: strings.TrimSpace(input.Body), CreatedAt: now, UpdatedAt: now, Version: 1}
	if err := note.Validate(); err != nil {
		return domain.UserNote{}, err
	}
	if err := s.store.WithTx(ctx, func(tx store.Store) error {
		if err := tx.UserAdmin().CreateUserNote(ctx, scope, note); err != nil {
			return err
		}
		_, err := s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "user_note.created", ResourceType: "user_note", ResourceID: stringPtr(string(id)),
			Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"user_id": string(userID)}),
		})
		return err
	}); err != nil {
		return domain.UserNote{}, err
	}
	return note, nil
}

func (s *Service) UpdateUserNote(ctx context.Context, principal *Principal, noteID domain.ID, input UserNoteInput, expectedVersion *domain.Version) (domain.UserNote, error) {
	if err := s.Authorize(ctx, principal, "user:write"); err != nil {
		return domain.UserNote{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return domain.UserNote{}, err
	}
	var out domain.UserNote
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		note, err := tx.UserAdmin().GetUserNote(ctx, scope, noteID)
		if err != nil {
			return err
		}
		if expectedVersion != nil && note.Version != *expectedVersion {
			return domain.NewError(domain.ProblemPreconditionFailed, "note version conflict")
		}
		note.Body = strings.TrimSpace(input.Body)
		note.UpdatedAt = s.now()
		if err := note.Validate(); err != nil {
			return err
		}
		if err := tx.UserAdmin().UpdateUserNote(ctx, scope, note); err != nil {
			return err
		}
		note.Version++
		out = note
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "user_note.updated", ResourceType: "user_note", ResourceID: stringPtr(string(note.ID)),
			Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"user_id": string(note.UserID), "version": note.Version}),
		})
		return err
	})
	return out, err
}

func (s *Service) DeleteUserNote(ctx context.Context, principal *Principal, noteID domain.ID) error {
	if err := s.Authorize(ctx, principal, "user:write"); err != nil {
		return err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return err
	}
	return s.store.WithTx(ctx, func(tx store.Store) error {
		note, err := tx.UserAdmin().GetUserNote(ctx, scope, noteID)
		if err != nil {
			return err
		}
		if err := tx.UserAdmin().DeleteUserNote(ctx, scope, noteID); err != nil {
			return err
		}
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "user_note.deleted", ResourceType: "user_note", ResourceID: stringPtr(string(noteID)),
			Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"user_id": string(note.UserID)}),
		})
		return err
	})
}

// --- user detail, timeline, bulk, import/export ---

// UserDetailUser is the flattened client-user shape returned inside user
// detail responses. The public UserView wrapper is intentionally not nested
// here so browser clients can consume detail.user like any other user row.
type UserDetailUser struct {
	domain.ClientUser
	Credential  *CredentialView  `json:"credential,omitempty"`
	Credentials []CredentialView `json:"credentials,omitempty"`
}

type UserDetailView struct {
	User           UserDetailUser         `json:"user"`
	Groups         []domain.UserGroup     `json:"groups"`
	Notes          []domain.UserNote      `json:"notes"`
	Subscription   *domain.Subscription   `json:"subscription,omitempty"`
	Quotas         []QuotaView            `json:"quotas"`
	Usage          *UserUsageView         `json:"usage,omitempty"`
	Instances      []string               `json:"instance_ids"`
	Operations     []domain.OperationTask `json:"recent_operations"`
	Audit          []domain.AuditEvent    `json:"recent_audit"`
	OnlineSessions []domain.OnlineSession `json:"online_sessions"`
}

func (s *Service) GetUserDetail(ctx context.Context, principal *Principal, userID domain.ID) (UserDetailView, error) {
	var out UserDetailView
	view, err := s.GetUser(ctx, principal, userID)
	if err != nil {
		return out, err
	}
	out.User = UserDetailUser{ClientUser: view.User, Credential: view.Credential, Credentials: view.Credentials}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return out, err
	}
	if groups, err := s.store.UserAdmin().ListGroupsForUser(ctx, scope, userID); err == nil {
		if groups == nil {
			groups = []domain.UserGroup{}
		}
		out.Groups = groups
	}
	if notes, err := s.store.UserAdmin().ListUserNotes(ctx, scope, userID, 50); err == nil {
		if notes == nil {
			notes = []domain.UserNote{}
		}
		out.Notes = notes
	}
	if sub, err := s.store.Subscriptions().GetActiveByUser(ctx, scope, userID); err == nil {
		out.Subscription = &sub
	}
	if quotas, err := s.GetUserQuotas(ctx, principal, userID); err == nil {
		out.Quotas = quotas
	}
	if usage, err := s.GetUserUsage(ctx, principal, userID); err == nil {
		out.Usage = &usage
	}
	if links, err := s.store.ProfileInstances().ListInstanceLinks(ctx, scope, view.User.AccessProfileID); err == nil {
		out.Instances = make([]string, 0, len(links))
		for _, link := range links {
			out.Instances = append(out.Instances, string(link.InstanceID))
		}
	}
	target := string(userID)
	if tasks, err := s.store.Tasks().Query(ctx, scope, store.OperationTaskFilter{TargetID: &target, Limit: 20}); err == nil {
		if tasks == nil {
			tasks = []domain.OperationTask{}
		}
		out.Operations = tasks
	}
	if events, err := s.store.Audit().Query(ctx, scope, store.AuditFilter{ResourceType: stringPtr("client_user"), ResourceID: &target, Limit: 50}); err == nil {
		if events == nil {
			events = []domain.AuditEvent{}
		}
		out.Audit = events
	}
	if sessions, err := s.store.Accounting().ListOnlineSessions(ctx, scope, nil); err == nil {
		for _, session := range sessions {
			if session.UserID == userID {
				out.OnlineSessions = append(out.OnlineSessions, session)
			}
		}
	}
	if out.OnlineSessions == nil {
		out.OnlineSessions = []domain.OnlineSession{}
	}
	return out, nil
}

type BulkUserInput struct {
	Action          string
	UserIDs         []string
	AccessProfileID string
	Quotas          []QuotaInput
}

type BulkItemResult struct {
	ID     string `json:"id"`
	OK     bool   `json:"ok"`
	Error  string `json:"error,omitempty"`
	Code   string `json:"code,omitempty"`
	Status string `json:"status,omitempty"`
}

type BulkPreview struct {
	Action  string           `json:"action"`
	Total   int              `json:"total"`
	Items   []BulkItemResult `json:"items"`
	Allowed bool             `json:"allowed"`
}

func parseBulkUserIDs(raw []string) ([]domain.ID, error) {
	if len(raw) == 0 {
		return nil, domain.ValidationError("user_ids", "at least one user id is required")
	}
	if len(raw) > 200 {
		return nil, domain.ValidationError("user_ids", "at most 200 users per bulk operation")
	}
	out := make([]domain.ID, 0, len(raw))
	seen := map[domain.ID]bool{}
	for _, value := range raw {
		id, err := domain.ParseID(strings.TrimSpace(value))
		if err != nil {
			return nil, domain.ValidationError("user_ids", "invalid user id")
		}
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out, nil
}

func (s *Service) bulkUserPermission(action string) (string, error) {
	switch action {
	case "enable", "disable", "set_profile", "set_quotas", "archive":
		if action == "set_quotas" {
			return "quota:write", nil
		}
		return "user:write", nil
	case "delete":
		return "user:delete", nil
	default:
		return "", domain.ValidationError("action", "supported actions are enable, disable, delete, set_profile, set_quotas")
	}
}

func (s *Service) PreviewBulkUsers(ctx context.Context, principal *Principal, input BulkUserInput) (BulkPreview, error) {
	var preview BulkPreview
	preview.Action = strings.TrimSpace(input.Action)
	perm, err := s.bulkUserPermission(preview.Action)
	if err != nil {
		return preview, err
	}
	if err := s.Authorize(ctx, principal, perm); err != nil {
		return preview, err
	}
	ids, err := parseBulkUserIDs(input.UserIDs)
	if err != nil {
		return preview, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return preview, err
	}
	if preview.Action == "set_profile" {
		if _, err := domain.ParseID(strings.TrimSpace(input.AccessProfileID)); err != nil {
			return preview, domain.ValidationError("access_profile_id", "invalid access profile id")
		}
		if _, err := s.store.AccessProfiles().Get(ctx, scope, domain.ID(input.AccessProfileID)); err != nil {
			return preview, err
		}
	}
	if preview.Action == "set_quotas" && len(input.Quotas) > 16 {
		return preview, domain.ValidationError("quotas", "too many quotas")
	}
	preview.Total = len(ids)
	preview.Allowed = true
	for _, id := range ids {
		item := BulkItemResult{ID: string(id), OK: true}
		user, err := s.store.Users().Get(ctx, scope, id)
		if err != nil {
			item.OK = false
			item.Code = string(domain.CodeOf(err))
			item.Error = "user not found"
		} else {
			item.Status = string(user.Status)
			if user.Status == domain.UserDeleted && preview.Action != "delete" {
				item.OK = false
				item.Code = "conflict"
				item.Error = "user is deleted"
			}
		}
		preview.Items = append(preview.Items, item)
	}
	return preview, nil
}

func (s *Service) ExecuteBulkUsers(ctx context.Context, principal *Principal, input BulkUserInput) (BulkPreview, error) {
	preview, err := s.PreviewBulkUsers(ctx, principal, input)
	if err != nil {
		return preview, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return preview, err
	}
	ids, err := parseBulkUserIDs(input.UserIDs)
	if err != nil {
		return preview, err
	}
	for i, id := range ids {
		if !preview.Items[i].OK {
			continue
		}
		switch preview.Action {
		case "enable":
			_, err = s.SetUserEnabled(ctx, principal, id, true)
		case "disable":
			_, err = s.SetUserEnabled(ctx, principal, id, false)
		case "delete":
			err = s.DeleteUser(ctx, principal, id)
		case "set_profile":
			profileID := strings.TrimSpace(input.AccessProfileID)
			_, err = s.UpdateUser(ctx, principal, id, UpdateUserInput{AccessProfileID: &profileID})
		case "set_quotas":
			_, err = s.ReplaceUserQuotas(ctx, principal, id, input.Quotas)
		}
		if err != nil {
			preview.Items[i].OK = false
			preview.Items[i].Code = string(domain.CodeOf(err))
			preview.Items[i].Error = userSafeError(err)
		}
	}
	// Audit the bulk summary (per-item service calls already append audit records).
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
		Action: "user.bulk_" + preview.Action, ResourceType: "client_user", ResourceID: nil,
		Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"total": preview.Total, "action": preview.Action}),
	})
	return preview, nil
}

func userSafeError(err error) string {
	if domain.IsCode(err, domain.ProblemValidationFailed) || domain.IsCode(err, domain.ProblemNotFound) || domain.IsCode(err, domain.ProblemConflict) || domain.IsCode(err, domain.ProblemPreconditionFailed) || domain.IsCode(err, domain.ProblemForbidden) {
		return err.Error()
	}
	return "operation failed"
}

type ImportUserRow struct {
	Username        string     `json:"username"`
	DisplayName     string     `json:"display_name"`
	Status          string     `json:"status"`
	ExpiresAt       *time.Time `json:"expires_at"`
	AccessProfileID string     `json:"access_profile_id"`
	AuthPolicyID    string     `json:"auth_policy_id"`
	Notes           string     `json:"notes"`
	Tags            []string   `json:"tags"`
	CredentialKind  string     `json:"credential_kind"`
}

type ImportRowResult struct {
	Row      int    `json:"row"`
	Username string `json:"username"`
	OK       bool   `json:"ok"`
	UserID   string `json:"user_id,omitempty"`
	Secret   string `json:"secret,omitempty"`
	Error    string `json:"error,omitempty"`
	Code     string `json:"code,omitempty"`
}

type ImportResult struct {
	DryRun      bool              `json:"dry_run"`
	Total       int               `json:"total"`
	Created     int               `json:"created"`
	Failed      int               `json:"failed"`
	Duplicates  int               `json:"duplicates"`
	Results     []ImportRowResult `json:"results"`
	SecretShown bool              `json:"secret_shown,omitempty"`
}

func (s *Service) ImportUsers(ctx context.Context, principal *Principal, rows []ImportUserRow, dryRun bool) (ImportResult, error) {
	result := ImportResult{DryRun: dryRun, Total: len(rows), Results: []ImportRowResult{}}
	if err := s.Authorize(ctx, principal, "user:write"); err != nil {
		return result, err
	}
	if len(rows) == 0 || len(rows) > 200 {
		return result, domain.ValidationError("rows", "must contain 1-200 rows")
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return result, err
	}
	seenNames := map[string]bool{}
	for i, row := range rows {
		item := ImportRowResult{Row: i + 1, Username: strings.TrimSpace(row.Username)}
		name := strings.ToLower(strings.TrimSpace(row.Username))
		if name == "" {
			item.Error = "username is required"
			item.Code = "validation_failed"
			result.Results = append(result.Results, item)
			result.Failed++
			continue
		}
		if seenNames[name] {
			item.Error = "duplicate username in import batch"
			item.Code = "conflict"
			result.Results = append(result.Results, item)
			result.Failed++
			result.Duplicates++
			continue
		}
		seenNames[name] = true
		if _, err := s.store.Users().GetByUsername(ctx, scope, strings.TrimSpace(row.Username)); err == nil {
			item.Error = "username already exists"
			item.Code = "conflict"
			result.Results = append(result.Results, item)
			result.Failed++
			result.Duplicates++
			continue
		}
		if strings.TrimSpace(row.AccessProfileID) == "" {
			item.Error = "access_profile_id is required"
			item.Code = "validation_failed"
			result.Results = append(result.Results, item)
			result.Failed++
			continue
		}
		if dryRun {
			item.OK = true
			result.Results = append(result.Results, item)
			result.Created++
			continue
		}
		status := domain.UserStatus(row.Status)
		if strings.TrimSpace(row.Status) == "" {
			status = ""
		}
		created, err := s.CreateUser(ctx, principal, CreateUserInput{
			Username: strings.TrimSpace(row.Username), DisplayName: row.DisplayName, Status: status, ExpiresAt: row.ExpiresAt,
			AccessProfileID: strings.TrimSpace(row.AccessProfileID), AuthPolicyID: strings.TrimSpace(row.AuthPolicyID),
			Notes: row.Notes, Tags: row.Tags, CredentialKind: domain.UserCredentialKind(row.CredentialKind),
		})
		if err != nil {
			item.Error = userSafeError(err)
			item.Code = string(domain.CodeOf(err))
			result.Failed++
			result.Results = append(result.Results, item)
			continue
		}
		item.OK = true
		item.UserID = string(created.User.ID)
		item.Secret = created.Secret
		if created.Secret != "" {
			result.SecretShown = true
		}
		result.Created++
		result.Results = append(result.Results, item)
	}
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
		Action: "user.import", ResourceType: "client_user", ResourceID: nil,
		Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"dry_run": dryRun, "total": result.Total, "created": result.Created, "failed": result.Failed, "duplicates": result.Duplicates}),
	})
	return result, nil
}

var userExportFields = map[string]bool{
	"id": true, "username": true, "display_name": true, "status": true, "expires_at": true,
	"access_profile_id": true, "auth_policy_id": true, "notes": true, "tags": true, "last_auth_at": true,
	"created_at": true, "updated_at": true,
}

func csvSafeCell(value string) string {
	if value == "" {
		return value
	}
	switch value[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + value
	}
	return value
}

func (s *Service) ExportUsers(ctx context.Context, principal *Principal, format string, fields []string) (string, []byte, error) {
	if err := s.Authorize(ctx, principal, "user:read"); err != nil {
		return "", nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return "", nil, err
	}
	users, err := s.store.Users().Query(ctx, scope, store.UserFilter{Limit: 200})
	if err != nil {
		return "", nil, err
	}
	if len(fields) == 0 {
		fields = []string{"id", "username", "display_name", "status", "expires_at", "access_profile_id", "tags", "last_auth_at", "created_at"}
	}
	if len(fields) > 24 {
		return "", nil, domain.ValidationError("fields", "too many fields")
	}
	for _, field := range fields {
		if !userExportFields[field] {
			return "", nil, domain.ValidationError("fields", "unsupported export field %q", field)
		}
	}
	format = strings.ToLower(strings.TrimSpace(format))
	if format == "" {
		format = "json"
	}
	rows := make([]map[string]any, 0, len(users))
	for _, u := range users {
		var tags []string
		_ = json.Unmarshal([]byte(u.Tags), &tags)
		full := map[string]any{
			"id": string(u.ID), "username": u.Username, "display_name": u.DisplayName, "status": string(u.Status),
			"expires_at": u.ExpiresAt, "access_profile_id": string(u.AccessProfileID), "auth_policy_id": u.AuthPolicyID,
			"notes": u.Notes, "tags": tags, "last_auth_at": u.LastAuthAt, "created_at": u.CreatedAt, "updated_at": u.UpdatedAt,
		}
		row := map[string]any{}
		for _, field := range fields {
			row[field] = full[field]
		}
		rows = append(rows, row)
	}
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
		Action: "user.export", ResourceType: "client_user", ResourceID: nil,
		Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"format": format, "count": len(rows), "fields": fields}),
	})
	if format == "json" {
		data, err := json.Marshal(map[string]any{"items": rows, "fields": fields})
		return "application/json", data, err
	}
	if format != "csv" {
		return "", nil, domain.ValidationError("format", "must be json or csv")
	}
	var b strings.Builder
	w := csv.NewWriter(&b)
	_ = w.Write(fields)
	for _, row := range rows {
		record := make([]string, len(fields))
		for i, field := range fields {
			val := row[field]
			text := ""
			switch typed := val.(type) {
			case nil:
			case string:
				text = typed
			case []string:
				text = strings.Join(typed, ";")
			default:
				raw, _ := json.Marshal(typed)
				text = strings.Trim(string(raw), `"`)
			}
			record[i] = csvSafeCell(text)
		}
		_ = w.Write(record)
	}
	w.Flush()
	return "text/csv; charset=utf-8", []byte(b.String()), w.Error()
}

// --- global search ---

type SearchHit struct {
	Type       string `json:"type"`
	ID         string `json:"id"`
	Title      string `json:"title"`
	Subtitle   string `json:"subtitle,omitempty"`
	Status     string `json:"status,omitempty"`
	ResourceAt string `json:"resource_at,omitempty"`
}

type SearchResult struct {
	Query string      `json:"query"`
	Items []SearchHit `json:"items"`
}

func (s *Service) GlobalSearch(ctx context.Context, principal *Principal, query string, limit int) (SearchResult, error) {
	result := SearchResult{Items: []SearchHit{}}
	if principal == nil {
		return result, domain.NewError(domain.ProblemUnauthenticated, "authentication required")
	}
	query = strings.TrimSpace(query)
	if len(query) < 2 || len(query) > 100 {
		return result, domain.ValidationError("q", "search query must be 2-100 characters")
	}
	if strings.ContainsAny(query, "\x00\r\n") {
		return result, domain.ValidationError("q", "search query contains invalid characters")
	}
	result.Query = query
	if limit <= 0 {
		limit = 10
	}
	if limit > 25 {
		limit = 25
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return result, err
	}
	if principal.HasPermission("user:read") {
		users, err := s.store.Search().SearchUsers(ctx, scope, query, limit)
		if err != nil {
			return result, err
		}
		for _, u := range users {
			result.Items = append(result.Items, SearchHit{Type: "user", ID: string(u.ID), Title: u.Username, Subtitle: u.DisplayName, Status: string(u.Status), ResourceAt: "/users/" + string(u.ID)})
		}
	}
	if principal.HasPermission("subscription:read") {
		subs, err := s.store.Search().SearchSubscriptions(ctx, scope, query, limit)
		if err != nil {
			return result, err
		}
		for _, sub := range subs {
			result.Items = append(result.Items, SearchHit{Type: "subscription", ID: string(sub.ID), Title: "Subscription " + sub.TokenPrefix, Subtitle: "user " + string(sub.UserID), Status: string(sub.Status), ResourceAt: "/subscriptions/" + string(sub.ID)})
		}
	}
	if principal.HasPermission("instance:read") {
		instances, err := s.store.Search().SearchInstances(ctx, scope, query, limit)
		if err != nil {
			return result, err
		}
		for _, inst := range instances {
			result.Items = append(result.Items, SearchHit{Type: "instance", ID: string(inst.ID), Title: inst.Name, Subtitle: "instance", Status: string(inst.Status), ResourceAt: "/instances/" + string(inst.ID)})
		}
	}
	if principal.HasPermission("server:read") {
		servers, err := s.ListLocalServers(ctx, principal)
		if err == nil {
			for _, server := range servers {
				if strings.Contains(strings.ToLower(server.Name), strings.ToLower(query)) || strings.Contains(strings.ToLower(server.ServerID), strings.ToLower(query)) {
					result.Items = append(result.Items, SearchHit{Type: "server", ID: server.ServerID, Title: server.Name, Subtitle: server.Kind, Status: server.Status, ResourceAt: "/servers/" + server.ServerID})
				}
			}
		}
	}
	if principal.HasPermission("operations:read") {
		tasks, err := s.store.Search().SearchOperations(ctx, scope, query, limit)
		if err != nil {
			return result, err
		}
		for _, task := range tasks {
			result.Items = append(result.Items, SearchHit{Type: "operation", ID: string(task.ID), Title: task.Type, Subtitle: task.TargetType + " " + task.TargetID, Status: string(task.Status), ResourceAt: "/operations/" + string(task.ID)})
		}
	}
	if principal.HasPermission("audit:read") {
		events, err := s.store.Search().SearchAudit(ctx, scope, query, limit)
		if err != nil {
			return result, err
		}
		for _, ev := range events {
			result.Items = append(result.Items, SearchHit{Type: "audit", ID: string(ev.ID), Title: ev.Action, Subtitle: ev.ResourceType + " " + string(ev.ActorType), Status: string(ev.Outcome), ResourceAt: "/audit?event=" + string(ev.ID)})
		}
	}
	if len(result.Items) > limit*6 {
		result.Items = result.Items[:limit*6]
	}
	return result, nil
}

// --- system settings ---

type SystemSettings struct {
	MonitoringEnabled       bool   `json:"monitoring_enabled"`
	MetricsRetentionDays    int    `json:"metrics_retention_days"`
	AlertEvalIntervalSecs   int    `json:"alert_eval_interval_seconds"`
	BackupRetentionDays     int    `json:"backup_retention_days"`
	BackupScheduleCron      string `json:"backup_schedule_cron"`
	DashboardRefreshSeconds int    `json:"dashboard_refresh_seconds"`
}

func defaultSystemSettings() SystemSettings {
	return SystemSettings{
		MonitoringEnabled: true, MetricsRetentionDays: 15, AlertEvalIntervalSecs: 60,
		BackupRetentionDays: 30, BackupScheduleCron: "0 2 * * *", DashboardRefreshSeconds: 30,
	}
}

func parseTenantSettings(raw string) map[string]any {
	out := map[string]any{}
	if strings.TrimSpace(raw) == "" {
		return out
	}
	_ = json.Unmarshal([]byte(raw), &out)
	return out
}

func (s *Service) tenantSystemSettings(tenant domain.Tenant) SystemSettings {
	settings := defaultSystemSettings()
	root := parseTenantSettings(tenant.Settings)
	if m9, ok := root["m9"].(map[string]any); ok {
		raw, _ := json.Marshal(m9)
		_ = json.Unmarshal(raw, &settings)
	}
	return settings
}

func validateSystemSettings(settings SystemSettings) error {
	if settings.MetricsRetentionDays < 1 || settings.MetricsRetentionDays > 365 {
		return domain.ValidationError("metrics_retention_days", "must be between 1 and 365")
	}
	if settings.AlertEvalIntervalSecs < 15 || settings.AlertEvalIntervalSecs > 3600 {
		return domain.ValidationError("alert_eval_interval_seconds", "must be between 15 and 3600")
	}
	if settings.BackupRetentionDays < 1 || settings.BackupRetentionDays > 365 {
		return domain.ValidationError("backup_retention_days", "must be between 1 and 365")
	}
	if settings.DashboardRefreshSeconds < 5 || settings.DashboardRefreshSeconds > 600 {
		return domain.ValidationError("dashboard_refresh_seconds", "must be between 5 and 600")
	}
	if _, err := schedule.Parse(settings.BackupScheduleCron); err != nil {
		return domain.ValidationError("backup_schedule_cron", "%v", err)
	}
	return nil
}

func (s *Service) GetSystemSettings(ctx context.Context, principal *Principal) (SystemSettings, error) {
	if principal == nil {
		return SystemSettings{}, domain.NewError(domain.ProblemUnauthenticated, "authentication required")
	}
	tenant, err := s.store.Tenants().Get(ctx, principal.TenantID)
	if err != nil {
		return SystemSettings{}, err
	}
	return s.tenantSystemSettings(tenant), nil
}

func (s *Service) UpdateSystemSettings(ctx context.Context, principal *Principal, input SystemSettings) (SystemSettings, error) {
	if err := s.Authorize(ctx, principal, "settings:write"); err != nil {
		return SystemSettings{}, err
	}
	if err := validateSystemSettings(input); err != nil {
		return SystemSettings{}, err
	}
	tenant, err := s.store.Tenants().Get(ctx, principal.TenantID)
	if err != nil {
		return SystemSettings{}, err
	}
	root := parseTenantSettings(tenant.Settings)
	m9 := map[string]any{}
	if existing, ok := root["m9"].(map[string]any); ok {
		m9 = existing
	}
	raw, _ := json.Marshal(input)
	_ = json.Unmarshal(raw, &m9)
	root["m9"] = m9
	encoded, _ := json.Marshal(root)
	tenant.Settings = string(encoded)
	tenant.UpdatedAt = s.now()
	if err := s.store.Tenants().Update(ctx, tenant); err != nil {
		return SystemSettings{}, err
	}
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &principal.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
		Action: "system.settings.updated", ResourceType: "tenant", ResourceID: stringPtr(string(tenant.ID)),
		Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"settings": input}),
	})
	return input, nil
}

// --- config templates ---

type ConfigTemplate struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Category    string         `json:"category"`
	Config      map[string]any `json:"config"`
}

func (s *Service) ListConfigTemplates(ctx context.Context, principal *Principal) ([]ConfigTemplate, error) {
	if err := s.Authorize(ctx, principal, "instance:read"); err != nil {
		return nil, err
	}
	return []ConfigTemplate{
		{
			ID: "http-auth", Name: "HTTP auth (platform managed)", Category: "recommended",
			Description: "Core authenticates via the platform authd HTTPS callback; platform generates URL credentials and reserves a loopback callback port.",
			Config: map[string]any{
				"listen": ":443", "tls": map[string]any{"sni_guard": "strict", "sans": []string{"vpn.example.com"}},
				"auth": map[string]any{"type": "http"}, "traffic_stats_port": 29001,
			},
		},
		{
			ID: "password-auth", Name: "Static password auth", Category: "standalone",
			Description: "Core validates a single static password; use only for isolated standalone testing because per-user revocation is not available.",
			Config: map[string]any{
				"listen": ":443", "tls": map[string]any{"sni_guard": "strict", "sans": []string{"vpn.example.com"}},
				"auth": map[string]any{"type": "password", "password": ""}, "traffic_stats_port": 29001,
			},
		},
	}, nil
}

// --- security dashboard summary ---

type SecurityDashboardView struct {
	AdminActive        int                 `json:"admin_active"`
	AdminTotal         int                 `json:"admin_total"`
	APIKeysActive      int                 `json:"api_keys_active"`
	RecentFailedLogins []domain.AuditEvent `json:"recent_failed_logins"`
	RecentSensitive    []domain.AuditEvent `json:"recent_sensitive_actions"`
	OpenSecurityAlerts int                 `json:"open_security_alerts"`
	AuditChainValid    bool                `json:"audit_chain_valid"`
	AuditChainError    string              `json:"audit_chain_error,omitempty"`
	SystemSettings     SystemSettings      `json:"system_settings"`
}

func (s *Service) SecurityDashboard(ctx context.Context, principal *Principal) (SecurityDashboardView, error) {
	var out SecurityDashboardView
	if err := s.Authorize(ctx, principal, "audit:read"); err != nil {
		return out, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return out, err
	}
	if admins, err := s.store.Administrators().List(ctx, scope); err == nil {
		out.AdminTotal = len(admins)
		for _, a := range admins {
			if a.Status == domain.AdministratorActive && a.DeletedAt == nil {
				out.AdminActive++
			}
		}
	}
	if keys, err := s.store.APIKeys().List(ctx, scope, nil); err == nil {
		now := s.now()
		for _, k := range keys {
			if k.RevokedAt == nil && (k.ExpiresAt == nil || now.Before(*k.ExpiresAt)) {
				out.APIKeysActive++
			}
		}
	}
	if events, err := s.store.Audit().Query(ctx, scope, store.AuditFilter{Outcome: ptrAuditOutcome(domain.AuditFailure), Limit: 20}); err == nil {
		out.RecentFailedLogins = events
	}
	if events, err := s.store.Audit().Query(ctx, scope, store.AuditFilter{Limit: 50}); err == nil {
		for _, ev := range events {
			if strings.Contains(ev.Action, "delete") || strings.Contains(ev.Action, "rotate") || strings.Contains(ev.Action, "restore") || strings.Contains(ev.Action, "backup") || strings.Contains(ev.Action, "subscription") || strings.Contains(ev.Action, "quota") {
				if len(out.RecentSensitive) < 20 {
					out.RecentSensitive = append(out.RecentSensitive, ev)
				}
			}
		}
	}
	if out.RecentFailedLogins == nil {
		out.RecentFailedLogins = []domain.AuditEvent{}
	}
	if out.RecentSensitive == nil {
		out.RecentSensitive = []domain.AuditEvent{}
	}
	if rules, err := s.store.Alerts().ListAlertRules(ctx, scope, 200); err == nil {
		for _, rule := range rules {
			if rule.Category == domain.AlertCategorySecurity && rule.Enabled {
				if alerts, err := s.store.Alerts().ListAlertsForAdmin(ctx, scope, mustAdminID(principal), store.AlertFilter{Limit: 200}); err == nil {
					for _, a := range alerts {
						if a.RuleID == string(rule.ID) && a.Status != "resolved" {
							out.OpenSecurityAlerts++
						}
					}
				}
			}
		}
	}
	if err := s.store.Audit().VerifyChain(ctx, &scope); err != nil {
		out.AuditChainValid = false
		out.AuditChainError = "audit chain verification failed"
	} else {
		out.AuditChainValid = true
	}
	if tenant, err := s.store.Tenants().Get(ctx, principal.TenantID); err == nil {
		out.SystemSettings = s.tenantSystemSettings(tenant)
	}
	return out, nil
}

func mustAdminID(principal *Principal) domain.ID {
	if principal != nil && principal.AdministratorID != nil {
		return *principal.AdministratorID
	}
	return ""
}

func ptrAuditOutcome(v domain.AuditOutcome) *domain.AuditOutcome { return &v }

// --- system information ---

type SystemInfoView struct {
	Version           string                 `json:"version"`
	Bootstrapped      bool                   `json:"bootstrapped"`
	InstanceName      string                 `json:"instance_name,omitempty"`
	Profile           string                 `json:"profile,omitempty"`
	SchemaVersion     int                    `json:"schema_version,omitempty"`
	Timezone          string                 `json:"timezone,omitempty"`
	DeploymentMode    string                 `json:"deployment_mode"`
	Database          string                 `json:"database"`
	DatabaseOK        bool                   `json:"database_ok"`
	Build             version.Info           `json:"build"`
	RetentionDefaults config.RetentionPolicy `json:"retention_defaults"`
	Dependencies      []map[string]string    `json:"dependencies"`
	CoreVersions      []domain.CoreVersion   `json:"core_versions"`
	Subsystems        map[string]string      `json:"subsystems"`
}

func (s *Service) SystemInfo(ctx context.Context, principal *Principal) (SystemInfoView, error) {
	if principal == nil {
		return SystemInfoView{}, domain.NewError(domain.ProblemUnauthenticated, "authentication required")
	}
	view := SystemInfoView{
		Version: s.version, Build: version.Build(), RetentionDefaults: config.DefaultRetention(),
		Database: string(s.store.Dialect()), DatabaseOK: s.store.Ping(ctx) == nil,
		Subsystems: map[string]string{},
	}
	if s.store.Dialect() == migrations.DialectSQLite {
		view.DeploymentMode = "standalone"
	} else {
		view.DeploymentMode = "centralized"
	}
	if installation, err := s.store.Installation().Get(ctx); err == nil {
		view.Bootstrapped = true
		view.InstanceName = installation.InstanceName
		view.Profile = string(installation.Profile)
		view.SchemaVersion = installation.SchemaVersion
		view.Timezone = installation.Timezone
	}
	// Report the live migrated schema rather than potentially stale stored
	// installation metadata (for example after an out-of-band migration).
	if sv, err := s.store.SchemaVersion(ctx); err == nil {
		view.SchemaVersion = sv
	}
	if versions, err := s.store.CoreVersions().List(ctx); err == nil {
		view.CoreVersions = versions
	} else {
		view.CoreVersions = []domain.CoreVersion{}
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, dep := range info.Deps {
			view.Dependencies = append(view.Dependencies, map[string]string{"module": dep.Path, "version": dep.Version})
		}
	}
	if view.Dependencies == nil {
		view.Dependencies = []map[string]string{}
	}
	view.Subsystems["database"] = "ok"
	if !view.DatabaseOK {
		view.Subsystems["database"] = "unavailable"
	}
	if _, err := s.store.Installation().Get(ctx); err == nil {
		view.Subsystems["installation"] = "bootstrapped"
	} else {
		view.Subsystems["installation"] = "not_bootstrapped"
	}
	if s.authdCoord != nil {
		view.Subsystems["authd_coordination"] = s.authdStatus()
	} else {
		view.Subsystems["authd_coordination"] = "not_configured"
	}
	if scope, err := domain.NewTenantScope(principal.TenantID); err == nil {
		if local, err := s.store.LocalAgents().GetLocalAgent(ctx, scope); err == nil {
			view.Subsystems["local_agent"] = local.Status
		} else {
			view.Subsystems["local_agent"] = "not_initialized"
		}
		if instances, err := s.store.Instances().Query(ctx, scope, store.InstanceFilter{Limit: 500}); err == nil {
			running, failed := 0, 0
			for _, inst := range instances {
				if inst.Status == domain.InstanceRunning {
					running++
				}
				if inst.Status == domain.InstanceFailed || inst.Status == domain.InstanceDegraded {
					failed++
				}
			}
			view.Subsystems["instances"] = "running=" + itoaSmall(running) + ",failed_or_degraded=" + itoaSmall(failed)
		}
	}
	return view, nil
}

func itoaSmall(v int) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// --- user timeline helper (audit + notes merged) ---

type TimelineItem struct {
	Kind      string    `json:"kind"`
	ID        string    `json:"id"`
	Action    string    `json:"action"`
	ActorType string    `json:"actor_type,omitempty"`
	ActorID   string    `json:"actor_id,omitempty"`
	Outcome   string    `json:"outcome,omitempty"`
	Body      string    `json:"body,omitempty"`
	At        time.Time `json:"at"`
}

func (s *Service) GetUserTimeline(ctx context.Context, principal *Principal, userID domain.ID) ([]TimelineItem, error) {
	if err := s.Authorize(ctx, principal, "user:read"); err != nil {
		return nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	if _, err := s.store.Users().Get(ctx, scope, userID); err != nil {
		return nil, err
	}
	items := []TimelineItem{}
	target := string(userID)
	if events, err := s.store.Audit().Query(ctx, scope, store.AuditFilter{ResourceType: stringPtr("client_user"), ResourceID: &target, Limit: 100}); err == nil {
		for _, ev := range events {
			actorID := ""
			if ev.ActorID != nil {
				actorID = *ev.ActorID
			}
			items = append(items, TimelineItem{Kind: "audit", ID: string(ev.ID), Action: ev.Action, ActorType: string(ev.ActorType), ActorID: actorID, Outcome: string(ev.Outcome), At: ev.TS})
		}
	}
	if notes, err := s.store.UserAdmin().ListUserNotes(ctx, scope, userID, 100); err == nil {
		for _, note := range notes {
			items = append(items, TimelineItem{Kind: "note", ID: string(note.ID), Action: "user_note", ActorType: string(domain.ActorAdmin), ActorID: string(note.AuthorID), Body: note.Body, At: note.CreatedAt})
		}
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].At.After(items[j].At) })
	if len(items) > 150 {
		items = items[:150]
	}
	return items, nil
}
