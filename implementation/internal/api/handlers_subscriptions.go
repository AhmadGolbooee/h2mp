package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/clientconfig"
	"h2mp.local/h2mp/internal/domain"
)

type subscriptionDTO struct {
	ID                       string            `json:"id"`
	TenantID                 string            `json:"tenant_id"`
	UserID                   string            `json:"user_id"`
	AccessProfileID          string            `json:"access_profile_id"`
	Label                    string            `json:"label"`
	TokenPrefix              string            `json:"token_prefix"`
	Status                   string            `json:"status"`
	Formats                  []string          `json:"formats"`
	ExpiresAt                *time.Time        `json:"expires_at,omitempty"`
	LastFetchedAt            *time.Time        `json:"last_fetched_at,omitempty"`
	FetchCount               int64             `json:"fetch_count"`
	RotatedAt                *time.Time        `json:"rotated_at,omitempty"`
	MaxConcurrentConnections int               `json:"max_concurrent_connections"`
	CreatedAt                time.Time         `json:"created_at"`
	UpdatedAt                time.Time         `json:"updated_at"`
	Version                  uint64            `json:"version"`
	URLPath                  string            `json:"url_path,omitempty"`
	URLPaths                 map[string]string `json:"url_paths,omitempty"`
}

func (h *Handler) subscriptionDTOFrom(s domain.Subscription) subscriptionDTO {
	formats, _ := domain.ParseSubscriptionFormats(s.Formats, false)
	if formats == nil {
		formats = []string{}
	}
	urlPath, urlPaths := h.svc.SubscriptionLinks(s)
	return subscriptionDTO{
		ID: string(s.ID), TenantID: string(s.TenantID), UserID: string(s.UserID), AccessProfileID: string(s.AccessProfileID), Label: s.Label,
		TokenPrefix: s.TokenPrefix, Status: string(s.Status), Formats: formats, ExpiresAt: s.ExpiresAt,
		LastFetchedAt: s.LastFetchedAt, FetchCount: s.FetchCount, RotatedAt: s.RotatedAt,
		MaxConcurrentConnections: s.MaxConcurrentConnections,
		CreatedAt:                s.CreatedAt, UpdatedAt: s.UpdatedAt, Version: uint64(s.Version),
		URLPath: urlPath, URLPaths: urlPaths,
	}
}

type createSubscriptionRequest struct {
	UserID                   string     `json:"user_id"`
	Label                    string     `json:"label"`
	Formats                  []string   `json:"formats"`
	ExpiresAt                *time.Time `json:"expires_at"`
	MaxConcurrentConnections *int       `json:"max_concurrent_connections"`
}

func (h *Handler) handleListSubscriptions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	for key := range q {
		switch key {
		case "user_id", "status", "limit", "cursor", "sort":
		default:
			h.writeProblem(w, r, domain.NewError(domain.ProblemInvalidQuery, "unsupported query parameter"))
			return
		}
	}
	limit := 50
	if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 || v > 200 {
			h.writeProblem(w, r, domain.NewError(domain.ProblemInvalidQuery, "limit must be between 1 and 200"))
			return
		}
		limit = v
	}
	page, err := h.svc.ListSubscriptions(r.Context(), principalFromContext(r.Context()), app.SubscriptionListInput{
		UserID: q.Get("user_id"), Status: q.Get("status"), Limit: limit, Cursor: q.Get("cursor"), Sort: q.Get("sort"),
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	items := make([]subscriptionDTO, 0, len(page.Items))
	for _, sub := range page.Items {
		items = append(items, h.subscriptionDTOFrom(sub))
	}
	writeJSON(w, http.StatusOK, listResponse[subscriptionDTO]{Items: items, NextCursor: page.NextCursor})
}

func (h *Handler) handleCreateSubscription(w http.ResponseWriter, r *http.Request) {
	var req createSubscriptionRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	result, err := h.svc.CreateSubscription(r.Context(), principalFromContext(r.Context()), app.CreateSubscriptionInput{
		UserID: req.UserID, Label: req.Label, Formats: req.Formats, ExpiresAt: req.ExpiresAt,
		MaxConcurrentConnections: req.MaxConcurrentConnections,
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/subscriptions/"+string(result.Subscription.ID))
	writeJSON(w, http.StatusCreated, map[string]any{
		"subscription": h.subscriptionDTOFrom(result.Subscription),
		"token":        result.Token,
		"url_path":     result.URLPath,
		"url_paths":    result.URLPaths,
		"secret_shown": result.SecretShown,
	})
}

func (h *Handler) handleGetSubscription(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	sub, err := h.svc.GetSubscription(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, h.subscriptionDTOFrom(sub))
}

type updateSubscriptionRequest struct {
	Label                    *string    `json:"label"`
	Formats                  *[]string  `json:"formats"`
	ExpiresAt                *time.Time `json:"expires_at"`
	ClearExpiresAt           bool       `json:"clear_expires_at"`
	MaxConcurrentConnections *int       `json:"max_concurrent_connections"`
}

func (h *Handler) handleUpdateSubscription(w http.ResponseWriter, r *http.Request) {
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
	if expected == nil {
		h.writeProblem(w, r, domain.NewError(domain.ProblemPreconditionFailed, "If-Match version is required"))
		return
	}
	var req updateSubscriptionRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if req.Label == nil && req.Formats == nil && req.ExpiresAt == nil && !req.ClearExpiresAt && req.MaxConcurrentConnections == nil {
		h.writeProblem(w, r, domain.ValidationError("body", "no updatable fields provided"))
		return
	}
	sub, err := h.svc.UpdateSubscription(r.Context(), principalFromContext(r.Context()), id, app.UpdateSubscriptionInput{
		Label: req.Label, Formats: req.Formats, ExpiresAt: req.ExpiresAt, ClearExpiresAt: req.ClearExpiresAt,
		MaxConcurrentConnections: req.MaxConcurrentConnections, ExpectedVersion: expected,
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, h.subscriptionDTOFrom(sub))
}

func (h *Handler) handleRevokeSubscription(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if err := h.svc.RevokeSubscription(r.Context(), principalFromContext(r.Context()), id); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeNoContent(w)
}

type rotateSubscriptionRequest struct {
	ExpiresAt      *time.Time `json:"expires_at"`
	ClearExpiresAt bool       `json:"clear_expires_at"`
}

func (h *Handler) handleRotateSubscription(w http.ResponseWriter, r *http.Request) {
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
	var req rotateSubscriptionRequest
	if err := decodeJSON(r, &req, false); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	result, err := h.svc.RotateSubscription(r.Context(), principalFromContext(r.Context()), id, app.RotateSubscriptionInput{
		ExpectedVersion: expected, ExpiresAt: req.ExpiresAt, ClearExpiresAt: req.ClearExpiresAt,
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"subscription": h.subscriptionDTOFrom(result.Subscription),
		"token":        result.Token,
		"url_path":     result.URLPath,
		"url_paths":    result.URLPaths,
		"secret_shown": result.SecretShown,
	})
}

func (h *Handler) handleSubscriptionConnections(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.GetSubscriptionConnections(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) handleSubscriptionDiagnostics(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.SubscriptionVariantDiagnostics(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) handleRenderSubscription(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	query := r.URL.Query()
	for key := range query {
		if key != "format" {
			h.writeProblem(w, r, domain.NewError(domain.ProblemInvalidQuery, "unsupported query parameter"))
			return
		}
	}
	result, err := h.svc.RenderSubscription(r.Context(), principalFromContext(r.Context()), id, query.Get("format"))
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	h.writeSubscriptionResult(w, r, result, false)
}

func (h *Handler) writeSubscriptionResult(w http.ResponseWriter, r *http.Request, result app.SubscriptionRenderResult, public bool) {
	if result.UsageHeader != "" {
		w.Header().Set("Subscription-Userinfo", result.UsageHeader)
	}
	if matchesETag(r.Header.Get("If-None-Match"), result.ETag) {
		w.Header().Set("ETag", result.ETag)
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", result.ContentType)
	w.Header().Set("ETag", result.ETag)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	ext := "txt"
	switch result.Format {
	case domain.SubscriptionFormatClash, domain.SubscriptionFormatMihomo:
		ext = "yaml"
	case domain.SubscriptionFormatSingBox, domain.SubscriptionFormatJSON, domain.SubscriptionFormatXray, domain.SubscriptionFormatSingBoxFull:
		ext = "json"
	}
	w.Header().Set("Content-Disposition", `inline; filename="subscription.`+ext+`"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(result.Body)
}

func matchesETag(header, etag string) bool {
	header = strings.TrimSpace(header)
	if header == "" || etag == "" {
		return false
	}
	for _, part := range strings.Split(header, ",") {
		part = strings.TrimSpace(part)
		if strings.HasPrefix(part, "W/") {
			part = strings.TrimSpace(strings.TrimPrefix(part, "W/"))
		}
		if part == etag {
			return true
		}
	}
	return false
}

func (h *Handler) handlePublicSubscription(w http.ResponseWriter, r *http.Request, format string) {
	token := pathParam(r, "token")
	if format == "" {
		format = ""
	}
	result, err := h.svc.DeliverSubscription(r.Context(), token, format, r.Host)
	if err != nil {
		h.writeProblem(w, r, domain.NotFoundError("subscription not available"))
		return
	}
	h.writeSubscriptionResult(w, r, result, true)
}

func (h *Handler) handlePublicSubscriptionDefault(w http.ResponseWriter, r *http.Request) {
	h.handlePublicSubscription(w, r, "")
}

func (h *Handler) handlePublicSubscriptionFormat(w http.ResponseWriter, r *http.Request) {
	h.handlePublicSubscription(w, r, pathParam(r, "format"))
}

func (h *Handler) handlePublicSubscriptionQR(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	for key := range query {
		if key != "format" && key != "size" {
			h.writeProblem(w, r, domain.NewError(domain.ProblemInvalidQuery, "unsupported query parameter"))
			return
		}
	}
	output := strings.ToLower(strings.TrimSpace(query.Get("format")))
	if output == "" {
		output = "png"
	}
	if output != "png" && output != "svg" {
		h.writeProblem(w, r, domain.ValidationError("format", "must be png or svg"))
		return
	}
	size := 256
	if raw := strings.TrimSpace(query.Get("size")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 64 || v > 2048 {
			h.writeProblem(w, r, domain.ValidationError("size", "must be between 64 and 2048"))
			return
		}
		size = v
	}
	result, err := h.svc.DeliverSubscriptionQR(r.Context(), pathParam(r, "token"), r.Host)
	if err != nil {
		h.writeProblem(w, r, domain.NotFoundError("subscription not available"))
		return
	}
	var data []byte
	var contentType string
	if output == "svg" {
		data, err = clientconfig.QRSVG(string(result.Body), size)
		contentType = "image/svg+xml"
	} else {
		data, err = clientconfig.QRPNG(string(result.Body), size)
		contentType = "image/png"
	}
	if err != nil {
		h.writeProblem(w, r, domain.NewError(domain.ProblemInternalError, "QR generation failed"))
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (h *Handler) handleGetSubscriptionUsage(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	usage, err := h.svc.GetSubscriptionUsage(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Subscription-Userinfo", usage.HeaderValue())
	writeJSON(w, http.StatusOK, usage)
}

func (h *Handler) handlePublicSubscriptionUsage(w http.ResponseWriter, r *http.Request) {
	for key := range r.URL.Query() {
		h.writeProblem(w, r, domain.NewError(domain.ProblemInvalidQuery, "unsupported query parameter "+key))
		return
	}
	usage, err := h.svc.DeliverSubscriptionUsage(r.Context(), pathParam(r, "token"))
	if err != nil {
		h.writeProblem(w, r, domain.NotFoundError("subscription not available"))
		return
	}
	w.Header().Set("Subscription-Userinfo", usage.HeaderValue())
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	writeJSON(w, http.StatusOK, usage)
}

// Subscription render QR helper used by CLI/tests without storing tokens.
func (h *Handler) handleRenderSubscriptionQR(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	result, err := h.svc.RenderSubscription(r.Context(), principalFromContext(r.Context()), id, domain.SubscriptionFormatURI)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	data, err := clientconfig.QRPNG(string(result.Body), 256)
	if err != nil {
		h.writeProblem(w, r, domain.NewError(domain.ProblemInternalError, "QR generation failed"))
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

type deleteSubscriptionRequest struct {
	Reason  string `json:"reason"`
	Confirm string `json:"confirm"`
}

func (h *Handler) handleDeleteSubscription(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req deleteSubscriptionRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if strings.TrimSpace(req.Reason) == "" || len(req.Reason) > 200 {
		h.writeProblem(w, r, domain.ValidationError("reason", "must be 1..200 characters"))
		return
	}
	if req.Confirm != "DELETE "+string(id) {
		h.writeProblem(w, r, domain.ValidationError("confirm", "must equal DELETE <subscription-id>"))
		return
	}
	result, err := h.svc.DeleteSubscription(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
