package coordination_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/devicemesh/coordination"
	_ "github.com/u-ai/backend/internal/extension/kernel/persistence/sqlite"
)

var redeliveryBase = time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)

func openRedeliveryLedgerFor(t *testing.T, path, ownerKey string) (*sql.DB, *coordination.RedeliveryLedger) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	ledger, err := coordination.NewRedeliveryLedger(context.Background(), db, ownerKey)
	if err != nil {
		t.Fatal(err)
	}
	return db, ledger
}

func openRedeliveryLedger(t *testing.T, path string) (*sql.DB, *coordination.RedeliveryLedger) {
	t.Helper()
	return openRedeliveryLedgerFor(t, path, "owner-1")
}

func seedRedeliveryRequest(operationID, dedupeKey string, kind coordination.RedeliveryKind, ttl time.Duration) coordination.RedeliveryRequest {
	return coordination.RedeliveryRequest{
		OperationID:    operationID,
		TargetDeviceID: "device-b",
		Kind:           kind,
		DedupeKey:      dedupeKey,
		PayloadDigest:  "digest-" + dedupeKey,
		TTL:            ttl,
	}
}

func seedRedelivery(t *testing.T, ledger *coordination.RedeliveryLedger, request coordination.RedeliveryRequest) coordination.RedeliveryEntry {
	t.Helper()
	entry, err := ledger.Register(context.Background(), request)
	if err != nil {
		t.Fatalf("register %s: %v", request.OperationID, err)
	}
	return entry
}

func redeliveryIDs(entries []coordination.RedeliveryEntry) []string {
	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		ids = append(ids, entry.OperationID)
	}
	return ids
}

func redeliveryCallIDs(plan coordination.RedeliveryPlan) []string {
	calls := plan.Calls()
	ids := make([]string, 0, len(calls))
	for _, call := range calls {
		ids = append(ids, call.OperationID)
	}
	return ids
}

func TestRedeliveryRegisterIsIdempotent(t *testing.T) {
	ctx := context.Background()
	db, ledger := openRedeliveryLedger(t, filepath.Join(t.TempDir(), "redelivery.db"))
	defer db.Close()
	ledger.Now = func() time.Time { return redeliveryBase }

	request := seedRedeliveryRequest("op-1", "dedupe-1", coordination.RedeliverySafeIdempotent, 5*time.Minute)
	first := seedRedelivery(t, ledger, request)
	if first.State != coordination.RedeliveryPending {
		t.Fatalf("state=%s", first.State)
	}
	ledger.Now = func() time.Time { return redeliveryBase.Add(time.Minute) }
	again := seedRedelivery(t, ledger, request)
	if again.OperationID != first.OperationID {
		t.Fatalf("duplicate register created %s", again.OperationID)
	}
	if !again.EnqueuedAt.Equal(first.EnqueuedAt) || !again.ExpiresAt.Equal(first.ExpiresAt) {
		t.Fatalf("duplicate register rewrote timeline: %s/%s -> %s/%s", first.EnqueuedAt, first.ExpiresAt, again.EnqueuedAt, again.ExpiresAt)
	}
	plan, err := ledger.PlanOnReconnect(ctx, redeliveryBase.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if len(plan.Calls()) != 1 {
		t.Fatalf("duplicate register produced %d calls", len(plan.Calls()))
	}
}

func TestRedeliveryRegisterConflictAware(t *testing.T) {
	ctx := context.Background()
	db, ledger := openRedeliveryLedger(t, filepath.Join(t.TempDir(), "redelivery.db"))
	defer db.Close()
	ledger.Now = func() time.Time { return redeliveryBase }
	seedRedelivery(t, ledger, seedRedeliveryRequest("op-1", "dedupe-1", coordination.RedeliverySafeIdempotent, 5*time.Minute))

	otherDigest := seedRedeliveryRequest("op-2", "dedupe-1", coordination.RedeliverySafeIdempotent, 5*time.Minute)
	otherDigest.PayloadDigest = "digest-other"
	if _, err := ledger.Register(ctx, otherDigest); !errors.Is(err, coordination.ErrRedeliveryConflict) {
		t.Fatalf("dedupe conflict: %v", err)
	}
	otherKey := seedRedeliveryRequest("op-1", "dedupe-2", coordination.RedeliverySafeIdempotent, 5*time.Minute)
	if _, err := ledger.Register(ctx, otherKey); !errors.Is(err, coordination.ErrRedeliveryConflict) {
		t.Fatalf("operation conflict: %v", err)
	}
	otherTTL := seedRedeliveryRequest("op-3", "dedupe-1", coordination.RedeliverySafeIdempotent, 6*time.Minute)
	if _, err := ledger.Register(ctx, otherTTL); !errors.Is(err, coordination.ErrRedeliveryConflict) {
		t.Fatalf("ttl conflict: %v", err)
	}
	otherKind := seedRedeliveryRequest("op-4", "dedupe-1", coordination.RedeliveryUnknownSideEffect, 5*time.Minute)
	if _, err := ledger.Register(ctx, otherKind); !errors.Is(err, coordination.ErrRedeliveryConflict) {
		t.Fatalf("kind conflict: %v", err)
	}
}

func TestRedeliveryRejectsInvalidInput(t *testing.T) {
	ctx := context.Background()
	db, ledger := openRedeliveryLedger(t, filepath.Join(t.TempDir(), "redelivery.db"))
	defer db.Close()
	ledger.Now = func() time.Time { return redeliveryBase }

	valid := seedRedeliveryRequest("op-x", "dedupe-x", coordination.RedeliverySafeIdempotent, time.Minute)
	cases := map[string]coordination.RedeliveryRequest{
		"empty operation": valid,
		"empty target":    valid,
		"empty dedupe":    valid,
		"empty payload":   valid,
		"unknown kind":    valid,
		"zero ttl":        valid,
		"oversized ttl":   valid,
		"empty intent":    valid,
	}
	noOperation := valid
	noOperation.OperationID = " "
	cases["empty operation"] = noOperation
	noTarget := valid
	noTarget.TargetDeviceID = " "
	cases["empty target"] = noTarget
	noDedupe := valid
	noDedupe.DedupeKey = ""
	cases["empty dedupe"] = noDedupe
	noPayload := valid
	noPayload.PayloadDigest = ""
	cases["empty payload"] = noPayload
	badKind := valid
	badKind.Kind = coordination.RedeliveryKind("fire-and-forget")
	cases["unknown kind"] = badKind
	zeroTTL := valid
	zeroTTL.TTL = 0
	cases["zero ttl"] = zeroTTL
	hugeTTL := valid
	hugeTTL.TTL = 25 * time.Hour
	cases["oversized ttl"] = hugeTTL
	badIntent := valid
	badIntent.Intents = []string{"device-b:light.on", " "}
	cases["empty intent"] = badIntent
	for name, request := range cases {
		if _, err := ledger.Register(ctx, request); !errors.Is(err, coordination.ErrRedeliveryInvalid) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if _, err := ledger.Record(ctx, " "); !errors.Is(err, coordination.ErrRedeliveryInvalid) {
		t.Fatalf("empty record id: %v", err)
	}
	if _, err := ledger.Record(ctx, "op-absent"); !errors.Is(err, coordination.ErrRedeliveryNotFound) {
		t.Fatalf("missing record: %v", err)
	}
	if _, err := ledger.MarkDelivered(ctx, " "); !errors.Is(err, coordination.ErrRedeliveryInvalid) {
		t.Fatalf("empty delivered id: %v", err)
	}
	if _, err := ledger.ResolveReconcile(ctx, "op-x", " "); !errors.Is(err, coordination.ErrRedeliveryEvidence) {
		t.Fatalf("empty resolution: %v", err)
	}
	if _, err := coordination.NewRedeliveryLedger(ctx, nil, "owner-1"); !errors.Is(err, coordination.ErrRedeliveryInvalid) {
		t.Fatalf("nil db: %v", err)
	}
	if _, err := coordination.NewRedeliveryLedger(ctx, db, " "); !errors.Is(err, coordination.ErrRedeliveryInvalid) {
		t.Fatalf("empty owner: %v", err)
	}
}

func TestRedeliverySafeIdempotentRedeliveredOnce(t *testing.T) {
	ctx := context.Background()
	db, ledger := openRedeliveryLedger(t, filepath.Join(t.TempDir(), "redelivery.db"))
	defer db.Close()
	ledger.Now = func() time.Time { return redeliveryBase }
	request := seedRedeliveryRequest("op-1", "dedupe-1", coordination.RedeliverySafeIdempotent, 5*time.Minute)
	request.Intents = []string{"device-b:light.on"}
	seedRedelivery(t, ledger, request)

	plan, err := ledger.PlanOnReconnect(ctx, redeliveryBase.Add(time.Minute))
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if err := plan.Verify(); err != nil {
		t.Fatalf("plan invariant: %v", err)
	}
	if len(plan.Redeliver) != 1 || len(plan.Calls()) != 1 {
		t.Fatalf("redeliver=%d calls=%d", len(plan.Redeliver), len(plan.Calls()))
	}
	if plan.Calls()[0].TargetDeviceID != "device-b" || plan.Calls()[0].Kind != coordination.RedeliverySafeIdempotent {
		t.Fatalf("call=%+v", plan.Calls()[0])
	}
	if len(plan.Reconcile)+len(plan.Expired)+len(plan.Skipped) != 0 {
		t.Fatalf("unexpected buckets: reconcile=%d expired=%d skipped=%d", len(plan.Reconcile), len(plan.Expired), len(plan.Skipped))
	}

	delivered, err := ledger.MarkDelivered(ctx, "op-1")
	if err != nil {
		t.Fatalf("mark delivered: %v", err)
	}
	if delivered.State != coordination.RedeliveryDelivered || delivered.DeliveredAt.IsZero() {
		t.Fatalf("state=%s deliveredAt=%s", delivered.State, delivered.DeliveredAt)
	}
	second, err := ledger.PlanOnReconnect(ctx, redeliveryBase.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("second plan: %v", err)
	}
	if len(second.Redeliver) != 0 || len(second.Calls()) != 0 || len(second.Skipped) != 1 {
		t.Fatalf("redelivered twice: redeliver=%d calls=%d skipped=%d", len(second.Redeliver), len(second.Calls()), len(second.Skipped))
	}
}

func TestRedeliveryUnknownSideEffectNeverRedelivered(t *testing.T) {
	ctx := context.Background()
	db, ledger := openRedeliveryLedger(t, filepath.Join(t.TempDir(), "redelivery.db"))
	defer db.Close()
	ledger.Now = func() time.Time { return redeliveryBase }
	request := seedRedeliveryRequest("op-1", "dedupe-1", coordination.RedeliveryUnknownSideEffect, 5*time.Minute)
	request.Intents = []string{"device-b:fan.on"}
	entry := seedRedelivery(t, ledger, request)
	if len(entry.Intents) != 1 {
		t.Fatalf("seed intents=%d", len(entry.Intents))
	}

	plan, err := ledger.PlanOnReconnect(ctx, redeliveryBase.Add(time.Minute))
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if err := plan.Verify(); err != nil {
		t.Fatalf("plan invariant: %v", err)
	}
	if len(plan.Reconcile) != 1 || len(plan.Redeliver) != 0 || len(plan.Calls()) != 0 {
		t.Fatalf("reconcile=%d redeliver=%d calls=%d", len(plan.Reconcile), len(plan.Redeliver), len(plan.Calls()))
	}
	if plan.Reconcile[0].State != coordination.RedeliveryReconcileRequired {
		t.Fatalf("state=%s", plan.Reconcile[0].State)
	}
	if len(plan.Reconcile[0].Intents) != 0 {
		t.Fatalf("reconcile kept %d intents", len(plan.Reconcile[0].Intents))
	}
	record, err := ledger.Record(ctx, "op-1")
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	if record.State != coordination.RedeliveryReconcileRequired || len(record.Intents) != 0 {
		t.Fatalf("state=%s intents=%d", record.State, len(record.Intents))
	}
	late, err := ledger.PlanOnReconnect(ctx, redeliveryBase.Add(48*time.Hour))
	if err != nil {
		t.Fatalf("late plan: %v", err)
	}
	if len(late.Reconcile) != 1 || len(late.Calls()) != 0 || len(late.Expired) != 0 {
		t.Fatalf("late plan dispatched: reconcile=%d calls=%d expired=%d", len(late.Reconcile), len(late.Calls()), len(late.Expired))
	}
}

func TestRedeliveryExpiredEntryNeverDispatches(t *testing.T) {
	ctx := context.Background()
	db, ledger := openRedeliveryLedger(t, filepath.Join(t.TempDir(), "redelivery.db"))
	defer db.Close()
	ledger.Now = func() time.Time { return redeliveryBase }
	request := seedRedeliveryRequest("op-1", "dedupe-1", coordination.RedeliverySafeIdempotent, 2*time.Minute)
	request.Intents = []string{"device-b:light.on"}
	seedRedelivery(t, ledger, request)

	plan, err := ledger.PlanOnReconnect(ctx, redeliveryBase.Add(3*time.Minute))
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if err := plan.Verify(); err != nil {
		t.Fatalf("plan invariant: %v", err)
	}
	if len(plan.Expired) != 1 || len(plan.Redeliver) != 0 || len(plan.Calls()) != 0 {
		t.Fatalf("expired=%d redeliver=%d calls=%d", len(plan.Expired), len(plan.Redeliver), len(plan.Calls()))
	}
	if plan.Expired[0].State != coordination.RedeliveryExpired {
		t.Fatalf("state=%s", plan.Expired[0].State)
	}
	if len(plan.Expired[0].Intents) != 0 {
		t.Fatalf("expired entry kept %d intents", len(plan.Expired[0].Intents))
	}
	record, err := ledger.Record(ctx, "op-1")
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	if record.State != coordination.RedeliveryExpired || len(record.Intents) != 0 {
		t.Fatalf("persisted state=%s intents=%d", record.State, len(record.Intents))
	}
}

func TestRedeliveryPlanProvesNoCallsForExpiredOrReconcile(t *testing.T) {
	ctx := context.Background()
	db, ledger := openRedeliveryLedger(t, filepath.Join(t.TempDir(), "redelivery.db"))
	defer db.Close()
	ledger.Now = func() time.Time { return redeliveryBase }
	seedRedelivery(t, ledger, seedRedeliveryRequest("op-safe", "dedupe-safe", coordination.RedeliverySafeIdempotent, 5*time.Minute))
	seedRedelivery(t, ledger, seedRedeliveryRequest("op-unknown", "dedupe-unknown", coordination.RedeliveryUnknownSideEffect, 5*time.Minute))
	seedRedelivery(t, ledger, seedRedeliveryRequest("op-stale", "dedupe-stale", coordination.RedeliverySafeIdempotent, time.Minute))

	plan, err := ledger.PlanOnReconnect(ctx, redeliveryBase.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if err := plan.Verify(); err != nil {
		t.Fatalf("plan invariant: %v", err)
	}
	if got := strings.Join(redeliveryIDs(plan.Redeliver), ","); got != "op-safe" {
		t.Fatalf("redeliver=%s", got)
	}
	if got := strings.Join(redeliveryIDs(plan.Expired), ","); got != "op-stale" {
		t.Fatalf("expired=%s", got)
	}
	if got := strings.Join(redeliveryIDs(plan.Reconcile), ","); got != "op-unknown" {
		t.Fatalf("reconcile=%s", got)
	}
	if got := strings.Join(redeliveryCallIDs(plan), ","); got != "op-safe" {
		t.Fatalf("calls=%s", got)
	}
	blocked := make(map[string]struct{}, len(plan.Expired)+len(plan.Reconcile))
	for _, entry := range append(append([]coordination.RedeliveryEntry{}, plan.Expired...), plan.Reconcile...) {
		blocked[entry.OperationID] = struct{}{}
	}
	for _, call := range plan.Calls() {
		if _, exists := blocked[call.OperationID]; exists {
			t.Fatalf("blocked operation %s reached device call", call.OperationID)
		}
		if call.Kind != coordination.RedeliverySafeIdempotent {
			t.Fatalf("call %s kind=%s", call.OperationID, call.Kind)
		}
	}

	forged := plan
	forged.Expired = append(append([]coordination.RedeliveryEntry{}, plan.Expired...), plan.Redeliver[0])
	if err := forged.Verify(); !errors.Is(err, coordination.ErrRedeliveryInvariant) {
		t.Fatalf("forged plan accepted: %v", err)
	}
	reordered := plan
	reordered.Reconcile = append(append([]coordination.RedeliveryEntry{}, plan.Reconcile...), plan.Redeliver[0])
	if err := reordered.Verify(); !errors.Is(err, coordination.ErrRedeliveryInvariant) {
		t.Fatalf("reconcile leak accepted: %v", err)
	}
}

func TestRedeliveryDedupeKeyDeliveredOnce(t *testing.T) {
	ctx := context.Background()
	db, ledger := openRedeliveryLedger(t, filepath.Join(t.TempDir(), "redelivery.db"))
	defer db.Close()
	ledger.Now = func() time.Time { return redeliveryBase }
	seedRedelivery(t, ledger, seedRedeliveryRequest("op-1", "dedupe-1", coordination.RedeliverySafeIdempotent, 5*time.Minute))

	duplicate := seedRedelivery(t, ledger, seedRedeliveryRequest("op-2", "dedupe-1", coordination.RedeliverySafeIdempotent, 5*time.Minute))
	if duplicate.OperationID != "op-1" {
		t.Fatalf("dedupe key bound to %s", duplicate.OperationID)
	}
	plan, err := ledger.PlanOnReconnect(ctx, redeliveryBase.Add(time.Minute))
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if got := strings.Join(redeliveryCallIDs(plan), ","); got != "op-1" {
		t.Fatalf("calls=%s", got)
	}
	if _, err := ledger.MarkDelivered(ctx, "op-1"); err != nil {
		t.Fatalf("mark delivered: %v", err)
	}
	after, err := ledger.PlanOnReconnect(ctx, redeliveryBase.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("plan after delivery: %v", err)
	}
	if len(after.Redeliver) != 0 || len(after.Calls()) != 0 || len(after.Skipped) != 1 {
		t.Fatalf("delivered entry redelivered: redeliver=%d calls=%d skipped=%d", len(after.Redeliver), len(after.Calls()), len(after.Skipped))
	}
	third := seedRedelivery(t, ledger, seedRedeliveryRequest("op-3", "dedupe-1", coordination.RedeliverySafeIdempotent, 5*time.Minute))
	if third.OperationID != "op-1" || third.State != coordination.RedeliveryDelivered {
		t.Fatalf("re-register after delivery created %s state=%s", third.OperationID, third.State)
	}
}

func TestRedeliveryExpirySurvivesRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "redelivery.db")
	db, ledger := openRedeliveryLedger(t, path)
	ledger.Now = func() time.Time { return redeliveryBase }
	request := seedRedeliveryRequest("op-1", "dedupe-1", coordination.RedeliverySafeIdempotent, 3*time.Minute)
	request.Intents = []string{"device-b:light.on"}
	seedRedelivery(t, ledger, request)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, restored := openRedeliveryLedger(t, path)
	restored.Now = func() time.Time { return redeliveryBase.Add(10 * time.Minute) }
	plan, err := restored.PlanOnReconnect(ctx, redeliveryBase.Add(10*time.Minute))
	if err != nil {
		t.Fatalf("restored plan: %v", err)
	}
	if len(plan.Expired) != 1 || len(plan.Calls()) != 0 || len(plan.Redeliver) != 0 {
		t.Fatalf("expired=%d calls=%d redeliver=%d", len(plan.Expired), len(plan.Calls()), len(plan.Redeliver))
	}
	if err := plan.Verify(); err != nil {
		t.Fatalf("restored plan invariant: %v", err)
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}

	thrice, second := openRedeliveryLedger(t, path)
	defer thrice.Close()
	record, err := second.Record(ctx, "op-1")
	if err != nil {
		t.Fatalf("record after second restart: %v", err)
	}
	if record.State != coordination.RedeliveryExpired || len(record.Intents) != 0 {
		t.Fatalf("restored state=%s intents=%d", record.State, len(record.Intents))
	}
	if record.ExpiresAt.After(redeliveryBase.Add(3 * time.Minute)) {
		t.Fatalf("restored expiry=%s", record.ExpiresAt)
	}
}

func TestRedeliveryDeliveredIsTerminal(t *testing.T) {
	ctx := context.Background()
	db, ledger := openRedeliveryLedger(t, filepath.Join(t.TempDir(), "redelivery.db"))
	defer db.Close()
	ledger.Now = func() time.Time { return redeliveryBase }
	seedRedelivery(t, ledger, seedRedeliveryRequest("op-1", "dedupe-1", coordination.RedeliverySafeIdempotent, 5*time.Minute))

	first, err := ledger.MarkDelivered(ctx, "op-1")
	if err != nil {
		t.Fatalf("mark delivered: %v", err)
	}
	again, err := ledger.MarkDelivered(ctx, "op-1")
	if err != nil {
		t.Fatalf("duplicate delivered: %v", err)
	}
	if !again.DeliveredAt.Equal(first.DeliveredAt) {
		t.Fatalf("duplicate delivered moved timestamp: %s -> %s", first.DeliveredAt, again.DeliveredAt)
	}
	plan, err := ledger.PlanOnReconnect(ctx, redeliveryBase.Add(time.Minute))
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if len(plan.Skipped) != 1 || len(plan.Redeliver) != 0 || len(plan.Calls()) != 0 {
		t.Fatalf("skipped=%d redeliver=%d calls=%d", len(plan.Skipped), len(plan.Redeliver), len(plan.Calls()))
	}
	if _, err := ledger.ResolveReconcile(ctx, "op-1", "已投递"); !errors.Is(err, coordination.ErrRedeliverySealed) {
		t.Fatalf("reconcile after delivery: %v", err)
	}
}

func TestRedeliveryExpiredIsTerminal(t *testing.T) {
	ctx := context.Background()
	db, ledger := openRedeliveryLedger(t, filepath.Join(t.TempDir(), "redelivery.db"))
	defer db.Close()
	ledger.Now = func() time.Time { return redeliveryBase }
	seedRedelivery(t, ledger, seedRedeliveryRequest("op-1", "dedupe-1", coordination.RedeliverySafeIdempotent, time.Minute))

	plan, err := ledger.PlanOnReconnect(ctx, redeliveryBase.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if len(plan.Expired) != 1 {
		t.Fatalf("expired=%d", len(plan.Expired))
	}
	if _, err := ledger.MarkDelivered(ctx, "op-1"); !errors.Is(err, coordination.ErrRedeliverySealed) {
		t.Fatalf("deliver expired: %v", err)
	}
	if _, err := ledger.ResolveReconcile(ctx, "op-1", "已对账"); !errors.Is(err, coordination.ErrRedeliverySealed) {
		t.Fatalf("reconcile expired: %v", err)
	}
	repeat, err := ledger.PlanOnReconnect(ctx, redeliveryBase.Add(3*time.Minute))
	if err != nil {
		t.Fatalf("repeat plan: %v", err)
	}
	if len(repeat.Expired) != 1 || len(repeat.Calls()) != 0 {
		t.Fatalf("expired=%d calls=%d", len(repeat.Expired), len(repeat.Calls()))
	}

	seedRedelivery(t, ledger, seedRedeliveryRequest("op-2", "dedupe-2", coordination.RedeliverySafeIdempotent, time.Minute))
	ledger.Now = func() time.Time { return redeliveryBase.Add(5 * time.Minute) }
	if _, err := ledger.MarkDelivered(ctx, "op-2"); !errors.Is(err, coordination.ErrRedeliverySealed) {
		t.Fatalf("late delivery: %v", err)
	}
	late, err := ledger.Record(ctx, "op-2")
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	if late.State != coordination.RedeliveryExpired {
		t.Fatalf("late delivery state=%s", late.State)
	}
}

func TestRedeliveryPlanIdempotentAcrossRuns(t *testing.T) {
	ctx := context.Background()
	db, ledger := openRedeliveryLedger(t, filepath.Join(t.TempDir(), "redelivery.db"))
	defer db.Close()
	ledger.Now = func() time.Time { return redeliveryBase }
	seedRedelivery(t, ledger, seedRedeliveryRequest("op-1", "dedupe-1", coordination.RedeliverySafeIdempotent, 5*time.Minute))
	seedRedelivery(t, ledger, seedRedeliveryRequest("op-2", "dedupe-2", coordination.RedeliveryUnknownSideEffect, 5*time.Minute))

	first, err := ledger.PlanOnReconnect(ctx, redeliveryBase.Add(time.Minute))
	if err != nil {
		t.Fatalf("first plan: %v", err)
	}
	second, err := ledger.PlanOnReconnect(ctx, redeliveryBase.Add(time.Minute))
	if err != nil {
		t.Fatalf("second plan: %v", err)
	}
	for name, pair := range map[string][2]string{
		"redeliver": {strings.Join(redeliveryIDs(first.Redeliver), ","), strings.Join(redeliveryIDs(second.Redeliver), ",")},
		"reconcile": {strings.Join(redeliveryIDs(first.Reconcile), ","), strings.Join(redeliveryIDs(second.Reconcile), ",")},
		"expired":   {strings.Join(redeliveryIDs(first.Expired), ","), strings.Join(redeliveryIDs(second.Expired), ",")},
	} {
		if pair[0] != pair[1] {
			t.Fatalf("%s bucket changed: %s -> %s", name, pair[0], pair[1])
		}
	}
	if len(first.Calls()) != 1 || len(second.Calls()) != 1 {
		t.Fatalf("calls=%d/%d", len(first.Calls()), len(second.Calls()))
	}
	pending, err := ledger.Record(ctx, "op-1")
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	if pending.State != coordination.RedeliveryPending {
		t.Fatalf("planning mutated pending entry: %s", pending.State)
	}
}

func TestRedeliveryReconcileRequiresEvidence(t *testing.T) {
	ctx := context.Background()
	db, ledger := openRedeliveryLedger(t, filepath.Join(t.TempDir(), "redelivery.db"))
	defer db.Close()
	ledger.Now = func() time.Time { return redeliveryBase }
	seedRedelivery(t, ledger, seedRedeliveryRequest("op-1", "dedupe-1", coordination.RedeliveryUnknownSideEffect, 5*time.Minute))
	seedRedelivery(t, ledger, seedRedeliveryRequest("op-2", "dedupe-2", coordination.RedeliverySafeIdempotent, 5*time.Minute))

	if _, err := ledger.ResolveReconcile(ctx, "op-1", " "); !errors.Is(err, coordination.ErrRedeliveryEvidence) {
		t.Fatalf("blank evidence: %v", err)
	}
	if _, err := ledger.ResolveReconcile(ctx, "op-1", "设备回执显示未执行"); !errors.Is(err, coordination.ErrRedeliverySealed) {
		t.Fatalf("reconcile before plan: %v", err)
	}
	if _, err := ledger.ResolveReconcile(ctx, "op-2", "设备回执显示未执行"); !errors.Is(err, coordination.ErrRedeliverySealed) {
		t.Fatalf("reconcile safe entry: %v", err)
	}
	if _, err := ledger.ResolveReconcile(ctx, "op-absent", "设备回执显示未执行"); !errors.Is(err, coordination.ErrRedeliveryNotFound) {
		t.Fatalf("reconcile missing entry: %v", err)
	}
	if _, err := ledger.PlanOnReconnect(ctx, redeliveryBase.Add(time.Minute)); err != nil {
		t.Fatalf("plan: %v", err)
	}
	resolved, err := ledger.ResolveReconcile(ctx, "op-1", "设备回执显示未执行")
	if err != nil {
		t.Fatalf("resolve reconcile: %v", err)
	}
	if resolved.State != coordination.RedeliveryDelivered || resolved.Reason != "设备回执显示未执行" {
		t.Fatalf("state=%s reason=%s", resolved.State, resolved.Reason)
	}
}

func TestRedeliveryResolvedReconcileNeverRedelivered(t *testing.T) {
	ctx := context.Background()
	db, ledger := openRedeliveryLedger(t, filepath.Join(t.TempDir(), "redelivery.db"))
	defer db.Close()
	ledger.Now = func() time.Time { return redeliveryBase }
	request := seedRedeliveryRequest("op-1", "dedupe-1", coordination.RedeliveryUnknownSideEffect, 5*time.Minute)
	request.Intents = []string{"device-b:factory-reset"}
	seedRedelivery(t, ledger, request)

	plan, err := ledger.PlanOnReconnect(ctx, redeliveryBase.Add(time.Minute))
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if len(plan.Reconcile) != 1 || len(plan.Calls()) != 0 {
		t.Fatalf("reconcile=%d calls=%d", len(plan.Reconcile), len(plan.Calls()))
	}
	if _, err := ledger.ResolveReconcile(ctx, "op-1", "设备回执显示未执行"); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	after, err := ledger.PlanOnReconnect(ctx, redeliveryBase.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("plan after resolve: %v", err)
	}
	if len(after.Redeliver) != 0 || len(after.Calls()) != 0 || len(after.Skipped) != 1 {
		t.Fatalf("resolved entry redelivered: redeliver=%d calls=%d skipped=%d", len(after.Redeliver), len(after.Calls()), len(after.Skipped))
	}
}

func TestRedeliveryPendingOrderDeterministic(t *testing.T) {
	ctx := context.Background()
	db, ledger := openRedeliveryLedger(t, filepath.Join(t.TempDir(), "redelivery.db"))
	defer db.Close()
	ledger.Now = func() time.Time { return redeliveryBase }
	seedRedelivery(t, ledger, seedRedeliveryRequest("op-b", "dedupe-b", coordination.RedeliverySafeIdempotent, 5*time.Minute))
	seedRedelivery(t, ledger, seedRedeliveryRequest("op-a", "dedupe-a", coordination.RedeliverySafeIdempotent, 5*time.Minute))
	seedRedelivery(t, ledger, seedRedeliveryRequest("op-c", "dedupe-c", coordination.RedeliverySafeIdempotent, 5*time.Minute))

	first, err := ledger.PlanOnReconnect(ctx, redeliveryBase.Add(time.Minute))
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	second, err := ledger.PlanOnReconnect(ctx, redeliveryBase.Add(time.Minute))
	if err != nil {
		t.Fatalf("second plan: %v", err)
	}
	if got := strings.Join(redeliveryCallIDs(first), ","); got != "op-a,op-b,op-c" {
		t.Fatalf("order=%s", got)
	}
	if got := strings.Join(redeliveryCallIDs(second), ","); got != "op-a,op-b,op-c" {
		t.Fatalf("repeat order=%s", got)
	}
}

func TestRedeliveryOwnerIsolation(t *testing.T) {
	ctx := context.Background()
	db, ownerA := openRedeliveryLedgerFor(t, filepath.Join(t.TempDir(), "redelivery.db"), "owner-a")
	defer db.Close()
	ownerB, err := coordination.NewRedeliveryLedger(ctx, db, "owner-b")
	if err != nil {
		t.Fatal(err)
	}
	ownerA.Now = func() time.Time { return redeliveryBase }
	ownerB.Now = func() time.Time { return redeliveryBase }
	shared := seedRedeliveryRequest("op-a", "dedupe-shared", coordination.RedeliverySafeIdempotent, 5*time.Minute)
	seedRedelivery(t, ownerA, shared)
	other := shared
	other.OperationID = "op-b"
	seedRedelivery(t, ownerB, other)

	planA, err := ownerA.PlanOnReconnect(ctx, redeliveryBase.Add(time.Minute))
	if err != nil {
		t.Fatalf("plan a: %v", err)
	}
	planB, err := ownerB.PlanOnReconnect(ctx, redeliveryBase.Add(time.Minute))
	if err != nil {
		t.Fatalf("plan b: %v", err)
	}
	if got := strings.Join(redeliveryCallIDs(planA), ","); got != "op-a" {
		t.Fatalf("owner a calls=%s", got)
	}
	if got := strings.Join(redeliveryCallIDs(planB), ","); got != "op-b" {
		t.Fatalf("owner b calls=%s", got)
	}
	if _, err := ownerB.Record(ctx, "op-a"); !errors.Is(err, coordination.ErrRedeliveryNotFound) {
		t.Fatalf("owner b saw owner a entry: %v", err)
	}
}
