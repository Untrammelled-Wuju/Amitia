package acquisition

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"time"
)

var ErrNoReleaseSnapshot = errors.New("acquisition: release snapshot not found")

// ReleasePersistence is the durable sink for authoritative release records.
// Private key material is never part of a snapshot: trusted keys and signer
// material are provisioned by the host and re-bound on restore.
type ReleasePersistence interface {
	Load(ctx context.Context) (ReleaseSnapshot, error)
	Save(ctx context.Context, snapshot ReleaseSnapshot) error
}

type ReleaseSnapshot struct {
	Version int                      `json:"version"`
	SavedAt time.Time                `json:"savedAt"`
	Records map[string]ReleaseRecord `json:"records"`
}

const ReleaseSnapshotVersion = 1

// SetPersistence installs an optional durable sink. State changes that matter
// for publication history are persisted synchronously; a failed save rolls the
// in-memory change back and fails the call instead of pretending durability.
func (r *ReleaseRegistry) SetPersistence(sink ReleasePersistence) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.persistence = sink
}

// Snapshot returns a copy of the authoritative release records.
func (r *ReleaseRegistry) Snapshot() ReleaseSnapshot {
	if r == nil {
		return ReleaseSnapshot{Version: ReleaseSnapshotVersion}
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.snapshotLocked()
}

// Restore rebinds previously published records to this registry's trusted keys.
// Every signature is re-verified against the trusted public keys so stale or
// foreign snapshots cannot smuggle state into a new trust root.
func (r *ReleaseRegistry) Restore(snapshot ReleaseSnapshot) error {
	if r == nil {
		return fmt.Errorf("%w: registry is nil", ErrReleaseInvalid)
	}
	if snapshot.Version != ReleaseSnapshotVersion {
		return fmt.Errorf("%w: version=%d expected=%d", ErrReleaseInvalid, snapshot.Version, ReleaseSnapshotVersion)
	}
	restored := make(map[string]ReleaseRecord, len(snapshot.Records))
	for key, record := range snapshot.Records {
		if key != releaseKey(record.Identity) {
			return fmt.Errorf("%w: record key=%q identity=%q", ErrReleaseInvalid, key, releaseKey(record.Identity))
		}
		public, trusted := r.trusted[record.Signature.KeyID]
		if !trusted {
			return fmt.Errorf("%w: artifact=%s key=%s", ErrReleaseUntrustedKey, key, record.Signature.KeyID)
		}
		if record.Signature.Digest != record.Identity.IdentityDigest() {
			return fmt.Errorf("%w: artifact=%s", ErrReleaseDigestMismatch, key)
		}
		if len(record.Signature.Signature) != ed25519.SignatureSize || !ed25519.Verify(public, []byte(record.Signature.Digest), record.Signature.Signature) {
			return fmt.Errorf("%w: artifact=%s key=%s", ErrReleaseSignature, key, record.Signature.KeyID)
		}
		restored[key] = record
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for key, record := range restored {
		if existing, found := r.records[key]; found && existing.Identity.ArtifactHash != record.Identity.ArtifactHash {
			return fmt.Errorf("%w: artifact=%s", ErrReleaseConflict, key)
		}
	}
	for key, record := range restored {
		r.records[key] = record
	}
	return nil
}

func (r *ReleaseRegistry) snapshotLocked() ReleaseSnapshot {
	records := r.recordsLocked()
	savedAt := time.Now().UTC()
	return ReleaseSnapshot{
		Version: ReleaseSnapshotVersion,
		SavedAt: savedAt,
		Records: records,
	}
}

func (r *ReleaseRegistry) recordsLocked() map[string]ReleaseRecord {
	records := make(map[string]ReleaseRecord, len(r.records))
	for key, record := range r.records {
		records[key] = record
	}
	return records
}

func (r *ReleaseRegistry) persistLocked(ctx context.Context) error {
	if r.persistence == nil {
		return nil
	}
	snapshot := r.snapshotLocked()
	if err := r.persistence.Save(ctx, snapshot); err != nil {
		return fmt.Errorf("acquisition: persist release records: %w", err)
	}
	return nil
}
