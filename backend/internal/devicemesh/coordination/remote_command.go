package coordination

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

var (
	ErrRemoteCommandInvalid      = errors.New("跨设备命令字段不完整")
	ErrRemoteCommandTarget       = errors.New("跨设备命令目标设备不匹配")
	ErrRemoteCommandRevision     = errors.New("跨设备命令 revision 已过期")
	ErrRemoteCommandDeadline     = errors.New("跨设备命令已超过截止时间")
	ErrRemoteCommandSignature    = errors.New("跨设备命令签名校验失败")
	ErrRemoteCommandScope        = errors.New("跨设备命令 Scope 与目标不一致")
	ErrRemoteCommandDuplicate    = errors.New("同一命令编号不能重复派发")
	ErrRemoteCommandCanceled     = errors.New("跨设备命令已取消")
	ErrRemoteCommandProtocol     = errors.New("跨设备命令协议版本不兼容")
	ErrRemoteCommandUnauthorized = errors.New("跨设备命令未获目标端授权")
)

// CrossDeviceRuntimeType 标记一次设备网格调用来自跨设备统筹闸门，目标端据此签发执行回执。
const CrossDeviceRuntimeType = "cross-device"

type CommandSignature struct {
	KeyID string `json:"keyId"`
	Value string `json:"value"`
}

type RemoteCommand struct {
	CommandID       string           `json:"commandId"`
	TargetDeviceID  string           `json:"targetDeviceId"`
	Surface         string           `json:"surface"`
	SessionID       string           `json:"sessionId"`
	ProtocolVersion string           `json:"protocolVersion"`
	Revision        int64            `json:"revision"`
	Deadline        time.Time        `json:"deadline"`
	Scope           ExecutionScope   `json:"scope"`
	Signature       CommandSignature `json:"signature"`
}

func (c RemoteCommand) canonicalPayload() ([]byte, error) {
	document := struct {
		CommandID       string         `json:"commandId"`
		TargetDeviceID  string         `json:"targetDeviceId"`
		Surface         string         `json:"surface"`
		SessionID       string         `json:"sessionId"`
		ProtocolVersion string         `json:"protocolVersion"`
		Revision        int64          `json:"revision"`
		Deadline        string         `json:"deadline"`
		Scope           ExecutionScope `json:"scope"`
	}{
		CommandID:       c.CommandID,
		TargetDeviceID:  c.TargetDeviceID,
		Surface:         c.Surface,
		SessionID:       c.SessionID,
		ProtocolVersion: c.ProtocolVersion,
		Revision:        c.Revision,
		Deadline:        c.Deadline.UTC().Format(time.RFC3339Nano),
		Scope:           c.Scope,
	}
	return json.Marshal(document)
}

// CanonicalPayload 返回命令的规范化签名载荷，供生产签名校验器复用同一口径。
func (c RemoteCommand) CanonicalPayload() ([]byte, error) {
	return c.canonicalPayload()
}

func (c RemoteCommand) Digest() (string, error) {
	payload, err := c.canonicalPayload()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:]), nil
}

type SignatureVerifier func(payload []byte, signature CommandSignature) error

type RemoteCommandVerifier struct {
	Now           func() time.Time
	MaxDeadline   time.Duration
	Verify        SignatureVerifier
	Protocols     []string
	Compatibility ProtocolCompatibility
	Surfaces      *SurfaceRegistry
	Authorize     func(RemoteCommand) error
}

func (v RemoteCommandVerifier) now() time.Time {
	if v.Now != nil {
		return v.Now()
	}
	return time.Now()
}

func (v RemoteCommandVerifier) protocolSupported(offered string) bool {
	if len(v.Protocols) == 0 {
		return true
	}
	compare := v.Compatibility
	if compare == nil {
		compare = ExactProtocolCompatibility
	}
	for _, supported := range v.Protocols {
		if compare(offered, supported) {
			return true
		}
	}
	return false
}

func (v RemoteCommandVerifier) Validate(command RemoteCommand) error {
	if strings.TrimSpace(command.CommandID) == "" ||
		strings.TrimSpace(command.TargetDeviceID) == "" ||
		strings.TrimSpace(command.Surface) == "" ||
		strings.TrimSpace(command.SessionID) == "" {
		return fmt.Errorf("%w: commandId/targetDeviceId/surface/sessionId 必填", ErrRemoteCommandInvalid)
	}
	if !v.protocolSupported(command.ProtocolVersion) {
		return fmt.Errorf("%w: protocol=%q supported=%v", ErrRemoteCommandProtocol, command.ProtocolVersion, v.Protocols)
	}
	if strings.TrimSpace(command.Scope.CoreID) == "" ||
		strings.TrimSpace(command.Scope.SpaceID) == "" ||
		strings.TrimSpace(command.Scope.RoleID) == "" ||
		strings.TrimSpace(command.Scope.RequestID) == "" {
		return fmt.Errorf("%w: scope 缺少 core/space/role/request", ErrRemoteCommandScope)
	}
	if command.Scope.TargetDeviceID != command.TargetDeviceID {
		return fmt.Errorf("%w: scope target=%q targetDeviceId=%q", ErrRemoteCommandScope, command.Scope.TargetDeviceID, command.TargetDeviceID)
	}
	if command.Revision <= 0 {
		return fmt.Errorf("%w: revision=%d", ErrRemoteCommandRevision, command.Revision)
	}
	if command.Revision < command.Scope.RoleRevision {
		return fmt.Errorf("%w: revision=%d roleRevision=%d", ErrRemoteCommandRevision, command.Revision, command.Scope.RoleRevision)
	}
	now := v.now()
	if command.Deadline.IsZero() || !command.Deadline.After(now) {
		return fmt.Errorf("%w: deadline=%s now=%s", ErrRemoteCommandDeadline, command.Deadline.UTC().Format(time.RFC3339Nano), now.UTC().Format(time.RFC3339Nano))
	}
	if v.MaxDeadline > 0 && command.Deadline.Sub(now) > v.MaxDeadline {
		return fmt.Errorf("%w: deadline too far", ErrRemoteCommandDeadline)
	}
	if v.Surfaces != nil {
		kind := SurfaceKind(command.Surface)
		if !kind.Valid() {
			return fmt.Errorf("%w: surface=%q", ErrSurfaceInvalid, command.Surface)
		}
		if _, err := v.Surfaces.Resolve(TargetSelector{DeviceID: command.TargetDeviceID, Surface: kind}); err != nil {
			return err
		}
	}
	if v.Authorize != nil {
		if err := v.Authorize(command); err != nil {
			return fmt.Errorf("%w: %w", ErrRemoteCommandUnauthorized, err)
		}
	}
	if strings.TrimSpace(command.Signature.KeyID) == "" || strings.TrimSpace(command.Signature.Value) == "" {
		return fmt.Errorf("%w: keyId/value 必填", ErrRemoteCommandSignature)
	}
	if v.Verify == nil {
		return fmt.Errorf("%w: 未配置签名校验器", ErrRemoteCommandSignature)
	}
	payload, err := command.canonicalPayload()
	if err != nil {
		return fmt.Errorf("%w: %v", ErrRemoteCommandSignature, err)
	}
	if err := v.Verify(payload, command.Signature); err != nil {
		return fmt.Errorf("%w: %w", ErrRemoteCommandSignature, err)
	}
	return nil
}

type RemoteCommandGate struct {
	mu   sync.Mutex
	seen map[string]struct{}
}

func (g *RemoteCommandGate) Check(ctx context.Context, verifier RemoteCommandVerifier, command RemoteCommand) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("%w: %w", ErrRemoteCommandCanceled, err)
	}
	if err := verifier.Validate(command); err != nil {
		return err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.seen == nil {
		g.seen = make(map[string]struct{})
	}
	if _, exists := g.seen[command.CommandID]; exists {
		return fmt.Errorf("%w: %s", ErrRemoteCommandDuplicate, command.CommandID)
	}
	g.seen[command.CommandID] = struct{}{}
	return nil
}

func (g *RemoteCommandGate) Reset(commandID string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.seen, commandID)
}
