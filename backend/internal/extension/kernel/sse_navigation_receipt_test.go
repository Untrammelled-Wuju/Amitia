package kernel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/auth"
	"github.com/u-ai/backend/internal/extension/kernel/domain"
	"github.com/u-ai/backend/internal/extension/kernel/host_api"
	"github.com/u-ai/backend/internal/extension/kernel/runtime_supervisor"
	"github.com/u-ai/backend/internal/extension/kernel/ui_handler"
	"github.com/u-ai/backend/internal/runtimeidentity"
)

func TestNavigationReceiptAuthorityAndFailure(t *testing.T) {
	fixture := newSSEUITestFixture(t)
	handler := ui_handler.NewHTTPHandler(nil, nil, nil)
	handler.SetHostRegistry(fixture.notifier.hostRegistry)
	handler.SetNavigationResolver(fixture.notifier)
	mux := http.NewServeMux()
	handler.Register(mux)
	actor, _ := auth.FromContext(fixture.ctx)

	call := func(ctx context.Context, requestID, hostSession, route, failure string) *httptest.ResponseRecorder {
		payload, err := json.Marshal(map[string]string{"requestId": requestID, "hostClientId": fixture.clientID, "hostSessionId": hostSession, "route": route, "error": failure})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/extensions/ui/navigation-response", bytes.NewReader(payload)).WithContext(ctx)
		recorder := httptest.NewRecorder()
		mux.ServeHTTP(recorder, req)
		return recorder
	}
	result := make(chan error, 1)
	go func() { _, err := fixture.notifier.Navigate(fixture.ctx, "ext", "/memory"); result <- err }()
	var event map[string]interface{}
	select {
	case message := <-fixture.client.Events:
		event = message["data"].(map[string]interface{})
	case <-time.After(time.Second):
		t.Fatal("navigation event missing")
	}
	id := event["requestId"].(string)
	wrong := actor.Clone()
	wrong.DeviceID = runtimeidentity.DeviceID("another-device")
	if response := call(auth.WithActor(context.Background(), wrong), id, fixture.hostSession, "/memory", ""); response.Code != http.StatusForbidden {
		t.Fatalf("wrong device: %d %s", response.Code, response.Body.String())
	}
	if response := call(fixture.ctx, id, "forged-session", "/memory", ""); response.Code != http.StatusForbidden {
		t.Fatalf("wrong session: %d %s", response.Code, response.Body.String())
	}
	if response := call(fixture.ctx, id, fixture.hostSession, "", "navigation failed: exact original error"); response.Code != http.StatusOK {
		t.Fatalf("failure receipt: %d %s", response.Code, response.Body.String())
	}
	if err := <-result; err == nil || err.Error() != "navigation failed: exact original error" {
		t.Fatalf("original error: %v", err)
	}
	if response := call(fixture.ctx, id, fixture.hostSession, "/memory", ""); response.Code != http.StatusNotFound {
		t.Fatalf("duplicate: %d %s", response.Code, response.Body.String())
	}

	go func() { _, err := fixture.notifier.Navigate(fixture.ctx, "ext", "/memory"); result <- err }()
	message := <-fixture.client.Events
	id = message["data"].(map[string]interface{})["requestId"].(string)
	if response := call(fixture.ctx, id, fixture.hostSession, "/other", ""); response.Code != http.StatusOK {
		t.Fatalf("receipt: %d %s", response.Code, response.Body.String())
	}
	if err := <-result; err == nil || !strings.Contains(err.Error(), "actual route") {
		t.Fatalf("wrong route: %v", err)
	}
}

func TestNavigationRequiresTargetDeviceAndReportsCancellation(t *testing.T) {
	fixture := newSSEUITestFixture(t)
	actor, _ := auth.FromContext(fixture.ctx)
	other := actor.Clone()
	other.DeviceID = "other-device"
	if _, err := fixture.notifier.Navigate(auth.WithActor(context.Background(), other), "ext", "/memory"); !errors.Is(err, ErrNavigationHostUnavailable) {
		t.Fatalf("wrong target device: %v", err)
	}
	ctx, cancel := context.WithCancel(fixture.ctx)
	result := make(chan error, 1)
	go func() { _, err := fixture.notifier.Navigate(ctx, "ext", "/memory"); result <- err }()
	select {
	case <-fixture.client.Events:
	case <-time.After(time.Second):
		t.Fatal("navigation event missing")
	}
	cancel()
	if err := <-result; !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "outcome unknown") {
		t.Fatalf("cancelled navigation: %v", err)
	}
}

func TestNavigationHostAPIAwaitsReceiptBeyondThreeSeconds(t *testing.T) {
	fixture := newSSEUITestFixture(t)
	gateway := newConversationMessageTestGateway()
	if err := setupDefaultHostAPIRoutes(gateway, HostAPIRouteDeps{UIHostNotifier: fixture.notifier}); err != nil {
		t.Fatal(err)
	}
	route, ok := gateway.QueryCapability(fixture.ctx, host_api.MethodUINavigate)
	if !ok || route.SideEffectLevel != host_api.SideEffectWrite || route.Timeout <= clientRuntimeCommandTimeout {
		t.Fatalf("unsafe navigation contract: %+v", route)
	}
	result := make(chan host_api.CallResult, 1)
	go func() {
		result <- gateway.Call(fixture.ctx, host_api.CallRequest{
			CallID: "navigation-gateway", Method: host_api.MethodUINavigate, Version: 1,
			RuntimeIdentity: runtime_supervisor.RuntimeIdentity{InstanceID: "runtime-1", ExtensionID: domain.ExtensionID("example.extension"), ModuleID: "test"},
			Input:           json.RawMessage(`{"target":"/memory"}`),
		})
	}()
	var data map[string]interface{}
	select {
	case event := <-fixture.client.Events:
		data = event["data"].(map[string]interface{})
	case <-time.After(time.Second):
		t.Fatal("host API did not dispatch navigation")
	}
	select {
	case value := <-result:
		t.Fatalf("host API returned before receipt: %+v", value)
	case <-time.After(3100 * time.Millisecond):
	}
	if !fixture.notifier.ResolveNavigationWithHost(data["requestId"].(string), fixture.clientID, fixture.hostSession, "/memory", "") {
		t.Fatal("receipt was rejected")
	}
	select {
	case value := <-result:
		if value.Status != host_api.StatusSuccess || value.Error != nil {
			t.Fatalf("host API failed: %+v", value)
		}
		if _, err := confirmedNavigationOutput(value, "/memory"); err != nil {
			t.Fatalf("receipt invalid: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("host API did not return confirmed receipt")
	}
}

func TestNavigationHostCommandRejectsMissingOrForgedReceipt(t *testing.T) {
	cases := []host_api.CallResult{
		{Status: host_api.StatusSuccess},
		{Status: host_api.StatusSuccess, Output: json.RawMessage(`{"ok":true,"target":"/memory"}`)},
		{Status: host_api.StatusSuccess, Output: json.RawMessage(`{"ok":true,"receipt":{"requestId":"r","deviceId":"d","hostClientId":"c","hostSessionId":"s","route":"/wrong"}}`)},
	}
	for _, result := range cases {
		if _, err := confirmedNavigationOutput(result, "/memory"); err == nil {
			t.Fatalf("accepted unverified result: %+v", result)
		}
	}
	original := &host_api.Error{Code: "UPSTREAM", Message: "original error", Detail: "original detail"}
	_, err := confirmedNavigationOutput(host_api.CallResult{Status: host_api.StatusFailed, Error: original}, "/memory")
	if !errors.Is(err, original) || !strings.Contains(err.Error(), "original error") || !strings.Contains(err.Error(), "original detail") {
		t.Fatalf("error chain lost: %v", err)
	}
}
