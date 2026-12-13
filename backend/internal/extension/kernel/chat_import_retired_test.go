package kernel

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/host_api"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	"github.com/u-ai/backend/internal/extension/kernel/providerrouter"
	"github.com/u-ai/backend/internal/extension/kernel/runtime_supervisor"
)

// TestChatImportCapabilityFullyRetired 是 R11-03 内核侧负向验收：旧 chat.import
// 能力不得再出现在宿主能力目录、能力矩阵或共享服务图中，旧方法调用必须明确不支持
// 且不产生任何导入副作用。
func TestChatImportCapabilityFullyRetired(t *testing.T) {
	for _, method := range host_api.AllRegisteredMethods() {
		if method == "host.import.execute" {
			t.Fatalf("host.import.execute 不得再注册为宿主能力：%s", method)
		}
	}
	for _, entry := range host_api.CapabilityMatrix {
		if entry.Route == "host.import.execute" || entry.Name == "Conversation Import" {
			t.Fatalf("能力矩阵不得保留聊天导入条目：%+v", entry)
		}
	}

	gateway := host_api.NewDefaultGateway()
	gateway.SetPermissionChecker(host_api.PermissionCheckerFunc(func(context.Context, runtime_supervisor.RuntimeIdentity, []host_api.PermissionRequirement) error {
		return nil
	}))
	gateway.SetScopeChecker(host_api.ScopeCheckerFunc(func(context.Context, runtime_supervisor.RuntimeIdentity, string, host_api.ScopePolicy) error {
		return nil
	}))
	if err := setupDefaultHostAPIRoutes(gateway, HostAPIRouteDeps{}); err != nil {
		t.Fatalf("setup host api routes: %v", err)
	}
	result := gateway.Call(context.Background(), host_api.CallRequest{
		CallID: "import-retired-1",
		RuntimeIdentity: runtime_supervisor.RuntimeIdentity{
			InstanceID:  "runtime-1",
			ExtensionID: "com.amitia/any",
		},
		Method: "host.import.execute",
		Input:  json.RawMessage(`{"operation":"parse","input":{}}`),
	})
	if result.Status != host_api.StatusFailed || result.Error == nil || result.Error.Code != host_api.ErrorCodeMethodNotFound {
		t.Fatalf("旧导入方法必须明确不支持：status=%s error=%+v", result.Status, result.Error)
	}
	if len(result.Output) != 0 {
		t.Fatalf("不支持的方法不得伪造成功输出：%s", string(result.Output))
	}

	catalog := plugincontract.NewServiceCatalog()
	if err := providerrouter.RegisterMemoryCoreServices(catalog); err != nil {
		t.Fatalf("register memory core services: %v", err)
	}
	router, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		GraphProvider: func(context.Context) (plugincontract.ServiceGraphRequest, error) {
			return catalog.GraphRequest(), nil
		},
		GraphRevision: func(context.Context) uint64 { return catalog.Revision() },
		Invoker:       retiredTestInvoker{},
	})
	if err != nil {
		t.Fatalf("new router: %v", err)
	}
	if router.Routable(context.Background(), "chat.import") {
		t.Fatal("chat.import 不得被 Core 自动补建为可路由服务")
	}
}

type retiredTestInvoker struct{}

func (retiredTestInvoker) Invoke(context.Context, providerrouter.InvokeRequest) (providerrouter.InvokeResult, error) {
	return providerrouter.InvokeResult{}, nil
}
