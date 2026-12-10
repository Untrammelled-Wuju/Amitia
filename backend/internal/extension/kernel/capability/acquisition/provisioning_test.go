package acquisition

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
)

type fakeProvisioningPort struct {
	outcome *CandidateProvisioningOutcome
	err     error
	calls   int
	last    CandidateProvisioningRequest
}

func (f *fakeProvisioningPort) Provision(_ context.Context, request CandidateProvisioningRequest) (*CandidateProvisioningOutcome, error) {
	f.calls++
	f.last = request
	return f.outcome, f.err
}

type fakeCompensatingPort struct {
	fakeProvisioningPort
	compensated []CandidateProvisioningOutcome
}

func (f *fakeCompensatingPort) Compensate(_ context.Context, outcome CandidateProvisioningOutcome) error {
	f.compensated = append(f.compensated, outcome)
	return nil
}

func testProvisioningSpec() CandidateProvisioningSpec {
	return CandidateProvisioningSpec{
		Namespace:    "rsi.local",
		Name:         "demo-plugin",
		Version:      "1.0.0",
		CapabilityID: "automation.demo",
		Manifest:     json.RawMessage(`{"name":"demo-plugin"}`),
		EntryCode:    "export default {}",
		Permissions:  []string{"fs.read"},
		Experiment:   ExperimentRef{GoalID: "goal-1", CampaignID: "camp-1", SpaceID: "space-1"},
		Approval:     ApprovalRef{ApproverID: "device-1", ApprovalID: "appr-1"},
		Verifier:     VerifierRef{VerifierID: "device-1"},
	}
}

func TestProvisionedCandidateSourceBuildsAuthorityCandidate(t *testing.T) {
	source := NewExplicitSource()
	request := AcquisitionRequest{
		CapabilityID: "automation.demo",
		SpaceID:      "space-1",
		Provisioning: ptrSpec(testProvisioningSpec()),
	}
	candidates, err := source.Search(context.Background(), request)
	if err != nil {
		t.Fatalf("search error=%v", err)
	}
	if len(candidates) != 1 {
		t.Fatalf("candidates=%d want 1", len(candidates))
	}
	candidate := candidates[0]
	if candidate.Install.Method != InstallProvisioned {
		t.Fatalf("method=%q want %q", candidate.Install.Method, InstallProvisioned)
	}
	if candidate.ID == "" || candidate.PackageName != "rsi.local/demo-plugin" {
		t.Fatalf("candidate identity not derived from spec: %+v", candidate)
	}
	if len(candidate.Capabilities) != 1 || candidate.Capabilities[0] != "automation.demo" {
		t.Fatalf("capabilities=%v", candidate.Capabilities)
	}
	spec, ok := provisioningSpecFromCandidate(candidate)
	if !ok || spec.Name != "demo-plugin" || spec.EntryCode != "export default {}" {
		t.Fatalf("spec roundtrip failed: %+v ok=%v", spec, ok)
	}
	if spec.digest() == "" {
		t.Fatal("digest must be stable and non-empty")
	}
}

func TestProvisionedInstallerFailsClosedWithoutPort(t *testing.T) {
	installer := NewProvisionedInstaller(nil)
	candidate := CapabilityCandidate{ID: "provision:x", Metadata: map[string]any{provisioningMetadataKey: testProvisioningSpec()}}
	if _, err := installer.Install(context.Background(), candidate, DeploymentTarget{}); !errors.Is(err, ErrProvisioningUnavailable) {
		t.Fatalf("install error=%v want ErrProvisioningUnavailable", err)
	}
	err := installer.Rollback(context.Background(), InstalledCapability{Candidate: candidate, Provisioning: &CandidateProvisioningOutcome{Published: true}})
	if !errors.Is(err, ErrProvisioningUnavailable) {
		t.Fatalf("rollback error=%v want ErrProvisioningUnavailable", err)
	}
}

func TestProvisionedInstallerPublishesBoundProvider(t *testing.T) {
	outcome := &CandidateProvisioningOutcome{
		CandidateID:         "cand-1",
		ArtifactDigest:      "sha256:abc",
		ReleaseStatus:       "published",
		Published:           true,
		ProviderID:          "rsi.promoted.automation.demo",
		ProviderInstanceIDs: []capability.ProviderInstanceID{"rsi.promoted.automation.demo@sha256:abc"},
		ReceiptSummary:      "contract:2 passed",
	}
	port := &fakeProvisioningPort{outcome: outcome}
	installer := NewProvisionedInstaller(port)
	candidate := CapabilityCandidate{ID: "provision:x", Metadata: map[string]any{provisioningMetadataKey: testProvisioningSpec()}}

	installed, err := installer.Install(context.Background(), candidate, DeploymentTarget{SpaceID: "space-1"})
	if err != nil {
		t.Fatalf("install error=%v", err)
	}
	if port.calls != 1 || port.last.Spec.Name != "demo-plugin" {
		t.Fatalf("port calls=%d last=%+v", port.calls, port.last)
	}
	if installed.TransactionID == "" || installed.InstalledAt.IsZero() || installed.Provisioning != outcome {
		t.Fatalf("installed=%+v", installed)
	}
	if len(installed.ProviderIDs) != 1 || installed.ProviderIDs[0] != outcome.ProviderID {
		t.Fatalf("providerIds=%v", installed.ProviderIDs)
	}
	ready, err := installer.VerifyInstalledCapability(context.Background(), installed)
	if err != nil || !ready {
		t.Fatalf("verify ready=%v err=%v", ready, err)
	}

	compensator := &fakeCompensatingPort{fakeProvisioningPort: fakeProvisioningPort{outcome: outcome}}
	compensating := NewProvisionedInstaller(compensator)
	if err := compensating.Rollback(context.Background(), installed); err != nil {
		t.Fatalf("compensate error=%v", err)
	}
	if len(compensator.compensated) != 1 || compensator.compensated[0].CandidateID != "cand-1" {
		t.Fatalf("compensated=%+v", compensator.compensated)
	}
}

func TestProvisionedInstallerRejectsUnpublishedOutcome(t *testing.T) {
	port := &fakeProvisioningPort{outcome: &CandidateProvisioningOutcome{ReleaseStatus: "revoked", Published: false}}
	installer := NewProvisionedInstaller(port)
	candidate := CapabilityCandidate{ID: "provision:x", Metadata: map[string]any{provisioningMetadataKey: testProvisioningSpec()}}
	if _, err := installer.Install(context.Background(), candidate, DeploymentTarget{}); err == nil {
		t.Fatal("unpublished outcome must fail closed")
	}
}

func TestProvisionedAcquisitionUsesSingleAuthorityLifecycle(t *testing.T) {
	port := &fakeProvisioningPort{outcome: &CandidateProvisioningOutcome{
		CandidateID:    "cand-1",
		ArtifactDigest: "sha256:def",
		ReleaseStatus:  "published",
		Published:      true,
		ProviderID:     "rsi.promoted.automation.demo",
		ReceiptSummary: "contract:2 passed",
	}}
	installerRegistry := &InstallerRegistry{installers: map[InstallMethod]Installer{}}
	installerRegistry.Register(InstallProvisioned, NewProvisionedInstaller(port))

	sourceRegistry := NewSourceRegistry()
	sourceRegistry.Register(NewExplicitSource())
	service := &AcquisitionService{
		planner:           NewPlanner(NewSourceSearchService(sourceRegistry), NewPolicyEngine(), NewDeploymentPlanner()),
		registry:          sourceRegistry,
		installerRegistry: installerRegistry,
		resumeContexts:    map[string]CapabilityResumeContext{},
		discovered:        map[string]discoveredCandidate{},
	}

	request := AcquisitionRequest{
		CapabilityID: "automation.demo",
		SpaceID:      "space-1",
		Provisioning: ptrSpec(testProvisioningSpec()),
	}

	pending, err := service.Acquire(context.Background(), request, false)
	if !errors.Is(err, ErrApprovalRequired) {
		t.Fatalf("pending err=%v want ErrApprovalRequired", err)
	}
	if pending.State != StateAwaitingApproval || pending.ResumeToken == "" {
		t.Fatalf("pending=%+v", pending)
	}
	if port.calls != 0 {
		t.Fatalf("provision must not run before approval, calls=%d", port.calls)
	}

	result, err := service.Acquire(context.Background(), request, true)
	if err != nil {
		t.Fatalf("acquire err=%v", err)
	}
	if result.State != StateReady || !result.Installed || !result.Enabled {
		t.Fatalf("result state=%s installed=%v enabled=%v error=%s", result.State, result.Installed, result.Enabled, result.Error)
	}
	if result.Provisioning == nil || result.Provisioning.CandidateID != "cand-1" || result.Provisioning.ReleaseStatus != "published" {
		t.Fatalf("result provisioning=%+v", result.Provisioning)
	}
	if port.calls != 1 {
		t.Fatalf("provision calls=%d want 1", port.calls)
	}
}

func TestNormalAcquisitionPathUnaffectedByProvisioningSupport(t *testing.T) {
	source := NewExplicitSource()
	candidates, err := source.Search(context.Background(), AcquisitionRequest{
		CapabilityID: "skill.review",
		SourceURI:    "file:///tmp/skill.zip",
	})
	if err != nil {
		t.Fatalf("search error=%v", err)
	}
	if len(candidates) != 1 || candidates[0].Install.Method == InstallProvisioned {
		t.Fatalf("normal explicit path changed: %+v", candidates)
	}
}

func ptrSpec(spec CandidateProvisioningSpec) *CandidateProvisioningSpec { return &spec }
