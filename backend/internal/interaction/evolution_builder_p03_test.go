package interaction

import (
	"errors"
	"strings"
	"testing"
)

const evolutionTestPluginManifest = `{"schemaVersion":1,"plugin":{"id":"com.example/test-plugin","name":{"default":"Test"},"version":"1.0.0","publisher":{"id":"com.example","displayName":"Example"}},"compatibility":{"minHostVersion":"1.0.0"},"modules":[{"id":"main","name":{"default":"Main"},"runtime":{"adapter":"amitia.javascript","entry":"index.js"},"contributions":[{"id":"count","kind":"tool","adapter":"tool","contractVersion":1,"name":{"default":"Count"},"spec":{"toolId":"count"}}]}],"integrity":{"algorithm":"sha256","contentTreeHash":"test"}}`

func TestP03ToolRankingCandidateRejectsInvalidWeights(t *testing.T) {
	for _, tc := range []struct{ lexical, domain, usage, explicit string }{
		{"", "1", "0", "0"},
		{"invalid", "1", "0", "0"},
		{"NaN", "1", "0", "0"},
		{"-1", "1", "0", "0"},
		{"0", "0", "0", "0"},
	} {
		ws := NewEvolutionBuildWorkspace()
		_, err := NewEvolutionStrategyBuilder(ws).Build(EvolutionProposal{ID: "proposal", Kind: EvolutionTargetKindStrategy, Target: ToolRankingStrategyTarget}, CandidateSnapshot{Target: ToolRankingStrategyTarget, Revision: "r1", Payload: map[string]string{"kind": "strategy", "lexical": tc.lexical, "domain": tc.domain, "usage": tc.usage, "explicit": tc.explicit}})
		if !errors.Is(err, ErrEvolutionDomain) {
			t.Fatalf("invalid weights %+v must be rejected: %v", tc, err)
		}
	}
}

func TestP03StrategyBuilderAndLoaderProduceDistinctOutputs(t *testing.T) {
	ws := NewEvolutionBuildWorkspace()
	builder := NewEvolutionStrategyBuilder(ws)

	items := []StrategyScoreItem{
		{ID: "doc-vec", VectorScore: 0.95, KeywordScore: 0.10, RecencyScore: 0.50},
		{ID: "doc-kw", VectorScore: 0.10, KeywordScore: 0.95, RecencyScore: 0.50},
	}

	candVec, err := builder.Build(
		EvolutionProposal{ID: "prop-vec", GoalID: "goal-p03-1", Kind: EvolutionTargetKindStrategy, Target: "memory.ranker"},
		CandidateSnapshot{
			Target:   "memory.ranker",
			Revision: "r1",
			Payload: map[string]string{
				"kind":          "strategy",
				"vectorWeight":  "0.80",
				"keywordWeight": "0.10",
				"recencyWeight": "0.10",
				"topK":          "2",
			},
		},
	)
	if err != nil {
		t.Fatalf("build vector strategy failed: %v", err)
	}
	if err := ValidateCandidateArtifact(ws, candVec); err != nil {
		t.Fatalf("validate valid strategy artifact failed: %v", err)
	}
	cfgVec, err := LoadStrategyConfigFromWorkspace(ws, candVec.ArtifactRef)
	if err != nil {
		t.Fatalf("load strategy config failed: %v", err)
	}

	candKW, err := builder.Build(
		EvolutionProposal{ID: "prop-kw", GoalID: "goal-p03-1", Kind: EvolutionTargetKindStrategy, Target: "memory.ranker"},
		CandidateSnapshot{
			Target:   "memory.ranker",
			Revision: "r2",
			Payload: map[string]string{
				"kind":          "strategy",
				"vectorWeight":  "0.10",
				"keywordWeight": "0.80",
				"recencyWeight": "0.10",
				"topK":          "2",
			},
		},
	)
	if err != nil {
		t.Fatalf("build keyword strategy failed: %v", err)
	}
	cfgKW, err := LoadStrategyConfigFromWorkspace(ws, candKW.ArtifactRef)
	if err != nil {
		t.Fatalf("load keyword config failed: %v", err)
	}

	loader := NewStrategyCandidateLoader()
	if err := loader.Activate(cfgVec); err != nil {
		t.Fatalf("activate vec config failed: %v", err)
	}
	activeVec, ok := loader.Active("memory.ranker")
	if !ok {
		t.Fatal("expected active vec strategy")
	}
	rankedVec, err := RankWithStrategyConfig(activeVec, items)
	if err != nil || len(rankedVec) != 2 || rankedVec[0].ID != "doc-vec" {
		t.Fatalf("expected doc-vec first under vec strategy, got %+v err=%v", rankedVec, err)
	}

	if err := loader.StageCandidate(candKW.ID, cfgKW); err != nil {
		t.Fatalf("stage kw candidate failed: %v", err)
	}
	if err := loader.Activate(cfgKW); err != nil {
		t.Fatalf("activate kw config failed: %v", err)
	}
	activeKW, ok := loader.Active("memory.ranker")
	if !ok {
		t.Fatal("expected active kw strategy")
	}
	rankedKW, err := RankWithStrategyConfig(activeKW, items)
	if err != nil || len(rankedKW) != 2 || rankedKW[0].ID != "doc-kw" {
		t.Fatalf("expected doc-kw first under kw strategy, got %+v err=%v", rankedKW, err)
	}

	rolledBack, err := loader.Rollback("memory.ranker")
	if err != nil || rolledBack.Version != "r1" {
		t.Fatalf("expected rollback to r1, got %+v err=%v", rolledBack, err)
	}

	if err := ws.Write(candVec.ArtifactRef, []byte(`{"tampered":true}`)); err != nil {
		t.Fatalf("tamper write failed: %v", err)
	}
	if err := ValidateCandidateArtifact(ws, candVec); err == nil {
		t.Fatal("expected ValidateCandidateArtifact to reject tampered artifact")
	}
}

func TestP03SkillAndPluginBuildersRejectEmptyOrStubArtifacts(t *testing.T) {
	ws := NewEvolutionBuildWorkspace()
	skillBuilder := NewEvolutionSkillBuilder(ws)

	if _, err := skillBuilder.Build(
		EvolutionProposal{ID: "prop-skill-stub", Kind: EvolutionTargetKindSkill, Target: "skill.bad"},
		CandidateSnapshot{
			Target:   "skill.bad",
			Revision: "r1",
			Payload: map[string]string{
				"kind":         "skill",
				"instructions": "Review the skill content",
			},
		},
	); err == nil {
		t.Fatal("expected boilerplate stub skill to fail")
	}

	goodSkill, err := skillBuilder.Build(
		EvolutionProposal{ID: "prop-skill-ok", Kind: EvolutionTargetKindSkill, Target: "skill.digest"},
		CandidateSnapshot{
			Target:   "skill.digest",
			Revision: "r1",
			Payload: map[string]string{
				"kind":          "skill",
				"skillMarkdown": "---\nname: skill.digest\ndescription: Summarize daily notes\n---\n\n# Steps\n\n1. Read notes.\n",
			},
		},
	)
	if err != nil {
		t.Fatalf("expected valid skill build, got %v", err)
	}
	if err := ValidateCandidateArtifact(ws, goodSkill); err != nil {
		t.Fatalf("validate valid skill artifact failed: %v", err)
	}

	pluginBuilder := NewEvolutionPluginBuilder(ws)
	for _, tc := range []struct{ manifest, entry, want string }{
		{"", "code", "缺少 manifest.json"},
		{evolutionTestPluginManifest, "", "缺少入口源码"},
		{strings.Replace(evolutionTestPluginManifest, `"entry":"index.js"`, `"entry":"missing.js"`, 1), "code", "不在候选源码中"},
		{`{"unknown":true}`, "code", "unknown field"},
	} {
		_, err := pluginBuilder.Build(EvolutionProposal{ID: "invalid-plugin", Kind: EvolutionTargetKindPlugin, Target: "plugin.invalid"}, CandidateSnapshot{Target: "plugin.invalid", Revision: "r1", Payload: map[string]string{"kind": "plugin", "manifestJson": tc.manifest, "entryCode": tc.entry}})
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("invalid plugin accepted or error lost: %v", err)
		}
	}
	if _, err := pluginBuilder.Build(
		EvolutionProposal{ID: "prop-plugin-empty", Kind: EvolutionTargetKindPlugin, Target: "plugin.empty"},
		CandidateSnapshot{
			Target:   "plugin.empty",
			Revision: "r1",
			Payload: map[string]string{
				"kind":         "plugin",
				"manifestJson": "{}",
			},
		},
	); err == nil {
		t.Fatal("expected empty manifest.json to fail")
	}

	goodPlugin, err := pluginBuilder.Build(
		EvolutionProposal{ID: "prop-plugin-ok", Kind: EvolutionTargetKindPlugin, Target: "plugin.weather"},
		CandidateSnapshot{
			Target:   "plugin.weather",
			Revision: "r1",
			Payload: map[string]string{
				"kind":         "plugin",
				"manifestJson": evolutionTestPluginManifest,
				"entryCode":    `exports.activate = async (ctx) => { ctx.handlers.bindTool("count", async (input) => ({count: input.text.length})); };`,
			},
		},
	)
	if err != nil {
		t.Fatalf("expected valid plugin build, got %v", err)
	}
	if err := ValidateCandidateArtifact(ws, goodPlugin); err != nil {
		t.Fatalf("validate valid plugin artifact failed: %v", err)
	}
	entryPath := strings.TrimSuffix(goodPlugin.ArtifactRef, "manifest.json") + goodPlugin.EntryPoint
	if err := ws.Write(entryPath, []byte("export function run() { return 'modified'; }")); err != nil {
		t.Fatal(err)
	}
	if err := ValidateCandidateArtifact(ws, goodPlugin); err == nil {
		t.Fatal("expected plugin entry modification to invalidate artifact digest")
	}
}
