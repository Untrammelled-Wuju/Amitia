package execution

import (
	"context"
	"testing"
	"time"
)

func TestApprovalBrokerCrossRequestLifecycle(t *testing.T) {
	broker := NewApprovalBroker()
	ctx := context.Background()
	request, err := broker.Create(ctx, ApprovalRequest{
		SpaceID:          "space-1",
		ConversationID:   "conv-1",
		Action:           "evolution.promote",
		TargetKind:       "plugin",
		TargetID:         "notes.summarize",
		CandidateSummary: "candidate notes.summarize@1.0.0",
		ExpectedRevision: "2",
		Scope:            "space-1",
		RiskLevel:        "high",
		Payload:          map[string]any{"digest": "sha256:abc", "cycle": float64(7)},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if request.Status != ApprovalStatusPending || request.ID == "" || request.Consumed {
		t.Fatalf("created=%+v", request)
	}

	stored, err := broker.Get(request.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if stored.Action != "evolution.promote" || stored.Payload["digest"] != "sha256:abc" {
		t.Fatalf("business fields lost: %+v", stored)
	}

	actor := ApprovalActor{ID: "device-owner-1", PrincipalType: "local_ui", SessionID: "sess-1"}
	if err := broker.ResolveWithActor(request.ID, true, actor); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if err := broker.ResolveWithActor(request.ID, false, actor); err == nil {
		t.Fatal("second decision must be rejected")
	}
	if err := broker.ResolveWithActor(request.ID, false, ApprovalActor{ID: "other", PrincipalType: "device"}); err == nil {
		t.Fatal("conflicting second decision must be rejected")
	}

	consumed, err := broker.Consume(ctx, request.ID, actor)
	if err != nil {
		t.Fatalf("consume: %v", err)
	}
	if !consumed.Consumed {
		t.Fatalf("consumed flag not set: %+v", consumed)
	}
	if _, err := broker.Consume(ctx, request.ID, actor); err == nil {
		t.Fatal("duplicate consumption must be rejected")
	}
	if broker.HasPending(request.ID) {
		t.Fatal("resolved approval must not remain pending")
	}
}

func TestApprovalBrokerRejectsCandidateApproverAndExpiredRecords(t *testing.T) {
	broker := NewApprovalBroker()
	ctx := context.Background()

	pending, err := broker.Create(ctx, ApprovalRequest{SpaceID: "space-1", ConversationID: "conv-1"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	candidate := ApprovalActor{ID: "candidate-1", PrincipalType: "candidate", SessionID: "sess-1"}
	if err := broker.ResolveWithActor(pending.ID, true, candidate); err == nil {
		t.Fatal("candidate principal must not approve")
	}

	expired, err := broker.Create(ctx, ApprovalRequest{SpaceID: "space-1", ConversationID: "conv-1", ExpiresAt: time.Now().UTC().Add(-time.Minute).Format(time.RFC3339Nano)})
	if err != nil {
		t.Fatalf("create expired: %v", err)
	}
	if _, err := broker.Get(expired.ID); err == nil {
		t.Fatal("expired approval must not be readable as active")
	}
	if err := broker.ResolveWithActor(expired.ID, true, ApprovalActor{ID: "owner", PrincipalType: "device"}); err == nil {
		t.Fatal("expired approval must not be resolvable")
	}
	items := broker.List("space-1", "")
	for _, item := range items {
		if item.ID == expired.ID {
			t.Fatalf("expired approval listed as pending: %+v", item)
		}
	}
}

func TestApprovalBrokerListFiltersBySpace(t *testing.T) {
	broker := NewApprovalBroker()
	ctx := context.Background()
	if _, err := broker.Create(ctx, ApprovalRequest{SpaceID: "space-a", ConversationID: "conv-a"}); err != nil {
		t.Fatalf("create a: %v", err)
	}
	if _, err := broker.Create(ctx, ApprovalRequest{SpaceID: "space-b", ConversationID: "conv-b"}); err != nil {
		t.Fatalf("create b: %v", err)
	}
	if got := len(broker.List("space-a", "")); got != 1 {
		t.Fatalf("space-a approvals=%d want 1", got)
	}
	if got := len(broker.List("", "conv-b")); got != 1 {
		t.Fatalf("conv-b approvals=%d want 1", got)
	}
}
