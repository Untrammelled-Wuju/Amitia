package devicemesh

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"path/filepath"
	"testing"
	"time"

	_ "github.com/glebarez/sqlite"
)

func seedDeviceApproval(t *testing.T, db *sql.DB, offerID, deviceID, publicKey, state string, createdAt time.Time) {
	t.Helper()
	if _, err := db.ExecContext(context.Background(), `INSERT INTO kernel_device_pairing_approvals(request_id,offer_id,space_id,device_id,runtime_id,platform,label,public_key,state,revision,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		"request-"+offerID+"-"+deviceID, offerID, "core", deviceID, "runtime-"+deviceID, "test", "test", publicKey, state, 1, createdAt.UTC().Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
}

func TestSQLDeviceIdentityKeysUseCompletedPairingState(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "identity-keys.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := EnsureSchema(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	completedKey := base64.RawURLEncoding.EncodeToString([]byte("completed-device-public-key-000000"))
	rejectedKey := base64.RawURLEncoding.EncodeToString([]byte("rejected-device-public-key-0000000"))
	pendingKey := base64.RawURLEncoding.EncodeToString([]byte("pending-device-public-key-00000000"))
	seedDeviceApproval(t, db, "offer-completed", "device-completed", completedKey, "completed", time.Now().Add(-2*time.Hour))
	seedDeviceApproval(t, db, "offer-rejected", "device-rejected", rejectedKey, "rejected", time.Now().Add(-3*time.Hour))
	seedDeviceApproval(t, db, "offer-pending", "device-pending", pendingKey, "pending", time.Now().Add(-4*time.Hour))

	keys := sqlDeviceIdentityKeys{db: db}
	got, err := keys.DevicePublicKey(context.Background(), "device-completed")
	if err != nil {
		t.Fatalf("completed pairing public key unavailable: %v", err)
	}
	if got != completedKey {
		t.Fatalf("public key mismatch: got=%q want=%q", got, completedKey)
	}

	if _, err := keys.DevicePublicKey(context.Background(), "device-rejected"); !errors.Is(err, ErrCrossDeviceIdentityUnavailable) {
		t.Fatalf("rejected pairing must not yield a key: err=%v", err)
	}
	if _, err := keys.DevicePublicKey(context.Background(), "device-pending"); !errors.Is(err, ErrCrossDeviceIdentityUnavailable) {
		t.Fatalf("pending pairing must not yield a key: err=%v", err)
	}
}

func TestSQLDeviceIdentityKeysPreferLatestApprovedOrCompleted(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "identity-keys-order.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := EnsureSchema(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	olderKey := base64.RawURLEncoding.EncodeToString([]byte("older-device-public-key-000000000"))
	newerKey := base64.RawURLEncoding.EncodeToString([]byte("newer-device-public-key-000000000"))
	seedDeviceApproval(t, db, "offer-order-old", "device-order", olderKey, "approved", time.Now().Add(-2*time.Hour))
	seedDeviceApproval(t, db, "offer-order-new", "device-order", newerKey, "completed", time.Now().Add(-1*time.Hour))

	keys := sqlDeviceIdentityKeys{db: db}
	got, err := keys.DevicePublicKey(context.Background(), "device-order")
	if err != nil {
		t.Fatalf("ordered public key lookup failed: %v", err)
	}
	if got != newerKey {
		t.Fatalf("expected latest approved/completed key: got=%q want=%q", got, newerKey)
	}
}
