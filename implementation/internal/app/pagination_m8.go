package app

import (
	"context"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

type PageInput struct {
	Limit  int
	Cursor string
	Sort   string
}

type UserListInput struct {
	PageInput
	Status          string
	AccessProfileID string
	GroupID         string
}

type UserListPage struct {
	Items      []UserView
	NextCursor string
}

type InstanceListInput struct {
	PageInput
	Status   string
	ServerID string
	Enabled  *bool
}

type InstanceListPage struct {
	Items      []InstanceView
	NextCursor string
}

type OperationListInput struct {
	PageInput
	Status   string
	Type     string
	TargetID string
}

type OperationListPage struct {
	Items      []domain.OperationTask
	NextCursor string
}

func parsePageSort(raw string) (normalized string, ascending bool, err error) {
	sortName := strings.ToLower(strings.TrimSpace(raw))
	if sortName == "" {
		sortName = "created_at_desc"
	}
	switch sortName {
	case "created_at_desc", "-created_at":
		return "created_at_desc", false, nil
	case "created_at", "created_at_asc":
		return "created_at_asc", true, nil
	default:
		return "", false, domain.ValidationError("sort", "supported sort values are created_at_desc, -created_at, created_at, created_at_asc")
	}
}

func (s *Service) decodePageCursor(cursor, endpoint, sortName string, principal *Principal, scope domain.TenantScope) (ts *time.Time, id *domain.ID, err error) {
	cursor = strings.TrimSpace(cursor)
	if cursor == "" {
		return nil, nil, nil
	}
	payload, decodeErr := s.Cursor().Decode(cursor)
	if decodeErr != nil {
		return nil, nil, domain.NewError(domain.ProblemInvalidCursor, "invalid cursor")
	}
	if payload.Endpoint != endpoint || payload.PrincipalID != principalKey(principal) || payload.TenantID != string(scope.TenantID) {
		return nil, nil, domain.NewError(domain.ProblemInvalidCursor, "invalid cursor")
	}
	lastTS, parseErr := domain.ParseTimestamp(payload.LastTS)
	if parseErr != nil {
		return nil, nil, domain.NewError(domain.ProblemInvalidCursor, "invalid cursor")
	}
	lastID, parseErr := domain.ParseID(payload.LastID)
	if parseErr != nil {
		return nil, nil, domain.NewError(domain.ProblemInvalidCursor, "invalid cursor")
	}
	_ = sortName
	return &lastTS, &lastID, nil
}

func (s *Service) encodePageCursor(endpoint string, principal *Principal, scope domain.TenantScope, ts time.Time, id domain.ID) (string, error) {
	return s.Cursor().Encode(CursorPayload{
		Endpoint: endpoint, PrincipalID: principalKey(principal), TenantID: string(scope.TenantID),
		LastTS: domain.FormatTimestamp(ts), LastID: string(id),
	})
}

func normalizePageLimit(limit int) (int, error) {
	if limit <= 0 {
		return 50, nil
	}
	if limit > 200 {
		return 0, domain.ValidationError("limit", "must be between 1 and 200")
	}
	return limit, nil
}

// ListUsersPage lists client users with signed cursor pagination and
// allowlisted filters/sort.
func (s *Service) ListUsersPage(ctx context.Context, principal *Principal, input UserListInput) (UserListPage, error) {
	var page UserListPage
	if err := s.Authorize(ctx, principal, "user:read"); err != nil {
		return page, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return page, err
	}
	limit, err := normalizePageLimit(input.Limit)
	if err != nil {
		return page, err
	}
	sortName, ascending, err := parsePageSort(input.Sort)
	if err != nil {
		return page, err
	}
	endpoint := "users:" + sortName
	filter := store.UserFilter{Ascending: ascending, Limit: limit + 1}
	if raw := strings.TrimSpace(input.Status); raw != "" {
		status := domain.UserStatus(strings.ToLower(raw))
		if !status.Valid() {
			return page, domain.ValidationError("status", "invalid user status")
		}
		filter.Status = &status
	}
	if raw := strings.TrimSpace(input.AccessProfileID); raw != "" {
		id, parseErr := domain.ParseID(raw)
		if parseErr != nil {
			return page, domain.ValidationError("access_profile_id", "invalid access profile id")
		}
		filter.AccessProfileID = &id
	}
	if raw := strings.TrimSpace(input.GroupID); raw != "" {
		id, parseErr := domain.ParseID(raw)
		if parseErr != nil {
			return page, domain.ValidationError("group_id", "invalid group id")
		}
		filter.GroupID = &id
	}
	beforeTS, beforeID, err := s.decodePageCursor(input.Cursor, endpoint, sortName, principal, scope)
	if err != nil {
		return page, err
	}
	filter.BeforeTS, filter.BeforeID = beforeTS, beforeID
	users, err := s.store.Users().Query(ctx, scope, filter)
	if err != nil {
		return page, err
	}
	if len(users) > limit {
		users = users[:limit]
		last := users[len(users)-1]
		page.NextCursor, err = s.encodePageCursor(endpoint, principal, scope, last.CreatedAt, last.ID)
		if err != nil {
			return page, err
		}
	}
	page.Items = make([]UserView, 0, len(users))
	for _, user := range users {
		view := UserView{User: user}
		creds, credErr := s.store.Credentials().ListByUser(ctx, scope, user.ID)
		if credErr != nil {
			return page, credErr
		}
		for _, c := range creds {
			cv := credentialView(c)
			if c.Status == domain.UserCredentialActive {
				view.Credential = &cv
			}
		}
		page.Items = append(page.Items, view)
	}
	return page, nil
}

// ListInstancesPage lists instances with signed cursor pagination.
func (s *Service) ListInstancesPage(ctx context.Context, principal *Principal, input InstanceListInput) (InstanceListPage, error) {
	var page InstanceListPage
	if err := s.Authorize(ctx, principal, "instance:read"); err != nil {
		return page, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return page, err
	}
	limit, err := normalizePageLimit(input.Limit)
	if err != nil {
		return page, err
	}
	sortName, ascending, err := parsePageSort(input.Sort)
	if err != nil {
		return page, err
	}
	endpoint := "instances:" + sortName
	filter := store.InstanceFilter{Ascending: ascending, Limit: limit + 1}
	if raw := strings.TrimSpace(input.Status); raw != "" {
		status := domain.InstanceStatus(strings.ToLower(raw))
		if !status.Valid() {
			return page, domain.ValidationError("status", "invalid instance status")
		}
		filter.Status = &status
	}
	if raw := strings.TrimSpace(input.ServerID); raw != "" {
		id, parseErr := domain.ParseID(raw)
		if parseErr != nil {
			return page, domain.ValidationError("server_id", "invalid server id")
		}
		filter.ServerID = &id
	}
	filter.Enabled = input.Enabled
	beforeTS, beforeID, err := s.decodePageCursor(input.Cursor, endpoint, sortName, principal, scope)
	if err != nil {
		return page, err
	}
	filter.BeforeTS, filter.BeforeID = beforeTS, beforeID
	instances, err := s.store.Instances().Query(ctx, scope, filter)
	if err != nil {
		return page, err
	}
	if len(instances) > limit {
		instances = instances[:limit]
		last := instances[len(instances)-1]
		page.NextCursor, err = s.encodePageCursor(endpoint, principal, scope, last.CreatedAt, last.ID)
		if err != nil {
			return page, err
		}
	}
	page.Items = make([]InstanceView, 0, len(instances))
	for _, instance := range instances {
		view := InstanceView{Instance: instance}
		revs, listErr := s.store.Configurations().ListByInstance(ctx, scope, instance.ID)
		if listErr != nil {
			return page, listErr
		}
		if len(revs) > 0 {
			meta, metaErr := s.configMeta(ctx, scope, revs[0])
			if metaErr != nil {
				return page, metaErr
			}
			view.Config = &meta
		}
		page.Items = append(page.Items, view)
	}
	return page, nil
}

// ListOperationsPage lists operation tasks with signed cursor pagination.
func (s *Service) ListOperationsPage(ctx context.Context, principal *Principal, input OperationListInput) (OperationListPage, error) {
	var page OperationListPage
	if err := s.Authorize(ctx, principal, "operations:read"); err != nil {
		return page, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return page, err
	}
	limit, err := normalizePageLimit(input.Limit)
	if err != nil {
		return page, err
	}
	sortName, ascending, err := parsePageSort(input.Sort)
	if err != nil {
		return page, err
	}
	endpoint := "operations:" + sortName
	filter := store.OperationTaskFilter{Ascending: ascending, Limit: limit + 1}
	if raw := strings.TrimSpace(input.Status); raw != "" {
		status := domain.OperationTaskStatus(strings.ToLower(raw))
		if !status.Valid() {
			return page, domain.ValidationError("status", "invalid operation status")
		}
		filter.Status = &status
	}
	if raw := strings.TrimSpace(input.Type); raw != "" {
		if len(raw) > 128 || strings.ContainsAny(raw, "\x00\r\n") {
			return page, domain.ValidationError("type", "invalid operation type")
		}
		filter.Type = &raw
	}
	if raw := strings.TrimSpace(input.TargetID); raw != "" {
		if len(raw) > 128 || strings.ContainsAny(raw, "\x00\r\n") {
			return page, domain.ValidationError("target_id", "invalid target id")
		}
		filter.TargetID = &raw
	}
	beforeTS, beforeID, err := s.decodePageCursor(input.Cursor, endpoint, sortName, principal, scope)
	if err != nil {
		return page, err
	}
	filter.BeforeTS, filter.BeforeID = beforeTS, beforeID
	tasks, err := s.store.Tasks().Query(ctx, scope, filter)
	if err != nil {
		return page, err
	}
	if len(tasks) > limit {
		tasks = tasks[:limit]
		last := tasks[len(tasks)-1]
		page.NextCursor, err = s.encodePageCursor(endpoint, principal, scope, last.CreatedAt, last.ID)
		if err != nil {
			return page, err
		}
	}
	page.Items = tasks
	if page.Items == nil {
		page.Items = []domain.OperationTask{}
	}
	return page, nil
}
