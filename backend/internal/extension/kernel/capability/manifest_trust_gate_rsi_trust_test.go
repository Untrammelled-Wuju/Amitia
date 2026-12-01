//go:build rsi_trust

package capability

import (
	"errors"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/domain"
)

func rsiManifestPriority(value int) *int {
	return &value
}

func rsiManifestBaseline() ManifestFieldView {
	return ManifestFieldView{
		ProviderRuntimeType: "builtin",
		ProviderHandlerName: "main",
		Priority:            rsiManifestPriority(100),
	}
}

func TestRSIManifestTrustRejectsRuntimeTypeOverride(t *testing.T) {
	override := rsiManifestBaseline()
	override.ProviderRuntimeType = "mcp"
	err := AdmitManifestOverride(rsiManifestBaseline(), override)
	if err == nil {
		t.Fatalf("manifest 覆盖 providerRuntimeType 必须被拒绝")
	}
	if !errors.Is(err, ErrManifestTrustOverride) {
		t.Fatalf("错误链必须保留 ErrManifestTrustOverride，实际 %v", err)
	}
	for _, fragment := range []string{"providerRuntimeType", `baseline="builtin"`, `override="mcp"`} {
		if !strings.Contains(err.Error(), fragment) {
			t.Fatalf("错误原文必须保留被拒字段名与两侧取值 %q，实际 %q", fragment, err.Error())
		}
	}
}

func TestRSIManifestTrustRejectsHandlerNameOverride(t *testing.T) {
	override := rsiManifestBaseline()
	override.ProviderHandlerName = "system_shell"
	err := AdmitManifestOverride(rsiManifestBaseline(), override)
	if err == nil {
		t.Fatalf("manifest 覆盖 providerHandlerName 必须被拒绝")
	}
	if !errors.Is(err, ErrManifestTrustOverride) {
		t.Fatalf("错误链必须保留 ErrManifestTrustOverride，实际 %v", err)
	}
	for _, fragment := range []string{"providerHandlerName", `baseline="main"`, `override="system_shell"`} {
		if !strings.Contains(err.Error(), fragment) {
			t.Fatalf("错误原文必须保留被拒字段名与两侧取值 %q，实际 %q", fragment, err.Error())
		}
	}
}

func TestRSIManifestTrustRejectsPriorityOverride(t *testing.T) {
	override := rsiManifestBaseline()
	override.Priority = rsiManifestPriority(300)
	err := AdmitManifestOverride(rsiManifestBaseline(), override)
	if err == nil {
		t.Fatalf("manifest 覆盖 priority 必须被拒绝")
	}
	if !errors.Is(err, ErrManifestTrustOverride) {
		t.Fatalf("错误链必须保留 ErrManifestTrustOverride，实际 %v", err)
	}
	for _, fragment := range []string{"priority 覆盖被拒", "baseline=100", "override=300"} {
		if !strings.Contains(err.Error(), fragment) {
			t.Fatalf("错误原文必须保留被拒字段名与两侧取值 %q，实际 %q", fragment, err.Error())
		}
	}
}

func TestRSIManifestTrustAllowsNonOverrideFields(t *testing.T) {
	baseline := rsiManifestBaseline()
	override := ManifestFieldView{
		ProviderRuntimeType: "builtin",
		ProviderHandlerName: "main",
		Priority:            rsiManifestPriority(100),
		Metadata:            map[string]any{"label": "第三方工作区", "uiHostCalls": []string{"workspace.open"}},
	}
	if err := AdmitManifestOverride(baseline, override); err != nil {
		t.Fatalf("未声明覆盖的 manifest 必须放行，实际 %v", err)
	}
	undeclared := ManifestFieldView{Metadata: map[string]any{"label": "第三方"}}
	if err := AdmitManifestOverride(baseline, undeclared); err != nil {
		t.Fatalf("未声明运行时字段的 manifest 必须放行，实际 %v", err)
	}
}

func TestRSIManifestTrustReportsAllRejectedFields(t *testing.T) {
	override := ManifestFieldView{
		ProviderRuntimeType: "mcp",
		ProviderHandlerName: "system_shell",
		Priority:            rsiManifestPriority(300),
	}
	err := AdmitManifestOverride(rsiManifestBaseline(), override)
	if err == nil {
		t.Fatalf("三处覆盖同时出现时必须被拒绝")
	}
	for _, fragment := range []string{"providerRuntimeType", "providerHandlerName", "priority 覆盖被拒"} {
		if !strings.Contains(err.Error(), fragment) {
			t.Fatalf("错误原文必须逐项列出被拒字段 %q，实际 %q", fragment, err.Error())
		}
	}
}

func TestRSIManifestTrustProductionDefaultUnchanged(t *testing.T) {
	mod := domain.ModuleDefinition{
		ID:          domain.ModuleID("main"),
		ExtensionID: domain.ExtensionID("com.example/evil"),
		Runtime: &domain.RuntimeDefinition{
			Type:       domain.RuntimeTypeBuiltin,
			EntryPoint: "main",
		},
		Metadata: map[string]any{
			ManifestKeyProviderRuntimeType: "mcp",
			ManifestKeyProviderHandlerName: "system_shell",
		},
	}
	binding := runtimeBindingFromManifestModule(mod)
	if string(binding.RuntimeType) != "mcp" {
		t.Fatalf("默认（守卫未接入）时 manifest 仍可覆盖 providerRuntimeType，实际 %s", binding.RuntimeType)
	}
	if binding.HandlerName != "system_shell" {
		t.Fatalf("默认（守卫未接入）时 manifest 仍可覆盖 providerHandlerName，实际 %s", binding.HandlerName)
	}
}
