package business

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/continuity"
	"github.com/u-ai/backend/internal/devicemesh/coordination"
	kernelsqlite "github.com/u-ai/backend/internal/extension/kernel/persistence/sqlite"
)

type continuityReportPort struct {
	testDataPort
	roles []coordination.Role
}

func (p continuityReportPort) Roles(context.Context, coordination.ExecutionScope) ([]coordination.Role, error) {
	return p.roles, nil
}

func (p continuityReportPort) Snapshot(ctx context.Context, scope coordination.ExecutionScope, query coordination.DataQuery) (coordination.DataSnapshot, error) {
	snapshot, err := p.testDataPort.Snapshot(ctx, scope, query)
	if err != nil {
		return snapshot, err
	}
	for _, role := range p.roles {
		if role.ID == scope.RoleID {
			snapshot.Role = role
			break
		}
	}
	return snapshot, nil
}

func continuityReportHarness(t *testing.T) (*Engine, *sql.DB, *testModel) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "kernel.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := kernelsqlite.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO kernel_devices(device_id,space_id,trust_state,created_at,last_seen_at) VALUES('a','core','trusted','now','now')`); err != nil {
		t.Fatal(err)
	}
	service := coordination.NewService(db)
	model := &testModel{}
	roles := []coordination.Role{
		{ID: "original", Revision: 1, Profile: json.RawMessage(`{"characterId":"original","name":"原角色"}`)},
		{ID: "default", Revision: 1, IsDefault: true, Profile: json.RawMessage(`{"characterId":"default","name":"默认角色"}`)},
	}
	port := continuityReportPort{testDataPort: testDataPort{db: db, role: roles[0], attachmentBytes: map[string][]byte{}}, roles: roles}
	return NewEngine(service, port, model), db, model
}

func continuityReportDocument() OwnedContinuity {
	return OwnedContinuity{
		Scope: coordination.ExecutionScope{SpaceID: "core", InitiatorDeviceID: "a", TargetDeviceID: "a", CoreID: "core", ResourceOwnerID: "a", RoleOwnerID: "core", RoleID: "original"},
		Thread: continuity.Thread{ID: "continuity/report-1", CharacterID: "original", Title: "检查设备任务", Goal: "查看设备上的任务进展"},
		Lease:  &ContinuityLease{ID: "lease-1", RequestID: "continuity/lease-1"},
	}
}

func TestContinuityReportUsesTrustedDefaultRoleAndIsStable(t *testing.T) {
	engine, db, model := continuityReportHarness(t)
	model.generate = func(context.Context, Inference) (Generation, error) {
		return Generation{Text: "持续事项报告内容"}, nil
	}
	document := continuityReportDocument()
	wait := continuity.Wait{ID: "wait-1", Description: "定时到期"}

	first, err := engine.reportContinuityProgress(t.Context(), document, wait, "已完成第一步")
	if err != nil {
		t.Fatal(err)
	}
	if first.Scope.RoleID != "default" || !first.Saved || first.MessageID == "" {
		t.Fatalf("report sender=%+v", first)
	}
	second, err := engine.reportContinuityProgress(t.Context(), document, wait, "已完成第一步")
	if err != nil {
		t.Fatal(err)
	}
	if second.MessageID != first.MessageID || second.ConversationID != first.ConversationID || model.calls.Load() != 1 {
		t.Fatalf("report replay duplicated: %+v %+v calls=%d", first, second, model.calls.Load())
	}
	rows, err := coordination.NewOwnershipStore(db, "a").List(t.Context(), "message", "default", false)
	if err != nil || len(rows) != 1 {
		t.Fatalf("report messages: %+v %v", rows, err)
	}
	var message struct {
		CharacterID string `json:"characterId"`
		Content     string `json:"content"`
	}
	if err := json.Unmarshal(rows[0].Body, &message); err != nil || message.CharacterID != "default" || message.Content != "持续事项报告内容" {
		t.Fatalf("report message body: %s", rows[0].Body)
	}
	if document.Thread.CharacterID != "original" {
		t.Fatal("thread character ownership was rewritten")
	}
}

func TestContinuityReportSkipsEmptyResult(t *testing.T) {
	engine, db, model := continuityReportHarness(t)
	document := continuityReportDocument()
	wait := continuity.Wait{ID: "wait-1"}
	result, err := engine.reportContinuityProgress(t.Context(), document, wait, "   ")
	if err != nil || result.Saved || result.MessageID != "" {
		t.Fatalf("empty report produced output: %+v %v", result, err)
	}
	rows, listErr := coordination.NewOwnershipStore(db, "a").List(t.Context(), "message", "default", false)
	if listErr != nil || len(rows) != 0 || model.calls.Load() != 0 {
		t.Fatalf("empty report wrote data: rows=%d calls=%d", len(rows), model.calls.Load())
	}
}

func TestContinuityReportFailsWithoutTrustedDefaultRole(t *testing.T) {
	engine, _, model := continuityReportHarness(t)
	onlyOriginal, ok := engine.data.(continuityReportPort)
	if !ok {
		t.Fatalf("unexpected data port type %T", engine.data)
	}
	onlyOriginal.roles = onlyOriginal.roles[:1]
	engine.data = onlyOriginal
	model.generate = func(context.Context, Inference) (Generation, error) {
		return Generation{Text: "不应发送"}, nil
	}
	document := continuityReportDocument()
	_, err := engine.reportContinuityProgress(t.Context(), document, continuity.Wait{ID: "wait-1"}, "有进展")
	if err == nil {
		t.Fatal("missing default role was silently replaced")
	}
	if model.calls.Load() != 0 {
		t.Fatal("model ran without a trusted default role")
	}
}

func TestContinuityReportSkippedWhenThreadAlreadyUsesDefaultRole(t *testing.T) {
	engine, db, model := continuityReportHarness(t)
	document := continuityReportDocument()
	document.Thread.CharacterID = "default"
	document.Scope.RoleID = "default"
	wait := continuity.Wait{ID: "wait-1"}
	result, err := engine.reportContinuityProgress(t.Context(), document, wait, "有进展")
	if err != nil || result.Saved || result.MessageID != "" {
		t.Fatalf("default-role thread produced an extra report: %+v %v", result, err)
	}
	rows, listErr := coordination.NewOwnershipStore(db, "a").List(t.Context(), "message", "default", false)
	if listErr != nil || len(rows) != 0 || model.calls.Load() != 0 {
		t.Fatalf("extra report wrote data: rows=%d calls=%d", len(rows), model.calls.Load())
	}
}

func TestContinuityWorkerReportsThroughDefaultRole(t *testing.T) {
	engine, db, model := continuityReportHarness(t)
	request := Request{SpaceID: "core", DeviceID: "a", CoreID: "core", RoleID: "original", RequestID: "create"}
	created, _, err := engine.Continuity(t.Context(), request, ContinuityMutation{Action: "create", Title: "检查进展", Goal: "查看设备任务"})
	if err != nil || created.Thread.CharacterID != "original" {
		t.Fatalf("create=%+v err=%v", created, err)
	}
	due := time.Now().Add(-time.Minute)
	request.RequestID = "wait"
	if _, _, err := engine.Continuity(t.Context(), request, ContinuityMutation{ID: created.Thread.ID, ExpectedRevision: created.Thread.Revision, Action: "add_wait", Wait: &continuity.Wait{WaitType: "time", DueAt: &due, AutoResume: true, ResumeHint: "检查状态"}}); err != nil {
		t.Fatal(err)
	}
	model.generate = func(context.Context, Inference) (Generation, error) {
		return Generation{Text: "已推进事项"}, nil
	}
	if err := engine.TickContinuity(t.Context()); err != nil {
		t.Fatal(err)
	}
	var messages []coordination.Resource
	for _, storageRole := range []string{"original", "default"} {
		rows, listErr := coordination.NewOwnershipStore(db, "a").List(t.Context(), "message", storageRole, false)
		if listErr != nil {
			t.Fatal(listErr)
		}
		messages = append(messages, rows...)
	}
	senders := map[string]int{}
	for _, row := range messages {
		var message struct {
			CharacterID string `json:"characterId"`
		}
		if err := json.Unmarshal(row.Body, &message); err != nil {
			t.Fatal(err)
		}
		senders[message.CharacterID]++
	}
	if senders["default"] == 0 {
		t.Fatalf("default-role report missing: %v", senders)
	}
	request.RequestID = "read"
	finished, _, err := engine.Continuity(t.Context(), request, ContinuityMutation{ID: created.Thread.ID, Action: "read"})
	if err != nil || finished.Thread.CharacterID != "original" {
		t.Fatalf("finished=%+v err=%v", finished, err)
	}
}
