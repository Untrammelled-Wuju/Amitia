package execution

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/google/uuid"
)

func approvalExpired(request ApprovalRequest) (bool, error) {
	raw := strings.TrimSpace(request.ExpiresAt)
	if raw == "" {
		return false, nil
	}
	expiresAt, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return false, fmt.Errorf("approval expiry is invalid: %w", err)
	}
	return !expiresAt.After(time.Now().UTC()), nil
}

// Create registers a durable pending approval without blocking. It is the
// cross-request counterpart of Await and keeps one authoritative record for
// every approval regardless of which client surface consumes it.
func (b *ApprovalBroker) Create(ctx context.Context, request ApprovalRequest) (ApprovalRequest, error) {
	if b == nil {
		return ApprovalRequest{}, fmt.Errorf("approval broker unavailable")
	}
	if err := ctx.Err(); err != nil {
		return ApprovalRequest{}, err
	}
	request.ID = uuid.NewString()
	if strings.TrimSpace(request.SpaceID) == "" {
		request.SpaceID = "default"
	}
	now := time.Now().UTC()
	request.Status = ApprovalStatusPending
	request.CreatedAt = now.Format(time.RFC3339Nano)
	if _, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(request.ExpiresAt)); err != nil {
		request.ExpiresAt = now.Add(10 * time.Minute).Format(time.RFC3339Nano)
	}
	request.Consumed = false
	b.mu.Lock()
	persistence := b.persistence
	onRequested := b.onRequested
	observers := append([]func(ApprovalRequest) error(nil), b.requestedObservers...)
	entry := &pendingApproval{value: request, decision: make(chan bool, 1)}
	b.pending[request.ID] = entry
	b.mu.Unlock()
	if persistence != nil {
		if err := persistence.SaveApprovalRequest(ctx, request); err != nil {
			b.mu.Lock()
			delete(b.pending, request.ID)
			b.mu.Unlock()
			return ApprovalRequest{}, err
		}
	}
	if onRequested != nil {
		if err := onRequested(request); err != nil {
			b.mu.Lock()
			delete(b.pending, request.ID)
			b.mu.Unlock()
			return ApprovalRequest{}, err
		}
	}
	for _, observer := range observers {
		if observer != nil {
			if err := observer(request); err != nil {
				log.Printf("[original-error] %v", err)
			}
		}
	}
	return request, nil
}

// Get returns the authoritative approval record, rejecting expired entries.
func (b *ApprovalBroker) Get(id string) (ApprovalRequest, error) {
	if b == nil {
		return ApprovalRequest{}, fmt.Errorf("approval broker unavailable")
	}
	id = strings.TrimSpace(id)
	b.mu.Lock()
	entry, ok := b.pending[id]
	if !ok {
		b.mu.Unlock()
		return ApprovalRequest{}, fmt.Errorf("approval not found")
	}
	value := entry.value
	resolved := entry.resolved
	b.mu.Unlock()
	if !resolved {
		expired, err := approvalExpired(value)
		if err != nil {
			return ApprovalRequest{}, err
		}
		if expired {
			return ApprovalRequest{}, fmt.Errorf("approval expired")
		}
	}
	return value, nil
}

// Consume marks an approved approval as used exactly once. Duplicate
// consumption is rejected instead of silently succeeding.
func (b *ApprovalBroker) Consume(ctx context.Context, id string, actor ApprovalActor) (ApprovalRequest, error) {
	if b == nil {
		return ApprovalRequest{}, fmt.Errorf("approval broker unavailable")
	}
	if err := ctx.Err(); err != nil {
		return ApprovalRequest{}, err
	}
	id = strings.TrimSpace(id)
	b.mu.Lock()
	entry, ok := b.pending[id]
	if !ok {
		b.mu.Unlock()
		return ApprovalRequest{}, fmt.Errorf("approval not found")
	}
	value := entry.value
	if value.Consumed {
		b.mu.Unlock()
		return ApprovalRequest{}, fmt.Errorf("approval already consumed")
	}
	if !entry.resolved || value.Status != ApprovalStatusApproved {
		b.mu.Unlock()
		return ApprovalRequest{}, fmt.Errorf("approval status=%s cannot be consumed", value.Status)
	}
	expired, err := approvalExpired(value)
	if err != nil {
		b.mu.Unlock()
		return ApprovalRequest{}, err
	}
	if expired {
		b.mu.Unlock()
		return ApprovalRequest{}, fmt.Errorf("approval expired")
	}
	value.Consumed = true
	value.ResolvedBy = firstNonEmpty(strings.TrimSpace(value.ResolvedBy), strings.TrimSpace(actor.ID))
	value.ResolvedByType = firstNonEmpty(strings.TrimSpace(value.ResolvedByType), strings.TrimSpace(actor.PrincipalType))
	entry.value = value
	persistence := b.persistence
	b.mu.Unlock()
	if persistence != nil {
		if err := persistence.SaveApprovalRequest(ctx, value); err != nil {
			b.mu.Lock()
			if current, exists := b.pending[id]; exists && current == entry {
				current.value.Consumed = false
			}
			b.mu.Unlock()
			return ApprovalRequest{}, err
		}
	}
	return value, nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

// SetPromotionOutcome performs a compare-and-swap update of the post-approval
// promotion execution state. Only unconsumed approved records in the expected
// state can advance.
func (b *ApprovalBroker) SetPromotionOutcome(ctx context.Context, id, expected, next, promotionErr string) error {
	if b == nil {
		return fmt.Errorf("approval broker unavailable")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	id = strings.TrimSpace(id)
	expected = strings.TrimSpace(expected)
	b.mu.Lock()
	entry, ok := b.pending[id]
	if !ok {
		b.mu.Unlock()
		return fmt.Errorf("approval not found")
	}
	value := entry.value
	if value.Consumed || value.Status != ApprovalStatusApproved || value.PromotionState != expected {
		current := value
		b.mu.Unlock()
		return fmt.Errorf("promotion state conflict: state=%s, error=%s", current.PromotionState, current.PromotionError)
	}
	value.PromotionState = next
	value.PromotionError = promotionErr
	entry.value = value
	persistence := b.persistence
	b.mu.Unlock()
	if persistence != nil {
		if err := persistence.SaveApprovalRequest(ctx, value); err != nil {
			b.mu.Lock()
			if current, exists := b.pending[id]; exists && current == entry {
				current.value.PromotionState = expected
				current.value.PromotionError = ""
			}
			b.mu.Unlock()
			return err
		}
	}
	return nil
}

// SetPayload replaces the business payload of an existing approval record.
func (b *ApprovalBroker) SetPayload(ctx context.Context, id string, payload map[string]any) error {
	if b == nil {
		return fmt.Errorf("approval broker unavailable")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	id = strings.TrimSpace(id)
	b.mu.Lock()
	entry, ok := b.pending[id]
	if !ok {
		b.mu.Unlock()
		return fmt.Errorf("approval not found")
	}
	value := entry.value
	value.Payload = payload
	entry.value = value
	persistence := b.persistence
	b.mu.Unlock()
	if persistence != nil {
		return persistence.SaveApprovalRequest(ctx, value)
	}
	return nil
}

// All returns every approval record in memory for a space, including resolved
// and expired ones. It is intended for recovery scans, not client listings.
func (b *ApprovalBroker) All(spaceID string) []ApprovalRequest {
	if b == nil {
		return nil
	}
	spaceID = strings.TrimSpace(spaceID)
	b.mu.Lock()
	defer b.mu.Unlock()
	items := make([]ApprovalRequest, 0, len(b.pending))
	for _, entry := range b.pending {
		if spaceID != "" && entry.value.SpaceID != "" && entry.value.SpaceID != spaceID {
			continue
		}
		items = append(items, entry.value)
	}
	return items
}

// Revoke cancels a pending or approved-but-unconsumed approval. It is the
// unified cancellation path for campaign cancellation flows.
func (b *ApprovalBroker) Revoke(ctx context.Context, id string, actor ApprovalActor, reason string) error {
	if b == nil {
		return fmt.Errorf("approval broker unavailable")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	id = strings.TrimSpace(id)
	if strings.TrimSpace(reason) == "" {
		return fmt.Errorf("revocation reason is empty")
	}
	b.mu.Lock()
	entry, ok := b.pending[id]
	if !ok {
		b.mu.Unlock()
		return fmt.Errorf("approval not found")
	}
	value := entry.value
	if value.Consumed || (value.Status != ApprovalStatusPending && value.Status != ApprovalStatusApproved) {
		current := value
		b.mu.Unlock()
		return fmt.Errorf("approval cannot be revoked: status=%s consumed=%t", current.Status, current.Consumed)
	}
	previous := value
	value.Status = ApprovalStatusCancelled
	value.RevocationReason = reason
	value.ResolvedBy = firstNonEmpty(strings.TrimSpace(value.ResolvedBy), strings.TrimSpace(actor.ID))
	value.ResolvedByType = firstNonEmpty(strings.TrimSpace(value.ResolvedByType), strings.TrimSpace(actor.PrincipalType))
	value.ResolvedAt = time.Now().UTC().Format(time.RFC3339Nano)
	entry.resolved = true
	entry.value = value
	persistence := b.persistence
	b.mu.Unlock()
	if persistence != nil {
		if err := persistence.SaveApprovalResolution(ctx, value, actor); err != nil {
			b.mu.Lock()
			if current, exists := b.pending[id]; exists && current == entry {
				current.value = previous
				current.resolved = false
			}
			b.mu.Unlock()
			return err
		}
	}
	return nil
}
