//go:build rsi_trust

package plugincontract

import (
	"errors"
	"strings"
	"testing"
)

func rsiTrustProvider(providerID, pluginID, serviceID, version string, priority int) ServiceDescriptor {
	return ServiceDescriptor{
		ProviderID: providerID,
		Module:     ModuleRef{PluginID: pluginID, ModuleID: "main"},
		ServiceID:  serviceID,
		Version:    version,
		Scopes:     []ServiceScope{ServiceScopeGlobal},
		Placement:  ServicePlacementDevice,
		Priority:   priority,
	}
}

func rsiTrustBinding() ServiceBinding {
	official := rsiTrustProvider("official-workspace-service", "com.amitia/workspace", "workspace.files", "1.0.0", 100)
	thirdParty := rsiTrustProvider("third-party-workspace-service", "com.example/workspace-pro", "workspace.files", "1.1.0", 300)
	return ServiceBinding{ServiceID: "workspace.files", Providers: []ServiceDescriptor{thirdParty, official}}
}

func rsiTrustCatalog() ServiceTrustCatalog {
	return NewServiceTrustCatalog(
		ProviderTrustRecord{ProviderID: "official-workspace-service", Trust: TrustOfficial},
		ProviderTrustRecord{ProviderID: "third-party-workspace-service", Trust: TrustUserTrusted},
	)
}

func TestRSITrustOrderRejectsUnapprovedThirdPartyReplacement(t *testing.T) {
	err := ValidateProviderTrustOrder(rsiTrustBinding(), rsiTrustCatalog(), nil)
	if err == nil {
		t.Fatalf("未携带 approval token 的第三方覆盖必须被拒绝")
	}
	if !errors.Is(err, ErrServiceTrustOrder) {
		t.Fatalf("错误链必须保留 ErrServiceTrustOrder，实际 %v", err)
	}
	message := err.Error()
	for _, fragment := range []string{
		"workspace.files",
		"third-party-workspace-service(priority=300 trust=user_trusted)",
		"official-workspace-service(priority=100 trust=official)",
	} {
		if !strings.Contains(message, fragment) {
			t.Fatalf("错误原文必须保留两侧原始取值 %q，实际 %q", fragment, message)
		}
	}
}

func TestRSITrustOrderRespectsExplicitApproval(t *testing.T) {
	approval := &ServiceTrustApproval{Token: "approval:service.priority.override", Actor: "user:owner", Reason: "显式同意用第三方工作区服务替换官方实现"}
	if err := ValidateProviderTrustOrder(rsiTrustBinding(), rsiTrustCatalog(), approval); err != nil {
		t.Fatalf("显式 approval token 必须放行，实际 %v", err)
	}
	blank := &ServiceTrustApproval{Token: "   ", Actor: "user:owner"}
	if err := ValidateProviderTrustOrder(rsiTrustBinding(), rsiTrustCatalog(), blank); err == nil {
		t.Fatalf("空白 approval token 不得视为显式审批")
	}
}

func TestRSITrustOrderAllowsOfficialOverOfficial(t *testing.T) {
	officialWinner := rsiTrustProvider("official-workspace-service-v2", "com.amitia/workspace", "workspace.files", "1.2.0", 300)
	officialShadowed := rsiTrustProvider("official-workspace-service", "com.amitia/workspace", "workspace.files", "1.0.0", 100)
	catalog := NewServiceTrustCatalog(
		ProviderTrustRecord{ProviderID: "official-workspace-service-v2", Trust: TrustOfficial},
		ProviderTrustRecord{ProviderID: "official-workspace-service", Trust: TrustOfficial},
	)
	binding := ServiceBinding{ServiceID: "workspace.files", Providers: []ServiceDescriptor{officialWinner, officialShadowed}}
	if err := ValidateProviderTrustOrder(binding, catalog, nil); err != nil {
		t.Fatalf("同信任等级之间不存在降级覆盖，必须放行，实际 %v", err)
	}
}

func TestRSITrustOrderRejectsUnregisteredTrust(t *testing.T) {
	catalog := NewServiceTrustCatalog(ProviderTrustRecord{ProviderID: "official-workspace-service", Trust: TrustOfficial})
	err := ValidateProviderTrustOrder(rsiTrustBinding(), catalog, nil)
	if err == nil {
		t.Fatalf("信任目录未登记第三方 Provider 时必须拒绝而不是默认放行")
	}
	if !errors.Is(err, ErrServiceTrustOrderUnknown) {
		t.Fatalf("错误链必须保留 ErrServiceTrustOrderUnknown，实际 %v", err)
	}
	if !strings.Contains(err.Error(), "third-party-workspace-service") || !strings.Contains(err.Error(), "priority=300") {
		t.Fatalf("错误原文必须保留被拒 Provider 与原始 priority，实际 %q", err.Error())
	}
}

func TestRSITrustOrderProductionDefaultUnchanged(t *testing.T) {
	binding := rsiTrustBinding()
	resolution := (ServiceGraphResolver{}).Resolve(ServiceGraphRequest{
		Providers: append([]ServiceDescriptor(nil), binding.Providers...),
		Consumers: []ServiceConsumer{{
			Module:       ModuleRef{PluginID: "com.example/consumer", ModuleID: "main"},
			Requirements: []ServiceRequirement{{ServiceID: "workspace.files", VersionRange: "^1.0.0"}},
		}},
	})
	if !resolution.Valid() {
		t.Fatalf("生产解析路径不得因新增守卫产生图问题：%+v", resolution.Issues)
	}
	selected := resolution.Graph.Bindings["com.example/consumer/main"]
	if len(selected) != 1 || len(selected[0].Providers) != 1 {
		t.Fatalf("预期单绑定单 Provider，实际 %+v", selected)
	}
	if selected[0].Providers[0].ProviderID != "third-party-workspace-service" {
		t.Fatalf("默认（守卫未接入）时生产行为必须保持优先级优先，实际选中 %s", selected[0].Providers[0].ProviderID)
	}
}
