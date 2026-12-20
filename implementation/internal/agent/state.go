package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"h2mp.local/h2mp/internal/domain"
)

type identityState struct {
	AgentID  string `json:"agent_id"`
	ServerID string `json:"server_id"`
	TenantID string `json:"tenant_id"`
}

func prepareStateDir(path string) error {
	if err := os.MkdirAll(path, 0o700); err != nil {
		return fmt.Errorf("state: create directory: %w", err)
	}
	if err := os.Chmod(path, 0o700); err != nil {
		return fmt.Errorf("state: chmod directory: %w", err)
	}
	return verifyStateDirMode(path)
}

func readFileBounded(path string, max int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, int64(max)+1))
	if err != nil {
		return nil, err
	}
	if len(data) > max {
		return nil, errors.New("file exceeds size limit")
	}
	return data, nil
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if err := tmp.Chmod(mode); err != nil {
		cleanup()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

func loadIdentity(stateDir string) (identityState, bool, error) {
	path := filepath.Join(stateDir, "identity.json")
	data, err := readFileBounded(path, 4096)
	if errors.Is(err, os.ErrNotExist) {
		return identityState{}, false, nil
	}
	if err != nil {
		return identityState{}, false, fmt.Errorf("identity: read: %w", err)
	}
	var out identityState
	if err := json.Unmarshal(data, &out); err != nil {
		return identityState{}, false, errors.New("identity: corrupt state file")
	}
	if _, err := domain.ParseID(out.AgentID); err != nil {
		return identityState{}, false, errors.New("identity: invalid agent id")
	}
	if _, err := domain.ParseID(out.ServerID); err != nil {
		return identityState{}, false, errors.New("identity: invalid server id")
	}
	if _, err := domain.ParseID(out.TenantID); err != nil {
		return identityState{}, false, errors.New("identity: invalid tenant id")
	}
	return out, true, nil
}

func saveIdentity(stateDir string, id identityState) error {
	if _, err := domain.ParseID(id.AgentID); err != nil {
		return errors.New("identity: invalid agent id")
	}
	if _, err := domain.ParseID(id.ServerID); err != nil {
		return errors.New("identity: invalid server id")
	}
	if _, err := domain.ParseID(id.TenantID); err != nil {
		return errors.New("identity: invalid tenant id")
	}
	data, err := json.Marshal(id)
	if err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(stateDir, "identity.json"), data, 0o600)
}
