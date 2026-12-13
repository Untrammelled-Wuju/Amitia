package business

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/u-ai/backend/internal/continuity"
	"github.com/u-ai/backend/internal/devicemesh/coordination"
	amitialog "log"
)

func continuityRequest(scope coordination.ExecutionScope) Request {
	return Request{SpaceID: scope.SpaceID, DeviceID: scope.InitiatorDeviceID, CoreID: scope.CoreID, TargetDeviceID: scope.TargetDeviceID, RoleID: scope.RoleID, RequestID: uuid.NewString(), ExpectedScope: &scope}
}

// foregroundPreemptionRegistration 是调度侧注册的「前台让路」回调。进程内通常
// 只有一个持续事项 Worker 与一个 RSI 调度器，因此这里用进程级注册表做桥；后续
// 应把该回调下沉为 Engine 字段，由 Engine 直接持有。
type foregroundPreemptionRegistration struct {
	preempt func()
	release func()
}

var foregroundPreemptionRegistry struct {
	mu    sync.Mutex
	items []*foregroundPreemptionRegistration
}

// RegisterForegroundPreemption 注册前台开始/结束回调，返回注销函数。
func RegisterForegroundPreemption(preempt, release func()) (cancel func()) {
	if preempt == nil && release == nil {
		return func() {}
	}
	item := &foregroundPreemptionRegistration{preempt: preempt, release: release}
	foregroundPreemptionRegistry.mu.Lock()
	foregroundPreemptionRegistry.items = append(foregroundPreemptionRegistry.items, item)
	foregroundPreemptionRegistry.mu.Unlock()
	return func() {
		foregroundPreemptionRegistry.mu.Lock()
		defer foregroundPreemptionRegistry.mu.Unlock()
		for index, current := range foregroundPreemptionRegistry.items {
			if current == item {
				foregroundPreemptionRegistry.items = append(foregroundPreemptionRegistry.items[:index], foregroundPreemptionRegistry.items[index+1:]...)
				return
			}
		}
	}
}

const foregroundPollInterval = 250 * time.Millisecond

func notifyForegroundPreemption(busy bool) {
	foregroundPreemptionRegistry.mu.Lock()
	items := append([]*foregroundPreemptionRegistration(nil), foregroundPreemptionRegistry.items...)
	foregroundPreemptionRegistry.mu.Unlock()
	for _, item := range items {
		if busy {
			if item.preempt != nil {
				item.preempt()
			}
			continue
		}
		if item.release != nil {
			item.release()
		}
	}
}

// watchContinuityForeground 轮询设备侧前台占用：调度步骤是同步执行的，仅靠
// Tick 入口检查无法让进行中的长实验让路，因此需要这条带外监视。busy 为启动时
// 的前台状态快照。
func (e *Engine) watchContinuityForeground(ctx context.Context, busy bool) {
	ticker := time.NewTicker(foregroundPollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			current := e.ContinuityForegroundBusy()
			if current == busy {
				continue
			}
			busy = current
			notifyForegroundPreemption(busy)
		}
	}
}

func (e *Engine) TickContinuity(ctx context.Context) error {
	locations, err := e.coordination.PendingContinuity(ctx)
	if err != nil {
		return err
	}
	var workers sync.WaitGroup
	e.mu.Lock()
	work := e.continuityWork
	e.mu.Unlock()
	var workErr error
	if work != nil {
		workers.Add(1)
		go func() {
			defer workers.Done()
			workErr = work(ctx, e.ContinuityForegroundBusy)
		}()
	}
	for _, location := range locations {
		if e.ContinuityForegroundBusy() {
			// 后台持续事项在前台聊天/实时语音占用期间让行，顺延到下一个 tick，
			// 避免与交互路径争抢宿主与事件资源。
			if err := e.coordination.DeferContinuity(ctx, location, 15*time.Second); err != nil {
				amitialog.Printf("[original-error] %v", err)
			}
			continue
		}
		select {
		case <-ctx.Done():
			workers.Wait()
			return errors.Join(ctx.Err(), workErr)
		case e.continuitySlots <- struct{}{}:
		}
		workers.Add(1)
		go func(location coordination.ContinuityLocation) {
			defer workers.Done()
			defer func() { <-e.continuitySlots }()
			e.tickContinuityLocation(ctx, location)
		}(location)
	}
	workers.Wait()
	return workErr
}

func (e *Engine) tickContinuityLocation(ctx context.Context, location coordination.ContinuityLocation) {
	if err := e.coordination.Validate(ctx, location.Scope); err != nil {
		if errors.Is(err, coordination.ErrScopeExpired) || errors.Is(err, coordination.ErrWrongOwner) {
			if err := e.coordination.ForgetContinuity(ctx, location); err != nil {
				amitialog.Printf("[original-error] %v", err)
			}
		} else {
			if err := e.coordination.DeferContinuity(ctx, location, time.Minute); err != nil {
				amitialog.Printf("[original-error] %v", err)
			}
		}
		return
	}
	if err := coordination.ValidateRoleRevision(ctx, e.data, location.Scope); err != nil {
		if err := e.coordination.DeferContinuity(ctx, location, time.Minute); err != nil {
			amitialog.Printf("[original-error] %v", err)
		}
		return
	}
	request := continuityRequest(location.Scope)
	document, _, err := e.Continuity(ctx, request, ContinuityMutation{ID: location.ID, Action: "read", rawRead: true})
	if err != nil {
		if err := e.coordination.DeferContinuity(ctx, location, time.Minute); err != nil {
			amitialog.Printf("[original-error] %v", err)
		}
		return
	}
	if document.Thread.Revision < location.Revision {
		if err := e.coordination.DeferContinuity(ctx, location, time.Minute); err != nil {
			amitialog.Printf("[original-error] %v", err)
		}
		return
	}
	if document.Thread.Status.IsTerminal() || document.Thread.Status == continuity.ThreadStatusPaused {
		if err := e.coordination.ForgetContinuity(ctx, location); err != nil {
			amitialog.Printf("[original-error] %v", err)
		}
		return
	}
	if document.Lease != nil && document.Lease.State == "running" {
		if !document.Lease.ExpiresAt.After(time.Now()) {
			request.RequestID = uuid.NewString()
			_, _, _ = e.Continuity(ctx, request, ContinuityMutation{ID: location.ID, ExpectedRevision: document.Thread.Revision, Action: "mark_unknown"})
		}
		if err := e.coordination.DeferContinuity(ctx, location, 15*time.Second); err != nil {
			amitialog.Printf("[original-error] %v", err)
		}
		return
	}
	claimed := false
	for _, wait := range document.Waits {
		timeReady := wait.Status == continuity.WaitStatusWaiting && wait.WaitType == continuity.WaitTypeTime && wait.DueAt != nil && !wait.DueAt.After(time.Now())
		resolvedReady := wait.Status == continuity.WaitStatusResolved && wait.WakeState == continuity.WakeStatePending
		if !wait.AutoResume || (!timeReady && !resolvedReady) {
			continue
		}
		request.RequestID = uuid.NewString()
		lease, ack, claimErr := e.Continuity(ctx, request, ContinuityMutation{ID: location.ID, ExpectedRevision: document.Thread.Revision, Action: "claim", WaitID: wait.ID})
		if claimErr == nil && lease.Lease != nil && ack.Versions["continuity/"+location.ID] == lease.Thread.Revision {
			claimed = true
			if err := e.executeContinuity(ctx, lease, wait); err != nil {
				amitialog.Printf("[original-error] %v", err)
			}
		}
		break
	}
	if !claimed {
		if err := e.coordination.DeferContinuity(ctx, location, 15*time.Second); err != nil {
			amitialog.Printf("[original-error] %v", err)
		}
	}
}

func (e *Engine) executeContinuity(parent context.Context, document OwnedContinuity, wait continuity.Wait) error {
	parent, timeoutCancel := context.WithTimeout(parent, 3*time.Minute)
	defer timeoutCancel()
	port, ok := e.data.(coordination.ResourcePort)
	if !ok {
		return errors.New("持续事项数据端口未就绪")
	}
	ctx, cancel := context.WithCancelCause(parent)
	defer cancel(nil)
	leaseResource := func(current context.Context) (*coordination.Resource, error) {
		resource, err := port.Resource(coordination.WithoutAdditionalGuard(current), document.Scope, "continuity", document.Thread.ID)
		if err != nil {
			return nil, err
		}
		var live OwnedContinuity
		if resource == nil || resource.Deleted || json.Unmarshal(resource.Body, &live) != nil || live.Lease == nil || live.Lease.ID != document.Lease.ID || live.Lease.State != "running" || !live.Lease.ExpiresAt.After(time.Now()) || live.Thread.Status == continuity.ThreadStatusPaused || live.Thread.Status.IsTerminal() || live.CoreID != document.CoreID {
			return nil, ErrUncertainExecution
		}
		return resource, nil
	}
	check := func(current context.Context) error { _, err := leaseResource(current); return err }
	ctx = coordination.WithAdditionalGuard(ctx, check)
	ctx = coordination.WithCommitLease(ctx, coordination.CommitLeaseProof{ContinuityID: document.Thread.ID, LeaseID: document.Lease.ID, RequestID: document.Lease.RequestID})
	if err := check(ctx); err != nil {
		return err
	}
	heartbeatStop := make(chan struct{})
	heartbeatDone := make(chan struct{})
	var stopOnce sync.Once
	stopHeartbeat := func() { stopOnce.Do(func() { close(heartbeatStop) }); <-heartbeatDone }
	defer stopHeartbeat()
	go func() {
		defer close(heartbeatDone)
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-heartbeatStop:
				return
			case <-ticker.C:
				if err := check(ctx); err != nil {
					cancel(err)
					return
				}
				request := continuityRequest(document.Scope)
				live, _, err := e.Continuity(ctx, request, ContinuityMutation{ID: document.Thread.ID, Action: "read"})
				if err != nil {
					cancel(err)
					return
				}
				_, _, err = e.Continuity(ctx, request, ContinuityMutation{ID: document.Thread.ID, ExpectedRevision: live.Thread.Revision, Action: "heartbeat", LeaseID: document.Lease.ID})
				if err != nil {
					cancel(err)
					return
				}
			}
		}
	}()
	request := continuityRequest(document.Scope)
	request.RequestID = document.Lease.RequestID
	request.ConversationID = document.Thread.ID
	request.Message = "继续处理持续事项：" + document.Thread.Title + "\n目标：" + document.Thread.Goal + "\n当前摘要：" + document.Thread.Summary + "\n等待已到期：" + wait.Description + "\n继续提示：" + wait.ResumeHint
	response, err := e.Run(ctx, request)
	stopHeartbeat()
	if err != nil || !response.Saved {
		if err == nil {
			err = ErrUncertainExecution
		}
		return err
	}
	if _, reportErr := e.reportContinuityProgress(parent, document, wait, response.Text); reportErr != nil {
		amitialog.Printf("[original-error] %v", reportErr)
	}
	for attempt := 0; attempt < 3; attempt++ {
		request.RequestID = uuid.NewString()
		live, _, err := e.Continuity(ctx, request, ContinuityMutation{ID: document.Thread.ID, Action: "read"})
		if err != nil {
			return err
		}
		_, _, err = e.Continuity(ctx, request, ContinuityMutation{ID: document.Thread.ID, ExpectedRevision: live.Thread.Revision, Action: "finish", LeaseID: document.Lease.ID, Result: response.Text})
		if !errors.Is(err, coordination.ErrResourceVersion) {
			return err
		}
	}
	return coordination.ErrResourceVersion
}

func (e *Engine) RunContinuityWorker(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	watchDone := make(chan struct{})
	go func() {
		defer close(watchDone)
		e.watchContinuityForeground(ctx, e.ContinuityForegroundBusy())
	}()
	defer func() { <-watchDone }()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := e.TickContinuity(ctx); err != nil {
				amitialog.Printf("[original-error] %v", err)
			}
		}
	}
}
