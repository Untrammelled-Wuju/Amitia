//go:build rsi_publish && rsi_artifact

package acquisition

import (
	"crypto/ed25519"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

var (
	ErrReleaseInvalid        = errors.New("acquisition: release record invalid")
	ErrReleaseUnsigned       = errors.New("acquisition: release artifact is unsigned")
	ErrReleaseUntrustedKey   = errors.New("acquisition: release signing key is not trusted")
	ErrReleaseSignature      = errors.New("acquisition: release signature does not verify")
	ErrReleaseDigestMismatch = errors.New("acquisition: release signature covers a different digest")
	ErrReleaseConflict       = errors.New("acquisition: release version already binds another artifact")
	ErrReleaseNotRegistered  = errors.New("acquisition: release artifact is not registered")
	ErrReleaseRevoked        = errors.New("acquisition: release artifact is revoked")
)

type SigningKey struct {
	ID     string
	Public ed25519.PublicKey
}

type ReleaseSignature struct {
	KeyID     string
	Digest    string
	Signature []byte
}

type ReleaseRecord struct {
	Identity         ArtifactIdentity
	Signature        ReleaseSignature
	RegisteredAt     time.Time
	Revoked          bool
	RevocationReason string
}

type ReleaseRegistry struct {
	trusted map[string]ed25519.PublicKey
	records map[string]ReleaseRecord
	now     func() time.Time
}

func releaseKey(identity ArtifactIdentity) string {
	return identity.Namespace + "/" + identity.Name + "@" + identity.Version
}

func NewReleaseRegistry(keys []SigningKey) (*ReleaseRegistry, error) {
	registry := &ReleaseRegistry{
		trusted: make(map[string]ed25519.PublicKey, len(keys)),
		records: make(map[string]ReleaseRecord),
		now:     time.Now,
	}
	for _, key := range keys {
		if strings.TrimSpace(key.ID) == "" {
			return nil, fmt.Errorf("%w: signing key id is empty", ErrReleaseInvalid)
		}
		if len(key.Public) != ed25519.PublicKeySize {
			return nil, fmt.Errorf("%w: key=%q has %d public bytes", ErrReleaseInvalid, key.ID, len(key.Public))
		}
		if _, exists := registry.trusted[key.ID]; exists {
			return nil, fmt.Errorf("%w: duplicate key id %q", ErrReleaseInvalid, key.ID)
		}
		registry.trusted[key.ID] = append(ed25519.PublicKey(nil), key.Public...)
	}
	if len(registry.trusted) == 0 {
		return nil, fmt.Errorf("%w: no trusted signing keys", ErrReleaseInvalid)
	}
	return registry, nil
}

func SignArtifact(identity ArtifactIdentity, keyID string, private ed25519.PrivateKey) (ReleaseSignature, error) {
	signature := ReleaseSignature{KeyID: keyID}
	if strings.TrimSpace(keyID) == "" {
		return signature, fmt.Errorf("%w: signing key id is empty", ErrReleaseInvalid)
	}
	if len(private) != ed25519.PrivateKeySize {
		return signature, fmt.Errorf("%w: private key has %d bytes", ErrReleaseInvalid, len(private))
	}
	digest := identity.IdentityDigest()
	if strings.TrimSpace(digest) == "" {
		return signature, fmt.Errorf("%w: artifact digest is empty", ErrReleaseInvalid)
	}
	signature.Digest = digest
	signature.Signature = ed25519.Sign(private, []byte(digest))
	return signature, nil
}

func (r *ReleaseRegistry) Register(identity ArtifactIdentity, signature ReleaseSignature) (ReleaseRecord, error) {
	if r == nil {
		return ReleaseRecord{}, fmt.Errorf("%w: registry is nil", ErrReleaseInvalid)
	}
	if strings.TrimSpace(identity.Namespace) == "" || strings.TrimSpace(identity.Name) == "" || strings.TrimSpace(identity.Version) == "" {
		return ReleaseRecord{}, fmt.Errorf("%w: incomplete artifact identity", ErrReleaseInvalid)
	}
	if strings.TrimSpace(identity.ArtifactHash) == "" {
		return ReleaseRecord{}, fmt.Errorf("%w: artifact hash is empty", ErrReleaseInvalid)
	}
	if strings.TrimSpace(signature.KeyID) == "" || len(signature.Signature) == 0 {
		return ReleaseRecord{}, fmt.Errorf("%w: artifact=%s", ErrReleaseUnsigned, releaseKey(identity))
	}
	public, trusted := r.trusted[signature.KeyID]
	if !trusted {
		return ReleaseRecord{}, fmt.Errorf("%w: key=%q", ErrReleaseUntrustedKey, signature.KeyID)
	}
	expected := identity.IdentityDigest()
	if signature.Digest != expected {
		return ReleaseRecord{}, fmt.Errorf("%w: artifact=%s signed=%s expected=%s", ErrReleaseDigestMismatch, releaseKey(identity), signature.Digest, expected)
	}
	if len(signature.Signature) != ed25519.SignatureSize || !ed25519.Verify(public, []byte(expected), signature.Signature) {
		return ReleaseRecord{}, fmt.Errorf("%w: artifact=%s key=%s", ErrReleaseSignature, releaseKey(identity), signature.KeyID)
	}
	key := releaseKey(identity)
	if existing, found := r.records[key]; found {
		if existing.Identity.ArtifactHash == identity.ArtifactHash {
			return existing, nil
		}
		return ReleaseRecord{}, fmt.Errorf("%w: artifact=%s existing=%s incoming=%s", ErrReleaseConflict, key, existing.Identity.ArtifactHash, identity.ArtifactHash)
	}
	record := ReleaseRecord{
		Identity:     identity,
		Signature:    ReleaseSignature{KeyID: signature.KeyID, Digest: signature.Digest, Signature: append([]byte(nil), signature.Signature...)},
		RegisteredAt: r.now().UTC(),
	}
	r.records[key] = record
	return record, nil
}

func (r *ReleaseRegistry) Lookup(namespace, name, version string) (ReleaseRecord, bool) {
	if r == nil {
		return ReleaseRecord{}, false
	}
	record, found := r.records[namespace+"/"+name+"@"+version]
	return record, found
}

func (r *ReleaseRegistry) Publish(namespace, name, version string) error {
	key := namespace + "/" + name + "@" + version
	if r == nil {
		return fmt.Errorf("%w: registry is nil", ErrReleaseInvalid)
	}
	record, found := r.records[key]
	if !found {
		return fmt.Errorf("%w: artifact=%s", ErrReleaseNotRegistered, key)
	}
	if record.Revoked {
		return fmt.Errorf("%w: artifact=%s reason=%s", ErrReleaseRevoked, key, record.RevocationReason)
	}
	public, trusted := r.trusted[record.Signature.KeyID]
	if !trusted {
		return fmt.Errorf("%w: artifact=%s key=%s", ErrReleaseUntrustedKey, key, record.Signature.KeyID)
	}
	if !ed25519.Verify(public, []byte(record.Signature.Digest), record.Signature.Signature) {
		return fmt.Errorf("%w: artifact=%s", ErrReleaseSignature, key)
	}
	return nil
}

func (r *ReleaseRegistry) Revoke(namespace, name, version, reason string) error {
	if r == nil {
		return fmt.Errorf("%w: registry is nil", ErrReleaseInvalid)
	}
	if strings.TrimSpace(reason) == "" {
		return fmt.Errorf("%w: revocation reason is empty", ErrReleaseInvalid)
	}
	key := namespace + "/" + name + "@" + version
	record, found := r.records[key]
	if !found {
		return fmt.Errorf("%w: artifact=%s", ErrReleaseNotRegistered, key)
	}
	record.Revoked = true
	record.RevocationReason = reason
	r.records[key] = record
	return nil
}

func (r *ReleaseRegistry) Versions(namespace, name string) []string {
	if r == nil {
		return nil
	}
	prefix := namespace + "/" + name + "@"
	versions := make([]string, 0, len(r.records))
	for key := range r.records {
		if strings.HasPrefix(key, prefix) {
			versions = append(versions, strings.TrimPrefix(key, prefix))
		}
	}
	sort.Strings(versions)
	return versions
}
