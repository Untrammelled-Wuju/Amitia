//go:build rsi_plancheck

package execution

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func testAuthority() *ConfirmationAuthority {
	return NewConfirmationAuthority([]byte("test-key"))
}

func lowPlan() CallPlan {
	return CallPlan{PlanID: "plan-1", Calls: []PlannedCall{
		{CallID: "c1", Tool: "ui.navigate", Risk: PlanRiskLow, Args: map[string]interface{}{"route": "/settings"}, Permitted: true},
	}}
}

func highPlan() CallPlan {
	return CallPlan{PlanID: "plan-2", Calls: []PlannedCall{
		{CallID: "c1", Tool: "file.read", Risk: PlanRiskLow, Args: map[string]interface{}{"path": "a"}, Permitted: true},
		{CallID: "c2", Tool: "file.write", Risk: PlanRiskHigh, Args: map[string]interface{}{"path": "a", "content": "x"}, RequiredArgs: []string{"path", "content"}, Permitted: true},
	}}
}

func TestCallPlanAllowsLowRiskWithoutConfirmation(t *testing.T) {
	authority := testAuthority()
	decision, err := authority.Validate(context.Background(), lowPlan(), Confirmation{})
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	if !decision.Approved || len(decision.HighRisk) != 0 {
		t.Fatalf("decision=%+v", decision)
	}
	t.Logf("m09-s04 low_risk approved=true confirmation=none")
}

func TestCallPlanRequiresConfirmationForHighRisk(t *testing.T) {
	authority := testAuthority()
	_, err := authority.Validate(context.Background(), highPlan(), Confirmation{})
	if !errors.Is(err, ErrPlanConfirmationRequired) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m09-s04 high_risk confirmation_required=true")
}

func TestCallPlanAcceptsIssuedConfirmation(t *testing.T) {
	authority := testAuthority()
	confirmation, err := authority.Issue(context.Background(), highPlan(), "user-1")
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	decision, err := authority.Validate(context.Background(), highPlan(), confirmation)
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	if !decision.Approved || decision.ConsumedNonce != confirmation.Nonce {
		t.Fatalf("decision=%+v", decision)
	}
	t.Logf("m09-s04 confirmation consumed=true")
}

func TestCallPlanRejectsReplayedConfirmation(t *testing.T) {
	authority := testAuthority()
	confirmation, err := authority.Issue(context.Background(), highPlan(), "user-1")
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if _, err := authority.Validate(context.Background(), highPlan(), confirmation); err != nil {
		t.Fatalf("first: %v", err)
	}
	if _, err := authority.Validate(context.Background(), highPlan(), confirmation); !errors.Is(err, ErrPlanConfirmationUsed) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m09-s04 replay rejected=true")
}

func TestCallPlanRejectsConfirmationForOtherPlan(t *testing.T) {
	authority := testAuthority()
	other := highPlan()
	other.PlanID = "plan-other"
	confirmation, err := authority.Issue(context.Background(), other, "user-1")
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if _, err := authority.Validate(context.Background(), highPlan(), confirmation); !errors.Is(err, ErrPlanConfirmationInvalid) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m09-s04 wrong_plan rejected=true")
}

func TestCallPlanRejectsExpiredConfirmation(t *testing.T) {
	authority := testAuthority()
	confirmation, err := authority.Issue(context.Background(), highPlan(), "user-1")
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	authority.now = func() time.Time { return confirmation.ExpiresAt.Add(time.Minute) }
	if _, err := authority.Validate(context.Background(), highPlan(), confirmation); !errors.Is(err, ErrPlanConfirmationExpired) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m09-s04 expired rejected=true")
}

func TestCallPlanRejectsUnpermittedCall(t *testing.T) {
	authority := testAuthority()
	plan := highPlan()
	plan.Calls[1].Permitted = false
	if _, err := authority.Issue(context.Background(), plan, "user-1"); !errors.Is(err, ErrPlanPermissionDenied) {
		t.Fatalf("issue err=%v", err)
	}
	if _, err := authority.Validate(context.Background(), plan, Confirmation{Nonce: "forged", Signature: []byte("x")}); !errors.Is(err, ErrPlanPermissionDenied) {
		t.Fatalf("validate err=%v", err)
	}
	t.Logf("m09-s04 permission_denied cannot_confirm=true")
}

func TestCallPlanRejectsDuplicateCallID(t *testing.T) {
	plan := lowPlan()
	plan.Calls = append(plan.Calls, plan.Calls[0])
	if err := validatePlanShape(plan); !errors.Is(err, ErrPlanInvalid) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m09-s04 duplicate_call rejected=true")
}

func TestCallPlanRejectsEmptyPlan(t *testing.T) {
	if err := validatePlanShape(CallPlan{PlanID: "x"}); !errors.Is(err, ErrPlanInvalid) {
		t.Fatalf("err=%v", err)
	}
	if err := validatePlanShape(CallPlan{Calls: []PlannedCall{{CallID: "c", Tool: "t", Risk: PlanRiskLow}}}); !errors.Is(err, ErrPlanInvalid) {
		t.Fatalf("empty id err=%v", err)
	}
	t.Logf("m09-s04 empty_plan rejected=true")
}

func TestCallPlanRejectsTooManyCalls(t *testing.T) {
	plan := CallPlan{PlanID: "big"}
	for index := 0; index < 17; index++ {
		plan.Calls = append(plan.Calls, PlannedCall{CallID: string(rune('a' + index)), Tool: "t", Risk: PlanRiskLow, Permitted: true})
	}
	if err := validatePlanShape(plan); !errors.Is(err, ErrPlanInvalid) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m09-s04 too_many rejected=true")
}

func TestCallPlanRejectsMissingArguments(t *testing.T) {
	plan := highPlan()
	delete(plan.Calls[1].Args, "content")
	if err := validatePlanShape(plan); !errors.Is(err, ErrPlanInvalid) || !strings.Contains(err.Error(), "content") {
		t.Fatalf("err=%v", err)
	}
	plan.Calls[1].Args["content"] = "   "
	if err := validatePlanShape(plan); !errors.Is(err, ErrPlanInvalid) {
		t.Fatalf("empty arg err=%v", err)
	}
	t.Logf("m09-s04 missing_args rejected=true")
}

func TestCallPlanRejectsUnknownRisk(t *testing.T) {
	plan := lowPlan()
	plan.Calls[0].Risk = "critical"
	if err := validatePlanShape(plan); !errors.Is(err, ErrPlanInvalid) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m09-s04 unknown_risk rejected=true")
}

func TestCallPlanRejectsForgedSignature(t *testing.T) {
	authority := testAuthority()
	confirmation, err := authority.Issue(context.Background(), highPlan(), "user-1")
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	confirmation.Signature[0] ^= 0xff
	if _, err := authority.Validate(context.Background(), highPlan(), confirmation); !errors.Is(err, ErrPlanConfirmationInvalid) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m09-s04 forged rejected=true")
}

func TestCallPlanIssueRequiresConfirmer(t *testing.T) {
	authority := testAuthority()
	if _, err := authority.Issue(context.Background(), highPlan(), " "); !errors.Is(err, ErrPlanInvalid) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m09-s04 confirmer required=true")
}
