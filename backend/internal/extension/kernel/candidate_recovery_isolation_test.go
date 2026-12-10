package kernel

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/domain"
)

type failingQuarantineRepository struct {
	domain.InstallationRepository
	err error
}

func (r failingQuarantineRepository) PutInstallation(ctx context.Context, inst domain.ExtensionInstallation) error {
	if inst.EnablementState == domain.EnablementRequiresRecovery {
		return r.err
	}
	return r.InstallationRepository.PutInstallation(ctx, inst)
}

func TestCandidateRecoveryIsolatesExtensionAndContinues(t *testing.T) {
	ctx := context.Background()
	container, healthyRuntime := setupRecoverTestContainer(t, ctx, "healthy-extension")
	t.Cleanup(func() { container.Close() })
	container.PluginActivation.SetResident("healthy-extension", true)
	now := time.Now().UTC()
	broken := domain.ExtensionInstallation{
		InstallationID: "broken-installation", ExtensionID: "broken-extension",
		InstalledVersion: domain.SemanticVersion{Major: 1}, InstallationState: domain.InstallationStateInstalled,
		EnablementState: domain.EnablementEnabled, InstalledAt: now, UpdatedAt: now, Generation: 1,
	}
	if err := container.InstallationRepository.PutInstallation(ctx, broken); err != nil {
		t.Fatal(err)
	}
	for _, record := range []*CandidateRecord{
		{CandidateID: "uncertain", ExtensionID: broken.ExtensionID, Status: CandidateStatusPromoting},
		{CandidateID: "same-extension", ExtensionID: broken.ExtensionID, Status: CandidateStatusPromoted},
		{CandidateID: "other-extension", ExtensionID: "another-extension", Status: CandidateStatusPromoted},
	} {
		if err := container.CandidateRepository.Save(ctx, record); err != nil {
			t.Fatal(err)
		}
	}
	err := container.Recover(ctx)
	var candidateErr *CandidateRecoveryError
	if !errors.As(err, &candidateErr) || !strings.Contains(err.Error(), "uncertain") {
		t.Fatalf("recovery error lost: %v", err)
	}
	if healthyRuntime.StartCount() != 1 {
		t.Fatalf("healthy extension did not start: starts=%d", healthyRuntime.StartCount())
	}
	got, err := container.InstallationRepository.GetInstallation(ctx, broken.ExtensionID)
	if err != nil || got.EnablementState != domain.EnablementRequiresRecovery || got.AllowsEnable() {
		t.Fatalf("failed extension was not quarantined: installation=%+v error=%v", got, err)
	}
	runtime, err := NewRuntime(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	runtime.SetContainer(container)
	if err := runtime.Enable(ctx, string(broken.ExtensionID)); err == nil || !strings.Contains(err.Error(), "requires recovery") {
		t.Fatalf("quarantined extension was enabled: %v", err)
	}
	for _, id := range []string{"uncertain", "same-extension"} {
		if record, err := container.CandidateRepository.Get(ctx, id); err != nil || record == nil {
			t.Fatalf("evidence for %s was lost: record=%+v error=%v", id, record, err)
		}
	}
	if record, err := container.CandidateRepository.Get(ctx, "other-extension"); err != nil || record != nil {
		t.Fatalf("unrelated candidate was not cleaned: record=%+v error=%v", record, err)
	}
}

func TestCandidateRecoveryCollectsIndependentFailures(t *testing.T) {
	ctx := context.Background()
	repo := NewCandidateRepository(setupSameIDTestDB(t))
	for _, record := range []*CandidateRecord{
		{CandidateID: "first", ExtensionID: "one", Status: CandidateStatusPromoting},
		{CandidateID: "second", ExtensionID: "two", Status: CandidateStatusFailed},
	} {
		if err := repo.Save(ctx, record); err != nil {
			t.Fatal(err)
		}
	}
	manager := NewCandidateContributionManager(nil, nil, nil, repo, nil)
	_, err := manager.RecoverOrphanCandidates(ctx)
	var candidateErr *CandidateRecoveryError
	if !errors.As(err, &candidateErr) || len(candidateErr.Failures) != 2 || !strings.Contains(err.Error(), "first") || !strings.Contains(err.Error(), "second") {
		t.Fatalf("independent failures lost: %v", err)
	}
}

func TestCandidateRecoveryQuarantineWriteFailureStillBlocksEnable(t *testing.T) {
	ctx := context.Background()
	container, _ := setupRecoverTestContainer(t, ctx, "quarantine-write-failure")
	t.Cleanup(func() { container.Close() })
	original := errors.New("quarantine database write failed")
	container.InstallationRepository = failingQuarantineRepository{InstallationRepository: container.InstallationRepository, err: original}
	if err := container.CandidateRepository.Save(ctx, &CandidateRecord{CandidateID: "uncertain-write", ExtensionID: "quarantine-write-failure", Status: CandidateStatusPromoting}); err != nil {
		t.Fatal(err)
	}
	if err := container.Recover(ctx); !errors.Is(err, original) || !strings.Contains(err.Error(), "uncertain-write") {
		t.Fatalf("quarantine errors lost: %v", err)
	}
	runtime, err := NewRuntime(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	runtime.SetContainer(container)
	if err := runtime.Enable(ctx, "quarantine-write-failure"); err == nil || !strings.Contains(err.Error(), "uncertain-write") {
		t.Fatalf("extension was enabled after failed quarantine: %v", err)
	}
}
