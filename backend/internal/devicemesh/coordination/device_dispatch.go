package coordination

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

var (
	ErrDeviceNotDispatchable = errors.New("没有可分发的已授权在线设备")
)

type DeviceCandidate struct {
	DeviceID    string
	SpaceID     string
	Platform    string
	Trusted     bool
	Online      bool
	LastSeenAt  time.Time
	Exposed     []string
	Granted     bool
	Epoch       int64
	Coordinated bool
}

type DeviceDispatchFilter struct {
	CallerID       string
	SpaceID        string
	Capability     string
	RequireTrusted bool
	RequireOnline  bool
	AllowDeviceIDs []string
	DenyDeviceIDs  []string
	MaxStaleness   time.Duration
	Now            func() time.Time
}

type DeviceDispatchVerdict struct {
	DeviceID     string
	Dispatchable bool
	Code         string
	Reason       string
	Epoch        int64
}

func (v DeviceDispatchVerdict) Error() string {
	return fmt.Sprintf("%s: %s (%s)", v.Code, v.Reason, v.DeviceID)
}

func (f DeviceDispatchFilter) now() time.Time {
	if f.Now != nil {
		return f.Now()
	}
	return time.Now()
}

func (f DeviceDispatchFilter) allows(deviceID string) bool {
	if len(f.AllowDeviceIDs) > 0 {
		allowed := false
		for _, candidate := range f.AllowDeviceIDs {
			if candidate == deviceID {
				allowed = true
				break
			}
		}
		if !allowed {
			return false
		}
	}
	for _, denied := range f.DenyDeviceIDs {
		if denied == deviceID {
			return false
		}
	}
	return true
}

func (f DeviceDispatchFilter) capabilityAllowed(candidate DeviceCandidate) bool {
	if candidate.DeviceID == f.CallerID {
		return true
	}
	for _, capability := range candidate.Exposed {
		if capability == f.Capability && candidate.Granted {
			return true
		}
	}
	return false
}

func (f DeviceDispatchFilter) Validate(candidate DeviceCandidate) DeviceDispatchVerdict {
	verdict := DeviceDispatchVerdict{DeviceID: candidate.DeviceID, Epoch: candidate.Epoch}
	if strings.TrimSpace(f.Capability) == "" || strings.TrimSpace(f.SpaceID) == "" || strings.TrimSpace(f.CallerID) == "" {
		verdict.Code = "invalid_filter"
		verdict.Reason = "caller/space/capability 必填"
		return verdict
	}
	if candidate.SpaceID != f.SpaceID {
		verdict.Code = "scope_mismatch"
		verdict.Reason = "候选设备不在同一 space"
		return verdict
	}
	if !f.allows(candidate.DeviceID) {
		verdict.Code = "denied_by_policy"
		verdict.Reason = "候选设备被显式排除"
		return verdict
	}
	if f.RequireTrusted && !candidate.Trusted {
		verdict.Code = "untrusted"
		verdict.Reason = "候选设备未处于 trusted 状态"
		return verdict
	}
	if f.RequireOnline && !candidate.Online {
		verdict.Code = "offline"
		verdict.Reason = "候选设备当前不在线"
		return verdict
	}
	if f.RequireOnline && f.MaxStaleness > 0 {
		if candidate.LastSeenAt.IsZero() || f.now().Sub(candidate.LastSeenAt) > f.MaxStaleness {
			verdict.Code = "stale_presence"
			verdict.Reason = "候选设备心跳已过期"
			return verdict
		}
	}
	if !f.capabilityAllowed(candidate) {
		verdict.Code = "capability_not_granted"
		verdict.Reason = "候选设备未开放该能力或未获得调用授权"
		return verdict
	}
	verdict.Dispatchable = true
	verdict.Code = "dispatchable"
	verdict.Reason = "已授权且在线"
	return verdict
}

func SelectDeviceCandidates(filter DeviceDispatchFilter, candidates []DeviceCandidate) []DeviceDispatchVerdict {
	verdicts := make([]DeviceDispatchVerdict, 0, len(candidates))
	for _, candidate := range candidates {
		verdicts = append(verdicts, filter.Validate(candidate))
	}
	sort.SliceStable(verdicts, func(left, right int) bool {
		return verdicts[left].DeviceID < verdicts[right].DeviceID
	})
	return verdicts
}

func FirstDispatchable(filter DeviceDispatchFilter, candidates []DeviceCandidate) (DeviceCandidate, error) {
	verdicts := SelectDeviceCandidates(filter, candidates)
	var reasons []string
	for index, verdict := range verdicts {
		if verdict.Dispatchable {
			for _, candidate := range candidates {
				if candidate.DeviceID == verdict.DeviceID {
					return candidate, nil
				}
			}
			return candidates[index], nil
		}
		reasons = append(reasons, verdict.Error())
	}
	if len(reasons) == 0 {
		return DeviceCandidate{}, fmt.Errorf("%w: 候选列表为空", ErrDeviceNotDispatchable)
	}
	return DeviceCandidate{}, fmt.Errorf("%w: %s", ErrDeviceNotDispatchable, strings.Join(reasons, "；"))
}
