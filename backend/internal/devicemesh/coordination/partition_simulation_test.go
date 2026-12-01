package coordination

import (
	"errors"
	"strings"
	"testing"
)

func simWrite(id string, mutate ...func(*SimulationWrite)) SimulationWrite {
	value := SimulationWrite{OwnerID: "owner-a", DeviceID: "device-web", OperationID: id, LeaseEpoch: 1, Revision: 1}
	for _, change := range mutate {
		change(&value)
	}
	return value
}

func TestPartitionSimulationFirstWrite(t *testing.T) {
	simulator := NewCoordinatorSimulator("owner-a")
	verdict, err := simulator.Apply(simWrite("op-1"))
	if err != nil || !verdict.Accepted || verdict.Code != "accepted" {
		t.Fatalf("first write failed: %+v %v", verdict, err)
	}
}

func TestPartitionSimulationOldOwnerRejected(t *testing.T) {
	simulator := NewCoordinatorSimulator("owner-a")
	simulator.Apply(simWrite("op-1"))
	simulator.Takeover("owner-b")
	verdict, err := simulator.Apply(simWrite("op-2", func(value *SimulationWrite) {
		value.OwnerID = "owner-a"
		value.Revision = 2
	}))
	if !errors.Is(err, ErrSimulationStaleOwner) || verdict.Code != "stale_owner" {
		t.Fatalf("want stale owner, got %+v %v", verdict, err)
	}
}

func TestPartitionSimulationNewOwnerAccepted(t *testing.T) {
	simulator := NewCoordinatorSimulator("owner-a")
	simulator.Apply(simWrite("op-1"))
	simulator.Takeover("owner-b")
	verdict, err := simulator.Apply(simWrite("op-2", func(value *SimulationWrite) {
		value.OwnerID = "owner-b"
		value.LeaseEpoch = 2
	}))
	if err != nil || !verdict.Accepted {
		t.Fatalf("new owner rejected: %+v %v", verdict, err)
	}
}

func TestPartitionSimulationRevokedOwnerRejected(t *testing.T) {
	simulator := NewCoordinatorSimulator("owner-a")
	simulator.Revoke("owner-a")
	verdict, err := simulator.Apply(simWrite("op-1"))
	if !errors.Is(err, ErrSimulationRevoked) || verdict.Code != "owner_revoked" {
		t.Fatalf("want revoked, got %+v %v", verdict, err)
	}
}

func TestPartitionSimulationOfflineRejected(t *testing.T) {
	simulator := NewCoordinatorSimulator("owner-a")
	simulator.SetDeviceOnline("device-web", false)
	verdict, err := simulator.Apply(simWrite("op-1"))
	if !errors.Is(err, ErrSimulationOffline) || verdict.Code != "device_offline" {
		t.Fatalf("want offline, got %+v %v", verdict, err)
	}
}

func TestPartitionSimulationRecoversAfterOnline(t *testing.T) {
	simulator := NewCoordinatorSimulator("owner-a")
	simulator.SetDeviceOnline("device-web", false)
	simulator.Apply(simWrite("op-1"))
	simulator.SetDeviceOnline("device-web", true)
	verdict, err := simulator.Apply(simWrite("op-1"))
	if err != nil || !verdict.Accepted {
		t.Fatalf("recovery failed: %+v %v", verdict, err)
	}
}

func TestPartitionSimulationDuplicateIsIdempotent(t *testing.T) {
	simulator := NewCoordinatorSimulator("owner-a")
	simulator.Apply(simWrite("op-1"))
	verdict, err := simulator.Apply(simWrite("op-1", func(value *SimulationWrite) { value.Revision = 5 }))
	if err != nil || verdict.Code != "duplicate" || !verdict.Accepted {
		t.Fatalf("duplicate failed: %+v %v", verdict, err)
	}
	if snapshot := simulator.Snapshot(); snapshot.Applied != 1 {
		t.Fatalf("duplicate applied twice: %+v", snapshot)
	}
}

func TestPartitionSimulationDuplicateByOtherOwnerRejected(t *testing.T) {
	simulator := NewCoordinatorSimulator("owner-a")
	simulator.Apply(simWrite("op-1"))
	simulator.Takeover("owner-b")
	verdict, err := simulator.Apply(simWrite("op-1", func(value *SimulationWrite) {
		value.OwnerID = "owner-b"
		value.LeaseEpoch = 2
	}))
	if !errors.Is(err, ErrSimulationStaleOwner) || verdict.Code != "operation_owned_by_other" {
		t.Fatalf("want operation ownership conflict, got %+v %v", verdict, err)
	}
}

func TestPartitionSimulationStaleEpochRejected(t *testing.T) {
	simulator := NewCoordinatorSimulator("owner-b")
	simulator.Apply(simWrite("op-2", func(value *SimulationWrite) {
		value.OwnerID = "owner-b"
		value.LeaseEpoch = 2
	}))
	verdict, err := simulator.Apply(simWrite("op-3", func(value *SimulationWrite) {
		value.OwnerID = "owner-b"
		value.LeaseEpoch = 1
		value.Revision = 2
	}))
	if !errors.Is(err, ErrLeaseEpochStale) || !errors.Is(err, ErrResourceVersion) {
		t.Fatalf("want stale epoch, got %+v %v", verdict, err)
	}
}

func TestPartitionSimulationRevisionConflict(t *testing.T) {
	simulator := NewCoordinatorSimulator("owner-a")
	simulator.Apply(simWrite("op-1", func(value *SimulationWrite) { value.Revision = 3 }))
	verdict, err := simulator.Apply(simWrite("op-2", func(value *SimulationWrite) { value.Revision = 2 }))
	if !errors.Is(err, ErrLeaseRevisionConflict) || verdict.Code == "duplicate" {
		t.Fatalf("want revision conflict, got %+v %v", verdict, err)
	}
}

func TestPartitionSimulationSnapshotRecovers(t *testing.T) {
	simulator := NewCoordinatorSimulator("owner-a")
	simulator.Apply(simWrite("op-1", func(value *SimulationWrite) { value.Revision = 4 }))
	simulator.SetDeviceOnline("device-web", false)
	simulator.SetDeviceOnline("device-web", true)
	snapshot := simulator.Snapshot()
	if snapshot.OwnerID != "owner-a" || snapshot.LeaseEpoch != 1 || snapshot.LastRevision != 4 || snapshot.Applied != 1 {
		t.Fatalf("snapshot lost state: %+v", snapshot)
	}
}

func TestPartitionSimulationTakeoverSnapshot(t *testing.T) {
	simulator := NewCoordinatorSimulator("owner-a")
	simulator.Apply(simWrite("op-1"))
	snapshot := simulator.Takeover("owner-b")
	if snapshot.OwnerID != "owner-b" || snapshot.LeaseEpoch != 2 || snapshot.LastRevision != 0 || snapshot.Applied != 1 {
		t.Fatalf("takeover snapshot wrong: %+v", snapshot)
	}
}

func TestPartitionSimulationInvalidWrite(t *testing.T) {
	simulator := NewCoordinatorSimulator("owner-a")
	verdict, err := simulator.Apply(simWrite("op-1", func(value *SimulationWrite) { value.DeviceID = " " }))
	if !errors.Is(err, ErrSimulationInvalid) || verdict.Code != "invalid_write" {
		t.Fatalf("want invalid, got %+v %v", verdict, err)
	}
	if snapshot := simulator.Snapshot(); snapshot.Applied != 0 {
		t.Fatalf("invalid write applied: %+v", snapshot)
	}
}

func TestPartitionSimulationErrorText(t *testing.T) {
	simulator := NewCoordinatorSimulator("owner-a")
	simulator.Takeover("owner-b")
	verdict, err := simulator.Apply(simWrite("op-9"))
	if err == nil {
		t.Fatal("expected error")
	}
	text := verdict.Error()
	if !strings.Contains(text, "stale_owner") || !strings.Contains(text, "op-9") || !strings.Contains(text, "owner-a") {
		t.Fatalf("error text lost context: %s", text)
	}
}
