package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
)

// ReleaseFileStore persists authoritative release records as a single JSON
// document in the host data directory. Writes are atomic (temp file + rename)
// and restricted to owner-only permissions.
type ReleaseFileStore struct {
	path string
}

func NewReleaseFileStore(path string) *ReleaseFileStore {
	return &ReleaseFileStore{path: path}
}

func (s *ReleaseFileStore) Load(ctx context.Context) (acquisition.ReleaseSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return acquisition.ReleaseSnapshot{}, err
	}
	if s == nil || strings.TrimSpace(s.path) == "" {
		return acquisition.ReleaseSnapshot{}, errors.New("kernel: release store path is empty")
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return acquisition.ReleaseSnapshot{}, fmt.Errorf("%w: %s", acquisition.ErrNoReleaseSnapshot, s.path)
		}
		return acquisition.ReleaseSnapshot{}, fmt.Errorf("kernel: read release snapshot: %w", err)
	}
	var snapshot acquisition.ReleaseSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return acquisition.ReleaseSnapshot{}, fmt.Errorf("kernel: decode release snapshot: %w", err)
	}
	return snapshot, nil
}

func (s *ReleaseFileStore) Save(ctx context.Context, snapshot acquisition.ReleaseSnapshot) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s == nil || strings.TrimSpace(s.path) == "" {
		return errors.New("kernel: release store path is empty")
	}
	data, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return fmt.Errorf("kernel: encode release snapshot: %w", err)
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("kernel: prepare release store dir: %w", err)
	}
	temp, err := os.CreateTemp(dir, ".releases-*.tmp")
	if err != nil {
		return fmt.Errorf("kernel: create release snapshot temp: %w", err)
	}
	tempName := temp.Name()
	defer func() { _ = os.Remove(tempName) }()
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return fmt.Errorf("kernel: restrict release snapshot permissions: %w", err)
	}
	if _, err := temp.Write(append(data, '\n')); err != nil {
		_ = temp.Close()
		return fmt.Errorf("kernel: write release snapshot: %w", err)
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return fmt.Errorf("kernel: sync release snapshot: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("kernel: close release snapshot: %w", err)
	}
	if err := os.Rename(tempName, s.path); err != nil {
		return fmt.Errorf("kernel: commit release snapshot: %w", err)
	}
	return nil
}
