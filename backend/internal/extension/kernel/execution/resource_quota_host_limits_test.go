package execution

import (
	"context"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
)

type fakeHostLimits struct {
	mem int64
	cpu float64
	ok  bool
}

func (f fakeHostLimits) HostLimitsFor(_ context.Context, _ string, _ string) (EffectiveHostLimits, bool) {
	return EffectiveHostLimits{MaxMemoryBytes: f.mem, MaxCPUPercent: f.cpu}, f.ok
}

func TestResolverIncludesSupervisorDeclaredLimits(t *testing.T) {
	resolver := NewDefaultResourceLimitResolver(&fakeRuntimeCaps{}, &fakeProcessManager{})
	resolver.SetHostLimitsProvider(fakeHostLimits{mem: 256 << 20, cpu: 40, ok: true})

	tool := capability.ToolDefinition{ID: "test/host-limits", Runtime: capability.RuntimeBinding{RuntimeType: capability.RuntimeTypeTrustedService}}
	limits, err := resolver.Resolve(context.Background(), tool, capability.ToolInvocationContext{ExtensionID: "ext-1", ModuleID: "mod-1"})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	var sawMemory, sawCPU bool
	for _, limit := range limits.Limits {
		if limit.Source != capability.ResourceLimitSourceRuntimeSupervisor {
			continue
		}
		if limit.Mode != capability.ResourceEnforcementDeclaredOnly {
			t.Fatalf("host limits must stay declared-only: %+v", limit)
		}
		switch limit.Dimension {
		case capability.ResourceMemoryBytes:
			sawMemory = limit.Limit == 256<<20
		case capability.ResourceCPUPercent:
			sawCPU = limit.Limit == 40
		}
	}
	if !sawMemory || !sawCPU {
		t.Fatalf("host limits missing from effective set: %+v", limits.Limits)
	}

	withoutExtension, err := resolver.Resolve(context.Background(), tool, capability.ToolInvocationContext{})
	if err != nil {
		t.Fatalf("resolve without extension: %v", err)
	}
	for _, limit := range withoutExtension.Limits {
		if limit.Source == capability.ResourceLimitSourceRuntimeSupervisor {
			t.Fatal("host limits must not be emitted without an extension identity")
		}
	}
}
