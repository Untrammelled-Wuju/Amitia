package capability_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
)

const (
	schemaBudgetSharedGroup = 8
	schemaBudgetWidgetGroup = 40
	schemaBudgetPageSize    = 8
	schemaBudgetNicheID     = "tool-sb-zz-niche"
	schemaBudgetNicheName   = "niche_archive_7f3a"
	schemaBudgetNicheMarker = "marker-niche-7f3a"
	schemaBudgetDomainQuery = "文档"
	schemaBudgetEmptyQuery  = "zzqqxxvv"
	schemaBudgetNormalQuery = "生成周报"
	schemaBudgetWidgetQuery = "widget"
	schemaBudgetNicheQuery  = schemaBudgetWidgetQuery + " " + schemaBudgetNicheMarker
)

func schemaBudgetLog(t *testing.T, format string, args ...any) {
	t.Helper()
	t.Logf("r08-02 "+format, args...)
}

func schemaBudgetTool(id, name string, keywords ...string) capability.ToolDefinition {
	def := taskGateTool(id, name, keywords...)
	def.Metadata["domains"] = []any{"document"}
	def.InputSchema = json.RawMessage(detailSchemaBody(2, 10, 180, 200))
	return def
}

func schemaBudgetDefs(total int) []capability.ToolDefinition {
	defs := make([]capability.ToolDefinition, 0, total+1)
	for index := 0; index < total; index++ {
		id := fmt.Sprintf("tool-sb-%05d", index)
		keywords := []string{}
		switch {
		case index < schemaBudgetSharedGroup:
			keywords = []string{"周报", "生成"}
		case index >= total-schemaBudgetWidgetGroup:
			keywords = []string{schemaBudgetWidgetQuery}
		}
		defs = append(defs, schemaBudgetTool(id, fmt.Sprintf("svc_%05d", index), keywords...))
	}
	defs = append(defs, schemaBudgetTool(schemaBudgetNicheID, schemaBudgetNicheName, schemaBudgetWidgetQuery, schemaBudgetNicheMarker))
	return defs
}

func schemaBudgetManager(t *testing.T, defs []capability.ToolDefinition) (*capability.ToolExposureManager, *capability.SchemaStore, *capability.DescriptorIndex) {
	t.Helper()
	registry := taskGateRegistry(t, defs...)
	store := capability.NewSchemaStore(capability.DefaultSchemaTTL)
	index, err := capability.BuildDescriptorIndex(store, defs)
	if err != nil {
		t.Fatalf("BuildDescriptorIndex: %v", err)
	}
	selector := capability.NewTaskSelector(registry, nil).WithDescriptorIndex(index)
	return capability.NewToolExposureManager(registry, nil).WithTaskSelector(selector).WithSchemaSource(index, store), store, index
}

func schemaBudgetPage(t *testing.T, manager *capability.ToolExposureManager, request capability.DetailRequest) capability.DetailPage {
	t.Helper()
	page, err := manager.GetModelToolDetails(context.Background(), detailInvocation(), request)
	if err != nil {
		t.Fatalf("GetModelToolDetails query=%q: %v", request.Query, err)
	}
	return page
}

func schemaBudgetSelected(page capability.DetailPage, id string) bool {
	for _, selected := range page.Selected {
		if selected == id {
			return true
		}
	}
	return false
}

func TestSchemaBudgetScaleMatrixNormalAndNoMatch(t *testing.T) {
	ctx := context.Background()
	sizes := []int{100, 500, 1000, 2000}
	type sample struct {
		indexLen         int
		normalReads      int64
		normalTokens     int
		domainReads      int64
		domainTokens     int
		emptyReads       int64
		nicheReads       int64
		nicheTokens      int
		indexRevision    uint64
		normalSelected   int
		widgetCandidates int
	}
	samples := map[int]sample{}
	for _, total := range sizes {
		defs := schemaBudgetDefs(total)
		manager, store, index := schemaBudgetManager(t, defs)
		if index.Len() != total+1 {
			t.Fatalf("N=%d index len=%d want %d", total, index.Len(), total+1)
		}

		readBefore := store.Reads()
		normal := schemaBudgetPage(t, manager, capability.DetailRequest{
			Query:  schemaBudgetNormalQuery,
			Limit:  capability.MaxDetailTopK,
			Budget: capability.DefaultSchemaTokenBudget,
		})
		normalReads := store.Reads() - readBefore
		if len(normal.Views) == 0 || len(normal.Views) > capability.MaxDetailTopK {
			t.Fatalf("N=%d normal views=%d want 1..%d", total, len(normal.Views), capability.MaxDetailTopK)
		}
		if normal.SchemaReads != normalReads || normalReads < int64(len(normal.Views)) || normalReads > capability.MaxDetailTopK {
			t.Fatalf("N=%d normal reads=%d delta=%d views=%d", total, normal.SchemaReads, normalReads, len(normal.Views))
		}
		if normal.UsedTokens > normal.Budget {
			t.Fatalf("N=%d normal tokens=%d over budget=%d", total, normal.UsedTokens, normal.Budget)
		}
		if normal.IndexedCandidates != schemaBudgetSharedGroup || normal.CandidateCount != schemaBudgetSharedGroup {
			t.Fatalf("N=%d normal candidates indexed=%d selected=%d want %d/%d", total, normal.IndexedCandidates, normal.CandidateCount, schemaBudgetSharedGroup, schemaBudgetSharedGroup)
		}
		if normal.IndexRevision != index.Revision() {
			t.Fatalf("N=%d normal index revision=%d want %d", total, normal.IndexRevision, index.Revision())
		}

		readBefore = store.Reads()
		domain := schemaBudgetPage(t, manager, capability.DetailRequest{
			Query:  schemaBudgetDomainQuery,
			Limit:  capability.MaxDetailTopK,
			Budget: capability.DefaultSchemaTokenBudget,
		})
		domainReads := store.Reads() - readBefore
		if len(domain.Views) > capability.MaxDetailTopK || domain.SchemaReads != domainReads || domainReads < int64(len(domain.Views)) || domainReads > capability.MaxDetailTopK {
			t.Fatalf("N=%d domain no-hit views=%d reads=%d delta=%d over bound", total, len(domain.Views), domainReads, domain.SchemaReads)
		}
		if domain.UsedTokens > domain.Budget {
			t.Fatalf("N=%d domain tokens=%d over budget=%d", total, domain.UsedTokens, domain.Budget)
		}
		if domain.IndexedCandidates <= 0 || domain.IndexedCandidates > 1024 {
			t.Fatalf("N=%d domain indexed candidates=%d want 1..1024", total, domain.IndexedCandidates)
		}
		if domain.IndexRevision != index.Revision() {
			t.Fatalf("N=%d domain index revision=%d want %d", total, domain.IndexRevision, index.Revision())
		}

		readBefore = store.Reads()
		empty := schemaBudgetPage(t, manager, capability.DetailRequest{
			Query:  schemaBudgetEmptyQuery,
			Limit:  capability.MaxDetailTopK,
			Budget: capability.DefaultSchemaTokenBudget,
		})
		emptyReads := store.Reads() - readBefore
		if len(empty.Views) != 0 || len(empty.Selected) != 0 || emptyReads != 0 || empty.SchemaReads != 0 {
			t.Fatalf("N=%d empty no-hit hydrated: views=%d selected=%d reads=%d", total, len(empty.Views), len(empty.Selected), emptyReads)
		}

		readBefore = store.Reads()
		niche := schemaBudgetPage(t, manager, capability.DetailRequest{
			Query:  schemaBudgetNicheQuery,
			Limit:  capability.MaxDetailTopK,
			Budget: capability.DefaultSchemaTokenBudget,
		})
		nicheReads := store.Reads() - readBefore
		if !schemaBudgetSelected(niche, schemaBudgetNicheID) {
			t.Fatalf("N=%d niche tool missing from page %v", total, niche.Selected)
		}
		if niche.SchemaReads != nicheReads || nicheReads < int64(len(niche.Views)) || nicheReads > capability.MaxDetailTopK {
			t.Fatalf("N=%d niche reads=%d delta=%d views=%d", total, niche.SchemaReads, nicheReads, len(niche.Views))
		}
		if niche.UsedTokens > niche.Budget {
			t.Fatalf("N=%d niche tokens=%d over budget=%d", total, niche.UsedTokens, niche.Budget)
		}
		if niche.IndexRevision != index.Revision() {
			t.Fatalf("N=%d niche index revision=%d want %d", total, niche.IndexRevision, index.Revision())
		}

		report, err := manager.SelectForTask(ctx, detailInvocation(), schemaBudgetWidgetQuery, 0)
		if err != nil {
			t.Fatalf("N=%d widget SelectForTask: %v", total, err)
		}
		if report.IndexedCandidates != schemaBudgetWidgetGroup+1 {
			t.Fatalf("N=%d widget candidates=%d want %d", total, report.IndexedCandidates, schemaBudgetWidgetGroup+1)
		}
		if report.IndexRevision != index.Revision() {
			t.Fatalf("N=%d selection index revision=%d want %d", total, report.IndexRevision, index.Revision())
		}

		samples[total] = sample{
			indexLen:         index.Len(),
			normalReads:      normalReads,
			normalTokens:     normal.UsedTokens,
			domainReads:      domainReads,
			domainTokens:     domain.UsedTokens,
			emptyReads:       emptyReads,
			nicheReads:       nicheReads,
			nicheTokens:      niche.UsedTokens,
			indexRevision:    index.Revision(),
			normalSelected:   len(normal.Views),
			widgetCandidates: report.IndexedCandidates,
		}
		schemaBudgetLog(t, "n=%d entries=%d normal reads=%d tokens=%d candidates=%d | domain_no_hit reads=%d tokens=%d candidates=%d | empty reads=%d | niche reads=%d tokens=%d | revision=%d",
			total, index.Len(), normalReads, normal.UsedTokens, normal.CandidateCount,
			domainReads, domain.UsedTokens, domain.IndexedCandidates, emptyReads,
			nicheReads, niche.UsedTokens, index.Revision())
	}

	base := samples[sizes[0]]
	for _, total := range sizes[1:] {
		got := samples[total]
		if got.normalReads != base.normalReads || got.normalTokens != base.normalTokens {
			t.Fatalf("normal cost grew with scale: n%d reads=%d tokens=%d baseline reads=%d tokens=%d", total, got.normalReads, got.normalTokens, base.normalReads, base.normalTokens)
		}
		if got.domainReads != base.domainReads || got.domainTokens != base.domainTokens {
			t.Fatalf("domain no-hit cost grew with scale: n%d reads=%d tokens=%d baseline reads=%d tokens=%d", total, got.domainReads, got.domainTokens, base.domainReads, base.domainTokens)
		}
		if got.nicheReads != base.nicheReads || got.nicheTokens != base.nicheTokens {
			t.Fatalf("niche cost grew with scale: n%d reads=%d tokens=%d baseline reads=%d tokens=%d", total, got.nicheReads, got.nicheTokens, base.nicheReads, base.nicheTokens)
		}
		if got.emptyReads != 0 || got.widgetCandidates != base.widgetCandidates {
			t.Fatalf("no-match or candidate bound drifted at n=%d: empty_reads=%d widget_candidates=%d", total, got.emptyReads, got.widgetCandidates)
		}
	}
	schemaBudgetLog(t, "flat normal reads/tokens=%d/%d domain=%d/%d niche=%d/%d empty=0 across n=%v",
		base.normalReads, base.normalTokens, base.domainReads, base.domainTokens, base.nicheReads, base.nicheTokens, sizes)
}

func TestSchemaBudgetPaginationRediscoversNiche(t *testing.T) {
	ctx := context.Background()
	sizes := []int{100, 500, 1000, 2000}
	type sample struct {
		pages      int
		views      int
		reads      int64
		tokens     int
		candidates int
		revision   uint64
	}
	samples := map[int]sample{}
	for _, total := range sizes {
		defs := schemaBudgetDefs(total)
		manager, store, index := schemaBudgetManager(t, defs)
		request := capability.DetailRequest{
			Query:  schemaBudgetWidgetQuery,
			Limit:  schemaBudgetPageSize,
			Budget: 8192,
		}
		seen := map[string]bool{}
		nichePage := -1
		pages := 0
		views := 0
		var reads int64
		tokens := 0
		candidates := 0
		revision := index.Revision()
		readBefore := store.Reads()
		for {
			page, err := manager.GetModelToolDetails(ctx, detailInvocation(), request)
			if err != nil {
				t.Fatalf("N=%d page %d: %v", total, pages, err)
			}
			pages++
			if pages > schemaBudgetWidgetGroup {
				t.Fatalf("N=%d pagination exceeded candidate bound: %d pages", total, pages)
			}
			if page.IndexRevision != revision {
				t.Fatalf("N=%d page %d revision=%d want %d", total, pages, page.IndexRevision, revision)
			}
			if page.IndexedCandidates != schemaBudgetWidgetGroup+1 || page.CandidateCount != schemaBudgetWidgetGroup+1 {
				t.Fatalf("N=%d page %d candidates=%d/%d want %d", total, pages, page.IndexedCandidates, page.CandidateCount, schemaBudgetWidgetGroup+1)
			}
			if page.SchemaReads != int64(len(page.Views)) || page.SchemaReads > schemaBudgetPageSize {
				t.Fatalf("N=%d page %d reads=%d views=%d over page bound", total, pages, page.SchemaReads, len(page.Views))
			}
			if page.UsedTokens > page.Budget {
				t.Fatalf("N=%d page %d tokens=%d over budget=%d", total, pages, page.UsedTokens, page.Budget)
			}
			candidates = page.IndexedCandidates
			for _, id := range page.Selected {
				if seen[id] {
					t.Fatalf("N=%d duplicate candidate %s across pages", total, id)
				}
				seen[id] = true
			}
			if schemaBudgetSelected(page, schemaBudgetNicheID) && nichePage < 0 {
				nichePage = pages
			}
			views += len(page.Views)
			reads += page.SchemaReads
			tokens += page.UsedTokens
			if !page.HasMore {
				break
			}
			request.Cursor = page.NextCursor
		}
		if nichePage < 0 {
			t.Fatalf("N=%d niche tool not reachable through bounded pagination: %d distinct", total, len(seen))
		}
		if len(seen) != schemaBudgetWidgetGroup+1 {
			t.Fatalf("N=%d distinct candidates=%d want %d", total, len(seen), schemaBudgetWidgetGroup+1)
		}
		if reads != store.Reads()-readBefore || reads != int64(views) {
			t.Fatalf("N=%d reads=%d delta=%d views=%d", total, reads, store.Reads()-readBefore, views)
		}
		if reads > int64(schemaBudgetWidgetGroup+1) {
			t.Fatalf("N=%d rediscovery hydrated %d schemas over bound %d", total, reads, schemaBudgetWidgetGroup+1)
		}
		samples[total] = sample{pages: pages, views: views, reads: reads, tokens: tokens, candidates: candidates, revision: revision}
		schemaBudgetLog(t, "pagination n=%d candidates=%d pages=%d niche_page=%d views=%d reads=%d tokens=%d revision=%d",
			total, candidates, pages, nichePage, views, reads, tokens, revision)
	}
	base := samples[sizes[0]]
	for _, total := range sizes[1:] {
		got := samples[total]
		if got.pages != base.pages || got.views != base.views || got.reads != base.reads || got.tokens != base.tokens {
			t.Fatalf("pagination cost grew with scale: n%d %+v baseline %+v", total, got, base)
		}
	}
	schemaBudgetLog(t, "pagination flat pages=%d views=%d reads=%d tokens=%d across n=%v", base.pages, base.views, base.reads, base.tokens, sizes)
}

func TestHydrateBudgetBoundsToolCountAndTokens(t *testing.T) {
	ctx := context.Background()
	defs := schemaBudgetDefs(100)
	store := capability.NewSchemaStore(capability.DefaultSchemaTTL)
	index, err := capability.BuildDescriptorIndex(store, defs)
	if err != nil {
		t.Fatalf("BuildDescriptorIndex: %v", err)
	}
	entries := index.Query(capability.ToolFilter{})
	if len(entries) != 101 {
		t.Fatalf("entries=%d want 101", len(entries))
	}
	ids := make([]string, 0, 32)
	for _, entry := range entries {
		if len(ids) >= 32 {
			break
		}
		ids = append(ids, entry.ToolID)
	}

	before := store.Reads()
	if _, err := index.Hydrate(ctx, store, ids, capability.HydrateOptions{MaxTools: 8}); !errors.Is(err, capability.ErrDescriptorBudgetExceeded) {
		t.Fatalf("max tools err=%v want ErrDescriptorBudgetExceeded", err)
	}
	if store.Reads() != before {
		t.Fatalf("rejected max-tools hydration touched store: %d -> %d", before, store.Reads())
	}

	before = store.Reads()
	if _, err := index.Hydrate(ctx, store, ids, capability.HydrateOptions{Budget: 1}); !errors.Is(err, capability.ErrDescriptorBudgetExceeded) {
		t.Fatalf("budget err=%v want ErrDescriptorBudgetExceeded", err)
	}
	if store.Reads() != before {
		t.Fatalf("rejected token-budget hydration touched store: %d -> %d", before, store.Reads())
	}

	first, ok := index.Entry(ids[0])
	if !ok {
		t.Fatalf("entry %s missing", ids[0])
	}
	second, ok := index.Entry(ids[1])
	if !ok {
		t.Fatalf("entry %s missing", ids[1])
	}
	estimate := func(entry capability.DescriptorEntry) int {
		return (len(entry.ModelName)+3)/4 + (len(entry.Description)+3)/4 + (entry.SchemaBytes+3)/4
	}
	actual := func(entry capability.DescriptorEntry) int {
		return len(entry.ModelName)/4 + len(entry.Description)/4 + (entry.SchemaBytes+3)/4
	}
	firstEstimate := estimate(first)
	secondEstimate := estimate(second)

	before = store.Reads()
	views, err := index.Hydrate(ctx, store, ids[:1], capability.HydrateOptions{Budget: firstEstimate, RequireFresh: true})
	if err != nil || len(views) != 1 {
		t.Fatalf("exact-fit hydration views=%d err=%v", len(views), err)
	}
	if store.Reads()-before != 1 {
		t.Fatalf("exact-fit reads=%d want 1", store.Reads()-before)
	}

	before = store.Reads()
	if _, err := index.Hydrate(ctx, store, ids[:1], capability.HydrateOptions{Budget: firstEstimate - 1}); !errors.Is(err, capability.ErrDescriptorBudgetExceeded) {
		t.Fatalf("single-tool refusal err=%v want ErrDescriptorBudgetExceeded", err)
	}
	if store.Reads() != before {
		t.Fatalf("refused single-tool hydration touched store: %d -> %d", before, store.Reads())
	}

	before = store.Reads()
	_, err = index.Hydrate(ctx, store, ids[:2], capability.HydrateOptions{Budget: actual(first) + secondEstimate - 1})
	if !errors.Is(err, capability.ErrDescriptorBudgetExceeded) {
		t.Fatalf("two-tool overflow err=%v want ErrDescriptorBudgetExceeded", err)
	}
	if store.Reads()-before != 1 {
		t.Fatalf("overflow stopped after %d reads want 1", store.Reads()-before)
	}

	before = store.Reads()
	views, err = index.Hydrate(ctx, store, ids[:8], capability.HydrateOptions{MaxTools: 8})
	if err != nil || len(views) != 8 {
		t.Fatalf("bounded hydration views=%d err=%v", len(views), err)
	}
	if store.Reads()-before != 8 {
		t.Fatalf("bounded hydration reads=%d want 8", store.Reads()-before)
	}

	before = store.Reads()
	views, err = index.Hydrate(ctx, store, ids[:2], capability.HydrateOptions{})
	if err != nil || len(views) != 2 {
		t.Fatalf("zero-value options views=%d err=%v", len(views), err)
	}
	if store.Reads()-before != 2 {
		t.Fatalf("zero-value options reads=%d want 2", store.Reads()-before)
	}

	if _, err := index.Hydrate(ctx, store, ids, capability.HydrateOptions{MaxTools: -1}); !errors.Is(err, capability.ErrDescriptorInvalid) {
		t.Fatalf("negative max tools err=%v want ErrDescriptorInvalid", err)
	}
	if _, err := index.Hydrate(ctx, store, ids, capability.HydrateOptions{Budget: -1}); !errors.Is(err, capability.ErrDescriptorInvalid) {
		t.Fatalf("negative budget err=%v want ErrDescriptorInvalid", err)
	}

	schemaBudgetLog(t, "hydrate ids=%d max_tools=8 views=8 reads=8 exact_fit_tokens=%d overflow_after_reads=1 zero_value_compat=true",
		len(ids), firstEstimate)
}

func TestSearchExpansionCumulativeCeiling(t *testing.T) {
	ctx := context.Background()
	const total = 1300
	defs := make([]capability.ToolDefinition, 0, total)
	denied := make(map[string]bool, total)
	for index := 0; index < total; index++ {
		id := fmt.Sprintf("tool-ceiling-%05d", index)
		defs = append(defs, taskGateTool(id, fmt.Sprintf("ceiling_%05d", index), "膨胀"))
		denied[id] = true
	}
	registry := taskGateRegistry(t, defs...)
	selector := capability.NewTaskSelector(registry, nil).
		WithDescriptorIndex(registry.DescriptorIndex()).
		WithGrantResolver(taskGateGrants{denied: denied})
	report, err := selector.Select(ctx, detailInvocation(), "膨胀", 12)
	if err != nil {
		t.Fatalf("Select: %v", err)
	}
	if report.IndexedCandidates != 1024 {
		t.Fatalf("indexed candidates=%d want cumulative ceiling 1024", report.IndexedCandidates)
	}
	if len(report.Selected) != 0 {
		t.Fatalf("denied expansion selected %d tools", len(report.Selected))
	}
	if report.IndexRevision != registry.DescriptorIndex().Revision() {
		t.Fatalf("revision=%d want %d", report.IndexRevision, registry.DescriptorIndex().Revision())
	}
	schemaBudgetLog(t, "expansion n=%d indexed=%d ceiling=1024 selected=0 rejected=%d", total, report.IndexedCandidates, len(report.Rejected))
}

func TestIncrementalIndexChangeAvoidsFullRebuild(t *testing.T) {
	ctx := context.Background()
	defs := schemaBudgetDefs(2000)
	registry := taskGateRegistry(t, defs...)
	index := registry.DescriptorIndex()
	rebuilds := index.Rebuilds()
	mutations := index.Mutations()
	store := capability.NewSchemaStore(capability.DefaultSchemaTTL)

	added := schemaBudgetTool("tool-sb-inc-new", "svc_inc_new", "incuniquekeyword")
	if err := registry.Register(ctx, added); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if index.Rebuilds() != rebuilds {
		t.Fatalf("single register rebuilt index: %d -> %d", rebuilds, index.Rebuilds())
	}
	if hits := index.SearchCandidates("incuniquekeyword", 64); !boundedFallbackContains(hits, added.ID) {
		t.Fatalf("incremental register not searchable: %v", hits)
	}
	if hits := index.SearchCandidates(schemaBudgetWidgetQuery, 64); len(hits) != schemaBudgetWidgetGroup+1 {
		t.Fatalf("widget candidates=%d want %d after register", len(hits), schemaBudgetWidgetGroup+1)
	}

	if err := registry.SetEnabled(ctx, added.ID, false); err != nil {
		t.Fatalf("SetEnabled false: %v", err)
	}
	if hits := index.SearchCandidates("incuniquekeyword", 64); boundedFallbackContains(hits, added.ID) {
		t.Fatal("disabled tool remained in candidate index")
	}
	if err := registry.SetEnabled(ctx, added.ID, true); err != nil {
		t.Fatalf("SetEnabled true: %v", err)
	}
	if hits := index.SearchCandidates("incuniquekeyword", 64); !boundedFallbackContains(hits, added.ID) {
		t.Fatal("re-enabled tool missing from candidate index")
	}
	if index.Rebuilds() != rebuilds {
		t.Fatalf("enable/disable rebuilt index: %d -> %d", rebuilds, index.Rebuilds())
	}

	if _, err := index.RefreshEntry(ctx, store, defs[0]); err != nil {
		t.Fatalf("RefreshEntry: %v", err)
	}
	if index.Rebuilds() != rebuilds {
		t.Fatalf("single refresh rebuilt index: %d -> %d", rebuilds, index.Rebuilds())
	}
	if index.Mutations() != mutations+1 {
		t.Fatalf("refresh mutations=%d want %d", index.Mutations(), mutations+1)
	}

	if err := registry.Unregister(ctx, added.ID); err != nil {
		t.Fatalf("Unregister: %v", err)
	}
	if index.Rebuilds() != rebuilds {
		t.Fatalf("unregister rebuilt index: %d -> %d", rebuilds, index.Rebuilds())
	}
	if hits := index.SearchCandidates("incuniquekeyword", 64); boundedFallbackContains(hits, added.ID) {
		t.Fatal("unregistered tool remained in candidate index")
	}
	schemaBudgetLog(t, "incremental n=%d registers=1 refresh=1 enable_toggle=2 unregister=1 rebuilds=%d mutations_delta=%d revision=%d",
		len(defs), index.Rebuilds(), index.Mutations()-mutations, index.Revision())
}
