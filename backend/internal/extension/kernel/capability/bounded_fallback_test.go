package capability_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
)

const (
	boundedFallbackRoof = 512
	boundedFallbackN    = 2000
)

func boundedFallbackLog(t *testing.T, format string, args ...any) {
	t.Helper()
	t.Logf("r08-01 "+format, args...)
}

func boundedFallbackInvocation() capability.ToolInvocationContext {
	return capability.ToolInvocationContext{InvocationID: "inv-bounded", SpaceID: "space-bounded"}
}

func boundedFallbackTool(id string, name string, description string, keywords ...string) capability.ToolDefinition {
	def := taskGateTool(id, name, keywords...)
	def.Description = description
	def.Metadata["domains"] = []any{"document"}
	def.InputSchema = json.RawMessage(detailSchemaBody(2, 10, 180, 200))
	return def
}

func boundedFallbackDefs(total int) []capability.ToolDefinition {
	defs := make([]capability.ToolDefinition, 0, total)
	for index := 0; index < total; index++ {
		defs = append(defs, boundedFallbackTool(
			fmt.Sprintf("tool-bounded-%05d", index),
			fmt.Sprintf("svc_%05d", index),
			fmt.Sprintf("通用服务 %d", index),
		))
	}
	return defs
}

func boundedFallbackIndex(t *testing.T, defs []capability.ToolDefinition) (*capability.SchemaStore, *capability.DescriptorIndex) {
	t.Helper()
	store := capability.NewSchemaStore(capability.DefaultSchemaTTL)
	index, err := capability.BuildDescriptorIndex(store, defs)
	if err != nil {
		t.Fatalf("BuildDescriptorIndex: %v", err)
	}
	return store, index
}

func boundedFallbackContains(ids []string, want string) bool {
	for _, id := range ids {
		if id == want {
			return true
		}
	}
	return false
}

func TestNoHitFallbackHydrationStaysBounded(t *testing.T) {
	ctx := context.Background()
	query := "处理文档"
	type sample struct {
		selected int
		indexed  int
		hydrated int
		reads    int64
	}
	sizes := []int{100, 500, 1000, boundedFallbackN}
	samples := map[int]sample{}
	for _, total := range sizes {
		defs := boundedFallbackDefs(total)
		store, index := boundedFallbackIndex(t, defs)
		registry := taskGateRegistry(t, defs...)
		selector := capability.NewTaskSelector(registry, nil).WithDescriptorIndex(index)
		readBefore := store.Reads()
		report, err := selector.Select(ctx, boundedFallbackInvocation(), query, 0)
		if err != nil {
			t.Fatalf("N=%d Select: %v", total, err)
		}
		if store.Reads() != readBefore {
			t.Fatalf("N=%d selection hydrated schemas during candidate construction: %d -> %d", total, readBefore, store.Reads())
		}
		if !report.BoundedFallback {
			t.Fatalf("N=%d no-hit did not declare bounded fallback", total)
		}
		if len(report.Selected) > boundedFallbackRoof {
			t.Fatalf("N=%d selected=%d over roof=%d", total, len(report.Selected), boundedFallbackRoof)
		}
		views, err := index.Hydrate(ctx, store, report.SelectedIDs(), capability.HydrateOptions{RequireFresh: true})
		if err != nil {
			t.Fatalf("N=%d Hydrate: %v", total, err)
		}
		reads := store.Reads() - readBefore
		if reads != int64(len(views)) {
			t.Fatalf("N=%d hydrate reads=%d views=%d", total, reads, len(views))
		}
		if reads > boundedFallbackRoof {
			t.Fatalf("N=%d hydrate reads=%d over roof=%d", total, reads, boundedFallbackRoof)
		}
		samples[total] = sample{selected: len(report.Selected), indexed: report.IndexedCandidates, hydrated: len(views), reads: reads}
	}
	base := samples[sizes[0]].reads
	for _, total := range sizes {
		if samples[total].reads != base {
			t.Fatalf("hydrate reads grew with registry size: n%d=%d baseline=%d", total, samples[total].reads, base)
		}
		if samples[total].selected >= total {
			t.Fatalf("n=%d fallback returned registry-size candidates: %d", total, samples[total].selected)
		}
	}
	boundedFallbackLog(t, "no_hit_domain_query n=%v selected=%d indexed=%d hydrated=%d schema_reads=%d flat=true",
		sizes, samples[boundedFallbackN].selected, samples[boundedFallbackN].indexed, samples[boundedFallbackN].hydrated, samples[boundedFallbackN].reads)

	emptyDefs := boundedFallbackDefs(boundedFallbackN)
	emptyStore, emptyIndex := boundedFallbackIndex(t, emptyDefs)
	emptyRegistry := taskGateRegistry(t, emptyDefs...)
	emptySelector := capability.NewTaskSelector(emptyRegistry, nil).WithDescriptorIndex(emptyIndex)
	before := emptyStore.Reads()
	emptyReport, err := emptySelector.Select(ctx, boundedFallbackInvocation(), "zzqqxxvv", 12)
	if err != nil {
		t.Fatalf("empty Select: %v", err)
	}
	if len(emptyReport.Selected) != 0 || len(emptyReport.Rejected) != 0 {
		t.Fatalf("empty no-hit selected=%v rejected=%d", emptyReport.SelectedIDs(), len(emptyReport.Rejected))
	}
	if !emptyReport.BoundedFallback {
		t.Fatal("empty no-hit did not declare bounded fallback")
	}
	if emptyStore.Reads() != before {
		t.Fatalf("empty no-hit touched schema store: %d -> %d", before, emptyStore.Reads())
	}
	boundedFallbackLog(t, "no_hit_empty n=%d selected=0 hydrated=0 schema_reads=0 explicit_empty=true", boundedFallbackN)
}

func TestNoHitChineseFuzzyQueryStillFindsNicheTool(t *testing.T) {
	ctx := context.Background()
	defs := boundedFallbackDefs(boundedFallbackN)
	nicheID := "tool-niche-weekly"
	niche := boundedFallbackTool(nicheID, "weekly_report_assistant", "每周汇总并整理汇报材料，输出结构化进展")
	defs = append(defs, niche)
	store, index := boundedFallbackIndex(t, defs)
	registry := taskGateRegistry(t, defs...)
	selector := capability.NewTaskSelector(registry, nil).WithDescriptorIndex(index)
	query := "周报"
	if hits := index.SearchCandidates(query, 64); boundedFallbackContains(hits, nicheID) {
		t.Fatalf("fixture premise broken: bigram index hit %v for cross-boundary query %q", hits, query)
	}
	report, err := selector.Select(ctx, boundedFallbackInvocation(), query, 12)
	if err != nil {
		t.Fatalf("Select: %v", err)
	}
	if !report.Claimed(nicheID) {
		t.Fatalf("Chinese fuzzy query lost niche tool: selected=%v", report.SelectedIDs())
	}
	if !report.BoundedFallback {
		t.Fatal("fuzzy query did not use bounded fallback")
	}
	if len(report.Selected) > boundedFallbackRoof {
		t.Fatalf("selected=%d over roof=%d", len(report.Selected), boundedFallbackRoof)
	}
	if store.Reads() != 0 {
		t.Fatalf("selection touched schema store: reads=%d", store.Reads())
	}
	boundedFallbackLog(t, "chinese_fuzzy n=%d query=%s selected=%d top1=%s schema_reads=0", boundedFallbackN, query, len(report.Selected), report.Selected[0].Tool.ID)
}

func TestNoHitDisabledToolLeavesBoundedFallback(t *testing.T) {
	ctx := context.Background()
	defs := boundedFallbackDefs(50)
	nicheID := "tool-niche-weekly"
	defs = append(defs, boundedFallbackTool(nicheID, "weekly_report_assistant", "每周汇总并整理汇报材料，输出结构化进展"))
	registry := taskGateRegistry(t, defs...)
	selector := capability.NewTaskSelector(registry, nil).WithDescriptorIndex(registry.DescriptorIndex())
	query := "周报"
	before, err := selector.Select(ctx, boundedFallbackInvocation(), query, 12)
	if err != nil {
		t.Fatalf("before disable: %v", err)
	}
	if !before.Claimed(nicheID) {
		t.Fatalf("fixture premise broken: niche not found before disable: %v", before.SelectedIDs())
	}
	if err := registry.SetEnabled(ctx, nicheID, false); err != nil {
		t.Fatalf("SetEnabled: %v", err)
	}
	for _, candidates := range [][]string{
		registry.DescriptorIndex().SearchCandidates("每周汇报", 64),
		registry.DescriptorIndex().SummaryCandidates("周报", 64),
		registry.DescriptorIndex().DomainCandidates(capability.TaskDomainDocument, 64),
	} {
		if boundedFallbackContains(candidates, nicheID) {
			t.Fatal("disabled tool remained in candidate index")
		}
	}
	after, err := selector.Select(ctx, boundedFallbackInvocation(), query, 12)
	if err != nil {
		t.Fatalf("after disable: %v", err)
	}
	if after.Claimed(nicheID) {
		t.Fatalf("disabled tool entered model list: %v", after.SelectedIDs())
	}
	boundedFallbackLog(t, "disabled selected_before=%d selected_after=%d index_absent=true", len(before.Selected), len(after.Selected))
}

func TestNoHitRegisterUnregisterAndExactAlias(t *testing.T) {
	ctx := context.Background()
	registry := taskGateRegistry(t, boundedFallbackDefs(50)...)
	selector := capability.NewTaskSelector(registry, nil).
		WithDescriptorIndex(registry.DescriptorIndex()).
		WithExactRoutes(registry.ExactRoutes())
	nicheID := "tool-niche-weekly"
	niche := boundedFallbackTool(nicheID, "weekly_report_assistant", "每周汇总并整理汇报材料，输出结构化进展")
	niche.Metadata["aliases"] = []string{"打开报表中心"}
	if err := registry.Register(ctx, niche); err != nil {
		t.Fatalf("Register: %v", err)
	}
	fuzzy, err := selector.Select(ctx, boundedFallbackInvocation(), "周报", 12)
	if err != nil {
		t.Fatalf("fuzzy: %v", err)
	}
	if !fuzzy.Claimed(nicheID) {
		t.Fatalf("registered niche tool not reachable through fuzzy fallback: %v", fuzzy.SelectedIDs())
	}
	exact, err := selector.Select(ctx, boundedFallbackInvocation(), "打开报表中心", 5)
	if err != nil {
		t.Fatalf("exact: %v", err)
	}
	if !exact.Claimed(nicheID) || exact.Strategy.Version != capability.ExactRouteVersion {
		t.Fatalf("exact alias regressed: selected=%v strategy=%q", exact.SelectedIDs(), exact.Strategy.Version)
	}
	if err := registry.Unregister(ctx, nicheID); err != nil {
		t.Fatalf("Unregister: %v", err)
	}
	afterFuzzy, err := selector.Select(ctx, boundedFallbackInvocation(), "周报", 12)
	if err != nil {
		t.Fatalf("after unregister fuzzy: %v", err)
	}
	if afterFuzzy.Claimed(nicheID) {
		t.Fatalf("unregistered tool survived fuzzy fallback: %v", afterFuzzy.SelectedIDs())
	}
	afterExact, err := selector.Select(ctx, boundedFallbackInvocation(), "打开报表中心", 5)
	if err != nil {
		t.Fatalf("after unregister exact: %v", err)
	}
	if afterExact.Claimed(nicheID) || afterExact.Strategy.Version == capability.ExactRouteVersion {
		t.Fatalf("unregistered exact route survived: selected=%v strategy=%q", afterExact.SelectedIDs(), afterExact.Strategy.Version)
	}
	boundedFallbackLog(t, "change register=fuzzy+exact_reachable unregister=fuzzy_gone exact_gone=true")
}

func TestNoHitGrantAndScopeFilteredBeforeHydration(t *testing.T) {
	ctx := context.Background()
	deniedID := "tool-niche-denied"
	allowedID := "tool-niche-allowed"
	foreignID := "tool-niche-foreign"
	description := "每周汇总并整理汇报材料，输出结构化进展"
	defs := boundedFallbackDefs(50)
	defs = append(defs,
		boundedFallbackTool(deniedID, "weekly_report_denied", description),
		boundedFallbackTool(allowedID, "weekly_report_allowed", description),
		boundedFallbackTool(foreignID, "weekly_report_foreign", description),
	)
	defs[len(defs)-2].Scope = capability.ScopeRule{Type: "conversation", ID: "conv-mine"}
	defs[len(defs)-3].Scope = capability.ScopeRule{Type: "conversation", ID: "conv-mine"}
	defs[len(defs)-1].Scope = capability.ScopeRule{Type: "conversation", ID: "conv-other"}
	store, index := boundedFallbackIndex(t, defs)
	registry := taskGateRegistry(t, defs...)
	invocation := capability.ToolInvocationContext{InvocationID: "inv-bounded-auth", SpaceID: "space-bounded", ConversationID: "conv-mine"}
	selector := capability.NewTaskSelector(registry, nil).
		WithDescriptorIndex(index).
		WithGrantResolver(taskGateGrants{denied: map[string]bool{deniedID: true}})
	readBefore := store.Reads()
	report, err := selector.Select(ctx, invocation, "周报", 12)
	if err != nil {
		t.Fatalf("Select: %v", err)
	}
	if store.Reads() != readBefore {
		t.Fatalf("permission filtering touched schema store: %d -> %d", readBefore, store.Reads())
	}
	if !report.Claimed(allowedID) {
		t.Fatalf("authorized niche tool was filtered out: %v", report.SelectedIDs())
	}
	if report.Claimed(deniedID) {
		t.Fatalf("grant-denied tool entered model list: %v", report.SelectedIDs())
	}
	if !taskGateHasReason(report.Reasons(deniedID), capability.ReasonPermissionMissing) {
		t.Fatalf("denied reasons=%v want permission_missing", report.Reasons(deniedID))
	}
	if report.Claimed(foreignID) {
		t.Fatalf("cross-scope tool entered model list: %v", report.SelectedIDs())
	}
	if !taskGateHasReason(report.Reasons(foreignID), capability.ReasonScopeDenied) {
		t.Fatalf("foreign reasons=%v want scope_denied", report.Reasons(foreignID))
	}
	manager := capability.NewToolExposureManager(registry, nil).WithTaskSelector(selector).WithSchemaSource(index, store)
	page, err := manager.GetModelToolDetails(ctx, invocation, capability.DetailRequest{Query: "周报", Limit: 8, Budget: 8192})
	if err != nil {
		t.Fatalf("GetModelToolDetails: %v", err)
	}
	if boundedFallbackContains(page.Selected, deniedID) || boundedFallbackContains(page.Selected, foreignID) {
		t.Fatalf("rejected tools were hydrated: %v", page.Selected)
	}
	if page.SchemaReads != int64(len(page.Views)) {
		t.Fatalf("schema reads=%d views=%d", page.SchemaReads, len(page.Views))
	}
	boundedFallbackLog(t, "auth selected=%d views=%d hydrated=%d denied_absent=true scope_absent=true schema_reads=%d",
		len(report.Selected), len(page.Views), len(page.Selected), page.SchemaReads)
}
