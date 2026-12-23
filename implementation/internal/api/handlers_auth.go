package api

import (
	"net/http"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/domain"
)

type loginRequest struct {
	TenantSlug string `json:"tenant_slug"`
	Username   string `json:"username"`
	Password   string `json:"password"`
}

type totpVerifyRequest struct {
	ChallengeID string `json:"challenge_id"`
	Code        string `json:"code"`
}

func (h *Handler) setAuthCookies(w http.ResponseWriter, sessionToken, csrfSecret string, expires time.Time) {
	now := h.cfg.Clock.Now().UTC()
	maxAge := int(expires.Sub(now).Seconds())
	if maxAge < 1 {
		maxAge = 1
	}
	http.SetCookie(w, &http.Cookie{
		Name: h.cfg.SessionCookieName, Value: sessionToken, Path: "/", HttpOnly: true, Secure: true,
		SameSite: http.SameSiteLaxMode, Expires: expires.UTC(), MaxAge: maxAge,
	})
	http.SetCookie(w, &http.Cookie{
		Name: h.cfg.CSRFCookieName, Value: csrfSecret, Path: "/", HttpOnly: false, Secure: true,
		SameSite: http.SameSiteLaxMode, Expires: expires.UTC(), MaxAge: maxAge,
	})
}

func (h *Handler) clearAuthCookies(w http.ResponseWriter) {
	expired := time.Unix(1, 0).UTC()
	http.SetCookie(w, &http.Cookie{
		Name: h.cfg.SessionCookieName, Value: "", Path: "/", HttpOnly: true, Secure: true,
		SameSite: http.SameSiteLaxMode, Expires: expired, MaxAge: -1,
	})
	http.SetCookie(w, &http.Cookie{
		Name: h.cfg.CSRFCookieName, Value: "", Path: "/", HttpOnly: false, Secure: true,
		SameSite: http.SameSiteLaxMode, Expires: expired, MaxAge: -1,
	})
}

func (h *Handler) writeLoginProblem(w http.ResponseWriter, r *http.Request, err error) {
	if domain.IsCode(err, domain.ProblemUnauthenticated) {
		writeProblemBody(w, http.StatusUnauthorized, NewProblem(domain.ProblemUnauthenticated, "invalid credentials", r.URL.Path, requestIDFromContext(r.Context())))
		return
	}
	h.writeProblem(w, r, err)
}

func (h *Handler) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if strings.TrimSpace(req.Username) == "" {
		h.writeProblem(w, r, domain.ValidationError("username", "must not be empty"))
		return
	}
	if req.Password == "" {
		h.writeProblem(w, r, domain.ValidationError("password", "must not be empty"))
		return
	}
	result, err := h.svc.Login(r.Context(), app.LoginInput{
		TenantSlug: req.TenantSlug, Username: req.Username, Password: req.Password,
		ClientIP: clientIPFromContext(r.Context()), UserAgent: r.UserAgent(),
	})
	if err != nil {
		h.writeLoginProblem(w, r, err)
		return
	}
	if result.RequiresTOTP {
		writeJSON(w, http.StatusAccepted, map[string]any{
			"totp_required": true,
			"challenge_id":  result.ChallengeID,
			"expires_at":    result.ChallengeExpiresAt,
		})
		return
	}
	h.setAuthCookies(w, result.SessionToken, result.CSRFSecret, result.Session.ExpiresAt)
	sessionID := result.Session.ID
	writeJSON(w, http.StatusOK, map[string]any{
		"administrator":        newAdminDTO(result.Admin),
		"session":              newSessionDTO(result.Session, &sessionID),
		"must_change_password": result.Admin.MustChangePassword,
	})
}

func (h *Handler) handleVerifyTOTP(w http.ResponseWriter, r *http.Request) {
	var req totpVerifyRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if strings.TrimSpace(req.ChallengeID) == "" || strings.TrimSpace(req.Code) == "" {
		h.writeProblem(w, r, domain.ValidationError("code", "challenge_id and code are required"))
		return
	}
	result, err := h.svc.VerifyTOTP(r.Context(), req.ChallengeID, req.Code, clientIPFromContext(r.Context()), r.UserAgent())
	if err != nil {
		h.writeLoginProblem(w, r, err)
		return
	}
	h.setAuthCookies(w, result.SessionToken, result.CSRFSecret, result.Session.ExpiresAt)
	sessionID := result.Session.ID
	writeJSON(w, http.StatusOK, map[string]any{
		"administrator":        newAdminDTO(result.Admin),
		"session":              newSessionDTO(result.Session, &sessionID),
		"must_change_password": result.Admin.MustChangePassword,
	})
}

type stepUpRequest struct {
	CurrentPassword string `json:"current_password"`
	Code            string `json:"code"`
}

func (h *Handler) handleStepUp(w http.ResponseWriter, r *http.Request) {
	var req stepUpRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if req.CurrentPassword == "" {
		h.writeProblem(w, r, domain.ValidationError("current_password", "must not be empty"))
		return
	}
	expires, err := h.svc.StepUp(r.Context(), principalFromContext(r.Context()), req.CurrentPassword, req.Code)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"step_up_expires_at": expires.UTC()})
}

func (h *Handler) handleLogout(w http.ResponseWriter, r *http.Request) {
	principal := principalFromContext(r.Context())
	if err := h.svc.Logout(r.Context(), principal); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	h.clearAuthCookies(w)
	writeNoContent(w)
}

func (h *Handler) handleMe(w http.ResponseWriter, r *http.Request) {
	principal := principalFromContext(r.Context())
	info, err := h.svc.Me(r.Context(), principal)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	roles := make([]roleRefDTO, 0, len(info.Roles))
	for _, role := range info.Roles {
		roles = append(roles, newRoleRefDTO(role))
	}
	permissions := info.Permissions
	if permissions == nil {
		permissions = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"administrator":        newAdminDTO(info.Administrator),
		"tenant":               newTenantDTO(info.Tenant),
		"roles":                roles,
		"permissions":          permissions,
		"must_change_password": info.MustChangePassword,
		"totp_enabled":         info.TOTPEnabled,
	})
}

type updateMeRequest struct {
	DisplayName *string `json:"display_name"`
	Locale      *string `json:"locale"`
}

func (h *Handler) handleUpdateMe(w http.ResponseWriter, r *http.Request) {
	var req updateMeRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if req.DisplayName == nil && req.Locale == nil {
		h.writeProblem(w, r, domain.ValidationError("body", "at least one of display_name or locale is required"))
		return
	}
	displayName, locale := "", ""
	if req.DisplayName != nil {
		displayName = *req.DisplayName
	}
	if req.Locale != nil {
		locale = *req.Locale
	}
	admin, err := h.svc.UpdateMe(r.Context(), principalFromContext(r.Context()), displayName, locale)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"administrator": newAdminDTO(admin)})
}

type changePasswordRequest struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

func (h *Handler) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	var req changePasswordRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if req.CurrentPassword == "" || req.NewPassword == "" {
		h.writeProblem(w, r, domain.ValidationError("new_password", "current_password and new_password are required"))
		return
	}
	result, err := h.svc.ChangePassword(r.Context(), principalFromContext(r.Context()), req.CurrentPassword, req.NewPassword)
	if err != nil {
		if domain.IsCode(err, domain.ProblemUnauthenticated) {
			writeProblemBody(w, http.StatusUnauthorized, NewProblem(domain.ProblemUnauthenticated, "current password is incorrect", r.URL.Path, requestIDFromContext(r.Context())))
			return
		}
		h.writeProblem(w, r, err)
		return
	}
	h.setAuthCookies(w, result.SessionToken, result.CSRFSecret, result.Session.ExpiresAt)
	sessionID := result.Session.ID
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"session": newSessionDTO(result.Session, &sessionID),
	})
}

func (h *Handler) handleListSessions(w http.ResponseWriter, r *http.Request) {
	principal := principalFromContext(r.Context())
	sessions, err := h.svc.ListSessions(r.Context(), principal)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	items := make([]sessionDTO, 0, len(sessions))
	for _, s := range sessions {
		items = append(items, newSessionDTO(s, principal.SessionID))
	}
	writeJSON(w, http.StatusOK, listOf(items))
}

func (h *Handler) handleRevokeSession(w http.ResponseWriter, r *http.Request) {
	id, err := domain.ParseID(pathParam(r, "id"))
	if err != nil {
		h.writeProblem(w, r, domain.ValidationError("id", "invalid id"))
		return
	}
	if err := h.svc.RevokeSession(r.Context(), principalFromContext(r.Context()), id); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeNoContent(w)
}

func (h *Handler) handleTOTPSetup(w http.ResponseWriter, r *http.Request) {
	result, err := h.svc.SetupTOTP(r.Context(), principalFromContext(r.Context()))
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"secret_base32":    result.SecretBase32,
		"provisioning_uri": result.ProvisioningURI,
	})
}

type totpCodeRequest struct {
	Code string `json:"code"`
}

func (h *Handler) handleTOTPEnable(w http.ResponseWriter, r *http.Request) {
	var req totpCodeRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	codes, err := h.svc.EnableTOTP(r.Context(), principalFromContext(r.Context()), req.Code)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"totp_enabled": true, "recovery_codes": codes})
}

type totpDisableRequest struct {
	Password string `json:"password"`
	Code     string `json:"code"`
}

func (h *Handler) handleTOTPDisable(w http.ResponseWriter, r *http.Request) {
	var req totpDisableRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if err := h.svc.DisableTOTP(r.Context(), principalFromContext(r.Context()), req.Password, req.Code); err != nil {
		if domain.IsCode(err, domain.ProblemUnauthenticated) {
			writeProblemBody(w, http.StatusUnauthorized, NewProblem(domain.ProblemUnauthenticated, "current password is incorrect", r.URL.Path, requestIDFromContext(r.Context())))
			return
		}
		h.writeProblem(w, r, err)
		return
	}
	writeNoContent(w)
}
