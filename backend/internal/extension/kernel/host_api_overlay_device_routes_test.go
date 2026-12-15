package kernel

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/domain"
	"github.com/u-ai/backend/internal/extension/kernel/host_api"
	"github.com/u-ai/backend/internal/extension/kernel/persistence/sqlite"
	"github.com/u-ai/backend/internal/extension/kernel/runtime_supervisor"
)

type recordingOverlayHost struct {
	operation string
	extension string
	payload   map[string]interface{}
	out       json.RawMessage
	err       error
}

func (h *recordingOverlayHost) Notify(ctx context.Context, extensionID string, title string, body string, severity string) error {
	return nil
}

func (h *recordingOverlayHost) Dialog(ctx context.Context, extensionID string, dialogID string, message string, buttons []string) (string, error) {
	return "", nil
}

func (h *recordingOverlayHost) PickDirectory(ctx context.Context, extensionID string, requestID string, title string, startPath string) (string, error) {
	return "", nil
}

func (h *recordingOverlayHost) Navigate(ctx context.Context, extensionID string, target string) (NavigationReceipt, error) {
	return NavigationReceipt{}, nil
}

func (h *recordingOverlayHost) Overlay(ctx context.Context, extensionID string, operation string, payload map[string]interface{}) (json.RawMessage, error) {
	h.extension = extensionID
	h.operation = operation
	h.payload = payload
	return h.out, h.err
}

type stubDeviceMeshControl struct {
	devices    []DeviceMeshDeviceDescriptor
	invokeOut  json.RawMessage
	lastExtID  string
	lastToolID string
	lastDevice string
}

func (s *stubDeviceMeshControl) ListDevices(ctx context.Context, spaceID string) ([]DeviceMeshDeviceDescriptor, error) {
	return s.devices, nil
}

func (s *stubDeviceMeshControl) InvokePlugin(ctx context.Context, spaceID, deviceID, extensionID, toolID string, input json.RawMessage) (json.RawMessage, error) {
	s.lastDevice = deviceID
	s.lastExtID = extensionID
	s.lastToolID = toolID
	return s.invokeOut, nil
}

func callOverlayDeviceRoute(t *testing.T, deps HostAPIRouteDeps, method host_api.Method, input string) host_api.CallResult {
	t.Helper()
	gateway := newConversationMessageTestGateway()
	if err := setupDefaultHostAPIRoutes(gateway, deps); err != nil {
		t.Fatalf("setup routes failed: %v", err)
	}
	return gateway.Call(context.Background(), host_api.CallRequest{
		CallID:  "call-test",
		Method:  method,
		Version: 1,
		SpaceID: "space-1",
		RuntimeIdentity: runtime_supervisor.RuntimeIdentity{
			InstanceID:  "runtime-1",
			ExtensionID: domain.ExtensionID("pub/ext"),
			ModuleID:    domain.ModuleID("main"),
		},
		Input: json.RawMessage(input),
	})
}

func TestHostAPIOverlayRoutes(t *testing.T) {
	host := &recordingOverlayHost{out: json.RawMessage(`{"overlayId":"ov-1","visible":true}`)}
	res := callOverlayDeviceRoute(t, HostAPIRouteDeps{UIHostNotifier: host}, host_api.MethodOverlayOpen, `{"overlayId":"ov-1","url":"http://127.0.0.1:5178/"}`)
	if res.Status != host_api.StatusSuccess {
		t.Fatalf("expected success, got %s (%v)", res.Status, res.Error)
	}
	if host.operation != "open" || host.extension != "pub/ext" {
		t.Fatalf("unexpected overlay dispatch: op=%s ext=%s", host.operation, host.extension)
	}

	unavail := callOverlayDeviceRoute(t, HostAPIRouteDeps{UIHostNotifier: NewDefaultUIHostNotifier()}, host_api.MethodOverlayOpen, `{"overlayId":"ov-1"}`)
	if unavail.Error == nil || unavail.Error.Code != host_api.ErrorCodeUIHostUnavailable {
		t.Fatalf("expected ui_host_unavailable, got %+v", unavail.Error)
	}
}

func TestHostAPIDeviceMeshAndDeviceStateRoutes(t *testing.T) {
	store, err := sqlite.NewStore(":memory:")
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	defer store.Close()
	if err := store.Migrate(context.Background()); err != nil {
		t.Fatalf("migrate sqlite store: %v", err)
	}

	meshHolder := &DeviceMeshControlHolder{}
	ctrl := &stubDeviceMeshControl{
		devices:   []DeviceMeshDeviceDescriptor{{DeviceID: "dev-a", Platform: "darwin", Online: true}},
		invokeOut: json.RawMessage(`{"ok":true}`),
	}
	meshHolder.Set(ctrl)
	deps := HostAPIRouteDeps{
		DeviceStateStore:  sqlite.NewExtensionDeviceStateStore(store.DB()),
		DeviceMeshControl: meshHolder,
		LocalDeviceID:     "dev-local",
	}

	listRes := callOverlayDeviceRoute(t, deps, host_api.MethodDeviceList, `{}`)
	if listRes.Status != host_api.StatusSuccess {
		t.Fatalf("device.list failed: %+v", listRes.Error)
	}

	invRes := callOverlayDeviceRoute(t, deps, host_api.MethodDevicePluginInvoke, `{"targetDeviceId":"dev-a","toolId":"ext.ping","input":{"x":1}}`)
	if invRes.Status != host_api.StatusSuccess || ctrl.lastDevice != "dev-a" || ctrl.lastToolID != "ext.ping" {
		t.Fatalf("device.plugin.invoke failed: %+v, ctrl=%+v", invRes, ctrl)
	}

	setA := callOverlayDeviceRoute(t, deps, host_api.MethodDeviceStateSet, `{"deviceId":"dev-a","stateKey":"pose","value":{"mode":"idle"}}`)
	if setA.Status != host_api.StatusSuccess {
		t.Fatalf("device.state.set dev-a failed: %+v", setA.Error)
	}
	setB := callOverlayDeviceRoute(t, deps, host_api.MethodDeviceStateSet, `{"deviceId":"dev-b","stateKey":"pose","value":{"mode":"wave"}}`)
	if setB.Status != host_api.StatusSuccess {
		t.Fatalf("device.state.set dev-b failed: %+v", setB.Error)
	}

	getA := callOverlayDeviceRoute(t, deps, host_api.MethodDeviceStateGet, `{"deviceId":"dev-a","stateKey":"pose"}`)
	if getA.Status != host_api.StatusSuccess {
		t.Fatalf("device.state.get dev-a failed: %+v", getA.Error)
	}
	var recA sqlite.ExtensionDeviceStateRecord
	if err := json.Unmarshal(getA.Output, &recA); err != nil {
		t.Fatalf("decode state record: %v", err)
	}
	if recA.DeviceID != "dev-a" || string(recA.Value) != `{"mode":"idle"}` {
		t.Fatalf("unexpected dev-a state: %+v", recA)
	}

	listStates := callOverlayDeviceRoute(t, deps, host_api.MethodDeviceStateList, `{}`)
	if listStates.Status != host_api.StatusSuccess {
		t.Fatalf("device.state.list failed: %+v", listStates.Error)
	}
	var listed struct {
		Items []sqlite.ExtensionDeviceStateRecord `json:"items"`
	}
	if err := json.Unmarshal(listStates.Output, &listed); err != nil || len(listed.Items) != 2 {
		t.Fatalf("expected 2 device-isolated state records, got %+v (%v)", listed, err)
	}
}
