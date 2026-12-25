package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/domain"
)

type userDTO struct {
	ID              string          `json:"id"`
	TenantID        string          `json:"tenant_id"`
	Username        string          `json:"username"`
	DisplayName     string          `json:"display_name"`
	Status          string          `json:"status"`
	ExpiresAt       *time.Time      `json:"expires_at,omitempty"`
	AccessProfileID string          `json:"access_profile_id"`
	AuthPolicyID    *string         `json:"auth_policy_id,omitempty"`
	Notes           string          `json:"notes"`
	Tags            []string        `json:"tags"`
	LastAuthAt      *time.Time      `json:"last_auth_at,omitempty"`
	CreatedAt       time.Time       `json:"created_at"`
	UpdatedAt       time.Time       `json:"updated_at"`
	DeletedAt       *time.Time      `json:"deleted_at,omitempty"`
	Version         uint64          `json:"version"`
	Credential      *credentialDTO  `json:"credential,omitempty"`
	Credentials     []credentialDTO `json:"credentials,omitempty"`
}

type credentialDTO struct {
	ID                     string     `json:"id"`
	Kind                   string     `json:"kind"`
	Version                int64      `json:"version"`
	Status                 string     `json:"status"`
	CreatedAt              time.Time  `json:"created_at"`
	RotatedAt              *time.Time `json:"rotated_at,omitempty"`
	ExpiresAt              *time.Time `json:"expires_at,omitempty"`
	HasRecoverableSecret   bool       `json:"has_recoverable_secret"`
	RecoverableSecretShown bool       `json:"recoverable_secret_shown,omitempty"`
}

func credentialDTOFrom(v app.CredentialView) credentialDTO {
	return credentialDTO{
		ID: v.ID, Kind: string(v.Kind), Version: v.Version, Status: string(v.Status),
		CreatedAt: v.CreatedAt, RotatedAt: v.RotatedAt, ExpiresAt: v.ExpiresAt,
		HasRecoverableSecret: v.HasRecoverableSecret, RecoverableSecretShown: v.RecoverableSecretShown,
	}
}

func parseTags(raw string) []string {
	var tags []string
	if json.Unmarshal([]byte(raw), &tags) != nil || tags == nil {
		return []string{}
	}
	return tags
}

func userDTOFrom(view app.UserView) userDTO {
	u := view.User
	var policyID *string
	if u.AuthPolicyID != nil {
		v := string(*u.AuthPolicyID)
		policyID = &v
	}
	out := userDTO{
		ID: string(u.ID), TenantID: string(u.TenantID), Username: u.Username, DisplayName: u.DisplayName,
		Status: string(u.Status), ExpiresAt: u.ExpiresAt, AccessProfileID: string(u.AccessProfileID),
		AuthPolicyID: policyID, Notes: u.Notes, Tags: parseTags(u.Tags), LastAuthAt: u.LastAuthAt,
		CreatedAt: u.CreatedAt, UpdatedAt: u.UpdatedAt, DeletedAt: u.DeletedAt, Version: uint64(u.Version),
	}
	if view.Credential != nil {
		cv := credentialDTOFrom(*view.Credential)
		out.Credential = &cv
	}
	if len(view.Credentials) > 0 {
		out.Credentials = make([]credentialDTO, 0, len(view.Credentials))
		for _, c := range view.Credentials {
			out.Credentials = append(out.Credentials, credentialDTOFrom(c))
		}
	}
	return out
}

type createUserRequest struct {
	Username          string           `json:"username"`
	DisplayName       string           `json:"display_name"`
	Status            string           `json:"status"`
	ExpiresAt         *time.Time       `json:"expires_at"`
	AccessProfileID   string           `json:"access_profile_id"`
	AuthPolicyID      string           `json:"auth_policy_id"`
	Notes             string           `json:"notes"`
	Tags              []string         `json:"tags"`
	CredentialKind    string           `json:"credential_kind"`
	Password          string           `json:"password"`
	Quotas            []app.QuotaInput `json:"quotas"`
	TrafficLimitBytes *int64           `json:"traffic_limit_bytes"`
	QuotaPeriod       string           `json:"quota_period"`
	QuotaAction       string           `json:"quota_action"`
	QuotaResetAnchor  string           `json:"quota_reset_anchor"`
}

type updateUserRequest struct {
	DisplayName     *string    `json:"display_name"`
	Status          *string    `json:"status"`
	ExpiresAt       *time.Time `json:"expires_at"`
	ClearExpiresAt  bool       `json:"clear_expires_at"`
	AccessProfileID *string    `json:"access_profile_id"`
	AuthPolicyID    *string    `json:"auth_policy_id"`
	ClearAuthPolicy bool       `json:"clear_auth_policy"`
	Notes           *string    `json:"notes"`
	Tags            *[]string  `json:"tags"`
}

type rotateCredentialRequest struct {
	Kind      string     `json:"kind"`
	Password  string     `json:"password"`
	ExpiresAt *time.Time `json:"expires_at"`
}

func (h *Handler) handleListUsers(w http.ResponseWriter, r *http.Request) {
	if err := rejectUnknownQuery(r, "limit", "cursor", "sort", "status", "access_profile_id", "group_id"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	limit, err := queryPageLimit(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	q := r.URL.Query()
	page, err := h.svc.ListUsersPage(r.Context(), principalFromContext(r.Context()), app.UserListInput{
		PageInput: app.PageInput{Limit: limit, Cursor: q.Get("cursor"), Sort: q.Get("sort")},
		Status:    q.Get("status"), AccessProfileID: q.Get("access_profile_id"), GroupID: q.Get("group_id"),
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	items := make([]userDTO, 0, len(page.Items))
	for _, view := range page.Items {
		items = append(items, userDTOFrom(view))
	}
	writeJSON(w, http.StatusOK, listResponse[userDTO]{Items: items, NextCursor: page.NextCursor})
}

func (h *Handler) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var req createUserRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	status := domain.UserStatus(req.Status)
	if req.Status == "" {
		status = ""
	}
	quotas := req.Quotas
	if req.TrafficLimitBytes != nil {
		if len(quotas) > 0 {
			h.writeProblem(w, r, domain.ValidationError("quotas", "provide either quotas or traffic_limit_bytes, not both"))
			return
		}
		period := strings.TrimSpace(req.QuotaPeriod)
		if period == "" {
			period = string(domain.QuotaTotal)
		}
		action := strings.TrimSpace(req.QuotaAction)
		if action == "" {
			action = string(domain.QuotaActionBlockAuth)
		}
		anchor := strings.TrimSpace(req.QuotaResetAnchor)
		if anchor == "" {
			anchor = "1970-01-01T00:00:00Z"
		}
		quotas = []app.QuotaInput{{
			Period: period, LimitBytes: *req.TrafficLimitBytes, ResetAnchor: anchor, Action: action,
		}}
	}
	result, err := h.svc.CreateUser(r.Context(), principalFromContext(r.Context()), app.CreateUserInput{
		Username: req.Username, DisplayName: req.DisplayName, Status: status, ExpiresAt: req.ExpiresAt,
		AccessProfileID: req.AccessProfileID, AuthPolicyID: req.AuthPolicyID, Notes: req.Notes, Tags: req.Tags,
		CredentialKind: domain.UserCredentialKind(req.CredentialKind), Password: req.Password, Quotas: quotas,
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	response := map[string]any{
		"user":                   userDTOFrom(app.UserView{User: result.User}),
		"credential":             credentialDTOFrom(result.Credential),
		"secret":                 result.Secret,
		"secret_shown":           result.SecretShown,
		"secret_shown_once_only": result.SecretShown,
	}
	if len(result.Quotas) > 0 {
		response["quotas"] = result.Quotas
	}
	w.Header().Set("Location", "/api/v1/users/"+string(result.User.ID))
	writeJSON(w, http.StatusCreated, response)
}

func (h *Handler) handleGetUser(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.GetUser(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, userDTOFrom(view))
}

func (h *Handler) handleUpdateUser(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	expected, err := parseIfMatch(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req updateUserRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	input := app.UpdateUserInput{
		DisplayName: req.DisplayName, ExpiresAt: req.ExpiresAt, ClearExpiresAt: req.ClearExpiresAt,
		AccessProfileID: req.AccessProfileID, AuthPolicyID: req.AuthPolicyID, ClearAuthPolicy: req.ClearAuthPolicy,
		Notes: req.Notes, Tags: req.Tags, ExpectedVersion: expected,
	}
	if req.Status != nil {
		s := domain.UserStatus(*req.Status)
		input.Status = &s
	}
	if input.DisplayName == nil && input.Status == nil && input.ExpiresAt == nil && !input.ClearExpiresAt &&
		input.AccessProfileID == nil && input.AuthPolicyID == nil && !input.ClearAuthPolicy &&
		input.Notes == nil && input.Tags == nil {
		h.writeProblem(w, r, domain.ValidationError("body", "no updatable fields provided"))
		return
	}
	view, err := h.svc.UpdateUser(r.Context(), principalFromContext(r.Context()), id, input)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, userDTOFrom(view))
}

func (h *Handler) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if err := h.svc.DeleteUser(r.Context(), principalFromContext(r.Context()), id); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeNoContent(w)
}

func (h *Handler) handleSetUserEnabled(enabled bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := parsePathID(r)
		if err != nil {
			h.writeProblem(w, r, err)
			return
		}
		view, err := h.svc.SetUserEnabled(r.Context(), principalFromContext(r.Context()), id, enabled)
		if err != nil {
			h.writeProblem(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, userDTOFrom(view))
	}
}

func (h *Handler) handleRotateUserCredential(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req rotateCredentialRequest
	if err := decodeJSON(r, &req, false); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	result, err := h.svc.RotateUserCredential(r.Context(), principalFromContext(r.Context()), id, app.RotateCredentialInput{
		Kind: domain.UserCredentialKind(req.Kind), Password: req.Password, ExpiresAt: req.ExpiresAt,
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user":                   userDTOFrom(app.UserView{User: result.User}),
		"credential":             credentialDTOFrom(result.Credential),
		"secret":                 result.Secret,
		"secret_shown":           result.SecretShown,
		"secret_shown_once_only": result.SecretShown,
	})
}

// --- access profiles ---

type accessProfileDTO struct {
	ID                  string          `json:"id"`
	TenantID            string          `json:"tenant_id"`
	Name                string          `json:"name"`
	Description         string          `json:"description"`
	ClientTemplate      json.RawMessage `json:"client_template"`
	SubscriptionFormats []string        `json:"subscription_formats"`
	InstanceIDs         []string        `json:"instance_ids"`
	IsDefault           bool            `json:"is_default"`
	CreatedAt           time.Time       `json:"created_at"`
	UpdatedAt           time.Time       `json:"updated_at"`
	Version             uint64          `json:"version"`
}

func accessProfileDTOFrom(p domain.AccessProfile) accessProfileDTO {
	var template json.RawMessage
	if json.Valid([]byte(p.ClientTemplate)) {
		template = json.RawMessage(p.ClientTemplate)
	} else {
		template = json.RawMessage(`{}`)
	}
	var formats []string
	if json.Unmarshal([]byte(p.SubscriptionFormats), &formats) != nil || formats == nil {
		formats = []string{}
	}
	return accessProfileDTO{
		ID: string(p.ID), TenantID: string(p.TenantID), Name: p.Name, Description: p.Description,
		ClientTemplate: template, SubscriptionFormats: formats, InstanceIDs: []string{}, IsDefault: p.IsDefault,
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt, Version: uint64(p.Version),
	}
}

func (h *Handler) accessProfileDTOWithInstances(r *http.Request, p domain.AccessProfile) (accessProfileDTO, error) {
	dto := accessProfileDTOFrom(p)
	ids, err := h.svc.ProfileInstanceIDs(r.Context(), principalFromContext(r.Context()), p.ID)
	if err != nil {
		return dto, err
	}
	dto.InstanceIDs = ids
	return dto, nil
}

type accessProfileRequest struct {
	Name                string          `json:"name"`
	Description         string          `json:"description"`
	ClientTemplate      json.RawMessage `json:"client_template"`
	SubscriptionFormats []string        `json:"subscription_formats"`
	InstanceIDs         *[]string       `json:"instance_ids"`
	IsDefault           *bool           `json:"is_default"`
}

func (h *Handler) handleListAccessProfiles(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.ListAccessProfiles(r.Context(), principalFromContext(r.Context()), 200)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	out := make([]accessProfileDTO, 0, len(items))
	for _, p := range items {
		dto, dtoErr := h.accessProfileDTOWithInstances(r, p)
		if dtoErr != nil {
			h.writeProblem(w, r, dtoErr)
			return
		}
		out = append(out, dto)
	}
	writeJSON(w, http.StatusOK, listOf(out))
}

func (h *Handler) handleCreateAccessProfile(w http.ResponseWriter, r *http.Request) {
	var req accessProfileRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	template := "{}"
	if len(req.ClientTemplate) > 0 && string(req.ClientTemplate) != "null" {
		if !json.Valid(req.ClientTemplate) || strings.TrimSpace(string(req.ClientTemplate)) == "" {
			h.writeProblem(w, r, domain.ValidationError("client_template", "must be a JSON object"))
			return
		}
		template = string(req.ClientTemplate)
	}
	isDefault := false
	if req.IsDefault != nil {
		isDefault = *req.IsDefault
	}
	input := app.AccessProfileInput{
		Name: req.Name, Description: req.Description, ClientTemplate: template,
		SubscriptionFormats: req.SubscriptionFormats, IsDefault: isDefault,
	}
	if req.InstanceIDs != nil {
		input.InstanceIDs = *req.InstanceIDs
	}
	p, err := h.svc.CreateAccessProfile(r.Context(), principalFromContext(r.Context()), input)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	dto, err := h.accessProfileDTOWithInstances(r, p)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/access-profiles/"+string(p.ID))
	writeJSON(w, http.StatusCreated, dto)
}

func (h *Handler) handleGetAccessProfile(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	p, err := h.svc.GetAccessProfile(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	dto, err := h.accessProfileDTOWithInstances(r, p)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, dto)
}

func (h *Handler) handleUpdateAccessProfile(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	expected, err := parseIfMatch(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req accessProfileRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	template := ""
	if len(req.ClientTemplate) > 0 && string(req.ClientTemplate) != "null" {
		template = string(req.ClientTemplate)
	}
	isDefault := false
	if req.IsDefault != nil {
		isDefault = *req.IsDefault
	}
	input := app.AccessProfileInput{
		Name: req.Name, Description: req.Description, ClientTemplate: template,
		SubscriptionFormats: req.SubscriptionFormats, IsDefault: isDefault, ExpectedVersion: expected,
	}
	if req.InstanceIDs != nil {
		input.InstanceIDs = *req.InstanceIDs
	}
	p, err := h.svc.UpdateAccessProfile(r.Context(), principalFromContext(r.Context()), id, input)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	dto, err := h.accessProfileDTOWithInstances(r, p)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, dto)
}

func (h *Handler) handleDeleteAccessProfile(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if err := h.svc.DeleteAccessProfile(r.Context(), principalFromContext(r.Context()), id); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeNoContent(w)
}

// --- authentication policies ---

type authPolicyDTO struct {
	ID                        string    `json:"id"`
	TenantID                  string    `json:"tenant_id"`
	Name                      string    `json:"name"`
	InstanceID                *string   `json:"instance_id,omitempty"`
	Mode                      string    `json:"mode"`
	OfflineSnapshotTTLSeconds int       `json:"offline_snapshot_ttl_seconds"`
	FailClosed                bool      `json:"fail_closed"`
	DeviceLimitDefault        *int      `json:"device_limit_default,omitempty"`
	OnlineLimitDefault        *int      `json:"online_limit_default,omitempty"`
	IPLimitDefault            *int      `json:"ip_limit_default,omitempty"`
	AllowHWID                 bool      `json:"allow_hwid"`
	Priority                  int       `json:"priority"`
	Enabled                   bool      `json:"enabled"`
	CreatedAt                 time.Time `json:"created_at"`
	UpdatedAt                 time.Time `json:"updated_at"`
	Version                   uint64    `json:"version"`
}

func authPolicyDTOFrom(p domain.AuthenticationPolicy) authPolicyDTO {
	var instanceID *string
	if p.InstanceID != nil {
		v := string(*p.InstanceID)
		instanceID = &v
	}
	return authPolicyDTO{
		ID: string(p.ID), TenantID: string(p.TenantID), Name: p.Name, InstanceID: instanceID,
		Mode: string(p.Mode), OfflineSnapshotTTLSeconds: p.OfflineSnapshotTTLSeconds, FailClosed: p.FailClosed,
		DeviceLimitDefault: p.DeviceLimitDefault, OnlineLimitDefault: p.OnlineLimitDefault,
		IPLimitDefault: p.IPLimitDefault, AllowHWID: p.AllowHWID, Priority: p.Priority,
		Enabled: p.Enabled, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt, Version: uint64(p.Version),
	}
}

type authPolicyRequest struct {
	Name                      string `json:"name"`
	InstanceID                string `json:"instance_id"`
	ClearInstance             bool   `json:"clear_instance"`
	Mode                      string `json:"mode"`
	OfflineSnapshotTTLSeconds *int   `json:"offline_snapshot_ttl_seconds"`
	FailClosed                *bool  `json:"fail_closed"`
	DeviceLimitDefault        *int   `json:"device_limit_default"`
	OnlineLimitDefault        *int   `json:"online_limit_default"`
	IPLimitDefault            *int   `json:"ip_limit_default"`
	AllowHWID                 bool   `json:"allow_hwid"`
	Priority                  *int   `json:"priority"`
	Enabled                   *bool  `json:"enabled"`
}

func (h *Handler) handleListAuthPolicies(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.ListAuthPolicies(r.Context(), principalFromContext(r.Context()), 200)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	out := make([]authPolicyDTO, 0, len(items))
	for _, p := range items {
		out = append(out, authPolicyDTOFrom(p))
	}
	writeJSON(w, http.StatusOK, listOf(out))
}

func (h *Handler) handleCreateAuthPolicy(w http.ResponseWriter, r *http.Request) {
	var req authPolicyRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	p, err := h.svc.CreateAuthPolicy(r.Context(), principalFromContext(r.Context()), app.AuthPolicyInput{
		Name: req.Name, InstanceID: req.InstanceID, Mode: domain.AuthPolicyMode(req.Mode),
		OfflineSnapshotTTLSeconds: req.OfflineSnapshotTTLSeconds, FailClosed: req.FailClosed,
		DeviceLimitDefault: req.DeviceLimitDefault, OnlineLimitDefault: req.OnlineLimitDefault,
		IPLimitDefault: req.IPLimitDefault, AllowHWID: req.AllowHWID, Priority: req.Priority, Enabled: req.Enabled,
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/auth-policies/"+string(p.ID))
	writeJSON(w, http.StatusCreated, authPolicyDTOFrom(p))
}

func (h *Handler) handleGetAuthPolicy(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	p, err := h.svc.GetAuthPolicy(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, authPolicyDTOFrom(p))
}

func (h *Handler) handleUpdateAuthPolicy(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	expected, err := parseIfMatch(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req authPolicyRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	p, err := h.svc.UpdateAuthPolicy(r.Context(), principalFromContext(r.Context()), id, app.AuthPolicyInput{
		Name: req.Name, InstanceID: req.InstanceID, ClearInstance: req.ClearInstance, Mode: domain.AuthPolicyMode(req.Mode),
		OfflineSnapshotTTLSeconds: req.OfflineSnapshotTTLSeconds, FailClosed: req.FailClosed,
		DeviceLimitDefault: req.DeviceLimitDefault, OnlineLimitDefault: req.OnlineLimitDefault,
		IPLimitDefault: req.IPLimitDefault, AllowHWID: req.AllowHWID, Priority: req.Priority, Enabled: req.Enabled,
		ExpectedVersion: expected,
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, authPolicyDTOFrom(p))
}

func (h *Handler) handleDeleteAuthPolicy(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if err := h.svc.DeleteAuthPolicy(r.Context(), principalFromContext(r.Context()), id); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeNoContent(w)
}
