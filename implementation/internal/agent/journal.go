package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"h2mp.local/h2mp/internal/domain"
)

const (
	JournalValidated = "validated"
	JournalExecuting = "executing"
	JournalCompleted = "completed"
)

// JournalEntry is one durable Agent step-journal record keyed by task/attempt.
type JournalEntry struct {
	TaskID       string          `json:"task_id"`
	Attempt      int             `json:"attempt"`
	AssignmentID string          `json:"assignment_id,omitempty"`
	LeaseID      string          `json:"lease_id,omitempty"`
	Type         string          `json:"type,omitempty"`
	Status       string          `json:"status"`
	Result       json.RawMessage `json:"result,omitempty"`
	ErrorClass   string          `json:"error_class,omitempty"`
	ErrorCode    string          `json:"error_code,omitempty"`
	ErrorMessage string          `json:"error_message,omitempty"`
	Reported     bool            `json:"reported,omitempty"`
	UpdatedAt    time.Time       `json:"updated_at"`
}

func validJournalStatus(status string) bool {
	return status == JournalValidated || status == JournalExecuting || status == JournalCompleted
}

func validateJournalEntry(entry JournalEntry) error {
	if _, err := domain.ParseID(entry.TaskID); err != nil {
		return errors.New("journal: invalid task id")
	}
	if entry.Attempt < 1 {
		return errors.New("journal: invalid attempt")
	}
	if !validJournalStatus(entry.Status) {
		return errors.New("journal: invalid status")
	}
	if len(entry.Result) > 16*1024 {
		return errors.New("journal: result exceeds limit")
	}
	if len(entry.ErrorCode) > 64 || len(entry.ErrorMessage) > 512 {
		return errors.New("journal: error fields exceed limit")
	}
	return nil
}

// Journal is the durable local step journal. It fails closed on corrupt state
// and never replaces an executing/crashed record with blind re-execution.
type Journal struct {
	mu      sync.Mutex
	path    string
	entries []JournalEntry
	max     int
	now     func() time.Time
}

type journalFile struct {
	Entries []JournalEntry `json:"entries"`
}

// OpenJournal loads or initializes the journal under stateDir.
func OpenJournal(stateDir string, now func() time.Time) (*Journal, error) {
	if now == nil {
		now = time.Now
	}
	j := &Journal{path: filepath.Join(stateDir, "journal.json"), max: MaxJournalEntries, now: now}
	data, err := readFileBounded(j.path, MaxStateFileBytes)
	if errors.Is(err, os.ErrNotExist) {
		return j, nil
	}
	if err != nil {
		return nil, fmt.Errorf("journal: read: %w", err)
	}
	var file journalFile
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, errors.New("journal: corrupt state file")
	}
	if len(file.Entries) > MaxJournalEntries {
		return nil, errors.New("journal: too many entries")
	}
	seen := map[string]bool{}
	for _, entry := range file.Entries {
		if err := validateJournalEntry(entry); err != nil {
			return nil, err
		}
		key := journalKey(entry.TaskID, entry.Attempt)
		if seen[key] {
			return nil, errors.New("journal: duplicate entry")
		}
		seen[key] = true
	}
	j.entries = file.Entries
	return j, nil
}

func journalKey(taskID string, attempt int) string {
	return fmt.Sprintf("%s#%d", taskID, attempt)
}

func cloneEntries(entries []JournalEntry) []JournalEntry {
	out := make([]JournalEntry, len(entries))
	for i, entry := range entries {
		out[i] = entry
		if entry.Result != nil {
			out[i].Result = append(json.RawMessage(nil), entry.Result...)
		}
	}
	return out
}

func (j *Journal) persistEntriesLocked(entries []JournalEntry) ([]JournalEntry, error) {
	sorted := cloneEntries(entries)
	sort.SliceStable(sorted, func(a, b int) bool {
		if !sorted[a].UpdatedAt.Equal(sorted[b].UpdatedAt) {
			return sorted[a].UpdatedAt.Before(sorted[b].UpdatedAt)
		}
		if sorted[a].TaskID != sorted[b].TaskID {
			return sorted[a].TaskID < sorted[b].TaskID
		}
		return sorted[a].Attempt < sorted[b].Attempt
	})
	data, err := json.Marshal(journalFile{Entries: sorted})
	if err != nil {
		return nil, err
	}
	if len(data) > MaxStateFileBytes {
		return nil, errors.New("journal: state file exceeds limit")
	}
	if err := writeFileAtomic(j.path, data, 0o600); err != nil {
		return nil, err
	}
	return sorted, nil
}

func (j *Journal) findLocked(taskID string) []JournalEntry {
	var out []JournalEntry
	for _, entry := range j.entries {
		if entry.TaskID == taskID {
			out = append(out, entry)
		}
	}
	return out
}

// Lookup returns the exact task/attempt entry.
func (j *Journal) Lookup(taskID string, attempt int) (JournalEntry, bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, entry := range j.entries {
		if entry.TaskID == taskID && entry.Attempt == attempt {
			return entry, true
		}
	}
	return JournalEntry{}, false
}

// TaskEntries returns all entries for a task sorted by attempt.
func (j *Journal) TaskEntries(taskID string) []JournalEntry {
	j.mu.Lock()
	defer j.mu.Unlock()
	out := j.findLocked(taskID)
	sort.SliceStable(out, func(a, b int) bool { return out[a].Attempt < out[b].Attempt })
	return out
}

// Len returns the number of journal entries.
func (j *Journal) Len() int {
	j.mu.Lock()
	defer j.mu.Unlock()
	return len(j.entries)
}

func pruneEntries(entries []JournalEntry, max int) ([]JournalEntry, error) {
	for len(entries) >= max {
		oldest := -1
		for i, entry := range entries {
			if entry.Status != JournalCompleted {
				continue
			}
			if oldest < 0 || entry.UpdatedAt.Before(entries[oldest].UpdatedAt) {
				oldest = i
			}
		}
		if oldest < 0 {
			return nil, errors.New("journal: capacity exceeded by active entries")
		}
		entries = append(entries[:oldest], entries[oldest+1:]...)
	}
	return entries, nil
}

func (j *Journal) upsertLocked(entry JournalEntry) error {
	now := j.now().UTC()
	entry.UpdatedAt = now
	if err := validateJournalEntry(entry); err != nil {
		return err
	}
	next := cloneEntries(j.entries)
	replaced := false
	for i := range next {
		if next[i].TaskID == entry.TaskID && next[i].Attempt == entry.Attempt {
			next[i] = entry
			replaced = true
			break
		}
	}
	if !replaced {
		var err error
		next, err = pruneEntries(next, j.max)
		if err != nil {
			return err
		}
		next = append(next, entry)
	}
	sorted, err := j.persistEntriesLocked(next)
	if err != nil {
		return err
	}
	j.entries = sorted
	return nil
}

// PutValidated records a received/validated assignment before any ack or execution.
func (j *Journal) PutValidated(entry JournalEntry) error {
	entry.Status = JournalValidated
	entry.Result = nil
	entry.ErrorClass, entry.ErrorCode, entry.ErrorMessage = "", "", ""
	entry.Reported = false
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.upsertLocked(entry)
}

// MarkExecuting records that a helper/execution step is about to begin.
func (j *Journal) MarkExecuting(taskID string, attempt int) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	next := cloneEntries(j.entries)
	for i := range next {
		if next[i].TaskID == taskID && next[i].Attempt == attempt {
			if next[i].Status != JournalValidated {
				return errors.New("journal: invalid execution transition")
			}
			next[i].Status = JournalExecuting
			next[i].UpdatedAt = j.now().UTC()
			sorted, err := j.persistEntriesLocked(next)
			if err != nil {
				return err
			}
			j.entries = sorted
			return nil
		}
	}
	return errors.New("journal: entry not found")
}

// MarkCompleted stores the terminal result before it is reported to CP.
func (j *Journal) MarkCompleted(taskID string, attempt int, result json.RawMessage, class, code, message string) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	next := cloneEntries(j.entries)
	for i := range next {
		if next[i].TaskID == taskID && next[i].Attempt == attempt {
			next[i].Status = JournalCompleted
			next[i].Result = append(json.RawMessage(nil), result...)
			next[i].ErrorClass, next[i].ErrorCode, next[i].ErrorMessage = class, code, message
			next[i].Reported = false
			next[i].UpdatedAt = j.now().UTC()
			sorted, err := j.persistEntriesLocked(next)
			if err != nil {
				return err
			}
			j.entries = sorted
			return nil
		}
	}
	return errors.New("journal: entry not found")
}

// PendingCompleted returns completed results not yet acknowledged by CP.
func (j *Journal) PendingCompleted() []JournalEntry {
	j.mu.Lock()
	defer j.mu.Unlock()
	var out []JournalEntry
	for _, entry := range j.entries {
		if entry.Status == JournalCompleted && !entry.Reported {
			out = append(out, entry)
		}
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].UpdatedAt.Before(out[b].UpdatedAt) })
	return out
}

// MarkTaskReported marks completed entries for taskID as acknowledged by CP.
func (j *Journal) MarkTaskReported(taskID string) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	next := cloneEntries(j.entries)
	changed := false
	for i := range next {
		if next[i].TaskID == taskID && next[i].Status == JournalCompleted && !next[i].Reported {
			next[i].Reported = true
			next[i].UpdatedAt = j.now().UTC()
			changed = true
		}
	}
	if !changed {
		return nil
	}
	sorted, err := j.persistEntriesLocked(next)
	if err != nil {
		return err
	}
	j.entries = sorted
	return nil
}

// RecoveryAction describes how a delivered assignment relates to journal state.
type RecoveryAction int

const (
	RecoveryExecute RecoveryAction = iota
	RecoveryReplay
	RecoveryFailClosed
)

// RecoveryDecision is the deterministic outcome of inspecting prior journal state.
type RecoveryDecision struct {
	Action RecoveryAction
	Entry  JournalEntry
	Source JournalEntry
}

// InspectRecovery determines whether an assignment can execute, must replay a
// stored result, or must fail closed after an interrupted execution.
func (j *Journal) InspectRecovery(taskID string, attempt int) RecoveryDecision {
	j.mu.Lock()
	defer j.mu.Unlock()
	exact, hasExact := j.lookupExactLocked(taskID, attempt)
	if hasExact {
		switch exact.Status {
		case JournalCompleted:
			return RecoveryDecision{Action: RecoveryReplay, Entry: exact, Source: exact}
		case JournalExecuting:
			return RecoveryDecision{Action: RecoveryFailClosed, Entry: exact, Source: exact}
		}
	}
	var source JournalEntry
	found := false
	for _, entry := range j.entries {
		if entry.TaskID != taskID {
			continue
		}
		if entry.Status == JournalExecuting {
			return RecoveryDecision{Action: RecoveryFailClosed, Entry: entry, Source: entry}
		}
		if entry.Status == JournalCompleted && (!found || entry.Attempt > source.Attempt) {
			source = entry
			found = true
		}
	}
	if found {
		return RecoveryDecision{Action: RecoveryReplay, Entry: exact, Source: source}
	}
	if hasExact {
		return RecoveryDecision{Action: RecoveryExecute, Entry: exact, Source: exact}
	}
	return RecoveryDecision{Action: RecoveryExecute}
}

func (j *Journal) lookupExactLocked(taskID string, attempt int) (JournalEntry, bool) {
	for _, entry := range j.entries {
		if entry.TaskID == taskID && entry.Attempt == attempt {
			return entry, true
		}
	}
	return JournalEntry{}, false
}
