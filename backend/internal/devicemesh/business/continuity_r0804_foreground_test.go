package business

import (
	"context"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/continuity"
)

// 前台聊天/实时语音占用期间，后台持续事项必须让行：本次 tick 不执行，位置被
// 顺延；前台释放后（此处把 next_check_at 拨回当前）继续执行。
func TestContinuityWorkerDefersWhileForegroundBusy(t *testing.T) {
	engine, db, _, model := engineHarness(t)
	ctx := context.Background()
	request := Request{SpaceID: "core", DeviceID: "a", CoreID: "core", RequestID: "create"}
	document, _, err := engine.Continuity(ctx, request, ContinuityMutation{Action: "create", Title: "后台事项"})
	if err != nil {
		t.Fatal(err)
	}
	due := time.Now().Add(-time.Second)
	request.RequestID = "wait"
	if _, _, err := engine.Continuity(ctx, request, ContinuityMutation{ID: document.Thread.ID, ExpectedRevision: 1, Action: "add_wait", Wait: &continuity.Wait{WaitType: "time", DueAt: &due, AutoResume: true}}); err != nil {
		t.Fatal(err)
	}

	const activeKey = "core\x00a\x00r08-foreground"
	engine.mu.Lock()
	engine.active[activeKey] = func(error) {}
	engine.mu.Unlock()

	if err := engine.TickContinuity(ctx); err != nil {
		t.Fatal(err)
	}
	if got := model.calls.Load(); got != 0 {
		t.Fatalf("continuity executed during foreground: calls=%d", got)
	}
	var nextCheck int64
	if err := db.QueryRowContext(ctx, `SELECT next_check_at FROM kernel_device_continuity_locations WHERE resource_id=?`, document.Thread.ID).Scan(&nextCheck); err != nil {
		t.Fatal(err)
	}
	if nextCheck <= time.Now().Unix() {
		t.Fatalf("deferral did not push next_check_at forward: %d", nextCheck)
	}

	engine.mu.Lock()
	delete(engine.active, activeKey)
	engine.mu.Unlock()
	if _, err := db.ExecContext(ctx, `UPDATE kernel_device_continuity_locations SET next_check_at=? WHERE resource_id=?`, time.Now().Add(-time.Second).Unix(), document.Thread.ID); err != nil {
		t.Fatal(err)
	}
	if err := engine.TickContinuity(ctx); err != nil {
		t.Fatal(err)
	}
	if got := model.calls.Load(); got == 0 {
		t.Fatal("deferred continuity never executed after foreground release")
	}
}
