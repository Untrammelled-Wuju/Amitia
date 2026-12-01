package coordination

import (
	"errors"
	"fmt"
	"strings"
	"sync"
)

var (
	ErrSimulationStaleOwner = errors.New("旧 Owner 不得提交新操作")
	ErrSimulationRevoked    = errors.New("Owner 权限已撤销")
	ErrSimulationOffline    = errors.New("目标设备离线")
	ErrSimulationInvalid    = errors.New("模拟写入字段不完整")
)

type SimulationWrite struct {
	OwnerID     string
	DeviceID    string
	OperationID string
	LeaseEpoch  int64
	Revision    int64
}

type SimulationVerdict struct {
	OperationID string
	Accepted    bool
	Code        string
	Reason      string
	OwnerID     string
	LeaseEpoch  int64
	Revision    int64
}

func (v SimulationVerdict) Error() string {
	return fmt.Sprintf("%s: %s (%s/%s)", v.Code, v.Reason, v.OwnerID, v.OperationID)
}

type SimulationSnapshot struct {
	OwnerID      string
	LeaseEpoch   int64
	LastRevision int64
	Applied      int
	Revoked      []string
	Offline      []string
}

type CoordinatorSimulator struct {
	mu       sync.Mutex
	ownerID  string
	epoch    int64
	revision int64
	fence    *LeaseEpochFence
	revoked  map[string]struct{}
	offline  map[string]struct{}
	applied  map[string]string
}

func NewCoordinatorSimulator(ownerID string) *CoordinatorSimulator {
	return &CoordinatorSimulator{
		ownerID: ownerID,
		epoch:   1,
		fence:   NewLeaseEpochFence(),
		revoked: make(map[string]struct{}),
		offline: make(map[string]struct{}),
		applied: make(map[string]string),
	}
}

func (s *CoordinatorSimulator) Takeover(ownerID string) SimulationSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ownerID = ownerID
	s.epoch += 1
	s.revision = 0
	return s.snapshotLocked()
}

func (s *CoordinatorSimulator) Revoke(ownerID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.revoked[ownerID] = struct{}{}
}

func (s *CoordinatorSimulator) SetDeviceOnline(deviceID string, online bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if online {
		delete(s.offline, deviceID)
		return
	}
	s.offline[deviceID] = struct{}{}
}

func (s *CoordinatorSimulator) Apply(write SimulationWrite) (SimulationVerdict, error) {
	verdict := SimulationVerdict{
		OperationID: write.OperationID,
		OwnerID:     write.OwnerID,
		LeaseEpoch:  write.LeaseEpoch,
		Revision:    write.Revision,
	}
	if strings.TrimSpace(write.OwnerID) == "" ||
		strings.TrimSpace(write.DeviceID) == "" ||
		strings.TrimSpace(write.OperationID) == "" ||
		write.LeaseEpoch <= 0 ||
		write.Revision <= 0 {
		verdict.Code = "invalid_write"
		verdict.Reason = "owner/device/operationId/leaseEpoch/revision 必填且为正"
		return verdict, fmt.Errorf("%w: %s", ErrSimulationInvalid, verdict.Reason)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if owner, exists := s.applied[write.OperationID]; exists {
		if owner == write.OwnerID {
			verdict.Accepted = true
			verdict.Code = "duplicate"
			verdict.Reason = "同一操作已生效，幂等返回"
			return verdict, nil
		}
		verdict.Code = "operation_owned_by_other"
		verdict.Reason = fmt.Sprintf("操作已由 %s 生效", owner)
		return verdict, fmt.Errorf("%w: %s", ErrSimulationStaleOwner, verdict.Reason)
	}
	if _, revoked := s.revoked[write.OwnerID]; revoked {
		verdict.Code = "owner_revoked"
		verdict.Reason = "Owner 权限已撤销"
		return verdict, fmt.Errorf("%w: %s", ErrSimulationRevoked, write.OwnerID)
	}
	if write.OwnerID != s.ownerID {
		verdict.Code = "stale_owner"
		verdict.Reason = fmt.Sprintf("当前 Owner 是 %s", s.ownerID)
		return verdict, fmt.Errorf("%w: %s", ErrSimulationStaleOwner, verdict.Reason)
	}
	if _, offline := s.offline[write.DeviceID]; offline {
		verdict.Code = "device_offline"
		verdict.Reason = "目标设备离线，写入暂存等待恢复"
		return verdict, fmt.Errorf("%w: %s", ErrSimulationOffline, write.DeviceID)
	}
	fenced, err := s.fence.Admit(LeaseFence{
		OperationID: write.OperationID,
		DeviceID:    write.DeviceID,
		SpaceID:     "simulation",
		LeaseEpoch:  write.LeaseEpoch,
		Revision:    write.Revision,
	})
	if err != nil {
		return verdict, err
	}
	s.applied[write.OperationID] = write.OwnerID
	if write.Revision > s.revision {
		s.revision = write.Revision
	}
	verdict.Accepted = true
	verdict.Code = fenced.Code
	verdict.Reason = fenced.Reason
	return verdict, nil
}

func (s *CoordinatorSimulator) Snapshot() SimulationSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snapshotLocked()
}

func (s *CoordinatorSimulator) snapshotLocked() SimulationSnapshot {
	revoked := make([]string, 0, len(s.revoked))
	for owner := range s.revoked {
		revoked = append(revoked, owner)
	}
	offline := make([]string, 0, len(s.offline))
	for device := range s.offline {
		offline = append(offline, device)
	}
	return SimulationSnapshot{
		OwnerID:      s.ownerID,
		LeaseEpoch:   s.epoch,
		LastRevision: s.revision,
		Applied:      len(s.applied),
		Revoked:      revoked,
		Offline:      offline,
	}
}
