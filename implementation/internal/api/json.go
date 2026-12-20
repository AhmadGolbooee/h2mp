package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"

	"h2mp.local/h2mp/internal/domain"
)

func writeJSON(w http.ResponseWriter, status int, value any) {
	body, err := json.Marshal(value)
	if err != nil {
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"type":"https://h2mp.example/problems/internal_error","title":"Internal error","status":500,"code":"internal_error"}`))
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func writeNoContent(w http.ResponseWriter) {
	w.WriteHeader(http.StatusNoContent)
}

// decodeJSON strictly decodes the (already size-limited) request body and
// rejects unknown fields and trailing JSON values.
func decodeJSON(r *http.Request, dst any, required bool) error {
	body := bodyFromContext(r.Context())
	if len(bytes.TrimSpace(body)) == 0 {
		if required {
			return domain.ValidationError("body", "request body is required")
		}
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return domain.ValidationError("body", "invalid JSON body")
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return domain.ValidationError("body", "invalid JSON body")
	}
	return nil
}
