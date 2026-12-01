package coordination

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func candidate(id string, mutate ...func(*DeviceCandidate)) DeviceCandidate {
	value := DeviceCandidate{
		DeviceID:   id,
		SpaceID:    "space",
		Platform:   "android",
		Trusted:    true,
		Online:     true,
		LastSeenAt: time.Date(2029, 12, 31, 0, 0, 0, 0, time.UTC),
		Exposed:    []string{"task.execute", "ai.chat"},
		Granted:    true,
		Epoch:      7,
	}
	for _, change := range mutate {
		change(&value)
	}
	return value
}

func dispatchFilter() DeviceDispatchFilter {
	return DeviceDispatchFilter{
		CallerID:       "device-a",
		SpaceID:        "space",
		Capability:     "task.execute",
		RequireTrusted: true,
		RequireOnline:  true,
		MaxStaleness:   time.Hour,
		Now:            func() time.Time { return time.Date(2029, 12, 31, 0, 30, 0, 0, time.UTC) },
	}
}

func TestDeviceDispatchValidCandidate(t *testing.T) {
	verdict := dispatchFilter().Validate(candidate("device-b"))
	if !verdict.Dispatchable || verdict.Code != "dispatchable" {
		t.Fatalf("want dispatchable, got %+v", verdict)
	}
}

func TestDeviceDispatchSameDeviceSkipsGrant(t *testing.T) {
	verdict := dispatchFilter().Validate(candidate("device-a", func(value *DeviceCandidate) { value.Granted = false }))
	if !verdict.Dispatchable {
		t.Fatalf("same device should dispatch: %+v", verdict)
	}
}

func TestDeviceDispatchMissingCapability(t *testing.T) {
	verdict := dispatchFilter().Validate(candidate("device-b", func(value *DeviceCandidate) {
		value.Exposed = []string{"ai.chat"}
	}))
	if verdict.Code != "capability_not_granted" {
		t.Fatalf("want capability_not_granted, got %+v", verdict)
	}
}

func TestDeviceDispatchUngrantedCrossDevice(t *testing.T) {
	verdict := dispatchFilter().Validate(candidate("device-b", func(value *DeviceCandidate) { value.Granted = false }))
	if verdict.Code != "capability_not_granted" {
		t.Fatalf("want capability_not_granted, got %+v", verdict)
	}
}

func TestDeviceDispatchOffline(t *testing.T) {
	verdict := dispatchFilter().Validate(candidate("device-b", func(value *DeviceCandidate) { value.Online = false }))
	if verdict.Code != "offline" {
		t.Fatalf("want offline, got %+v", verdict)
	}
}

func TestDeviceDispatchUntrusted(t *testing.T) {
	verdict := dispatchFilter().Validate(candidate("device-b", func(value *DeviceCandidate) { value.Trusted = false }))
	if verdict.Code != "untrusted" {
		t.Fatalf("want untrusted, got %+v", verdict)
	}
}

func TestDeviceDispatchAllowList(t *testing.T) {
	filter := dispatchFilter()
	filter.AllowDeviceIDs = []string{"device-c"}
	verdict := filter.Validate(candidate("device-b"))
	if verdict.Code != "denied_by_policy" {
		t.Fatalf("want denied_by_policy, got %+v", verdict)
	}
}

func TestDeviceDispatchDenyList(t *testing.T) {
	filter := dispatchFilter()
	filter.DenyDeviceIDs = []string{"device-b"}
	verdict := filter.Validate(candidate("device-b"))
	if verdict.Code != "denied_by_policy" {
		t.Fatalf("want denied_by_policy, got %+v", verdict)
	}
}

func TestDeviceDispatchSpaceMismatch(t *testing.T) {
	verdict := dispatchFilter().Validate(candidate("device-b", func(value *DeviceCandidate) { value.SpaceID = "other" }))
	if verdict.Code != "scope_mismatch" {
		t.Fatalf("want scope_mismatch, got %+v", verdict)
	}
}

func TestDeviceDispatchStalePresence(t *testing.T) {
	verdict := dispatchFilter().Validate(candidate("device-b", func(value *DeviceCandidate) {
		value.LastSeenAt = time.Date(2029, 12, 30, 0, 0, 0, 0, time.UTC)
	}))
	if verdict.Code != "stale_presence" {
		t.Fatalf("want stale_presence, got %+v", verdict)
	}
}

func TestDeviceDispatchInvalidFilter(t *testing.T) {
	filter := dispatchFilter()
	filter.Capability = " "
	verdict := filter.Validate(candidate("device-b"))
	if verdict.Code != "invalid_filter" {
		t.Fatalf("want invalid_filter, got %+v", verdict)
	}
}

func TestDeviceDispatchVerdictsSorted(t *testing.T) {
	verdicts := SelectDeviceCandidates(dispatchFilter(), []DeviceCandidate{candidate("device-c"), candidate("device-a"), candidate("device-b")})
	if len(verdicts) != 3 || verdicts[0].DeviceID != "device-a" || verdicts[2].DeviceID != "device-c" {
		t.Fatalf("verdicts not sorted: %+v", verdicts)
	}
}

func TestDeviceDispatchFirstSkipsOffline(t *testing.T) {
	selected, err := FirstDispatchable(dispatchFilter(), []DeviceCandidate{
		candidate("device-a", func(value *DeviceCandidate) { value.Online = false }),
		candidate("device-b"),
		candidate("device-c"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if selected.DeviceID != "device-b" {
		t.Fatalf("want device-b, got %s", selected.DeviceID)
	}
}

func TestDeviceDispatchAllDenied(t *testing.T) {
	_, err := FirstDispatchable(dispatchFilter(), []DeviceCandidate{candidate("device-b", func(value *DeviceCandidate) {
		value.Online = false
	})})
	if !errors.Is(err, ErrDeviceNotDispatchable) || !strings.Contains(err.Error(), "offline") {
		t.Fatalf("want offline reason, got %v", err)
	}
	_, empty := FirstDispatchable(dispatchFilter(), nil)
	if !errors.Is(empty, ErrDeviceNotDispatchable) {
		t.Fatalf("want empty error, got %v", empty)
	}
}
