//go:build rsi_plancheck

package execution

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

var (
	ErrPlanInvalid              = errors.New("execution: call plan invalid")
	ErrPlanPermissionDenied     = errors.New("execution: call plan requires a permission that was not granted")
	ErrPlanConfirmationRequired = errors.New("execution: high-risk call plan requires confirmation")
	ErrPlanConfirmationInvalid  = errors.New("execution: confirmation does not match the plan")
	ErrPlanConfirmationExpired  = errors.New("execution: confirmation has expired")
	ErrPlanConfirmationUsed     = errors.New("execution: confirmation was already consumed")
)

type PlanRisk string

const (
	PlanRiskLow    PlanRisk = "low"
	PlanRiskMedium PlanRisk = "medium"
	PlanRiskHigh   PlanRisk = "high"
)

type PlannedCall struct {
	CallID       string
	Tool         string
	Risk         PlanRisk
	Args         map[string]interface{}
	RequiredArgs []string
	Permitted    bool
}

type CallPlan struct {
	PlanID string
	Calls  []PlannedCall
}

type Confirmation struct {
	PlanID    string
	Digest    string
	Nonce     string
	IssuedAt  time.Time
	ExpiresAt time.Time
	Signature []byte
}

type ConfirmationAuthority struct {
	key  []byte
	used map[string]bool
	now  func() time.Time
	ttl  time.Duration
}

func NewConfirmationAuthority(key []byte) *ConfirmationAuthority {
	return &ConfirmationAuthority{key: append([]byte(nil), key...), used: make(map[string]bool), now: time.Now, ttl: 5 * time.Minute}
}

func validPlanRisk(risk PlanRisk) bool {
	switch risk {
	case PlanRiskLow, PlanRiskMedium, PlanRiskHigh:
		return true
	}
	return false
}

func canonicalArgs(args map[string]interface{}) string {
	if len(args) == 0 {
		return "{}"
	}
	encoded, err := json.Marshal(args)
	if err != nil {
		return "unmarshalable"
	}
	return string(encoded)
}

func PlanDigest(plan CallPlan) string {
	parts := make([]string, 0, len(plan.Calls)+1)
	parts = append(parts, plan.PlanID)
	for _, call := range plan.Calls {
		parts = append(parts, strings.Join([]string{call.CallID, call.Tool, string(call.Risk), canonicalArgs(call.Args)}, "|"))
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\n")))
	return hex.EncodeToString(sum[:])
}

func validatePlanShape(plan CallPlan) error {
	if strings.TrimSpace(plan.PlanID) == "" {
		return fmt.Errorf("%w: plan id is empty", ErrPlanInvalid)
	}
	if len(plan.Calls) == 0 {
		return fmt.Errorf("%w: plan has no calls", ErrPlanInvalid)
	}
	if len(plan.Calls) > 16 {
		return fmt.Errorf("%w: plan has %d calls, limit 16", ErrPlanInvalid, len(plan.Calls))
	}
	seen := make(map[string]bool, len(plan.Calls))
	for _, call := range plan.Calls {
		if strings.TrimSpace(call.CallID) == "" || strings.TrimSpace(call.Tool) == "" {
			return fmt.Errorf("%w: call id or tool is empty", ErrPlanInvalid)
		}
		if seen[call.CallID] {
			return fmt.Errorf("%w: duplicate call id %q", ErrPlanInvalid, call.CallID)
		}
		seen[call.CallID] = true
		if !validPlanRisk(call.Risk) {
			return fmt.Errorf("%w: call=%q risk=%q", ErrPlanInvalid, call.CallID, call.Risk)
		}
		for _, required := range call.RequiredArgs {
			value, present := call.Args[required]
			if !present {
				return fmt.Errorf("%w: call=%q missing argument %q", ErrPlanInvalid, call.CallID, required)
			}
			if text, ok := value.(string); ok && strings.TrimSpace(text) == "" {
				return fmt.Errorf("%w: call=%q empty argument %q", ErrPlanInvalid, call.CallID, required)
			}
		}
	}
	return nil
}

func (a *ConfirmationAuthority) sign(planID, digest, nonce string, expiresAt time.Time) []byte {
	mac := hmac.New(sha256.New, a.key)
	mac.Write([]byte(planID + "|" + digest + "|" + nonce + "|" + expiresAt.UTC().Format(time.RFC3339Nano)))
	return mac.Sum(nil)
}

func (a *ConfirmationAuthority) Issue(ctx context.Context, plan CallPlan, approvedBy string) (Confirmation, error) {
	confirmation := Confirmation{}
	if err := ctx.Err(); err != nil {
		return confirmation, err
	}
	if strings.TrimSpace(approvedBy) == "" {
		return confirmation, fmt.Errorf("%w: confirmer is empty", ErrPlanInvalid)
	}
	if len(a.key) == 0 {
		return confirmation, fmt.Errorf("%w: authority key is empty", ErrPlanInvalid)
	}
	if err := validatePlanShape(plan); err != nil {
		return confirmation, err
	}
	for _, call := range plan.Calls {
		if !call.Permitted {
			return confirmation, fmt.Errorf("%w: call=%q tool=%q", ErrPlanPermissionDenied, call.CallID, call.Tool)
		}
	}
	nonceBytes := make([]byte, 16)
	if _, err := rand.Read(nonceBytes); err != nil {
		return confirmation, err
	}
	nonce := hex.EncodeToString(nonceBytes)
	digest := PlanDigest(plan)
	issuedAt := a.now().UTC()
	expiresAt := issuedAt.Add(a.ttl)
	confirmation = Confirmation{
		PlanID:    plan.PlanID,
		Digest:    digest,
		Nonce:     nonce,
		IssuedAt:  issuedAt,
		ExpiresAt: expiresAt,
		Signature: a.sign(plan.PlanID, digest, nonce, expiresAt),
	}
	return confirmation, nil
}

type PlanDecision struct {
	Approved      bool
	PlanID        string
	Digest        string
	HighRisk      []string
	ConfirmedBy   string
	ConsumedNonce string
}

func (a *ConfirmationAuthority) Validate(ctx context.Context, plan CallPlan, confirmation Confirmation) (PlanDecision, error) {
	decision := PlanDecision{PlanID: plan.PlanID}
	if err := ctx.Err(); err != nil {
		return decision, err
	}
	if err := validatePlanShape(plan); err != nil {
		return decision, err
	}
	for _, call := range plan.Calls {
		if !call.Permitted {
			return decision, fmt.Errorf("%w: call=%q tool=%q", ErrPlanPermissionDenied, call.CallID, call.Tool)
		}
		if call.Risk == PlanRiskHigh {
			decision.HighRisk = append(decision.HighRisk, call.CallID)
		}
	}
	decision.Digest = PlanDigest(plan)
	sort.Strings(decision.HighRisk)
	if len(decision.HighRisk) == 0 {
		decision.Approved = true
		return decision, nil
	}
	if strings.TrimSpace(confirmation.Nonce) == "" || len(confirmation.Signature) == 0 {
		return decision, fmt.Errorf("%w: high-risk calls=%v", ErrPlanConfirmationRequired, decision.HighRisk)
	}
	if confirmation.PlanID != plan.PlanID || confirmation.Digest != decision.Digest {
		return decision, fmt.Errorf("%w: plan=%q digest=%q", ErrPlanConfirmationInvalid, confirmation.PlanID, confirmation.Digest)
	}
	if a.now().UTC().After(confirmation.ExpiresAt) {
		return decision, fmt.Errorf("%w: expiresAt=%s", ErrPlanConfirmationExpired, confirmation.ExpiresAt.Format(time.RFC3339))
	}
	expected := a.sign(confirmation.PlanID, confirmation.Digest, confirmation.Nonce, confirmation.ExpiresAt)
	if !hmac.Equal(expected, confirmation.Signature) {
		return decision, fmt.Errorf("%w: signature mismatch", ErrPlanConfirmationInvalid)
	}
	if a.used[confirmation.Nonce] {
		return decision, fmt.Errorf("%w: nonce=%s", ErrPlanConfirmationUsed, confirmation.Nonce)
	}
	a.used[confirmation.Nonce] = true
	decision.Approved = true
	decision.ConsumedNonce = confirmation.Nonce
	return decision, nil
}
