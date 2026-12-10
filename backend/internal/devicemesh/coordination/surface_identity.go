package coordination

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	ErrSurfaceInvalid       = errors.New("surface 目标字段非法")
	ErrSurfaceAmbiguous     = errors.New("同一设备存在多个活跃 surface，必须显式指定目标")
	ErrSurfaceNotFound      = errors.New("surface 目标不存在或已失效")
	ErrSurfaceConflict      = errors.New("同一 surface 实例注册内容不一致")
	ErrSurfaceProtocol      = errors.New("surface 协议版本不兼容")
	ErrSurfaceOwnerMismatch = errors.New("surface 归属 Owner 与统筹策略不一致")
)

type OwnerResolver interface {
	ResolveOwner(deviceID string) (ownerID string, err error)
}

type ProtocolCompatibility func(offered, supported string) bool

func ExactProtocolCompatibility(offered, supported string) bool {
	return offered == supported
}

type SurfaceKind string

const (
	SurfaceElectron SurfaceKind = "electron"
	SurfaceWeb      SurfaceKind = "web"
	SurfaceFlutter  SurfaceKind = "flutter"
)

func (k SurfaceKind) Valid() bool {
	switch k {
	case SurfaceElectron, SurfaceWeb, SurfaceFlutter:
		return true
	default:
		return false
	}
}

type SurfaceTarget struct {
	DeviceID        string
	Surface         SurfaceKind
	InstanceID      string
	OwnerID         string
	ProtocolVersion string
	Revision        int64
	ExpiresAt       time.Time
	RegisteredAt    time.Time
	RevokedAt       time.Time
}

func (t SurfaceTarget) Revoked() bool {
	return !t.RevokedAt.IsZero()
}

func (t SurfaceTarget) Expired(now time.Time) bool {
	if t.ExpiresAt.IsZero() {
		return false
	}
	return !now.Before(t.ExpiresAt)
}

func (t SurfaceTarget) Active(now time.Time) bool {
	return !t.Revoked() && !t.Expired(now)
}

func (t SurfaceTarget) Address() string {
	return t.DeviceID + "/" + string(t.Surface) + "/" + t.InstanceID
}

func (t SurfaceTarget) Key() string {
	return surfaceKey(t.DeviceID, t.Surface, t.InstanceID)
}

type TargetSelector struct {
	DeviceID   string
	Surface    SurfaceKind
	InstanceID string
}

type DeliveryMode string

const (
	DeliverySingle    DeliveryMode = "single"
	DeliveryBroadcast DeliveryMode = "broadcast"
	DeliveryBatch     DeliveryMode = "batch"
)

type DeliveryAddress struct {
	DeviceID        string
	Surface         SurfaceKind
	InstanceID      string
	OwnerID         string
	ProtocolVersion string
	Address         string
	Revision        int64
}

type DeliveryPlan struct {
	Mode      DeliveryMode
	Targets   []DeliveryAddress
	Addresses []string
}

func (p DeliveryPlan) Contains(address string) bool {
	for _, item := range p.Addresses {
		if item == address {
			return true
		}
	}
	return false
}

type SurfaceRegistry struct {
	mu            sync.Mutex
	targets       map[string]SurfaceTarget
	Now           func() time.Time
	Owner         OwnerResolver
	Protocols     []string
	Compatibility ProtocolCompatibility
}

func NewSurfaceRegistry() *SurfaceRegistry {
	return &SurfaceRegistry{targets: map[string]SurfaceTarget{}}
}

func surfaceKey(deviceID string, surface SurfaceKind, instanceID string) string {
	return deviceID + "\x00" + string(surface) + "\x00" + instanceID
}

func (r *SurfaceRegistry) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

func (r *SurfaceRegistry) compatibility() ProtocolCompatibility {
	if r.Compatibility != nil {
		return r.Compatibility
	}
	return ExactProtocolCompatibility
}

func (r *SurfaceRegistry) protocolSupported(protocolVersion string) bool {
	if len(r.Protocols) == 0 {
		return true
	}
	for _, supported := range r.Protocols {
		if r.compatibility()(protocolVersion, supported) {
			return true
		}
	}
	return false
}

func (r *SurfaceRegistry) validateOwner(target SurfaceTarget) (SurfaceTarget, error) {
	if r.Owner == nil {
		return target, nil
	}
	resolved, err := r.Owner.ResolveOwner(target.DeviceID)
	if err != nil {
		return SurfaceTarget{}, fmt.Errorf("%w: device=%s: %w", ErrSurfaceOwnerMismatch, target.DeviceID, err)
	}
	if strings.TrimSpace(resolved) == "" {
		return SurfaceTarget{}, fmt.Errorf("%w: device=%s 未解析到唯一 Owner", ErrSurfaceOwnerMismatch, target.DeviceID)
	}
	if strings.TrimSpace(target.OwnerID) != "" && target.OwnerID != resolved {
		return SurfaceTarget{}, fmt.Errorf("%w: device=%s surface owner=%q policy owner=%q", ErrSurfaceOwnerMismatch, target.DeviceID, target.OwnerID, resolved)
	}
	target.OwnerID = resolved
	return target, nil
}

func validateSurfaceTarget(target SurfaceTarget) error {
	if strings.TrimSpace(target.DeviceID) == "" {
		return fmt.Errorf("%w: deviceId", ErrSurfaceInvalid)
	}
	if !target.Surface.Valid() {
		return fmt.Errorf("%w: surface=%q", ErrSurfaceInvalid, target.Surface)
	}
	if strings.TrimSpace(target.InstanceID) == "" {
		return fmt.Errorf("%w: instanceId", ErrSurfaceInvalid)
	}
	if target.Revision <= 0 {
		return fmt.Errorf("%w: revision=%d", ErrSurfaceInvalid, target.Revision)
	}
	return nil
}

func validateSurfaceSelector(selector TargetSelector) error {
	if strings.TrimSpace(selector.DeviceID) == "" {
		return fmt.Errorf("%w: deviceId", ErrSurfaceInvalid)
	}
	if selector.Surface != "" && !selector.Surface.Valid() {
		return fmt.Errorf("%w: surface=%q", ErrSurfaceInvalid, selector.Surface)
	}
	return nil
}

func (r *SurfaceRegistry) Register(target SurfaceTarget) (SurfaceTarget, error) {
	if err := validateSurfaceTarget(target); err != nil {
		return SurfaceTarget{}, err
	}
	if !r.protocolSupported(target.ProtocolVersion) {
		return SurfaceTarget{}, fmt.Errorf("%w: surface=%s/%s protocol=%q supported=%v", ErrSurfaceProtocol, target.DeviceID, target.Surface, target.ProtocolVersion, r.Protocols)
	}
	target, err := r.validateOwner(target)
	if err != nil {
		return SurfaceTarget{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.targets == nil {
		r.targets = map[string]SurfaceTarget{}
	}
	key := target.Key()
	existing, ok := r.targets[key]
	if ok {
		if existing.Revoked() {
			return SurfaceTarget{}, fmt.Errorf("%w: %s 已撤销，不能重复注册", ErrSurfaceConflict, key)
		}
		if existing.Revision != target.Revision {
			return SurfaceTarget{}, fmt.Errorf("%w: %s 已注册 revision=%d，请求 revision=%d", ErrSurfaceConflict, key, existing.Revision, target.Revision)
		}
		if !existing.ExpiresAt.Equal(target.ExpiresAt) {
			return SurfaceTarget{}, fmt.Errorf("%w: %s 已注册的过期时间不同", ErrSurfaceConflict, key)
		}
		if existing.OwnerID != target.OwnerID || existing.ProtocolVersion != target.ProtocolVersion {
			return SurfaceTarget{}, fmt.Errorf("%w: %s 已注册 owner/protocol 与请求不一致", ErrSurfaceConflict, key)
		}
		return existing, nil
	}
	target.RegisteredAt = r.now()
	r.targets[key] = target
	return target, nil
}

func (r *SurfaceRegistry) Unregister(selector TargetSelector) (SurfaceTarget, error) {
	if strings.TrimSpace(selector.DeviceID) == "" || !selector.Surface.Valid() || strings.TrimSpace(selector.InstanceID) == "" {
		return SurfaceTarget{}, fmt.Errorf("%w: 撤销必须同时给出 deviceId/surface/instanceId", ErrSurfaceInvalid)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	key := surfaceKey(selector.DeviceID, selector.Surface, selector.InstanceID)
	existing, ok := r.targets[key]
	if !ok {
		return SurfaceTarget{}, fmt.Errorf("%w: %s", ErrSurfaceNotFound, key)
	}
	if existing.Revoked() {
		return existing, nil
	}
	existing.RevokedAt = r.now()
	r.targets[key] = existing
	return existing, nil
}

func (r *SurfaceRegistry) Resolve(selector TargetSelector) (SurfaceTarget, error) {
	if err := validateSurfaceSelector(selector); err != nil {
		return SurfaceTarget{}, err
	}
	now := r.now()
	r.mu.Lock()
	defer r.mu.Unlock()
	matches := make([]SurfaceTarget, 0, 2)
	for _, target := range r.targets {
		if target.DeviceID != selector.DeviceID || !target.Active(now) {
			continue
		}
		if selector.Surface != "" && target.Surface != selector.Surface {
			continue
		}
		if selector.InstanceID != "" && target.InstanceID != selector.InstanceID {
			continue
		}
		matches = append(matches, target)
	}
	var selected SurfaceTarget
	switch len(matches) {
	case 0:
		return SurfaceTarget{}, fmt.Errorf("%w: device=%s surface=%q instance=%q", ErrSurfaceNotFound, selector.DeviceID, selector.Surface, selector.InstanceID)
	case 1:
		selected = matches[0]
	default:
		sort.SliceStable(matches, func(left, right int) bool {
			return matches[left].Address() < matches[right].Address()
		})
		addresses := make([]string, 0, len(matches))
		for _, match := range matches {
			addresses = append(addresses, match.Address())
		}
		if selector.Surface == "" {
			return SurfaceTarget{}, fmt.Errorf("%w: device=%s 存在 %d 个活跃 surface（%s）", ErrSurfaceAmbiguous, selector.DeviceID, len(matches), strings.Join(addresses, ","))
		}
		return SurfaceTarget{}, fmt.Errorf("%w: device=%s surface=%s 存在 %d 个活跃实例（%s）", ErrSurfaceAmbiguous, selector.DeviceID, selector.Surface, len(matches), strings.Join(addresses, ","))
	}
	return selected, nil
}

func (r *SurfaceRegistry) List(deviceID string) ([]SurfaceTarget, error) {
	if strings.TrimSpace(deviceID) == "" {
		return nil, fmt.Errorf("%w: deviceId", ErrSurfaceInvalid)
	}
	now := r.now()
	r.mu.Lock()
	defer r.mu.Unlock()
	targets := make([]SurfaceTarget, 0, 2)
	for _, target := range r.targets {
		if target.DeviceID != deviceID || !target.Active(now) {
			continue
		}
		targets = append(targets, target)
	}
	if len(targets) == 0 {
		return nil, fmt.Errorf("%w: device=%s 没有活跃 surface", ErrSurfaceNotFound, deviceID)
	}
	sort.SliceStable(targets, func(left, right int) bool {
		return targets[left].Address() < targets[right].Address()
	})
	return targets, nil
}

func (r *SurfaceRegistry) Broadcast(deviceID string) ([]SurfaceTarget, error) {
	return r.List(deviceID)
}

func planFromTargets(mode DeliveryMode, targets []SurfaceTarget) DeliveryPlan {
	plan := DeliveryPlan{Mode: mode, Targets: make([]DeliveryAddress, 0, len(targets)), Addresses: make([]string, 0, len(targets))}
	seen := make(map[string]struct{}, len(targets))
	for _, target := range targets {
		address := target.Address()
		if _, ok := seen[address]; ok {
			continue
		}
		seen[address] = struct{}{}
		plan.Addresses = append(plan.Addresses, address)
		plan.Targets = append(plan.Targets, DeliveryAddress{
			DeviceID:        target.DeviceID,
			Surface:         target.Surface,
			InstanceID:      target.InstanceID,
			OwnerID:         target.OwnerID,
			ProtocolVersion: target.ProtocolVersion,
			Address:         address,
			Revision:        target.Revision,
		})
	}
	return plan
}

func (r *SurfaceRegistry) PlanSingle(selector TargetSelector) (DeliveryPlan, error) {
	target, err := r.Resolve(selector)
	if err != nil {
		return DeliveryPlan{}, err
	}
	return planFromTargets(DeliverySingle, []SurfaceTarget{target}), nil
}

func (r *SurfaceRegistry) PlanBroadcast(deviceID string) (DeliveryPlan, error) {
	targets, err := r.Broadcast(deviceID)
	if err != nil {
		return DeliveryPlan{}, err
	}
	return planFromTargets(DeliveryBroadcast, targets), nil
}

func (r *SurfaceRegistry) PlanBatch(selectors []TargetSelector) (DeliveryPlan, error) {
	if len(selectors) == 0 {
		return DeliveryPlan{}, fmt.Errorf("%w: selectors", ErrSurfaceInvalid)
	}
	targets := make([]SurfaceTarget, 0, len(selectors))
	for index, selector := range selectors {
		target, err := r.Resolve(selector)
		if err != nil {
			return DeliveryPlan{}, fmt.Errorf("第 %d 个选择器解析失败: %w", index, err)
		}
		targets = append(targets, target)
	}
	return planFromTargets(DeliveryBatch, targets), nil
}
