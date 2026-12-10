package main

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	extensionkernel "github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/interaction"
	promotioncore "github.com/u-ai/backend/internal/promotion/core"
)

func newR0502Orchestrator(t *testing.T, dbPath string) *rsiOrchestrator {
	t.Helper()
	db := openTestRSIDB(t, dbPath)
	container := &extensionkernel.Container{
		ToolRegistry:        capability.NewToolRegistry(),
		CapabilityProviders: capability.NewProviderRegistry(),
	}
	orch := newRSIOrchestrator(db, nil, nil, nil, nil, nil, nil, nil, nil, container)
	if orch.initializationError != nil {
		t.Fatalf("init orchestrator: %v", orch.initializationError)
	}
	return orch
}

func seedR0502Goal(t *testing.T, orch *rsiOrchestrator, goal interaction.EvolutionGoal) interaction.EvolutionGoal {
	t.Helper()
	stored, _, err := orch.evolutionStore.UpsertGoalFromOrigin(context.Background(), goal)
	if err != nil {
		t.Fatalf("seed goal %s: %v", goal.ID, err)
	}
	return stored
}

func r0502CycleRecord(spaceID, goalID, cycleID, candidateID string, seq int, signer string) RSICycleRecord {
	recorded := time.Date(2026, 12, 9, 0, seq, 0, 0, time.UTC)
	return RSICycleRecord{
		SpaceID:          spaceID,
		CycleID:          cycleID,
		GoalID:           goalID,
		CandidateID:      candidateID,
		TargetKind:       interaction.EvolutionTargetKindStrategy,
		TargetID:         "core.strategy",
		ApprovalID:       fmt.Sprintf("appr-%s", cycleID),
		PreAuthID:        fmt.Sprintf("preauth-%s", cycleID),
		DecisionSigner:   signer,
		Promoted:         true,
		EvaluationDigest: "eval-" + cycleID,
		Champion: promotioncore.Champion{
			Version: fmt.Sprintf("gen-%d", seq),
			Digest:  "digest-" + cycleID,
		},
		RecordedAt: recorded.Format(time.RFC3339),
	}
}

func TestRSIDurableHistoryKeeps45CyclesQueryableAcrossRestart(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "rsi_r05_02_cycles.db")
	orch := newR0502Orchestrator(t, dbPath)
	goal := seedR0502Goal(t, orch, interaction.EvolutionGoal{
		ID: "goal-r05-02", SpaceID: "space-prod", CharacterID: "char-owner",
		Objective: "keep long-term cycle history queryable", Scope: "space:space-prod",
	})

	const total = 45
	for i := 0; i < total; i++ {
		candidateID := fmt.Sprintf("cand-r05-02-%02d", i)
		parents := []string(nil)
		if i > 0 {
			parents = []string{fmt.Sprintf("cand-r05-02-%02d", i-1)}
		}
		if err := orch.evolutionStore.Add(interaction.EvolutionCandidate{
			ID: candidateID, GoalID: goal.ID, ProposalID: "prop-" + candidateID,
			TargetKind: interaction.EvolutionTargetKindStrategy, TargetID: "core.strategy",
			State: interaction.EvolutionProposed, Revision: 1, ParentIDs: parents,
		}); err != nil {
			t.Fatalf("seed candidate %s: %v", candidateID, err)
		}
		rec := r0502CycleRecord(goal.SpaceID, goal.ID, fmt.Sprintf("cycle-r05-02-%02d", i), candidateID, i, "operator-alice")
		orch.mu.Lock()
		orch.cycleHistory = append(orch.cycleHistory, rec)
		err := orch.persistStateLocked()
		orch.mu.Unlock()
		if err != nil {
			t.Fatalf("persist cycle %d: %v", i, err)
		}
	}
	orch.mu.Lock()
	inMemory := len(orch.cycleHistory)
	orch.mu.Unlock()
	if inMemory != total {
		t.Fatalf("in-memory cycle history=%d want=%d", inMemory, total)
	}

	raw, _, err := orch.settingsStore.Get(rsiStateStorageKey)
	if err != nil {
		t.Fatalf("read persisted state: %v", err)
	}
	var snapshot RSIPersistedState
	if err := json.Unmarshal([]byte(raw), &snapshot); err != nil {
		t.Fatalf("decode persisted state: %v", err)
	}
	if len(snapshot.CycleHistory) != 40 {
		t.Fatalf("snapshot cycle summary length=%d want=40 (UI trim must stay)", len(snapshot.CycleHistory))
	}

	store := orch.evolutionStore.HistoryStore()
	if store == nil {
		t.Fatal("history ledger not attached")
	}
	filter := interaction.EvolutionHistoryFilter{Kind: interaction.EvolutionHistoryKindCycle, SpaceID: goal.SpaceID}
	rows, ledgerTotal, err := store.List(ctx, filter, 10, 0)
	if err != nil {
		t.Fatalf("list durable cycles: %v", err)
	}
	if ledgerTotal != total || len(rows) != 10 {
		t.Fatalf("durable cycles page0 total=%d len=%d want total=%d len=10", ledgerTotal, len(rows), total)
	}
	var paged []string
	for offset := 0; ; offset += 10 {
		page, _, err := store.List(ctx, filter, 10, offset)
		if err != nil {
			t.Fatalf("list durable cycles offset=%d: %v", offset, err)
		}
		if len(page) == 0 {
			break
		}
		for _, row := range page {
			paged = append(paged, row.RefID)
		}
		if offset >= ledgerTotal {
			break
		}
	}
	if len(paged) != total {
		t.Fatalf("paginated cycle refs=%d want=%d", len(paged), total)
	}
	if paged[0] != fmt.Sprintf("cycle-r05-02-%02d", total-1) {
		t.Fatalf("newest-first order broken: first=%s", paged[0])
	}

	lastRows, _, err := store.List(ctx, interaction.EvolutionHistoryFilter{Kind: interaction.EvolutionHistoryKindCycle, RefID: paged[0]}, 10, 0)
	if err != nil || len(lastRows) != 1 {
		t.Fatalf("locate newest cycle lineage: rows=%d err=%v", len(lastRows), err)
	}
	var last RSICycleRecord
	if err := json.Unmarshal([]byte(lastRows[0].PayloadJSON), &last); err != nil {
		t.Fatalf("decode newest cycle payload: %v", err)
	}
	if last.CandidateID != fmt.Sprintf("cand-r05-02-%02d", total-1) {
		t.Fatalf("newest cycle candidate=%q", last.CandidateID)
	}
	if got := lastRows[0].ParentIDsJSON; got != fmt.Sprintf(`["cand-r05-02-%02d"]`, total-2) {
		t.Fatalf("newest cycle parent lineage=%s", got)
	}
	if lastRows[0].ApprovalID != "appr-cycle-r05-02-44" || lastRows[0].PreAuthID != "preauth-cycle-r05-02-44" || lastRows[0].ActorID != "operator-alice" {
		t.Fatalf("authorization columns lost: %+v", lastRows[0])
	}
	oldRows, _, err := store.List(ctx, interaction.EvolutionHistoryFilter{Kind: interaction.EvolutionHistoryKindCycle, RefID: "cycle-r05-02-05"}, 10, 0)
	if err != nil || len(oldRows) != 1 {
		t.Fatalf("locate pre-trim cycle: rows=%d err=%v", len(oldRows), err)
	}
	if oldRows[0].ApprovalID != "appr-cycle-r05-02-05" || oldRows[0].SpaceID != goal.SpaceID || oldRows[0].GoalID != goal.ID {
		t.Fatalf("old cycle authorization/scope lost: %+v", oldRows[0])
	}

	dbRestart := openTestRSIDB(t, dbPath)
	container := &extensionkernel.Container{
		ToolRegistry:        capability.NewToolRegistry(),
		CapabilityProviders: capability.NewProviderRegistry(),
	}
	orchRestart := newRSIOrchestrator(dbRestart, nil, nil, nil, nil, nil, nil, nil, nil, container)
	if orchRestart.initializationError != nil {
		t.Fatalf("restart orchestrator: %v", orchRestart.initializationError)
	}
	restartRows, restartTotal, err := orchRestart.evolutionStore.HistoryStore().List(ctx, filter, 40, 0)
	if err != nil {
		t.Fatalf("restart list durable cycles: %v", err)
	}
	if restartTotal != total || len(restartRows) != 40 {
		t.Fatalf("restart durable cycles total=%d len=%d want total=%d len=40", restartTotal, len(restartRows), total)
	}
	orchRestart.mu.Lock()
	restartSnapshotLen := len(orchRestart.cycleHistory)
	orchRestart.mu.Unlock()
	if restartSnapshotLen != 40 {
		t.Fatalf("restart snapshot cycles=%d want=40 (snapshot is UI-only)", restartSnapshotLen)
	}
	if _, _, ledgerErr := orchRestart.resolveDurableToolRankingState(ctx, "missing-version"); ledgerErr != nil {
		t.Fatalf("durable resolve missing version must stay silent: %v", ledgerErr)
	}
}

func TestRSIToolRankingRollbackSourceSurvives25SwitchesAndRestart(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "rsi_r05_02_ranking.db")
	orch := newR0502Orchestrator(t, dbPath)

	const switches = 25
	active := &RSIToolRankingBindingState{
		Version:  "rank-000",
		Snapshot: capability.StrategySnapshot{Version: "rank-000", Previous: capability.RankingVersionLexical},
		Weights:  capability.RankingWeights{Lexical: 1},
	}
	orch.mu.Lock()
	orch.toolRankingActive = active
	if err := orch.persistStateLocked(); err != nil {
		orch.mu.Unlock()
		t.Fatalf("persist initial ranking: %v", err)
	}
	orch.mu.Unlock()

	for i := 1; i <= switches; i++ {
		version := fmt.Sprintf("rank-%03d", i)
		orch.mu.Lock()
		prev := *orch.toolRankingActive
		next := RSIToolRankingBindingState{
			Version:         version,
			Snapshot:        capability.StrategySnapshot{Version: version, Previous: prev.Version},
			Weights:         capability.RankingWeights{Lexical: float64(i + 1)},
			ChampionVersion: fmt.Sprintf("champ-%s", version),
			ChampionDigest:  fmt.Sprintf("digest-%s", version),
		}
		orch.toolRankingHistory = append(orch.toolRankingHistory, prev)
		orch.toolRankingActive = &next
		err := orch.persistStateLocked()
		orch.mu.Unlock()
		if err != nil {
			t.Fatalf("persist ranking switch %d: %v", i, err)
		}
	}

	orch.mu.Lock()
	memoryHistory := len(orch.toolRankingHistory)
	activeVersion := orch.toolRankingActive.Version
	_, memoryHasOldest := orch.toolRankingHistoryStateLocked("rank-000")
	orch.mu.Unlock()
	if memoryHistory != switches {
		t.Fatalf("memory ranking history=%d want=%d", memoryHistory, switches)
	}
	if activeVersion != fmt.Sprintf("rank-%03d", switches) {
		t.Fatalf("active ranking=%s", activeVersion)
	}
	if !memoryHasOldest {
		t.Fatal("in-memory ranking history should still hold every switch before trim")
	}

	raw, _, err := orch.settingsStore.Get(rsiStateStorageKey)
	if err != nil {
		t.Fatalf("read persisted state: %v", err)
	}
	var snapshot RSIPersistedState
	if err := json.Unmarshal([]byte(raw), &snapshot); err != nil {
		t.Fatalf("decode persisted state: %v", err)
	}
	if len(snapshot.ToolRankingHistory) != 20 {
		t.Fatalf("snapshot ranking history=%d want=20 (UI trim must stay)", len(snapshot.ToolRankingHistory))
	}
	snapshotVersions := map[string]bool{}
	for _, item := range snapshot.ToolRankingHistory {
		snapshotVersions[item.Version] = true
	}
	if snapshotVersions["rank-000"] {
		t.Fatal("snapshot window should have dropped the oldest switch")
	}

	store := orch.evolutionStore.HistoryStore()
	rows, total, err := store.List(ctx, interaction.EvolutionHistoryFilter{Kind: interaction.EvolutionHistoryKindToolRanking}, 100, 0)
	if err != nil {
		t.Fatalf("list durable ranking history: %v", err)
	}
	if total != switches+1 || len(rows) != switches+1 {
		t.Fatalf("durable ranking history total=%d len=%d want=%d", total, len(rows), switches+1)
	}
	oldestPayload, oldestChampion, _, found, err := store.ResolvePayload(ctx, interaction.EvolutionHistoryKindToolRanking, "rank-000")
	if err != nil || !found {
		t.Fatalf("resolve oldest ranking source: found=%v err=%v", found, err)
	}
	if oldestChampion != "" {
		t.Fatalf("unexpected champion on lexical baseline: %q", oldestChampion)
	}
	var oldest RSIToolRankingBindingState
	if err := json.Unmarshal([]byte(oldestPayload), &oldest); err != nil {
		t.Fatalf("decode oldest ranking payload: %v", err)
	}
	if oldest.Snapshot.Previous != capability.RankingVersionLexical || oldest.Version != "rank-000" {
		t.Fatalf("oldest ranking rollback source corrupted: %+v", oldest)
	}
	previousPayload, previousChampion, _, found, err := store.ResolvePayload(ctx, interaction.EvolutionHistoryKindToolRanking, fmt.Sprintf("rank-%03d", switches-1))
	if err != nil || !found {
		t.Fatalf("resolve immediate previous ranking: found=%v err=%v", found, err)
	}
	if previousChampion != fmt.Sprintf("champ-rank-%03d", switches-1) {
		t.Fatalf("previous champion identity lost: %q", previousChampion)
	}
	var previous RSIToolRankingBindingState
	if err := json.Unmarshal([]byte(previousPayload), &previous); err != nil {
		t.Fatalf("decode previous ranking payload: %v", err)
	}
	if previous.Version != fmt.Sprintf("rank-%03d", switches-1) || previous.Snapshot.Previous != fmt.Sprintf("rank-%03d", switches-2) {
		t.Fatalf("rollback chain broken at previous state: %+v", previous)
	}
	resolved, ok, err := orch.resolveDurableToolRankingState(ctx, "rank-000")
	if err != nil || !ok {
		t.Fatalf("orchestrator durable fallback resolve: ok=%v err=%v", ok, err)
	}
	if resolved.Version != "rank-000" {
		t.Fatalf("durable fallback version=%q want=rank-000", resolved.Version)
	}

	dbRestart := openTestRSIDB(t, dbPath)
	container := &extensionkernel.Container{
		ToolRegistry:        capability.NewToolRegistry(),
		CapabilityProviders: capability.NewProviderRegistry(),
	}
	orchRestart := newRSIOrchestrator(dbRestart, nil, nil, nil, nil, nil, nil, nil, nil, container)
	if orchRestart.initializationError != nil {
		t.Fatalf("restart orchestrator: %v", orchRestart.initializationError)
	}
	restartRows, restartTotal, err := orchRestart.evolutionStore.HistoryStore().List(ctx, interaction.EvolutionHistoryFilter{Kind: interaction.EvolutionHistoryKindToolRanking}, 100, 0)
	if err != nil {
		t.Fatalf("restart list durable ranking history: %v", err)
	}
	if restartTotal != switches+1 || len(restartRows) != switches+1 {
		t.Fatalf("restart durable ranking history total=%d len=%d want=%d", restartTotal, len(restartRows), switches+1)
	}
	restartResolved, restartOK, err := orchRestart.resolveDurableToolRankingState(ctx, "rank-000")
	if err != nil || !restartOK {
		t.Fatalf("restart durable rollback source: ok=%v err=%v", restartOK, err)
	}
	if restartResolved.Version != "rank-000" {
		t.Fatalf("restart durable rollback source version=%q", restartResolved.Version)
	}
}

func TestRSIDurableHistoryPruneProtectsRollbackPointers(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "rsi_r05_02_prune.db")
	orch := newR0502Orchestrator(t, dbPath)
	store := orch.evolutionStore.HistoryStore()
	if store == nil {
		t.Fatal("history ledger not attached")
	}

	const cycleTotal = 30
	for i := 0; i < cycleTotal; i++ {
		refID := fmt.Sprintf("cycle-p-%02d", i)
		if err := store.Append(ctx, interaction.EvolutionHistoryEntry{
			Kind:        interaction.EvolutionHistoryKindCycle,
			SpaceID:     "space-prod",
			RefID:       refID,
			PayloadJSON: fmt.Sprintf(`{"cycleId":%q}`, refID),
			CreatedAt:   time.Date(2026, 12, 9, 0, i, 0, 0, time.UTC),
		}); err != nil {
			t.Fatalf("append cycle %s: %v", refID, err)
		}
	}
	pruned, err := store.Prune(ctx, interaction.EvolutionHistoryKindCycle, 10, []string{"cycle-p-29"})
	if err != nil {
		t.Fatalf("prune cycles: %v", err)
	}
	if pruned != cycleTotal-10 {
		t.Fatalf("pruned cycles=%d want=%d", pruned, cycleTotal-10)
	}
	rows, total, err := store.List(ctx, interaction.EvolutionHistoryFilter{Kind: interaction.EvolutionHistoryKindCycle}, 100, 0)
	if err != nil {
		t.Fatalf("list pruned cycles: %v", err)
	}
	if total != 10 || len(rows) != 10 {
		t.Fatalf("remaining cycles total=%d len=%d want=10", total, len(rows))
	}
	if rows[0].RefID != "cycle-p-29" {
		t.Fatalf("protected head evicted: first=%s", rows[0].RefID)
	}

	appendRanking := func(prefix string, count int) {
		t.Helper()
		for i := 0; i < count; i++ {
			refID := fmt.Sprintf("%s-%02d", prefix, i)
			payload, marshalErr := json.Marshal(RSIToolRankingBindingState{
				Version:  refID,
				Snapshot: capability.StrategySnapshot{Version: refID, Previous: fmt.Sprintf("%s-%02d", prefix, i-1)},
				Weights:  capability.RankingWeights{Lexical: 1},
			})
			if marshalErr != nil {
				t.Fatalf("marshal ranking %s: %v", refID, marshalErr)
			}
			if err := store.Append(ctx, interaction.EvolutionHistoryEntry{
				Kind:            interaction.EvolutionHistoryKindToolRanking,
				TargetID:        interaction.ToolRankingStrategyTarget,
				RefID:           refID,
				PayloadJSON:     string(payload),
				ChampionVersion: fmt.Sprintf("champ-%s", refID),
				CreatedAt:       time.Date(2026, 12, 9, 1, i, 0, 0, time.UTC),
			}); err != nil {
				t.Fatalf("append ranking %s: %v", refID, err)
			}
		}
	}

	const rankingTotal = 12
	appendRanking("tr", rankingTotal)
	prunedRanking, err := store.Prune(ctx, interaction.EvolutionHistoryKindToolRanking, 5, []string{"tr-10", "tr-11"})
	if err != nil {
		t.Fatalf("prune ranking: %v", err)
	}
	if prunedRanking != 7 {
		t.Fatalf("pruned ranking=%d want=7", prunedRanking)
	}
	rankingRows, rankingTotalLeft, err := store.List(ctx, interaction.EvolutionHistoryFilter{Kind: interaction.EvolutionHistoryKindToolRanking}, 100, 0)
	if err != nil {
		t.Fatalf("list pruned ranking: %v", err)
	}
	if rankingTotalLeft != 5 || len(rankingRows) != 5 {
		t.Fatalf("remaining ranking total=%d len=%d want=5", rankingTotalLeft, len(rankingRows))
	}
	present := map[string]bool{}
	for _, row := range rankingRows {
		present[row.RefID] = true
	}
	for _, required := range []string{"tr-10", "tr-11"} {
		if !present[required] {
			t.Fatalf("rollback pointer %s evicted: %+v", required, present)
		}
	}
	if present["tr-00"] {
		t.Fatal("oldest ranking record should be pruned")
	}

	appendRanking("tr2", rankingTotal)
	beforeProtected, _, err := store.List(ctx, interaction.EvolutionHistoryFilter{Kind: interaction.EvolutionHistoryKindToolRanking}, 100, 0)
	if err != nil {
		t.Fatalf("list ranking before protected prune: %v", err)
	}
	if len(beforeProtected) != rankingTotal+5 {
		t.Fatalf("ranking total before protected prune=%d want=%d", len(beforeProtected), rankingTotal+5)
	}
	prunedProtected, err := store.Prune(ctx, interaction.EvolutionHistoryKindToolRanking, 5, []string{"tr-11"})
	if err != nil {
		t.Fatalf("prune ranking with aged protected ref: %v", err)
	}
	if prunedProtected != 11 {
		t.Fatalf("pruned with aged protection=%d want=11", prunedProtected)
	}
	agedRows, agedTotal, err := store.List(ctx, interaction.EvolutionHistoryFilter{Kind: interaction.EvolutionHistoryKindToolRanking}, 100, 0)
	if err != nil {
		t.Fatalf("list aged-protected ranking: %v", err)
	}
	if agedTotal != 6 {
		t.Fatalf("aged protected total=%d want=6", agedTotal)
	}
	agedPresent := map[string]bool{}
	for _, row := range agedRows {
		agedPresent[row.RefID] = true
	}
	if !agedPresent["tr-11"] {
		t.Fatalf("aged protected rollback source evicted: %+v", agedPresent)
	}
	if agedPresent["tr-10"] || agedPresent["tr2-00"] {
		t.Fatalf("unprotected aged records should be pruned: %+v", agedPresent)
	}
	if !agedPresent["tr2-11"] {
		t.Fatalf("recent records evicted: %+v", agedPresent)
	}
}

func TestRSIDurableHistoryIdempotentSyncCoversFiveKinds(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "rsi_r05_02_kinds.db")
	orch := newR0502Orchestrator(t, dbPath)

	orch.mu.Lock()
	orch.reflectionHistory = append(orch.reflectionHistory, RSIReflectionRecord{
		ScopeKey: "space-prod|char-owner|conv-owner", Triggered: true, CandidateID: "cand-reflect",
		Approved: true, Escalated: false, OutboxEventID: "reflection-event:cand-reflect", RecordedAt: "2026-12-09T00:00:00Z",
	})
	orch.selfControlHistory = append(orch.selfControlHistory, RSISelfControlRecord{
		InvocationID: "invocation-1", Key: "rsi.auto_evolve", Changed: true, ActorID: "operator-alice", RecordedAt: "2026-12-09T00:00:01Z",
	})
	orch.capabilities = append(orch.capabilities, RSICapabilityRecord{
		PluginKey: "sim-reader", Capability: "cap.sim.read", RequestID: "request-1", Version: "1.0.0", PublisherID: "publisher-1", RecordedAt: "2026-12-09T00:00:02Z",
	})
	if err := orch.persistStateLocked(); err != nil {
		orch.mu.Unlock()
		t.Fatalf("first persist: %v", err)
	}
	if err := orch.persistStateLocked(); err != nil {
		orch.mu.Unlock()
		t.Fatalf("second persist: %v", err)
	}
	orch.mu.Unlock()

	store := orch.evolutionStore.HistoryStore()
	expectations := map[string]int{
		interaction.EvolutionHistoryKindReflection:  1,
		interaction.EvolutionHistoryKindSelfControl: 1,
		interaction.EvolutionHistoryKindCapability:  1,
	}
	for kind, want := range expectations {
		_, total, err := store.List(ctx, interaction.EvolutionHistoryFilter{Kind: kind}, 10, 0)
		if err != nil {
			t.Fatalf("list %s: %v", kind, err)
		}
		if total != want {
			t.Fatalf("%s durable total=%d want=%d (repeat persist must be idempotent)", kind, total, want)
		}
	}
	reflections, _, err := store.List(ctx, interaction.EvolutionHistoryFilter{Kind: interaction.EvolutionHistoryKindReflection}, 10, 0)
	if err != nil || len(reflections) != 1 {
		t.Fatalf("reflection rows=%d err=%v", len(reflections), err)
	}
	var reflection RSIReflectionRecord
	if err := json.Unmarshal([]byte(reflections[0].PayloadJSON), &reflection); err != nil {
		t.Fatalf("decode reflection payload: %v", err)
	}
	if !reflection.Approved || reflection.OutboxEventID != "reflection-event:cand-reflect" {
		t.Fatalf("reflection authorization payload lost: %+v", reflection)
	}
	if reflections[0].SpaceID != "space-prod" {
		t.Fatalf("reflection owner scope lost: %+v", reflections[0])
	}
	selfControlRows, _, err := store.List(ctx, interaction.EvolutionHistoryFilter{Kind: interaction.EvolutionHistoryKindSelfControl}, 10, 0)
	if err != nil || len(selfControlRows) != 1 {
		t.Fatalf("self-control rows=%d err=%v", len(selfControlRows), err)
	}
	if selfControlRows[0].ActorID != "operator-alice" {
		t.Fatalf("self-control actor lost: %+v", selfControlRows[0])
	}
	capabilityRows, _, err := store.List(ctx, interaction.EvolutionHistoryFilter{Kind: interaction.EvolutionHistoryKindCapability}, 10, 0)
	if err != nil || len(capabilityRows) != 1 {
		t.Fatalf("capability rows=%d err=%v", len(capabilityRows), err)
	}
	if capabilityRows[0].ActorID != "publisher-1" || capabilityRows[0].TargetID != "cap.sim.read" {
		t.Fatalf("capability publisher/target lost: %+v", capabilityRows[0])
	}
}
