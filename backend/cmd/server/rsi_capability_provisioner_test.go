package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
)

func testReleaseRegistry(t *testing.T) *acquisition.ReleaseRegistry {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate release key: %v", err)
	}
	registry, err := acquisition.NewReleaseRegistry([]acquisition.SigningKey{{ID: "test-release", Public: pub, Private: priv}})
	if err != nil {
		t.Fatalf("release registry: %v", err)
	}
	return registry
}

type recordingProvisioner struct {
	calls int
}

func (p *recordingProvisioner) Provision(_ context.Context, request acquisition.CandidateProvisioningRequest) (*acquisition.CandidateProvisioningOutcome, error) {
	p.calls++
	return &acquisition.CandidateProvisioningOutcome{
		CandidateID:    "cand-" + request.Spec.Name,
		Published:      true,
		ProviderID:     capability.ProviderID("mock." + string(request.Spec.CapabilityID)),
		PluginKey:      request.Spec.Namespace + "." + request.Spec.Name + "@" + request.Spec.Version,
		ReadOnly:       !request.Spec.ReadWrite,
		ReleaseStatus:  "published",
		ReceiptSummary: "recorded",
	}, nil
}

func TestRSIAcquisitionEntriesShareSingleAuthority(t *testing.T) {
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi.db"))
	_, orch := newTestRSIRouter(db)
	orch.EnableSimulationFixtures()
	recorder := &recordingProvisioner{}
	orch.kernelContainer.SetAcquisitionProvisioner(recorder)
	ctx := context.Background()

	readOnly := RSIAcquireCapabilityRequest{Name: "shared-cap", Capability: "cap.shared", Permissions: []acquisition.CapabilityRequest{{Permission: "fs.write"}}}
	if _, err := orch.AcquireCapability(ctx, readOnly); err == nil || !strings.Contains(err.Error(), "cannot request write permission") {
		t.Fatalf("RSI entry permission rejection missing: %v", err)
	}

	spec := acquisition.CandidateProvisioningSpec{
		Namespace:    "rsi.local",
		Name:         "shared-cap",
		Version:      "1.0.0",
		CapabilityID: "cap.shared",
		Permissions:  []string{"fs.read"},
	}
	pending, err := orch.kernelContainer.AcquisitionService.Acquire(ctx, acquisition.AcquisitionRequest{
		CapabilityID: capability.ParseCapabilityID("cap.shared"),
		Provisioning: &spec,
	}, false)
	if !errors.Is(err, acquisition.ErrApprovalRequired) {
		t.Fatalf("ordinary entry must hit the same approval gate: %v", err)
	}
	if pending.ResumeToken == "" {
		t.Fatal("approval gate must issue a resume token")
	}
	if recorder.calls != 0 {
		t.Fatalf("provision ran before approval: %d", recorder.calls)
	}

	if _, err := orch.AcquireCapability(ctx, RSIAcquireCapabilityRequest{Name: "shared-cap", Capability: "cap.shared"}); err != nil {
		t.Fatalf("RSI entry failed: %v", err)
	}
	result, err := orch.kernelContainer.AcquisitionService.Acquire(ctx, acquisition.AcquisitionRequest{
		CapabilityID: capability.ParseCapabilityID("cap.shared"),
		Provisioning: &spec,
	}, true)
	if err != nil {
		t.Fatalf("ordinary entry failed: %v", err)
	}
	if result.State != acquisition.StateReady || result.Provisioning == nil || !result.Provisioning.Published {
		t.Fatalf("ordinary entry result=%+v provisioning=%+v", result.State, result.Provisioning)
	}
	if recorder.calls != 2 {
		t.Fatalf("both entries must call the single authority port, got %d calls", recorder.calls)
	}
}

func TestRSIReleaseAuthorityFailClosed(t *testing.T) {
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi.db"))
	_, orch := newTestRSIRouter(db)
	provisioner := newRSICapabilityProvisioner(orch)
	if _, _, err := provisioner.resolveReleaseAuthority(); err == nil || !strings.Contains(err.Error(), "release authority is not configured") {
		t.Fatalf("nil release authority must fail closed, got %v", err)
	}
	orch.kernelContainer.ReleaseRegistry = testReleaseRegistry(t)
	registry, keyID, err := provisioner.resolveReleaseAuthority()
	if err != nil {
		t.Fatalf("resolve with configured authority: %v", err)
	}
	if registry == nil || keyID != "test-release" {
		t.Fatalf("registry=%v keyID=%q", registry, keyID)
	}
}
