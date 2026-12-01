package coordination

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

var (
	ErrLeaseEpochStale       = errors.New("租约代次已过期，网络分区期间不得写入")
	ErrLeaseRevisionConflict = errors.New("租约 revision 与已确认水位冲突")
	ErrLeaseFenceInvalid     = errors.New("租约围栏字段不完整")
)

type LeaseFence struct {
	OperationID string
	DeviceID    string
	SpaceID     string
	LeaseEpoch  int64
	Revision    int64
}

type LeaseWatermark struct {
	LeaseEpoch int64
	Revision   int64
	UpdatedAt  time.Time
}

type LeaseEpochVerdict struct {
	OperationID string
	Accepted    bool
	Code        string
	Reason      string
	LeaseEpoch  int64
	Revision    int64
}

func (v LeaseEpochVerdict) Error() string {
	return fmt.Sprintf("%s: %s (%s)", v.Code, v.Reason, v.OperationID)
}

type LeaseEpochFence struct {
	mu         sync.Mutex
	watermarks map[string]LeaseWatermark
	Now        func() time.Time
}

func NewLeaseEpochFence() *LeaseEpochFence {
	return &LeaseEpochFence{watermarks: make(map[string]LeaseWatermark)}
}

func (f *LeaseEpochFence) now() time.Time {
	if f.Now != nil {
		return f.Now()
	}
	return time.Now()
}

func leaseKey(spaceID, deviceID string) string {
	return spaceID + "\x00" + deviceID
}

func (f *LeaseEpochFence) Admit(fence LeaseFence) (LeaseEpochVerdict, error) {
	verdict := LeaseEpochVerdict{OperationID: fence.OperationID, LeaseEpoch: fence.LeaseEpoch, Revision: fence.Revision}
	if strings.TrimSpace(fence.OperationID) == "" ||
		strings.TrimSpace(fence.DeviceID) == "" ||
		strings.TrimSpace(fence.SpaceID) == "" ||
		fence.LeaseEpoch <= 0 ||
		fence.Revision <= 0 {
		verdict.Code = "invalid_fence"
		verdict.Reason = "operationId/deviceId/spaceId/leaseEpoch/revision 必填且为正"
		return verdict, fmt.Errorf("%w: %s", ErrLeaseFenceInvalid, verdict.Reason)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.watermarks == nil {
		f.watermarks = make(map[string]LeaseWatermark)
	}
	key := leaseKey(fence.SpaceID, fence.DeviceID)
	watermark, exists := f.watermarks[key]
	if !exists {
		f.watermarks[key] = LeaseWatermark{LeaseEpoch: fence.LeaseEpoch, Revision: fence.Revision, UpdatedAt: f.now()}
		verdict.Accepted = true
		verdict.Code = "accepted"
		verdict.Reason = "首次水位"
		return verdict, nil
	}
	if fence.LeaseEpoch < watermark.LeaseEpoch {
		verdict.Code = "stale_epoch"
		verdict.Reason = fmt.Sprintf("leaseEpoch=%d 低于水位 %d", fence.LeaseEpoch, watermark.LeaseEpoch)
		return verdict, fmt.Errorf("%w: %w: %s", ErrLeaseEpochStale, ErrResourceVersion, verdict.Reason)
	}
	if fence.LeaseEpoch == watermark.LeaseEpoch {
		if fence.Revision < watermark.Revision {
			verdict.Code = "revision_conflict"
			verdict.Reason = fmt.Sprintf("revision=%d 低于水位 %d", fence.Revision, watermark.Revision)
			return verdict, fmt.Errorf("%w: %w: %s", ErrLeaseRevisionConflict, ErrResourceVersion, verdict.Reason)
		}
		if fence.Revision == watermark.Revision {
			verdict.Accepted = true
			verdict.Code = "duplicate"
			verdict.Reason = "同一代次与 revision，幂等"
			return verdict, nil
		}
	}
	f.watermarks[key] = LeaseWatermark{LeaseEpoch: fence.LeaseEpoch, Revision: fence.Revision, UpdatedAt: f.now()}
	verdict.Accepted = true
	verdict.Code = "accepted"
	verdict.Reason = "水位已推进"
	return verdict, nil
}

func (f *LeaseEpochFence) Observe(spaceID, deviceID string, epoch, revision int64) LeaseWatermark {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.watermarks == nil {
		f.watermarks = make(map[string]LeaseWatermark)
	}
	key := leaseKey(spaceID, deviceID)
	current, exists := f.watermarks[key]
	if !exists || epoch > current.LeaseEpoch || (epoch == current.LeaseEpoch && revision > current.Revision) {
		current = LeaseWatermark{LeaseEpoch: epoch, Revision: revision, UpdatedAt: f.now()}
		f.watermarks[key] = current
	}
	return current
}

func (f *LeaseEpochFence) Watermark(spaceID, deviceID string) (LeaseWatermark, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	value, exists := f.watermarks[leaseKey(spaceID, deviceID)]
	return value, exists
}
