//go:build rsi_lifecycle

package enablement

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"
)

var (
	ErrHotInvalid = errors.New("plugin hot: invalid request or policy")
	ErrHotDenied  = errors.New("plugin hot: residency denied")
)

type ProfileSource string

const (
	ProfileSourceHost   ProfileSource = "host"
	ProfileSourcePlugin ProfileSource = "plugin"
)

type HotProfile struct {
	MaxMemoryBytes int64
	MaxConcurrent  int
	Source         ProfileSource
}

type HotPolicy struct {
	AllowedCategories map[string]bool
	MinMemoryBytes    int64
	MinConcurrent     int
	MaxHot            int
}

func (p HotPolicy) Validate() error {
	if len(p.AllowedCategories) == 0 {
		return fmt.Errorf("%w: no allowed categories", ErrHotInvalid)
	}
	if p.MinMemoryBytes < 0 || p.MinConcurrent < 0 || p.MaxHot < 0 {
		return fmt.Errorf("%w: negative policy bound", ErrHotInvalid)
	}
	return nil
}

type HotRequest struct {
	PluginID string
	Category string
	Granted  bool
	Profile  HotProfile
}

type HotGrant struct {
	PluginID  string
	Category  string
	Reason    string
	ExpiresAt time.Time
	signature string
}

type HotResidency struct {
	installer *Installer
	policy    HotPolicy
	mu        sync.Mutex
	hot       map[string]HotRequest
	denials   map[string]string
	grants    map[string]HotGrant
	grantKey  []byte
	now       func() time.Time
}

func NewHotResidency(installer *Installer, policy HotPolicy) (*HotResidency, error) {
	if installer == nil {
		return nil, fmt.Errorf("%w: installer is nil", ErrHotInvalid)
	}
	if err := policy.Validate(); err != nil {
		return nil, err
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("plugin hot: generate grant key: %w", err)
	}
	return &HotResidency{
		installer: installer,
		policy:    policy,
		hot:       map[string]HotRequest{},
		denials:   map[string]string{},
		grants:    map[string]HotGrant{},
		grantKey:  key,
		now:       func() time.Time { return time.Now().UTC() },
	}, nil
}

func (h *HotResidency) WithClock(now func() time.Time) *HotResidency {
	if h != nil && now != nil {
		h.now = now
	}
	return h
}

func (h *HotResidency) grantSignature(grant HotGrant) string {
	mac := hmac.New(sha256.New, h.grantKey)
	mac.Write([]byte(grant.PluginID))
	mac.Write([]byte{0})
	mac.Write([]byte(grant.Category))
	mac.Write([]byte{0})
	mac.Write([]byte(grant.Reason))
	mac.Write([]byte{0})
	mac.Write([]byte(grant.ExpiresAt.UTC().Format(time.RFC3339Nano)))
	return hex.EncodeToString(mac.Sum(nil))
}

func (h *HotResidency) IssueGrant(pluginID, category, reason string, ttl time.Duration) (HotGrant, error) {
	if h == nil {
		return HotGrant{}, fmt.Errorf("%w: residency is nil", ErrHotInvalid)
	}
	if pluginID == "" || category == "" || reason == "" || ttl <= 0 {
		return HotGrant{}, fmt.Errorf("%w: plugin, category, reason and positive ttl are required", ErrHotInvalid)
	}
	grant := HotGrant{
		PluginID:  pluginID,
		Category:  category,
		Reason:    reason,
		ExpiresAt: h.now().UTC().Add(ttl),
	}
	grant.signature = h.grantSignature(grant)
	return grant, nil
}

func (h *HotResidency) validateGrant(grant HotGrant) error {
	if grant.PluginID == "" || grant.Category == "" || grant.Reason == "" || grant.ExpiresAt.IsZero() {
		return fmt.Errorf("%w: incomplete hot grant", ErrHotDenied)
	}
	expected := h.grantSignature(grant)
	if !hmac.Equal([]byte(expected), []byte(grant.signature)) {
		return fmt.Errorf("%w: hot grant signature mismatch", ErrHotDenied)
	}
	if !h.now().UTC().Before(grant.ExpiresAt.UTC()) {
		return fmt.Errorf("%w: hot grant expired at %s", ErrHotDenied, grant.ExpiresAt.UTC().Format(time.RFC3339Nano))
	}
	return nil
}

func (h *HotResidency) AcquireWithGrant(ctx context.Context, request HotRequest, grant HotGrant) error {
	if h == nil {
		return fmt.Errorf("%w: residency is nil", ErrHotInvalid)
	}
	if request.PluginID != grant.PluginID || request.Category != grant.Category {
		return h.deny(request.PluginID, "grant_scope_mismatch", nil)
	}
	if err := h.validateGrant(grant); err != nil {
		return h.deny(request.PluginID, "grant_invalid", err)
	}
	request.Granted = true
	if err := h.Acquire(ctx, request); err != nil {
		return err
	}
	h.mu.Lock()
	h.grants[request.PluginID] = grant
	h.mu.Unlock()
	return nil
}

func (h *HotResidency) Expire() int {
	if h == nil {
		return 0
	}
	now := h.now().UTC()
	h.mu.Lock()
	defer h.mu.Unlock()
	expired := 0
	for pluginID, grant := range h.grants {
		if now.Before(grant.ExpiresAt.UTC()) {
			continue
		}
		delete(h.hot, pluginID)
		delete(h.grants, pluginID)
		h.denials[pluginID] = "grant_expired"
		expired++
	}
	return expired
}

func (h *HotResidency) deny(pluginID string, reason string, cause error) error {
	h.mu.Lock()
	h.denials[pluginID] = reason
	h.mu.Unlock()
	if cause != nil {
		return fmt.Errorf("%w: %s: %s: %w", ErrHotDenied, pluginID, reason, cause)
	}
	return fmt.Errorf("%w: %s: %s", ErrHotDenied, pluginID, reason)
}

func (h *HotResidency) Acquire(ctx context.Context, request HotRequest) error {
	if h == nil {
		return fmt.Errorf("%w: residency is nil", ErrHotInvalid)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if request.PluginID == "" || request.Category == "" {
		return fmt.Errorf("%w: plugin id and category are required", ErrHotInvalid)
	}
	if !h.policy.AllowedCategories[request.Category] {
		return h.deny(request.PluginID, "category_not_allowed", nil)
	}
	if !request.Granted {
		return h.deny(request.PluginID, "authorization_missing", nil)
	}
	if request.Profile.Source != ProfileSourceHost {
		return h.deny(request.PluginID, "profile_source_not_host", nil)
	}
	if request.Profile.MaxMemoryBytes < h.policy.MinMemoryBytes {
		return h.deny(request.PluginID, "profile_memory_below_floor", nil)
	}
	if request.Profile.MaxConcurrent < h.policy.MinConcurrent {
		return h.deny(request.PluginID, "profile_concurrency_below_floor", nil)
	}
	state, ok := h.installer.State(request.PluginID)
	if !ok {
		return fmt.Errorf("%w: %s is not installed", ErrHotInvalid, request.PluginID)
	}
	if state != LifecycleActivated && state != LifecycleWarm && state != LifecycleRunning {
		return fmt.Errorf("%w: %s is %s", ErrHotInvalid, request.PluginID, state)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if existing, ok := h.hot[request.PluginID]; ok {
		if existing.Category != request.Category {
			return fmt.Errorf("%w: %s is already hot as %s", ErrHotInvalid, request.PluginID, existing.Category)
		}
		return nil
	}
	if h.policy.MaxHot > 0 && len(h.hot) >= h.policy.MaxHot {
		h.denials[request.PluginID] = "capacity_exhausted"
		return fmt.Errorf("%w: %s: capacity_exhausted", ErrHotDenied, request.PluginID)
	}
	h.hot[request.PluginID] = request
	delete(h.denials, request.PluginID)
	return nil
}

func (h *HotResidency) Release(pluginID string) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.hot, pluginID)
}

func (h *HotResidency) IsHot(pluginID string) bool {
	if h == nil {
		return false
	}
	h.Expire()
	h.mu.Lock()
	defer h.mu.Unlock()
	_, ok := h.hot[pluginID]
	return ok
}

func (h *HotResidency) Len() int {
	if h == nil {
		return 0
	}
	h.Expire()
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.hot)
}

func (h *HotResidency) Denial(pluginID string) (string, bool) {
	if h == nil {
		return "", false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	reason, ok := h.denials[pluginID]
	return reason, ok
}

func (r *IdleReaper) WithHotCheck(check func(string) bool) *IdleReaper {
	r.hotCheck = check
	return r
}
