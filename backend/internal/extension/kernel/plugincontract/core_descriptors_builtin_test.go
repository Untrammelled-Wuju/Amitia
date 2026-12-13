package plugincontract

import (
	"sort"
	"strings"
	"testing"
)

// TestDefaultCoreDescriptorCatalogPinsWiredBuiltinCore 固定 builtin.core 契约目录
// 的服务集合：只有真实声明为内置描述符的 memory.search 可登记，memory.graph /
// memory.timeline 继续保持 NoBuiltin（其 Core 保底位于 business.Engine 内部，
// 共享服务图只登记可替换占位，不占用唯一 descriptor 位置）。
func TestDefaultCoreDescriptorCatalogPinsWiredBuiltinCore(t *testing.T) {
	catalog, err := DefaultCoreDescriptorCatalog()
	if err != nil {
		t.Fatalf("build default core catalog: %v", err)
	}
	got := make([]string, 0, len(catalog.Entries))
	for _, entry := range catalog.Entries {
		got = append(got, entry.ServiceID)
	}
	sort.Strings(got)
	want := []string{CoreMemorySearchServiceID}
	if len(got) != len(want) {
		t.Fatalf("builtin core service ids = %v, want %v", got, want)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("builtin core service ids = %v, want %v", got, want)
		}
	}
	for _, serviceID := range []string{"memory.graph", "memory.timeline"} {
		if _, found := catalog.Find(serviceID); found {
			t.Fatalf("service %s 必须保持 NoBuiltin，不得占用内置描述符位置", serviceID)
		}
	}
}

// TestCoreDescriptorCatalogExcludesRetiredCapabilities 是 R11-02 的退役负向守卫：
// 已取消能力（聊天导入 B45、独立时间锚点 T01-06、消息频率控制）不得因为历史覆盖
// 指标重新注册进 builtin 契约目录。
func TestCoreDescriptorCatalogExcludesRetiredCapabilities(t *testing.T) {
	catalog, err := DefaultCoreDescriptorCatalog()
	if err != nil {
		t.Fatalf("build default core catalog: %v", err)
	}
	retiredServiceIDs := []string{"chat.import"}
	retiredPrefixes := []string{"anchor", "temporal.", "frequency"}
	for _, entry := range catalog.Entries {
		if strings.TrimSpace(entry.ServiceID) == "" {
			t.Fatalf("empty service id in core catalog")
		}
		for _, retired := range retiredServiceIDs {
			if entry.ServiceID == retired {
				t.Fatalf("retired service %q 不得重新登记", retired)
			}
			if entry.CapabilityID == "builtin/"+CoreProviderModuleID+"/"+retired {
				t.Fatalf("retired capability for %q 不得重新登记", retired)
			}
		}
		for _, prefix := range retiredPrefixes {
			if strings.HasPrefix(entry.ServiceID, prefix) {
				t.Fatalf("service %q 使用已退役能力前缀 %q", entry.ServiceID, prefix)
			}
		}
		for _, tag := range entry.Descriptor.Tags {
			if tag == "import" || tag == "anchor" {
				t.Fatalf("service %q 携带已退役标签 %q", entry.ServiceID, tag)
			}
		}
		summary := strings.ToLower(entry.Descriptor.Summary)
		if strings.Contains(summary, "import") || strings.Contains(summary, "anchor") {
			t.Fatalf("service %q 描述仍引用已退役能力: %q", entry.ServiceID, entry.Descriptor.Summary)
		}
	}
}
