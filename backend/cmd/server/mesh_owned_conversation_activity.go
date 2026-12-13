package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/u-ai/backend/internal/devicemesh/coordination"
)

type ownedConversationActivity struct {
	sequences   []int64
	preview     string
	previewTime time.Time
	source      string
}

type ownedActivityCache struct {
	mu         sync.Mutex
	queried    map[string]bool
	activities map[string]*ownedConversationActivity
}

const ownedActivityCacheKey = "owned-conversation-activity"

func ownedActivityCacheFrom(ctx context.Context) *ownedActivityCache {
	value, _ := coordination.RequestCacheGet(ctx, ownedActivityCacheKey)
	cache, _ := value.(*ownedActivityCache)
	return cache
}

func storeOwnedActivityCache(ctx context.Context, cache *ownedActivityCache) {
	coordination.RequestCacheSet(ctx, ownedActivityCacheKey, cache)
}

// loadOwnedConversationActivities 读取设备归属会话的最近活动。同一请求内多次调用
// （会话列表快照与历史会话分页会各装配一次）共享同一份索引，只对新增会话补查。
func loadOwnedConversationActivities(ctx context.Context, db *sql.DB, owner string, ids []string) (map[string]*ownedConversationActivity, error) {
	cache := ownedActivityCacheFrom(ctx)
	if cache == nil {
		activities, err := queryOwnedConversationActivities(ctx, db, owner, ids)
		if err != nil {
			return nil, err
		}
		cache = &ownedActivityCache{queried: make(map[string]bool, len(ids)), activities: activities}
		for _, id := range ids {
			cache.queried[id] = true
		}
		storeOwnedActivityCache(ctx, cache)
		return activities, nil
	}
	cache.mu.Lock()
	defer cache.mu.Unlock()
	missing := make([]string, 0, len(ids))
	for _, id := range ids {
		if id == "" || cache.queried[id] {
			continue
		}
		cache.queried[id] = true
		missing = append(missing, id)
	}
	if len(missing) > 0 {
		activities, err := queryOwnedConversationActivities(ctx, db, owner, missing)
		if err != nil {
			return nil, err
		}
		for id, activity := range activities {
			cache.activities[id] = activity
		}
	}
	result := make(map[string]*ownedConversationActivity, len(ids))
	for _, id := range ids {
		if activity, ok := cache.activities[id]; ok {
			result[id] = activity
		}
	}
	return result, nil
}

func queryOwnedConversationActivities(ctx context.Context, db *sql.DB, owner string, ids []string) (activities map[string]*ownedConversationActivity, err error) {
	if len(ids) == 0 {
		return map[string]*ownedConversationActivity{}, nil
	}
	encodedIDs, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `
		SELECT kind, body, updated_at
		FROM kernel_device_owned_resources
		WHERE owner_id = ? AND deleted = 0
		  AND kind IN ('checkpoint', 'message')
		  AND json_extract(CAST(body AS TEXT), '$.conversationId') IN (SELECT value FROM json_each(?))
		  AND (
		    (kind = 'checkpoint' AND substr(resource_id, 1, 5) = 'turn/'
		      AND json_extract(CAST(body AS TEXT), '$.status') IN ('completed', 'failed', 'interrupted'))
		    OR (kind = 'message' AND json_extract(CAST(body AS TEXT), '$.role') = 'assistant'
		      AND json_extract(CAST(body AS TEXT), '$.source') IN ('reminder', 'proactive'))
		  )`, owner, string(encodedIDs))
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	activities = make(map[string]*ownedConversationActivity)
	for rows.Next() {
		var kind, updated string
		var raw []byte
		if err := rows.Scan(&kind, &raw, &updated); err != nil {
			return nil, err
		}
		var record struct {
			ConversationID string `json:"conversationId"`
			CreatedAt      string `json:"createdAt"`
			Content        string `json:"content"`
			Source         string `json:"source"`
		}
		if err := json.Unmarshal(raw, &record); err != nil {
			return nil, err
		}
		timestamp := updated
		if kind == "message" {
			timestamp = record.CreatedAt
		}
		when, err := time.Parse(time.RFC3339Nano, timestamp)
		if err != nil {
			return nil, fmt.Errorf("解析会话活动时间 %q: %w", timestamp, err)
		}
		value := activities[record.ConversationID]
		if value == nil {
			value = &ownedConversationActivity{}
			activities[record.ConversationID] = value
		}
		value.sequences = append(value.sequences, when.UnixMilli())
		if kind == "message" && record.Content != "" && when.After(value.previewTime) {
			value.preview, value.previewTime, value.source = record.Content, when, record.Source
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return activities, nil
}

func (p *meshLocalDataPort) enrichOwnedConversationActivity(ctx context.Context, bodies []json.RawMessage) (result []json.RawMessage, resultErr error) {
	if len(bodies) == 0 {
		return bodies, nil
	}
	documents := make([]map[string]any, len(bodies))
	ids := make([]string, 0, len(bodies))
	for i, raw := range bodies {
		if err := json.Unmarshal(raw, &documents[i]); err != nil {
			return nil, err
		}
		id, _ := documents[i]["id"].(string)
		if id != "" {
			ids = append(ids, id)
		}
	}
	activities, err := loadOwnedConversationActivities(ctx, p.services.KernelContainer.DeviceRegistry.Database(), p.ownerID, ids)
	if err != nil {
		return nil, err
	}
	result = make([]json.RawMessage, len(documents))
	for i, document := range documents {
		id, _ := document["id"].(string)
		if value := activities[id]; value != nil {
			read, _ := document["lastReadTurnSequence"].(float64)
			var last int64
			unread := 0
			for _, sequence := range value.sequences {
				if sequence > last {
					last = sequence
				}
				if sequence > int64(read) {
					unread++
				}
			}
			document["lastTerminalTurnSequence"] = last
			document["unreadCompletedCount"] = unread
			document["hasUnread"] = unread > 0
			if source, _ := document["source"].(string); source == "" && value.source != "" {
				document["source"] = value.source
			}
			if preview, _ := document["lastMessagePreview"].(string); preview == "" && value.preview != "" {
				document["lastMessagePreview"] = value.preview
				document["lastMessage"] = value.preview
				document["lastMessageRole"] = "assistant"
				document["lastMessageType"] = "text"
			}
		}
		result[i], err = json.Marshal(document)
		if err != nil {
			return nil, err
		}
	}
	return result, nil
}
