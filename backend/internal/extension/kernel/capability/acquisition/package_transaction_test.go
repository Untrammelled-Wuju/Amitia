package acquisition

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

func releaseSigningRegistry(t *testing.T) *ReleaseRegistry {
	t.Helper()
	public, private := releaseKeyPair(t)
	registry, err := NewReleaseRegistry([]SigningKey{{ID: "amitia-release-1", Public: public, Private: private}})
	if err != nil {
		t.Fatalf("signing registry: %v", err)
	}
	return registry
}

func testCandidatePackage(t *testing.T, version, entryCode string, lock json.RawMessage) *CandidatePackage {
	t.Helper()
	pkg, err := NewCandidatePackage("rsi.local", "demo-plugin", version, "automation.demo",
		json.RawMessage(`{"name":"demo-plugin","version":"`+version+`"}`),
		map[string][]byte{"index.js": []byte(entryCode)},
		"index.js", lock)
	if err != nil {
		t.Fatalf("candidate package: %v", err)
	}
	return pkg
}

func TestCandidatePackageDigestCoversManifestEntryAndDependencies(t *testing.T) {
	baseLock := json.RawMessage(`{"lodash":"4.17.21"}`)
	first := testCandidatePackage(t, "1.0.0", "exports.activate=()=>1", baseLock)
	baseDigest, err := first.Digest()
	if err != nil {
		t.Fatalf("digest: %v", err)
	}
	same := testCandidatePackage(t, "1.0.0", "exports.activate=()=>1", baseLock)
	sameDigest, err := same.Digest()
	if err != nil {
		t.Fatalf("digest: %v", err)
	}
	if baseDigest == "" || baseDigest != sameDigest {
		t.Fatalf("deterministic digest expected, got %q and %q", baseDigest, sameDigest)
	}
	variantEntry := testCandidatePackage(t, "1.0.0", "exports.activate=()=>2", baseLock)
	entryDigest, err := variantEntry.Digest()
	if err != nil {
		t.Fatalf("digest: %v", err)
	}
	if entryDigest == baseDigest {
		t.Fatal("changing entryCode must change the package digest")
	}
	variantLock := testCandidatePackage(t, "1.0.0", "exports.activate=()=>1", json.RawMessage(`{"lodash":"4.17.22"}`))
	lockDigest, err := variantLock.Digest()
	if err != nil {
		t.Fatalf("digest: %v", err)
	}
	if lockDigest == baseDigest {
		t.Fatal("changing dependency lock must change the package digest")
	}
	variantManifest := testCandidatePackage(t, "1.0.1", "exports.activate=()=>1", baseLock)
	manifestDigest, err := variantManifest.Digest()
	if err != nil {
		t.Fatalf("digest: %v", err)
	}
	if manifestDigest == baseDigest {
		t.Fatal("changing version/manifest must change the package digest")
	}
}

func TestCandidatePackageValidationChainRejectsBrokenPackages(t *testing.T) {
	validLock := json.RawMessage(`{"lodash":"4.17.21"}`)
	if _, err := NewCandidatePackage("rsi.local", "demo-plugin", "1.0.0", "automation.demo", json.RawMessage(`{}`), map[string][]byte{"index.js": []byte("x")}, "index.js", validLock); err != nil {
		t.Fatalf("valid package rejected: %v", err)
	}
	if _, err := NewCandidatePackage("rsi.local", "demo-plugin", "1.0.0", "automation.demo", json.RawMessage(`{}`), map[string][]byte{"index.js": []byte("x")}, "missing.js", nil); !errors.Is(err, ErrCandidatePackageEntryMissing) {
		t.Fatalf("missing entry err=%v", err)
	}
	if _, err := NewCandidatePackage("rsi.local", "demo-plugin", "1.0.0", "automation.demo", json.RawMessage(`{}`), map[string][]byte{"../index.js": []byte("x")}, "../index.js", nil); !errors.Is(err, ErrCandidatePackageInvalid) {
		t.Fatalf("escaping path err=%v", err)
	}
	if _, err := NewCandidatePackage("rsi.local", "demo-plugin", "1.0.0", "automation.demo", json.RawMessage(`{`), map[string][]byte{"index.js": []byte("x")}, "index.js", nil); !errors.Is(err, ErrCandidatePackageInvalid) {
		t.Fatalf("invalid manifest err=%v", err)
	}
	if _, err := NewCandidatePackage("rsi.local", "demo-plugin", "1.0.0", "automation.demo", json.RawMessage(`{}`), map[string][]byte{"index.js": []byte("x")}, "index.js", json.RawMessage(`{"lodash":"^4.17.0"}`)); !errors.Is(err, ErrCandidatePackageDependency) {
		t.Fatalf("floating dependency err=%v", err)
	}
	if _, err := NewCandidatePackage("rsi.local", "demo-plugin", "1.0.0", "automation.demo", json.RawMessage(`{}`), map[string][]byte{"index.js": []byte("x")}, "index.js", json.RawMessage(`{"lodash":"latest"}`)); !errors.Is(err, ErrCandidatePackageDependency) {
		t.Fatalf("wildcard dependency err=%v", err)
	}
}

func TestCandidatePackageFrontmatterVersionMismatchInvalidatesPackage(t *testing.T) {
	files := map[string][]byte{
		"SKILL.md":  []byte("---\nname: demo-plugin\ndescription: demo\nmetadata:\n  version: 0.9.0\n---\n\nBody.\n"),
		"index.js":  []byte("exports.activate=()=>1"),
		"README.md": []byte("# demo\n"),
	}
	_, err := NewCandidatePackage("rsi.local", "demo-plugin", "1.0.0", "automation.demo", json.RawMessage(`{}`), files, "index.js", nil)
	if !errors.Is(err, ErrCandidatePackageFrontmatter) {
		t.Fatalf("frontmatter version mismatch err=%v", err)
	}
	files["SKILL.md"] = []byte("---\nname: other-name\ndescription: demo\nmetadata:\n  version: 1.0.0\n---\n\nBody.\n")
	if _, err := NewCandidatePackage("rsi.local", "demo-plugin", "1.0.0", "automation.demo", json.RawMessage(`{}`), files, "index.js", nil); !errors.Is(err, ErrCandidatePackageFrontmatter) {
		t.Fatalf("frontmatter name mismatch err=%v", err)
	}
	files["SKILL.md"] = []byte("---\nname: demo-plugin\ndescription: demo\nmetadata:\n  version: 1.0.0\n---\n\nBody.\n")
	if _, err := NewCandidatePackage("rsi.local", "demo-plugin", "1.0.0", "automation.demo", json.RawMessage(`{}`), files, "index.js", nil); err != nil {
		t.Fatalf("matching frontmatter rejected: %v", err)
	}
}

func TestCandidatePackageSignatureBindsWholePackageDigest(t *testing.T) {
	registry := releaseSigningRegistry(t)
	pkg := testCandidatePackage(t, "1.0.0", "exports.activate=()=>1", nil)
	signature, err := SignCandidatePackage(pkg, registry, "amitia-release-1")
	if err != nil {
		t.Fatalf("sign candidate package: %v", err)
	}
	if _, err := registry.Register(context.Background(), ArtifactIdentity{Namespace: pkg.Namespace, Name: pkg.Name, Version: pkg.Version, ArtifactHash: mustPackageDigest(t, pkg)}, signature); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := VerifyCandidatePackageSignature(pkg, registry); err != nil {
		t.Fatalf("verify unchanged package: %v", err)
	}
	tampered := testCandidatePackage(t, "1.0.0", "exports.activate=()=>2", nil)
	if err := VerifyCandidatePackageSignature(tampered, registry); !errors.Is(err, ErrReleaseDigestMismatch) {
		t.Fatalf("tampered package err=%v", err)
	}
	untampered := testCandidatePackage(t, "1.0.0", "exports.activate=()=>1", nil)
	if err := VerifyCandidatePackageSignature(untampered, registry); err != nil {
		t.Fatalf("same-content package err=%v", err)
	}
}

func mustPackageDigest(t *testing.T, pkg *CandidatePackage) string {
	t.Helper()
	digest, err := pkg.Digest()
	if err != nil {
		t.Fatalf("digest: %v", err)
	}
	return digest
}

func TestPackageSnapshotHiddenActiveRollbackConsistency(t *testing.T) {
	store := NewPackageSnapshotStore(nil)
	registry := releaseSigningRegistry(t)
	ctx := context.Background()

	v1 := testCandidatePackage(t, "1.0.0", "entry-v1", json.RawMessage(`{"lodash":"4.17.21"}`))
	sig1, err := SignCandidatePackage(v1, registry, "amitia-release-1")
	if err != nil {
		t.Fatalf("sign v1: %v", err)
	}
	staged1, err := store.Stage(ctx, v1, sig1, registry.VerifyRelease)
	if err != nil {
		t.Fatalf("stage v1: %v", err)
	}
	if staged1.State != PackageSnapshotStateHidden || staged1.Digest != mustPackageDigest(t, v1) {
		t.Fatalf("staged1=%+v", staged1)
	}
	if _, ok := store.Active("rsi.local", "demo-plugin"); ok {
		t.Fatal("hidden stage must not be visible as active")
	}
	active1, err := store.Promote(ctx, staged1.Key)
	if err != nil {
		t.Fatalf("promote v1: %v", err)
	}
	if active1.State != PackageSnapshotStateActive {
		t.Fatalf("active1=%+v", active1)
	}

	v2 := testCandidatePackage(t, "1.0.1", "entry-v2", json.RawMessage(`{"lodash":"4.17.22"}`))
	sig2, err := SignCandidatePackage(v2, registry, "amitia-release-1")
	if err != nil {
		t.Fatalf("sign v2: %v", err)
	}
	staged2, err := store.Stage(ctx, v2, sig2, registry.VerifyRelease)
	if err != nil {
		t.Fatalf("stage v2: %v", err)
	}
	activeBefore, ok := store.Active("rsi.local", "demo-plugin")
	if !ok || activeBefore.Digest != mustPackageDigest(t, v1) {
		t.Fatalf("staging v2 must not replace active v1: %+v ok=%v", activeBefore, ok)
	}
	if _, hidden := store.Hidden("rsi.local", "demo-plugin"); !hidden {
		t.Fatal("v2 must be visible as hidden during install")
	}
	active2, err := store.Promote(ctx, staged2.Key)
	if err != nil {
		t.Fatalf("promote v2: %v", err)
	}
	rollbackPoint, ok := store.RollbackSnapshot("rsi.local", "demo-plugin")
	if !ok || rollbackPoint.Digest != mustPackageDigest(t, v1) {
		t.Fatalf("rollback point must keep v1 content: %+v ok=%v", rollbackPoint, ok)
	}
	if active2.Digest != mustPackageDigest(t, v2) {
		t.Fatalf("active2=%+v", active2)
	}
	capturedV1 := rollbackPoint.Files["index.js"]
	if string(capturedV1) != "entry-v1" {
		t.Fatalf("rollback snapshot lost real v1 file content: %q", capturedV1)
	}

	restored, err := store.Rollback(ctx, "rsi.local", "demo-plugin")
	if err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if restored.State != PackageSnapshotStateActive || restored.Digest != mustPackageDigest(t, v1) {
		t.Fatalf("restored=%+v", restored)
	}
	if string(restored.Files["index.js"]) != "entry-v1" {
		t.Fatal("rollback must restore the real snapshot file body, not rebuild it")
	}
	if _, ok := store.Snapshot(staged1.Key); !ok {
		t.Fatal("rollback must reuse the stored snapshot record instead of rebuilding a new package")
	}
	currentActive, _ := store.Active("rsi.local", "demo-plugin")
	if currentActive.Key != staged1.Key {
		t.Fatalf("active after rollback key=%q want=%q", currentActive.Key, staged1.Key)
	}
	rollbackNow, _ := store.RollbackSnapshot("rsi.local", "demo-plugin")
	if rollbackNow.Key != staged2.Key || string(rollbackNow.Files["index.js"]) != "entry-v2" {
		t.Fatalf("v2 must become the new rollback point with its real content: %+v", rollbackNow)
	}

	views := store.AllViews()
	if len(views) != 2 {
		t.Fatalf("views=%d want 2", len(views))
	}
	states := map[PackageSnapshotState]bool{}
	for _, view := range views {
		states[view.State] = true
		if view.FileCount == 0 || view.SignatureKeyID != "amitia-release-1" || view.SignatureDigest == "" {
			t.Fatalf("view missing integrity fields: %+v", view)
		}
	}
	if !states[PackageSnapshotStateActive] || !states[PackageSnapshotStateRollback] {
		t.Fatalf("consumer states incomplete: %+v", states)
	}
}

func TestPackageSnapshotTamperedSignatureLeavesConsumerSelectionUnchanged(t *testing.T) {
	store := NewPackageSnapshotStore(nil)
	registry := releaseSigningRegistry(t)
	ctx := context.Background()

	v1 := testCandidatePackage(t, "1.0.0", "entry-v1", nil)
	sig1, err := SignCandidatePackage(v1, registry, "amitia-release-1")
	if err != nil {
		t.Fatalf("sign v1: %v", err)
	}
	if _, err := store.Stage(ctx, v1, sig1, registry.VerifyRelease); err != nil {
		t.Fatalf("stage v1: %v", err)
	}
	if _, err := store.Promote(ctx, candidatePackageKey("rsi.local", "demo-plugin", "1.0.0")); err != nil {
		t.Fatalf("promote v1: %v", err)
	}
	before, _ := store.Active("rsi.local", "demo-plugin")

	tampered := testCandidatePackage(t, "1.0.0", "entry-tampered", nil)
	if _, err := store.Stage(ctx, tampered, sig1, registry.VerifyRelease); !errors.Is(err, ErrReleaseDigestMismatch) {
		t.Fatalf("tampered package must fail digest binding, got %v", err)
	}
	after, _ := store.Active("rsi.local", "demo-plugin")
	if after.Digest != before.Digest || after.Revision != before.Revision {
		t.Fatalf("consumer selection changed after tamper: before=%+v after=%+v", before, after)
	}
	if _, ok := store.Hidden("rsi.local", "demo-plugin"); ok {
		t.Fatal("tampered staging must not be visible to consumers")
	}
}

func TestPackageSnapshotUntrustedKeyRejected(t *testing.T) {
	store := NewPackageSnapshotStore(nil)
	public, _ := releaseKeyPair(t)
	_, roguePrivate := releaseKeyPair(t)
	registry := releaseRegistry(t, public)
	pkg := testCandidatePackage(t, "1.0.0", "entry-v1", nil)
	signature, err := SignArtifact(ArtifactIdentity{Namespace: pkg.Namespace, Name: pkg.Name, Version: pkg.Version, ArtifactHash: mustPackageDigest(t, pkg)}, "rogue-key", roguePrivate)
	if err != nil {
		t.Fatalf("rogue sign: %v", err)
	}
	if _, err := store.Stage(context.Background(), pkg, signature, registry.VerifyRelease); !errors.Is(err, ErrReleaseUntrustedKey) {
		t.Fatalf("untrusted key err=%v", err)
	}
	if _, ok := store.Hidden("rsi.local", "demo-plugin"); ok {
		t.Fatal("untrusted staging must not be visible")
	}
}

func TestPackageSnapshotConflictNeverOverwritesActiveOrRollback(t *testing.T) {
	store := NewPackageSnapshotStore(nil)
	registry := releaseSigningRegistry(t)
	ctx := context.Background()

	v1 := testCandidatePackage(t, "1.0.0", "entry-v1", nil)
	sig1, err := SignCandidatePackage(v1, registry, "amitia-release-1")
	if err != nil {
		t.Fatalf("sign v1: %v", err)
	}
	staged, err := store.Stage(ctx, v1, sig1, registry.VerifyRelease)
	if err != nil {
		t.Fatalf("stage v1: %v", err)
	}
	if _, err := store.Promote(ctx, staged.Key); err != nil {
		t.Fatalf("promote v1: %v", err)
	}
	sameVersionDifferentContent := testCandidatePackage(t, "1.0.0", "entry-different", nil)
	sigAgain, err := SignCandidatePackage(sameVersionDifferentContent, registry, "amitia-release-1")
	if err != nil {
		t.Fatalf("sign conflicting: %v", err)
	}
	if _, err := store.Stage(ctx, sameVersionDifferentContent, sigAgain, registry.VerifyRelease); !errors.Is(err, ErrPackageSnapshotConflict) {
		t.Fatalf("conflict err=%v", err)
	}
	active, _ := store.Active("rsi.local", "demo-plugin")
	if active.Digest != mustPackageDigest(t, v1) || string(active.Files["index.js"]) != "entry-v1" {
		t.Fatalf("existing active was overwritten: %+v", active)
	}
	if err := store.Abort(ctx, active.Key); !errors.Is(err, ErrPackageSnapshotNotHidden) {
		t.Fatalf("abort of active err=%v", err)
	}
}

func TestPackageSnapshotJSONRoundTripPreservesManifestBytes(t *testing.T) {
	pkg := testCandidatePackage(t, "1.0.0", "entry-v1", nil)
	pkg.Manifest = json.RawMessage("{\n  \"name\": \"demo-plugin\",\n  \"version\": \"1.0.0\"\n}\n")
	pkg.DependencyLock = json.RawMessage("{\n  \"lodash\": \"4.17.21\"\n}\n")
	if _, err := pkg.Digest(); err != nil {
		t.Fatalf("digest with pretty manifest: %v", err)
	}
	store := NewPackageSnapshotStore(nil)
	registry := releaseSigningRegistry(t)
	signature, err := SignCandidatePackage(pkg, registry, "amitia-release-1")
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	staged, err := store.Stage(context.Background(), pkg, signature, registry.VerifyRelease)
	if err != nil {
		t.Fatalf("stage: %v", err)
	}
	raw, err := json.Marshal(PackageSnapshotSet{Version: PackageSnapshotSetVersion, Snapshots: map[string]PackageSnapshot{staged.Key: staged}})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var decoded PackageSnapshotSet
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	restored := NewPackageSnapshotStore(nil)
	if err := restored.Restore(context.Background(), decoded); err != nil {
		t.Fatalf("restore after JSON round trip must recompute the same digest: %v", err)
	}
	if got := mustPackageDigest(t, pkg); got != staged.Digest {
		t.Fatalf("digest drift: %q vs %q", got, staged.Digest)
	}
}

type capturedSnapshotPersistence struct {
	set PackageSnapshotSet
}

func (p *capturedSnapshotPersistence) Load(context.Context) (PackageSnapshotSet, error) {
	return p.set, nil
}

func (p *capturedSnapshotPersistence) Save(_ context.Context, set PackageSnapshotSet) error {
	p.set = set
	return nil
}

func TestPackageSnapshotRestoreRecomputesDigestAndDetectsTampering(t *testing.T) {
	persistence := &capturedSnapshotPersistence{}
	store := NewPackageSnapshotStore(persistence)
	registry := releaseSigningRegistry(t)
	ctx := context.Background()

	v1 := testCandidatePackage(t, "1.0.0", "entry-v1", nil)
	sig1, err := SignCandidatePackage(v1, registry, "amitia-release-1")
	if err != nil {
		t.Fatalf("sign v1: %v", err)
	}
	staged, err := store.Stage(ctx, v1, sig1, registry.VerifyRelease)
	if err != nil {
		t.Fatalf("stage: %v", err)
	}
	if _, err := store.Promote(ctx, staged.Key); err != nil {
		t.Fatalf("promote: %v", err)
	}
	if persistence.set.Version != PackageSnapshotSetVersion || len(persistence.set.Snapshots) != 1 {
		t.Fatalf("persistence set=%+v", persistence.set)
	}

	restored := NewPackageSnapshotStore(nil)
	if err := restored.Restore(ctx, persistence.set); err != nil {
		t.Fatalf("restore: %v", err)
	}
	active, ok := restored.Active("rsi.local", "demo-plugin")
	if !ok || active.Digest != mustPackageDigest(t, v1) {
		t.Fatalf("restored active=%+v ok=%v", active, ok)
	}

	tamperedSet := persistence.set
	tamperedSnapshots := map[string]PackageSnapshot{}
	for key, snapshot := range tamperedSet.Snapshots {
		clone := clonePackageSnapshot(snapshot)
		clone.Files["index.js"] = []byte("entry-tampered-after-save")
		tamperedSnapshots[key] = clone
	}
	tamperedSet.Snapshots = tamperedSnapshots
	if err := restored.Restore(ctx, tamperedSet); !errors.Is(err, ErrPackageSnapshotInvalid) {
		t.Fatalf("tampered restore err=%v", err)
	}
	if active, _ := restored.Active("rsi.local", "demo-plugin"); string(active.Files["index.js"]) != "entry-v1" {
		t.Fatal("failed restore must not mutate existing state")
	}
}

func TestProvisionedInstallerExposesPackageTransaction(t *testing.T) {
	port := &fakeProvisioningPort{outcome: &CandidateProvisioningOutcome{Published: true}}
	installer := NewProvisionedInstaller(port)
	store := installer.PackageSnapshots()
	if store == nil {
		t.Fatal("installer must own a snapshot store")
	}
	registry := releaseSigningRegistry(t)
	ctx := context.Background()

	v1 := testCandidatePackage(t, "1.0.0", "entry-v1", nil)
	sig1, err := SignCandidatePackage(v1, registry, "amitia-release-1")
	if err != nil {
		t.Fatalf("sign v1: %v", err)
	}
	staged, err := installer.StageCandidatePackage(ctx, v1, sig1, registry.VerifyRelease)
	if err != nil {
		t.Fatalf("stage: %v", err)
	}
	if _, err := installer.PromoteCandidatePackage(ctx, staged.Key); err != nil {
		t.Fatalf("promote: %v", err)
	}
	v2 := testCandidatePackage(t, "1.0.1", "entry-v2", nil)
	sig2, err := SignCandidatePackage(v2, registry, "amitia-release-1")
	if err != nil {
		t.Fatalf("sign v2: %v", err)
	}
	staged2, err := installer.StageCandidatePackage(ctx, v2, sig2, registry.VerifyRelease)
	if err != nil {
		t.Fatalf("stage v2: %v", err)
	}
	if _, err := installer.PromoteCandidatePackage(ctx, staged2.Key); err != nil {
		t.Fatalf("promote v2: %v", err)
	}
	v3 := testCandidatePackage(t, "1.0.2", "entry-v3", nil)
	sig3, err := SignCandidatePackage(v3, registry, "amitia-release-1")
	if err != nil {
		t.Fatalf("sign v3: %v", err)
	}
	staged3, err := installer.StageCandidatePackage(ctx, v3, sig3, registry.VerifyRelease)
	if err != nil {
		t.Fatalf("stage v3: %v", err)
	}
	restored, err := installer.RollbackCandidatePackage(ctx, "rsi.local", "demo-plugin")
	if err != nil {
		t.Fatalf("rollback must restore the real v1 snapshot: %v", err)
	}
	if restored.Digest != mustPackageDigest(t, v1) || string(restored.Files["index.js"]) != "entry-v1" {
		t.Fatalf("restored=%+v", restored)
	}
	if err := installer.AbortCandidatePackage(ctx, staged3.Key); err != nil {
		t.Fatalf("abort hidden v3: %v", err)
	}
	if _, ok := store.Hidden("rsi.local", "demo-plugin"); ok {
		t.Fatal("aborted hidden snapshot must disappear")
	}
}
