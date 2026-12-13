package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/u-ai/backend/internal/agentplatform"
	"github.com/u-ai/backend/internal/character"
	"github.com/u-ai/backend/internal/devicemesh/coordination"
	"github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/host_registry"
	kernelsqlite "github.com/u-ai/backend/internal/extension/kernel/persistence/sqlite"
	"github.com/u-ai/backend/internal/migration"
	"gorm.io/gorm"
)

type w7bLoad struct {
	port          *meshLocalDataPort
	scope         coordination.ExecutionScope
	conversations []string
}

func seedW7BMetricDLoad(t testing.TB, conversations, messagesPerConversation int) *w7bLoad {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "business.db")+"?_txlock=immediate&_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(ON)"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	businessSQL, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = businessSQL.Close() })
	if err := migration.ApplyBaseline(db); err != nil {
		t.Fatal(err)
	}
	kernelDB, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "kernel.db")+"?_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)&_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	kernelDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = kernelDB.Close() })
	if err := kernelsqlite.Migrate(context.Background(), kernelDB); err != nil {
		t.Fatal(err)
	}
	p, err := newMeshLocalDataPort(&AppServices{DB: db, KernelContainer: &kernel.Container{DeviceRegistry: host_registry.NewRegistry(kernelDB)}}, t.TempDir(), "device-a")
	if err != nil {
		t.Fatal(err)
	}
	platform, err := agentplatform.NewService(db, agentplatform.ServiceConfig{})
	if err != nil {
		t.Fatal(err)
	}
	for _, role := range []character.Character{{ID: "one", Name: "one", SpaceID: p.spaceID, Status: "enabled", Revision: 3}} {
		if err := db.Create(&role).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := platform.SyncRoleAgent(db, agentplatform.RoleAgentSyncInput{SpaceID: role.SpaceID, CharacterID: role.ID, Name: role.Name, Status: role.Status}); err != nil {
			t.Fatal(err)
		}
	}
	scope := coordination.ExecutionScope{TargetDeviceID: "device-a", CoreID: "core", RoleOwnerID: "device-a", ResourceOwnerID: "device-a", RoleID: "one", RoleRevision: 3}
	base := time.Date(2026, 12, 13, 13, 0, 0, 0, time.UTC)
	ids := make([]string, 0, conversations)
	for c := 0; c < conversations; c++ {
		cid := fmt.Sprintf("w7b-conv-%04d", c)
		ids = append(ids, cid)
		stamp := base.Add(time.Duration(c*4) * time.Millisecond).Format(time.RFC3339Nano)
		conversationBody, err := json.Marshal(map[string]any{
			"id": cid, "conversationId": cid, "characterId": "one", "channel": "web",
			"title": fmt.Sprintf("会话 %d", c), "createdAt": stamp, "updatedAt": stamp,
			"lastReadTurnSequence": 0, "hasUnread": true, "isGenerating": false, "source": "owned",
			"lastMessagePreview": fmt.Sprintf("负载消息 %d", c*messagesPerConversation),
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := kernelDB.ExecContext(context.Background(), `INSERT INTO kernel_device_owned_resources(owner_id,kind,resource_id,role_id,revision,deleted,body,updated_at) VALUES(?,'conversation',?,?,1,0,?,?)`, p.ownerID, cid, "one", conversationBody, stamp); err != nil {
			t.Fatal(err)
		}
		for m := 0; m < messagesPerConversation; m++ {
			index := c*messagesPerConversation + m
			messageID := fmt.Sprintf("w7b-message-%05d", index)
			role := "user"
			content := fmt.Sprintf("负载消息 %d", index)
			if m%2 == 1 {
				role = "assistant"
				content = fmt.Sprintf("确定性回复：负载消息 %d", index)
			}
			messageStamp := base.Add(time.Duration(index*2) * time.Millisecond).Format(time.RFC3339Nano)
			messageBody, err := json.Marshal(map[string]any{
				"id": messageID, "conversationId": cid, "characterId": "one", "role": role,
				"content": content, "createdAt": messageStamp, "sequence": index, "type": "text",
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := kernelDB.ExecContext(context.Background(), `INSERT INTO kernel_device_owned_resources(owner_id,kind,resource_id,role_id,revision,deleted,body,updated_at) VALUES(?,'message',?,?,1,0,?,?)`, p.ownerID, messageID, "one", messageBody, messageStamp); err != nil {
				t.Fatal(err)
			}
		}
		for k := 0; k < 2; k++ {
			checkpointID := fmt.Sprintf("turn/w7b-turn-%05d-%d", c, k)
			checkpointStamp := base.Add(time.Duration(c*4+k) * time.Millisecond).Format(time.RFC3339Nano)
			checkpointBody, err := json.Marshal(map[string]any{
				"conversationId": cid, "status": "completed", "sequence": k, "requestId": checkpointID,
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := kernelDB.ExecContext(context.Background(), `INSERT INTO kernel_device_owned_resources(owner_id,kind,resource_id,role_id,revision,deleted,body,updated_at) VALUES(?,'checkpoint',?,?,1,0,?,?)`, p.ownerID, checkpointID, "one", checkpointBody, checkpointStamp); err != nil {
				t.Fatal(err)
			}
		}
	}
	return &w7bLoad{port: p, scope: scope, conversations: ids}
}

func BenchmarkW7BMetricDConversationList(b *testing.B) {
	load := seedW7BMetricDLoad(b, 500, 2)
	query := coordination.DataQuery{ListConversations: true, ResourceKind: "conversation", Limit: 128}
	b.ResetTimer()
	for index := 0; index < b.N; index++ {
		snapshot, err := load.port.Snapshot(context.Background(), load.scope, query)
		if err != nil {
			b.Fatal(err)
		}
		if len(snapshot.Resources) == 0 {
			b.Fatal("empty conversation list")
		}
	}
}

func BenchmarkW7BMetricDConversationDetail(b *testing.B) {
	load := seedW7BMetricDLoad(b, 500, 2)
	conversationID := load.conversations[len(load.conversations)-1]
	query := coordination.DataQuery{ConversationID: conversationID, Limit: 128}
	b.ResetTimer()
	for index := 0; index < b.N; index++ {
		snapshot, err := load.port.Snapshot(context.Background(), load.scope, query)
		if err != nil {
			b.Fatal(err)
		}
		if len(snapshot.Resources) == 0 {
			b.Fatal("empty conversation detail")
		}
	}
}

func BenchmarkW7BMetricDEnrichOwnedConversationActivity(b *testing.B) {
	load := seedW7BMetricDLoad(b, 500, 2)
	bodies := make([]json.RawMessage, 0, len(load.conversations))
	for _, id := range load.conversations {
		body, err := json.Marshal(map[string]any{"id": id, "conversationId": id})
		if err != nil {
			b.Fatal(err)
		}
		bodies = append(bodies, body)
	}
	b.ResetTimer()
	for index := 0; index < b.N; index++ {
		if _, err := load.port.enrichOwnedConversationActivity(context.Background(), bodies); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkW7BMetricDW6ShapeConversationList(b *testing.B) {
	load := seedW7BW6ShapeLoad(b)
	query := coordination.DataQuery{ListConversations: true, ResourceKind: "conversation", Limit: 128}
	b.ResetTimer()
	for index := 0; index < b.N; index++ {
		if _, err := load.port.Snapshot(context.Background(), load.scope, query); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkW7BMetricDW6ShapeConversationDetail(b *testing.B) {
	load := seedW7BW6ShapeLoad(b)
	query := coordination.DataQuery{ConversationID: load.conversationID, Limit: 128}
	b.ResetTimer()
	for index := 0; index < b.N; index++ {
		if _, err := load.port.Snapshot(context.Background(), load.scope, query); err != nil {
			b.Fatal(err)
		}
	}
}

type w7bW6Shape struct {
	port           *meshLocalDataPort
	scope          coordination.ExecutionScope
	conversationID string
}

func seedW7BW6ShapeLoad(t testing.TB) *w7bW6Shape {
	t.Helper()
	load := seedW7BMetricDLoad(t, 1, 2)
	kernelDB := load.port.services.KernelContainer.DeviceRegistry.Database()
	base := time.Date(2026, 12, 13, 13, 0, 0, 0, time.UTC)
	cid := load.conversations[0]
	for index := 2; index < 2080; index++ {
		messageID := fmt.Sprintf("w7b-w6-message-%05d", index)
		role := "user"
		content := fmt.Sprintf("负载消息 %d", index)
		if index%2 == 1 {
			role = "assistant"
			content = fmt.Sprintf("确定性回复：负载消息 %d", index)
		}
		stamp := base.Add(time.Duration(index) * time.Millisecond).Format(time.RFC3339Nano)
		body, err := json.Marshal(map[string]any{
			"id": messageID, "conversationId": cid, "characterId": "one", "role": role,
			"content": content, "createdAt": stamp, "sequence": index, "type": "text",
			"executionScope": map[string]any{"authorizationRealm": "core", "coreId": "core", "coordinated": true},
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := kernelDB.ExecContext(context.Background(), `INSERT INTO kernel_device_owned_resources(owner_id,kind,resource_id,role_id,revision,deleted,body,updated_at) VALUES(?,'message',?,?,1,0,?,?)`, load.port.ownerID, messageID, "one", body, stamp); err != nil {
			t.Fatal(err)
		}
	}
	for index := 2; index < 2122; index++ {
		checkpointID := fmt.Sprintf("turn/w7b-w6-turn-%05d", index)
		stamp := base.Add(time.Duration(index) * time.Millisecond).Format(time.RFC3339Nano)
		body, err := json.Marshal(map[string]any{
			"conversationId": cid, "status": "completed", "sequence": index, "requestId": checkpointID,
			"blocks": []any{}, "executionScope": map[string]any{"coreId": "core"},
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := kernelDB.ExecContext(context.Background(), `INSERT INTO kernel_device_owned_resources(owner_id,kind,resource_id,role_id,revision,deleted,body,updated_at) VALUES(?,'checkpoint',?,?,1,0,?,?)`, load.port.ownerID, checkpointID, "one", body, stamp); err != nil {
			t.Fatal(err)
		}
	}
	return &w7bW6Shape{port: load.port, scope: load.scope, conversationID: cid}
}

func TestW7BMetricDLoadShape(t *testing.T) {
	load := seedW7BMetricDLoad(t, 500, 2)
	kernelDB := load.port.services.KernelContainer.DeviceRegistry.Database()
	var conversations, messages, checkpoints int
	if err := kernelDB.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM kernel_device_owned_resources WHERE owner_id=? AND kind='conversation'`, load.port.ownerID).Scan(&conversations); err != nil {
		t.Fatal(err)
	}
	if err := kernelDB.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM kernel_device_owned_resources WHERE owner_id=? AND kind='message'`, load.port.ownerID).Scan(&messages); err != nil {
		t.Fatal(err)
	}
	if err := kernelDB.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM kernel_device_owned_resources WHERE owner_id=? AND kind='checkpoint'`, load.port.ownerID).Scan(&checkpoints); err != nil {
		t.Fatal(err)
	}
	if conversations != 500 || messages != 1000 || checkpoints != 1000 {
		t.Fatalf("负载形状不符 conversations=%d messages=%d checkpoints=%d", conversations, messages, checkpoints)
	}
}

func w7bConversationBodies(load *w7bLoad) []json.RawMessage {
	bodies := make([]json.RawMessage, 0, len(load.conversations))
	for _, id := range load.conversations {
		body, err := json.Marshal(map[string]any{"id": id, "conversationId": id, "lastReadTurnSequence": 0})
		if err != nil {
			panic(err)
		}
		bodies = append(bodies, body)
	}
	return bodies
}

func TestW7BMetricDActivityCachePreservesOutputAndSkipsDuplicateWork(t *testing.T) {
	load := seedW7BMetricDLoad(t, 300, 2)
	bodies := w7bConversationBodies(load)[:128]
	baseline, err := load.port.enrichOwnedConversationActivity(context.Background(), bodies)
	if err != nil {
		t.Fatal(err)
	}
	ctx := coordination.WithRequestCache(context.Background())
	filled, err := load.port.enrichOwnedConversationActivity(ctx, bodies)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(baseline, filled) {
		t.Fatal("请求级活动缓存改变了会话活动装配结果")
	}
	started := time.Now()
	cached, err := load.port.enrichOwnedConversationActivity(ctx, bodies)
	if err != nil {
		t.Fatal(err)
	}
	elapsed := time.Since(started)
	if !reflect.DeepEqual(baseline, cached) {
		t.Fatal("会话活动缓存二次读取结果不一致")
	}
	started = time.Now()
	if _, err := load.port.enrichOwnedConversationActivity(context.Background(), bodies); err != nil {
		t.Fatal(err)
	}
	uncached := time.Since(started)
	if elapsed > uncached/3 {
		t.Fatalf("同请求二次装配未命中缓存：cached=%v uncached=%v", elapsed, uncached)
	}
}

func TestW7BMetricDActivityCacheSupportsIncrementalIds(t *testing.T) {
	load := seedW7BMetricDLoad(t, 300, 2)
	bodies := w7bConversationBodies(load)
	ctx := coordination.WithRequestCache(context.Background())
	subset, err := load.port.enrichOwnedConversationActivity(ctx, bodies[:64])
	if err != nil {
		t.Fatal(err)
	}
	full, err := load.port.enrichOwnedConversationActivity(ctx, bodies[:128])
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(subset, full[:64]) {
		t.Fatal("增量会话活动装配与全量结果不一致")
	}
}
