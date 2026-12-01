package coordination

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func leaseFence(id string, mutate ...func(*LeaseFence)) LeaseFence {
	value := LeaseFence{OperationID: id, DeviceID: "device-b", SpaceID: "space", LeaseEpoch: 7, Revision: 12}
	for _, change := range mutate {
		change(&value)
	}
	return value
}

func leaseFenceWithClock() *LeaseEpochFence {
	fence := NewLeaseEpochFence()
	fence.Now = func() time.Time { return time.Date(2029, 12, 31, 0, 0, 0, 0, time.UTC) }
	return fence
}

func TestPartitionLeaseAcceptsFirstWatermark(t *testing.T) {
	verdict, err := leaseFenceWithClock().Admit(leaseFence("op-1"))
	if err != nil || !verdict.Accepted || verdict.Code != "accepted" {
		t.Fatalf("first admission failed: %+v %v", verdict, err)
	}
}

func TestPartitionLeaseRejectsStaleLeaseEpoch(t *testing.T) {
	fence := leaseFenceWithClock()
	fence.Observe("space", "device-b", 7, 12)
	verdict, err := fence.Admit(leaseFence("op-1", func(value *LeaseFence) {
		value.LeaseEpoch = 6
		value.Revision = 99
	}))
	if !errors.Is(err, ErrLeaseEpochStale) || !errors.Is(err, ErrResourceVersion) || verdict.Code != "stale_epoch" {
		t.Fatalf("want stale epoch, got %+v %v", verdict, err)
	}
	watermark, _ := fence.Watermark("space", "device-b")
	if watermark.LeaseEpoch != 7 || watermark.Revision != 12 {
		t.Fatalf("stale write polluted watermark: %+v", watermark)
	}
}

func TestPartitionLeaseRejectsConflictingRevision(t *testing.T) {
	fence := leaseFenceWithClock()
	fence.Observe("space", "device-b", 7, 13)
	verdict, err := fence.Admit(leaseFence("op-2"))
	if !errors.Is(err, ErrLeaseRevisionConflict) || !errors.Is(err, ErrResourceVersion) || verdict.Code != "revision_conflict" {
		t.Fatalf("want revision conflict, got %+v %v", verdict, err)
	}
}

func TestPartitionLeaseEpochBumpResetsRevision(t *testing.T) {
	fence := leaseFenceWithClock()
	fence.Observe("space", "device-b", 7, 13)
	verdict, err := fence.Admit(leaseFence("op-3", func(value *LeaseFence) {
		value.LeaseEpoch = 8
		value.Revision = 1
	}))
	if err != nil || !verdict.Accepted {
		t.Fatalf("epoch bump rejected: %+v %v", verdict, err)
	}
	watermark, _ := fence.Watermark("space", "device-b")
	if watermark.LeaseEpoch != 8 || watermark.Revision != 1 {
		t.Fatalf("watermark did not reset: %+v", watermark)
	}
}

func TestPartitionLeaseDuplicateIsIdempotent(t *testing.T) {
	fence := leaseFenceWithClock()
	fence.Observe("space", "device-b", 7, 12)
	verdict, err := fence.Admit(leaseFence("op-4"))
	if err != nil || verdict.Code != "duplicate" || !verdict.Accepted {
		t.Fatalf("duplicate not idempotent: %+v %v", verdict, err)
	}
}

func TestPartitionLeaseAdvancesRevision(t *testing.T) {
	fence := leaseFenceWithClock()
	fence.Observe("space", "device-b", 7, 12)
	verdict, err := fence.Admit(leaseFence("op-5", func(value *LeaseFence) { value.Revision = 13 }))
	if err != nil || verdict.Code != "accepted" {
		t.Fatalf("revision advance failed: %+v %v", verdict, err)
	}
	watermark, _ := fence.Watermark("space", "device-b")
	if watermark.Revision != 13 {
		t.Fatalf("watermark did not advance: %+v", watermark)
	}
}

func TestPartitionLeaseInvalidOperation(t *testing.T) {
	verdict, err := leaseFenceWithClock().Admit(leaseFence(" "))
	if !errors.Is(err, ErrLeaseFenceInvalid) || verdict.Code != "invalid_fence" {
		t.Fatalf("want invalid, got %+v %v", verdict, err)
	}
}

func TestPartitionLeaseInvalidDevice(t *testing.T) {
	_, err := leaseFenceWithClock().Admit(leaseFence("op-6", func(value *LeaseFence) { value.DeviceID = "" }))
	if !errors.Is(err, ErrLeaseFenceInvalid) {
		t.Fatalf("want invalid, got %v", err)
	}
}

func TestPartitionLeaseInvalidEpoch(t *testing.T) {
	_, err := leaseFenceWithClock().Admit(leaseFence("op-7", func(value *LeaseFence) { value.LeaseEpoch = 0 }))
	if !errors.Is(err, ErrLeaseFenceInvalid) {
		t.Fatalf("want invalid, got %v", err)
	}
}

func TestPartitionLeaseInvalidRevisionCreatesNoWatermark(t *testing.T) {
	fence := leaseFenceWithClock()
	_, err := fence.Admit(leaseFence("op-8", func(value *LeaseFence) { value.Revision = -1 }))
	if !errors.Is(err, ErrLeaseFenceInvalid) {
		t.Fatalf("want invalid, got %v", err)
	}
	if _, ok := fence.Watermark("space", "device-b"); ok {
		t.Fatal("invalid fence created a watermark")
	}
}

func TestPartitionLeaseObserveCreatesWatermark(t *testing.T) {
	fence := leaseFenceWithClock()
	watermark := fence.Observe("space", "device-b", 3, 4)
	if watermark.LeaseEpoch != 3 || watermark.Revision != 4 || watermark.UpdatedAt.IsZero() {
		t.Fatalf("unexpected watermark: %+v", watermark)
	}
}

func TestPartitionLeaseObserveNeverRegresses(t *testing.T) {
	fence := leaseFenceWithClock()
	fence.Observe("space", "device-b", 7, 12)
	watermark := fence.Observe("space", "device-b", 6, 99)
	if watermark.LeaseEpoch != 7 || watermark.Revision != 12 {
		t.Fatalf("observe regressed: %+v", watermark)
	}
}

func TestPartitionLeaseDevicesAreIsolated(t *testing.T) {
	fence := leaseFenceWithClock()
	fence.Observe("space", "device-b", 7, 12)
	if _, err := fence.Admit(leaseFence("op-9", func(value *LeaseFence) { value.DeviceID = "device-c" })); err != nil {
		t.Fatalf("independent device rejected: %v", err)
	}
}

func TestPartitionLeaseVerdictText(t *testing.T) {
	verdict, _ := leaseFenceWithClock().Admit(leaseFence("op-10", func(value *LeaseFence) { value.LeaseEpoch = 0 }))
	text := verdict.Error()
	if !strings.Contains(text, "invalid_fence") || !strings.Contains(text, "op-10") {
		t.Fatalf("verdict text missing context: %s", text)
	}
}
