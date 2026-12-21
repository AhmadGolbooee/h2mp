package api

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"
)

func (h *Handler) registerRoutes() {
	// Public endpoints.
	h.register(route{Method: http.MethodPost, Path: "/api/v1/auth/login", Handler: h.handleLogin, Auth: authPublic,
		JSONBody: true, RateLimit: "login", Documented: true, OperationID: "login", Summary: "Password (+TOTP) login", Tags: []string{"auth"}, RequestBody: "LoginRequest"})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/auth/totp/verify", Handler: h.handleVerifyTOTP, Auth: authPublic,
		JSONBody: true, RateLimit: "totp", Documented: true, OperationID: "verifyTOTP", Summary: "Complete TOTP login challenge", Tags: []string{"auth"}, RequestBody: "TOTPVerifyRequest"})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/openapi.json", Handler: h.handleOpenAPI, Auth: authPublic,
		Documented: true, OperationID: "getOpenAPI", Summary: "OpenAPI 3.1 skeleton", Tags: []string{"system"}})
	h.register(route{Method: http.MethodGet, Path: "/healthz", Handler: h.handleHealthz, Auth: authPublic,
		Documented: true, OperationID: "healthz", Summary: "Liveness probe", Tags: []string{"system"}})
	h.register(route{Method: http.MethodGet, Path: "/readyz", Handler: h.handleReadyz, Auth: authPublic,
		Documented: true, OperationID: "readyz", Summary: "Readiness probe", Tags: []string{"system"}})

	// Current principal and profile (session or API key).
	h.register(route{Method: http.MethodGet, Path: "/api/v1/auth/me", Handler: h.handleMe, Auth: authAny,
		AllowMustChange: true, Documented: true, OperationID: "getMe", Summary: "Current administrator profile", Tags: []string{"auth"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/system/info", Handler: h.handleSystemInfo, Auth: authAny,
		Documented: true, OperationID: "getSystemInfo", Summary: "Installation and version information", Tags: []string{"system"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/system/health", Handler: h.handleSystemHealth, Auth: authAny,
		Documented: true, OperationID: "getSystemHealth", Summary: "Authenticated system health summary", Tags: []string{"system"}})

	// Session-only endpoints.
	h.register(route{Method: http.MethodPost, Path: "/api/v1/auth/logout", Handler: h.handleLogout, Auth: authSession,
		AllowMustChange: true, Documented: true, OperationID: "logout", Summary: "Revoke current session", Tags: []string{"auth"}, SuccessStatus: http.StatusNoContent})
	h.register(route{Method: http.MethodPatch, Path: "/api/v1/auth/me", Handler: h.handleUpdateMe, Auth: authSession,
		JSONBody: true, AllowMustChange: true, Documented: true, OperationID: "updateMe", Summary: "Update own profile", Tags: []string{"auth"}, RequestBody: "UpdateMeRequest"})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/auth/password/change", Handler: h.handleChangePassword, Auth: authSession,
		JSONBody: true, AllowMustChange: true, Documented: true, OperationID: "changePassword", Summary: "Change password and rotate session", Tags: []string{"auth"}, RequestBody: "ChangePasswordRequest"})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/auth/sessions", Handler: h.handleListSessions, Auth: authSession,
		AllowMustChange: true, Documented: true, OperationID: "listSessions", Summary: "List own sessions", Tags: []string{"auth"}})
	h.register(route{Method: http.MethodDelete, Path: "/api/v1/auth/sessions/{id}", Handler: h.handleRevokeSession, Auth: authSession,
		AllowMustChange: true, Documented: true, OperationID: "revokeSession", Summary: "Revoke own session", Tags: []string{"auth"}, SuccessStatus: http.StatusNoContent})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/auth/totp/setup", Handler: h.handleTOTPSetup, Auth: authSession,
		AllowMustChange: true, Documented: true, OperationID: "setupTOTP", Summary: "Start TOTP enrollment", Tags: []string{"auth"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/auth/totp/enable", Handler: h.handleTOTPEnable, Auth: authSession,
		JSONBody: true, AllowMustChange: true, Documented: true, OperationID: "enableTOTP", Summary: "Enable TOTP and issue recovery codes", Tags: []string{"auth"}, RequestBody: "TOTPCodeRequest"})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/auth/totp/disable", Handler: h.handleTOTPDisable, Auth: authSession,
		JSONBody: true, AllowMustChange: true, Documented: true, OperationID: "disableTOTP", Summary: "Disable TOTP", Tags: []string{"auth"}, RequestBody: "TOTPDisableRequest"})

	// Administrators.
	h.register(route{Method: http.MethodGet, Path: "/api/v1/admins", Handler: h.handleListAdmins, Auth: authAny, Permission: "admin:list",
		Documented: true, OperationID: "listAdmins", Summary: "List administrators", Tags: []string{"admins"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/admins", Handler: h.handleCreateAdmin, Auth: authAny, Permission: "admin:write",
		JSONBody: true, Idempotent: true, CacheResponse: false, Documented: true, OperationID: "createAdmin", Summary: "Create administrator", Tags: []string{"admins"}, RequestBody: "CreateAdminRequest", SuccessStatus: http.StatusCreated})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/admins/{id}", Handler: h.handleGetAdmin, Auth: authAny, Permission: "admin:list",
		Documented: true, OperationID: "getAdmin", Summary: "Get administrator", Tags: []string{"admins"}})
	h.register(route{Method: http.MethodPatch, Path: "/api/v1/admins/{id}", Handler: h.handleUpdateAdmin, Auth: authAny, Permission: "admin:write",
		JSONBody: true, Idempotent: true, CacheResponse: true, Documented: true, OperationID: "updateAdmin", Summary: "Update administrator", Tags: []string{"admins"}, RequestBody: "UpdateAdminRequest"})
	h.register(route{Method: http.MethodDelete, Path: "/api/v1/admins/{id}", Handler: h.handleDeleteAdmin, Auth: authAny, Permission: "admin:write",
		Idempotent: true, CacheResponse: true, Documented: true, OperationID: "deleteAdmin", Summary: "Soft-delete administrator", Tags: []string{"admins"}, SuccessStatus: http.StatusNoContent})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/admins/{id}/disable", Handler: h.handleDisableAdmin, Auth: authAny, Permission: "admin:write",
		Idempotent: true, CacheResponse: true, Documented: true, OperationID: "disableAdmin", Summary: "Disable administrator", Tags: []string{"admins"}, SuccessStatus: http.StatusNoContent})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/admins/{id}/reset-password", Handler: h.handleResetAdminPassword, Auth: authAny, Permission: "admin:write",
		Idempotent: true, CacheResponse: false, Documented: true, OperationID: "resetAdminPassword", Summary: "Reset administrator password", Tags: []string{"admins"}})

	// Roles and permissions.
	h.register(route{Method: http.MethodGet, Path: "/api/v1/permissions", Handler: h.handleListPermissions, Auth: authAny, Permission: "role:read",
		Documented: true, OperationID: "listPermissions", Summary: "List permission catalogue", Tags: []string{"roles"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/roles", Handler: h.handleListRoles, Auth: authAny, Permission: "role:read",
		Documented: true, OperationID: "listRoles", Summary: "List roles", Tags: []string{"roles"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/roles", Handler: h.handleCreateRole, Auth: authAny, Permission: "role:write",
		JSONBody: true, Idempotent: true, CacheResponse: true, Documented: true, OperationID: "createRole", Summary: "Create custom role", Tags: []string{"roles"}, RequestBody: "CreateRoleRequest", SuccessStatus: http.StatusCreated})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/roles/{id}", Handler: h.handleGetRole, Auth: authAny, Permission: "role:read",
		Documented: true, OperationID: "getRole", Summary: "Get role", Tags: []string{"roles"}})
	h.register(route{Method: http.MethodPatch, Path: "/api/v1/roles/{id}", Handler: h.handleUpdateRole, Auth: authAny, Permission: "role:write",
		JSONBody: true, Idempotent: true, CacheResponse: true, Documented: true, OperationID: "updateRole", Summary: "Update custom role", Tags: []string{"roles"}, RequestBody: "UpdateRoleRequest"})
	h.register(route{Method: http.MethodDelete, Path: "/api/v1/roles/{id}", Handler: h.handleDeleteRole, Auth: authAny, Permission: "role:write",
		Idempotent: true, CacheResponse: true, Documented: true, OperationID: "deleteRole", Summary: "Delete custom role", Tags: []string{"roles"}, SuccessStatus: http.StatusNoContent})

	// API keys.
	h.register(route{Method: http.MethodGet, Path: "/api/v1/api-keys", Handler: h.handleListAPIKeys, Auth: authAny, Permission: "apikey:write",
		Documented: true, OperationID: "listAPIKeys", Summary: "List API keys", Tags: []string{"api-keys"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/api-keys", Handler: h.handleCreateAPIKey, Auth: authAny, Permission: "apikey:write",
		JSONBody: true, Idempotent: true, CacheResponse: false, Documented: true, OperationID: "createAPIKey", Summary: "Create scoped API key", Tags: []string{"api-keys"}, RequestBody: "CreateAPIKeyRequest", SuccessStatus: http.StatusCreated})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/api-keys/{id}", Handler: h.handleGetAPIKey, Auth: authAny, Permission: "apikey:write",
		Documented: true, OperationID: "getAPIKey", Summary: "Get API key", Tags: []string{"api-keys"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/api-keys/{id}/rotate", Handler: h.handleRotateAPIKey, Auth: authAny, Permission: "apikey:write",
		Idempotent: true, CacheResponse: false, Documented: true, OperationID: "rotateAPIKey", Summary: "Rotate API key", Tags: []string{"api-keys"}, SuccessStatus: http.StatusCreated})
	h.register(route{Method: http.MethodDelete, Path: "/api/v1/api-keys/{id}", Handler: h.handleRevokeAPIKey, Auth: authAny, Permission: "apikey:write",
		Idempotent: true, CacheResponse: true, Documented: true, OperationID: "revokeAPIKey", Summary: "Revoke API key", Tags: []string{"api-keys"}, SuccessStatus: http.StatusNoContent})

	// Audit.
	h.register(route{Method: http.MethodGet, Path: "/api/v1/audit-events", Handler: h.handleListAudit, Auth: authAny, Permission: "audit:read",
		Documented: true, OperationID: "listAuditEvents", Summary: "Query audit events", Tags: []string{"audit"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/audit-events/verify", Handler: h.handleVerifyAudit, Auth: authAny, Permission: "audit:read",
		Documented: true, OperationID: "verifyAuditChain", Summary: "Verify tenant audit chain", Tags: []string{"audit"}})

	// M8 local server/agent read-only view (remote management remains M12).
	h.register(route{Method: http.MethodGet, Path: "/api/v1/servers", Handler: h.handleListServers, Auth: authAny, Permission: "server:read",
		Documented: true, OperationID: "listServers", Summary: "List local server identity", Tags: []string{"servers"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/servers/{id}", Handler: h.handleGetServer, Auth: authAny, Permission: "server:read",
		Documented: true, OperationID: "getServer", Summary: "Get local server identity", Tags: []string{"servers"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/servers/{id}/health", Handler: h.handleGetServerHealth, Auth: authAny, Permission: "server:read",
		Documented: true, OperationID: "getServerHealth", Summary: "Get local server/agent health summary", Tags: []string{"servers"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/servers/{id}/agent", Handler: h.handleGetServerAgent, Auth: authAny, Permission: "server:read",
		Documented: true, OperationID: "getServerAgent", Summary: "Get local Agent metadata/capabilities", Tags: []string{"servers"}})

	// M5 local Hysteria core instances, typed config and lifecycle.
	h.register(route{Method: http.MethodGet, Path: "/api/v1/meta/core-versions", Handler: h.handleListCoreVersions, Auth: authAny,
		Documented: true, OperationID: "listCoreVersions", Summary: "List pinned official core versions", Tags: []string{"meta"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/meta/core-capabilities", Handler: h.handleCoreCapabilities, Auth: authAny,
		Documented: true, OperationID: "getCoreCapabilities", Summary: "Get managed core capabilities", Tags: []string{"meta"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/instances", Handler: h.handleListInstances, Auth: authAny, Permission: "instance:read",
		Documented: true, OperationID: "listInstances", Summary: "List Hysteria instances", Tags: []string{"instances"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/instances", Handler: h.handleCreateInstance, Auth: authAny, Permission: "instance:config:write",
		JSONBody: true, Documented: true, OperationID: "createInstance", Summary: "Create a local Hysteria instance with initial config", Tags: []string{"instances"}, RequestBody: "CreateInstanceRequest", SuccessStatus: http.StatusCreated})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/instances/{id}", Handler: h.handleGetInstance, Auth: authAny, Permission: "instance:read",
		Documented: true, OperationID: "getInstance", Summary: "Get Hysteria instance", Tags: []string{"instances"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/instances/{id}/status", Handler: h.handleGetInstanceStatus, Auth: authAny, Permission: "instance:read",
		Documented: true, OperationID: "getInstanceStatus", Summary: "Get observed instance status and drift", Tags: []string{"instances"}})
	h.register(route{Method: http.MethodDelete, Path: "/api/v1/instances/{id}", Handler: h.handleDeleteInstance, Auth: authAny, Permission: "instance:delete",
		Idempotent: true, CacheResponse: true, Documented: true, OperationID: "deleteInstance", Summary: "Safely decommission a stopped instance", Tags: []string{"instances"}, SuccessStatus: http.StatusNoContent})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/instances/{id}/config", Handler: h.handleGetInstanceConfig, Auth: authAny, Permission: "instance:read",
		Documented: true, OperationID: "getInstanceConfig", Summary: "Get redacted config revisions", Tags: []string{"instances"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/instances/{id}/config/revisions", Handler: h.handleGetInstanceConfig, Auth: authAny, Permission: "instance:read",
		Documented: true, OperationID: "listInstanceConfigRevisions", Summary: "List redacted config revision history", Tags: []string{"instances"}})
	h.register(route{Method: http.MethodPut, Path: "/api/v1/instances/{id}/config", Handler: h.handlePutInstanceConfig, Auth: authAny, Permission: "instance:config:write",
		JSONBody: true, Documented: true, OperationID: "putInstanceConfig", Summary: "Create a validated config revision", Tags: []string{"instances"}, RequestBody: "HysteriaCoreConfigInput", SuccessStatus: http.StatusCreated})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/instances/{id}/config/validate", Handler: h.handleValidateInstanceConfig, Auth: authAny, Permission: "instance:config:write",
		JSONBody: true, Documented: true, OperationID: "validateInstanceConfig", Summary: "Dry-run config validation", Tags: []string{"instances"}, RequestBody: "HysteriaCoreConfigInput"})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/instances/{id}/config/rollback", Handler: h.handleRollbackInstanceConfig, Auth: authAny, Permission: "instance:operate",
		JSONBody: true, Idempotent: true, CacheResponse: true, Documented: true, OperationID: "rollbackInstanceConfig", Summary: "Rollback to a validated config revision", Tags: []string{"instances"}, RequestBody: "RollbackInstanceConfigRequest", SuccessStatus: http.StatusAccepted})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/instances/{id}/config/apply", Handler: h.handleApplyInstanceConfig, Auth: authAny, Permission: "instance:operate",
		JSONBody: true, Idempotent: true, CacheResponse: true, Documented: true, OperationID: "applyInstanceConfig", Summary: "Apply a validated config revision via Agent and helper", Tags: []string{"instances"}, RequestBody: "ApplyInstanceConfigRequest", SuccessStatus: http.StatusAccepted})
	for _, action := range []string{"start", "stop", "restart", "status"} {
		h.register(route{Method: http.MethodPost, Path: "/api/v1/instances/{id}/actions/" + action, Handler: h.handleInstanceAction(action), Auth: authAny, Permission: "instance:operate",
			Idempotent: true, CacheResponse: true, Documented: true, OperationID: "instance" + strings.ToUpper(action[:1]) + action[1:], Summary: "Enqueue instance " + action + " operation", Tags: []string{"instances"}, SuccessStatus: http.StatusAccepted})
	}

	// M6 client users, credentials, access profiles and authentication policies.
	h.register(route{Method: http.MethodGet, Path: "/api/v1/users", Handler: h.handleListUsers, Auth: authAny, Permission: "user:read",
		Documented: true, OperationID: "listUsers", Summary: "List client users", Tags: []string{"users"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/users", Handler: h.handleCreateUser, Auth: authAny, Permission: "user:write",
		JSONBody: true, Idempotent: true, CacheResponse: false, Documented: true, OperationID: "createUser", Summary: "Create client user with one-time credential", Tags: []string{"users"}, RequestBody: "CreateUserRequest", SuccessStatus: http.StatusCreated})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/users/{id}", Handler: h.handleGetUser, Auth: authAny, Permission: "user:read",
		Documented: true, OperationID: "getUser", Summary: "Get client user", Tags: []string{"users"}})
	h.register(route{Method: http.MethodPatch, Path: "/api/v1/users/{id}", Handler: h.handleUpdateUser, Auth: authAny, Permission: "user:write",
		JSONBody: true, Idempotent: true, CacheResponse: true, Documented: true, OperationID: "updateUser", Summary: "Update client user", Tags: []string{"users"}, RequestBody: "UpdateUserRequest"})
	h.register(route{Method: http.MethodDelete, Path: "/api/v1/users/{id}", Handler: h.handleDeleteUser, Auth: authAny, Permission: "user:delete",
		Idempotent: true, CacheResponse: true, Documented: true, OperationID: "deleteUser", Summary: "Soft-delete client user", Tags: []string{"users"}, SuccessStatus: http.StatusNoContent})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/users/{id}/enable", Handler: h.handleSetUserEnabled(true), Auth: authAny, Permission: "user:write",
		Idempotent: true, CacheResponse: true, Documented: true, OperationID: "enableUser", Summary: "Enable client user", Tags: []string{"users"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/users/{id}/disable", Handler: h.handleSetUserEnabled(false), Auth: authAny, Permission: "user:write",
		Idempotent: true, CacheResponse: true, Documented: true, OperationID: "disableUser", Summary: "Disable client user", Tags: []string{"users"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/users/{id}/credentials/rotate", Handler: h.handleRotateUserCredential, Auth: authAny, Permission: "user:write",
		Idempotent: true, CacheResponse: false, Documented: true, OperationID: "rotateUserCredential", Summary: "Rotate client credential (secret shown once)", Tags: []string{"users"}, RequestBody: "RotateCredentialRequest"})

	h.register(route{Method: http.MethodGet, Path: "/api/v1/access-profiles", Handler: h.handleListAccessProfiles, Auth: authAny, Permission: "profile:read",
		Documented: true, OperationID: "listAccessProfiles", Summary: "List access profiles", Tags: []string{"access-profiles"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/access-profiles", Handler: h.handleCreateAccessProfile, Auth: authAny, Permission: "profile:write",
		JSONBody: true, Idempotent: true, CacheResponse: true, Documented: true, OperationID: "createAccessProfile", Summary: "Create access profile", Tags: []string{"access-profiles"}, RequestBody: "AccessProfileRequest", SuccessStatus: http.StatusCreated})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/access-profiles/{id}", Handler: h.handleGetAccessProfile, Auth: authAny, Permission: "profile:read",
		Documented: true, OperationID: "getAccessProfile", Summary: "Get access profile", Tags: []string{"access-profiles"}})
	h.register(route{Method: http.MethodPatch, Path: "/api/v1/access-profiles/{id}", Handler: h.handleUpdateAccessProfile, Auth: authAny, Permission: "profile:write",
		JSONBody: true, Idempotent: true, CacheResponse: true, Documented: true, OperationID: "updateAccessProfile", Summary: "Update access profile", Tags: []string{"access-profiles"}, RequestBody: "AccessProfileRequest"})
	h.register(route{Method: http.MethodDelete, Path: "/api/v1/access-profiles/{id}", Handler: h.handleDeleteAccessProfile, Auth: authAny, Permission: "profile:write",
		Idempotent: true, CacheResponse: true, Documented: true, OperationID: "deleteAccessProfile", Summary: "Delete access profile", Tags: []string{"access-profiles"}, SuccessStatus: http.StatusNoContent})

	h.register(route{Method: http.MethodGet, Path: "/api/v1/auth-policies", Handler: h.handleListAuthPolicies, Auth: authAny, Permission: "policy:read",
		Documented: true, OperationID: "listAuthPolicies", Summary: "List authentication policies", Tags: []string{"auth-policies"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/auth-policies", Handler: h.handleCreateAuthPolicy, Auth: authAny, Permission: "policy:write",
		JSONBody: true, Idempotent: true, CacheResponse: true, Documented: true, OperationID: "createAuthPolicy", Summary: "Create authentication policy", Tags: []string{"auth-policies"}, RequestBody: "AuthPolicyRequest", SuccessStatus: http.StatusCreated})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/auth-policies/{id}", Handler: h.handleGetAuthPolicy, Auth: authAny, Permission: "policy:read",
		Documented: true, OperationID: "getAuthPolicy", Summary: "Get authentication policy", Tags: []string{"auth-policies"}})
	h.register(route{Method: http.MethodPatch, Path: "/api/v1/auth-policies/{id}", Handler: h.handleUpdateAuthPolicy, Auth: authAny, Permission: "policy:write",
		JSONBody: true, Idempotent: true, CacheResponse: true, Documented: true, OperationID: "updateAuthPolicy", Summary: "Update authentication policy", Tags: []string{"auth-policies"}, RequestBody: "AuthPolicyRequest"})
	h.register(route{Method: http.MethodDelete, Path: "/api/v1/auth-policies/{id}", Handler: h.handleDeleteAuthPolicy, Auth: authAny, Permission: "policy:write",
		Idempotent: true, CacheResponse: true, Documented: true, OperationID: "deleteAuthPolicy", Summary: "Delete authentication policy", Tags: []string{"auth-policies"}, SuccessStatus: http.StatusNoContent})

	// M7 accounting, quota, usage, gaps and sessions/kick.
	h.register(route{Method: http.MethodGet, Path: "/api/v1/users/{id}/quota", Handler: h.handleGetUserQuota, Auth: authAny, Permission: "quota:write",
		Documented: true, OperationID: "getUserQuota", Summary: "Get client user quota definitions", Tags: []string{"accounting"}})
	h.register(route{Method: http.MethodPut, Path: "/api/v1/users/{id}/quota", Handler: h.handlePutUserQuota, Auth: authAny, Permission: "quota:write",
		JSONBody: true, Idempotent: true, CacheResponse: true, Documented: true, OperationID: "putUserQuota", Summary: "Atomically replace client user quotas", Tags: []string{"accounting"}, RequestBody: "PutUserQuotaRequest"})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/users/{id}/usage", Handler: h.handleGetUserUsage, Auth: authAny, Permission: "user:read",
		Documented: true, OperationID: "getUserUsage", Summary: "Get client user accepted usage and effective quotas", Tags: []string{"accounting"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/users/{id}/reset-usage", Handler: h.handleResetUserUsage, Auth: authAny, Permission: "quota:write",
		Documented: true, OperationID: "resetUserUsage", Summary: "Audited reset marker for current-period quota usage", Tags: []string{"accounting"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/users/{id}/kick", Handler: h.handleKickUser, Auth: authAny, Permission: "session:kick",
		Documented: true, OperationID: "kickUser", Summary: "Disconnect all connections of a user via Agent /kick", Tags: []string{"sessions"}, SuccessStatus: http.StatusAccepted})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/instances/{id}/sessions", Handler: h.handleListInstanceSessions, Auth: authAny, Permission: "session:read",
		Documented: true, OperationID: "listInstanceSessions", Summary: "List Agent-derived online sessions for an instance", Tags: []string{"sessions"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/instances/{id}/sessions/{session_id}/kick", Handler: h.handleKickInstanceSession, Auth: authAny, Permission: "session:kick",
		Documented: true, OperationID: "kickInstanceSession", Summary: "Kick a user auth ID on an instance via Agent /kick", Tags: []string{"sessions"}, SuccessStatus: http.StatusAccepted})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/usage", Handler: h.handleQueryUsage, Auth: authAny, Permission: "usage:read",
		Documented: true, OperationID: "queryUsage", Summary: "Query aggregated integer-byte traffic usage", Tags: []string{"accounting"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/usage/export", Handler: h.handleExportUsage, Auth: authAny, Permission: "usage:read",
		Documented: true, OperationID: "exportUsage", Summary: "Export aggregated usage as JSON or CSV", Tags: []string{"accounting"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/accounting/gaps", Handler: h.handleListAccountingGaps, Auth: authAny, Permission: "usage:read",
		Documented: true, OperationID: "listAccountingGaps", Summary: "List durable accounting gaps", Tags: []string{"accounting"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/accounting/gaps/{id}/resolve", Handler: h.handleResolveAccountingGap, Auth: authAny, Permission: "quota:write",
		JSONBody: true, Documented: true, OperationID: "resolveAccountingGap", Summary: "Evidence-based audited gap reconciliation", Tags: []string{"accounting"}, RequestBody: "ResolveAccountingGapRequest"})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/accounting/sweep", Handler: h.handleAccountingSweep, Auth: authAny, Permission: "quota:write",
		Documented: true, OperationID: "runAccountingSweep", Summary: "Run expiry, quota and reservation reconciliation sweeps", Tags: []string{"accounting"}})

	// M8 subscriptions and client config delivery.
	h.register(route{Method: http.MethodGet, Path: "/api/v1/subscriptions", Handler: h.handleListSubscriptions, Auth: authAny, Permission: "subscription:read",
		Documented: true, OperationID: "listSubscriptions", Summary: "List subscriptions", Tags: []string{"subscriptions"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/subscriptions", Handler: h.handleCreateSubscription, Auth: authAny, Permission: "subscription:write",
		JSONBody: true, Idempotent: true, CacheResponse: false, Documented: true, OperationID: "createSubscription", Summary: "Create subscription and show token once", Tags: []string{"subscriptions"}, RequestBody: "CreateSubscriptionRequest", SuccessStatus: http.StatusCreated})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/subscriptions/{id}", Handler: h.handleGetSubscription, Auth: authAny, Permission: "subscription:read",
		Documented: true, OperationID: "getSubscription", Summary: "Get subscription metadata", Tags: []string{"subscriptions"}})
	h.register(route{Method: http.MethodPatch, Path: "/api/v1/subscriptions/{id}", Handler: h.handleUpdateSubscription, Auth: authAny, Permission: "subscription:write",
		JSONBody: true, Idempotent: true, CacheResponse: true, Documented: true, OperationID: "updateSubscription", Summary: "Update subscription formats/expiry", Tags: []string{"subscriptions"}, RequestBody: "UpdateSubscriptionRequest"})
	h.register(route{Method: http.MethodDelete, Path: "/api/v1/subscriptions/{id}", Handler: h.handleRevokeSubscription, Auth: authAny, Permission: "subscription:write",
		Idempotent: true, CacheResponse: true, Documented: true, OperationID: "revokeSubscription", Summary: "Revoke subscription token", Tags: []string{"subscriptions"}, SuccessStatus: http.StatusNoContent})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/subscriptions/{id}/rotate", Handler: h.handleRotateSubscription, Auth: authAny, Permission: "subscription:write",
		Idempotent: true, CacheResponse: false, Documented: true, OperationID: "rotateSubscription", Summary: "Rotate subscription token (old link invalid)", Tags: []string{"subscriptions"}, RequestBody: "RotateSubscriptionRequest", SuccessStatus: http.StatusCreated})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/subscriptions/{id}/render", Handler: h.handleRenderSubscription, Auth: authAny, Permission: "subscription:read",
		Documented: true, OperationID: "renderSubscription", Summary: "Render subscription client configuration", Tags: []string{"subscriptions"}})
	h.register(route{Method: http.MethodGet, Path: "/sub/v1/{token}/qr", Handler: h.handlePublicSubscriptionQR, Auth: authPublic,
		RateLimit: "public_subscription", Documented: true, OperationID: "getPublicSubscriptionQR", Summary: "Public subscription URI QR", Tags: []string{"subscriptions"}})
	h.register(route{Method: http.MethodGet, Path: "/sub/v1/{token}/{format}", Handler: h.handlePublicSubscriptionFormat, Auth: authPublic,
		RateLimit: "public_subscription", Documented: true, OperationID: "getPublicSubscriptionFormat", Summary: "Public subscription configuration by format", Tags: []string{"subscriptions"}})
	h.register(route{Method: http.MethodGet, Path: "/sub/v1/{token}", Handler: h.handlePublicSubscriptionDefault, Auth: authPublic,
		RateLimit: "public_subscription", Documented: true, OperationID: "getPublicSubscription", Summary: "Public subscription configuration", Tags: []string{"subscriptions"}})

	// Operations (M4 typed operations history and safe cancel/retry).
	h.register(route{Method: http.MethodGet, Path: "/api/v1/operations", Handler: h.handleListOperations, Auth: authAny, Permission: "operations:read",
		Documented: true, OperationID: "listOperations", Summary: "List recent operations", Tags: []string{"operations"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/operations/{id}", Handler: h.handleGetOperation, Auth: authAny, Permission: "operations:read",
		Documented: true, OperationID: "getOperation", Summary: "Get operation task", Tags: []string{"operations"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/operations/{id}/cancel", Handler: h.handleCancelOperation, Auth: authAny, Permission: "operations:write",
		Documented: true, OperationID: "cancelOperation", Summary: "Cancel a non-running operation", Tags: []string{"operations"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/operations/{id}/retry", Handler: h.handleRetryOperation, Auth: authAny, Permission: "operations:write",
		Documented: true, OperationID: "retryOperation", Summary: "Retry a terminal failed/cancelled operation", Tags: []string{"operations"}, SuccessStatus: http.StatusCreated})
}

type openAPISpec struct {
	OpenAPI    string                    `json:"openapi"`
	Info       map[string]any            `json:"info"`
	Paths      map[string]map[string]any `json:"paths"`
	Components map[string]any            `json:"components"`
}

func buildOpenAPI(routes []route) ([]byte, error) {
	spec := openAPISpec{
		OpenAPI: "3.1.0",
		Info: map[string]any{
			"title":       "H2MP Control Plane API",
			"version":     "1.0.0-m8",
			"description": "H2MP control plane API: identity/RBAC/audit (M2), operations/Agent (M4), instances/core lifecycle (M5), client users/profiles/policies (M6), accounting/quota/sessions (M7), subscriptions/client config delivery/CLI support (M8). All changes are additive; secrets are redacted from published schemas.",
		},
		Paths: make(map[string]map[string]any),
		Components: map[string]any{
			"securitySchemes": map[string]any{
				"bearerApiKey":  map[string]any{"type": "http", "scheme": "bearer", "description": "Scoped API key: h2mp_<prefix>_<secret>"},
				"sessionCookie": map[string]any{"type": "apiKey", "in": "cookie", "name": DefaultSessionCookie},
			},
			"schemas": map[string]any{
				"Problem": map[string]any{
					"type":     "object",
					"required": []string{"type", "title", "status", "code"},
					"properties": map[string]any{
						"type": map[string]any{"type": "string"}, "title": map[string]any{"type": "string"},
						"status": map[string]any{"type": "integer"}, "code": map[string]any{"type": "string"},
						"detail": map[string]any{"type": "string"}, "instance": map[string]any{"type": "string"},
						"request_id": map[string]any{"type": "string"},
						"errors":     map[string]any{"type": "array", "items": map[string]any{"type": "object"}},
					},
				},
				"SubscriptionSecretEnvelope": map[string]any{
					"type":     "object",
					"required": []string{"subscription", "token", "url_path", "secret_shown"},
					"properties": map[string]any{
						"subscription": map[string]any{"$ref": "#/components/schemas/Subscription"},
						"token":        map[string]any{"type": "string", "description": "One-time subscription token; only returned on create/rotate"},
						"url_path":     map[string]any{"type": "string", "description": "Relative public subscription path /sub/v1/<token>"},
						"secret_shown": map[string]any{"type": "boolean"},
					},
				},
				"Subscription": map[string]any{
					"type":     "object",
					"required": []string{"id", "tenant_id", "user_id", "access_profile_id", "token_prefix", "status", "formats", "version"},
					"properties": map[string]any{
						"id": map[string]any{"type": "string"}, "tenant_id": map[string]any{"type": "string"},
						"user_id": map[string]any{"type": "string"}, "access_profile_id": map[string]any{"type": "string"},
						"token_prefix": map[string]any{"type": "string"}, "status": map[string]any{"type": "string", "enum": []string{"active", "revoked"}},
						"formats":         map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": []string{"uri", "clash", "singbox", "json"}}},
						"expires_at":      map[string]any{"type": "string", "format": "date-time"},
						"last_fetched_at": map[string]any{"type": "string", "format": "date-time"},
						"fetch_count":     map[string]any{"type": "integer"}, "rotated_at": map[string]any{"type": "string", "format": "date-time"},
						"created_at": map[string]any{"type": "string", "format": "date-time"}, "updated_at": map[string]any{"type": "string", "format": "date-time"},
						"version": map[string]any{"type": "integer"},
					},
				},
				"CreateSubscriptionRequest": map[string]any{
					"type": "object", "required": []string{"user_id"},
					"properties": map[string]any{
						"user_id":    map[string]any{"type": "string"},
						"formats":    map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": []string{"uri", "clash", "singbox", "json"}}},
						"expires_at": map[string]any{"type": "string", "format": "date-time"},
					},
				},
				"UpdateSubscriptionRequest": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"formats":          map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": []string{"uri", "clash", "singbox", "json"}}},
						"expires_at":       map[string]any{"type": "string", "format": "date-time"},
						"clear_expires_at": map[string]any{"type": "boolean"},
					},
				},
				"RotateSubscriptionRequest": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"expires_at":       map[string]any{"type": "string", "format": "date-time"},
						"clear_expires_at": map[string]any{"type": "boolean"},
					},
				},
				"RollbackInstanceConfigRequest": map[string]any{
					"type": "object", "required": []string{"generation"},
					"properties": map[string]any{"generation": map[string]any{"type": "integer", "minimum": 1}},
				},
				"AccessProfileRequest": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"name": map[string]any{"type": "string"}, "description": map[string]any{"type": "string"},
						"client_template":      map[string]any{"type": "object", "description": "Allowlisted non-secret template: name, server, sni, alpn, pin_sha256"},
						"subscription_formats": map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": []string{"uri", "clash", "singbox", "json"}}},
						"instance_ids":         map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Ordered linked instance IDs (priority by index)"},
						"is_default":           map[string]any{"type": "boolean"},
					},
				},
			},
		},
	}
	sorted := append([]route(nil), routes...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Path != sorted[j].Path {
			return sorted[i].Path < sorted[j].Path
		}
		return sorted[i].Method < sorted[j].Method
	})
	for _, rt := range sorted {
		if !rt.Documented {
			continue
		}
		pathItem := spec.Paths[rt.Path]
		if pathItem == nil {
			pathItem = make(map[string]any)
			spec.Paths[rt.Path] = pathItem
		}
		op := map[string]any{
			"operationId": rt.OperationID,
			"summary":     rt.Summary,
			"tags":        rt.Tags,
			"responses": map[string]any{
				"200": map[string]any{"description": "Success"},
				"default": map[string]any{
					"description": "Problem response",
					"content": map[string]any{"application/problem+json": map[string]any{
						"schema": map[string]any{"$ref": "#/components/schemas/Problem"},
					}},
				},
			},
		}
		if rt.SuccessStatus != 0 && rt.SuccessStatus != http.StatusOK {
			op["responses"] = map[string]any{
				strings.TrimSpace(strings.Join([]string{itoaStatus(rt.SuccessStatus)}, "")): map[string]any{"description": "Success"},
				"default": map[string]any{
					"description": "Problem response",
					"content": map[string]any{"application/problem+json": map[string]any{
						"schema": map[string]any{"$ref": "#/components/schemas/Problem"},
					}},
				},
			}
		}
		if rt.Auth == authPublic {
			op["security"] = []any{}
		} else if rt.Auth == authSession {
			op["security"] = []any{map[string]any{"sessionCookie": []string{}}}
		} else {
			op["security"] = []any{map[string]any{"bearerApiKey": []string{}}, map[string]any{"sessionCookie": []string{}}}
		}
		var params []any
		for _, seg := range strings.Split(strings.TrimPrefix(rt.Path, "/"), "/") {
			if strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}") {
				name := strings.TrimSuffix(strings.TrimPrefix(seg, "{"), "}")
				params = append(params, map[string]any{
					"name": name, "in": "path", "required": true,
					"schema": map[string]any{"type": "string"},
				})
			}
		}
		queryParams := openAPIQueryParams(rt.Path)
		for _, name := range queryParams {
			params = append(params, map[string]any{
				"name": name, "in": "query", "required": false,
				"schema": map[string]any{"type": "string"},
			})
		}
		if rt.Path == "/api/v1/meta/core-capabilities" {
			params = append(params, map[string]any{"name": "version", "in": "query", "required": false, "schema": map[string]any{"type": "string"}})
		}
		if len(params) > 0 {
			op["parameters"] = params
		}
		if rt.JSONBody {
			bodyRequired := rt.RequestBody != "RotateSubscriptionRequest"
			schema := map[string]any{"type": "object", "title": rt.RequestBody}
			if rt.RequestBody != "" {
				if _, known := spec.Components["schemas"].(map[string]any)[rt.RequestBody]; known {
					schema = map[string]any{"$ref": "#/components/schemas/" + rt.RequestBody}
				}
			}
			op["requestBody"] = map[string]any{
				"required": bodyRequired,
				"content": map[string]any{"application/json": map[string]any{
					"schema": schema,
				}},
			}
		}
		if strings.HasPrefix(rt.Path, "/sub/v1/") {
			op["responses"].(map[string]any)["200"] = map[string]any{
				"description": "Subscription client configuration (format-specific content type); ETag/Cache-Control: no-store/Referrer-Policy: no-referrer headers",
				"headers": map[string]any{
					"ETag":            map[string]any{"schema": map[string]any{"type": "string"}},
					"Cache-Control":   map[string]any{"schema": map[string]any{"type": "string"}},
					"Referrer-Policy": map[string]any{"schema": map[string]any{"type": "string"}},
				},
				"content": map[string]any{
					"text/plain":       map[string]any{"schema": map[string]any{"type": "string"}},
					"application/yaml": map[string]any{"schema": map[string]any{"type": "string"}},
					"application/json": map[string]any{"schema": map[string]any{"type": "object"}},
					"image/png":        map[string]any{"schema": map[string]any{"type": "string", "contentEncoding": "binary"}},
					"image/svg+xml":    map[string]any{"schema": map[string]any{"type": "string"}},
				},
			}
			op["responses"].(map[string]any)["304"] = map[string]any{"description": "Not Modified (If-None-Match matched ETag)"}
		}
		pathItem[strings.ToLower(rt.Method)] = op
	}
	return json.MarshalIndent(spec, "", "  ")
}

// openAPIQueryParams returns the documented allowlisted query parameters for a
// route path. Unknown query parameters are rejected by handlers.
func openAPIQueryParams(path string) []string {
	switch path {
	case "/api/v1/subscriptions":
		return []string{"user_id", "status", "limit", "cursor", "sort"}
	case "/api/v1/users":
		return []string{"status", "access_profile_id", "limit", "cursor", "sort"}
	case "/api/v1/instances":
		return []string{"status", "server_id", "enabled", "limit", "cursor", "sort"}
	case "/api/v1/operations":
		return []string{"status", "type", "target_id", "limit", "cursor", "sort"}
	case "/api/v1/audit-events":
		return []string{"actor_type", "actor_id", "action", "resource_type", "resource_id", "outcome", "from", "to", "limit", "cursor"}
	case "/api/v1/subscriptions/{id}/render":
		return []string{"format"}
	case "/sub/v1/{token}/qr":
		return []string{"format", "size"}
	case "/api/v1/instances/{id}/config/validate":
		return []string{"against"}
	case "/api/v1/usage":
		return []string{"user_id", "instance_id", "from", "to", "granularity", "limit", "cursor"}
	case "/api/v1/usage/export":
		return []string{"user_id", "instance_id", "from", "to", "granularity", "format"}
	case "/api/v1/accounting/gaps":
		return []string{"status", "user_id", "instance_id", "limit"}
	case "/api/v1/instances/{id}/sessions":
		return []string{"user_id"}
	}
	return nil
}

func itoaStatus(status int) string {
	return strings.TrimSpace(json.Number(jsonInt(status)).String())
}

func jsonInt(v int) string {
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
