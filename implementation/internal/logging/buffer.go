package logging

import (
	"encoding/json"
	"strings"
	"sync"
	"time"

	"h2mp.local/h2mp/internal/config"
)

// Entry is one bounded in-memory log entry exposed to the M9 log viewer.
type Entry struct {
	Time    time.Time      `json:"time"`
	Level   string         `json:"level"`
	Message string         `json:"message"`
	Fields  map[string]any `json:"fields,omitempty"`
}

// Buffer is a bounded, thread-safe in-memory log ring. It is process-local and
// intentionally not a filesystem log reader.
type Buffer struct {
	mu       sync.Mutex
	entries  []Entry
	max      int
	redactor config.Redactor
}

func NewBuffer(max int) *Buffer {
	if max <= 0 {
		max = 500
	}
	if max > 5000 {
		max = 5000
	}
	return &Buffer{max: max, redactor: config.NewRedactor()}
}

// Write accepts JSON log lines from the structured logger.
func (b *Buffer) Write(p []byte) (int, error) {
	for _, line := range strings.Split(strings.TrimSpace(string(p)), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var raw map[string]any
		if err := json.Unmarshal([]byte(line), &raw); err != nil {
			b.Add("info", b.redactor.Redact(line), nil)
			continue
		}
		entry := Entry{Time: time.Now().UTC(), Level: "info", Fields: map[string]any{}}
		for key, value := range raw {
			switch key {
			case "time", "ts":
				if text, ok := value.(string); ok {
					if t, err := time.Parse(time.RFC3339Nano, text); err == nil {
						entry.Time = t.UTC()
					}
				}
			case "level":
				entry.Level = strings.ToLower(toString(value))
			case "msg", "message":
				entry.Message = toString(value)
			default:
				entry.Fields[key] = redactValue(b.redactor, value)
			}
		}
		b.append(entry)
	}
	return len(p), nil
}

func toString(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	raw, _ := json.Marshal(value)
	return string(raw)
}

func redactValue(redactor config.Redactor, value any) any {
	switch typed := value.(type) {
	case string:
		return redactor.Redact(typed)
	case map[string]any:
		out := map[string]any{}
		for key, item := range typed {
			out[key] = redactValue(redactor, item)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = redactValue(redactor, item)
		}
		return out
	default:
		return value
	}
}

// Add appends a structured entry (used by the API request log).
func (b *Buffer) Add(level, message string, fields map[string]any) {
	if b == nil {
		return
	}
	entry := Entry{Time: time.Now().UTC(), Level: strings.ToLower(strings.TrimSpace(level)), Message: b.redactor.Redact(message), Fields: map[string]any{}}
	if entry.Level == "" {
		entry.Level = "info"
	}
	for key, value := range fields {
		entry.Fields[key] = redactValue(b.redactor, value)
	}
	b.append(entry)
}

func (b *Buffer) append(entry Entry) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.entries = append(b.entries, entry)
	if len(b.entries) > b.max {
		copy(b.entries, b.entries[len(b.entries)-b.max:])
		b.entries = b.entries[:b.max]
	}
}

type Filter struct {
	Level  string
	Query  string
	From   *time.Time
	To     *time.Time
	Limit  int
	Offset int
}

// Entries returns newest-first bounded entries.
func (b *Buffer) Entries(filter Filter) ([]Entry, int) {
	if b == nil {
		return []Entry{}, 0
	}
	b.mu.Lock()
	all := append([]Entry(nil), b.entries...)
	b.mu.Unlock()
	level := strings.ToLower(strings.TrimSpace(filter.Level))
	query := strings.ToLower(strings.TrimSpace(filter.Query))
	filtered := make([]Entry, 0, len(all))
	for i := len(all) - 1; i >= 0; i-- {
		entry := all[i]
		if level != "" && entry.Level != level {
			continue
		}
		if filter.From != nil && entry.Time.Before(filter.From.UTC()) {
			continue
		}
		if filter.To != nil && !entry.Time.Before(filter.To.UTC()) {
			continue
		}
		if query != "" {
			raw, _ := json.Marshal(entry)
			if !strings.Contains(strings.ToLower(string(raw)), query) {
				continue
			}
		}
		filtered = append(filtered, entry)
	}
	total := len(filtered)
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}
	if offset >= len(filtered) {
		return []Entry{}, total
	}
	filtered = filtered[offset:]
	limit := filter.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	if len(filtered) > limit {
		filtered = filtered[:limit]
	}
	return filtered, total
}
