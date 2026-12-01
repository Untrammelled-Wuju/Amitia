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
	ErrAuthorityInvalid   = errors.New("权威租约字段不完整")
	ErrAuthorityStale     = errors.New("写入令牌与当前权威租约不一致")
	ErrAuthorityExpired   = errors.New("本地权威租约已过期，不得继续写入")
	ErrAuthorityReconcile = errors.New("中心恢复后本地必须完成对账，期间拒绝本地写入")
	ErrAuthorityLeaseLive = errors.New("中心权威仍在失联判定窗口内，本地不得接管")
	ErrAuthorityConflict  = errors.New("同一写入标识的配置内容不一致")
)

const (
	centerHolderID        = "center"
	defaultAuthorityTTL   = 30 * time.Second
	defaultAuthorityGrace = 10 * time.Second
)

type AuthorityMode string

const (
	AuthorityCenter AuthorityMode = "center"
	AuthorityLocal  AuthorityMode = "local"
)

func (m AuthorityMode) Valid() bool {
	return m == AuthorityCenter || m == AuthorityLocal
}

type AuthorityLease struct {
	Authority  AuthorityMode `json:"authority"`
	Epoch      int64         `json:"epoch"`
	HolderID   string        `json:"holderId"`
	AcquiredAt time.Time     `json:"acquiredAt"`
	ExpiresAt  time.Time     `json:"expiresAt"`
	Revision   int64         `json:"revision"`
}

func (l AuthorityLease) Local() bool {
	return l.Authority == AuthorityLocal
}

func (l AuthorityLease) Expired(now time.Time) bool {
	if l.Authority != AuthorityLocal || l.ExpiresAt.IsZero() {
		return false
	}
	return !now.Before(l.ExpiresAt)
}

func (l AuthorityLease) Token() AuthorityToken {
	return AuthorityToken{Authority: l.Authority, Epoch: l.Epoch}
}

type AuthorityToken struct {
	Authority AuthorityMode `json:"authority"`
	Epoch     int64         `json:"epoch"`
}

type ConfigWrite struct {
	WriteID   string
	Key       string
	Value     string
	Authority AuthorityMode
	Epoch     int64
}

type ConfigWriteReceipt struct {
	WriteID   string        `json:"writeId"`
	Key       string        `json:"key"`
	Value     string        `json:"value"`
	Authority AuthorityMode `json:"authority"`
	Epoch     int64         `json:"epoch"`
	Revision  int64         `json:"revision"`
	AppliedAt time.Time     `json:"appliedAt"`
	Duplicate bool          `json:"duplicate"`
}

type ReconcileState struct {
	Authority         AuthorityMode `json:"authority"`
	Epoch             int64         `json:"epoch"`
	HolderID          string        `json:"holderId"`
	ReconcileRequired bool          `json:"reconcileRequired"`
	LocalWritesFenced bool          `json:"localWritesFenced"`
	Demoted           bool          `json:"demoted"`
}

type FailoverSnapshot struct {
	HolderID          string
	Lease             AuthorityLease
	LastCenterContact time.Time
	ReconcileRequired bool
	Revision          int64
	TTL               time.Duration
	Grace             time.Duration
	Applied           []ConfigWriteReceipt
}

type CenterFailover struct {
	mu                sync.Mutex
	holderID          string
	lease             AuthorityLease
	lastCenterContact time.Time
	reconcileRequired bool
	revision          int64
	writes            map[string]ConfigWriteReceipt
	TTL               time.Duration
	Grace             time.Duration
}

func NewCenterFailover(holderID string, centerEpoch int64) (*CenterFailover, error) {
	if strings.TrimSpace(holderID) == "" {
		return nil, fmt.Errorf("%w: holderId", ErrAuthorityInvalid)
	}
	if centerEpoch <= 0 {
		return nil, fmt.Errorf("%w: centerEpoch=%d", ErrAuthorityInvalid, centerEpoch)
	}
	return &CenterFailover{
		holderID: holderID,
		lease: AuthorityLease{
			Authority: AuthorityCenter,
			Epoch:     centerEpoch,
			HolderID:  centerHolderID,
			Revision:  1,
		},
		revision: 1,
		writes:   make(map[string]ConfigWriteReceipt),
		TTL:      defaultAuthorityTTL,
		Grace:    defaultAuthorityGrace,
	}, nil
}

func (c *CenterFailover) ttl() time.Duration {
	if c.TTL > 0 {
		return c.TTL
	}
	return defaultAuthorityTTL
}

func (c *CenterFailover) grace() time.Duration {
	if c.Grace > 0 {
		return c.Grace
	}
	return defaultAuthorityGrace
}

func (c *CenterFailover) stamp(at time.Time) string {
	return at.UTC().Format(time.RFC3339Nano)
}

func (c *CenterFailover) Lease() AuthorityLease {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lease
}

func (c *CenterFailover) State() ReconcileState {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stateLocked(false)
}

func (c *CenterFailover) stateLocked(demoted bool) ReconcileState {
	return ReconcileState{
		Authority:         c.lease.Authority,
		Epoch:             c.lease.Epoch,
		HolderID:          c.lease.HolderID,
		ReconcileRequired: c.reconcileRequired,
		LocalWritesFenced: c.lease.Authority != AuthorityLocal || c.reconcileRequired,
		Demoted:           demoted,
	}
}

func (c *CenterFailover) ObserveCenter(now time.Time) AuthorityLease {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lastCenterContact = now
	return c.lease
}

func (c *CenterFailover) AcquireLocal(now time.Time) (AuthorityLease, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if strings.TrimSpace(c.holderID) == "" {
		return c.lease, fmt.Errorf("%w: holderId", ErrAuthorityInvalid)
	}
	if c.lease.Authority == AuthorityLocal && c.lease.HolderID == c.holderID && !c.lease.Expired(now) {
		return c.lease, nil
	}
	if c.lastCenterContact.IsZero() {
		return c.lease, fmt.Errorf("%w: 尚未观测到中心心跳 epoch=%d", ErrAuthorityLeaseLive, c.lease.Epoch)
	}
	silent := now.Sub(c.lastCenterContact)
	if silent < c.grace() {
		return c.lease, fmt.Errorf("%w: 失联 %s 小于窗口 %s", ErrAuthorityLeaseLive, silent, c.grace())
	}
	c.revision++
	c.lease = AuthorityLease{
		Authority:  AuthorityLocal,
		Epoch:      c.lease.Epoch + 1,
		HolderID:   c.holderID,
		AcquiredAt: now,
		ExpiresAt:  now.Add(c.ttl()),
		Revision:   c.revision,
	}
	return c.lease, nil
}

func (c *CenterFailover) Renew(now time.Time) (AuthorityLease, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.lease.Authority != AuthorityLocal || c.lease.HolderID != c.holderID {
		return c.lease, fmt.Errorf("%w: 续租要求本地权威 authority=%s holder=%s", ErrAuthorityStale, c.lease.Authority, c.lease.HolderID)
	}
	if c.lease.Expired(now) {
		return c.lease, fmt.Errorf("%w: expiresAt=%s now=%s", ErrAuthorityExpired, c.stamp(c.lease.ExpiresAt), c.stamp(now))
	}
	c.revision++
	c.lease.ExpiresAt = now.Add(c.ttl())
	c.lease.Revision = c.revision
	return c.lease, nil
}

func (c *CenterFailover) Release(now time.Time) (AuthorityLease, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.lease.Authority != AuthorityLocal || c.lease.HolderID != c.holderID {
		return c.lease, fmt.Errorf("%w: 释放要求本地权威 authority=%s holder=%s", ErrAuthorityStale, c.lease.Authority, c.lease.HolderID)
	}
	c.revision++
	c.lease = AuthorityLease{
		Authority:  AuthorityCenter,
		Epoch:      c.lease.Epoch + 1,
		HolderID:   centerHolderID,
		AcquiredAt: now,
		Revision:   c.revision,
	}
	return c.lease, nil
}

func (c *CenterFailover) CenterRejoin(centerEpoch int64, now time.Time) (ReconcileState, error) {
	if centerEpoch <= 0 {
		return ReconcileState{}, fmt.Errorf("%w: centerEpoch=%d", ErrAuthorityInvalid, centerEpoch)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.lease.Authority == AuthorityCenter && centerEpoch == c.lease.Epoch {
		c.lastCenterContact = now
		return c.stateLocked(false), nil
	}
	if centerEpoch <= c.lease.Epoch {
		return c.stateLocked(false), fmt.Errorf("%w: centerEpoch=%d currentEpoch=%d 中心不得夺权", ErrAuthorityStale, centerEpoch, c.lease.Epoch)
	}
	demoted := c.lease.Authority == AuthorityLocal
	c.revision++
	c.lease = AuthorityLease{
		Authority:  AuthorityCenter,
		Epoch:      centerEpoch,
		HolderID:   centerHolderID,
		AcquiredAt: now,
		Revision:   c.revision,
	}
	c.lastCenterContact = now
	if demoted {
		c.reconcileRequired = true
	}
	return c.stateLocked(demoted), nil
}

func (c *CenterFailover) CompleteReconcile(now time.Time) (ReconcileState, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.reconcileRequired {
		return c.stateLocked(false), nil
	}
	if c.lease.Authority == AuthorityLocal {
		return c.stateLocked(false), fmt.Errorf("%w: 本地仍持有权威 epoch=%d", ErrAuthorityReconcile, c.lease.Epoch)
	}
	c.reconcileRequired = false
	c.lastCenterContact = now
	return c.stateLocked(false), nil
}

func (c *CenterFailover) Authorize(token AuthorityToken, now time.Time) (AuthorityLease, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.authorizeLocked(token, now)
}

func (c *CenterFailover) authorizeLocked(token AuthorityToken, now time.Time) (AuthorityLease, error) {
	if !token.Authority.Valid() || token.Epoch <= 0 {
		return c.lease, fmt.Errorf("%w: authority=%q epoch=%d", ErrAuthorityInvalid, token.Authority, token.Epoch)
	}
	if token.Authority != c.lease.Authority || token.Epoch != c.lease.Epoch {
		return c.lease, fmt.Errorf("%w: token=%s/%d lease=%s/%d", ErrAuthorityStale, token.Authority, token.Epoch, c.lease.Authority, c.lease.Epoch)
	}
	if c.lease.Expired(now) {
		return c.lease, fmt.Errorf("%w: lease=%s/%d expiresAt=%s now=%s", ErrAuthorityExpired, c.lease.Authority, c.lease.Epoch, c.stamp(c.lease.ExpiresAt), c.stamp(now))
	}
	if c.lease.Authority == AuthorityLocal && c.reconcileRequired {
		return c.lease, fmt.Errorf("%w: epoch=%d", ErrAuthorityReconcile, c.lease.Epoch)
	}
	return c.lease, nil
}

func (c *CenterFailover) ApplyWrite(write ConfigWrite, now time.Time) (ConfigWriteReceipt, error) {
	if strings.TrimSpace(write.WriteID) == "" || strings.TrimSpace(write.Key) == "" || strings.TrimSpace(write.Value) == "" {
		return ConfigWriteReceipt{}, fmt.Errorf("%w: writeId=%q key=%q", ErrAuthorityInvalid, write.WriteID, write.Key)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	lease, err := c.authorizeLocked(AuthorityToken{Authority: write.Authority, Epoch: write.Epoch}, now)
	if err != nil {
		return ConfigWriteReceipt{}, err
	}
	if existing, exists := c.writes[write.WriteID]; exists {
		if existing.Key != write.Key || existing.Value != write.Value || existing.Authority != lease.Authority || existing.Epoch != lease.Epoch {
			return ConfigWriteReceipt{}, fmt.Errorf("%w: %s 已按 %s/%d 写入", ErrAuthorityConflict, write.WriteID, existing.Authority, existing.Epoch)
		}
		existing.Duplicate = true
		return existing, nil
	}
	c.revision++
	receipt := ConfigWriteReceipt{
		WriteID:   write.WriteID,
		Key:       write.Key,
		Value:     write.Value,
		Authority: lease.Authority,
		Epoch:     lease.Epoch,
		Revision:  c.revision,
		AppliedAt: now,
	}
	c.writes[write.WriteID] = receipt
	return receipt, nil
}

func (c *CenterFailover) AppliedCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.writes)
}

func (c *CenterFailover) Snapshot() FailoverSnapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	applied := make([]ConfigWriteReceipt, 0, len(c.writes))
	for _, receipt := range c.writes {
		applied = append(applied, receipt)
	}
	sort.Slice(applied, func(i, j int) bool { return applied[i].WriteID < applied[j].WriteID })
	return FailoverSnapshot{
		HolderID:          c.holderID,
		Lease:             c.lease,
		LastCenterContact: c.lastCenterContact,
		ReconcileRequired: c.reconcileRequired,
		Revision:          c.revision,
		TTL:               c.TTL,
		Grace:             c.Grace,
		Applied:           applied,
	}
}

func NewCenterFailoverFromSnapshot(snapshot FailoverSnapshot) (*CenterFailover, error) {
	if strings.TrimSpace(snapshot.HolderID) == "" {
		return nil, fmt.Errorf("%w: holderId", ErrAuthorityInvalid)
	}
	if !snapshot.Lease.Authority.Valid() || snapshot.Lease.Epoch <= 0 {
		return nil, fmt.Errorf("%w: lease=%s/%d", ErrAuthorityInvalid, snapshot.Lease.Authority, snapshot.Lease.Epoch)
	}
	if snapshot.Revision <= 0 {
		return nil, fmt.Errorf("%w: revision=%d", ErrAuthorityInvalid, snapshot.Revision)
	}
	writes := make(map[string]ConfigWriteReceipt, len(snapshot.Applied))
	for _, receipt := range snapshot.Applied {
		if strings.TrimSpace(receipt.WriteID) == "" {
			return nil, fmt.Errorf("%w: applied writeId", ErrAuthorityInvalid)
		}
		receipt.Duplicate = false
		writes[receipt.WriteID] = receipt
	}
	restored := &CenterFailover{
		holderID:          snapshot.HolderID,
		lease:             snapshot.Lease,
		lastCenterContact: snapshot.LastCenterContact,
		reconcileRequired: snapshot.ReconcileRequired,
		revision:          snapshot.Revision,
		writes:            writes,
		TTL:               snapshot.TTL,
		Grace:             snapshot.Grace,
	}
	if restored.TTL <= 0 {
		restored.TTL = defaultAuthorityTTL
	}
	if restored.Grace <= 0 {
		restored.Grace = defaultAuthorityGrace
	}
	return restored, nil
}
