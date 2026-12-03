package acquisition

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
)

type recordingSkillPort struct {
	importedPath string
	importedName string
	importedID   string
}

func (p *recordingSkillPort) ImportSkill(ctx context.Context, sourceURI, skillName, hash string) (string, error) {
	p.importedPath = sourceURI
	p.importedName = skillName
	p.importedID = "skill." + skillName
	return p.importedID, nil
}

func (p *recordingSkillPort) RemoveSkill(ctx context.Context, skillID string) error {
	return nil
}

func TestP03ModelWorkshopGeneratesValidatedSkillAndRejectsBoilerplate(t *testing.T) {
	ctx := context.Background()

	noModel := NewModelWorkshop(nil)
	if _, err := noModel.GenerateInstruction(ctx, "summarize meeting transcripts"); !errors.Is(err, ErrWorkshopModelUnavailable) {
		t.Fatalf("expected ErrWorkshopModelUnavailable, got %v", err)
	}

	stubModel := NewModelWorkshop(func(ctx context.Context, sys, prompt string) (string, error) {
		return `{"name":"generated.stub","description":"stub","body":"This skill was generated to fulfill the requirement: x\n\n- Review the skill content"}`, nil
	})
	if _, err := stubModel.GenerateInstruction(ctx, "summarize meeting transcripts"); !errors.Is(err, ErrWorkshopDraftInvalid) {
		t.Fatalf("expected stub draft to fail ErrWorkshopDraftInvalid, got %v", err)
	}

	realMockModel := NewModelWorkshop(func(ctx context.Context, sys, prompt string) (string, error) {
		return `{"name":"meeting.action_extractor","description":"Extract concrete owner and deadline action items from transcripts","displayName":"Meeting Action Extractor","body":"# Steps\n\n1. Parse speaker turns and timestamps.\n2. Extract tasks with owner and due date.\n3. Return grouped markdown action list."}`, nil
	})
	skillPort := &recordingSkillPort{}
	installer := NewGeneratedSkillInstaller(skillPort, realMockModel)
	installed, err := installer.Install(ctx, CapabilityCandidate{
		ID:           "cand-skill-1",
		Kind:         CandidateGeneratedSkill,
		Capabilities: []capability.CapabilityID{"meeting.extract"},
		Install: CandidateInstallDescriptor{
			Method: InstallGeneratedSkill,
			GeneratedSkill: &GeneratedSkillDescriptor{
				PromptStub:  "Extract concrete owner and deadline action items",
				Description: "Meeting action item extractor",
			},
		},
	}, DeploymentTarget{SpaceID: "space-main"})
	if err != nil {
		t.Fatalf("expected model-backed skill installation to pass, got %v", err)
	}
	if installed.TransactionID != "skill.meeting.action_extractor" || skillPort.importedName != "meeting.action_extractor" {
		t.Fatalf("unexpected installed skill result: %+v name=%q", installed, skillPort.importedName)
	}

	stubInstaller := NewGeneratedSkillInstaller(&recordingSkillPort{}, NewDefaultWorkshop())
	if _, err := stubInstaller.Install(ctx, CapabilityCandidate{
		ID:   "cand-skill-stub",
		Kind: CandidateGeneratedSkill,
		Install: CandidateInstallDescriptor{
			Method:         InstallGeneratedSkill,
			GeneratedSkill: &GeneratedSkillDescriptor{PromptStub: "stub skill"},
		},
	}, DeploymentTarget{SpaceID: "space-main"}); !errors.Is(err, ErrWorkshopDraftInvalid) {
		t.Fatalf("expected default boilerplate workshop to fail validation, got %v", err)
	}
}

func TestP03PluginCandidateBuildAndContractHarness(t *testing.T) {
	t.Chdir(t.TempDir())
	ctx := context.Background()
	sandboxRoot := ""
	catalog := NewCandidateCatalog()
	allowlist := DependencyAllowlist{"zod": true}
	policy := PermissionPolicy{PluginScope: "candidate", AllowedHosts: []string{"api.example.com"}}

	if _, err := BuildAndVerifyPluginCandidate(ctx, catalog, PluginCandidateBuildRequest{
		Namespace:    "acme",
		Name:         "badcore",
		Version:      "1.0.0",
		Capability:   "weather.query",
		SourcePath:   "/etc/passwd",
		EntryCode:    "export function run(){ return 1; }",
		ManifestJSON: `{"identity":{"name":"badcore"}}`,
		Policy:       policy,
		Allowlist:    allowlist,
		SandboxRoot:  sandboxRoot,
	}); err == nil {
		t.Fatal("expected Core/absolute path to fail build plan")
	}

	if _, err := BuildAndVerifyPluginCandidate(ctx, catalog, PluginCandidateBuildRequest{
		Namespace:    "acme",
		Name:         "empty",
		Version:      "1.0.0",
		Capability:   "weather.query",
		SourcePath:   "plugins-code/empty",
		EntryCode:    "export function run(){ return 1; }",
		ManifestJSON: `{}`,
		Policy:       policy,
		Allowlist:    allowlist,
		SandboxRoot:  sandboxRoot,
	}); !errors.Is(err, ErrCandidateInvalid) {
		t.Fatalf("expected empty manifest to fail ErrCandidateInvalid, got %v", err)
	}

	if _, err := BuildAndVerifyPluginCandidate(ctx, catalog, PluginCandidateBuildRequest{
		Namespace:    "acme",
		Name:         "badperm",
		Version:      "1.0.0",
		Capability:   "weather.query",
		SourcePath:   "plugins-code/badperm",
		ManifestJSON: `{"identity":{"name":"badperm"}}`,
		EntryCode:    "export function run(){ return 1; }",
		Permissions:  []CapabilityRequest{{Permission: "native.exec", Scope: "candidate"}},
		Policy:       policy,
		Allowlist:    allowlist,
		SandboxRoot:  sandboxRoot,
	}); !errors.Is(err, ErrPermissionNotApproved) {
		t.Fatalf("expected unauthorized native.exec permission to fail, got %v", err)
	}

	if _, err := BuildAndVerifyPluginCandidate(ctx, catalog, PluginCandidateBuildRequest{
		Namespace:    "acme",
		Name:         "brokenjs",
		Version:      "1.0.0",
		Capability:   "weather.query",
		SourcePath:   "plugins-code/brokenjs",
		ManifestJSON: `{"identity":{"name":"brokenjs"}}`,
		EntryCode:    "export function run() { SYNTAX_ERROR }",
		Policy:       policy,
		Allowlist:    allowlist,
		SandboxRoot:  sandboxRoot,
	}); err == nil || !strings.Contains(err.Error(), "SYNTAX_ERROR") {
		t.Fatalf("expected compilation error with full buildLog, got %v", err)
	}

	artifact, err := BuildAndVerifyPluginCandidate(ctx, catalog, PluginCandidateBuildRequest{
		Namespace:    "acme",
		Name:         "weather",
		Version:      "1.0.0",
		Capability:   "weather.query",
		Description:  "Query weather forecast",
		SourcePath:   "plugins-code/weather",
		ManifestJSON: `{"schemaVersion":1,"identity":{"namespace":"acme","name":"weather","version":"1.0.0"}}`,
		EntryCode:    `export function run(input) { return JSON.stringify({city: input.city || "Beijing", ok: true}); }`,
		Permissions:  []CapabilityRequest{{Permission: "network.http", Scope: "candidate", Resource: "https://api.example.com/v1"}},
		Licenses:     []string{"MIT"},
		Dependencies: []string{"zod@3.22.0"},
		Policy:       policy,
		Allowlist:    allowlist,
		SandboxRoot:  sandboxRoot,
		Cases: []ContractCase{
			{Name: "happy", Kind: HarnessFunctional, Input: []byte(`{"city":"Shanghai"}`), WantOutput: []byte(`{"city":"Shanghai","ok":true}`)},
			{Name: "neg_perm", Kind: HarnessNegativePermission, Input: []byte(`{}`), RequirePermission: "native.exec"},
		},
		Invoker: HarnessInvokerFunc(func(_ context.Context, input []byte) ([]byte, error) {
			if strings.Contains(string(input), "Shanghai") {
				return []byte(`{"city":"Shanghai","ok":true}`), nil
			}
			return []byte(`{"city":"unknown","ok":true}`), nil
		}),
	})
	if err != nil {
		t.Fatalf("expected valid candidate build+harness to succeed, got %v", err)
	}
	if !artifact.Receipt.Passed() || artifact.Report.Passed != 2 || artifact.Receipt.ArtifactDigest == "" {
		t.Fatalf("expected real passed receipt with digest, got %+v report=%+v", artifact.Receipt, artifact.Report)
	}
	if catalog.ProductionSees(artifact.Plugin.Key) {
		t.Fatalf("expected candidate %s not to leak into production registry", artifact.Plugin.Key)
	}

	chain := NewCreationChain()
	_, err = chain.Request(ctx, ArtifactRef{
		Key:      artifact.Plugin.Key,
		AuthorID: "plugin-author-1",
		Digest:   artifact.Receipt.ArtifactDigest,
	}, artifact.Receipt, Approval{ApproverID: "user-admin-1"})
	if err != nil {
		t.Fatalf("expected CreationChain request with harness receipt to succeed, got %v", err)
	}
}
