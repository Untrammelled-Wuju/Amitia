//go:build e01_01_perf

package capability_test

import (
	"context"
	"errors"
	"sort"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
)

func e0101Log(t *testing.T, format string, args ...any) {
	t.Helper()
	t.Logf("e01-01 "+format, args...)
}

func e0101Sample(t *testing.T, path string, plugins, op int, elapsed time.Duration) {
	t.Helper()
	t.Logf("e01-01-sample path=%s plugins=%d op=%d elapsed_us=%d", path, plugins, op, elapsed.Microseconds())
}

func e0101RunPath(t *testing.T, path string, selector *capability.TaskSelector, plugins, plugin int, ops, warmup int, requireTop1 bool) (int, int, int, int, int) {
	t.Helper()
	ctx := context.Background()
	query := scaleQuery(plugin)
	want := scaleExpected(plugin)
	for attempt := 0; attempt < warmup; attempt++ {
		if _, err := selector.Select(ctx, detailInvocation(), query, 5); err != nil {
			t.Fatalf("%s plugins=%d warmup: %v", path, plugins, err)
		}
	}
	durations := make([]time.Duration, 0, ops)
	indexedCandidates := 0
	boundedFallback := false
	usedIndex := false
	selectedCount := 0
	first := ""
	for attempt := 0; attempt < ops; attempt++ {
		started := time.Now()
		report, err := selector.Select(ctx, detailInvocation(), query, 5)
		elapsed := time.Since(started)
		if err != nil {
			t.Fatalf("%s plugins=%d op=%d: %v", path, plugins, attempt, err)
		}
		if attempt == 0 {
			first = report.SelectedIDs()[0]
			indexedCandidates = report.IndexedCandidates
			boundedFallback = report.BoundedFallback
			usedIndex = report.UsedDescriptorIndex
			selectedCount = len(report.Selected)
		}
		durations = append(durations, elapsed)
		e0101Sample(t, path, plugins, attempt, elapsed)
	}
	sortedDurations := append([]time.Duration(nil), durations...)
	sort.Slice(sortedDurations, func(left, right int) bool { return sortedDurations[left] < sortedDurations[right] })
	p50 := scalePercentile(sortedDurations, 0.50)
	p95 := scalePercentile(sortedDurations, 0.95)
	p99 := scalePercentile(sortedDurations, 0.99)
	max := sortedDurations[len(sortedDurations)-1]
	if requireTop1 && first != want {
		t.Fatalf("%s plugins=%d top1=%s want=%s", path, plugins, first, want)
	}
	e0101Log(t, "%s plugins=%d tools=%d ops=%d warmup=%d p50_us=%d p95_us=%d p99_us=%d max_us=%d top1=%s used_index=%t indexed_candidates=%d selected=%d bounded_fallback=%t",
		path, plugins, plugins*scaleSlots, ops, warmup, p50.Microseconds(), p95.Microseconds(), p99.Microseconds(), max.Microseconds(), first, usedIndex, indexedCandidates, selectedCount, boundedFallback)
	return int(p50.Microseconds()), int(p95.Microseconds()), int(p99.Microseconds()), int(max.Microseconds()), indexedCandidates
}

func TestE0101PlainHotQuery(t *testing.T) {
	for _, plugins := range []int{100, 500, 1000, 2000} {
		registry := scaleRegistry(t, scaleTools(plugins))
		selector := capability.NewTaskSelector(registry, nil)
		e0101RunPath(t, "plain", selector, plugins, plugins/2, 200, 20, true)
	}
}

func TestE0101IndexedControlHotQuery(t *testing.T) {
	plugins := 2000
	registry := scaleRegistry(t, scaleTools(plugins))
	selector := capability.NewTaskSelector(registry, nil).WithDescriptorIndex(registry.DescriptorIndex())
	e0101RunPath(t, "indexed-explicit", selector, plugins, plugins/2, 200, 20, true)
}

func TestE0101BoundedFallbackHotQuery(t *testing.T) {
	for _, plugins := range []int{100, 500, 1000, 2000} {
		registry := scaleRegistry(t, scaleTools(plugins))
		selector := capability.NewTaskSelector(registry, nil)
		ctx := context.Background()
		query := "检索 zqzqxv"
		for attempt := 0; attempt < 20; attempt++ {
			if _, err := selector.Select(ctx, detailInvocation(), query, 5); err != nil {
				t.Fatalf("fallback plugins=%d warmup: %v", plugins, err)
			}
		}
		durations := make([]time.Duration, 0, 200)
		report, err := selector.Select(ctx, detailInvocation(), query, 5)
		if err != nil {
			t.Fatalf("fallback plugins=%d: %v", plugins, err)
		}
		for attempt := 0; attempt < 200; attempt++ {
			started := time.Now()
			report, err = selector.Select(ctx, detailInvocation(), query, 5)
			elapsed := time.Since(started)
			if err != nil {
				t.Fatalf("fallback plugins=%d op=%d: %v", plugins, attempt, err)
			}
			durations = append(durations, elapsed)
			e0101Sample(t, "bounded-fallback", plugins, attempt, elapsed)
		}
		sortedDurations := append([]time.Duration(nil), durations...)
		sort.Slice(sortedDurations, func(left, right int) bool { return sortedDurations[left] < sortedDurations[right] })
		p50 := scalePercentile(sortedDurations, 0.50)
		p95 := scalePercentile(sortedDurations, 0.95)
		p99 := scalePercentile(sortedDurations, 0.99)
		max := sortedDurations[len(sortedDurations)-1]
		e0101Log(t, "bounded-fallback plugins=%d tools=%d ops=200 warmup=20 p50_us=%d p95_us=%d p99_us=%d max_us=%d used_index=%t indexed_candidates=%d selected=%d bounded_fallback=%t",
			plugins, plugins*scaleSlots, p50.Microseconds(), p95.Microseconds(), p99.Microseconds(), max.Microseconds(), report.UsedDescriptorIndex, report.IndexedCandidates, len(report.Selected), report.BoundedFallback)
	}
}

func TestE0101NilDescriptorIndexRejected(t *testing.T) {
	registry := scaleRegistry(t, scaleTools(100))
	selector := capability.NewTaskSelector(registry, nil).WithDescriptorIndex(nil)
	_, err := selector.Select(context.Background(), detailInvocation(), scaleQuery(50), 5)
	if !errors.Is(err, capability.ErrTaskSelectorInvalid) {
		t.Fatalf("nil descriptor index err=%v want ErrTaskSelectorInvalid", err)
	}
	e0101Log(t, "nil_index_err=%s", err)
}
