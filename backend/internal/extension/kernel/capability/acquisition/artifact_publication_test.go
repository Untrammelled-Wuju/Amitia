package acquisition

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"testing"
)

func releaseIdentity(t *testing.T, version string, content []byte) ArtifactIdentity {
	t.Helper()
	identity, err := AssignArtifactIdentity(ArtifactSpec{
		Namespace:  "amitia",
		Name:       "demo",
		Version:    version,
		SourcePath: "plugins-code/demo",
	}, content)
	if err != nil {
		t.Fatalf("identity: %v", err)
	}
	return identity
}

func releaseKeyPair(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("key: %v", err)
	}
	return public, private
}

func releaseRegistry(t *testing.T, public ed25519.PublicKey) *ReleaseRegistry {
	t.Helper()
	registry, err := NewReleaseRegistry([]SigningKey{{ID: "amitia-release-1", Public: public}})
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	return registry
}

func TestReleaseSignAndRegister(t *testing.T) {
	public, private := releaseKeyPair(t)
	registry := releaseRegistry(t, public)
	identity := releaseIdentity(t, "1.0.0", []byte("payload"))
	signature, err := SignArtifact(identity, "amitia-release-1", private)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	record, err := registry.Register(context.Background(), identity, signature)
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if record.Identity.ArtifactHash != identity.ArtifactHash || record.Signature.KeyID != "amitia-release-1" {
		t.Fatalf("record=%+v", record)
	}
	t.Logf("m08-s07 sign_register passed=true key=amitia-release-1")
}

func TestReleaseRejectsTamperedContent(t *testing.T) {
	public, private := releaseKeyPair(t)
	registry := releaseRegistry(t, public)
	signed := releaseIdentity(t, "1.0.0", []byte("payload"))
	signature, err := SignArtifact(signed, "amitia-release-1", private)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	tampered := releaseIdentity(t, "1.0.0", []byte("payload-tampered"))
	if _, err := registry.Register(context.Background(), tampered, signature); !errors.Is(err, ErrReleaseDigestMismatch) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m08-s07 tampered rejected=true")
}

func TestReleaseRejectsUntrustedKey(t *testing.T) {
	public, _ := releaseKeyPair(t)
	_, otherPrivate := releaseKeyPair(t)
	registry := releaseRegistry(t, public)
	identity := releaseIdentity(t, "1.0.0", []byte("payload"))
	signature, err := SignArtifact(identity, "rogue-key", otherPrivate)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if _, err := registry.Register(context.Background(), identity, signature); !errors.Is(err, ErrReleaseUntrustedKey) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m08-s07 untrusted_key rejected=true")
}

func TestReleaseRejectsForgedSignature(t *testing.T) {
	public, private := releaseKeyPair(t)
	registry := releaseRegistry(t, public)
	identity := releaseIdentity(t, "1.0.0", []byte("payload"))
	signature, err := SignArtifact(identity, "amitia-release-1", private)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	signature.Signature[0] ^= 0xff
	if _, err := registry.Register(context.Background(), identity, signature); !errors.Is(err, ErrReleaseSignature) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m08-s07 forged rejected=true")
}

func TestReleaseRejectsUnsigned(t *testing.T) {
	public, _ := releaseKeyPair(t)
	registry := releaseRegistry(t, public)
	identity := releaseIdentity(t, "1.0.0", []byte("payload"))
	if _, err := registry.Register(context.Background(), identity, ReleaseSignature{}); !errors.Is(err, ErrReleaseUnsigned) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m08-s07 unsigned rejected=true")
}

func TestReleasePublishRequiresRegistration(t *testing.T) {
	public, _ := releaseKeyPair(t)
	registry := releaseRegistry(t, public)
	if err := registry.Publish("amitia", "demo", "1.0.0"); !errors.Is(err, ErrReleaseNotRegistered) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m08-s07 unregistered_publish rejected=true")
}

func TestReleasePublishAfterRevokeFails(t *testing.T) {
	public, private := releaseKeyPair(t)
	registry := releaseRegistry(t, public)
	identity := releaseIdentity(t, "1.0.0", []byte("payload"))
	signature, err := SignArtifact(identity, "amitia-release-1", private)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if _, err := registry.Register(context.Background(), identity, signature); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := registry.Publish("amitia", "demo", "1.0.0"); err != nil {
		t.Fatalf("publish: %v", err)
	}
	if err := registry.Revoke(context.Background(), "amitia", "demo", "1.0.0", "security advisory"); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if err := registry.Publish("amitia", "demo", "1.0.0"); !errors.Is(err, ErrReleaseRevoked) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m08-s07 revoked_publish rejected=true")
}

func TestReleaseRevokeRequiresReason(t *testing.T) {
	public, private := releaseKeyPair(t)
	registry := releaseRegistry(t, public)
	identity := releaseIdentity(t, "1.0.0", []byte("payload"))
	signature, err := SignArtifact(identity, "amitia-release-1", private)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if _, err := registry.Register(context.Background(), identity, signature); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := registry.Revoke(context.Background(), "amitia", "demo", "1.0.0", "  "); !errors.Is(err, ErrReleaseInvalid) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m08-s07 revoke_reason rejected=true")
}

func TestReleaseVersionIsImmutable(t *testing.T) {
	public, private := releaseKeyPair(t)
	registry := releaseRegistry(t, public)
	first := releaseIdentity(t, "1.0.0", []byte("payload"))
	second := releaseIdentity(t, "1.0.0", []byte("payload-v2"))
	firstSignature, err := SignArtifact(first, "amitia-release-1", private)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	secondSignature, err := SignArtifact(second, "amitia-release-1", private)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if _, err := registry.Register(context.Background(), first, firstSignature); err != nil {
		t.Fatalf("register first: %v", err)
	}
	if _, err := registry.Register(context.Background(), second, secondSignature); !errors.Is(err, ErrReleaseConflict) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m08-s07 immutable rejected=true")
}

func TestReleaseRegisterIsIdempotent(t *testing.T) {
	public, private := releaseKeyPair(t)
	registry := releaseRegistry(t, public)
	identity := releaseIdentity(t, "1.0.0", []byte("payload"))
	signature, err := SignArtifact(identity, "amitia-release-1", private)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	first, err := registry.Register(context.Background(), identity, signature)
	if err != nil {
		t.Fatalf("register first: %v", err)
	}
	second, err := registry.Register(context.Background(), identity, signature)
	if err != nil {
		t.Fatalf("register second: %v", err)
	}
	if !first.RegisteredAt.Equal(second.RegisteredAt) {
		t.Fatalf("idempotent register changed timestamp")
	}
	t.Logf("m08-s07 idempotent passed=true")
}

func TestReleaseRejectsDuplicateKeyID(t *testing.T) {
	public, _ := releaseKeyPair(t)
	if _, err := NewReleaseRegistry([]SigningKey{{ID: "dup", Public: public}, {ID: "dup", Public: public}}); !errors.Is(err, ErrReleaseInvalid) {
		t.Fatalf("err=%v", err)
	}
	if _, err := NewReleaseRegistry(nil); !errors.Is(err, ErrReleaseInvalid) {
		t.Fatalf("err=%v", err)
	}
	if _, err := NewReleaseRegistry([]SigningKey{{ID: "short", Public: public[:8]}}); !errors.Is(err, ErrReleaseInvalid) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m08-s07 registry_keys rejected=3")
}

func TestReleaseSignatureIsBoundToDigest(t *testing.T) {
	public, private := releaseKeyPair(t)
	registry := releaseRegistry(t, public)
	signed := releaseIdentity(t, "1.0.0", []byte("payload"))
	other := releaseIdentity(t, "1.0.0", []byte("other-payload"))
	signature, err := SignArtifact(signed, "amitia-release-1", private)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if _, err := registry.Register(context.Background(), other, signature); !errors.Is(err, ErrReleaseDigestMismatch) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m08-s07 digest_bound rejected=true")
}

func TestReleaseLookupReportsRevocation(t *testing.T) {
	public, private := releaseKeyPair(t)
	registry := releaseRegistry(t, public)
	identity := releaseIdentity(t, "1.0.0", []byte("payload"))
	signature, err := SignArtifact(identity, "amitia-release-1", private)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if _, err := registry.Register(context.Background(), identity, signature); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := registry.Revoke(context.Background(), "amitia", "demo", "1.0.0", "advisory"); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	record, found := registry.Lookup("amitia", "demo", "1.0.0")
	if !found || !record.Revoked || record.RevocationReason != "advisory" {
		t.Fatalf("record=%+v found=%v", record, found)
	}
	t.Logf("m08-s07 lookup revoked=true reason=advisory")
}

func TestReleaseVersionsSorted(t *testing.T) {
	public, private := releaseKeyPair(t)
	registry := releaseRegistry(t, public)
	for _, version := range []string{"1.2.0", "1.0.0", "1.1.0"} {
		identity := releaseIdentity(t, version, []byte("payload-"+version))
		signature, err := SignArtifact(identity, "amitia-release-1", private)
		if err != nil {
			t.Fatalf("sign %s: %v", version, err)
		}
		if _, err := registry.Register(context.Background(), identity, signature); err != nil {
			t.Fatalf("register %s: %v", version, err)
		}
	}
	versions := registry.Versions("amitia", "demo")
	if len(versions) != 3 || versions[0] != "1.0.0" || versions[2] != "1.2.0" {
		t.Fatalf("versions=%v", versions)
	}
	t.Logf("m08-s07 versions sorted=1.0.0,1.1.0,1.2.0")
}

func TestReleaseRegistrySignWithTrustedKeyMaterial(t *testing.T) {
	public, private := releaseKeyPair(t)
	registry, err := NewReleaseRegistry([]SigningKey{{ID: "amitia-release-1", Public: public, Private: private}})
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	if got := registry.DefaultKeyID(); got != "amitia-release-1" {
		t.Fatalf("defaultKeyID=%q", got)
	}
	identity := releaseIdentity(t, "1.0.0", []byte("payload"))
	signature, err := registry.Sign(identity, "amitia-release-1")
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if _, err := registry.Register(context.Background(), identity, signature); err != nil {
		t.Fatalf("register: %v", err)
	}
}

func TestReleaseRegistrySignFailsClosedWithoutPrivateMaterial(t *testing.T) {
	public, _ := releaseKeyPair(t)
	registry := releaseRegistry(t, public)
	identity := releaseIdentity(t, "1.0.0", []byte("payload"))
	if _, err := registry.Sign(identity, "amitia-release-1"); !errors.Is(err, ErrReleaseUntrustedKey) {
		t.Fatalf("sign error=%v want ErrReleaseUntrustedKey", err)
	}
}
