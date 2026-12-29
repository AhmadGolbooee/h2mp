package api

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"

	"h2mp.local/h2mp/internal/domain"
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

	// M9 platform preferences, dashboard, search and system tools.
	h.register(route{Method: http.MethodGet, Path: "/api/v1/preferences/dashboard", Handler: h.handleGetDashboardPreference, Auth: authAny,
		Documented: true, OperationID: "getDashboardPreference", Summary: "Get administrator dashboard layout preference", Tags: []string{"preferences"}})
	h.register(route{Method: http.MethodPut, Path: "/api/v1/preferences/dashboard", Handler: h.handleUpdateDashboardPreference, Auth: authAny,
		JSONBody: true, Documented: true, OperationID: "updateDashboardPreference", Summary: "Update dashboard widgets/layout/refresh preference", Tags: []string{"preferences"}, RequestBody: "DashboardPreferenceRequest"})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/saved-views", Handler: h.handleListSavedViews, Auth: authAny,
		Documented: true, OperationID: "listSavedViews", Summary: "List saved table views", Tags: []string{"preferences"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/saved-views", Handler: h.handleCreateSavedView, Auth: authAny,
		JSONBody: true, Documented: true, OperationID: "createSavedView", Summary: "Create saved table view", Tags: []string{"preferences"}, RequestBody: "SavedViewRequest", SuccessStatus: http.StatusCreated})
	h.register(route{Method: http.MethodPatch, Path: "/api/v1/saved-views/{id}", Handler: h.handleUpdateSavedView, Auth: authAny,
		JSONBody: true, Documented: true, OperationID: "updateSavedView", Summary: "Update saved table view", Tags: []string{"preferences"}, RequestBody: "SavedViewRequest"})
	h.register(route{Method: http.MethodDelete, Path: "/api/v1/saved-views/{id}", Handler: h.handleDeleteSavedView, Auth: authAny,
		Documented: true, OperationID: "deleteSavedView", Summary: "Delete saved table view", Tags: []string{"preferences"}, SuccessStatus: http.StatusNoContent})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/dashboard", Handler: h.handleDashboard, Auth: authAny,
		Documented: true, OperationID: "getDashboard", Summary: "Aggregated dashboard widgets from real backend data", Tags: []string{"dashboard"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/search", Handler: h.handleGlobalSearch, Auth: authAny,
		Documented: true, OperationID: "globalSearch", Summary: "Permission-aware global search", Tags: []string{"search"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/system/logs", Handler: h.handleSystemLogs, Auth: authAny, Permission: "diagnostics:read",
		Documented: true, OperationID: "listSystemLogs", Summary: "Bounded redacted in-memory log viewer", Tags: []string{"system"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/system/settings", Handler: h.handleGetSystemSettings, Auth: authAny,
		Documented: true, OperationID: "getSystemSettings", Summary: "Get validated M9 system settings", Tags: []string{"system"}})
	h.register(route{Method: http.MethodPatch, Path: "/api/v1/system/settings", Handler: h.handleUpdateSystemSettings, Auth: authAny, Permission: "settings:write",
		JSONBody: true, Documented: true, OperationID: "updateSystemSettings", Summary: "Update validated M9 system settings", Tags: []string{"system"}, RequestBody: "SystemSettingsRequest"})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/system/security", Handler: h.handleSecurityDashboard, Auth: authAny, Permission: "audit:read",
		Documented: true, OperationID: "getSecurityDashboard", Summary: "Security dashboard summary", Tags: []string{"security"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/config-templates", Handler: h.handleListConfigTemplates, Auth: authAny, Permission: "instance:read",
		Documented: true, OperationID: "listConfigTemplates", Summary: "Approved built-in core configuration templates", Tags: []string{"instances"}})

	// M9 user organization and advanced user management.
	h.register(route{Method: http.MethodGet, Path: "/api/v1/user-groups", Handler: h.handleListUserGroups, Auth: authAny, Permission: "user:read",
		Documented: true, OperationID: "listUserGroups", Summary: "List organizational user groups", Tags: []string{"users"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/user-groups", Handler: h.handleCreateUserGroup, Auth: authAny, Permission: "user:write",
		JSONBody: true, Documented: true, OperationID: "createUserGroup", Summary: "Create organizational user group", Tags: []string{"users"}, RequestBody: "UserGroupRequest", SuccessStatus: http.StatusCreated})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/user-groups/{id}", Handler: h.handleGetUserGroup, Auth: authAny, Permission: "user:read",
		Documented: true, OperationID: "getUserGroup", Summary: "Get user group and members", Tags: []string{"users"}})
	h.register(route{Method: http.MethodPatch, Path: "/api/v1/user-groups/{id}", Handler: h.handleUpdateUserGroup, Auth: authAny, Permission: "user:write",
		JSONBody: true, Documented: true, OperationID: "updateUserGroup", Summary: "Update user group", Tags: []string{"users"}, RequestBody: "UserGroupRequest"})
	h.register(route{Method: http.MethodDelete, Path: "/api/v1/user-groups/{id}", Handler: h.handleDeleteUserGroup, Auth: authAny, Permission: "user:write",
		Documented: true, OperationID: "deleteUserGroup", Summary: "Delete user group", Tags: []string{"users"}, SuccessStatus: http.StatusNoContent})
	h.register(route{Method: http.MethodPut, Path: "/api/v1/user-groups/{id}/members", Handler: h.handleReplaceGroupMembers, Auth: authAny, Permission: "user:write",
		JSONBody: true, Documented: true, OperationID: "replaceUserGroupMembers", Summary: "Replace group membership", Tags: []string{"users"}, RequestBody: "GroupMembersRequest"})

	// Session-only endpoints.
	h.register(route{Method: http.MethodPost, Path: "/api/v1/auth/logout", Handler: h.handleLogout, Auth: authSession,
		AllowMustChange: true, Documented: true, OperationID: "logout", Summary: "Revoke current session", Tags: []string{"auth"}, SuccessStatus: http.StatusNoContent})
	h.register(route{Method: http.MethodPatch, Path: "/api/v1/auth/me", Handler: h.handleUpdateMe, Auth: authSession,
		JSONBody: true, AllowMustChange: true, Documented: true, OperationID: "updateMe", Summary: "Update own profile", Tags: []string{"auth"}, RequestBody: "UpdateMeRequest"})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/auth/password/change", Handler: h.handleChangePassword, Auth: authSession,
		JSONBody: true, AllowMustChange: true, Documented: true, OperationID: "changePassword", Summary: "Change password and rotate session", Tags: []string{"auth"}, RequestBody: "ChangePasswordRequest"})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/auth/step-up", Handler: h.handleStepUp, Auth: authSession,
		JSONBody: true, RateLimit: "stepup", Documented: true, OperationID: "stepUp", Summary: "Re-authenticate the current session for sensitive actions", Tags: []string{"auth"}, RequestBody: "StepUpRequest"})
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

	// M8 local server view plus M12 centralized node management.
	h.register(route{Method: http.MethodGet, Path: "/api/v1/servers", Handler: h.handleListServers, Auth: authAny, Permission: "server:read",
		Documented: true, OperationID: "listServers", Summary: "List local and remote servers", Tags: []string{"servers"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/servers", Handler: h.handleCreateRemoteServer, Auth: authAny, Permission: "server:write",
		JSONBody: true, Documented: true, OperationID: "createServer", Summary: "Create a remote server record", Tags: []string{"servers"}, RequestBody: "CreateRemoteServerRequest", SuccessStatus: http.StatusCreated})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/servers/{id}", Handler: h.handleGetServer, Auth: authAny, Permission: "server:read",
		Documented: true, OperationID: "getServer", Summary: "Get server details", Tags: []string{"servers"}})
	h.register(route{Method: http.MethodDelete, Path: "/api/v1/servers/{id}", Handler: h.handleDecommissionServer, Auth: authAny, Permission: "server:delete",
		JSONBody: true, Documented: true, OperationID: "decommissionServer", Summary: "Decommission a remote server and revoke credentials", Tags: []string{"servers"}, RequestBody: "RevokeServerRequest"})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/servers/{id}/live", Handler: h.handleGetServerLive, Auth: authAny, Permission: "server:read",
		Documented: true, OperationID: "getServerLive", Summary: "Get live connected users and per-user/total traffic rates for a node", Tags: []string{"servers"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/servers/{id}/health", Handler: h.handleGetServerHealth, Auth: authAny, Permission: "server:read",
		Documented: true, OperationID: "getServerHealth", Summary: "Get server/agent health summary", Tags: []string{"servers"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/servers/{id}/agent", Handler: h.handleGetServerAgent, Auth: authAny, Permission: "server:read",
		Documented: true, OperationID: "getServerAgent", Summary: "Get Agent metadata/capabilities", Tags: []string{"servers"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/servers/{id}/enrollment-tokens", Handler: h.handleCreateEnrollmentToken, Auth: authAny, Permission: "enrollment:create",
		JSONBody: true, Documented: true, OperationID: "createServerEnrollmentToken", Summary: "Create one-time remote Agent enrollment token", Tags: []string{"servers"}, RequestBody: "EnrollmentTokenRequest", SuccessStatus: http.StatusCreated})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/servers/{id}/agent/revoke", Handler: h.handleRevokeServerAgent, Auth: authAny, Permission: "server:write",
		JSONBody: true, Documented: true, OperationID: "revokeServerAgent", Summary: "Revoke remote server Agent credentials", Tags: []string{"servers"}, RequestBody: "RevokeServerRequest"})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/servers/{id}/operations", Handler: h.handleListServerOperations, Auth: authAny, Permission: "server:read",
		Documented: true, OperationID: "listServerOperations", Summary: "List operations for a server", Tags: []string{"servers"}})
	// M12 closure: node-scoped backup/restore and coordinated signed Agent updates.
	h.register(route{Method: http.MethodPost, Path: "/api/v1/servers/{id}/backups", Handler: h.handleCreateNodeBackup, Auth: authAny, Permission: "backup:create",
		Documented: true, OperationID: "createNodeBackup", Summary: "Queue an encrypted node backup via the server's Agent", Tags: []string{"servers", "backups"}, SuccessStatus: http.StatusAccepted})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/servers/{id}/backups", Handler: h.handleListNodeBackups, Auth: authAny, Permission: "backup:read",
		Documented: true, OperationID: "listNodeBackups", Summary: "List node-scoped backups for a server", Tags: []string{"servers", "backups"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/backups/{id}/restore-remote", Handler: h.handleRestoreNodeBackup, Auth: authAny, Permission: "backup:restore",
		JSONBody: true, StepUp: true, Documented: true, OperationID: "restoreNodeBackup", Summary: "Queue a verified node restore via the owning Agent", Tags: []string{"servers", "backups"}, RequestBody: "RemoteRestoreRequest", SuccessStatus: http.StatusAccepted})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/updates/bundles", Handler: h.handleUploadUpdateBundle, Auth: authAny, Permission: "update:apply",
		JSONBody: true, StepUp: true, Documented: true, OperationID: "uploadUpdateBundle", Summary: "Verify and store a signed Agent-only update bundle", Tags: []string{"updates"}, RequestBody: "UploadUpdateBundleRequest", SuccessStatus: http.StatusCreated, MaxBodyBytes: 96 << 20})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/updates/bundles", Handler: h.handleListUpdateBundles, Auth: authAny, Permission: "update:read",
		Documented: true, OperationID: "listUpdateBundles", Summary: "List verified signed Agent update bundles", Tags: []string{"updates"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/updates/plans", Handler: h.handleCreateUpdatePlan, Auth: authAny, Permission: "update:apply",
		JSONBody: true, StepUp: true, Documented: true, OperationID: "createUpdatePlan", Summary: "Create a canary/percentage/rest Agent update wave plan", Tags: []string{"updates"}, RequestBody: "UpdatePlanRequest", SuccessStatus: http.StatusCreated})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/updates/plans", Handler: h.handleListUpdatePlans, Auth: authAny, Permission: "update:read",
		Documented: true, OperationID: "listUpdatePlans", Summary: "List coordinated update plans", Tags: []string{"updates"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/updates/plans/{id}", Handler: h.handleGetUpdatePlan, Auth: authAny, Permission: "update:read",
		Documented: true, OperationID: "getUpdatePlan", Summary: "Get coordinated update plan and wave results", Tags: []string{"updates"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/updates/plans/{id}/abort", Handler: h.handleAbortUpdatePlan, Auth: authAny, Permission: "update:apply",
		JSONBody: true, StepUp: true, Documented: true, OperationID: "abortUpdatePlan", Summary: "Abort an update plan and halt later waves", Tags: []string{"updates"}, RequestBody: "AbortUpdatePlanRequest"})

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
	h.register(route{Method: http.MethodGet, Path: "/api/v1/instances/{id}/diagnostics", Handler: h.handleInstanceDiagnostics, Auth: authAny, Permission: "instance:read",
		Documented: true, OperationID: "getInstanceDiagnostics", Summary: "Get actionable instance connectivity and configuration diagnostics", Tags: []string{"instances"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/instances/{id}/live", Handler: h.handleGetInstanceLive, Auth: authAny, Permission: "instance:read",
		Documented: true, OperationID: "getInstanceLive", Summary: "Get authoritative live connected users, sessions, rates and traffic history for one Interface", Tags: []string{"instances", "monitoring"}})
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
	h.register(route{Method: http.MethodGet, Path: "/api/v1/users/export", Handler: h.handleExportUsers, Auth: authAny, Permission: "user:read",
		Documented: true, OperationID: "exportUsers", Summary: "Export users (CSV/JSON, secrets excluded)", Tags: []string{"users"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/users/bulk/preview", Handler: h.handleBulkUsersPreview, Auth: authAny,
		JSONBody: true, Documented: true, OperationID: "previewBulkUsers", Summary: "Preview safe bulk user action", Tags: []string{"users"}, RequestBody: "BulkUsersRequest"})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/users/bulk/execute", Handler: h.handleBulkUsersExecute, Auth: authAny,
		JSONBody: true, Documented: true, OperationID: "executeBulkUsers", Summary: "Execute safe bulk user action with per-item results", Tags: []string{"users"}, RequestBody: "BulkUsersRequest"})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/users/import/preview", Handler: h.handleImportUsers(true), Auth: authAny, Permission: "user:write",
		JSONBody: true, Documented: true, OperationID: "previewImportUsers", Summary: "Dry-run user import", Tags: []string{"users"}, RequestBody: "ImportUsersRequest"})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/users/import/execute", Handler: h.handleImportUsers(false), Auth: authAny, Permission: "user:write",
		JSONBody: true, Documented: true, OperationID: "executeImportUsers", Summary: "Execute user import with one-time credentials", Tags: []string{"users"}, RequestBody: "ImportUsersRequest"})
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
	h.register(route{Method: http.MethodGet, Path: "/api/v1/users/{id}/detail", Handler: h.handleGetUserDetail, Auth: authAny, Permission: "user:read",
		Documented: true, OperationID: "getUserDetail", Summary: "Aggregated user detail view", Tags: []string{"users"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/users/{id}/timeline", Handler: h.handleGetUserTimeline, Auth: authAny, Permission: "user:read",
		Documented: true, OperationID: "getUserTimeline", Summary: "User audit and notes timeline", Tags: []string{"users"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/users/{id}/notes", Handler: h.handleListUserNotes, Auth: authAny, Permission: "user:read",
		Documented: true, OperationID: "listUserNotes", Summary: "List internal admin notes for a user", Tags: []string{"users"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/users/{id}/notes", Handler: h.handleCreateUserNote, Auth: authAny, Permission: "user:write",
		JSONBody: true, Documented: true, OperationID: "createUserNote", Summary: "Create internal admin note", Tags: []string{"users"}, RequestBody: "UserNoteRequest", SuccessStatus: http.StatusCreated})
	h.register(route{Method: http.MethodPatch, Path: "/api/v1/users/{id}/notes/{note_id}", Handler: h.handleUpdateUserNote, Auth: authAny, Permission: "user:write",
		JSONBody: true, Documented: true, OperationID: "updateUserNote", Summary: "Update internal admin note", Tags: []string{"users"}, RequestBody: "UserNoteRequest"})
	h.register(route{Method: http.MethodDelete, Path: "/api/v1/users/{id}/notes/{note_id}", Handler: h.handleDeleteUserNote, Auth: authAny, Permission: "user:write",
		Documented: true, OperationID: "deleteUserNote", Summary: "Delete internal admin note", Tags: []string{"users"}, SuccessStatus: http.StatusNoContent})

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
	h.register(route{Method: http.MethodGet, Path: "/api/v1/subscriptions/analytics", Handler: h.handleSubscriptionAnalytics, Auth: authAny, Permission: "subscription:read",
		Documented: true, OperationID: "getSubscriptionAnalytics", Summary: "Subscription delivery/expiry/rotation analytics", Tags: []string{"subscriptions"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/subscriptions/forecast", Handler: h.handleSubscriptionForecast, Auth: authAny, Permission: "subscription:read",
		Documented: true, OperationID: "getSubscriptionForecast", Summary: "Subscription expiration and usage forecast", Tags: []string{"subscriptions"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/subscriptions/bulk/preview", Handler: h.handleBulkSubscriptionsPreview, Auth: authAny,
		JSONBody: true, Documented: true, OperationID: "previewBulkSubscriptions", Summary: "Preview bulk subscription action", Tags: []string{"subscriptions"}, RequestBody: "BulkSubscriptionsRequest"})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/subscriptions/bulk/execute", Handler: h.handleBulkSubscriptionsExecute, Auth: authAny,
		JSONBody: true, Documented: true, OperationID: "executeBulkSubscriptions", Summary: "Execute bulk subscription action with per-item results", Tags: []string{"subscriptions"}, RequestBody: "BulkSubscriptionsRequest"})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/subscription-plans", Handler: h.handleListSubscriptionPlans, Auth: authAny, Permission: "subscription:read",
		Documented: true, OperationID: "listSubscriptionPlans", Summary: "List subscription configuration plans", Tags: []string{"subscriptions"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/subscription-plans", Handler: h.handleCreateSubscriptionPlan, Auth: authAny, Permission: "subscription:write",
		JSONBody: true, Documented: true, OperationID: "createSubscriptionPlan", Summary: "Create subscription configuration plan", Tags: []string{"subscriptions"}, RequestBody: "SubscriptionPlanRequest", SuccessStatus: http.StatusCreated})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/subscription-plans/{id}", Handler: h.handleGetSubscriptionPlan, Auth: authAny, Permission: "subscription:read",
		Documented: true, OperationID: "getSubscriptionPlan", Summary: "Get subscription plan", Tags: []string{"subscriptions"}})
	h.register(route{Method: http.MethodPatch, Path: "/api/v1/subscription-plans/{id}", Handler: h.handleUpdateSubscriptionPlan, Auth: authAny, Permission: "subscription:write",
		JSONBody: true, Documented: true, OperationID: "updateSubscriptionPlan", Summary: "Update subscription plan", Tags: []string{"subscriptions"}, RequestBody: "SubscriptionPlanRequest"})
	h.register(route{Method: http.MethodDelete, Path: "/api/v1/subscription-plans/{id}", Handler: h.handleDeleteSubscriptionPlan, Auth: authAny, Permission: "subscription:write",
		Documented: true, OperationID: "deleteSubscriptionPlan", Summary: "Delete subscription plan", Tags: []string{"subscriptions"}, SuccessStatus: http.StatusNoContent})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/subscription-plans/{id}/duplicate", Handler: h.handleDuplicateSubscriptionPlan, Auth: authAny, Permission: "subscription:write",
		JSONBody: true, Documented: true, OperationID: "duplicateSubscriptionPlan", Summary: "Duplicate subscription plan", Tags: []string{"subscriptions"}, RequestBody: "DuplicatePlanRequest", SuccessStatus: http.StatusCreated})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/subscription-plans/{id}/validate", Handler: h.handleValidateSubscriptionPlan, Auth: authAny, Permission: "subscription:read",
		Documented: true, OperationID: "validateSubscriptionPlan", Summary: "Validate subscription plan", Tags: []string{"subscriptions"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/subscription-plans/{id}/apply", Handler: h.handleApplySubscriptionPlan, Auth: authAny, Permission: "subscription:write",
		JSONBody: true, Documented: true, OperationID: "applySubscriptionPlan", Summary: "Apply plan template to a user", Tags: []string{"subscriptions"}, RequestBody: "ApplyPlanRequest"})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/subscriptions/{id}", Handler: h.handleGetSubscription, Auth: authAny, Permission: "subscription:read",
		Documented: true, OperationID: "getSubscription", Summary: "Get subscription metadata", Tags: []string{"subscriptions"}})
	h.register(route{Method: http.MethodPatch, Path: "/api/v1/subscriptions/{id}", Handler: h.handleUpdateSubscription, Auth: authAny, Permission: "subscription:write",
		JSONBody: true, Idempotent: true, CacheResponse: true, Documented: true, OperationID: "updateSubscription", Summary: "Update subscription formats/expiry", Tags: []string{"subscriptions"}, RequestBody: "UpdateSubscriptionRequest"})
	h.register(route{Method: http.MethodDelete, Path: "/api/v1/subscriptions/{id}", Handler: h.handleRevokeSubscription, Auth: authAny, Permission: "subscription:write",
		Idempotent: true, CacheResponse: true, Documented: true, OperationID: "revokeSubscription", Summary: "Revoke subscription token", Tags: []string{"subscriptions"}, SuccessStatus: http.StatusNoContent})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/subscriptions/{id}/delete", Handler: h.handleDeleteSubscription, Auth: authAny, Permission: "subscription:write",
		JSONBody: true, Idempotent: true, CacheResponse: true, Documented: true, OperationID: "deleteSubscription", Summary: "Hard-delete subscription preserving user and sibling subscriptions", Tags: []string{"subscriptions"}, RequestBody: "DeleteSubscriptionRequest", SuccessStatus: http.StatusOK})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/subscriptions/{id}/rotate", Handler: h.handleRotateSubscription, Auth: authAny, Permission: "subscription:write",
		Idempotent: true, CacheResponse: false, Documented: true, OperationID: "rotateSubscription", Summary: "Rotate subscription token (old link invalid)", Tags: []string{"subscriptions"}, RequestBody: "RotateSubscriptionRequest", SuccessStatus: http.StatusCreated})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/subscriptions/{id}/usage", Handler: h.handleGetSubscriptionUsage, Auth: authAny, Permission: "subscription:read",
		Documented: true, OperationID: "getSubscriptionUsage", Summary: "Get subscription userinfo usage and quota state", Tags: []string{"subscriptions"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/subscriptions/{id}/connections", Handler: h.handleSubscriptionConnections, Auth: authAny, Permission: "subscription:read",
		Documented: true, OperationID: "getSubscriptionConnections", Summary: "Get non-secret concurrent connection reservations for a subscription", Tags: []string{"subscriptions", "sessions"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/subscriptions/{id}/diagnostics", Handler: h.handleSubscriptionDiagnostics, Auth: authAny, Permission: "subscription:read",
		Documented: true, OperationID: "getSubscriptionDiagnostics", Summary: "Get non-secret Cartesian variant and format diagnostics for a subscription", Tags: []string{"subscriptions"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/subscriptions/{id}/render", Handler: h.handleRenderSubscription, Auth: authAny, Permission: "subscription:read",
		Documented: true, OperationID: "renderSubscription", Summary: "Render subscription client configuration", Tags: []string{"subscriptions"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/subscriptions/{id}/render/qr", Handler: h.handleRenderSubscriptionQR, Auth: authAny, Permission: "subscription:read",
		Documented: true, OperationID: "renderSubscriptionQR", Summary: "Render subscription URI QR PNG (authenticated preview)", Tags: []string{"subscriptions"}})
	h.register(route{Method: http.MethodGet, Path: "/sub/v1/{token}/usage", Handler: h.handlePublicSubscriptionUsage, Auth: authPublic,
		RateLimit: "public_subscription", Documented: true, OperationID: "getPublicSubscriptionUsage", Summary: "Public subscription usage/quota metadata and Subscription-Userinfo header", Tags: []string{"subscriptions"}})
	h.register(route{Method: http.MethodGet, Path: "/sub/v1/{token}/qr", Handler: h.handlePublicSubscriptionQR, Auth: authPublic,
		RateLimit: "public_subscription", Documented: true, OperationID: "getPublicSubscriptionQR", Summary: "Public subscription URI QR", Tags: []string{"subscriptions"}})
	h.register(route{Method: http.MethodGet, Path: "/sub/v1/{token}/{format}", Handler: h.handlePublicSubscriptionFormat, Auth: authPublic,
		RateLimit: "public_subscription", Documented: true, OperationID: "getPublicSubscriptionFormat", Summary: "Public subscription configuration by format", Tags: []string{"subscriptions"}})
	h.register(route{Method: http.MethodGet, Path: "/sub/v1/{token}", Handler: h.handlePublicSubscriptionDefault, Auth: authPublic,
		RateLimit: "public_subscription", Documented: true, OperationID: "getPublicSubscription", Summary: "Public subscription configuration", Tags: []string{"subscriptions"}})

	// M9 analytics, reconciliation, monitoring, alerts, automation, backups and tools.
	h.register(route{Method: http.MethodGet, Path: "/api/v1/analytics/traffic", Handler: h.handleTrafficAnalytics, Auth: authAny, Permission: "usage:read",
		Documented: true, OperationID: "getTrafficAnalytics", Summary: "Traffic analytics, rates, rankings, heatmap, forecast and explainable anomalies", Tags: []string{"analytics"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/analytics/quota-forecast", Handler: h.handleQuotaForecast, Auth: authAny, Permission: "user:read",
		Documented: true, OperationID: "getQuotaForecast", Summary: "Deterministic quota usage forecast for a user", Tags: []string{"analytics"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/accounting/reconciliation", Handler: h.handleReconciliationSummary, Auth: authAny, Permission: "usage:read",
		Documented: true, OperationID: "getReconciliationSummary", Summary: "Accounting gaps, offline conflicts and checkpoints summary", Tags: []string{"accounting"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/monitoring/snapshot", Handler: h.handleMonitoringSnapshot, Auth: authAny, Permission: "monitoring:read",
		Documented: true, OperationID: "getMonitoringSnapshot", Summary: "Latest local host metrics snapshot", Tags: []string{"monitoring"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/monitoring/live", Handler: h.handleMonitoringLive, Auth: authAny, Permission: "monitoring:read",
		Documented: true, OperationID: "getMonitoringLive", Summary: "Get global deduplicated live users/sessions/rates and per-Interface live totals/history", Tags: []string{"monitoring"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/monitoring/collect", Handler: h.handleMonitoringCollect, Auth: authAny, Permission: "monitoring:read",
		Documented: true, OperationID: "collectMonitoringNow", Summary: "Collect one bounded local metrics sample", Tags: []string{"monitoring"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/metrics/query", Handler: h.handleMetricsQuery, Auth: authAny, Permission: "monitoring:read",
		Documented: true, OperationID: "queryMetrics", Summary: "Query bounded historical metric series", Tags: []string{"monitoring"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/metrics/names", Handler: h.handleMetricNames, Auth: authAny, Permission: "monitoring:read",
		Documented: true, OperationID: "listMetricNames", Summary: "List stored metric names", Tags: []string{"monitoring"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/alert-rules", Handler: h.handleListAlertRules, Auth: authAny, Permission: "monitoring:read",
		Documented: true, OperationID: "listAlertRules", Summary: "List alert rules", Tags: []string{"alerts"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/alert-rules", Handler: h.handleCreateAlertRule, Auth: authAny, Permission: "alert:write",
		JSONBody: true, Documented: true, OperationID: "createAlertRule", Summary: "Create alert rule", Tags: []string{"alerts"}, RequestBody: "AlertRuleRequest", SuccessStatus: http.StatusCreated})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/alert-rules/{id}", Handler: h.handleGetAlertRule, Auth: authAny, Permission: "monitoring:read",
		Documented: true, OperationID: "getAlertRule", Summary: "Get alert rule", Tags: []string{"alerts"}})
	h.register(route{Method: http.MethodPatch, Path: "/api/v1/alert-rules/{id}", Handler: h.handleUpdateAlertRule, Auth: authAny, Permission: "alert:write",
		JSONBody: true, Documented: true, OperationID: "updateAlertRule", Summary: "Update alert rule", Tags: []string{"alerts"}, RequestBody: "AlertRuleRequest"})
	h.register(route{Method: http.MethodDelete, Path: "/api/v1/alert-rules/{id}", Handler: h.handleDeleteAlertRule, Auth: authAny, Permission: "alert:write",
		Documented: true, OperationID: "deleteAlertRule", Summary: "Delete alert rule", Tags: []string{"alerts"}, SuccessStatus: http.StatusNoContent})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/alerts", Handler: h.handleListAlerts, Auth: authAny, Permission: "monitoring:read",
		Documented: true, OperationID: "listAlerts", Summary: "List alert/notification center entries", Tags: []string{"alerts"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/alerts/unread-count", Handler: h.handleAlertUnreadCount, Auth: authAny, Permission: "monitoring:read",
		Documented: true, OperationID: "getAlertUnreadCount", Summary: "Unread in-app alert count", Tags: []string{"alerts"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/alerts/evaluate", Handler: h.handleEvaluateAlerts, Auth: authAny, Permission: "alert:write",
		Documented: true, OperationID: "evaluateAlerts", Summary: "Manually evaluate enabled alert rules", Tags: []string{"alerts"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/alerts/{id}", Handler: h.handleGetAlert, Auth: authAny, Permission: "monitoring:read",
		Documented: true, OperationID: "getAlert", Summary: "Get alert detail", Tags: []string{"alerts"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/alerts/{id}/read", Handler: h.handleMarkAlertRead, Auth: authAny, Permission: "monitoring:read",
		Documented: true, OperationID: "markAlertRead", Summary: "Mark alert read for current administrator", Tags: []string{"alerts"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/alerts/{id}/dismiss", Handler: h.handleDismissAlert, Auth: authAny, Permission: "monitoring:read",
		Documented: true, OperationID: "dismissAlert", Summary: "Dismiss alert from current administrator notification center", Tags: []string{"alerts"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/alerts/{id}/ack", Handler: h.handleAcknowledgeAlert, Auth: authAny, Permission: "alert:write",
		Documented: true, OperationID: "acknowledgeAlert", Summary: "Acknowledge alert", Tags: []string{"alerts"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/alerts/{id}/silence", Handler: h.handleSilenceAlert, Auth: authAny, Permission: "alert:write",
		JSONBody: true, Documented: true, OperationID: "silenceAlert", Summary: "Silence alert until timestamp", Tags: []string{"alerts"}, RequestBody: "SilenceAlertRequest"})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/alerts/{id}/resolve", Handler: h.handleResolveAlert, Auth: authAny, Permission: "alert:write",
		Documented: true, OperationID: "resolveAlert", Summary: "Resolve alert", Tags: []string{"alerts"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/notification-channels", Handler: h.handleListNotificationChannels, Auth: authAny, Permission: "monitoring:read",
		Documented: true, OperationID: "listNotificationChannels", Summary: "List external alert notification channels", Tags: []string{"alerts"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/notification-channels", Handler: h.handleCreateNotificationChannel, Auth: authAny, Permission: "alert:write",
		JSONBody: true, Documented: true, OperationID: "createNotificationChannel", Summary: "Create encrypted webhook alert notification channel", Tags: []string{"alerts"}, RequestBody: "NotificationChannelRequest", SuccessStatus: http.StatusCreated})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/notification-channels/{id}", Handler: h.handleGetNotificationChannel, Auth: authAny, Permission: "monitoring:read",
		Documented: true, OperationID: "getNotificationChannel", Summary: "Get external alert notification channel", Tags: []string{"alerts"}})
	h.register(route{Method: http.MethodPatch, Path: "/api/v1/notification-channels/{id}", Handler: h.handleUpdateNotificationChannel, Auth: authAny, Permission: "alert:write",
		JSONBody: true, Documented: true, OperationID: "updateNotificationChannel", Summary: "Update external alert notification channel", Tags: []string{"alerts"}, RequestBody: "NotificationChannelRequest"})
	h.register(route{Method: http.MethodDelete, Path: "/api/v1/notification-channels/{id}", Handler: h.handleDeleteNotificationChannel, Auth: authAny, Permission: "alert:write",
		Documented: true, OperationID: "deleteNotificationChannel", Summary: "Delete external alert notification channel", Tags: []string{"alerts"}, SuccessStatus: http.StatusNoContent})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/notification-channels/{id}/test", Handler: h.handleTestNotificationChannel, Auth: authAny, Permission: "alert:write",
		Documented: true, OperationID: "testNotificationChannel", Summary: "Send a redacted test notification", Tags: []string{"alerts"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/notification-channels/{id}/deliveries", Handler: h.handleListNotificationDeliveries, Auth: authAny, Permission: "monitoring:read",
		Documented: true, OperationID: "listNotificationDeliveries", Summary: "List redacted notification delivery history", Tags: []string{"alerts"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/operation-templates", Handler: h.handleListOperationTemplates, Auth: authAny, Permission: "operations:read",
		Documented: true, OperationID: "listOperationTemplates", Summary: "List typed operation templates", Tags: []string{"operations"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/operation-templates", Handler: h.handleCreateOperationTemplate, Auth: authAny, Permission: "operations:write",
		JSONBody: true, Documented: true, OperationID: "createOperationTemplate", Summary: "Create typed operation template", Tags: []string{"operations"}, RequestBody: "OperationTemplateRequest", SuccessStatus: http.StatusCreated})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/operation-templates/{id}", Handler: h.handleGetOperationTemplate, Auth: authAny, Permission: "operations:read",
		Documented: true, OperationID: "getOperationTemplate", Summary: "Get operation template", Tags: []string{"operations"}})
	h.register(route{Method: http.MethodPatch, Path: "/api/v1/operation-templates/{id}", Handler: h.handleUpdateOperationTemplate, Auth: authAny, Permission: "operations:write",
		JSONBody: true, Documented: true, OperationID: "updateOperationTemplate", Summary: "Update operation template", Tags: []string{"operations"}, RequestBody: "OperationTemplateRequest"})
	h.register(route{Method: http.MethodDelete, Path: "/api/v1/operation-templates/{id}", Handler: h.handleDeleteOperationTemplate, Auth: authAny, Permission: "operations:write",
		Documented: true, OperationID: "deleteOperationTemplate", Summary: "Delete operation template", Tags: []string{"operations"}, SuccessStatus: http.StatusNoContent})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/scheduled-jobs", Handler: h.handleListScheduledJobs, Auth: authAny, Permission: "job:read",
		Documented: true, OperationID: "listScheduledJobs", Summary: "List scheduled maintenance jobs", Tags: []string{"jobs"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/scheduled-jobs", Handler: h.handleCreateScheduledJob, Auth: authAny, Permission: "job:write",
		JSONBody: true, Documented: true, OperationID: "createScheduledJob", Summary: "Create scheduled job", Tags: []string{"jobs"}, RequestBody: "ScheduledJobRequest", SuccessStatus: http.StatusCreated})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/scheduled-jobs/{id}", Handler: h.handleGetScheduledJob, Auth: authAny, Permission: "job:read",
		Documented: true, OperationID: "getScheduledJob", Summary: "Get scheduled job", Tags: []string{"jobs"}})
	h.register(route{Method: http.MethodPatch, Path: "/api/v1/scheduled-jobs/{id}", Handler: h.handleUpdateScheduledJob, Auth: authAny, Permission: "job:write",
		JSONBody: true, Documented: true, OperationID: "updateScheduledJob", Summary: "Update scheduled job", Tags: []string{"jobs"}, RequestBody: "ScheduledJobRequest"})
	h.register(route{Method: http.MethodDelete, Path: "/api/v1/scheduled-jobs/{id}", Handler: h.handleDeleteScheduledJob, Auth: authAny, Permission: "job:write",
		Documented: true, OperationID: "deleteScheduledJob", Summary: "Delete scheduled job", Tags: []string{"jobs"}, SuccessStatus: http.StatusNoContent})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/scheduled-jobs/{id}/run", Handler: h.handleRunScheduledJob, Auth: authAny, Permission: "job:write",
		Documented: true, OperationID: "runScheduledJob", Summary: "Run scheduled job now (or dry-run next occurrence)", Tags: []string{"jobs"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/backups", Handler: h.handleListBackups, Auth: authAny, Permission: "backup:read",
		Documented: true, OperationID: "listBackups", Summary: "List control-plane backups", Tags: []string{"backups"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/backups", Handler: h.handleCreateBackup, Auth: authAny, Permission: "backup:create",
		JSONBody: true, Documented: true, OperationID: "createBackup", Summary: "Create encrypted control-plane backup", Tags: []string{"backups"}, RequestBody: "CreateBackupRequest", SuccessStatus: http.StatusCreated})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/backups/{id}", Handler: h.handleGetBackup, Auth: authAny, Permission: "backup:read",
		Documented: true, OperationID: "getBackup", Summary: "Get backup metadata", Tags: []string{"backups"}})
	h.register(route{Method: http.MethodDelete, Path: "/api/v1/backups/{id}", Handler: h.handleDeleteBackup, Auth: authAny, Permission: "backup:delete",
		Documented: true, OperationID: "deleteBackup", Summary: "Delete backup archive and mark metadata deleted", Tags: []string{"backups"}, SuccessStatus: http.StatusNoContent})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/backups/{id}/verify", Handler: h.handleVerifyBackup, Auth: authAny, Permission: "backup:read",
		JSONBody: true, Documented: true, OperationID: "verifyBackup", Summary: "Verify backup archive checksum/key/SQLite integrity", Tags: []string{"backups"}, RequestBody: "BackupVerifyRequest"})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/backups/{id}/restore/preview", Handler: h.handlePreviewRestore, Auth: authAny, Permission: "backup:restore",
		JSONBody: true, Documented: true, OperationID: "previewRestoreBackup", Summary: "Preview restore impact and compatibility", Tags: []string{"backups"}, RequestBody: "RestorePreviewRequest"})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/backups/{id}/restore", Handler: h.handleRestoreBackup, Auth: authAny, Permission: "backup:restore",
		JSONBody: true, StepUp: true, Documented: true, OperationID: "restoreBackup", Summary: "Restore backup into isolated workspace with verification", Tags: []string{"backups"}, RequestBody: "RestoreBackupRequest"})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/restore-operations", Handler: h.handleListRestoreOperations, Auth: authAny, Permission: "backup:read",
		Documented: true, OperationID: "listRestoreOperations", Summary: "List restore operation history", Tags: []string{"backups"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/restore-operations/{id}", Handler: h.handleGetRestoreOperation, Auth: authAny, Permission: "backup:read",
		Documented: true, OperationID: "getRestoreOperation", Summary: "Get restore operation detail", Tags: []string{"backups"}})

	// Operations (M4 typed operations history and safe cancel/retry).
	h.register(route{Method: http.MethodGet, Path: "/api/v1/operations", Handler: h.handleListOperations, Auth: authAny, Permission: "operations:read",
		Documented: true, OperationID: "listOperations", Summary: "List recent operations", Tags: []string{"operations"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/operations/bulk/preview", Handler: h.handleBulkInstancesPreview, Auth: authAny,
		JSONBody: true, Documented: true, OperationID: "previewBulkInstances", Summary: "Preview bulk instance action", Tags: []string{"operations"}, RequestBody: "BulkInstancesRequest"})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/operations/bulk/execute", Handler: h.handleBulkInstancesExecute, Auth: authAny,
		JSONBody: true, Documented: true, OperationID: "executeBulkInstances", Summary: "Execute bulk instance action", Tags: []string{"operations"}, RequestBody: "BulkInstancesRequest"})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/operations/{id}", Handler: h.handleGetOperation, Auth: authAny, Permission: "operations:read",
		Documented: true, OperationID: "getOperation", Summary: "Get operation task", Tags: []string{"operations"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/operations/{id}/cancel", Handler: h.handleCancelOperation, Auth: authAny, Permission: "operations:write",
		Documented: true, OperationID: "cancelOperation", Summary: "Cancel a non-running operation", Tags: []string{"operations"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/operations/{id}/retry", Handler: h.handleRetryOperation, Auth: authAny, Permission: "operations:write",
		Documented: true, OperationID: "retryOperation", Summary: "Retry a terminal failed/cancelled operation", Tags: []string{"operations"}, SuccessStatus: http.StatusCreated})

	// M10 certificates, ACME HTTP-01, firewall, ports and hopping.
	h.register(route{Method: http.MethodGet, Path: "/api/v1/certificates", Handler: h.handleListCertificates, Auth: authAny, Permission: "certificate:read",
		Documented: true, OperationID: "listCertificates", Summary: "List verified certificate inventory", Tags: []string{"certificates"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/certificates/import", Handler: h.handleImportCertificate, Auth: authAny, Permission: "certificate:write",
		JSONBody: true, Idempotent: true, Documented: true, OperationID: "importCertificate", Summary: "Import validated certificate/key material", Tags: []string{"certificates"}, RequestBody: "CertificateImportRequest", SuccessStatus: http.StatusCreated})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/certificates/generate", Handler: h.handleGenerateCertificate, Auth: authAny, Permission: "certificate:write",
		JSONBody: true, Documented: true, OperationID: "generateCertificate", Summary: "Generate a platform self-signed certificate", Tags: []string{"certificates"}, RequestBody: "CertificateGenerateRequest", SuccessStatus: http.StatusCreated})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/certificates/acme/issue", Handler: h.handleIssueACMECertificate, Auth: authAny, Permission: "certificate:write",
		JSONBody: true, Idempotent: true, Documented: true, OperationID: "issueACMECertificate", Summary: "Issue an ACME HTTP-01 certificate", Tags: []string{"certificates"}, RequestBody: "ACMEIssueRequest", SuccessStatus: http.StatusCreated})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/certificates/{id}", Handler: h.handleGetCertificate, Auth: authAny, Permission: "certificate:read",
		Documented: true, OperationID: "getCertificate", Summary: "Get verified certificate detail", Tags: []string{"certificates"}})
	h.register(route{Method: http.MethodDelete, Path: "/api/v1/certificates/{id}", Handler: h.handleDeleteCertificate, Auth: authAny, Permission: "certificate:write",
		Idempotent: true, Documented: true, OperationID: "deleteCertificate", Summary: "Delete unassigned certificate inventory", Tags: []string{"certificates"}, SuccessStatus: http.StatusNoContent})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/certificates/{id}/verify", Handler: h.handleVerifyCertificate, Auth: authAny, Permission: "certificate:read",
		Documented: true, OperationID: "verifyCertificate", Summary: "Re-verify actual certificate/key material", Tags: []string{"certificates"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/certificates/{id}/renew", Handler: h.handleRenewCertificate, Auth: authAny, Permission: "certificate:write",
		JSONBody: true, Idempotent: true, Documented: true, OperationID: "renewCertificate", Summary: "Renew an ACME certificate", Tags: []string{"certificates"}, RequestBody: "ACMERenewRequest"})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/certificates/{id}/assignment/preview", Handler: h.handlePreviewCertificateAssignment, Auth: authAny, Permission: "certificate:read",
		JSONBody: true, Documented: true, OperationID: "previewCertificateAssignment", Summary: "Preview certificate assignment impact", Tags: []string{"certificates"}, RequestBody: "CertificateAssignmentRequest"})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/certificates/{id}/assign", Handler: h.handleAssignCertificate, Auth: authAny, Permission: "certificate:write",
		JSONBody: true, Idempotent: true, Documented: true, OperationID: "assignCertificate", Summary: "Assign a certificate to an instance via certificate-only hot reload", Tags: []string{"certificates"}, RequestBody: "CertificateAssignmentRequest", SuccessStatus: http.StatusAccepted})
	h.register(route{Method: http.MethodDelete, Path: "/api/v1/certificates/{id}/assignment", Handler: h.handleRemoveCertificateAssignment, Auth: authAny, Permission: "certificate:write",
		Idempotent: true, Documented: true, OperationID: "removeCertificateAssignment", Summary: "Remove a safe certificate association", Tags: []string{"certificates"}, SuccessStatus: http.StatusNoContent})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/acme-accounts", Handler: h.handleListACMEAccounts, Auth: authAny, Permission: "certificate:read",
		Documented: true, OperationID: "listACMEAccounts", Summary: "List ACME account metadata", Tags: []string{"certificates"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/acme-accounts", Handler: h.handleCreateACMEAccount, Auth: authAny, Permission: "certificate:write",
		JSONBody: true, Idempotent: true, Documented: true, OperationID: "createACMEAccount", Summary: "Create an encrypted ACME account", Tags: []string{"certificates"}, RequestBody: "ACMEAccountRequest", SuccessStatus: http.StatusCreated})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/dns-providers", Handler: h.handleListDNSProviders, Auth: authAny, Permission: "certificate:read",
		Documented: true, OperationID: "listDNSProviders", Summary: "List encrypted DNS-01 provider metadata", Tags: []string{"certificates"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/dns-providers", Handler: h.handleCreateDNSProvider, Auth: authAny, Permission: "dnsprovider:write",
		JSONBody: true, Documented: true, OperationID: "createDNSProvider", Summary: "Create encrypted DNS-01 provider credentials", Tags: []string{"certificates"}, RequestBody: "DNSProviderRequest", SuccessStatus: http.StatusCreated})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/dns-providers/{id}", Handler: h.handleGetDNSProvider, Auth: authAny, Permission: "certificate:read",
		Documented: true, OperationID: "getDNSProvider", Summary: "Get DNS-01 provider metadata", Tags: []string{"certificates"}})
	h.register(route{Method: http.MethodPatch, Path: "/api/v1/dns-providers/{id}", Handler: h.handleUpdateDNSProvider, Auth: authAny, Permission: "dnsprovider:write",
		JSONBody: true, Documented: true, OperationID: "updateDNSProvider", Summary: "Update DNS-01 provider metadata and/or rotate encrypted credentials", Tags: []string{"certificates"}, RequestBody: "DNSProviderRequest"})

	// Installer wizard (certificate/DNS automation support endpoints).
	h.register(route{Method: http.MethodPost, Path: "/api/v1/wizard/dns-providers/{id}/preflight", Handler: h.handleWizardProviderPreflight, Auth: authAny, Permission: "dnsprovider:write",
		JSONBody: true, Documented: true, OperationID: "wizardProviderPreflight", Summary: "Verify Cloudflare token scope and zone ownership for the wizard", Tags: []string{"wizard"}, RequestBody: "WizardPreflightRequest", SuccessStatus: http.StatusOK})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/wizard/address-records", Handler: h.handleWizardAddressRecord, Auth: authAny, Permission: "dnsprovider:write",
		JSONBody: true, Idempotent: true, Documented: true, OperationID: "wizardAddressRecord", Summary: "Create or verify exactly one A/AAAA record (idempotent, conflict-safe)", Tags: []string{"wizard"}, RequestBody: "WizardAddressRecordRequest"})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/wizard/dns-verify", Handler: h.handleWizardDNSVerify, Auth: authAny, Permission: "dnsprovider:write",
		JSONBody: true, Documented: true, OperationID: "wizardDNSVerify", Summary: "Wait for public DNS resolution of an installer hostname", Tags: []string{"wizard"}, RequestBody: "WizardDNSVerifyRequest"})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/wizard/panel-certificate", Handler: h.handleWizardPanelIssue, Auth: authAny, Permission: "certificate:write",
		JSONBody: true, Idempotent: true, Documented: true, OperationID: "wizardPanelCertificate", Summary: "Issue the panel serving certificate via DNS-01 or HTTP-01 through the regular ACME pipeline", Tags: []string{"wizard"}, RequestBody: "WizardPanelCertRequest", SuccessStatus: http.StatusCreated})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/wizard/manual-dns-challenge", Handler: h.handleWizardManualDNSChallenge, Auth: authAny, Permission: "certificate:write",
		JSONBody: true, Documented: true, OperationID: "wizardManualDNSChallenge", Summary: "Prepare a manual DNS-01 challenge and return the TXT record to create", Tags: []string{"wizard"}, RequestBody: "WizardManualDNSChallengeRequest", SuccessStatus: http.StatusCreated})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/wizard/manual-dns-challenge/{id}/complete", Handler: h.handleWizardManualDNSComplete, Auth: authAny, Permission: "certificate:write",
		Documented: true, OperationID: "wizardManualDNSChallengeComplete", Summary: "Verify the manual TXT record, finish DNS-01 issuance and store the certificate", Tags: []string{"wizard"}, SuccessStatus: http.StatusCreated})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/wizard/panel-certificate/{id}/tls-material", Handler: h.handleWizardPanelMaterial, Auth: authAny, Permission: "certificate:write",
		JSONBody: true, Documented: true, OperationID: "wizardPanelTLSMaterial", Summary: "Decrypt panel certificate material for writing the fixed panel TLS files (audited)", Tags: []string{"wizard"}, RequestBody: "WizardTLSMaterialRequest"})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/wizard/panel-certificate", Handler: h.handleWizardPanelCertForHostname, Auth: authAny, Permission: "certificate:read",
		Documented: true, OperationID: "wizardPanelCertificateForHostname", Summary: "Find the current wizard panel certificate covering a hostname", Tags: []string{"wizard"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/domains/configuration", Handler: h.handleGetDomainConfiguration, Auth: authAny,
		Documented: true, OperationID: "getDomainConfiguration", Summary: "Get separated apex/panel domain mapping", Tags: []string{"domains"}})
	h.register(route{Method: http.MethodPut, Path: "/api/v1/domains/configuration", Handler: h.handleSetupDomainConfiguration, Auth: authAny,
		JSONBody: true, Documented: true, OperationID: "setupDomainConfiguration", Summary: "Provision DNS+TLS and atomically commit apex/panel domain mapping", Tags: []string{"domains"}, RequestBody: "DomainSetupRequest"})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/domains/panel-label/regenerate", Handler: h.handleRegenerateDomainPanelLabel, Auth: authAny,
		JSONBody: true, Documented: true, OperationID: "regenerateDomainPanelLabel", Summary: "Regenerate the random 5-character panel subdomain with DNS+TLS provisioning", Tags: []string{"domains"}, RequestBody: "DomainSetupRequest"})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/domains/verification", Handler: h.handleVerifyDomainConfiguration, Auth: authAny,
		Documented: true, OperationID: "verifyDomainConfiguration", Summary: "Verify DNS, certificates and instance apex consistency for the domain mapping", Tags: []string{"domains"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/wizard/expiring-certificates", Handler: h.handleWizardExpiryWatch, Auth: authAny, Permission: "certificate:read",
		Documented: true, OperationID: "wizardExpiringCertificates", Summary: "List certificates expiring within the window", Tags: []string{"wizard"}})

	h.register(route{Method: http.MethodGet, Path: "/api/v1/firewall", Handler: h.handleFirewallPlan, Auth: authAny, Permission: "firewall:read",
		Documented: true, OperationID: "getFirewallPlan", Summary: "Desired/observed firewall plan and drift", Tags: []string{"firewall"}})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/firewall-rules", Handler: h.handleListFirewallRules, Auth: authAny, Permission: "firewall:read",
		Documented: true, OperationID: "listFirewallRules", Summary: "List H2MP-owned desired firewall rules", Tags: []string{"firewall"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/firewall-rules", Handler: h.handleCreateFirewallRule, Auth: authAny, Permission: "firewall:write",
		JSONBody: true, Idempotent: true, Documented: true, OperationID: "createFirewallRule", Summary: "Create a managed firewall rule", Tags: []string{"firewall"}, RequestBody: "FirewallRuleRequest", SuccessStatus: http.StatusCreated})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/firewall-rules/{id}", Handler: h.handleGetFirewallRule, Auth: authAny, Permission: "firewall:read",
		Documented: true, OperationID: "getFirewallRule", Summary: "Get a managed firewall rule", Tags: []string{"firewall"}})
	h.register(route{Method: http.MethodPatch, Path: "/api/v1/firewall-rules/{id}", Handler: h.handleUpdateFirewallRule, Auth: authAny, Permission: "firewall:write",
		JSONBody: true, Idempotent: true, Documented: true, OperationID: "updateFirewallRule", Summary: "Update a managed firewall rule", Tags: []string{"firewall"}, RequestBody: "FirewallRuleRequest"})
	h.register(route{Method: http.MethodDelete, Path: "/api/v1/firewall-rules/{id}", Handler: h.handleDeleteFirewallRule, Auth: authAny, Permission: "firewall:write",
		Idempotent: true, Documented: true, OperationID: "deleteFirewallRule", Summary: "Delete a managed firewall rule", Tags: []string{"firewall"}, SuccessStatus: http.StatusNoContent})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/firewall/observe", Handler: h.handleFirewallObserve, Auth: authAny, Permission: "firewall:read",
		Documented: true, OperationID: "observeFirewall", Summary: "Observe actual inet h2mp state through Agent/Helper", Tags: []string{"firewall"}, SuccessStatus: http.StatusAccepted})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/firewall/apply", Handler: h.handleFirewallApply, Auth: authAny, Permission: "firewall:write",
		JSONBody: true, Idempotent: true, Documented: true, OperationID: "applyFirewall", Summary: "Apply desired H2MP firewall rules atomically", Tags: []string{"firewall"}, RequestBody: "FirewallConfirmRequest", SuccessStatus: http.StatusAccepted})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/firewall/rollback", Handler: h.handleFirewallRollback, Auth: authAny, Permission: "firewall:write",
		JSONBody: true, Idempotent: true, Documented: true, OperationID: "rollbackFirewall", Summary: "Restore an exact H2MP firewall snapshot", Tags: []string{"firewall"}, RequestBody: "FirewallRollbackRequest", SuccessStatus: http.StatusAccepted})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/firewall/reconcile", Handler: h.handleFirewallReconcile, Auth: authAny, Permission: "firewall:write",
		JSONBody: true, Idempotent: true, Documented: true, OperationID: "reconcileFirewall", Summary: "Reconcile managed firewall rules from actual generated configuration and report every required port", Tags: []string{"firewall"}, RequestBody: "FirewallReconcileRequest"})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/firewall/reconciliation", Handler: h.handleFirewallReconciliationReport, Auth: authAny, Permission: "firewall:read",
		Documented: true, OperationID: "getFirewallReconciliationReport", Summary: "Per-port firewall reconciliation report with honest provider/network firewall limitation", Tags: []string{"firewall"}})

	h.register(route{Method: http.MethodGet, Path: "/api/v1/ports", Handler: h.handleListPorts, Auth: authAny, Permission: "firewall:read",
		Documented: true, OperationID: "listPorts", Summary: "List port inventory", Tags: []string{"ports"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/ports", Handler: h.handleCreatePortAllocation, Auth: authAny,
		JSONBody: true, Idempotent: true, Documented: true, OperationID: "createPortAllocation", Summary: "Reserve or auto-allocate ports", Tags: []string{"ports"}, RequestBody: "PortAllocationRequest", SuccessStatus: http.StatusCreated})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/ports/history", Handler: h.handlePortHistory, Auth: authAny, Permission: "firewall:read",
		Documented: true, OperationID: "listPortHistory", Summary: "List port operation history", Tags: []string{"ports"}})
	h.register(route{Method: http.MethodDelete, Path: "/api/v1/ports/{id}", Handler: h.handleReleasePort, Auth: authAny, Permission: "firewall:write",
		Idempotent: true, Documented: true, OperationID: "releasePort", Summary: "Release a port allocation", Tags: []string{"ports"}, SuccessStatus: http.StatusNoContent})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/ports/{id}/check", Handler: h.handleCheckPort, Auth: authAny, Permission: "firewall:read",
		Idempotent: true, Documented: true, OperationID: "checkPortAvailability", Summary: "Check actual OS port availability via Helper", Tags: []string{"ports"}, SuccessStatus: http.StatusAccepted})

	h.register(route{Method: http.MethodGet, Path: "/api/v1/hopping-profiles", Handler: h.handleListHoppingProfiles, Auth: authAny, Permission: "firewall:read",
		Documented: true, OperationID: "listHoppingProfiles", Summary: "List Hysteria 2 hopping profiles", Tags: []string{"hopping"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/hopping-profiles", Handler: h.handleCreateHoppingProfile, Auth: authAny, Permission: "firewall:write",
		JSONBody: true, Idempotent: true, Documented: true, OperationID: "createHoppingProfile", Summary: "Create a validated hopping profile", Tags: []string{"hopping"}, RequestBody: "HoppingProfileRequest", SuccessStatus: http.StatusCreated})
	h.register(route{Method: http.MethodGet, Path: "/api/v1/hopping-profiles/{id}", Handler: h.handleGetHoppingProfile, Auth: authAny, Permission: "firewall:read",
		Documented: true, OperationID: "getHoppingProfile", Summary: "Get a hopping profile", Tags: []string{"hopping"}})
	h.register(route{Method: http.MethodPatch, Path: "/api/v1/hopping-profiles/{id}", Handler: h.handleUpdateHoppingProfile, Auth: authAny, Permission: "firewall:write",
		JSONBody: true, Idempotent: true, Documented: true, OperationID: "updateHoppingProfile", Summary: "Update a hopping profile", Tags: []string{"hopping"}, RequestBody: "HoppingProfileRequest"})
	h.register(route{Method: http.MethodDelete, Path: "/api/v1/hopping-profiles/{id}", Handler: h.handleDeleteHoppingProfile, Auth: authAny, Permission: "firewall:write",
		Idempotent: true, Documented: true, OperationID: "deleteHoppingProfile", Summary: "Delete a hopping profile and detach its rules", Tags: []string{"hopping"}, SuccessStatus: http.StatusNoContent})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/hopping-profiles/{id}/preview", Handler: h.handlePreviewHoppingProfile, Auth: authAny, Permission: "firewall:read",
		Documented: true, OperationID: "previewHoppingProfile", Summary: "Preview hopping allocation/firewall compatibility", Tags: []string{"hopping"}})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/hopping-profiles/{id}/apply", Handler: h.handleApplyHoppingProfile, Auth: authAny, Permission: "firewall:write",
		JSONBody: true, Idempotent: true, Documented: true, OperationID: "applyHoppingProfile", Summary: "Apply hopping redirect through Agent/Helper", Tags: []string{"hopping"}, RequestBody: "FirewallConfirmRequest", SuccessStatus: http.StatusAccepted})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/hopping-profiles/{id}/disable", Handler: h.handleDisableHoppingProfile, Auth: authAny, Permission: "firewall:write",
		JSONBody: true, Idempotent: true, Documented: true, OperationID: "disableHoppingProfile", Summary: "Disable hopping and remove managed rules", Tags: []string{"hopping"}, RequestBody: "FirewallConfirmRequest", SuccessStatus: http.StatusAccepted})
	h.register(route{Method: http.MethodPost, Path: "/api/v1/hopping-profiles/{id}/rollback", Handler: h.handleRollbackHoppingProfile, Auth: authAny, Permission: "firewall:write",
		JSONBody: true, Idempotent: true, Documented: true, OperationID: "rollbackHoppingProfile", Summary: "Restore the last applied hopping firewall snapshot", Tags: []string{"hopping"}, RequestBody: "FirewallConfirmRequest", SuccessStatus: http.StatusAccepted})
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
			"version":     "1.0.0-m12",
			"description": "H2MP control plane API: identity/RBAC/audit (M2), operations/Agent (M4), instances/core lifecycle (M5), client users/profiles/policies (M6), accounting/quota/sessions (M7), subscriptions/client config delivery/CLI support (M8), extended platform (M9), certificates/ACME HTTP-01, firewall plan/apply/rollback/drift, port inventory/allocation/checks, Hysteria 2 hopping profiles (M10), and centralized remote node/enrollment management (M12). All changes are additive; secrets, private keys, enrollment tokens and recovery material are redacted from published schemas.",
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
				"CreateRemoteServerRequest": map[string]any{
					"type": "object", "required": []string{"name"},
					"properties": map[string]any{
						"name":     map[string]any{"type": "string", "maxLength": 128},
						"location": map[string]any{"type": "string", "maxLength": 128},
						"tags":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					},
				},
				"EnrollmentTokenRequest": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"ttl_seconds": map[string]any{"type": "integer", "minimum": 60, "maximum": 86400, "default": 900},
					},
				},
				"EnrollmentTokenResponse": map[string]any{
					"type": "object", "required": []string{"server_id", "token", "expires_at"},
					"properties": map[string]any{
						"server_id":   map[string]any{"type": "string"},
						"token":       map[string]any{"type": "string", "description": "One-time enrollment token; only returned on creation"},
						"expires_at":  map[string]any{"type": "string", "format": "date-time"},
						"ttl_seconds": map[string]any{"type": "integer"},
					},
				},
				"RevokeServerRequest": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"reason": map[string]any{"type": "string", "maxLength": 64, "description": "Audit reason token [a-z0-9_-]"},
					},
				},
				"RemoteRestoreRequest": map[string]any{
					"type": "object", "required": []string{"confirmation"},
					"properties": map[string]any{
						"confirmation": map[string]any{"type": "string", "description": "Must be exactly RESTORE <backup-id>"},
					},
				},
				"UploadUpdateBundleRequest": map[string]any{
					"type": "object", "required": []string{"public_key_hex", "archive_base64"},
					"properties": map[string]any{
						"public_key_hex": map[string]any{"type": "string", "pattern": "^[a-f0-9]{64}$", "description": "Trusted Ed25519 release public key hex"},
						"archive_base64": map[string]any{"type": "string", "contentEncoding": "base64", "description": "Signed Agent-only release tar.gz (max 64 MiB decoded)"},
					},
				},
				"UpdatePlanRequest": map[string]any{
					"type": "object", "required": []string{"artifact_id"},
					"properties": map[string]any{
						"artifact_id":         map[string]any{"type": "string"},
						"canary_percent":      map[string]any{"type": "integer", "minimum": 1, "maximum": 100, "default": 10},
						"server_ids":          map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"health_gate_seconds": map[string]any{"type": "integer", "minimum": 10, "maximum": 3600, "default": 300},
					},
				},
				"AbortUpdatePlanRequest": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"reason": map[string]any{"type": "string", "maxLength": 128},
					},
				},
				"SubscriptionSecretEnvelope": map[string]any{
					"type":     "object",
					"required": []string{"subscription", "token", "url_path", "secret_shown"},
					"properties": map[string]any{
						"subscription": map[string]any{"$ref": "#/components/schemas/Subscription"},
						"token":        map[string]any{"type": "string", "description": "One-time subscription token; only returned on create/rotate"},
						"url_path":     map[string]any{"type": "string", "description": "Relative public subscription path /sub/v1/<token>"},
						"url_paths":    map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}, "description": "Relative public subscription paths keyed by enabled format, including native xray, singbox-full, and mihomo"},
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
						"formats":         map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": domain.SupportedSubscriptionFormats()}},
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
						"user_id":                    map[string]any{"type": "string"},
						"formats":                    map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": domain.SupportedSubscriptionFormats()}},
						"expires_at":                 map[string]any{"type": "string", "format": "date-time"},
						"max_concurrent_connections": map[string]any{"type": "integer", "minimum": 0, "maximum": domain.MaxSubscriptionConcurrentConnectionsUpperBound, "description": "0 means unlimited; positive values cap simultaneous connections across all linked Interfaces"},
					},
				},
				"UpdateSubscriptionRequest": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"formats":                    map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": domain.SupportedSubscriptionFormats()}},
						"expires_at":                 map[string]any{"type": "string", "format": "date-time"},
						"clear_expires_at":           map[string]any{"type": "boolean"},
						"max_concurrent_connections": map[string]any{"type": "integer", "minimum": 0, "maximum": domain.MaxSubscriptionConcurrentConnectionsUpperBound, "description": "0 explicitly means unlimited"},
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
						"client_template":      map[string]any{"type": "object", "description": "Allowlisted non-secret template: name, server, sni, alpn, pin_sha256, bandwidth_up_mbps, bandwidth_down_mbps"},
						"subscription_formats": map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": domain.SupportedSubscriptionFormats()}},
						"instance_ids":         map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Ordered linked instance IDs (priority by index)"},
						"is_default":           map[string]any{"type": "boolean"},
					},
				},
				"CertificateImportRequest": map[string]any{
					"type": "object", "required": []string{"name", "cert_pem", "key_pem"},
					"properties": map[string]any{
						"name":        map[string]any{"type": "string", "maxLength": 100},
						"cert_pem":    map[string]any{"type": "string", "description": "Public certificate chain PEM (validated, max 64 KiB)"},
						"key_pem":     map[string]any{"type": "string", "writeOnly": true, "description": "Private key PEM; encrypted at rest and never returned or logged"},
						"instance_id": map[string]any{"type": "string", "description": "Optional existing instance association"},
						"auto_renew":  map[string]any{"type": "boolean", "description": "ACME-origin rows only; imported material is never silently renewed"},
					},
				},
				"CertificateGenerateRequest": map[string]any{
					"type": "object", "required": []string{"name", "sans"},
					"properties": map[string]any{
						"name":       map[string]any{"type": "string", "maxLength": 100},
						"sans":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "1-32 DNS names or IP addresses"},
						"auto_renew": map[string]any{"type": "boolean"},
					},
				},
				"CertificateAssignmentRequest": map[string]any{
					"type": "object", "required": []string{"instance_id"},
					"properties": map[string]any{
						"instance_id": map[string]any{"type": "string"},
						"confirm":     map[string]any{"type": "boolean", "description": "Explicit confirmation required for assign"},
					},
				},
				"ACMEAccountRequest": map[string]any{
					"type": "object", "required": []string{"name", "directory_url", "contact_email"},
					"properties": map[string]any{
						"name":          map[string]any{"type": "string", "maxLength": 100},
						"directory_url": map[string]any{"type": "string", "format": "uri", "description": "HTTPS ACME directory; loopback HTTP only under test flag"},
						"contact_email": map[string]any{"type": "string", "format": "email"},
					},
				},
				"ACMEIssueRequest": map[string]any{
					"type": "object", "required": []string{"name", "account_id", "domains"},
					"properties": map[string]any{
						"name":          map[string]any{"type": "string", "maxLength": 100},
						"account_id":    map[string]any{"type": "string"},
						"domains":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "1-32 non-wildcard DNS names for HTTP-01"},
						"http01_listen": map[string]any{"type": "string", "description": "Bounded local host:port challenge listener (default :80)"},
						"auto_renew":    map[string]any{"type": "boolean"},
					},
				},
				"ACMERenewRequest": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"http01_listen": map[string]any{"type": "string"},
						"apply":         map[string]any{"type": "boolean", "description": "Assign renewed material via certificate-only hot reload"},
						"confirm":       map[string]any{"type": "boolean", "description": "Required when apply=true"},
					},
				},
				"WizardPreflightRequest": map[string]any{
					"type": "object", "required": []string{"dns_provider_id", "hostname"},
					"properties": map[string]any{
						"dns_provider_id": map[string]any{"type": "string"},
						"hostname":        map[string]any{"type": "string", "description": "Panel or node hostname that defines the target zone"},
						"probe":           map[string]any{"type": "boolean", "description": "Create/delete a throwaway TXT record under _acme-challenge-wizard.<hostname> to prove DNS:Edit"},
					},
				},
				"WizardAddressRecordRequest": map[string]any{
					"type": "object", "required": []string{"dns_provider_id", "hostname", "type", "content"},
					"properties": map[string]any{
						"dns_provider_id": map[string]any{"type": "string"},
						"hostname":        map[string]any{"type": "string", "description": "Exact hostname; wildcards rejected; unrelated records are never touched"},
						"type":            map[string]any{"type": "string", "enum": []string{"A", "AAAA"}},
						"content":         map[string]any{"type": "string", "description": "Literal IP address matching the record type"},
						"proxied":         map[string]any{"type": "boolean", "description": "true for the panel hostname (edge-proxied), false for Hysteria node hostnames (DNS only)"},
						"ttl":             map[string]any{"type": "integer", "minimum": 60, "maximum": 86400, "description": "Ignored/forced auto when proxied"},
					},
				},
				"WizardDNSVerifyRequest": map[string]any{
					"type": "object", "required": []string{"hostname", "type", "content"},
					"properties": map[string]any{
						"hostname": map[string]any{"type": "string"},
						"type":     map[string]any{"type": "string", "enum": []string{"A", "AAAA"}},
						"content":  map[string]any{"type": "string"},
						"proxied":  map[string]any{"type": "boolean", "description": "When true any non-empty answer set passes (edge IPs expected)"},
						"timeout":  map[string]any{"type": "string", "description": "Go duration bound, e.g. 90s (default 2m, max 10m)"},
					},
				},
				"WizardPanelCertRequest": map[string]any{
					"type": "object", "required": []string{"hostname"},
					"properties": map[string]any{
						"dns_provider_id": map[string]any{"type": "string", "description": "Required for challenge=dns01 (default); omitted for challenge=http01"},
						"hostname":        map[string]any{"type": "string", "description": "Panel hostname; becomes the issued SAN"},
						"acme_account_id": map[string]any{"type": "string", "description": "Existing ACME account; omit to create/reuse the reserved wizard account"},
						"directory_url":   map[string]any{"type": "string", "format": "uri", "description": "Required with acme_account_id omitted on first wizard use (choose production or staging explicitly)"},
						"contact_email":   map[string]any{"type": "string", "format": "email"},
						"auto_renew":      map[string]any{"type": "boolean"},
						"name":            map[string]any{"type": "string", "description": "Optional certificate inventory name (default wizard-panel-<host>)"},
						"challenge":       map[string]any{"type": "string", "enum": []string{"dns01", "http01"}, "description": "ACME challenge type; default dns01"},
						"http01_listen":   map[string]any{"type": "string", "description": "Optional HTTP-01 listener bind address (default :80)"},
					},
				},
				"WizardManualDNSChallengeRequest": map[string]any{
					"type": "object", "required": []string{"hostname"},
					"properties": map[string]any{
						"hostname":            map[string]any{"type": "string"},
						"name":                map[string]any{"type": "string"},
						"acme_account_id":     map[string]any{"type": "string"},
						"directory_url":       map[string]any{"type": "string", "format": "uri"},
						"contact_email":       map[string]any{"type": "string", "format": "email"},
						"auto_renew":          map[string]any{"type": "boolean"},
						"propagation_timeout": map[string]any{"type": "string", "description": "Go duration bound for TXT propagation, e.g. 5m"},
					},
				},
				"WizardTLSMaterialRequest": map[string]any{
					"type": "object", "required": []string{"hostname"},
					"properties": map[string]any{
						"hostname": map[string]any{"type": "string", "description": "Panel hostname the certificate must cover"},
					},
				},
				"DomainSetupRequest": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"apex_domain":     map[string]any{"type": "string", "description": "Hysteria2 apex domain used in all subscriptions/configs"},
						"panel_label":     map[string]any{"type": "string", "description": "Optional explicit lowercase panel subdomain under the apex (for example panel or panel.eu); empty generates a cryptographically random collision-checked 5-character label"},
						"panel_hostname":  map[string]any{"type": "string", "description": "Optional manual panel hostname under the apex domain"},
						"regenerate":      map[string]any{"type": "boolean", "description": "Force a new random 5-char panel subdomain"},
						"dns_method":      map[string]any{"type": "string", "enum": []string{"cloudflare", "manual"}, "description": "DNS automation method; default cloudflare when dns_provider_id is present, manual otherwise"},
						"dns_provider_id": map[string]any{"type": "string", "description": "Cloudflare provider id; omitted for manual DNS"},
						"http01_listen":   map[string]any{"type": "string", "description": "Optional HTTP-01 listener bind address for manual DNS issuance (default :80)"},
						"ipv4":            map[string]any{"type": "string", "description": "Public A record content for apex and panel (DNS-only for apex)"},
						"ipv6":            map[string]any{"type": "string", "description": "Optional public AAAA record content"},
						"panel_proxied":   map[string]any{"type": "boolean", "description": "Panel-only CDN proxying; apex records are always DNS-only for Hysteria2 QUIC/UDP"},
						"acme_account_id": map[string]any{"type": "string"},
						"directory_url":   map[string]any{"type": "string", "format": "uri"},
						"contact_email":   map[string]any{"type": "string", "format": "email"},
						"auto_renew":      map[string]any{"type": "boolean"},
						"verify_dns":      map[string]any{"type": "boolean"},
						"dns_timeout":     map[string]any{"type": "string"},
					},
				},
				"FirewallRuleRequest": map[string]any{
					"type": "object", "required": []string{"rule_group", "description", "family", "protocol", "port_start", "port_end", "action"},
					"properties": map[string]any{
						"server_id":        map[string]any{"type": "string"},
						"instance_id":      map[string]any{"type": "string"},
						"rule_group":       map[string]any{"type": "string", "pattern": "^[a-z0-9][a-z0-9_-]{0,63}$"},
						"description":      map[string]any{"type": "string", "maxLength": 256},
						"priority":         map[string]any{"type": "integer", "minimum": 1, "maximum": 1000, "default": 100},
						"family":           map[string]any{"type": "string", "enum": []string{"ipv4", "ipv6"}},
						"protocol":         map[string]any{"type": "string", "enum": []string{"udp", "tcp"}},
						"port_start":       map[string]any{"type": "integer", "minimum": 1, "maximum": 65535},
						"port_end":         map[string]any{"type": "integer", "minimum": 1, "maximum": 65535},
						"action":           map[string]any{"type": "string", "enum": []string{"accept", "redirect"}, "description": "Drop rules and raw nftables expressions are not representable"},
						"source_cidrs":     map[string]any{"type": "array", "maxItems": 16, "items": map[string]any{"type": "string"}},
						"redirect_to_port": map[string]any{"type": "integer", "minimum": 1, "maximum": 65535},
						"enabled":          map[string]any{"type": "boolean"},
					},
				},
				"FirewallConfirmRequest": map[string]any{
					"type": "object", "required": []string{"confirm"},
					"properties": map[string]any{
						"server_id": map[string]any{"type": "string"},
						"confirm":   map[string]any{"type": "boolean"},
					},
				},
				"FirewallRollbackRequest": map[string]any{
					"type": "object", "required": []string{"snapshot_id", "confirm"},
					"properties": map[string]any{
						"server_id":   map[string]any{"type": "string"},
						"snapshot_id": map[string]any{"type": "string", "pattern": "^[0-9a-f]{16,64}$"},
						"confirm":     map[string]any{"type": "boolean"},
					},
				},
				"FirewallReconcileRequest": map[string]any{
					"type": "object", "required": []string{"confirm"},
					"properties": map[string]any{
						"server_id":          map[string]any{"type": "string", "description": "Optional target server; defaults to the local server"},
						"panel_http_port":    map[string]any{"type": "integer", "minimum": 1, "maximum": 65535},
						"panel_https_port":   map[string]any{"type": "integer", "minimum": 1, "maximum": 65535},
						"agent_gateway_port": map[string]any{"type": "integer", "minimum": 1, "maximum": 65535},
						"include_panel":      map[string]any{"type": "boolean"},
						"confirm":            map[string]any{"type": "boolean"},
					},
				},
				"PortAllocationRequest": map[string]any{
					"type": "object", "required": []string{"protocol", "purpose"},
					"properties": map[string]any{
						"instance_id": map[string]any{"type": "string"},
						"protocol":    map[string]any{"type": "string", "enum": []string{"udp", "tcp"}},
						"purpose":     map[string]any{"type": "string", "description": "core, hopping, masquerade, panel or adapter"},
						"port_start":  map[string]any{"type": "integer", "minimum": 1, "maximum": 65535},
						"port_end":    map[string]any{"type": "integer", "minimum": 1, "maximum": 65535},
						"pool_start":  map[string]any{"type": "integer", "minimum": 1, "maximum": 65535},
						"pool_end":    map[string]any{"type": "integer", "minimum": 1, "maximum": 65535},
						"count":       map[string]any{"type": "integer", "minimum": 1, "maximum": 1024},
					},
				},
				"HoppingProfileRequest": map[string]any{
					"type":        "object",
					"required":    []string{"name", "instance_id", "interval_mode"},
					"description": "Provide either port_set (canonical comma-separated UDP ports/ranges, e.g. 443,8443,2053-2096) or legacy port_start/port_end range bounds. Duplicates/overlaps are normalized; the base listen port may be included and is served directly by Core.",
					"properties": map[string]any{
						"name":                 map[string]any{"type": "string", "maxLength": 100},
						"instance_id":          map[string]any{"type": "string"},
						"protocol":             map[string]any{"type": "string", "enum": []string{"udp"}, "default": "udp"},
						"port_set":             map[string]any{"type": "string", "maxLength": 4096, "description": "Comma-separated UDP ports and inclusive ranges, e.g. 443,8443,2053-2096"},
						"port_start":           map[string]any{"type": "integer", "minimum": 1, "maximum": 65535, "description": "Legacy range start; derived from port_set on responses"},
						"port_end":             map[string]any{"type": "integer", "minimum": 1, "maximum": 65535, "description": "Legacy range end; derived from port_set on responses"},
						"interval_mode":        map[string]any{"type": "string", "enum": []string{"fixed", "random"}},
						"interval_seconds":     map[string]any{"type": "integer", "minimum": 5, "maximum": 86400},
						"min_interval_seconds": map[string]any{"type": "integer", "minimum": 5, "maximum": 86400},
						"max_interval_seconds": map[string]any{"type": "integer", "minimum": 5, "maximum": 86400},
						"enabled":              map[string]any{"type": "boolean"},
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
		return []string{"status", "access_profile_id", "group_id", "limit", "cursor", "sort"}
	case "/api/v1/users/export":
		return []string{"format", "fields"}
	case "/api/v1/users/{id}/notes":
		return []string{"limit"}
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
	case "/api/v1/accounting/reconciliation":
		return []string{"limit"}
	case "/api/v1/instances/{id}/sessions":
		return []string{"user_id"}
	case "/api/v1/saved-views":
		return []string{"resource"}
	case "/api/v1/user-groups", "/api/v1/subscription-plans", "/api/v1/alert-rules", "/api/v1/operation-templates", "/api/v1/scheduled-jobs", "/api/v1/restore-operations":
		return []string{"limit"}
	case "/api/v1/dashboard":
		return []string{"range", "from", "to"}
	case "/api/v1/search":
		return []string{"q", "limit"}
	case "/api/v1/subscriptions/analytics":
		return []string{"from", "to"}
	case "/api/v1/subscriptions/forecast":
		return []string{"user_id"}
	case "/api/v1/analytics/traffic":
		return []string{"from", "to", "granularity", "user_id", "instance_id", "server_id", "anomaly_ratio", "min_bytes"}
	case "/api/v1/analytics/quota-forecast":
		return []string{"user_id"}
	case "/api/v1/monitoring/snapshot", "/api/v1/metrics/names":
		return []string{"server_id"}
	case "/api/v1/monitoring/live":
		return []string{}
	case "/api/v1/metrics/query":
		return []string{"metrics", "metric", "server_id", "instance_id", "from", "to", "step", "step_seconds", "limit"}
	case "/api/v1/alerts":
		return []string{"status", "severity", "category", "include_dismissed", "limit", "cursor"}
	case "/api/v1/scheduled-jobs/{id}/run":
		return []string{"dry_run"}
	case "/api/v1/backups":
		return []string{"status", "scope", "limit"}
	case "/api/v1/servers/{id}/operations", "/api/v1/servers/{id}/backups", "/api/v1/updates/bundles", "/api/v1/updates/plans":
		return []string{"limit"}
	case "/api/v1/certificates":
		return []string{"status", "origin", "instance_id", "limit"}
	case "/api/v1/wizard/panel-certificate":
		return []string{"hostname"}
	case "/api/v1/wizard/expiring-certificates":
		return []string{"within"}
	case "/api/v1/domains/configuration", "/api/v1/domains/verification", "/api/v1/domains/panel-label/regenerate":
		return []string{}
	case "/api/v1/acme-accounts":
		return []string{"limit"}
	case "/api/v1/firewall-rules":
		return []string{"limit", "server_id"}
	case "/api/v1/firewall":
		return []string{"server_id"}
	case "/api/v1/firewall/reconciliation":
		return []string{"server_id"}
	case "/api/v1/ports":
		return []string{"instance_id", "protocol", "purpose", "status", "limit"}
	case "/api/v1/ports/history":
		return []string{"limit"}
	case "/api/v1/hopping-profiles":
		return []string{"instance_id", "include_deleted", "limit"}
	case "/api/v1/system/logs":
		return []string{"level", "q", "from", "to", "limit", "offset"}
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
