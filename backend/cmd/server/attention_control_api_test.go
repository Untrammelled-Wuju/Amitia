package main

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "github.com/glebarez/sqlite"
	"github.com/u-ai/backend/internal/attention"
	"github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/execution"
	"github.com/u-ai/backend/internal/extension/kernel/observability"
	ksqlite "github.com/u-ai/backend/internal/extension/kernel/persistence/sqlite"
	"github.com/u-ai/backend/internal/extension/kernel/workflow"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestCollectAttentionItemsIncludesFailedAutomations(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "workflow.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := ksqlite.Migrate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	repo := ksqlite.NewWorkflowExecutionRepository(db)
	now := time.Now().UTC()
	run := workflow.WorkflowRun{
		ExecutionID: "workflow-run-failed",
		WorkflowID:  "workflow-one",
		Status:      workflow.RunStatusRunning,
		Context: workflow.ExecutionContext{
			SpaceID: "space-a", ConversationID: "conversation-a", CharacterID: "role-a",
			InvocationID: "invocation-a", DeviceID: "device-a",
		},
		StartedAt: now,
		UpdatedAt: now,
	}
	if _, created, err := repo.Start(context.Background(), run); err != nil || !created {
		t.Fatalf("start: created=%v err=%v", created, err)
	}
	run.Status = workflow.RunStatusFailed
	run.Error = "step exploded"
	run.FinishedAt = &now
	run.UpdatedAt = now
	if err := repo.Finish(context.Background(), run); err != nil {
		t.Fatal(err)
	}
	services := &AppServices{KernelContainer: &kernel.Container{WorkflowExecRepo: repo}}
	items, err := collectAttentionItems(context.Background(), services, "space-a", "device-a")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("items=%+v", items)
	}
	item := items[0]
	if item.Kind != "automation_failed" || !item.RequiresAction || item.WorkflowRunID != run.ExecutionID || item.WorkflowID != run.WorkflowID || item.ConversationID != "meshconv1:device-a:conversation-a" || !strings.Contains(item.Route, "runId=workflow-run-failed") {
		t.Fatalf("unexpected automation item: %+v", item)
	}
}

func TestCollectAttentionItemsIncludesCanonicalAgentApprovalReference(t *testing.T) {
	broker := execution.NewApprovalBroker()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = broker.Await(t.Context(), execution.ApprovalRequest{
			SpaceID:         "space-a",
			ResourceOwnerID: "device-owner",
			CharacterID:     "char-1",
			ConversationID:  "2484b16d-7452-5796-adc0-a7c76fb820dd",
			TurnID:          "turn-1",
			RequestID:       "req-1",
			ToolName:        "uiagent.appearance",
			RiskLevel:       "medium",
		}, time.Minute)
	}()
	var pending []execution.ApprovalRequest
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		pending = broker.List("space-a", "")
		if len(pending) == 1 {
			break
		}
	}
	if len(pending) != 1 {
		t.Fatalf("expected 1 pending approval, got %d", len(pending))
	}
	services := &AppServices{KernelContainer: &kernel.Container{ApprovalBroker: broker}}
	items, err := collectAttentionItems(context.Background(), services, "space-a", "device-other")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("items=%+v", items)
	}
	item := items[0]
	wantConv := "meshconv1:device-owner:2484b16d-7452-5796-adc0-a7c76fb820dd"
	if item.ConversationID != wantConv || item.RoleID != "char-1" || !strings.Contains(item.Route, "conversationId=meshconv1%3Adevice-owner%3A2484b16d-7452-5796-adc0-a7c76fb820dd") || !strings.Contains(item.Route, "characterId=char-1") {
		t.Fatalf("unexpected agent approval item: %+v", item)
	}
	if err := broker.Resolve(pending[0].ID, true); err != nil {
		t.Fatal(err)
	}
	<-done
}

func attentionNotificationTestService(t *testing.T, shadow bool) (*attention.Service, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "attention.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&attention.BudgetPolicy{}, &attention.Event{}); err != nil {
		t.Fatal(err)
	}
	service := attention.NewService(db)
	policy := attention.DefaultPolicy("space")
	policy.ShadowMode = shadow
	policy.MaxUnchangedNotifications = 1
	if _, err := service.PutPolicy(context.Background(), policy); err != nil {
		t.Fatal(err)
	}
	return service, db
}

func TestAttentionNotificationRecordsUnchangedInShadowMode(t *testing.T) {
	service, db := attentionNotificationTestService(t, true)
	services := &AppServices{Attention: service}
	item := attention.Item{
		ID: "agent-approval:one", Kind: "agent_approval", Decision: "pending", RequiresAction: true,
		Title: "工具执行需要批准", SpaceID: "space", ConversationID: "conversation", ApprovalID: "one",
	}
	now := time.Now().UTC()
	allowed, err := attentionNotificationAllowed(context.Background(), services, item, now)
	if err != nil || !allowed {
		t.Fatalf("initial allowed=%v err=%v", allowed, err)
	}
	allowed, err = attentionNotificationAllowed(context.Background(), services, item, now.Add(time.Second))
	if err != nil || !allowed {
		t.Fatalf("unchanged shadow allowed=%v err=%v", allowed, err)
	}
	var event attention.Event
	if err := db.Where("space_id = ? AND event_kind = ?", "space", "unchanged").First(&event).Error; err != nil {
		t.Fatal(err)
	}
	if event.SourceID != item.ID || event.IdempotencyKey == "" {
		t.Fatalf("unexpected unchanged event: %+v", event)
	}
}

func TestAttentionNotificationSuppressesRepeatedUnchangedOutsideShadowMode(t *testing.T) {
	service, _ := attentionNotificationTestService(t, false)
	services := &AppServices{Attention: service}
	item := attention.Item{
		ID: "task-approval:one", Kind: "task_approval", Decision: "pending", RequiresAction: true,
		Title: "设备任务需要批准", SpaceID: "space", ConversationID: "conversation", ApprovalID: "one",
	}
	now := time.Now().UTC()
	for index := 0; index < 2; index++ {
		allowed, err := attentionNotificationAllowed(context.Background(), services, item, now.Add(time.Duration(index)*time.Second))
		if err != nil || !allowed {
			t.Fatalf("call=%d allowed=%v err=%v", index, allowed, err)
		}
	}
	allowed, err := attentionNotificationAllowed(context.Background(), services, item, now.Add(2*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if allowed {
		t.Fatal("repeated unchanged notification should be suppressed")
	}
}

func TestCollectAttentionTimelineProjectsHumanApprover(t *testing.T) {
	store := observability.NewMemoryStore()
	if err := store.SaveAuditEvent(context.Background(), observability.AuditEvent{
		AuditID: "audit-approval-one", ActorType: observability.ActorUser, ActorID: "device-a",
		SubjectType: observability.SubjectTool, SubjectID: "terminal.write", Action: "approval.decide",
		Decision: "approved", Result: "resolved", ApprovalID: "approval-one", CreatedAt: time.Now().UTC(),
		Metadata: map[string]any{"requestId": "request-one", "principalType": "local_ui", "authMethod": "desktop_session", "sessionId": "session-a"},
	}); err != nil {
		t.Fatal(err)
	}
	services := &AppServices{KernelContainer: &kernel.Container{ObservabilityStore: store}}
	events, err := collectAttentionTimeline(context.Background(), services, "space", "", "", "", "approval-one", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if event.Type == "approval.decision" {
			if event.Details["authorizedBy"] != "device-a" || event.Details["authorizedByType"] != "user" || event.Details["authMethod"] != "desktop_session" {
				t.Fatalf("unexpected approval decision timeline: %+v", event)
			}
			return
		}
	}
	t.Fatalf("approval decision missing from timeline: %+v", events)
}
