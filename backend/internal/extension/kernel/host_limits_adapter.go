package kernel

import (
	"context"

	"github.com/u-ai/backend/internal/extension/kernel/execution"
	"github.com/u-ai/backend/internal/extension/kernel/runtime_supervisor"
)

// hostLimitsFromSupervisor adapts supervisor instance specs to the execution
// resolver's host-limits port, so declared runtime limits become visible to
// resource quota decisions instead of being write-only fields.
type hostLimitsFromSupervisor struct {
	supervisor *runtime_supervisor.DefaultSupervisor
}

func (a hostLimitsFromSupervisor) HostLimitsFor(ctx context.Context, extensionID string, moduleID string) (execution.EffectiveHostLimits, bool) {
	if a.supervisor == nil || extensionID == "" {
		return execution.EffectiveHostLimits{}, false
	}
	snapshots := a.supervisor.SnapshotByExtension(ctx, extensionID, moduleID)
	if len(snapshots) == 0 {
		return execution.EffectiveHostLimits{}, false
	}
	first := snapshots[0]
	return execution.EffectiveHostLimits{
		MaxMemoryBytes: first.Limits.MaxMemoryBytes,
		MaxCPUPercent:  first.Limits.MaxCPUPercent,
	}, true
}
