package coordination

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

var (
	ErrWaitingInvalid  = errors.New("等待设备请求字段不完整")
	ErrWaitingUnknown  = errors.New("等待设备请求不存在")
	ErrWaitingTerminal = errors.New("等待设备请求已结束")
)

type OfflineDecision string

const (
	OfflineFailed  OfflineDecision = "FAILED"
	OfflineWaiting OfflineDecision = "WAITING_DEVICE"
	OfflineResumed OfflineDecision = "RESUMED"
	OfflineExpired OfflineDecision = "EXPIRED"
)

type WaitingDeviceEntry struct {
	OperationID string
	DeviceID    string
	SpaceID     string
	Authorized  bool
	State       OfflineDecision
	RequestedAt time.Time
	Deadline    time.Time
	Reason      string
}

func (e WaitingDeviceEntry) Terminal() bool {
	return e.State == OfflineFailed || e.State == OfflineResumed || e.State == OfflineExpired
}

type WaitingDeviceQueue struct {
	mu      sync.Mutex
	entries map[string]WaitingDeviceEntry
	Now     func() time.Time
	TTL     time.Duration
}

const DefaultWaitingDeviceTTL = 24 * time.Hour

func (q *WaitingDeviceQueue) now() time.Time {
	if q.Now != nil {
		return q.Now()
	}
	return time.Now()
}

func (q *WaitingDeviceQueue) ttl() time.Duration {
	if q.TTL <= 0 {
		return DefaultWaitingDeviceTTL
	}
	return q.TTL
}

func (q *WaitingDeviceQueue) Enqueue(operationID, deviceID, spaceID string, authorized bool) (WaitingDeviceEntry, error) {
	if strings.TrimSpace(operationID) == "" || strings.TrimSpace(deviceID) == "" || strings.TrimSpace(spaceID) == "" {
		return WaitingDeviceEntry{}, fmt.Errorf("%w: operationId/deviceId/spaceId 必填", ErrWaitingInvalid)
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.entries == nil {
		q.entries = make(map[string]WaitingDeviceEntry)
	}
	if existing, exists := q.entries[operationID]; exists {
		return existing, nil
	}
	now := q.now()
	entry := WaitingDeviceEntry{
		OperationID: operationID,
		DeviceID:    deviceID,
		SpaceID:     spaceID,
		Authorized:  authorized,
		RequestedAt: now,
	}
	if !authorized {
		entry.State = OfflineFailed
		entry.Reason = "设备离线且未获得等待授权，按失败处理"
	} else {
		entry.State = OfflineWaiting
		entry.Deadline = now.Add(q.ttl())
		entry.Reason = "设备离线，已进入 WAITING_DEVICE"
	}
	q.entries[operationID] = entry
	return entry, nil
}

func (q *WaitingDeviceQueue) Resume(operationID string, online bool) (WaitingDeviceEntry, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	entry, exists := q.entries[operationID]
	if !exists {
		return WaitingDeviceEntry{}, fmt.Errorf("%w: %s", ErrWaitingUnknown, operationID)
	}
	if entry.State != OfflineWaiting {
		return entry, fmt.Errorf("%w: state=%s", ErrWaitingTerminal, entry.State)
	}
	now := q.now()
	if !entry.Deadline.IsZero() && !entry.Deadline.After(now) {
		entry.State = OfflineExpired
		entry.Reason = "等待设备超时"
		q.entries[operationID] = entry
		return entry, fmt.Errorf("%w: %s", ErrWaitingTerminal, entry.State)
	}
	if !online {
		return entry, nil
	}
	entry.State = OfflineResumed
	entry.Reason = "设备已恢复在线，任务可以继续"
	q.entries[operationID] = entry
	return entry, nil
}

func (q *WaitingDeviceQueue) ExpireDue() []WaitingDeviceEntry {
	q.mu.Lock()
	defer q.mu.Unlock()
	now := q.now()
	var expired []WaitingDeviceEntry
	for id, entry := range q.entries {
		if entry.State != OfflineWaiting || entry.Deadline.IsZero() || entry.Deadline.After(now) {
			continue
		}
		entry.State = OfflineExpired
		entry.Reason = "等待设备超时"
		q.entries[id] = entry
		expired = append(expired, entry)
	}
	return expired
}

func (q *WaitingDeviceQueue) Get(operationID string) (WaitingDeviceEntry, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	entry, exists := q.entries[operationID]
	return entry, exists
}
