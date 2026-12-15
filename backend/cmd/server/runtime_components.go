package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/u-ai/backend/config"
	"github.com/u-ai/backend/internal/browser"
	"github.com/u-ai/backend/internal/runtimehost"
	"github.com/u-ai/backend/internal/runtimeorchestrator"
	"github.com/u-ai/backend/internal/runtimeprofile"
	amitialog "log"
)

var (
	profilesAll = []runtimeprofile.Profile{
		runtimeprofile.ProfileLocal,
		runtimeprofile.ProfileCloudCore,
		runtimeprofile.ProfileDeviceAgent,
	}
	profilesCore = []runtimeprofile.Profile{
		runtimeprofile.ProfileLocal,
		runtimeprofile.ProfileCloudCore,
	}
	profilesCloudCore = []runtimeprofile.Profile{
		runtimeprofile.ProfileCloudCore,
	}
	profilesLocalOnly = []runtimeprofile.Profile{
		runtimeprofile.ProfileLocal,
	}
	profilesDeviceLocal = []runtimeprofile.Profile{
		runtimeprofile.ProfileLocal,
		runtimeprofile.ProfileDeviceAgent,
	}
)

type sqliteComponent struct {
	db *sql.DB
}

func (c *sqliteComponent) Descriptor() runtimeorchestrator.ComponentDescriptor {
	return runtimeorchestrator.ComponentDescriptor{
		ID:           runtimeorchestrator.ComponentSQLite,
		Phase:        runtimeorchestrator.PhaseInfrastructure,
		Enabled:      true,
		Required:     true,
		Capabilities: []string{"storage.relational"},
		Profiles:     profilesAll,
	}
}

func (c *sqliteComponent) Start(ctx context.Context) error {
	return c.db.PingContext(ctx)
}

func (c *sqliteComponent) Ready(ctx context.Context) error {
	hctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return c.db.PingContext(hctx)
}

func (c *sqliteComponent) Stop(ctx context.Context) error {
	return nil
}

type extensionKernelComponent struct {
	services *AppServices
	mu       sync.Mutex
	started  bool
	stopped  bool
}

func newExtensionKernelComponent(services *AppServices) *extensionKernelComponent {
	return &extensionKernelComponent{services: services}
}

func (c *extensionKernelComponent) Descriptor() runtimeorchestrator.ComponentDescriptor {
	return runtimeorchestrator.ComponentDescriptor{
		ID:           runtimeorchestrator.ComponentExtensionKernel,
		Phase:        runtimeorchestrator.PhaseApplication,
		Enabled:      true,
		Required:     true,
		Dependencies: []runtimeorchestrator.ComponentID{runtimeorchestrator.ComponentSQLite},
		Capabilities: []string{"extension.kernel"},
		Profiles:     profilesAll,
	}
}

func (c *extensionKernelComponent) Start(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.started {
		return nil
	}
	svc := c.services
	if svc == nil || svc.KernelContainer == nil {
		return fmt.Errorf("kernel container not initialized")
	}
	container := svc.KernelContainer
	policy := svc.RuntimePolicy
	if policy.DurableEvents && container.EventService != nil {
		if err := container.EventService.Start(ctx); err != nil {
			return fmt.Errorf("event service: %w", err)
		}
	}
	if policy.TaskRuntime && container.ScheduleService != nil {
		if err := container.ScheduleService.Start(ctx); err != nil {
			if policy.DurableEvents && container.EventService != nil {
				container.EventService.Stop()
			}
			return fmt.Errorf("schedule service: %w", err)
		}
	}
	if container.ArtifactMaintenance != nil {
		if err := container.ArtifactMaintenance.Start(ctx); err != nil {
			if policy.TaskRuntime && container.ScheduleService != nil {
				container.ScheduleService.Shutdown(ctx)
			}
			if policy.DurableEvents && container.EventService != nil {
				container.EventService.Stop()
			}
			return fmt.Errorf("artifact maintenance: %w", err)
		}
	}
	c.started = true
	return nil
}

func (c *extensionKernelComponent) Ready(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.services == nil || c.services.KernelContainer == nil {
		return fmt.Errorf("kernel container not initialized")
	}
	container := c.services.KernelContainer
	policy := c.services.RuntimePolicy
	if policy.DurableEvents && container.EventService == nil {
		return fmt.Errorf("event service not ready")
	}
	if policy.TaskRuntime && container.ScheduleService == nil {
		return fmt.Errorf("schedule service not ready")
	}
	if container.ArtifactMaintenance == nil {
		return fmt.Errorf("artifact maintenance not ready")
	}
	return nil
}

func (c *extensionKernelComponent) Stop(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.stopped {
		return nil
	}
	svc := c.services
	if svc != nil && svc.KernelContainer != nil {
		if err := svc.KernelContainer.Close(); err != nil {
			return fmt.Errorf("close extension kernel: %w", err)
		}
	}
	if svc != nil && svc.Extension != nil {
		if err := svc.Extension.Close(ctx); err != nil {
			amitialog.Printf("[original-error] %v", err)
		}
	}
	c.stopped = true
	return nil
}

func reconcileIndependentRecovery(ctx context.Context, workers, parents func(context.Context) error) error {
	var failures []error
	if workers != nil {
		if err := workers(ctx); err != nil {
			failures = append(failures, err)
		}
	}
	if parents != nil && ctx.Err() == nil {
		if err := parents(ctx); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

type taskRuntimeComponent struct {
	services        *AppServices
	mu              sync.Mutex
	started         bool
	enabled         bool
	taskHostEnabled bool
	reconcileCancel context.CancelFunc
	reconcileDone   chan struct{}
	parentRecovery  *parentTurnRecoveryRuntime
}

func newTaskRuntimeComponent(services *AppServices) *taskRuntimeComponent {
	taskHostEnabled := config.AppCfg.Components.TaskHost.Enabled
	return &taskRuntimeComponent{
		services:        services,
		enabled:         taskHostEnabled || (services != nil && services.UnifiedEntry != nil),
		taskHostEnabled: taskHostEnabled,
	}
}

func (c *taskRuntimeComponent) Descriptor() runtimeorchestrator.ComponentDescriptor {
	capabilities := []string{"interaction.parent_recovery"}
	if c.taskHostEnabled {
		capabilities = append(capabilities, "task.runtime")
	}
	return runtimeorchestrator.ComponentDescriptor{
		ID:           runtimeorchestrator.ComponentTaskRuntime,
		Phase:        runtimeorchestrator.PhaseApplication,
		Enabled:      c.enabled,
		Required:     false,
		Dependencies: []runtimeorchestrator.ComponentID{runtimeorchestrator.ComponentExtensionKernel},
		Capabilities: capabilities,
		Profiles:     profilesAll,
	}
}

func (c *taskRuntimeComponent) Start(ctx context.Context) error {
	c.mu.Lock()
	if c.started {
		c.mu.Unlock()
		return nil
	}
	svc := c.services
	if svc == nil || svc.KernelContainer == nil {
		c.mu.Unlock()
		return fmt.Errorf("task runtime container not available")
	}
	if c.taskHostEnabled {
		if svc.KernelContainer.TaskRuntimeService == nil {
			c.mu.Unlock()
			return fmt.Errorf("task runtime service not available")
		}
		if err := svc.KernelContainer.TaskRuntimeService.StartupRecovery(ctx); err != nil {
			c.mu.Unlock()
			return fmt.Errorf("task recovery: %w", err)
		}
		svc.KernelContainer.TaskRuntimeService.Start(ctx)
	}
	var watchCtx context.Context
	var watchDone chan struct{}
	if svc.UnifiedEntry != nil {
		var cancel context.CancelFunc
		watchCtx, cancel = context.WithCancel(context.Background())
		watchDone = make(chan struct{})
		c.reconcileCancel = cancel
		c.reconcileDone = watchDone
		c.parentRecovery = newParentTurnRecoveryRuntime()
	}
	parentRecovery := c.parentRecovery
	c.started = true
	c.mu.Unlock()
	if watchDone != nil {
		go func() {
			defer close(watchDone)
			runMultiAgentReconciliation(watchCtx, 4*time.Second, func(reconcileCtx context.Context) error {
				if svc.UnifiedEntry == nil || !svc.UnifiedEntry.IsReady() {
					return nil
				}
				return reconcileIndependentRecovery(reconcileCtx,
					func(ctx context.Context) error {
						if svc.MultiAgentCoordinator == nil {
							return nil
						}
						return svc.MultiAgentCoordinator.ReconcilePendingCoordinations(ctx)
					},
					func(ctx context.Context) error {
						return parentRecovery.Scan(ctx, watchCtx, svc)
					},
				)
			})
		}()
	}
	return nil
}

func (c *taskRuntimeComponent) Ready(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	svc := c.services
	if svc == nil || svc.KernelContainer == nil {
		return fmt.Errorf("task runtime container not ready")
	}
	if c.taskHostEnabled && svc.KernelContainer.TaskRuntimeService == nil {
		return fmt.Errorf("task runtime not ready")
	}
	return nil
}

func (c *taskRuntimeComponent) Stop(ctx context.Context) error {
	c.mu.Lock()
	svc := c.services
	cancel, done := c.reconcileCancel, c.reconcileDone
	recovery := c.parentRecovery
	c.reconcileCancel, c.reconcileDone = nil, nil
	c.parentRecovery = nil
	c.started = false
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		select {
		case <-done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if recovery != nil {
		if err := recovery.Wait(ctx); err != nil {
			return fmt.Errorf("parent turn recovery shutdown: %w", err)
		}
	}
	if svc == nil || svc.KernelContainer == nil {
		return nil
	}
	if svc.MultiAgentCoordinator != nil {
		if err := svc.MultiAgentCoordinator.Shutdown(ctx); err != nil {
			return fmt.Errorf("multi_agent shutdown: %w", err)
		}
	}
	if c.taskHostEnabled && svc.KernelContainer.TaskRuntimeService != nil {
		svc.KernelContainer.TaskRuntimeService.Shutdown(ctx)
	}
	return nil
}

type browserComponent struct {
	services *AppServices
	host     runtimehost.RuntimeHost
	mu       sync.Mutex
	started  bool
	enabled  bool
}

func newBrowserComponent(services *AppServices, host runtimehost.RuntimeHost) *browserComponent {
	return &browserComponent{
		services: services,
		host:     host,
		enabled:  config.AppCfg != nil && config.AppCfg.Providers.Browser.Enabled,
	}
}

func (c *browserComponent) Descriptor() runtimeorchestrator.ComponentDescriptor {
	return runtimeorchestrator.ComponentDescriptor{
		ID:           runtimeorchestrator.ComponentBrowser,
		Phase:        runtimeorchestrator.PhaseApplication,
		Enabled:      c.enabled,
		Required:     false,
		Dependencies: []runtimeorchestrator.ComponentID{runtimeorchestrator.ComponentExtensionKernel},
		Capabilities: []string{"browser.runtime"},
		Profiles:     profilesLocalOnly,
	}
}

func (c *browserComponent) Start(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.started || !c.enabled {
		return nil
	}
	svc := c.services
	if svc == nil || svc.Browser == nil {
		return nil
	}
	info, err := svc.Browser.Runtime().Start(ctx)
	if err != nil {
		return fmt.Errorf("start browser: %w", err)
	}
	if info == nil {
		return fmt.Errorf("start browser: nil runtime info")
	}
	c.started = true
	return nil
}

func (c *browserComponent) Ready(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.enabled {
		return nil
	}
	svc := c.services
	if svc == nil || svc.Browser == nil {
		return nil
	}
	health := svc.Browser.Runtime().Health(ctx)
	if health != browser.BrowserHealthHealthy {
		return fmt.Errorf("browser runtime not healthy: %s", string(health))
	}
	return nil
}

func (c *browserComponent) Stop(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.started {
		return nil
	}
	if err := svcStopBrowser(c.services); err != nil {
		return fmt.Errorf("stop browser: %w", err)
	}
	c.started = false
	return nil
}

func svcStopBrowser(services *AppServices) error {
	if services == nil || services.Browser == nil {
		return nil
	}
	return services.Browser.Runtime().Stop(context.Background())
}
