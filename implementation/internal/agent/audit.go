package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"

	"h2mp.local/h2mp/internal/domain"
)

var (
	auditEventPattern = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,63}$`)
	auditCodePattern  = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{0,63}$`)
)

// LocalAuditEvent contains only closed codes and identifiers, never payloads
// or secrets.
type LocalAuditEvent struct {
	TS      time.Time `json:"ts"`
	Event   string    `json:"event"`
	TaskID  string    `json:"task_id,omitempty"`
	Attempt int       `json:"attempt,omitempty"`
	Outcome string    `json:"outcome"`
	Code    string    `json:"code,omitempty"`
}

func validateAuditEvent(event LocalAuditEvent) error {
	if event.TS.IsZero() {
		return errors.New("audit: timestamp missing")
	}
	if !auditEventPattern.MatchString(event.Event) {
		return errors.New("audit: invalid event")
	}
	if event.TaskID != "" {
		if _, err := domain.ParseID(event.TaskID); err != nil {
			return errors.New("audit: invalid task id")
		}
	}
	if event.Attempt < 0 {
		return errors.New("audit: invalid attempt")
	}
	switch event.Outcome {
	case "success", "failure", "denied":
	default:
		return errors.New("audit: invalid outcome")
	}
	if event.Code != "" && !auditCodePattern.MatchString(event.Code) {
		return errors.New("audit: invalid code")
	}
	return nil
}

// AuditBuffer is the bounded local audit buffer persisted atomically.
type AuditBuffer struct {
	mu     sync.Mutex
	path   string
	events []LocalAuditEvent
	max    int
	now    func() time.Time
}

type auditFile struct {
	Events []LocalAuditEvent `json:"events"`
}

// OpenAuditBuffer loads or initializes the local audit buffer.
func OpenAuditBuffer(stateDir string, now func() time.Time) (*AuditBuffer, error) {
	if now == nil {
		now = time.Now
	}
	b := &AuditBuffer{path: filepath.Join(stateDir, "audit-buffer.json"), max: MaxAuditEvents, now: now}
	data, err := readFileBounded(b.path, MaxStateFileBytes)
	if errors.Is(err, os.ErrNotExist) {
		return b, nil
	}
	if err != nil {
		return nil, fmt.Errorf("audit: read: %w", err)
	}
	var file auditFile
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, errors.New("audit: corrupt state file")
	}
	if len(file.Events) > MaxAuditEvents {
		return nil, errors.New("audit: too many events")
	}
	for _, event := range file.Events {
		if err := validateAuditEvent(event); err != nil {
			return nil, err
		}
	}
	b.events = file.Events
	return b, nil
}

// Append records one event, dropping the oldest at capacity and persisting.
func (b *AuditBuffer) Append(event LocalAuditEvent) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if event.TS.IsZero() {
		event.TS = b.now().UTC()
	}
	if err := validateAuditEvent(event); err != nil {
		return err
	}
	if len(b.events) >= b.max {
		b.events = append(b.events[1:], event)
	} else {
		b.events = append(b.events, event)
	}
	data, err := json.Marshal(auditFile{Events: b.events})
	if err != nil {
		return err
	}
	if len(data) > MaxStateFileBytes {
		return errors.New("audit: state file exceeds limit")
	}
	return writeFileAtomic(b.path, data, 0o600)
}

// PendingCount returns the number of buffered local audit events.
func (b *AuditBuffer) PendingCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.events)
}

// Snapshot returns a copy of buffered events.
func (b *AuditBuffer) Snapshot() []LocalAuditEvent {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]LocalAuditEvent, len(b.events))
	copy(out, b.events)
	return out
}
