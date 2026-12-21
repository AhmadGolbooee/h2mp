package api

import (
	"net/http"
	"strconv"
	"strings"

	"h2mp.local/h2mp/internal/domain"
)

func rejectUnknownQuery(r *http.Request, allowed ...string) error {
	set := make(map[string]bool, len(allowed))
	for _, key := range allowed {
		set[key] = true
	}
	for key := range r.URL.Query() {
		if !set[key] {
			return domain.NewError(domain.ProblemInvalidQuery, "unsupported query parameter")
		}
	}
	return nil
}

func queryPageLimit(r *http.Request) (int, error) {
	raw := strings.TrimSpace(r.URL.Query().Get("limit"))
	if raw == "" {
		return 50, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 1 || value > 200 {
		return 0, domain.NewError(domain.ProblemInvalidQuery, "limit must be between 1 and 200")
	}
	return value, nil
}

func queryBool(r *http.Request, name string) (*bool, error) {
	raw := strings.TrimSpace(r.URL.Query().Get(name))
	if raw == "" {
		return nil, nil
	}
	switch strings.ToLower(raw) {
	case "true", "1":
		v := true
		return &v, nil
	case "false", "0":
		v := false
		return &v, nil
	default:
		return nil, domain.ValidationError(name, "must be true or false")
	}
}
