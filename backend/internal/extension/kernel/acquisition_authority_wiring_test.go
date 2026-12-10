package kernel

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
)

type stubProvisioner struct{ calls int }

func (s *stubProvisioner) Provision(_ context.Context, _ acquisition.CandidateProvisioningRequest) (*acquisition.CandidateProvisioningOutcome, error) {
	s.calls++
	return &acquisition.CandidateProvisioningOutcome{
		CandidateID:   "cand-stub",
		Published:     true,
		ProviderID:    capability.ProviderID("stub.capability"),
		PluginKey:     "stub.plugin@1.0.0",
		ReleaseStatus: "published",
	}, nil
}

func TestEnsureAcquisitionAuthorityAssemblesSharedInstances(t *testing.T) {
	container := &Container{CapabilityProviders: capability.NewProviderRegistry()}
	if err := EnsureAcquisitionAuthority(container); err != nil {
		t.Fatalf("ensure authority: %v", err)
	}
	if container.AcquisitionService == nil || container.CreationChain == nil || container.CandidateCatalog == nil || container.AcquisitionProvisioner == nil {
		t.Fatalf("authority instances incomplete: %+v", container)
	}

	provider := &stubProvisioner{}
	container.SetAcquisitionProvisioner(provider)
	result, err := container.AcquisitionService.Acquire(context.Background(), acquisition.AcquisitionRequest{
		CapabilityID: capability.ParseCapabilityID("cap.stub"),
		Provisioning: &acquisition.CandidateProvisioningSpec{
			Namespace:    "stub.local",
			Name:         "stub-plugin",
			Version:      "1.0.0",
			CapabilityID: "cap.stub",
			Permissions:  []string{"fs.read"},
		},
	}, true)
	if err != nil {
		t.Fatalf("acquire through assembled authority: %v", err)
	}
	if result.State != acquisition.StateReady || provider.calls != 1 {
		t.Fatalf("state=%s calls=%d", result.State, provider.calls)
	}

	if err := EnsureAcquisitionAuthority(container); err != nil {
		t.Fatalf("second ensure must be a no-op: %v", err)
	}
}

func TestEnsureAcquisitionAuthorityRejectsIncompleteContainer(t *testing.T) {
	if err := EnsureAcquisitionAuthority(nil); err == nil {
		t.Fatal("nil container must fail")
	}
	if err := EnsureAcquisitionAuthority(&Container{}); err == nil {
		t.Fatal("container without provider registry must fail")
	}
}

func newTestSigningKey(t *testing.T, id string) acquisition.SigningKey {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate signing key: %v", err)
	}
	return acquisition.SigningKey{ID: id, Public: public, Private: private}
}

func TestReleaseRecordsSurviveRestartWithTrustedKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "releases.json")
	key := newTestSigningKey(t, "release-1")
	identity := acquisition.ArtifactIdentity{Namespace: "amitia", Name: "demo", Version: "1.0.0", ArtifactHash: "sha256:abc"}

	first, err := acquisition.NewReleaseRegistry([]acquisition.SigningKey{key})
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	store := NewReleaseFileStore(path)
	first.SetPersistence(store)
	signature, err := first.Sign(identity, "release-1")
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if _, err := first.Register(context.Background(), identity, signature); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := first.Publish("amitia", "demo", "1.0.0"); err != nil {
		t.Fatalf("publish: %v", err)
	}

	second, err := acquisition.NewReleaseRegistry([]acquisition.SigningKey{key})
	if err != nil {
		t.Fatalf("registry restart: %v", err)
	}
	secondStore := NewReleaseFileStore(path)
	snapshot, err := secondStore.Load(context.Background())
	if err != nil {
		t.Fatalf("load snapshot: %v", err)
	}
	second.SetPersistence(secondStore)
	if err := second.Restore(snapshot); err != nil {
		t.Fatalf("restore: %v", err)
	}
	record, found := second.Lookup("amitia", "demo", "1.0.0")
	if !found || record.Identity.ArtifactHash != identity.ArtifactHash {
		t.Fatalf("restored lookup=%+v found=%v", record, found)
	}
	if err := second.Publish("amitia", "demo", "1.0.0"); err != nil {
		t.Fatalf("publish after restore: %v", err)
	}
	if versions := second.Versions("amitia", "demo"); len(versions) != 1 || versions[0] != "1.0.0" {
		t.Fatalf("versions=%v", versions)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat store: %v", err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Fatalf("store permissions=%o want 600", mode)
	}
}

func TestRestoreRejectsSnapshotWithoutTrustedKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "releases.json")
	key := newTestSigningKey(t, "release-1")
	identity := acquisition.ArtifactIdentity{Namespace: "amitia", Name: "demo", Version: "1.0.0", ArtifactHash: "sha256:def"}
	registry, err := acquisition.NewReleaseRegistry([]acquisition.SigningKey{key})
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	store := NewReleaseFileStore(path)
	registry.SetPersistence(store)
	signature, err := registry.Sign(identity, "release-1")
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if _, err := registry.Register(context.Background(), identity, signature); err != nil {
		t.Fatalf("register: %v", err)
	}

	builder := NewContainerBuilder().WithReleasePersistencePath(path)
	if err := builder.restoreReleaseRecords(context.Background(), nil); err == nil {
		t.Fatal("snapshot without trusted keys must fail closed")
	}

	foreign, err := acquisition.NewReleaseRegistry([]acquisition.SigningKey{newTestSigningKey(t, "release-2")})
	if err != nil {
		t.Fatalf("foreign registry: %v", err)
	}
	snapshot, err := store.Load(context.Background())
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := foreign.Restore(snapshot); err == nil {
		t.Fatal("snapshot signed by an untrusted key must be rejected")
	}
}

func TestReleaseStoreReportsMissingSnapshot(t *testing.T) {
	store := NewReleaseFileStore(filepath.Join(t.TempDir(), "absent.json"))
	_, err := store.Load(context.Background())
	if !errors.Is(err, acquisition.ErrNoReleaseSnapshot) {
		t.Fatalf("missing snapshot error=%v want ErrNoReleaseSnapshot", err)
	}
}
