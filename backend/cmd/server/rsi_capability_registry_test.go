package main

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"

	coreeval "github.com/u-ai/backend/internal/evaluation"
)

func rsiCapabilityRequest(t *testing.T, payload any) coreeval.CapabilityRequest {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal capability payload: %v", err)
	}
	return coreeval.CapabilityRequest{Payload: raw}
}

func TestBuildRSICapabilityCheckerSetCoversFiveDomains(t *testing.T) {
	registry, err := BuildRSICapabilityCheckerSet()
	if err != nil {
		t.Fatalf("build capability registry: %v", err)
	}
	want := []string{
		"strategy@" + coreeval.CapabilityContractStrategyRanking,
		"skill@" + coreeval.CapabilityContractSkillDraft,
		"plugin@" + coreeval.CapabilityContractPluginHarness,
		"ui@" + coreeval.CapabilityContractUIDefinition,
		"workflow@" + coreeval.CapabilityContractWorkflowPreflight,
	}
	got := make([]string, 0, len(registry.Contracts()))
	for _, contract := range registry.Contracts() {
		got = append(got, contract.Key())
	}
	for _, key := range want {
		found := false
		for _, actual := range got {
			if actual == key {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing capability checker %s in %+v", key, got)
		}
	}

	ctx := context.Background()
	verdict, err := registry.EvaluateWithGate(ctx, coreeval.CapabilityContract{Kind: coreeval.CapabilityKindRetrieval, Name: "retrieval@missing"}, coreeval.CapabilityRequest{}, nil)
	if !errors.Is(err, coreeval.ErrCapabilityUnavailable) {
		t.Fatalf("unknown contract must be unavailable: verdict=%+v err=%v", verdict, err)
	}
	if verdict.Passed || len(verdict.Failures) != 0 {
		t.Fatalf("unknown contract must not pass: %+v", verdict)
	}
}

func TestRSICapabilityRealCheckersRejectInvalidDomainArtifacts(t *testing.T) {
	registry, err := BuildRSICapabilityCheckerSet()
	if err != nil {
		t.Fatalf("build capability registry: %v", err)
	}
	ctx := context.Background()

	cases := []struct {
		name     string
		kind     coreeval.CapabilityKind
		contract string
		payload  any
	}{
		{"plugin invalid manifest", coreeval.CapabilityKindPlugin, coreeval.CapabilityContractPluginHarness, map[string]any{"modules": "not-an-array"}},
		{"ui unknown component", coreeval.CapabilityKindUI, coreeval.CapabilityContractUIDefinition, map[string]any{"pageName": "p", "children": []any{map[string]any{"type": "does-not-exist"}}}},
		{"workflow missing dependency", coreeval.CapabilityKindWorkflow, coreeval.CapabilityContractWorkflowPreflight, map[string]any{"nodes": []any{map[string]any{"id": "n1", "dependsOn": []string{"ghost"}}}}},
		{"skill malformed frontmatter", coreeval.CapabilityKindSkill, coreeval.CapabilityContractSkillDraft, map[string]any{"raw": "not-a-skill"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			verdict, err := registry.EvaluateWithGate(ctx, coreeval.CapabilityContract{Kind: tc.kind, Name: tc.contract}, rsiCapabilityRequest(t, tc.payload), nil)
			if err == nil && verdict.Passed {
				t.Fatalf("invalid domain artifact must not pass: %+v", verdict)
			}
			if verdict.Passed {
				t.Fatalf("invalid domain artifact must not pass: %+v", verdict)
			}
			if len(verdict.Failures) == 0 {
				t.Fatalf("failing verdict must carry failures: %+v", verdict)
			}
			if verdict.Observation.Errored && verdict.Observation.Error == "" {
				t.Fatalf("errored observation must carry message: %+v", verdict)
			}
		})
	}
}

func TestRSICapabilityRealCheckersPassValidDomainArtifacts(t *testing.T) {
	registry, err := BuildRSICapabilityCheckerSet()
	if err != nil {
		t.Fatalf("build capability registry: %v", err)
	}
	ctx := context.Background()

	type testCase struct {
		kind     coreeval.CapabilityKind
		contract string
		payload  any
		metric   string
	}
	cases := []testCase{
		{coreeval.CapabilityKindPlugin, coreeval.CapabilityContractPluginHarness, map[string]any{
			"schemaVersion": 1,
			"plugin": map[string]any{
				"id": "example.com/demo", "name": map[string]any{"default": "Demo"}, "version": "1.0.0",
				"publisher": map[string]any{"id": "pub", "displayName": "Publisher"},
			},
			"compatibility": map[string]any{"minHostVersion": "1.0.0"},
			"modules":       []any{map[string]any{"id": "demo", "name": map[string]any{"default": "Demo"}}},
			"integrity":     map[string]any{"algorithm": "sha256"},
		}, "module_count"},
		{coreeval.CapabilityKindUI, coreeval.CapabilityContractUIDefinition, map[string]any{"pageName": "demo", "children": []any{map[string]any{"id": "text-1", "type": "text", "props": map[string]any{"content": "hello"}}}}, "component_count"},
		{coreeval.CapabilityKindWorkflow, coreeval.CapabilityContractWorkflowPreflight, map[string]any{"nodes": []any{map[string]any{"id": "n1"}}}, "node_count"},
		{coreeval.CapabilityKindSkill, coreeval.CapabilityContractSkillDraft, map[string]any{"raw": "---\nname: demo\n---\n# Demo\n"}, "field_count"},
		{coreeval.CapabilityKindStrategy, coreeval.CapabilityContractStrategyRanking, map[string]any{"config": map[string]any{"target": "tool_ranking", "version": "v1", "vectorWeight": 1, "keywordWeight": 0, "recencyWeight": 0, "topK": 5}, "items": []any{map[string]any{"id": "a", "vectorScore": 0.9}, map[string]any{"id": "b", "vectorScore": 0.1}}}, "ranked_count"},
	}
	for _, tc := range cases {
		t.Run(tc.contract, func(t *testing.T) {
			verdict, err := registry.EvaluateWithGate(ctx, coreeval.CapabilityContract{Kind: tc.kind, Name: tc.contract}, rsiCapabilityRequest(t, tc.payload), nil)
			if err != nil {
				t.Fatalf("evaluate returned error: %v", err)
			}
			if !verdict.Passed {
				t.Fatalf("valid domain artifact must pass: %+v", verdict)
			}
			value, ok := verdict.Observation.Metrics[tc.metric]
			if !ok {
				t.Fatalf("metric %s missing from %+v", tc.metric, verdict.Observation.Metrics)
			}
			if math.IsNaN(value) || math.IsInf(value, 0) {
				t.Fatalf("metric %s is not finite: %v", tc.metric, value)
			}
		})
	}
}

func TestRSICapabilityGateMetricPolicies(t *testing.T) {
	min := 0.0
	buildRegistry := func(observation coreeval.CapabilityObservation, checkErr error) *coreeval.CapabilityRegistry {
		checker, err := coreeval.NewFunctionCapabilityChecker(coreeval.CapabilityContract{Kind: coreeval.CapabilityKindPlugin, Name: "fixture"}, func(ctx context.Context, request coreeval.CapabilityRequest) (coreeval.CapabilityObservation, error) {
			return observation, checkErr
		})
		if err != nil {
			t.Fatalf("build fixture checker: %v", err)
		}
		registry, err := coreeval.NewCapabilityRegistry(checker)
		if err != nil {
			t.Fatalf("build registry: %v", err)
		}
		return registry
	}
	contract := coreeval.CapabilityContract{Kind: coreeval.CapabilityKindPlugin, Name: "fixture"}
	gate := coreeval.CapabilityGate{"score": {Min: &min}}

	ctx := context.Background()
	registry := buildRegistry(coreeval.CapabilityObservation{Errored: true, Error: "boom"}, nil)
	verdict, err := registry.EvaluateWithGate(ctx, contract, coreeval.CapabilityRequest{}, gate)
	if err != nil {
		t.Fatalf("checker error path returned error unexpectedly: %v", err)
	}
	if verdict.Passed || !verdict.Observation.Errored || !strings.Contains(verdict.Observation.Error, "boom") {
		t.Fatalf("checker error must surface: verdict=%+v", verdict)
	}

	badMetrics := []coreeval.CapabilityObservation{
		{Metrics: coreeval.CapabilityMetrics{"score": math.NaN()}},
		{Metrics: coreeval.CapabilityMetrics{"score": math.Inf(1)}},
		{Metrics: coreeval.CapabilityMetrics{"score": math.Inf(-1)}},
		{Metrics: coreeval.CapabilityMetrics{}},
	}
	for i, observation := range badMetrics {
		registry := buildRegistry(observation, nil)
		verdict, err := registry.EvaluateWithGate(ctx, contract, coreeval.CapabilityRequest{}, gate)
		if err != nil {
			t.Fatalf("case %d returned error: %v", i, err)
		}
		if verdict.Passed {
			t.Fatalf("case %d must fail: %+v", i, verdict)
		}
	}

	belowMin := buildRegistry(coreeval.CapabilityObservation{Metrics: coreeval.CapabilityMetrics{"score": -1}}, nil)
	verdict, err = belowMin.EvaluateWithGate(ctx, contract, coreeval.CapabilityRequest{}, gate)
	if err != nil || verdict.Passed {
		t.Fatalf("gate minimum must fail: verdict=%+v err=%v", verdict, err)
	}
}

func TestRSIProductionEvaluatorEvaluateCapabilityRequiresInjection(t *testing.T) {
	evaluator := NewRSIProductionEvaluator(nil, nil, nil)
	if _, err := evaluator.EvaluateCapability(context.Background(), coreeval.CapabilityContract{Kind: coreeval.CapabilityKindPlugin, Name: coreeval.CapabilityContractPluginHarness}, coreeval.CapabilityRequest{}, nil); err == nil {
		t.Fatalf("uninjected evaluator must not fabricate a capability verdict")
	}

	registry, err := BuildRSICapabilityCheckerSet()
	if err != nil {
		t.Fatalf("build capability registry: %v", err)
	}
	evaluator.capabilityRegistry = registry
	verdict, err := evaluator.EvaluateCapability(context.Background(), coreeval.CapabilityContract{Kind: coreeval.CapabilityKindPlugin, Name: coreeval.CapabilityContractPluginHarness}, rsiCapabilityRequest(t, map[string]any{
		"schemaVersion": 1,
		"plugin": map[string]any{
			"id": "example.com/demo", "name": map[string]any{"default": "Demo"}, "version": "1.0.0",
			"publisher": map[string]any{"id": "pub", "displayName": "Publisher"},
		},
		"compatibility": map[string]any{"minHostVersion": "1.0.0"},
		"modules":       []any{map[string]any{"id": "demo", "name": map[string]any{"default": "Demo"}}},
		"integrity":     map[string]any{"algorithm": "sha256"},
	}), nil)
	if err != nil || !verdict.Passed {
		t.Fatalf("injected evaluator must evaluate real checker: verdict=%+v err=%v", verdict, err)
	}
}
