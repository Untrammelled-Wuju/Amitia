package capability_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
)

const (
	discoveryScaleTier          = 500
	discoveryScaleBaseline      = 100
	discoveryScaleTopK          = 12
	discoveryScaleShared        = 8
	discoveryScaleWidgetLo      = 200
	discoveryScaleWidgetHi      = 261
	discoveryScaleTarget        = 237
	discoveryScaleOffline       = 238
	discoveryScaleTokenSlack    = 8
	discoveryScaleCandidateRoof = 1024
)

func discoveryScaleLog(t *testing.T, format string, args ...any) {
	t.Helper()
	t.Logf("r00a-12 %s", fmt.Sprintf(format, args...))
}

func discoveryScaleID(index int) string {
	return fmt.Sprintf("tool-disc-%05d", index)
}

func discoveryScaleDefs(total int) []capability.ToolDefinition {
	defs := make([]capability.ToolDefinition, 0, total)
	for index := 0; index < total; index++ {
		name := fmt.Sprintf("disc_%05d", index)
		keywords := []string{fmt.Sprintf("marker%05d", index)}
		if index < discoveryScaleShared {
			keywords = append(keywords, "周报", "生成")
		}
		if index >= discoveryScaleWidgetLo && index < discoveryScaleWidgetHi {
			keywords = append(keywords, "widget")
		}
		def := taskGateTool(discoveryScaleID(index), name, keywords...)
		def.InputSchema = json.RawMessage(detailSchemaBody(2, 10, 180, 200))
		defs = append(defs, def)
	}
	return defs
}

func discoveryScaleManager(t *testing.T, defs []capability.ToolDefinition) (*capability.ToolExposureManager, *capability.SchemaStore) {
	t.Helper()
	registry := taskGateRegistry(t, defs...)
	selector := capability.NewTaskSelector(registry, nil).WithDescriptorIndex(registry.DescriptorIndex())
	store := capability.NewSchemaStore(capability.DefaultSchemaTTL)
	index, err := capability.BuildDescriptorIndex(store, defs)
	if err != nil {
		t.Fatalf("BuildDescriptorIndex: %v", err)
	}
	return capability.NewToolExposureManager(registry, nil).WithTaskSelector(selector).WithSchemaSource(index, store), store
}

func TestDiscoveryScale500BoundedSelectionFindsTarget(t *testing.T) {
	ctx := context.Background()
	defs := discoveryScaleDefs(discoveryScaleTier)
	registry := taskGateRegistry(t, defs...)
	selector := capability.NewTaskSelector(registry, nil).WithDescriptorIndex(registry.DescriptorIndex())
	query := fmt.Sprintf("widget marker%05d", discoveryScaleTarget)
	wanted := discoveryScaleID(discoveryScaleTarget)

	report, err := selector.Select(ctx, detailInvocation(), query, discoveryScaleTopK)
	if err != nil {
		t.Fatalf("Select: %v", err)
	}
	if !report.UsedDescriptorIndex {
		t.Fatal("500-tier selection did not use the descriptor index")
	}
	if report.IndexedCandidates <= 0 || report.IndexedCandidates > discoveryScaleCandidateRoof {
		t.Fatalf("indexed candidates=%d want 1..%d", report.IndexedCandidates, discoveryScaleCandidateRoof)
	}
	if len(report.Selected) == 0 || len(report.Selected) > discoveryScaleTopK {
		t.Fatalf("selected=%d want 1..%d", len(report.Selected), discoveryScaleTopK)
	}
	if len(report.Selected) != discoveryScaleTopK {
		t.Fatalf("selected=%d want the full top-k bound %d", len(report.Selected), discoveryScaleTopK)
	}
	if report.Selected[0].Tool.ID != wanted {
		t.Fatalf("top1=%s want %s", report.Selected[0].Tool.ID, wanted)
	}
	if !report.Claimed(wanted) {
		t.Fatalf("target %s missing from selection %v", wanted, report.SelectedIDs())
	}

	manager, store := discoveryScaleManager(t, defs)
	page, err := manager.GetModelToolDetails(ctx, detailInvocation(), capability.DetailRequest{
		Query:  query,
		Limit:  discoveryScaleTopK,
		Budget: 8192,
	})
	if err != nil {
		t.Fatalf("GetModelToolDetails: %v", err)
	}
	if len(page.Views) == 0 || len(page.Views) > discoveryScaleTopK {
		t.Fatalf("views=%d want 1..%d", len(page.Views), discoveryScaleTopK)
	}
	if page.UsedTokens > page.Budget {
		t.Fatalf("used tokens=%d over budget=%d", page.UsedTokens, page.Budget)
	}
	if page.SchemaReads < int64(len(page.Views)) || page.SchemaReads > discoveryScaleTopK {
		t.Fatalf("schema reads page=%d want %d..%d", page.SchemaReads, len(page.Views), discoveryScaleTopK)
	}
	if store.Reads() != page.SchemaReads {
		t.Fatalf("store reads=%d page reads=%d", store.Reads(), page.SchemaReads)
	}
	hit := false
	for _, name := range page.Names() {
		if name == fmt.Sprintf("disc_%05d", discoveryScaleTarget) {
			hit = true
		}
	}
	if !hit {
		t.Fatalf("target tool missing from detail page %v", page.Names())
	}
	discoveryScaleLog(t, "n=500 indexed_candidates=%d selected=%d top1=%s views=%d tokens=%d reads=%d",
		report.IndexedCandidates, len(report.Selected), report.Selected[0].Tool.ID, len(page.Views), page.UsedTokens, page.SchemaReads)
}

func TestDiscoveryScale500SchemaTokensFlatAgainst100(t *testing.T) {
	ctx := context.Background()
	tokens := map[int]int{}
	reads := map[int]int64{}
	views := map[int]int{}
	for _, total := range []int{discoveryScaleBaseline, discoveryScaleTier} {
		manager, _ := discoveryScaleManager(t, discoveryScaleDefs(total))
		page, err := manager.GetModelToolDetails(ctx, detailInvocation(), capability.DetailRequest{
			Query:  "生成周报",
			Limit:  discoveryScaleShared,
			Budget: 8192,
		})
		if err != nil {
			t.Fatalf("N=%d GetModelToolDetails: %v", total, err)
		}
		if len(page.Views) != discoveryScaleShared {
			t.Fatalf("N=%d views=%d want %d", total, len(page.Views), discoveryScaleShared)
		}
		if page.UsedTokens > page.Budget {
			t.Fatalf("N=%d used tokens=%d over budget=%d", total, page.UsedTokens, page.Budget)
		}
		tokens[total] = page.UsedTokens
		reads[total] = page.SchemaReads
		views[total] = len(page.Views)
	}
	drift := tokens[discoveryScaleTier] - tokens[discoveryScaleBaseline]
	if drift < 0 {
		drift = -drift
	}
	if drift > discoveryScaleTokenSlack {
		t.Fatalf("token overhead grew with registry size: n100=%d n500=%d drift=%d slack=%d",
			tokens[discoveryScaleBaseline], tokens[discoveryScaleTier], drift, discoveryScaleTokenSlack)
	}
	if reads[discoveryScaleBaseline] != reads[discoveryScaleTier] {
		t.Fatalf("schema reads grew with registry size: %v", reads)
	}
	discoveryScaleLog(t, "tokens n100=%d n500=%d drift=%d reads=%d views=%d flat=true",
		tokens[discoveryScaleBaseline], tokens[discoveryScaleTier], drift, reads[discoveryScaleTier], views[discoveryScaleTier])
}

func TestDiscoveryScale500HardFilterExcludesDeniedAndOffline(t *testing.T) {
	ctx := context.Background()
	defs := discoveryScaleDefs(discoveryScaleTier)
	wanted := discoveryScaleID(discoveryScaleTarget)
	offlineID := discoveryScaleID(discoveryScaleOffline)
	for index := range defs {
		if defs[index].ID != offlineID {
			continue
		}
		defs[index].State.RuntimeReady = false
		defs[index].State.Health = capability.HealthUnhealthy
	}
	registry := taskGateRegistry(t, defs...)
	selector := capability.NewTaskSelector(registry, nil).
		WithDescriptorIndex(registry.DescriptorIndex()).
		WithGrantResolver(taskGateGrants{denied: map[string]bool{wanted: true}})

	targetQuery := fmt.Sprintf("widget marker%05d", discoveryScaleTarget)
	deniedReport, err := selector.Select(ctx, detailInvocation(), targetQuery, discoveryScaleTopK)
	if err != nil {
		t.Fatalf("Select denied target: %v", err)
	}
	if deniedReport.Claimed(wanted) {
		t.Fatalf("permission-denied tool %s entered selection %v", wanted, deniedReport.SelectedIDs())
	}
	if !taskGateHasReason(deniedReport.Reasons(wanted), capability.ReasonPermissionMissing) {
		t.Fatalf("denied tool reasons=%v want permission_missing", deniedReport.Reasons(wanted))
	}

	offlineQuery := fmt.Sprintf("widget marker%05d", discoveryScaleOffline)
	offlineReport, err := selector.Select(ctx, detailInvocation(), offlineQuery, discoveryScaleTopK)
	if err != nil {
		t.Fatalf("Select offline tool: %v", err)
	}
	if offlineReport.Claimed(offlineID) {
		t.Fatalf("offline tool %s entered selection %v", offlineID, offlineReport.SelectedIDs())
	}
	offlineReasons := offlineReport.Reasons(offlineID)
	if !taskGateHasReason(offlineReasons, capability.ReasonRuntimeNotReady) && !taskGateHasReason(offlineReasons, capability.ReasonHealthUnavailable) {
		t.Fatalf("offline tool reasons=%v want runtime_not_ready or health_unavailable", offlineReasons)
	}
	discoveryScaleLog(t, "n=500 denied=%s reason=permission_missing offline=%s reasons=%v excluded=true",
		wanted, offlineID, offlineReasons)
}
