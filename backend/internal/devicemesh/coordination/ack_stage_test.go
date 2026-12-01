package coordination_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"github.com/u-ai/backend/internal/devicemesh/coordination"
	_ "github.com/u-ai/backend/internal/extension/kernel/persistence/sqlite"
)

func openAckJournal(t *testing.T, path string) (*sql.DB, *coordination.AckStageJournal) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	journal, err := coordination.NewAckStageJournal(t.Context(), db, "owner-1")
	if err != nil {
		t.Fatal(err)
	}
	return db, journal
}

func seedAckOperation(t *testing.T, journal *coordination.AckStageJournal, operationID string) coordination.AckRecord {
	t.Helper()
	record, err := journal.Accept(t.Context(), coordination.AckRequest{
		OperationID:    operationID,
		SpaceID:        "space-1",
		TargetDeviceID: "device-b",
		Revision:       7,
	})
	if err != nil {
		t.Fatalf("accept %s: %v", operationID, err)
	}
	return record
}

func TestAckStageAcceptIsIdempotent(t *testing.T) {
	ctx := context.Background()
	db, journal := openAckJournal(t, filepath.Join(t.TempDir(), "ack.db"))
	defer db.Close()

	record := seedAckOperation(t, journal, "op-1")
	if record.Stage != coordination.AckAccepted {
		t.Fatalf("stage=%s", record.Stage)
	}
	if record.UIVisible || record.UIState() != "pending_transport" {
		t.Fatalf("accepted must not be visible: visible=%v state=%s", record.UIVisible, record.UIState())
	}
	again, err := journal.Accept(ctx, coordination.AckRequest{OperationID: "op-1", SpaceID: "space-1", TargetDeviceID: "device-b", Revision: 7})
	if err != nil {
		t.Fatalf("duplicate accept: %v", err)
	}
	if len(again.History) != len(record.History) {
		t.Fatalf("duplicate accept appended history: %d -> %d", len(record.History), len(again.History))
	}
}

func TestAckStageAcceptConflictAware(t *testing.T) {
	ctx := context.Background()
	db, journal := openAckJournal(t, filepath.Join(t.TempDir(), "ack.db"))
	defer db.Close()
	seedAckOperation(t, journal, "op-1b")

	_, err := journal.Accept(ctx, coordination.AckRequest{OperationID: "op-1b", SpaceID: "space-1", TargetDeviceID: "device-c", Revision: 7})
	if !errors.Is(err, coordination.ErrAckConflict) {
		t.Fatalf("conflicting accept: %v", err)
	}
	_, err = journal.Accept(ctx, coordination.AckRequest{OperationID: "op-1b", SpaceID: "space-1", TargetDeviceID: "device-b", Revision: 8})
	if !errors.Is(err, coordination.ErrAckConflict) {
		t.Fatalf("conflicting revision accept: %v", err)
	}
}

func TestAckStageTransportAckIsNotExecution(t *testing.T) {
	ctx := context.Background()
	db, journal := openAckJournal(t, filepath.Join(t.TempDir(), "ack.db"))
	defer db.Close()
	seedAckOperation(t, journal, "op-2")

	record, err := journal.AcknowledgeTransport(ctx, "op-2", "sse", "cmd-2")
	if err != nil {
		t.Fatalf("transport ack: %v", err)
	}
	if record.Stage != coordination.AckDispatched {
		t.Fatalf("stage=%s", record.Stage)
	}
	if record.UIVisible {
		t.Fatal("transport ack must never claim ui visibility")
	}
	if record.UIState() != "pending_target" {
		t.Fatalf("ui state=%s", record.UIState())
	}
	if record.ConfirmedStage != coordination.AckDispatched {
		t.Fatalf("confirmed=%s", record.ConfirmedStage)
	}
}

func TestAckStageTransportAckIsIdempotent(t *testing.T) {
	ctx := context.Background()
	db, journal := openAckJournal(t, filepath.Join(t.TempDir(), "ack.db"))
	defer db.Close()
	seedAckOperation(t, journal, "op-3")

	first, err := journal.AcknowledgeTransport(ctx, "op-3", "sse", "cmd-3")
	if err != nil {
		t.Fatal(err)
	}
	second, err := journal.AcknowledgeTransport(ctx, "op-3", "sse", "cmd-3")
	if err != nil {
		t.Fatalf("duplicate transport ack: %v", err)
	}
	if len(second.History) != len(first.History) {
		t.Fatalf("duplicate transport ack appended history: %d -> %d", len(first.History), len(second.History))
	}
	_, err = journal.AcknowledgeTransport(ctx, "op-3", "sse", "cmd-other")
	if !errors.Is(err, coordination.ErrAckConflict) {
		t.Fatalf("conflicting transport ack: %v", err)
	}
}

func TestAckStageTransportCannotVerify(t *testing.T) {
	ctx := context.Background()
	db, journal := openAckJournal(t, filepath.Join(t.TempDir(), "ack.db"))
	defer db.Close()
	seedAckOperation(t, journal, "op-4")
	if _, err := journal.AcknowledgeTransport(ctx, "op-4", "sse", "cmd-4"); err != nil {
		t.Fatal(err)
	}

	_, err := journal.MarkVerified(ctx, "op-4", coordination.AckVisibility{Surface: "phone/chat", RenderDigest: "r-4", Visible: true})
	if !errors.Is(err, coordination.ErrAckStageSkipped) {
		t.Fatalf("verified after transport ack: %v", err)
	}
	record, err := journal.Record(ctx, "op-4")
	if err != nil {
		t.Fatal(err)
	}
	if record.Stage != coordination.AckDispatched || record.UIVisible {
		t.Fatalf("stage=%s visible=%v", record.Stage, record.UIVisible)
	}
}

func TestAckStageExecutedRequiresTransport(t *testing.T) {
	ctx := context.Background()
	db, journal := openAckJournal(t, filepath.Join(t.TempDir(), "ack.db"))
	defer db.Close()
	seedAckOperation(t, journal, "op-5")

	_, err := journal.MarkExecuted(ctx, "op-5", coordination.AckExecutionReceipt{DeviceID: "device-b", ReceiptID: "rcpt-5", Digest: "d-5"})
	if !errors.Is(err, coordination.ErrAckStageSkipped) {
		t.Fatalf("executed without transport: %v", err)
	}
}

func TestAckStageExecutedRequiresCompleteReceipt(t *testing.T) {
	ctx := context.Background()
	db, journal := openAckJournal(t, filepath.Join(t.TempDir(), "ack.db"))
	defer db.Close()
	seedAckOperation(t, journal, "op-6")
	if _, err := journal.AcknowledgeTransport(ctx, "op-6", "sse", "cmd-6"); err != nil {
		t.Fatal(err)
	}

	_, err := journal.MarkExecuted(ctx, "op-6", coordination.AckExecutionReceipt{DeviceID: "device-b", ReceiptID: "rcpt-6"})
	if !errors.Is(err, coordination.ErrAckEvidence) {
		t.Fatalf("missing digest: %v", err)
	}
	_, err = journal.MarkExecuted(ctx, "op-6", coordination.AckExecutionReceipt{DeviceID: "device-x", ReceiptID: "rcpt-6", Digest: "d-6"})
	if !errors.Is(err, coordination.ErrAckConflict) {
		t.Fatalf("foreign device receipt: %v", err)
	}
}

func TestAckStageExecutedIsNotVisible(t *testing.T) {
	ctx := context.Background()
	db, journal := openAckJournal(t, filepath.Join(t.TempDir(), "ack.db"))
	defer db.Close()
	seedAckOperation(t, journal, "op-7")
	if _, err := journal.AcknowledgeTransport(ctx, "op-7", "sse", "cmd-7"); err != nil {
		t.Fatal(err)
	}
	record, err := journal.MarkExecuted(ctx, "op-7", coordination.AckExecutionReceipt{DeviceID: "device-b", ReceiptID: "rcpt-7", Digest: "d-7"})
	if err != nil {
		t.Fatalf("executed: %v", err)
	}
	if record.Stage != coordination.AckExecuted || record.UIVisible {
		t.Fatalf("stage=%s visible=%v", record.Stage, record.UIVisible)
	}
	if record.UIState() != "pending_render" {
		t.Fatalf("ui state=%s", record.UIState())
	}
}

func TestAckStageVerifiedRequiresVisibilityProof(t *testing.T) {
	ctx := context.Background()
	db, journal := openAckJournal(t, filepath.Join(t.TempDir(), "ack.db"))
	defer db.Close()
	seedAckOperation(t, journal, "op-8")
	if _, err := journal.AcknowledgeTransport(ctx, "op-8", "sse", "cmd-8"); err != nil {
		t.Fatal(err)
	}
	if _, err := journal.MarkExecuted(ctx, "op-8", coordination.AckExecutionReceipt{DeviceID: "device-b", ReceiptID: "rcpt-8", Digest: "d-8"}); err != nil {
		t.Fatal(err)
	}

	_, err := journal.MarkVerified(ctx, "op-8", coordination.AckVisibility{Surface: "phone/chat", RenderDigest: "r-8", Visible: false})
	if !errors.Is(err, coordination.ErrAckNotVisible) {
		t.Fatalf("invisible verification: %v", err)
	}
	_, err = journal.MarkVerified(ctx, "op-8", coordination.AckVisibility{Visible: true})
	if !errors.Is(err, coordination.ErrAckEvidence) {
		t.Fatalf("missing surface: %v", err)
	}
	record, err := journal.Record(ctx, "op-8")
	if err != nil {
		t.Fatal(err)
	}
	if record.Stage != coordination.AckExecuted || record.UIVisible {
		t.Fatalf("failed verification changed record: stage=%s visible=%v", record.Stage, record.UIVisible)
	}
}

func TestAckStageVerifiedIsTerminal(t *testing.T) {
	ctx := context.Background()
	db, journal := openAckJournal(t, filepath.Join(t.TempDir(), "ack.db"))
	defer db.Close()
	seedAckOperation(t, journal, "op-9")
	if _, err := journal.AcknowledgeTransport(ctx, "op-9", "sse", "cmd-9"); err != nil {
		t.Fatal(err)
	}
	if _, err := journal.MarkExecuted(ctx, "op-9", coordination.AckExecutionReceipt{DeviceID: "device-b", ReceiptID: "rcpt-9", Digest: "d-9"}); err != nil {
		t.Fatal(err)
	}
	record, err := journal.MarkVerified(ctx, "op-9", coordination.AckVisibility{Surface: "phone/chat", RenderDigest: "r-9", Visible: true})
	if err != nil {
		t.Fatalf("verified: %v", err)
	}
	if !record.UIVisible || record.UIState() != "visible" {
		t.Fatalf("verified record not visible: %v %s", record.UIVisible, record.UIState())
	}
	if _, err := journal.MarkExecuted(ctx, "op-9", coordination.AckExecutionReceipt{DeviceID: "device-b", ReceiptID: "rcpt-9", Digest: "d-9"}); !errors.Is(err, coordination.ErrAckStageBackward) {
		t.Fatalf("backward after verified: %v", err)
	}
	if _, err := journal.AcknowledgeTransport(ctx, "op-9", "sse", "cmd-9"); !errors.Is(err, coordination.ErrAckSealed) {
		t.Fatalf("transport after verified: %v", err)
	}
	if _, err := journal.MarkUnknown(ctx, "op-9", "late timeout"); !errors.Is(err, coordination.ErrAckStageBackward) {
		t.Fatalf("unknown after verified: %v", err)
	}
}

func TestAckStageRejectsSkippedStage(t *testing.T) {
	ctx := context.Background()
	db, journal := openAckJournal(t, filepath.Join(t.TempDir(), "ack.db"))
	defer db.Close()
	seedAckOperation(t, journal, "op-10")

	_, err := journal.MarkVerified(ctx, "op-10", coordination.AckVisibility{Surface: "phone/chat", RenderDigest: "r-10", Visible: true})
	if !errors.Is(err, coordination.ErrAckStageSkipped) {
		t.Fatalf("verified from accepted: %v", err)
	}
	record, err := journal.Record(ctx, "op-10")
	if err != nil {
		t.Fatal(err)
	}
	if record.Stage != coordination.AckAccepted || len(record.History) != 1 {
		t.Fatalf("rejected jump mutated record: stage=%s history=%d", record.Stage, len(record.History))
	}
}

func TestAckStageDuplicateExecutionIsIdempotent(t *testing.T) {
	ctx := context.Background()
	db, journal := openAckJournal(t, filepath.Join(t.TempDir(), "ack.db"))
	defer db.Close()
	seedAckOperation(t, journal, "op-11")
	if _, err := journal.AcknowledgeTransport(ctx, "op-11", "sse", "cmd-11"); err != nil {
		t.Fatal(err)
	}
	first, err := journal.MarkExecuted(ctx, "op-11", coordination.AckExecutionReceipt{DeviceID: "device-b", ReceiptID: "rcpt-11", Digest: "d-11"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := journal.MarkExecuted(ctx, "op-11", coordination.AckExecutionReceipt{DeviceID: "device-b", ReceiptID: "rcpt-11", Digest: "d-11"})
	if err != nil {
		t.Fatalf("duplicate execution: %v", err)
	}
	if len(second.History) != len(first.History) {
		t.Fatalf("duplicate execution appended history: %d -> %d", len(first.History), len(second.History))
	}
	_, err = journal.MarkExecuted(ctx, "op-11", coordination.AckExecutionReceipt{DeviceID: "device-b", ReceiptID: "rcpt-11", Digest: "d-other"})
	if !errors.Is(err, coordination.ErrAckConflict) {
		t.Fatalf("conflicting execution: %v", err)
	}
}

func TestAckStageUnknownIsSticky(t *testing.T) {
	ctx := context.Background()
	db, journal := openAckJournal(t, filepath.Join(t.TempDir(), "ack.db"))
	defer db.Close()
	seedAckOperation(t, journal, "op-12")
	if _, err := journal.AcknowledgeTransport(ctx, "op-12", "sse", "cmd-12"); err != nil {
		t.Fatal(err)
	}

	record, err := journal.MarkUnknown(ctx, "op-12", "transport lost after dispatch")
	if err != nil {
		t.Fatalf("unknown: %v", err)
	}
	if record.Stage != coordination.AckUnknown || record.AutoAdvance {
		t.Fatalf("stage=%s autoAdvance=%v", record.Stage, record.AutoAdvance)
	}
	if record.ConfirmedStage != coordination.AckDispatched {
		t.Fatalf("confirmed=%s", record.ConfirmedStage)
	}
	if record.UIVisible || record.UIState() != "unknown" {
		t.Fatalf("unknown reported visible: %v %s", record.UIVisible, record.UIState())
	}
	if _, err := journal.MarkExecuted(ctx, "op-12", coordination.AckExecutionReceipt{DeviceID: "device-b", ReceiptID: "rcpt-12", Digest: "d-12"}); !errors.Is(err, coordination.ErrAckSealed) {
		t.Fatalf("executed after unknown: %v", err)
	}
	if _, err := journal.AcknowledgeTransport(ctx, "op-12", "sse", "cmd-12"); !errors.Is(err, coordination.ErrAckSealed) {
		t.Fatalf("transport after unknown: %v", err)
	}
}

func TestAckStageUnknownReasonConflict(t *testing.T) {
	ctx := context.Background()
	db, journal := openAckJournal(t, filepath.Join(t.TempDir(), "ack.db"))
	defer db.Close()
	seedAckOperation(t, journal, "op-13")
	if _, err := journal.MarkUnknown(ctx, "op-13", "device crashed"); err != nil {
		t.Fatal(err)
	}
	again, err := journal.MarkUnknown(ctx, "op-13", "device crashed")
	if err != nil {
		t.Fatalf("idempotent unknown: %v", err)
	}
	if again.Stage != coordination.AckUnknown {
		t.Fatalf("stage=%s", again.Stage)
	}
	if _, err := journal.MarkUnknown(ctx, "op-13", "another reason"); !errors.Is(err, coordination.ErrAckConflict) {
		t.Fatalf("conflicting unknown reason: %v", err)
	}
}

func TestAckStageRejectsInvalidInput(t *testing.T) {
	ctx := context.Background()
	db, journal := openAckJournal(t, filepath.Join(t.TempDir(), "ack.db"))
	defer db.Close()

	if _, err := journal.Accept(ctx, coordination.AckRequest{SpaceID: "space-1", TargetDeviceID: "device-b", Revision: 1}); !errors.Is(err, coordination.ErrAckInvalid) {
		t.Fatalf("missing operation: %v", err)
	}
	if _, err := journal.Accept(ctx, coordination.AckRequest{OperationID: "op-x", SpaceID: "space-1", TargetDeviceID: "device-b", Revision: 0}); !errors.Is(err, coordination.ErrAckInvalid) {
		t.Fatalf("bad revision: %v", err)
	}
	seedAckOperation(t, journal, "op-14")
	if _, err := journal.AcknowledgeTransport(ctx, "op-14", "", ""); !errors.Is(err, coordination.ErrAckEvidence) {
		t.Fatalf("empty transport: %v", err)
	}
	if _, err := journal.MarkUnknown(ctx, "op-14", " "); !errors.Is(err, coordination.ErrAckEvidence) {
		t.Fatalf("empty unknown reason: %v", err)
	}
	if _, err := journal.Record(ctx, "op-missing"); !errors.Is(err, coordination.ErrAckNotFound) {
		t.Fatalf("missing record: %v", err)
	}
	if _, err := coordination.NewAckStageJournal(ctx, nil, "owner-1"); !errors.Is(err, coordination.ErrAckInvalid) {
		t.Fatalf("nil db: %v", err)
	}
	if _, err := coordination.NewAckStageJournal(ctx, db, ""); !errors.Is(err, coordination.ErrAckInvalid) {
		t.Fatalf("empty owner: %v", err)
	}
}

func TestAckStageSurvivesRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "ack.db")
	db, journal := openAckJournal(t, path)
	seedAckOperation(t, journal, "op-15")
	if _, err := journal.AcknowledgeTransport(ctx, "op-15", "sse", "cmd-15"); err != nil {
		t.Fatal(err)
	}
	if _, err := journal.MarkExecuted(ctx, "op-15", coordination.AckExecutionReceipt{DeviceID: "device-b", ReceiptID: "rcpt-15", Digest: "d-15"}); err != nil {
		t.Fatal(err)
	}
	before, err := journal.MarkVerified(ctx, "op-15", coordination.AckVisibility{Surface: "phone/chat", RenderDigest: "r-15", Visible: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, restored := openAckJournal(t, path)
	defer reopened.Close()
	after, err := restored.Record(ctx, "op-15")
	if err != nil {
		t.Fatalf("restore record: %v", err)
	}
	if after.Stage != coordination.AckVerified || !after.UIVisible {
		t.Fatalf("restored stage=%s visible=%v", after.Stage, after.UIVisible)
	}
	if len(after.History) != len(before.History) {
		t.Fatalf("restored history=%d want %d", len(after.History), len(before.History))
	}
	if after.ReceiptID != "rcpt-15" || after.RenderDigest != "r-15" {
		t.Fatalf("restored evidence lost: receipt=%s render=%s", after.ReceiptID, after.RenderDigest)
	}
	if _, err := restored.Record(ctx, "op-absent"); !errors.Is(err, coordination.ErrAckNotFound) {
		t.Fatalf("restored journal invented state: %v", err)
	}
}
