package kernel

import (
	"context"
	"encoding/json"
	"github.com/u-ai/backend/internal/auth"
	"github.com/u-ai/backend/internal/extension/kernel/domain"
	"github.com/u-ai/backend/internal/extension/kernel/host_api"
	"github.com/u-ai/backend/internal/extension/kernel/host_registry"
	"github.com/u-ai/backend/internal/extension/kernel/runtime_supervisor"
	"github.com/u-ai/backend/internal/runtimeidentity"
	"testing"
	"time"
)

func TestNavigateRejectsAmbiguousHosts(t *testing.T) {
	fixture := newSSEUITestFixture(t)
	actor, _ := auth.FromContext(fixture.ctx)
	id := "second-" + fixture.clientID
	err := fixture.notifier.hostRegistry.RegisterHost(context.Background(), &host_registry.RuntimeEntry{EntryID: id, Kind: host_registry.RegistryEntryKindUIHost, SpaceID: actor.SpaceID, DeviceID: actor.DeviceID, Platform: runtimeidentity.PlatformAndroid, Features: []host_registry.EndpointFeature{host_registry.EndpointFeatureUINavigate}, PresenceState: host_registry.PresenceStateReady, HostClientID: id, HostSessionID: "second-session"})
	if err != nil {
		t.Fatal(err)
	}
	client := fixture.hub.Subscribe(id)
	t.Cleanup(func() { fixture.hub.Unsubscribe(id) })
	gateway := newConversationMessageTestGateway()
	if err := setupDefaultHostAPIRoutes(gateway, HostAPIRouteDeps{UIHostNotifier: fixture.notifier}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(fixture.ctx, time.Second)
	defer cancel()
	result := make(chan host_api.CallResult, 1)
	go func() {
		result <- gateway.Call(ctx, host_api.CallRequest{CallID: "ambiguous", Method: host_api.MethodUINavigate, Version: 1, RuntimeIdentity: runtime_supervisor.RuntimeIdentity{InstanceID: "test", ExtensionID: domain.ExtensionID("example.extension"), ModuleID: "test"}, Input: json.RawMessage(`{"target":"/memory"}`)})
	}()
	select {
	case <-client.Events:
		t.Fatal("navigation dispatched to ambiguous host")
	case <-fixture.client.Events:
		t.Fatal("navigation dispatched to ambiguous host")
	case response := <-result:
		if response.Status == host_api.StatusSuccess {
			t.Fatalf("ambiguous navigation accepted: %+v", response)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("ambiguous navigation not rejected promptly")
	}
}
