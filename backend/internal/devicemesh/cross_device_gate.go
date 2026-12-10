package devicemesh

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/u-ai/backend/internal/devicemesh/coordination"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/runtimeidentity"
)

const CrossDeviceProtocolVersion = "amitia.cross-device.v1"

var (
	ErrCrossDeviceGateUnavailable = errors.New("跨设备派发闸门不可用")
	ErrCrossDeviceSessionMismatch = errors.New("跨设备命令会话与目标连接不一致")
)

// CrossDeviceWaitingError 表示指令已按策略登记为等待设备，原始离线原因保留在 Cause 中。
type CrossDeviceWaitingError struct {
	OperationID string
	Cause       error
}

func (e *CrossDeviceWaitingError) Error() string {
	return fmt.Sprintf("跨设备指令 %s 已进入等待设备状态: %v", e.OperationID, e.Cause)
}

func (e *CrossDeviceWaitingError) Unwrap() error { return e.Cause }

type CrossDeviceInvocation struct {
	Command     coordination.RemoteCommand
	RuntimeType capability.RuntimeType
	Handler     string
	Input       []byte
}

type CrossDeviceGate struct {
	Runtime     *Runtime
	Surfaces    *coordination.SurfaceRegistry
	Queue       *coordination.WaitingDeviceQueue
	Ack         *coordination.AckStageJournal
	Keys        deviceIdentityKeySource
	Protocols   []string
	MaxDeadline time.Duration
	Now         func() time.Time
	// RequireReceipt 为真时，目标端必须带回可校验来源的执行回执；缺回执按 unknown fail-closed。
	RequireReceipt bool

	mu     sync.Mutex
	synced map[string]coordination.TargetSelector
}

// CrossDeviceRemoteError 是目标端执行失败时回传的原文错误，Message 不做截断或改写。
type CrossDeviceRemoteError struct {
	Code      string
	Message   string
	Retryable bool
}

func (e *CrossDeviceRemoteError) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

type crossDeviceOperationContextKey struct{}

func withCrossDeviceOperationID(ctx context.Context, operationID string) context.Context {
	return context.WithValue(ctx, crossDeviceOperationContextKey{}, operationID)
}

func crossDeviceOperationIDFromContext(ctx context.Context) string {
	operationID, _ := ctx.Value(crossDeviceOperationContextKey{}).(string)
	return strings.TrimSpace(operationID)
}

// crossDeviceInvocationID 让跨设备调用的回执载荷与 ACK 账本共用同一 operationId。
func crossDeviceInvocationID(ctx context.Context, fallback string) string {
	if operationID := crossDeviceOperationIDFromContext(ctx); operationID != "" {
		return operationID
	}
	return fallback
}

func NewCrossDeviceGate(rt *Runtime, ack *coordination.AckStageJournal) (*CrossDeviceGate, error) {
	if rt == nil {
		return nil, fmt.Errorf("%w: runtime 为空", ErrCrossDeviceGateUnavailable)
	}
	if ack == nil {
		return nil, fmt.Errorf("%w: ACK 阶段账本为空", ErrCrossDeviceGateUnavailable)
	}
	surfaces := coordination.NewSurfaceRegistry()
	surfaces.Protocols = []string{CrossDeviceProtocolVersion}
	surfaces.Owner = crossDeviceOwnerResolver{runtime: rt}
	gate := &CrossDeviceGate{
		Runtime:        rt,
		Surfaces:       surfaces,
		Queue:          &coordination.WaitingDeviceQueue{TTL: coordination.DefaultWaitingDeviceTTL},
		Ack:            ack,
		Keys:           sqlDeviceIdentityKeys{db: rt.DB},
		Protocols:      []string{CrossDeviceProtocolVersion},
		MaxDeadline:    24 * time.Hour,
		RequireReceipt: true,
		synced:         make(map[string]coordination.TargetSelector),
	}
	ack.SetReceiptProofVerifier(NewCrossDeviceReceiptVerifier(gate.Keys))
	return gate, nil
}

type crossDeviceOwnerResolver struct {
	runtime *Runtime
}

func (r crossDeviceOwnerResolver) ResolveOwner(device string) (string, error) {
	if r.runtime == nil || r.runtime.Coordination == nil {
		return "", coordination.ErrCoordinationOwnerUnavailable
	}
	core := strings.TrimSpace(r.runtime.LocalDeviceID)
	if core == "" {
		core = strings.TrimSpace(r.runtime.CoreDeviceID)
	}
	return coordination.ResolveUniqueOwner(crossDevicePolicySource{service: r.runtime.Coordination, space: r.runtime.spaceID()}, r.runtime.spaceID(), core, device)
}

type crossDevicePolicySource struct {
	service *coordination.Service
	space   string
}

func (s crossDevicePolicySource) Policy(_, device string) (coordination.Policy, error) {
	return s.service.Get(context.Background(), s.space, device)
}

func (rt *Runtime) spaceID() string {
	if rt == nil {
		return ""
	}
	return rt.LocalSpaceID
}

// crossDeviceSurfaceKinds 把既有 UI Host 的 platform 映射为候选 surface。
// 桌面操作系统名称无法区分 Electron 与 Web，两种 surface 都登记，最终目标校验由目标端负责。
func crossDeviceSurfaceKinds(platform string) []coordination.SurfaceKind {
	switch strings.ToLower(strings.TrimSpace(platform)) {
	case "electron":
		return []coordination.SurfaceKind{coordination.SurfaceElectron}
	case "web":
		return []coordination.SurfaceKind{coordination.SurfaceWeb}
	case "windows", "macos", "linux", "darwin", "desktop":
		return []coordination.SurfaceKind{coordination.SurfaceElectron, coordination.SurfaceWeb}
	case "android", "ios", "flutter":
		return []coordination.SurfaceKind{coordination.SurfaceFlutter}
	default:
		return nil
	}
}

// SyncSurfaces 从既有 UI Host 注册表刷新目标 surface 清单。
func (g *CrossDeviceGate) SyncSurfaces(ctx context.Context, space string) error {
	if g == nil || g.Runtime == nil || g.Runtime.DeviceReg == nil {
		return fmt.Errorf("%w: 设备注册表不可用", ErrCrossDeviceGateUnavailable)
	}
	hosts, err := g.Runtime.DeviceReg.ListHostsBySpace(ctx, runtimeidentity.SpaceID(space))
	if err != nil {
		return err
	}
	desired := make(map[string]coordination.SurfaceTarget, len(hosts))
	for _, host := range hosts {
		if host == nil || !host.IsReady() {
			continue
		}
		for _, kind := range crossDeviceSurfaceKinds(host.Platform.String()) {
			revision := host.Revision
			if revision <= 0 {
				revision = host.ConnectionGeneration
			}
			if revision <= 0 {
				revision = 1
			}
			selector := coordination.TargetSelector{DeviceID: host.DeviceID.String(), Surface: kind, InstanceID: host.HostClientID}
			target := coordination.SurfaceTarget{
				DeviceID:        selector.DeviceID,
				Surface:         selector.Surface,
				InstanceID:      selector.InstanceID,
				ProtocolVersion: CrossDeviceProtocolVersion,
				Revision:        revision,
				ExpiresAt:       host.ExpiresAt,
			}
			if _, err := g.Surfaces.Register(target); err == nil {
				desired[target.Key()] = target
			} else if errors.Is(err, coordination.ErrSurfaceConflict) {
				if _, unregisterErr := g.Surfaces.Unregister(selector); unregisterErr != nil {
					return unregisterErr
				}
				if _, retryErr := g.Surfaces.Register(target); retryErr != nil {
					return retryErr
				}
				desired[target.Key()] = target
			} else {
				return err
			}
		}
	}
	g.mu.Lock()
	stale := make([]coordination.TargetSelector, 0, len(g.synced))
	for key, selector := range g.synced {
		if _, ok := desired[key]; !ok {
			stale = append(stale, selector)
		}
	}
	g.mu.Unlock()
	for _, selector := range stale {
		if _, err := g.Surfaces.Unregister(selector); err != nil {
			return err
		}
		g.mu.Lock()
		delete(g.synced, surfaceSelectorKey(selector))
		g.mu.Unlock()
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	for key, target := range desired {
		g.synced[key] = coordination.TargetSelector{DeviceID: target.DeviceID, Surface: target.Surface, InstanceID: target.InstanceID}
	}
	return nil
}

func surfaceSelectorKey(selector coordination.TargetSelector) string {
	return selector.DeviceID + "\x00" + string(selector.Surface) + "\x00" + selector.InstanceID
}

func (g *CrossDeviceGate) now() time.Time {
	if g.Now != nil {
		return g.Now()
	}
	return time.Now()
}

func (g *CrossDeviceGate) verifier(ctx context.Context, command coordination.RemoteCommand) coordination.RemoteCommandVerifier {
	return coordination.RemoteCommandVerifier{
		Now:         g.now,
		MaxDeadline: g.MaxDeadline,
		Verify: func(_ []byte, _ coordination.CommandSignature) error {
			return VerifyCrossDeviceCommandSignature(g.Keys, command)
		},
		Protocols:     g.Protocols,
		Compatibility: coordination.ExactProtocolCompatibility,
		Surfaces:      g.Surfaces,
		Authorize: func(command coordination.RemoteCommand) error {
			return g.authorize(ctx, command)
		},
	}
}

func (g *CrossDeviceGate) authorize(ctx context.Context, command coordination.RemoteCommand) error {
	if g.Runtime == nil || g.Runtime.Coordination == nil {
		return errors.New("统筹授权服务不可用")
	}
	if err := g.Runtime.Coordination.Validate(ctx, command.Scope); err != nil {
		return err
	}
	owner, err := coordination.ResolveUniqueOwner(crossDevicePolicySource{service: g.Runtime.Coordination, space: g.Runtime.spaceID()}, g.Runtime.spaceID(), strings.TrimSpace(g.Runtime.LocalDeviceID), command.TargetDeviceID)
	if err != nil {
		return err
	}
	if command.Scope.ResourceOwnerID != owner && command.Scope.RoleOwnerID != owner {
		return fmt.Errorf("命令 Owner=%q 与唯一 Owner=%q 不一致", command.Scope.ResourceOwnerID, owner)
	}
	return nil
}

// ResumeDevice 在目标设备重新上线时，用登记时的 revision 恢复等待任务。
func (g *CrossDeviceGate) ResumeDevice(deviceID string) {
	if g == nil || g.Queue == nil {
		return
	}
	for _, entry := range g.Queue.PendingForDevice(deviceID) {
		if _, err := g.Queue.Resume(entry.OperationID, true, entry.ExpectedRevision); err != nil {
			log.Printf("devicemesh: cross-device resume failed operation=%s device=%s: %v", entry.OperationID, deviceID, err)
		}
	}
}

// Dispatch 是跨设备 surface 命令的生产派发入口：先过协议/TTL/surface/授权/签名闸门，再走既有 mesh 调用链。
func (g *CrossDeviceGate) Dispatch(ctx context.Context, invocation CrossDeviceInvocation) (capability.UnifiedToolResult, error) {
	if g == nil || g.Runtime == nil {
		return capability.UnifiedToolResult{}, ErrCrossDeviceGateUnavailable
	}
	command := invocation.Command
	if strings.TrimSpace(command.CommandID) == "" {
		return capability.UnifiedToolResult{}, fmt.Errorf("%w: commandId 必填", coordination.ErrRemoteCommandInvalid)
	}
	space := command.Scope.SpaceID
	if strings.TrimSpace(space) == "" {
		space = g.Runtime.spaceID()
	}
	if err := g.SyncSurfaces(ctx, space); err != nil {
		return capability.UnifiedToolResult{}, err
	}
	conn, online := g.Runtime.Hub.GetByDevice(runtimeidentity.SpaceID(space), runtimeidentity.DeviceID(command.TargetDeviceID))
	if online && conn != nil && strings.TrimSpace(command.SessionID) == "" {
		command.SessionID = conn.SessionID.String()
	}
	gate := &coordination.RemoteCommandGate{}
	if err := gate.Check(ctx, g.verifier(ctx, command), command); err != nil {
		return capability.UnifiedToolResult{}, err
	}
	if !online || conn == nil {
		if err := g.authorize(ctx, command); err != nil {
			return capability.UnifiedToolResult{}, fmt.Errorf("%w: %w", coordination.ErrRemoteCommandUnauthorized, err)
		}
		if _, err := g.Queue.Enqueue(command.CommandID, command.TargetDeviceID, space, true, command.Revision); err != nil {
			return capability.UnifiedToolResult{}, err
		}
		return capability.UnifiedToolResult{}, &CrossDeviceWaitingError{OperationID: command.CommandID, Cause: ErrDeviceOffline}
	}
	if conn.SessionID.String() != command.SessionID {
		return capability.UnifiedToolResult{}, fmt.Errorf("%w: command session=%s connection session=%s", ErrCrossDeviceSessionMismatch, command.SessionID, conn.SessionID.String())
	}
	if g.Ack != nil {
		if _, err := g.Ack.Accept(ctx, coordination.AckRequest{OperationID: command.CommandID, SpaceID: space, TargetDeviceID: command.TargetDeviceID, Revision: command.Revision}); err != nil {
			return capability.UnifiedToolResult{}, err
		}
	}
	deadline := time.Until(command.Deadline)
	if deadline <= 0 {
		return capability.UnifiedToolResult{}, fmt.Errorf("%w: deadline 已过", coordination.ErrRemoteCommandDeadline)
	}
	ctx = withCrossDeviceOperationID(ctx, command.CommandID)
	invocation.RuntimeType = capability.RuntimeType(coordination.CrossDeviceRuntimeType)
	result, err := g.Runtime.InvokeDeviceHandlerWithRuntimeType(ctx, runtimeidentity.SpaceID(space), runtimeidentity.DeviceID(command.TargetDeviceID), invocation.RuntimeType, invocation.Handler, invocation.Input, deadline)
	return g.settleReceipt(ctx, command, conn.SessionID.String(), result, err)
}

// settleReceipt 在目标端返回后完成 ACK 三段链的收尾：传输确认、回执验签与执行登记。
// 成功与失败信封都带目标端签名回执；缺回执且 RequireReceipt 时写入 unknown 并 fail-closed。
func (g *CrossDeviceGate) settleReceipt(ctx context.Context, command coordination.RemoteCommand, connectionSessionID string, result capability.UnifiedToolResult, invokeErr error) (capability.UnifiedToolResult, error) {
	if g.Ack == nil {
		return result, invokeErr
	}
	var envelope coordination.CrossDeviceResultEnvelope
	envelopeDetected := len(result.Structured) > 0 && json.Unmarshal(result.Structured, &envelope) == nil
	if invokeErr == nil || envelopeDetected {
		if _, err := g.Ack.AcknowledgeTransport(ctx, command.CommandID, "device-mesh", command.CommandID); err != nil {
			return result, err
		}
	}
	if envelope.Receipt != nil {
		receipt := *envelope.Receipt
		receipt.DeviceID = command.TargetDeviceID
		if receipt.SessionID != "" && connectionSessionID != "" && receipt.SessionID != connectionSessionID {
			return result, fmt.Errorf("%w: 回执 session=%s 与目标连接 session=%s 不一致", coordination.ErrAckConflict, receipt.SessionID, connectionSessionID)
		}
		if _, err := g.Ack.MarkExecuted(ctx, command.CommandID, receipt); err != nil {
			return result, err
		}
	} else if g.RequireReceipt {
		reason := "目标端未返回执行回执"
		if invokeErr != nil {
			reason = fmt.Sprintf("目标端未返回执行回执: %v", invokeErr)
		}
		if _, unknownErr := g.Ack.MarkUnknown(ctx, command.CommandID, reason); unknownErr != nil {
			log.Printf("devicemesh: cross-device mark unknown failed operation=%s device=%s: %v", command.CommandID, command.TargetDeviceID, unknownErr)
		}
		return result, fmt.Errorf("%w: %s", coordination.ErrAckEvidence, reason)
	}
	if envelope.Error != nil {
		return result, &CrossDeviceRemoteError{Code: envelope.Error.Code, Message: envelope.Error.Message, Retryable: envelope.Error.Retryable}
	}
	return result, invokeErr
}
