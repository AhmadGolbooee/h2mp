package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"
)

var instancePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

// DesiredState is the integrity-protected desired-state cache foundation.
// M4 does not fetch desired state from CP yet; M5+ uses this bounded cache.
type DesiredState struct {
	InstanceID string          `json:"instance_id"`
	Generation int64           `json:"generation"`
	Payload    json.RawMessage `json:"payload"`
	SHA256     string          `json:"sha256"`
	UpdatedAt  time.Time       `json:"updated_at"`
}

// StateCache stores desired-state envelopes atomically under 0600 files.
type StateCache struct {
	mu  sync.Mutex
	dir string
	now func() time.Time
}

// OpenStateCache creates the desired-state cache directory.
func OpenStateCache(stateDir string, now func() time.Time) (*StateCache, error) {
	if now == nil {
		now = time.Now
	}
	dir := filepath.Join(stateDir, "desired-state")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("cache: create directory: %w", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, fmt.Errorf("cache: chmod directory: %w", err)
	}
	if err := verifyStateDirMode(dir); err != nil {
		return nil, err
	}
	return &StateCache{dir: dir, now: now}, nil
}

func (c *StateCache) path(instanceID string) (string, error) {
	if !instancePattern.MatchString(instanceID) {
		return "", errors.New("cache: invalid instance id")
	}
	return filepath.Join(c.dir, instanceID+".json"), nil
}

// Put stores a bounded JSON desired-state envelope with a SHA-256 digest.
func (c *StateCache) Put(instanceID string, generation int64, payload json.RawMessage) (DesiredState, error) {
	path, err := c.path(instanceID)
	if err != nil {
		return DesiredState{}, err
	}
	if generation < 0 {
		return DesiredState{}, errors.New("cache: generation must be non-negative")
	}
	if len(payload) == 0 || len(payload) > MaxDesiredStateBytes {
		return DesiredState{}, errors.New("cache: payload missing or exceeds limit")
	}
	var obj map[string]any
	if err := json.Unmarshal(payload, &obj); err != nil || obj == nil {
		return DesiredState{}, errors.New("cache: payload must be a JSON object")
	}
	canonical, err := json.Marshal(obj)
	if err != nil {
		return DesiredState{}, err
	}
	sum := sha256.Sum256(canonical)
	state := DesiredState{InstanceID: instanceID, Generation: generation, Payload: canonical, SHA256: hex.EncodeToString(sum[:]), UpdatedAt: c.now().UTC()}
	data, err := json.Marshal(state)
	if err != nil {
		return DesiredState{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := writeFileAtomic(path, data, 0o600); err != nil {
		return DesiredState{}, err
	}
	return state, nil
}

// Get loads and integrity-checks a cached desired-state envelope.
func (c *StateCache) Get(instanceID string) (DesiredState, error) {
	path, err := c.path(instanceID)
	if err != nil {
		return DesiredState{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	data, err := readFileBounded(path, MaxDesiredStateBytes+4096)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return DesiredState{}, os.ErrNotExist
		}
		return DesiredState{}, err
	}
	var state DesiredState
	if err := json.Unmarshal(data, &state); err != nil {
		return DesiredState{}, errors.New("cache: corrupt state file")
	}
	if state.InstanceID != instanceID || state.Generation < 0 || len(state.Payload) == 0 || len(state.Payload) > MaxDesiredStateBytes {
		return DesiredState{}, errors.New("cache: invalid state file")
	}
	var obj map[string]any
	if err := json.Unmarshal(state.Payload, &obj); err != nil || obj == nil {
		return DesiredState{}, errors.New("cache: invalid payload")
	}
	canonical, err := json.Marshal(obj)
	if err != nil {
		return DesiredState{}, err
	}
	sum := sha256.Sum256(canonical)
	if hex.EncodeToString(sum[:]) != state.SHA256 {
		return DesiredState{}, errors.New("cache: integrity check failed")
	}
	state.Payload = canonical
	return state, nil
}
