package routecache

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
)

var (
	ErrRouteCacheLoaderMissing   = errors.New("routecache: graph loader missing")
	ErrRouteCacheSnapshotMissing = errors.New("routecache: binding snapshot missing")
	ErrRouteCacheRevisionStale   = errors.New("routecache: binding snapshot revision is no longer served")
)

type GraphLoader func() (plugincontract.ServiceGraphResolution, error)

type Stats struct {
	Revision     uint64
	GraphLoads   int
	Hits         int
	Misses       int
	Invalidated  int
	Evicted      int
	Computations int
	Entries      int
	// Unverified 表示最近一次 Apply/Reconcile 无法用当前快照证实缓存内容，
	// 缓存进入「待核实」而不是被静默清空重建。
	Unverified bool
}

// ReconcileReport 描述一次以权威绑定快照为准的缓存对账结果。
type ReconcileReport struct {
	Revision    uint64
	Kept        int
	Invalidated int
	Drifted     []string
	Unverified  bool
}

type generation struct {
	revision uint64
	graph    plugincontract.ServiceGraphResolution
	loaded   bool
}

type cacheEntry struct {
	revision uint64
	value    plugincontract.ProviderCandidates
}

type Cache struct {
	mu         sync.Mutex
	loader     GraphLoader
	current    generation
	previous   generation
	history    bool
	unverified bool
	entries    map[string]cacheEntry
	stats      Stats
}

func New(loader GraphLoader) *Cache {
	return &Cache{loader: loader, entries: make(map[string]cacheEntry)}
}

func (c *Cache) Stats() Stats {
	if c == nil {
		return Stats{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.snapshotStatsLocked()
}

func (c *Cache) Lookup(
	snapshot *plugincontract.BindingSnapshot,
	request plugincontract.BindingRequest,
	serviceID string,
) (plugincontract.ProviderCandidates, error) {
	if c == nil {
		return plugincontract.ProviderCandidates{}, ErrRouteCacheLoaderMissing
	}
	if snapshot == nil {
		return plugincontract.ProviderCandidates{}, ErrRouteCacheSnapshotMissing
	}
	service := strings.TrimSpace(serviceID)
	if service == "" {
		return plugincontract.ProviderCandidates{}, &plugincontract.BindingInvalidError{
			Field:  "serviceId",
			Value:  serviceID,
			Reason: "must not be empty",
		}
	}
	revision := snapshot.Revision()
	key := cacheKey(revision, request, service)

	c.mu.Lock()
	defer c.mu.Unlock()
	graph, err := c.graphForRevisionLocked(revision)
	if err != nil {
		return plugincontract.ProviderCandidates{}, err
	}
	if !graph.Valid() {
		// 图已被权威标记为无效：即使缓存命中也不得服务，避免用旧选择冒充有效路由。
		return plugincontract.ProviderCandidates{}, &plugincontract.ServiceGraphInvalidError{Issues: append([]plugincontract.ServiceGraphIssue(nil), graph.Issues...)}
	}
	if cached, ok := c.entries[key]; ok {
		if !c.selectedMatchesSnapshotLocked(snapshot, request, cached.value) {
			// 缓存里选中的 provider 已不在权威快照中：这是陈旧路由，必须失效
			// 重算，绝不把旧选择继续当作当前 champion。
			delete(c.entries, key)
			c.stats.Invalidated++
		} else {
			c.stats.Hits++
			return cloneCandidates(cached.value), nil
		}
	}
	c.stats.Misses++
	c.stats.Computations++
	candidates, err := plugincontract.SelectProviderCandidates(graph, snapshot, request, service)
	if err != nil {
		return plugincontract.ProviderCandidates{}, err
	}
	stored := cloneCandidates(candidates)
	c.entries[key] = cacheEntry{revision: revision, value: stored}
	return cloneCandidates(stored), nil
}

// selectedMatchesSnapshotLocked 回读权威快照，确认缓存选中的 provider 仍被
// 绑定。快照解析失败或选中 provider 已失配都视为陈旧路由（false）。
func (c *Cache) selectedMatchesSnapshotLocked(
	snapshot *plugincontract.BindingSnapshot,
	request plugincontract.BindingRequest,
	candidates plugincontract.ProviderCandidates,
) bool {
	if snapshot == nil {
		return false
	}
	bound, err := snapshot.Resolve(request)
	if err != nil {
		return false
	}
	selected := strings.TrimSpace(candidates.Selected.ProviderID)
	if selected == "" {
		return false
	}
	return bound.Binding.ProviderID == selected
}

func (c *Cache) Apply(
	previous []plugincontract.ProviderBinding,
	next []plugincontract.ProviderBinding,
	snapshot *plugincontract.BindingSnapshot,
	resolution plugincontract.ServiceGraphResolution,
) Stats {
	if c == nil {
		return Stats{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if snapshot == nil {
		evicted := len(c.entries)
		c.entries = make(map[string]cacheEntry)
		c.stats.Evicted += evicted
		return c.snapshotStatsLocked()
	}
	revision := snapshot.Revision()
	if c.current.loaded && revision < c.current.revision {
		return c.snapshotStatsLocked()
	}
	if c.current.loaded {
		c.previous = c.current
		c.history = true
	}
	c.current = generation{revision: revision, graph: resolution, loaded: true}
	c.stats.GraphLoads++
	invalidated := 0
	if resolution.Valid() {
		diff := plugincontract.DiffProviderBindings(previous, next)
		affected := affectedServices(diff)
		carried := make(map[string]cacheEntry, len(c.entries))
		for key, cached := range c.entries {
			if cached.revision != c.previous.revision {
				carried[key] = cached
				continue
			}
			service := keyService(key)
			if _, hit := affected[service]; hit {
				invalidated++
				continue
			}
			carried[cacheKey(revision, requestFromKey(key), service)] = cacheEntry{revision: revision, value: cached.value}
		}
		c.entries = carried
		c.unverified = false
	} else {
		// 图暂时不可用不代表缓存内容失效：保留最近一次已验证条目并置「待核实」，
		// 由调用方在快照恢复后重新对账，绝不静默全量重建。
		c.unverified = true
	}
	c.stats.Invalidated += invalidated
	c.pruneLocked()
	return c.snapshotStatsLocked()
}

// Reconcile 以权威绑定快照为准对账缓存：只失效「选中 provider 已不在快照里」
// 的陈旧路由，其余条目原样保留并按新 revision 重键；快照 revision 与缓存
// current/previous 都不一致时置 Unverified（待核实），不静默全量重建。
// resolution 仅用于判断图是否可用于重算，不参与已有条目的携带判定。
func (c *Cache) Reconcile(
	snapshot *plugincontract.BindingSnapshot,
	resolution plugincontract.ServiceGraphResolution,
) ReconcileReport {
	if c == nil {
		return ReconcileReport{Unverified: true}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if snapshot == nil {
		c.unverified = true
		return ReconcileReport{Unverified: true}
	}
	revision := snapshot.Revision()
	report := ReconcileReport{Revision: revision}
	if c.current.loaded && revision < c.current.revision {
		// 快照比缓存更旧：不能回退 current，整体标记待核实。
		c.unverified = true
		report.Unverified = true
		return report
	}
	carried := make(map[string]cacheEntry, len(c.entries))
	for key, cached := range c.entries {
		service := keyService(key)
		request := requestFromKey(key)
		if cached.revision != c.current.revision && c.current.loaded {
			// 非当前代的条目无法用当前快照证实，先保留并计入待核实。
			carried[key] = cached
			report.Unverified = true
			continue
		}
		if !c.selectedMatchesSnapshotLocked(snapshot, request, cached.value) {
			report.Invalidated++
			report.Drifted = append(report.Drifted, service)
			continue
		}
		carried[cacheKey(revision, request, service)] = cacheEntry{revision: revision, value: cached.value}
		report.Kept++
	}
	if c.current.loaded && revision != c.current.revision {
		// revision 跃变但条目已逐条对照快照验证：记录待核实一次，不做全量重建。
		report.Unverified = true
		c.unverified = true
	} else if !resolution.Valid() {
		report.Unverified = true
		c.unverified = true
	} else {
		c.unverified = false
	}
	if c.current.loaded {
		c.previous = c.current
		c.history = true
	}
	c.current = generation{revision: revision, graph: resolution, loaded: true}
	c.stats.GraphLoads++
	c.entries = carried
	c.pruneLocked()
	return report
}

func (c *Cache) Reset() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stats.Evicted += len(c.entries)
	c.entries = make(map[string]cacheEntry)
	c.current = generation{}
	c.previous = generation{}
	c.history = false
	c.unverified = false
}

func (c *Cache) graphForRevisionLocked(revision uint64) (plugincontract.ServiceGraphResolution, error) {
	if c.current.loaded && c.current.revision == revision {
		return c.current.graph, nil
	}
	if c.history && c.previous.loaded && c.previous.revision == revision {
		return c.previous.graph, nil
	}
	if c.history && revision < c.current.revision {
		return plugincontract.ServiceGraphResolution{}, fmt.Errorf(
			"%w: request revision %d current revision %d previous revision %d",
			ErrRouteCacheRevisionStale, revision, c.current.revision, c.previous.revision,
		)
	}
	if c.loader == nil {
		return plugincontract.ServiceGraphResolution{}, ErrRouteCacheLoaderMissing
	}
	resolution, err := c.loader()
	if err != nil {
		return plugincontract.ServiceGraphResolution{}, fmt.Errorf("routecache: load service graph: %w", err)
	}
	if c.current.loaded {
		c.previous = c.current
		c.history = true
	}
	c.current = generation{revision: revision, graph: resolution, loaded: true}
	c.stats.GraphLoads++
	c.pruneLocked()
	return resolution, nil
}

func (c *Cache) pruneLocked() {
	floor := c.current.revision
	if c.history {
		floor = c.previous.revision
	}
	for key, cached := range c.entries {
		if cached.revision < floor {
			delete(c.entries, key)
			c.stats.Evicted++
		}
	}
}

func (c *Cache) snapshotStatsLocked() Stats {
	stats := c.stats
	stats.Revision = c.current.revision
	stats.Entries = len(c.entries)
	stats.Unverified = c.unverified
	return stats
}

func affectedServices(diff plugincontract.ProviderBindingDiff) map[string]struct{} {
	affected := make(map[string]struct{}, diff.Touched())
	for _, binding := range diff.Added {
		affected[binding.ServiceID] = struct{}{}
	}
	for _, binding := range diff.Removed {
		affected[binding.ServiceID] = struct{}{}
	}
	for _, change := range diff.Changed {
		affected[change.Binding.ServiceID] = struct{}{}
	}
	return affected
}

func cacheKey(revision uint64, request plugincontract.BindingRequest, serviceID string) string {
	return fmt.Sprintf("%d\x00%s\x00%s\x00%s\x00%s",
		revision,
		strings.TrimSpace(request.CapabilityID),
		strings.TrimSpace(request.SpaceID),
		strings.TrimSpace(request.DeviceID),
		serviceID,
	)
}

func keyService(key string) string {
	index := strings.LastIndex(key, "\x00")
	if index < 0 {
		return ""
	}
	return key[index+1:]
}

func requestFromKey(key string) plugincontract.BindingRequest {
	parts := strings.Split(key, "\x00")
	if len(parts) != 5 {
		return plugincontract.BindingRequest{}
	}
	return plugincontract.BindingRequest{CapabilityID: parts[1], SpaceID: parts[2], DeviceID: parts[3]}
}

func cloneCandidates(candidates plugincontract.ProviderCandidates) plugincontract.ProviderCandidates {
	cloned := candidates
	cloned.Candidates = cloneDescriptors(candidates.Candidates)
	cloned.Selected = cloneDescriptor(candidates.Selected)
	cloned.Trail = append([]string(nil), candidates.Trail...)
	return cloned
}

func cloneDescriptors(descriptors []plugincontract.ServiceDescriptor) []plugincontract.ServiceDescriptor {
	if descriptors == nil {
		return nil
	}
	cloned := make([]plugincontract.ServiceDescriptor, len(descriptors))
	for index, descriptor := range descriptors {
		cloned[index] = cloneDescriptor(descriptor)
	}
	return cloned
}

func cloneDescriptor(descriptor plugincontract.ServiceDescriptor) plugincontract.ServiceDescriptor {
	cloned := descriptor
	cloned.Scopes = append([]plugincontract.ServiceScope(nil), descriptor.Scopes...)
	return cloned
}
