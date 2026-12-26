package api

import (
	"encoding/json"
	"net/http"

	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/domain"
)

type dnsProviderRequest struct {
	Name        string          `json:"name"`
	Type        string          `json:"type"`
	Config      json.RawMessage `json:"config"`
	Credentials json.RawMessage `json:"credentials"`
}

func (h *Handler) handleListDNSProviders(w http.ResponseWriter, r *http.Request) {
	if err := rejectUnknownQuery(r, "limit"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	limit, err := parseLimitQuery(r, 100, 500)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	items, err := h.svc.ListDNSProviders(r.Context(), principalFromContext(r.Context()), limit)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listOf(items))
}

func (h *Handler) handleCreateDNSProvider(w http.ResponseWriter, r *http.Request) {
	var req dnsProviderRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	provider, err := h.svc.CreateDNSProvider(r.Context(), principalFromContext(r.Context()), app.DNSProviderInput{
		Name: req.Name, Type: req.Type, Config: req.Config, Credentials: req.Credentials,
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/dns-providers/"+string(provider.ID))
	writeJSON(w, http.StatusCreated, provider)
}

func (h *Handler) handleGetDNSProvider(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	provider, err := h.svc.GetDNSProvider(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, provider)
}

func (h *Handler) handleUpdateDNSProvider(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req dnsProviderRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	provider, err := h.svc.UpdateDNSProvider(r.Context(), principalFromContext(r.Context()), id, app.DNSProviderInput{
		Name: req.Name, Type: req.Type, Config: req.Config, Credentials: req.Credentials,
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, provider)
}

type notificationChannelRequest struct {
	Name        string          `json:"name"`
	Type        string          `json:"type"`
	Config      json.RawMessage `json:"config"`
	Secret      string          `json:"secret"`
	Enabled     *bool           `json:"enabled"`
	EventTypes  json.RawMessage `json:"event_types"`
	MinSeverity string          `json:"min_severity"`
}

func (h *Handler) handleListNotificationChannels(w http.ResponseWriter, r *http.Request) {
	if err := rejectUnknownQuery(r, "limit"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	limit, err := parseLimitQuery(r, 100, 500)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	items, err := h.svc.ListNotificationChannels(r.Context(), principalFromContext(r.Context()), limit)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listOf(items))
}

func (h *Handler) handleCreateNotificationChannel(w http.ResponseWriter, r *http.Request) {
	var req notificationChannelRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	channel, err := h.svc.CreateNotificationChannel(r.Context(), principalFromContext(r.Context()), app.NotificationChannelInput{
		Name: req.Name, Type: req.Type, Config: req.Config, Secret: req.Secret, Enabled: req.Enabled,
		EventTypes: req.EventTypes, MinSeverity: req.MinSeverity,
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/notification-channels/"+string(channel.ID))
	writeJSON(w, http.StatusCreated, channel)
}

func (h *Handler) handleGetNotificationChannel(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	channel, err := h.svc.GetNotificationChannel(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, channel)
}

func (h *Handler) handleUpdateNotificationChannel(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req notificationChannelRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	channel, err := h.svc.UpdateNotificationChannel(r.Context(), principalFromContext(r.Context()), id, app.NotificationChannelInput{
		Name: req.Name, Type: req.Type, Config: req.Config, Secret: req.Secret, Enabled: req.Enabled,
		EventTypes: req.EventTypes, MinSeverity: req.MinSeverity,
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, channel)
}

func (h *Handler) handleDeleteNotificationChannel(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if err := h.svc.DeleteNotificationChannel(r.Context(), principalFromContext(r.Context()), id); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeNoContent(w)
}

func (h *Handler) handleTestNotificationChannel(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	delivery, err := h.svc.TestNotificationChannel(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, delivery)
}

func (h *Handler) handleListNotificationDeliveries(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if err := rejectUnknownQuery(r, "limit"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	limit, err := parseLimitQuery(r, 100, 500)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var channelID *domain.ID
	channelID = &id
	items, err := h.svc.ListNotificationDeliveries(r.Context(), principalFromContext(r.Context()), channelID, limit)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listOf(items))
}
