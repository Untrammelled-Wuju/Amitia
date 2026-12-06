package main

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	extensionkernel "github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/interaction"
)

func TestRSIToolRankingCandidateResumesFromPersistentStore(t *testing.T) {
	ctx := context.Background()
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi.db"))
	store, err := interaction.NewPersistentEvolutionStore(db)
	if err != nil {
		t.Fatal(err)
	}
	ws, err := interaction.NewPersistentEvolutionBuildWorkspace(db)
	if err != nil {
		t.Fatal(err)
	}
	goal, _, err := store.UpsertGoalFromOrigin(ctx, interaction.EvolutionGoal{SpaceID: "space-a", TargetKind: interaction.EvolutionTargetKindStrategy, TargetID: interaction.ToolRankingStrategyTarget, Objective: "improve selection", Scope: "space-a"})
	if err != nil {
		t.Fatal(err)
	}
	candidate, err := interaction.NewEvolutionStrategyBuilder(ws).Build(interaction.EvolutionProposal{ID: "restart-proposal", GoalID: goal.ID, Kind: interaction.EvolutionTargetKindStrategy, Target: interaction.ToolRankingStrategyTarget}, interaction.CandidateSnapshot{Target: interaction.ToolRankingStrategyTarget, Revision: "v1", Payload: map[string]string{"kind": "strategy", "lexical": "1", "domain": "0", "usage": "0", "explicit": "0"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Add(candidate); err != nil {
		t.Fatal(err)
	}
	store, err = interaction.NewPersistentEvolutionStore(db)
	if err != nil {
		t.Fatal(err)
	}
	ws, err = interaction.NewPersistentEvolutionBuildWorkspace(db)
	if err != nil {
		t.Fatal(err)
	}
	registry := capability.NewToolRegistry()
	if err := registry.Register(ctx, capability.ToolDefinition{ID: "tool-memory", Name: "memory_search", ModelName: "memory_search", Enabled: true, InputSchema: json.RawMessage(`{"type":"object"}`), Metadata: map[string]any{"keywords": []string{"memory"}}}); err != nil {
		t.Fatal(err)
	}
	evaluator := NewRSIProductionEvaluator(ws, nil, &extensionkernel.Container{ToolFacade: extensionkernel.NewToolFacade(registry, nil)})
	evaluator.candidateStore = store
	result, err := evaluator.EvaluateToolRankingCandidate(ctx, candidate.ID, extensionkernel.InvocationScope{SpaceID: "space-a"}, "memory search", 5)
	if err != nil || len(result.Selected) != 1 || result.Selected[0].Tool.ID != "tool-memory" {
		t.Fatalf("persisted candidate cannot be evaluated: %+v %v", result, err)
	}
	if _, err := evaluator.EvaluateToolRankingCandidate(ctx, candidate.ID, extensionkernel.InvocationScope{SpaceID: "space-b"}, "memory search", 5); err == nil {
		t.Fatal("persisted candidate must not cross spaces")
	}
}

func TestRSIToolRankingArtifactEvaluatesProductionSelectorInIsolation(t *testing.T) {
	ctx := context.Background()
	ws := interaction.NewEvolutionBuildWorkspace()
	registry := capability.NewToolRegistry()
	for _, definition := range []capability.ToolDefinition{
		{ID: "tool-document", Name: "document_memory", ModelName: "document_memory", Enabled: true, InputSchema: json.RawMessage(`{"type":"object"}`), Metadata: map[string]any{"keywords": []string{"memory"}, "tags": []string{"memory"}, "domains": []string{"document"}}},
		{ID: "tool-code", Name: "code_lookup", ModelName: "code_lookup", Enabled: true, InputSchema: json.RawMessage(`{"type":"object"}`), Metadata: map[string]any{"keywords": []string{"code"}, "domains": []string{"code"}}},
	} {
		if err := registry.Register(ctx, definition); err != nil {
			t.Fatal(err)
		}
	}
	facade := extensionkernel.NewToolFacade(registry, nil)
	evaluator := NewRSIProductionEvaluator(ws, nil, &extensionkernel.Container{ToolFacade: facade})
	store := interaction.NewEvolutionStore()
	goal, _, err := store.UpsertGoalFromOrigin(ctx, interaction.EvolutionGoal{SpaceID: "test-space", CharacterID: "test-character", ConversationID: "test-conversation", TargetKind: interaction.EvolutionTargetKindStrategy, TargetID: interaction.ToolRankingStrategyTarget, Objective: "improve tool ranking", Scope: "test-space"})
	if err != nil {
		t.Fatal(err)
	}
	evaluator.candidateStore = store
	build := func(id, revision, lexical, domain string) interaction.EvolutionCandidate {
		t.Helper()
		candidate, err := interaction.NewEvolutionStrategyBuilder(ws).Build(interaction.EvolutionProposal{ID: id, GoalID: goal.ID, Kind: interaction.EvolutionTargetKindStrategy, Target: interaction.ToolRankingStrategyTarget}, interaction.CandidateSnapshot{Target: interaction.ToolRankingStrategyTarget, Revision: revision, Payload: map[string]string{"kind": "strategy", "lexical": lexical, "domain": domain, "usage": "0", "explicit": "0"}})
		if err != nil {
			t.Fatal(err)
		}
		if err := store.Add(candidate); err != nil {
			t.Fatal(err)
		}
		return candidate
	}
	lexical := build("lexical-proposal", "r1", "1", "0")
	domain := build("domain-proposal", "r1", "0", "1")
	if lexical.SnapshotHash == domain.SnapshotHash || lexical.ArtifactRef == domain.ArtifactRef {
		t.Fatal("different ranking weights must produce different snapshots and artifact paths")
	}
	scope := extensionkernel.InvocationScope{SpaceID: "test-space", CharacterID: "test-character", ConversationID: "test-conversation"}
	a, err := evaluator.EvaluateToolRankingCandidate(ctx, lexical.ID, scope, "code memory", 2)
	if err != nil || len(a.Selected) != 2 || a.Selected[0].Tool.ID != "tool-document" {
		t.Fatalf("lexical evaluation: %+v %v", a, err)
	}
	b, err := evaluator.EvaluateToolRankingCandidate(ctx, domain.ID, scope, "code memory", 2)
	if err != nil || len(b.Selected) != 2 || b.Selected[0].Tool.ID != "tool-code" {
		t.Fatalf("domain evaluation: %+v %v", b, err)
	}
	if facade.RankingPolicy().Version() != capability.RankingVersionLexical || facade.RankingPolicy().Rankings() != 0 {
		t.Fatal("candidate evaluation changed live ranking")
	}
	if outcome, err := evaluator.Evaluate(ctx, domain, RSIEvolutionCycleRequest{}, "cycle", time.Now()); !errors.Is(err, ErrProductionEvaluatorUnavailable) || outcome.Receipt.Digest != "" {
		t.Fatalf("ranking without trusted cases must not generate a verdict: %+v %v", outcome, err)
	}
	if _, err := evaluator.EvaluateToolRankingCandidate(ctx, domain.ID, scope, "code memory", 2); err != nil {
		t.Fatalf("repeated isolated evaluation failed: %v", err)
	}
	for _, foreign := range []extensionkernel.InvocationScope{{SpaceID: "foreign", CharacterID: "test-character", ConversationID: "test-conversation"}, {SpaceID: "test-space", CharacterID: "foreign", ConversationID: "test-conversation"}, {SpaceID: "test-space", CharacterID: "test-character", ConversationID: "foreign"}} {
		if _, err := evaluator.EvaluateToolRankingCandidate(ctx, domain.ID, foreign, "code memory", 2); err == nil {
			t.Fatalf("foreign scope must be rejected: %+v", foreign)
		}
	}
	if err := ws.Write(domain.ArtifactRef, []byte(`{"tampered":true}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := evaluator.EvaluateToolRankingCandidate(ctx, domain.ID, scope, "code memory", 2); err == nil {
		t.Fatal("tampered artifact must be rejected")
	}
	usageCfg := interaction.CandidateSnapshot{Target: interaction.ToolRankingStrategyTarget, Revision: "r4", Payload: map[string]string{"kind": "strategy", "lexical": "1", "domain": "0", "usage": "1", "explicit": "0"}}
	usage, err := interaction.NewEvolutionStrategyBuilder(ws).Build(interaction.EvolutionProposal{ID: "usage-proposal-2", GoalID: goal.ID, Kind: interaction.EvolutionTargetKindStrategy, Target: interaction.ToolRankingStrategyTarget}, usageCfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Add(usage); err != nil {
		t.Fatal(err)
	}
	if _, err := evaluator.EvaluateToolRankingCandidate(ctx, usage.ID, scope, "code memory", 2); !errors.Is(err, capability.ErrRankingStrategyMissing) {
		t.Fatalf("missing usage evidence must be rejected: %v", err)
	}
}

func TestRSIProductionEvaluationRequiresExecutionVerifier(t *testing.T) {
	ws := interaction.NewEvolutionBuildWorkspace()
	cases := []struct {
		kind    string
		payload map[string]string
	}{
		{interaction.EvolutionTargetKindSkill, map[string]string{"kind": "skill", "skillMarkdown": "---\nname: skill.digest\ndescription: Summarize daily notes\n---\n\n# Steps\n\n1. Read the daily notes and produce a concise summary.\n"}},
		{interaction.EvolutionTargetKindPlugin, map[string]string{"kind": "plugin", "manifestJson": rsiTestHostManifest, "entryCode": `exports.activate = async (ctx) => { ctx.handlers.bindTool("weather", async (input) => input); };`}},
	}
	for _, tc := range cases {
		t.Run(tc.kind, func(t *testing.T) {
			builder, err := selectEvolutionBuilder(tc.kind, ws)
			if err != nil {
				t.Fatal(err)
			}
			cand, err := builder.Build(interaction.EvolutionProposal{ID: "proposal-" + tc.kind, Kind: tc.kind, Target: "test." + tc.kind}, interaction.CandidateSnapshot{Target: "test." + tc.kind, Revision: "r1", Payload: tc.payload})
			if err != nil {
				t.Fatal(err)
			}
			evaluator := NewRSIProductionEvaluator(ws, nil, nil)
			outcome, err := evaluator.Evaluate(context.Background(), cand, RSIEvolutionCycleRequest{}, "cycle", time.Now())
			if !errors.Is(err, ErrProductionEvaluatorUnavailable) || outcome.Receipt.Digest != "" {
				t.Fatalf("expected unavailable without receipt, got outcome=%+v err=%v", outcome, err)
			}
			if tc.kind == interaction.EvolutionTargetKindPlugin {
				original := errors.New("plugin execution original error")
				evaluator.pluginRunner = func(context.Context, interaction.EvolutionCandidate, []byte) ([]byte, error) { return nil, original }
				_, err = evaluator.Evaluate(context.Background(), cand, RSIEvolutionCycleRequest{}, "cycle", time.Now())
				if !errors.Is(err, original) {
					t.Fatalf("plugin execution error lost: %v", err)
				}
				evaluator.pluginRunner = func(context.Context, interaction.EvolutionCandidate, []byte) ([]byte, error) {
					return []byte(`{"ok":true}`), nil
				}
				outcome, err = evaluator.Evaluate(context.Background(), cand, RSIEvolutionCycleRequest{}, "cycle", time.Now())
				if !errors.Is(err, ErrProductionEvaluatorUnavailable) || outcome.Receipt.Digest != "" {
					t.Fatalf("unverified plugin must not receive a verdict: outcome=%+v err=%v", outcome, err)
				}
			}
		})
	}
}
