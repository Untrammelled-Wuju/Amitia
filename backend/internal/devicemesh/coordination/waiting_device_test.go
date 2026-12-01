package coordination

import (
	"errors"
	"testing"
	"time"
)

func waitingClock() func() time.Time {
	return func() time.Time { return time.Date(2029, 12, 31, 0, 0, 0, 0, time.UTC) }
}

func waitingQueue() *WaitingDeviceQueue {
	return &WaitingDeviceQueue{Now: waitingClock()}
}

func TestWaitingDeviceUnauthorizedFails(t *testing.T) {
	entry, err := waitingQueue().Enqueue("op-1", "device-b", "space", false)
	if err != nil {
		t.Fatal(err)
	}
	if entry.State != OfflineFailed || entry.Deadline.IsZero() == false {
		t.Fatalf("unexpected entry: %+v", entry)
	}
}

func TestWaitingDeviceAuthorizedWaits(t *testing.T) {
	entry, err := waitingQueue().Enqueue("op-1", "device-b", "space", true)
	if err != nil {
		t.Fatal(err)
	}
	if entry.State != OfflineWaiting || entry.Deadline.IsZero() {
		t.Fatalf("unexpected entry: %+v", entry)
	}
}

func TestWaitingDeviceDefaultTTL(t *testing.T) {
	entry, _ := waitingQueue().Enqueue("op-1", "device-b", "space", true)
	if entry.Deadline.Sub(entry.RequestedAt) != DefaultWaitingDeviceTTL {
		t.Fatalf("want default ttl, got %s", entry.Deadline.Sub(entry.RequestedAt))
	}
}

func TestWaitingDeviceCustomTTL(t *testing.T) {
	queue := waitingQueue()
	queue.TTL = time.Hour
	entry, _ := queue.Enqueue("op-1", "device-b", "space", true)
	if entry.Deadline.Sub(entry.RequestedAt) != time.Hour {
		t.Fatalf("want one hour, got %s", entry.Deadline.Sub(entry.RequestedAt))
	}
}

func TestWaitingDeviceDuplicateIsIdempotent(t *testing.T) {
	queue := waitingQueue()
	first, _ := queue.Enqueue("op-1", "device-b", "space", true)
	second, err := queue.Enqueue("op-1", "device-c", "space", true)
	if err != nil {
		t.Fatal(err)
	}
	if second.DeviceID != "device-b" || !second.Deadline.Equal(first.Deadline) {
		t.Fatalf("duplicate changed entry: %+v vs %+v", first, second)
	}
}

func TestWaitingDeviceMissingFields(t *testing.T) {
	if _, err := waitingQueue().Enqueue("", "device-b", "space", true); !errors.Is(err, ErrWaitingInvalid) {
		t.Fatalf("want invalid, got %v", err)
	}
}

func TestWaitingDeviceResumeOfflineStaysWaiting(t *testing.T) {
	queue := waitingQueue()
	queue.Enqueue("op-1", "device-b", "space", true)
	entry, err := queue.Resume("op-1", false)
	if err != nil || entry.State != OfflineWaiting {
		t.Fatalf("want still waiting: %+v %v", entry, err)
	}
}

func TestWaitingDeviceResumeOnline(t *testing.T) {
	queue := waitingQueue()
	queue.Enqueue("op-1", "device-b", "space", true)
	entry, err := queue.Resume("op-1", true)
	if err != nil || entry.State != OfflineResumed {
		t.Fatalf("want resumed: %+v %v", entry, err)
	}
}

func TestWaitingDeviceResumeFailedRejected(t *testing.T) {
	queue := waitingQueue()
	queue.Enqueue("op-1", "device-b", "space", false)
	if _, err := queue.Resume("op-1", true); !errors.Is(err, ErrWaitingTerminal) {
		t.Fatalf("want terminal, got %v", err)
	}
}

func TestWaitingDeviceResumeUnknown(t *testing.T) {
	if _, err := waitingQueue().Resume("missing", true); !errors.Is(err, ErrWaitingUnknown) {
		t.Fatalf("want unknown, got %v", err)
	}
}

func TestWaitingDeviceExpireSweep(t *testing.T) {
	queue := waitingQueue()
	queue.TTL = time.Minute
	queue.Enqueue("op-1", "device-b", "space", true)
	queue.Now = func() time.Time { return time.Date(2029, 12, 31, 0, 2, 0, 0, time.UTC) }
	expired := queue.ExpireDue()
	if len(expired) != 1 || expired[0].State != OfflineExpired {
		t.Fatalf("want one expired, got %+v", expired)
	}
}

func TestWaitingDeviceResumeAfterExpiry(t *testing.T) {
	queue := waitingQueue()
	queue.TTL = time.Minute
	queue.Enqueue("op-1", "device-b", "space", true)
	queue.Now = func() time.Time { return time.Date(2029, 12, 31, 0, 2, 0, 0, time.UTC) }
	entry, err := queue.Resume("op-1", true)
	if !errors.Is(err, ErrWaitingTerminal) || entry.State != OfflineExpired {
		t.Fatalf("want expired terminal, got %+v %v", entry, err)
	}
}

func TestWaitingDeviceExpireLeavesResumed(t *testing.T) {
	queue := waitingQueue()
	queue.TTL = time.Minute
	queue.Enqueue("op-1", "device-b", "space", true)
	queue.Resume("op-1", true)
	queue.Now = func() time.Time { return time.Date(2029, 12, 31, 0, 2, 0, 0, time.UTC) }
	if expired := queue.ExpireDue(); len(expired) != 0 {
		t.Fatalf("resumed entry expired: %+v", expired)
	}
}

func TestWaitingDeviceGet(t *testing.T) {
	queue := waitingQueue()
	queue.Enqueue("op-1", "device-b", "space", true)
	entry, ok := queue.Get("op-1")
	if !ok || entry.OperationID != "op-1" {
		t.Fatalf("get failed: %+v %v", entry, ok)
	}
	if _, ok := queue.Get("missing"); ok {
		t.Fatal("missing entry reported present")
	}
}
