package runtime_supervisor

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
)

// probeTimeout 限制单次真实宿主健康探测的最长耗时，避免挂起的宿主阻塞业务路由。
const probeTimeout = 2 * time.Second

// ProbeInstance 是一次真实探测后单个运行时实例的判定结果。
type ProbeInstance struct {
	InstanceID  string
	ExtensionID string
	ModuleID    string
	Generation  int64
	Desired     DesiredState
	Actual      ActualState
	Health      HealthStatus
	Circuit     CircuitState
	Stable      bool
	Reason      string
}

// ProbeResult 是某个运行定义下真实宿主探测的聚合结论。Healthy 只依据本次探测
// 得到的 readiness/健康/熔断状态与当前稳定 generation，注册记录本身不构成健康。
type ProbeResult struct {
	DefinitionID     DefinitionID
	Probed           int
	Healthy          bool
	Ready            bool
	CircuitOpen      bool
	StableGeneration int64
	Instances        []ProbeInstance
	// SyncError 保留探测结果同步给观察者时的原始错误（已包裹），未发生时为 nil。
	SyncError error
}

// HealthObserver 在每次真实探测完成后收到通知，用于把结果增量同步给能力注册表，
// 不支持全量重建。同步失败必须作为 error 返回，由 ProbeResult.SyncError 保留。
type HealthObserver interface {
	RuntimeProbed(ctx context.Context, result ProbeResult) error
}

// ActivationObserver 在受管实例按需启动/复用成功后被通知。它本身不产生健康
// 信号，只把「激活成功」这一事实转交给既有 Probe 观察者链，由真实探测结果
// 回填展示层健康；探测不通过时不得据此伪装 healthy。
type ActivationObserver interface {
	RuntimeActivated(ctx context.Context, result ReconcileResult)
}

// Prober 是可对指定运行定义执行真实探测的监督器。
type Prober interface {
	Probe(ctx context.Context, defID DefinitionID) ProbeResult
}

var _ Prober = (*DefaultSupervisor)(nil)

// SetHealthObserver 注册真实健康探测观察者。传 nil 清除。
func (s *DefaultSupervisor) SetHealthObserver(observer HealthObserver) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.healthObserver = observer
}

// SetActivationObserver 注册激活成功观察者。传 nil 清除。
func (s *DefaultSupervisor) SetActivationObserver(observer ActivationObserver) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.activationObserver = observer
}

// Probe 逐个探测指定运行定义下的真实宿主：直接调用 ManagedRuntime.Health，
// 并只更新该定义涉及的实例条目（增量，不触碰其他定义）。只有本次探测证明
// ready、健康且熔断未打开的最高 generation 才会成为 StableGeneration；没有任何
// 实例通过验证时 StableGeneration 为 0，Healthy 为 false。
func (s *DefaultSupervisor) Probe(ctx context.Context, defID DefinitionID) ProbeResult {
	defID = DefinitionID(strings.TrimSpace(string(defID)))
	result := ProbeResult{DefinitionID: defID}
	if s == nil {
		return result
	}

	s.mu.RLock()
	ids := append([]string(nil), s.byDefinition[defID]...)
	entries := make([]*instanceEntry, 0, len(ids))
	for _, id := range ids {
		if entry, ok := s.instances[id]; ok {
			entries = append(entries, entry)
		}
	}
	observer := s.healthObserver
	s.mu.RUnlock()

	sort.Slice(entries, func(left, right int) bool {
		if entries[left].generation != entries[right].generation {
			return entries[left].generation > entries[right].generation
		}
		return entries[left].identity.InstanceID < entries[right].identity.InstanceID
	})

	probeCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		probeCtx, cancel = context.WithTimeout(ctx, probeTimeout)
		defer cancel()
	}

	for _, entry := range entries {
		snapshot := ProbeInstance{
			InstanceID:  entry.identity.InstanceID,
			ExtensionID: string(entry.identity.ExtensionID),
			ModuleID:    string(entry.identity.ModuleID),
			Generation:  entry.generation,
			Desired:     entry.desired,
			Actual:      entry.actual,
			Health:      entry.health,
			Circuit:     entry.circuit,
		}

		runtimeImpl := entry.runtime
		if runtimeImpl != nil && entry.actual != ActualStopped && entry.actual != ActualDraining {
			report := runtimeImpl.Health(probeCtx)
			reason := strings.TrimSpace(report.Reason)
			health := report.Status
			if health == "" {
				health = HealthUnknown
			}
			if probeCtx.Err() != nil && reason == "" {
				reason = probeCtx.Err().Error()
				health = HealthUnknown
			}

			s.mu.Lock()
			entry.health = health
			entry.lastError = reason
			switch health {
			case HealthUnhealthy:
				entry.consecFails++
				s.evaluateCircuitLocked(entry)
			case HealthDegraded:
				entry.consecFails = 0
				if entry.circuit == CircuitOpen {
					entry.circuit = CircuitClosed
				}
			case HealthHealthy:
				entry.consecFails = 0
				entry.circuit = CircuitClosed
			}
			snapshot.Health = entry.health
			snapshot.Circuit = entry.circuit
			s.mu.Unlock()
		} else {
			s.mu.Lock()
			snapshot.Health = entry.health
			snapshot.Circuit = entry.circuit
			s.mu.Unlock()
		}

		if snapshot.Desired == "" {
			s.mu.RLock()
			snapshot.Desired = entry.desired
			s.mu.RUnlock()
		}
		snapshot.Reason = strings.TrimSpace(snapshot.Reason)
		if snapshot.Reason == "" {
			s.mu.RLock()
			snapshot.Reason = strings.TrimSpace(entry.lastError)
			s.mu.RUnlock()
		}
		result.Instances = append(result.Instances, snapshot)
		result.Probed++
	}

	// 稳定 generation 只取本次探测已验证 ready/健康且熔断关闭的最高 generation。
	// 探测期间可能有并发 Reconcile/Invoke 修改条目，这里重新读取一次做判定。
	s.mu.RLock()
	for _, snapshot := range result.Instances {
		entry, ok := s.instances[snapshot.InstanceID]
		if !ok {
			continue
		}
		if entry.generation != snapshot.Generation {
			snapshot.Generation = entry.generation
		}
		verified := instanceVerifiedLocked(entry)
		if verified && entry.generation > result.StableGeneration {
			result.StableGeneration = entry.generation
		}
	}
	for index := range result.Instances {
		entry, ok := s.instances[result.Instances[index].InstanceID]
		if !ok {
			continue
		}
		result.Instances[index].Stable = instanceVerifiedLocked(entry) && entry.generation == result.StableGeneration
		result.Instances[index].Actual = entry.actual
		result.Instances[index].Health = entry.health
		result.Instances[index].Circuit = entry.circuit
		result.Instances[index].Desired = entry.desired
		if result.Instances[index].Stable && result.StableGeneration > 0 {
			result.Ready = true
			if entry.circuit != CircuitOpen {
				result.Healthy = true
			}
		}
		if entry.circuit == CircuitOpen && entry.actual != ActualStopped && entry.actual != ActualDraining {
			result.CircuitOpen = true
		}
	}
	s.mu.RUnlock()

	if observer != nil {
		if err := observer.RuntimeProbed(ctx, result); err != nil {
			result.SyncError = fmt.Errorf("runtime_supervisor: health observer: %w", err)
		}
	}
	return result
}

func instanceVerifiedLocked(entry *instanceEntry) bool {
	if entry == nil {
		return false
	}
	if entry.desired != DesiredRunning && entry.desired != DesiredConnected {
		return false
	}
	if entry.actual != ActualReady && entry.actual != ActualDegraded {
		return false
	}
	if entry.health != HealthHealthy && entry.health != HealthDegraded {
		return false
	}
	if entry.circuit == CircuitOpen {
		return false
	}
	return true
}
