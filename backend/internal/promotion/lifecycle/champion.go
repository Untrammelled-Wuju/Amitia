//go:build rsi_promote

package lifecycle

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/u-ai/backend/internal/promotion/core"
)

var (
	ErrLifecycleChampion   = errors.New("champion 表不可用")
	ErrLifecycleEvent      = errors.New("恢复事件非法")
	ErrLifecycleSideEffect = errors.New("未知副作用缺少补偿记录")
	ErrLifecycleRetry      = errors.New("人工恢复不可自动重试")
)

const (
	DimensionVersion    = "version"
	DimensionDigest     = "digest"
	DimensionGeneration = "generation"

	entryFieldSeparator = "\x1f"
)

type ChampionDelta struct {
	Initial           bool
	Equal             bool
	IdentityChanged   bool
	VersionChanged    bool
	DigestChanged     bool
	GenerationChanged bool
	Dimensions        []string
	Degraded          bool
}

type ChampionEntry struct {
	Key      string
	Champion core.Champion
}

type ChampionSnapshot struct {
	Revision uint64
	Digest   string
	Entries  []ChampionEntry
}

type ChampionTable struct {
	Revision uint64
	Entries  map[string]core.Champion

	mu sync.Mutex
}

func NewChampionTable() *ChampionTable {
	return &ChampionTable{Entries: make(map[string]core.Champion)}
}

func NewChampionTableWith(revision uint64, entries map[string]core.Champion) *ChampionTable {
	table := NewChampionTable()
	table.Revision = revision
	for key, champion := range entries {
		table.Entries[key] = champion
	}
	return table
}

func isZeroChampion(champion core.Champion) bool {
	return strings.TrimSpace(champion.ID) == "" &&
		strings.TrimSpace(champion.Version) == "" &&
		strings.TrimSpace(champion.Digest) == "" &&
		strings.TrimSpace(champion.Generation) == ""
}

func CompareChampion(current, next core.Champion) (ChampionDelta, error) {
	if err := next.Validate(); err != nil {
		return ChampionDelta{}, fmt.Errorf("%w: 下一个 champion 非法: %w", core.ErrPromotionInput, err)
	}
	if isZeroChampion(current) {
		return ChampionDelta{Initial: true, IdentityChanged: true}, nil
	}
	if err := current.Validate(); err != nil {
		return ChampionDelta{}, fmt.Errorf("%w: 当前 champion 非法: %w", core.ErrPromotionInput, err)
	}
	delta := ChampionDelta{IdentityChanged: current.ID != next.ID}
	if current.Version != next.Version {
		delta.VersionChanged = true
		delta.Dimensions = append(delta.Dimensions, DimensionVersion)
	}
	if current.Digest != next.Digest {
		delta.DigestChanged = true
		delta.Dimensions = append(delta.Dimensions, DimensionDigest)
	}
	if current.Generation != next.Generation {
		delta.GenerationChanged = true
		delta.Dimensions = append(delta.Dimensions, DimensionGeneration)
	}
	delta.Degraded = len(delta.Dimensions) > 0
	delta.Equal = !delta.IdentityChanged && !delta.Degraded
	return delta, nil
}

func ChampionSnapshotDigest(revision uint64, entries []ChampionEntry) string {
	sorted := append([]ChampionEntry(nil), entries...)
	sort.Slice(sorted, func(left, right int) bool {
		if sorted[left].Key != sorted[right].Key {
			return sorted[left].Key < sorted[right].Key
		}
		return sorted[left].Champion.ID < sorted[right].Champion.ID
	})
	parts := make([]string, 0, len(sorted)+1)
	parts = append(parts, "revision="+strconv.FormatUint(revision, 10))
	for _, entry := range sorted {
		parts = append(parts, strings.Join([]string{
			entry.Key,
			entry.Champion.ID,
			entry.Champion.Version,
			entry.Champion.Digest,
			entry.Champion.Generation,
		}, entryFieldSeparator))
	}
	return core.PromotionDigest(core.PrefixSnapshot, parts...)
}

func (t *ChampionTable) CommitChampion(expectedRevision uint64, next core.Champion) error {
	if t == nil {
		return fmt.Errorf("%w: 表未初始化", ErrLifecycleChampion)
	}
	if err := next.Validate(); err != nil {
		return fmt.Errorf("%w: 待提交 champion 非法: %w", core.ErrPromotionInput, err)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.Revision != expectedRevision {
		return fmt.Errorf("%w: 期望 revision=%d 实际 revision=%d", core.ErrPromotionConflict, expectedRevision, t.Revision)
	}
	if t.Entries == nil {
		t.Entries = make(map[string]core.Champion, 1)
	}
	current := t.Entries[next.ID]
	if !isZeroChampion(current) {
		if _, err := CompareChampion(current, next); err != nil {
			return fmt.Errorf("%w: 版本比对失败: %w", core.ErrPromotionInput, err)
		}
	}
	t.Entries[next.ID] = next
	t.Revision = expectedRevision + 1
	return nil
}

func (t *ChampionTable) Switch(expectedRevision uint64, next core.Champion) error {
	return t.CommitChampion(expectedRevision, next)
}

func (t *ChampionTable) CurrentRevision() uint64 {
	if t == nil {
		return 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.Revision
}

func (t *ChampionTable) Size() int {
	if t == nil {
		return 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.Entries)
}

func (t *ChampionTable) Lookup(id string) (core.Champion, bool) {
	if t == nil {
		return core.Champion{}, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	champion, ok := t.Entries[strings.TrimSpace(id)]
	return champion, ok
}

func (t *ChampionTable) Snapshot() ChampionSnapshot {
	if t == nil {
		return ChampionSnapshot{}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	entries := t.sortedEntriesLocked()
	return ChampionSnapshot{
		Revision: t.Revision,
		Digest:   ChampionSnapshotDigest(t.Revision, entries),
		Entries:  entries,
	}
}

func (t *ChampionTable) sortedEntriesLocked() []ChampionEntry {
	keys := make([]string, 0, len(t.Entries))
	for key := range t.Entries {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	entries := make([]ChampionEntry, 0, len(keys))
	for _, key := range keys {
		entries = append(entries, ChampionEntry{Key: key, Champion: t.Entries[key]})
	}
	return entries
}

func (t *ChampionTable) Restore(snapshot ChampionSnapshot) error {
	if t == nil {
		return fmt.Errorf("%w: 表未初始化", ErrLifecycleChampion)
	}
	if strings.TrimSpace(snapshot.Digest) == "" {
		return fmt.Errorf("%w: 快照缺少摘要", core.ErrPromotionSnapshot)
	}
	if len(snapshot.Entries) == 0 {
		return fmt.Errorf("%w: 快照缺少条目 revision=%d", core.ErrPromotionSnapshot, snapshot.Revision)
	}
	entries := make(map[string]core.Champion, len(snapshot.Entries))
	for _, entry := range snapshot.Entries {
		key := strings.TrimSpace(entry.Key)
		if key == "" {
			return fmt.Errorf("%w: 快照条目缺少键", core.ErrPromotionSnapshot)
		}
		if entry.Champion.ID != key {
			return fmt.Errorf("%w: 快照键 %q 与 champion 标识 %q 不一致", core.ErrPromotionSnapshot, key, entry.Champion.ID)
		}
		if err := entry.Champion.Validate(); err != nil {
			return fmt.Errorf("%w: 快照条目 %q 非法: %w", core.ErrPromotionSnapshot, key, err)
		}
		if _, duplicated := entries[key]; duplicated {
			return fmt.Errorf("%w: 快照条目重复 %q", core.ErrPromotionSnapshot, key)
		}
		entries[key] = entry.Champion
	}
	actual := ChampionSnapshotDigest(snapshot.Revision, snapshot.Entries)
	if actual != snapshot.Digest {
		return fmt.Errorf("%w: 快照摘要不一致 期望=%s 实际=%s", core.ErrPromotionSnapshot, snapshot.Digest, actual)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.Revision = snapshot.Revision
	t.Entries = entries
	return nil
}

func (t *ChampionTable) Digest() string {
	snapshot := t.Snapshot()
	return snapshot.Digest
}
