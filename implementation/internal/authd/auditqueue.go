package authd

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const maxAuditQueueEvents = 2048

// auditQueue is a bounded, crash-surviving local queue of authentication
// decision events awaiting append to the CP audit hash chain.
type auditQueue struct {
	mu     sync.Mutex
	path   string
	events []DecisionEvent
}

func openAuditQueue(stateDir string) (*auditQueue, error) {
	q := &auditQueue{path: filepath.Join(stateDir, "audit-queue.jsonl")}
	f, err := os.Open(q.path)
	if errors.Is(err, os.ErrNotExist) {
		return q, nil
	}
	if err != nil {
		return nil, errors.New("authd: open audit queue")
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 4096), 16*1024)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var ev DecisionEvent
		if err := json.Unmarshal(line, &ev); err != nil {
			continue
		}
		q.events = append(q.events, ev)
	}
	if err := scanner.Err(); err != nil {
		return nil, errors.New("authd: read audit queue")
	}
	if len(q.events) > maxAuditQueueEvents {
		q.events = q.events[len(q.events)-maxAuditQueueEvents:]
	}
	return q, nil
}

func (q *auditQueue) enqueue(ev DecisionEvent) {
	if q == nil {
		return
	}
	line, err := json.Marshal(ev)
	if err != nil {
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	dropped := false
	if len(q.events) >= maxAuditQueueEvents {
		q.events = q.events[1:]
		dropped = true
	}
	q.events = append(q.events, ev)
	if dropped {
		_ = q.persistLocked()
		return
	}
	f, err := os.OpenFile(q.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	_, _ = f.Write(append(line, '\n'))
	_ = f.Sync()
	_ = f.Close()
}

func (q *auditQueue) persistLocked() error {
	if len(q.events) == 0 {
		if err := os.Remove(q.path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	var data []byte
	for _, ev := range q.events {
		line, err := json.Marshal(ev)
		if err != nil {
			continue
		}
		data = append(data, line...)
		data = append(data, '\n')
	}
	return writeFileAtomic(q.path, data, 0o600)
}

func (q *auditQueue) pending() int {
	if q == nil {
		return 0
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.events)
}

// flushOnce sends one bounded batch to CP and removes accepted events.
func (q *auditQueue) flushOnce(ctx context.Context, cp *cpClient) error {
	if q == nil || cp == nil {
		return nil
	}
	q.mu.Lock()
	if len(q.events) == 0 {
		q.mu.Unlock()
		return nil
	}
	n := len(q.events)
	if n > 100 {
		n = 100
	}
	batch := append([]DecisionEvent(nil), q.events[:n]...)
	q.mu.Unlock()
	accepted, err := cp.ingestAudit(ctx, batch)
	if err != nil {
		return err
	}
	if accepted < 0 || accepted > len(batch) {
		return errCPMalformed
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if accepted > len(q.events) {
		accepted = len(q.events)
	}
	q.events = append([]DecisionEvent(nil), q.events[accepted:]...)
	return q.persistLocked()
}

func (q *auditQueue) flushAll(ctx context.Context, cp *cpClient, timeout time.Duration) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) && q.pending() > 0 {
		callCtx, cancel := context.WithTimeout(ctx, time.Second)
		err := q.flushOnce(callCtx, cp)
		cancel()
		if err != nil {
			return
		}
	}
}
