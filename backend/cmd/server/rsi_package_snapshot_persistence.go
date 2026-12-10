package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
	coresystem "github.com/u-ai/backend/internal/system"
)

const rsiPackageSnapshotSettingsKey = "rsi.package.snapshots.v1"

// rsiPackageSnapshotMaxBytes 限制单行 app_settings 中包快照 JSON 的体积。
// 超过上限即明确报错，避免无界增长拖垮设置表与启动恢复。
const rsiPackageSnapshotMaxBytes = 8 << 20

// rsiPackageSnapshotPersistence 把包快照事务状态落在既有 app_settings 表，
// 重启后通过 Restore 重算摘要对账，而不是依赖进程内存。
type rsiPackageSnapshotPersistence struct {
	store *coresystem.SettingsStore
}

func newRSIPackageSnapshotPersistence(store *coresystem.SettingsStore) *rsiPackageSnapshotPersistence {
	return &rsiPackageSnapshotPersistence{store: store}
}

func (p *rsiPackageSnapshotPersistence) Load(context.Context) (acquisition.PackageSnapshotSet, error) {
	if p == nil || p.store == nil {
		return acquisition.PackageSnapshotSet{}, fmt.Errorf("rsi: package snapshot persistence store is unavailable")
	}
	raw, _, err := p.store.Get(rsiPackageSnapshotSettingsKey)
	if err != nil {
		return acquisition.PackageSnapshotSet{}, err
	}
	set := acquisition.PackageSnapshotSet{Version: acquisition.PackageSnapshotSetVersion, Snapshots: map[string]acquisition.PackageSnapshot{}}
	if strings.TrimSpace(raw) == "" {
		return set, nil
	}
	if len(raw) > rsiPackageSnapshotMaxBytes {
		return acquisition.PackageSnapshotSet{}, fmt.Errorf("rsi: package snapshots size=%d exceeds limit=%d", len(raw), rsiPackageSnapshotMaxBytes)
	}
	if err := json.Unmarshal([]byte(raw), &set); err != nil {
		return acquisition.PackageSnapshotSet{}, fmt.Errorf("rsi: decode package snapshots: %w", err)
	}
	if set.Version == 0 {
		set.Version = acquisition.PackageSnapshotSetVersion
	}
	if set.Snapshots == nil {
		set.Snapshots = map[string]acquisition.PackageSnapshot{}
	}
	return set, nil
}

func (p *rsiPackageSnapshotPersistence) Save(_ context.Context, set acquisition.PackageSnapshotSet) error {
	if p == nil || p.store == nil {
		return fmt.Errorf("rsi: package snapshot persistence store is unavailable")
	}
	raw, err := json.Marshal(set)
	if err != nil {
		return fmt.Errorf("rsi: encode package snapshots: %w", err)
	}
	if len(raw) > rsiPackageSnapshotMaxBytes {
		return fmt.Errorf("rsi: package snapshots size=%d exceeds limit=%d", len(raw), rsiPackageSnapshotMaxBytes)
	}
	if _, err := p.store.Upsert(rsiPackageSnapshotSettingsKey, string(raw)); err != nil {
		return fmt.Errorf("rsi: persist package snapshots: %w", err)
	}
	return nil
}

// wirePackageSnapshotPersistence 复用既有 acquisition authority 的快照存储，
// 并在启动时用持久化快照恢复 hidden/active/rollback 状态；摘要不符即报初始化
// 错误，不静默接受被篡改的状态。
func (o *rsiOrchestrator) wirePackageSnapshotPersistence() {
	if o == nil || o.kernelContainer == nil || o.kernelContainer.AcquisitionProvisioner == nil || o.settingsStore == nil {
		return
	}
	persistence := newRSIPackageSnapshotPersistence(o.settingsStore)
	o.kernelContainer.AcquisitionProvisioner.SetSnapshotPersistence(persistence)
	set, err := persistence.Load(context.Background())
	if err != nil {
		o.initializationError = errors.Join(o.initializationError, fmt.Errorf("rsi: load package snapshots: %w", err))
		return
	}
	if len(set.Snapshots) == 0 {
		return
	}
	if err := o.kernelContainer.AcquisitionProvisioner.PackageSnapshots().Restore(context.Background(), set); err != nil {
		o.initializationError = errors.Join(o.initializationError, fmt.Errorf("rsi: restore package snapshots: %w", err))
	}
}
