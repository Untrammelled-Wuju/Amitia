package kernel

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/host_api"
	"github.com/u-ai/backend/internal/extension/kernel/persistence/sqlite"
)

type stubAgentWakeupPort struct {
	reqs []AgentWakeRequest
	err  error
}

func (s *stubAgentWakeupPort) WakeExtensionAgent(ctx context.Context, req AgentWakeRequest) (AgentWakeResult, error) {
	s.reqs = append(s.reqs, req)
	if s.err != nil {
		return AgentWakeResult{}, s.err
	}
	return AgentWakeResult{
		RequestID:   "ext-wake:test",
		Status:      "dispatched",
		CharacterID: req.CharacterID,
	}, nil
}

func TestHostAPIAgentWakeAndLeaseRoutes(t *testing.T) {
	store, err := sqlite.NewStore(":memory:")
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	defer store.Close()
	if err := store.Migrate(context.Background()); err != nil {
		t.Fatalf("migrate sqlite store: %v", err)
	}

	leaseStore := sqlite.NewExtensionDeviceLeaseStore(store.DB())
	wakeHolder := &AgentWakeupHolder{}
	wakeStub := &stubAgentWakeupPort{}
	wakeHolder.Set(wakeStub)

	deps := HostAPIRouteDeps{
		LeaseStore:    leaseStore,
		AgentWakeup:   wakeHolder,
		LocalDeviceID: "dev-a",
	}

	acqA := callOverlayDeviceRoute(t, deps, host_api.MethodLeaseAcquire, `{"leaseKey":"session-1","deviceId":"dev-a","metadata":{"mode":"interactive"},"ttlSeconds":60}`)
	if acqA.Status != host_api.StatusSuccess {
		t.Fatalf("lease.acquire dev-a failed: %+v", acqA.Error)
	}
	var recA sqlite.ExtensionDeviceLeaseRecord
	if err := json.Unmarshal(acqA.Output, &recA); err != nil {
		t.Fatalf("decode lease record: %v", err)
	}
	if recA.OwnerDeviceID != "dev-a" || recA.State != "active" || recA.Revision != 1 {
		t.Fatalf("unexpected acquired lease: %+v", recA)
	}

	conflict := callOverlayDeviceRoute(t, deps, host_api.MethodLeaseAcquire, `{"leaseKey":"session-1","deviceId":"dev-b"}`)
	if conflict.Error == nil || conflict.Error.Code != host_api.ErrorCodeStateConflict {
		t.Fatalf("expected state_conflict for dev-b, got %+v", conflict.Error)
	}

	renew := callOverlayDeviceRoute(t, deps, host_api.MethodLeaseAcquire, `{"leaseKey":"session-1","deviceId":"dev-a","expectedRevision":1}`)
	if renew.Status != host_api.StatusSuccess {
		t.Fatalf("lease.acquire renew failed: %+v", renew.Error)
	}
	var recRenew sqlite.ExtensionDeviceLeaseRecord
	if err := json.Unmarshal(renew.Output, &recRenew); err != nil || recRenew.Revision != 2 {
		t.Fatalf("expected revision 2 after renew, got %+v (%v)", recRenew, err)
	}

	statusRes := callOverlayDeviceRoute(t, deps, host_api.MethodLeaseStatus, `{"leaseKey":"session-1"}`)
	if statusRes.Status != host_api.StatusSuccess {
		t.Fatalf("lease.status failed: %+v", statusRes.Error)
	}

	if err := leaseStore.MarkOwnerDisconnected(context.Background(), "space-1", "dev-a"); err != nil {
		t.Fatalf("MarkOwnerDisconnected failed: %v", err)
	}
	pausedRec, found, err := leaseStore.Get(context.Background(), "space-1", "pub/ext", "session-1")
	if err != nil || !found || pausedRec.State != "paused" {
		t.Fatalf("expected paused lease, got %+v (found=%v err=%v)", pausedRec, found, err)
	}
	if err := leaseStore.ReconcileOwnerReady(context.Background(), "space-1", "dev-a"); err != nil {
		t.Fatalf("ReconcileOwnerReady failed: %v", err)
	}
	resumedRec, found, err := leaseStore.Get(context.Background(), "space-1", "pub/ext", "session-1")
	if err != nil || !found || resumedRec.State != "active" {
		t.Fatalf("expected active lease after ready, got %+v (found=%v err=%v)", resumedRec, found, err)
	}

	wrongRel := callOverlayDeviceRoute(t, deps, host_api.MethodLeaseRelease, `{"leaseKey":"session-1","deviceId":"dev-b"}`)
	if wrongRel.Error == nil || wrongRel.Error.Code != host_api.ErrorCodePermissionDenied {
		t.Fatalf("expected permission_denied releasing another device's lease, got %+v", wrongRel.Error)
	}

	rel := callOverlayDeviceRoute(t, deps, host_api.MethodLeaseRelease, `{"leaseKey":"session-1","deviceId":"dev-a"}`)
	if rel.Status != host_api.StatusSuccess {
		t.Fatalf("lease.release failed: %+v", rel.Error)
	}

	acqB := callOverlayDeviceRoute(t, deps, host_api.MethodLeaseAcquire, `{"leaseKey":"session-1","deviceId":"dev-b"}`)
	if acqB.Status != host_api.StatusSuccess {
		t.Fatalf("lease.acquire dev-b after release failed: %+v", acqB.Error)
	}

	wakeRes := callOverlayDeviceRoute(t, deps, host_api.MethodAgentWake, `{"eventType":"world.tick","characterId":"char-1","payload":{"hp":20}}`)
	if wakeRes.Status != host_api.StatusSuccess {
		t.Fatalf("agent.wake failed: %+v", wakeRes.Error)
	}
	if len(wakeStub.reqs) != 1 || wakeStub.reqs[0].EventType != "world.tick" || wakeStub.reqs[0].CharacterID != "char-1" {
		t.Fatalf("unexpected wake request: %+v", wakeStub.reqs)
	}

	wakeStub.err = fmt.Errorf("%w: too fast", ErrAgentWakeRateLimited)
	limited := callOverlayDeviceRoute(t, deps, host_api.MethodAgentWake, `{"eventType":"world.tick","characterId":"char-1"}`)
	if limited.Error == nil || limited.Error.Code != host_api.ErrorCodeRateLimited {
		t.Fatalf("expected rate_limited, got %+v", limited.Error)
	}
}
