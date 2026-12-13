package main

import (
	"context"
	"testing"

	"github.com/u-ai/backend/internal/meta"
	metapolicy "github.com/u-ai/backend/internal/meta/policy"
)

func TestRSIMetaStagnationDerivedFromPlateauLimit(t *testing.T) {
	cases := []struct {
		noGain int
		limit  int
		want   int
	}{
		{noGain: 0, limit: 2, want: 0},
		{noGain: 1, limit: 2, want: 0},
		{noGain: 2, limit: 2, want: 1},
		{noGain: 4, limit: 2, want: 3},
		{noGain: 3, limit: 0, want: 0},
	}
	for _, item := range cases {
		if got := metaStagnation(item.noGain, item.limit); got != item.want {
			t.Fatalf("metaStagnation(%d,%d)=%d want %d", item.noGain, item.limit, got, item.want)
		}
	}
}

func TestRSIMetaMinGainPermilleGatesPromotion(t *testing.T) {
	ctx := context.Background()
	o, _ := newNextRoundWiringEnv(t)
	mc := o.metaController
	patch, err := metapolicy.ApplyCandidate(metapolicy.DefaultMetaPolicy(), map[string]int{"early_stop.min_gain_permille": 50})
	if err != nil {
		t.Fatalf("apply min gain patch: %v", err)
	}
	mc.mu.Lock()
	mc.activePolicy = patch
	mc.mu.Unlock()

	next := metapolicy.DefaultMetaPolicy()
	next.Priority.Values["novelty_weight_permille"] = 200
	adj, applied, err := mc.AdjudicateAndApplyPolicy(ctx, "operator-alice", "meta-cand-1", next, 0.70, 0.73, true, true, 0)
	if err != nil {
		t.Fatalf("adjudicate: %v", err)
	}
	if applied || adj.Verdict == meta.VerdictProven {
		t.Fatalf("低于 min_gain_permille 的提升不得晋升: adj=%+v applied=%t", adj, applied)
	}

	adj, applied, err = mc.AdjudicateAndApplyPolicy(ctx, "operator-alice", "meta-cand-2", next, 0.70, 0.80, true, true, 0)
	if err != nil {
		t.Fatalf("adjudicate: %v", err)
	}
	if !applied || adj.Verdict != meta.VerdictProven {
		t.Fatalf("高于 min_gain_permille 的提升应晋升: adj=%+v applied=%t", adj, applied)
	}
}

func TestRSIMetaStagnationBlocksPromotion(t *testing.T) {
	ctx := context.Background()
	o, _ := newNextRoundWiringEnv(t)
	mc := o.metaController
	next := metapolicy.DefaultMetaPolicy()
	next.Priority.Values["novelty_weight_permille"] = 200
	adj, applied, err := mc.AdjudicateAndApplyPolicy(ctx, "operator-alice", "meta-cand-1", next, 0.70, 0.90, true, true, metaStagnation(3, 2))
	if err != nil {
		t.Fatalf("adjudicate: %v", err)
	}
	if applied || adj.Verdict != meta.VerdictNoGain {
		t.Fatalf("停滞期内的提升不得晋升: adj=%+v applied=%t", adj, applied)
	}
}

func TestRSIMetaVetoHistorySurvivesRestart(t *testing.T) {
	ctx := context.Background()
	o, _ := newNextRoundWiringEnv(t)
	mc := o.metaController
	r0603MockHistory(t, mc)
	runner := &RSICampaignRunner{orch: o}

	first, err := runner.MaintainMetaPolicy(ctx)
	if err != nil || !first.Applied {
		t.Fatalf("首次维护应晋升: %+v err=%v", first, err)
	}
	promoted := mc.ActivePolicy().Digest()

	worse := 0.0
	r0603RecordOutcome(t, mc, "cand-hub", "cand-worse", 1, 100, &worse, "")
	second, err := runner.MaintainMetaPolicy(ctx)
	if err != nil || !second.RolledBack || second.Vetoed != promoted {
		t.Fatalf("劣化应回退并否决: %+v err=%v", second, err)
	}
	if snap := mc.Snapshot(); snap.VetoedPolicies[promoted] != "rolled_back" {
		t.Fatalf("内存快照应包含否决记录: %+v", snap.VetoedPolicies)
	}

	restarted, err := NewRSIMetaController(o.db)
	if err != nil {
		t.Fatalf("重建 meta controller: %v", err)
	}
	snap := restarted.Snapshot()
	if snap.VetoedPolicies[promoted] != "rolled_back" {
		t.Fatalf("重启后不得遗忘有效否决: %+v", snap.VetoedPolicies)
	}

	restartedRunner := &RSICampaignRunner{orch: &rsiOrchestrator{db: o.db, evolutionStore: o.evolutionStore, metaController: restarted}}
	third, err := restartedRunner.MaintainMetaPolicy(ctx)
	if err != nil {
		t.Fatalf("重启后维护: %v", err)
	}
	if third.Applied || third.Vetoed != promoted {
		t.Fatalf("重启后被否决策略不得再次晋升: %+v", third)
	}
	if restarted.ActivePolicy().Digest() != metapolicy.DefaultMetaPolicy().Digest() {
		t.Fatalf("重启后应保持基线策略: %s", restarted.ActivePolicy().Digest())
	}
}
