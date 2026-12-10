package event

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	_ "github.com/glebarez/sqlite"
)

func newAttemptTestStore(t *testing.T) (*SQLiteDeliveryStore, func()) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "event_attempt_test.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := migrateTestDB(db); err != nil {
		t.Fatalf("migrate db: %v", err)
	}
	return NewSQLiteDeliveryStore(db), func() {
		_ = db.Close()
		_ = os.Remove(dbPath)
	}
}

func createAttemptTestDelivery(t *testing.T, store *SQLiteDeliveryStore) Delivery {
	t.Helper()
	now := time.Now().UTC()
	delivery := Delivery{
		DeliveryID:     newDeliveryID(),
		EventID:        "evt-attempt",
		SubscriptionID: "contrib-attempt",
		ExtensionID:    "com.test/attempt",
		ModuleID:       "main",
		Status:         DeliveryStatusPending,
		MaxAttempts:    5,
		AvailableAt:    now,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := store.CreateDelivery(context.Background(), delivery); err != nil {
		t.Fatalf("create delivery: %v", err)
	}
	return delivery
}

func TestDeliveryStore_AttemptPersistsAcrossClaims(t *testing.T) {
	store, cleanup := newAttemptTestStore(t)
	defer cleanup()
	ctx := context.Background()
	delivery := createAttemptTestDelivery(t, store)
	policy := DefaultRetryPolicy()

	for want := 1; want <= 5; want++ {
		claimed, err := store.ClaimNextDeliveries(ctx, "owner", time.Minute, 10)
		if err != nil {
			t.Fatalf("claim %d: %v", want, err)
		}
		if len(claimed) != 1 {
			t.Fatalf("claim %d: got %d deliveries, want 1", want, len(claimed))
		}
		if claimed[0].DeliveryID != delivery.DeliveryID {
			t.Fatalf("claim %d: got delivery %s, want %s", want, claimed[0].DeliveryID, delivery.DeliveryID)
		}
		if claimed[0].Attempt != want-1 {
			t.Fatalf("claim %d: attempt=%d, want %d", want, claimed[0].Attempt, want-1)
		}
		claimed[0].Start("runtime-test")
		if claimed[0].Attempt != want {
			t.Fatalf("start %d: attempt=%d, want %d", want, claimed[0].Attempt, want)
		}
		claimed[0].Fail("timeout", "boom", policy)
		if err := store.UpdateDeliveryStatus(ctx, claimed[0].DeliveryID, claimed[0].Status, claimed[0].Attempt, claimed[0].ErrorCode, claimed[0].ErrorMessage); err != nil {
			t.Fatalf("update after attempt %d: %v", want, err)
		}
		stored, err := store.GetDelivery(ctx, delivery.DeliveryID)
		if err != nil {
			t.Fatalf("get after attempt %d: %v", want, err)
		}
		if stored.Attempt != want {
			t.Fatalf("after attempt %d: persisted attempt=%d, want %d", want, stored.Attempt, want)
		}
		if want < 5 && stored.Status != DeliveryStatusRetryWait {
			t.Fatalf("after attempt %d: status=%s, want retry_wait", want, stored.Status)
		}
		if want == 5 && stored.Status != DeliveryStatusDeadLetter {
			t.Fatalf("after attempt %d: status=%s, want dead_letter", want, stored.Status)
		}
	}

	claimed, err := store.ClaimNextDeliveries(ctx, "owner", time.Minute, 10)
	if err != nil {
		t.Fatalf("post-dead-letter claim: %v", err)
	}
	if len(claimed) != 0 {
		t.Fatalf("dead letter must not be reclaimed, got %d deliveries", len(claimed))
	}
}

func TestDeliveryStore_UpdateDeliveryStatus_AttemptIdempotent(t *testing.T) {
	store, cleanup := newAttemptTestStore(t)
	defer cleanup()
	ctx := context.Background()
	delivery := createAttemptTestDelivery(t, store)

	claimed, err := store.ClaimNextDeliveries(ctx, "owner", time.Minute, 10)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if len(claimed) != 1 {
		t.Fatalf("got %d deliveries, want 1", len(claimed))
	}
	claimed[0].Start("runtime-test")

	for i := 0; i < 3; i++ {
		if err := store.UpdateDeliveryStatus(ctx, claimed[0].DeliveryID, DeliveryStatusRetryWait, claimed[0].Attempt, "timeout", "boom"); err != nil {
			t.Fatalf("repeat update %d: %v", i, err)
		}
	}
	stored, err := store.GetDelivery(ctx, delivery.DeliveryID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if stored.Attempt != 1 {
		t.Fatalf("repeated updates drifted attempt to %d, want 1", stored.Attempt)
	}

	if err := store.UpdateDeliveryStatus(ctx, claimed[0].DeliveryID, DeliveryStatusRetryWait, 0, "timeout", "boom"); err != nil {
		t.Fatalf("stale update: %v", err)
	}
	stored, err = store.GetDelivery(ctx, delivery.DeliveryID)
	if err != nil {
		t.Fatalf("get after stale update: %v", err)
	}
	if stored.Attempt != 1 {
		t.Fatalf("stale update regressed attempt to %d, want 1", stored.Attempt)
	}
}

func TestEventE2E_RetryExhaustion_DeadLetter(t *testing.T) {
	svc, _, _, handler, cleanup := setupTestService(t, true, true, true, true)
	defer cleanup()
	handler.reset(999, "transient_error")

	if err := svc.Start(context.Background()); err != nil {
		t.Fatalf("start service: %v", err)
	}

	def := makeTestSubscriptionDef("contrib-exhaust", "com.test/exhaust", "system.test")
	def.RetryPolicy = RetryPolicy{
		MaxAttempts:    5,
		InitialBackoff: 20 * time.Millisecond,
		MaxBackoff:     50 * time.Millisecond,
		Multiplier:     1,
	}
	if err := svc.RegisterSubscription(context.Background(), def); err != nil {
		t.Fatalf("register subscription: %v", err)
	}

	eventID := publishTestEvent(t, svc, "system.test")

	if !waitForDeliveryStatus(svc, eventID, DeliveryStatusDeadLetter, 10*time.Second) {
		deliveries, _ := svc.ListDeliveriesByEvent(context.Background(), eventID)
		for _, d := range deliveries {
			t.Logf("delivery %s status=%s attempt=%d code=%s", d.DeliveryID, d.Status, d.Attempt, d.ErrorCode)
		}
		t.Fatalf("expected delivery to end up in dead letter after exhausting attempts")
	}

	deliveries, err := svc.ListDeliveriesByEvent(context.Background(), eventID)
	if err != nil {
		t.Fatalf("list deliveries: %v", err)
	}
	if len(deliveries) != 1 {
		t.Fatalf("got %d deliveries, want 1", len(deliveries))
	}
	if deliveries[0].Attempt != 5 {
		t.Errorf("attempt=%d, want 5", deliveries[0].Attempt)
	}
	if deliveries[0].ErrorCode != "timeout" {
		t.Errorf("error code=%s, want timeout", deliveries[0].ErrorCode)
	}
	if handler.count() != 5 {
		t.Errorf("handler calls=%d, want 5", handler.count())
	}

	deadLetters, err := svc.ListDeadLetters(context.Background(), DeadLetterFilter{}, 10, 0)
	if err != nil {
		t.Fatalf("list dead letters: %v", err)
	}
	if len(deadLetters) != 1 {
		t.Fatalf("got %d dead letters, want 1", len(deadLetters))
	}
	if deadLetters[0].Reason != DeadLetterMaxAttempts {
		t.Errorf("dead letter reason=%s, want %s", deadLetters[0].Reason, DeadLetterMaxAttempts)
	}
	if deadLetters[0].Attempts != 5 {
		t.Errorf("dead letter attempts=%d, want 5", deadLetters[0].Attempts)
	}

	time.Sleep(300 * time.Millisecond)
	if handler.count() != 5 {
		t.Errorf("handler calls after settle=%d, want 5 (dead letter must not be reclaimed)", handler.count())
	}
	deliveries, err = svc.ListDeliveriesByEvent(context.Background(), eventID)
	if err != nil {
		t.Fatalf("list deliveries after settle: %v", err)
	}
	if deliveries[0].Status != DeliveryStatusDeadLetter {
		t.Errorf("status after settle=%s, want dead_letter", deliveries[0].Status)
	}
}
