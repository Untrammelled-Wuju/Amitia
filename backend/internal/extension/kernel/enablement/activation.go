package enablement

import (
	"context"
	"errors"
	"fmt"
	"sort"
)

// TriggerKind 标识按需激活需求的来源。
type TriggerKind string

const (
	TriggerEvent    TriggerKind = "event"
	TriggerTask     TriggerKind = "task"
	TriggerPage     TriggerKind = "page"
	TriggerExplicit TriggerKind = "explicit"
)

func AllTriggerKinds() []TriggerKind {
	return []TriggerKind{TriggerEvent, TriggerTask, TriggerPage, TriggerExplicit}
}

func (t TriggerKind) Valid() bool {
	for _, candidate := range AllTriggerKinds() {
		if candidate == t {
			return true
		}
	}
	return false
}

func (t TriggerKind) String() string {
	return string(t)
}

// ExtensionActivator 是事件/任务/页面生产者的按需激活端口。
type ExtensionActivator interface {
	EnsureActivated(ctx context.Context, pluginID string, trigger TriggerKind) (RuntimeHandle, error)
}

var _ ExtensionActivator = (*Installer)(nil)

// EnsureActivated 按触发来源确保宿主就绪：已激活复用句柄，已启用冷启动一次。
func (i *Installer) EnsureActivated(ctx context.Context, pluginID string, trigger TriggerKind) (RuntimeHandle, error) {
	if i == nil {
		return nil, fmt.Errorf("%w: installer is nil", ErrInstallerState)
	}
	if !trigger.Valid() {
		return nil, fmt.Errorf("%w: invalid activation trigger %q", ErrExecuteInvalid, trigger)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	_, handle, err := i.ensureRuntimeTriggered(ctx, pluginID, trigger)
	if err != nil {
		return nil, err
	}
	i.noteActivity(pluginID)
	return handle, nil
}

// ensureRuntimeTriggered 与 Execute 共用同一冷启动状态机，仅触发来源不同。
func (i *Installer) ensureRuntimeTriggered(ctx context.Context, pluginID string, trigger TriggerKind) (bool, RuntimeHandle, error) {
	i.mu.Lock()
	machine, err := i.machineFor(pluginID)
	if err != nil {
		i.mu.Unlock()
		return false, nil, err
	}
	state := machine.State()
	switch state {
	case LifecycleActivated, LifecycleWarm, LifecycleRunning:
		handle, ok := i.handles[pluginID]
		if ok {
			i.mu.Unlock()
			return false, handle, nil
		}
		flight := i.activations[pluginID]
		i.mu.Unlock()
		if flight == nil {
			return false, nil, fmt.Errorf("%w: %s is %s without a runtime", ErrExecuteDenied, pluginID, state)
		}
		_, handle, err := waitActivation(ctx, pluginID, flight)
		return false, handle, err
	case LifecycleEnabled:
	default:
		i.mu.Unlock()
		return false, nil, fmt.Errorf("%w: %s is %s", ErrExecuteDenied, pluginID, state)
	}
	metadata, ok := i.index.entry(pluginID)
	if !ok {
		i.mu.Unlock()
		return false, nil, fmt.Errorf("%w: %s metadata missing", ErrInstallerState, pluginID)
	}
	if i.spawner == nil {
		i.mu.Unlock()
		return false, nil, fmt.Errorf("%w: no runtime spawner", ErrInstallerState)
	}
	if _, err := machine.Apply(ctx, EventActivate, machine.Epoch()+1); err != nil {
		i.mu.Unlock()
		return false, nil, err
	}
	flight := &activationFlight{done: make(chan struct{})}
	i.activations[pluginID] = flight
	i.mu.Unlock()

	handle, spawnErr := i.spawner.Spawn(ctx, metadata)
	i.mu.Lock()
	if spawnErr == nil {
		i.handles[pluginID] = handle
		i.spawns++
		i.triggers[pluginID] = trigger
	}
	flight.handle = handle
	flight.err = spawnErr
	delete(i.activations, pluginID)
	close(flight.done)
	i.mu.Unlock()
	if spawnErr != nil {
		i.rollbackActivated(pluginID, machine)
		if errors.Is(spawnErr, context.DeadlineExceeded) {
			return false, nil, fmt.Errorf("%w: %w", ErrActivationTimeout, spawnErr)
		}
		return false, nil, fmt.Errorf("%w: %w", ErrExecuteFailed, spawnErr)
	}
	return true, handle, nil
}

func (i *Installer) noteActivity(pluginID string) {
	if i == nil || pluginID == "" {
		return
	}
	if i.activity != nil {
		i.activity(pluginID)
	}
}

func (i *Installer) TriggerOf(pluginID string) TriggerKind {
	if i == nil {
		return ""
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.triggers[pluginID]
}

// SetResident 显式登记/解除常驻插件，空闲回收跳过常驻项。
func (i *Installer) SetResident(pluginID string, resident bool) {
	if i == nil || pluginID == "" {
		return
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if resident {
		i.residents[pluginID] = true
		return
	}
	delete(i.residents, pluginID)
}

func (i *Installer) Resident(pluginID string) bool {
	if i == nil {
		return false
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.residents[pluginID]
}

func (i *Installer) ResidentIDs() []string {
	if i == nil {
		return nil
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	ids := make([]string, 0, len(i.residents))
	for id := range i.residents {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}
