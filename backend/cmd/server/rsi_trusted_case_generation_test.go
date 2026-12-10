package main

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
	"github.com/u-ai/backend/internal/interaction"
	coresystem "github.com/u-ai/backend/internal/system"
)

func TestGeneratePluginContractCasesDeterministicAndContractDerived(t *testing.T) {
	first, err := GeneratePluginContractCases("plugin.echo", nil)
	if err != nil {
		t.Fatalf("generate cases: %v", err)
	}
	second, err := GeneratePluginContractCases("plugin.echo", nil)
	if err != nil {
		t.Fatalf("regenerate cases: %v", err)
	}
	if len(first) != 3 {
		t.Fatalf("expected functional, boundary and negative cases, got %d", len(first))
	}
	if !equalCandidateCases(first, second) {
		t.Fatalf("generated cases must be deterministic")
	}
	kinds := map[acquisition.HarnessKind]int{}
	for _, item := range first {
		if item.Capability != "plugin.echo" || item.Name == "" {
			t.Fatalf("case identity not derived from capability: %+v", item)
		}
		kinds[item.Kind]++
		if item.Timeout <= 0 || item.MaxOutputBytes <= 0 {
			t.Fatalf("case budget missing: %+v", item)
		}
	}
	if kinds[acquisition.HarnessFunctional] == 0 || kinds[acquisition.HarnessBoundary] == 0 || kinds[acquisition.HarnessNegativePermission] == 0 {
		t.Fatalf("generated case kinds incomplete: %+v", kinds)
	}
	var negative string
	for _, item := range first {
		if item.Kind == acquisition.HarnessNegativePermission {
			negative = item.RequirePermission
		}
	}
	if negative != "system:admin" {
		t.Fatalf("ungranted negative permission should default to system:admin, got %q", negative)
	}
	declared, err := GeneratePluginContractCases("plugin.echo", []string{"system:admin", "admin"})
	if err != nil {
		t.Fatalf("generate with declared permissions: %v", err)
	}
	for _, item := range declared {
		if item.Kind == acquisition.HarnessNegativePermission && item.RequirePermission != "*:write" {
			t.Fatalf("negative permission must avoid declared grants, got %q", item.RequirePermission)
		}
	}
	if _, err := GeneratePluginContractCases("", nil); err == nil {
		t.Fatalf("empty capability must fail closed")
	}
	if _, err := GeneratePluginContractCases("plugin.echo", []string{"system:admin", "admin", "*:write"}); err == nil {
		t.Fatalf("fully granted permission set must fail closed instead of fabricating a weak negative case")
	}
}

func TestGeneratedCasesAcceptedByTrustedStore(t *testing.T) {
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi_generated_cases.db"))
	store, err := NewRSITrustedCaseStore(coresystem.NewSettingsStore(db))
	if err != nil {
		t.Fatalf("trusted case store: %v", err)
	}
	generated, err := GeneratePluginContractCases("plugin.echo", nil)
	if err != nil {
		t.Fatalf("generate cases: %v", err)
	}
	if err := store.SetPluginCases("plugin.echo", generated); err != nil {
		t.Fatalf("generated cases must satisfy trusted store validation: %v", err)
	}
	stored, err := store.PluginCases(context.Background(), candidateFor("plugin.echo"), "plugin.echo")
	if err != nil {
		t.Fatalf("load stored cases: %v", err)
	}
	if !equalCandidateCases(stored, generated) {
		t.Fatalf("stored generated cases changed: %+v vs %+v", stored, generated)
	}
}

func TestTrustedPluginCaseSourceFallsBackToGeneratedAndNeverReadsCandidateCases(t *testing.T) {
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi_case_source.db"))
	store, err := NewRSITrustedCaseStore(coresystem.NewSettingsStore(db))
	if err != nil {
		t.Fatalf("trusted case store: %v", err)
	}
	source := RSITrustedPluginCaseSource(store)
	cand := candidateFor("plugin.new")
	cand.ID = "candidate-self-report"
	cases, err := source(context.Background(), cand, "plugin.new")
	if err != nil {
		t.Fatalf("source fallback: %v", err)
	}
	if len(cases) == 0 {
		t.Fatalf("expected generated fallback for uncased capability")
	}
	for _, item := range cases {
		if item.Name == "candidate-self-test" {
			t.Fatalf("candidate-authored cases must never enter the trusted source: %+v", item)
		}
	}
	registered := []acquisition.CandidateContractCase{
		{Name: "registered.functional", Kind: acquisition.HarnessFunctional, Capability: "plugin.registered", Input: []byte(`{}`)},
		{Name: "registered.negative", Kind: acquisition.HarnessNegativePermission, Capability: "plugin.registered", RequirePermission: "system:admin"},
	}
	if err := store.SetPluginCases("plugin.registered", registered); err != nil {
		t.Fatalf("register cases: %v", err)
	}
	preferred, err := source(context.Background(), candidateFor("plugin.registered"), "plugin.registered")
	if err != nil {
		t.Fatalf("source registered: %v", err)
	}
	if !equalCandidateCases(preferred, registered) {
		t.Fatalf("registered cases must win over generation: %+v", preferred)
	}
}

func TestValidateTrustedPluginReceiptAcceptsGeneratedCasePlan(t *testing.T) {
	generated, err := GeneratePluginContractCases("plugin.receipt", nil)
	if err != nil {
		t.Fatalf("generate cases: %v", err)
	}
	req := acquisition.CandidateContractRequest{
		CandidateID:    "candidate-1",
		Namespace:      "workspace",
		Capability:     "plugin.receipt",
		DefinitionHash: "definition-hash",
		Cases:          generated,
	}
	receipt := acquisition.CandidateExecutionReceipt{
		CandidateID:    req.CandidateID,
		Namespace:      req.Namespace,
		Capability:     req.Capability,
		DefinitionHash: req.DefinitionHash,
		Generation:     1,
		InstanceID:     "instance-1",
		VerifierID:     "independent-verifier",
		ExecutedAt:     time.Now().UTC(),
		Cases:          make([]acquisition.CandidateExecutionCaseResult, 0, len(generated)),
	}
	for _, item := range generated {
		receipt.Cases = append(receipt.Cases, acquisition.CandidateExecutionCaseResult{
			Name:    item.Name,
			Kind:    item.Kind,
			Status:  acquisition.HarnessPass,
			Calls:   1,
			Elapsed: time.Millisecond,
		})
	}
	receipt.Passed = len(generated)
	receipt.Calls = len(generated)
	receipt.NegativeCases = 1
	receipt.NegativePassed = 1
	receipt.Verdict = acquisition.HarnessPass
	if err := validateTrustedPluginReceipt(req, receipt); err != nil {
		t.Fatalf("generated case plan must satisfy trusted receipt validation: %v", err)
	}
	if !receipt.PromotionEligible() {
		t.Fatalf("generated case receipt must stay promotion eligible when verdict passes")
	}
}

func equalCandidateCases(left, right []acquisition.CandidateContractCase) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i].Name != right[i].Name || left[i].Kind != right[i].Kind ||
			left[i].Capability != right[i].Capability || left[i].RequirePermission != right[i].RequirePermission ||
			string(left[i].Input) != string(right[i].Input) {
			return false
		}
	}
	return true
}

func candidateFor(targetID string) interaction.EvolutionCandidate {
	return interaction.EvolutionCandidate{TargetKind: interaction.EvolutionTargetKindPlugin, TargetID: targetID}
}
