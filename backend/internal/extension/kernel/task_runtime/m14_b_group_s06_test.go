package task_runtime

import (
	"errors"
	"testing"
)

func m14ReconcileEvidence(state CampaignReconcileState) CampaignReconcileEvidence {
	return CampaignReconcileEvidence{State: state}
}

func m14RequireDecision(t *testing.T, evidence CampaignReconcileEvidence) CampaignReconcileDecision {
	t.Helper()
	decision, err := DecideCampaignReconciliation(evidence)
	if err != nil {
		t.Fatalf("核对判定返回错误: %v", err)
	}
	return decision
}

func TestM14BS06AbsentQueuesWithoutRetry(t *testing.T) {
	decision := m14RequireDecision(t, m14ReconcileEvidence(CampaignReconcileAbsent))
	if decision.Stage != CampaignStageQueued || decision.RunStatus != RunStatusQueued {
		t.Fatalf("absent 应回到 queued，实际 stage=%s status=%s", decision.Stage, decision.RunStatus)
	}
	if decision.AutoRetry || decision.NeedsHuman || decision.Escalated {
		t.Fatalf("absent 不得自动重试或人工，实际 autoRetry=%v needsHuman=%v escalated=%v", decision.AutoRetry, decision.NeedsHuman, decision.Escalated)
	}
	if decision.Reason != CampaignReconcileReasonAbsent {
		t.Fatalf("absent 原因码错误: %s", decision.Reason)
	}
}

func TestM14BS06RetryableAllowsAutoRetry(t *testing.T) {
	decision := m14RequireDecision(t, m14ReconcileEvidence(CampaignReconcileRetryable))
	if decision.Stage != CampaignStageQueued || decision.RunStatus != RunStatusQueued {
		t.Fatalf("retryable 应回到 queued，实际 stage=%s status=%s", decision.Stage, decision.RunStatus)
	}
	if !decision.AutoRetry {
		t.Fatalf("retryable 必须允许自动重试")
	}
	if decision.NeedsHuman {
		t.Fatalf("retryable 不应要求人工")
	}
	if decision.Reason != CampaignReconcileReasonRetryable {
		t.Fatalf("retryable 原因码错误: %s", decision.Reason)
	}
}

func TestM14BS06SettledCompletesWithoutRetry(t *testing.T) {
	decision := m14RequireDecision(t, m14ReconcileEvidence(CampaignReconcileSettled))
	if decision.Stage != CampaignStageSucceeded || decision.RunStatus != RunStatusSucceeded {
		t.Fatalf("settled 应判为 succeeded，实际 stage=%s status=%s", decision.Stage, decision.RunStatus)
	}
	if decision.AutoRetry || decision.NeedsHuman {
		t.Fatalf("settled 不得自动重试或要求人工")
	}
}

func TestM14BS06InFlightForbidsAutoRetry(t *testing.T) {
	decision := m14RequireDecision(t, m14ReconcileEvidence(CampaignReconcileInFlight))
	if decision.AutoRetry {
		t.Fatalf("in_flight 一律禁止自动重试")
	}
	if !decision.NeedsHuman || decision.Escalated {
		t.Fatalf("in_flight 要求人工但不升级，实际 needsHuman=%v escalated=%v", decision.NeedsHuman, decision.Escalated)
	}
	if decision.Stage != CampaignStageRunning || decision.RunStatus != RunStatusRunning {
		t.Fatalf("in_flight 应停留在 running，实际 stage=%s status=%s", decision.Stage, decision.RunStatus)
	}
}

func TestM14BS06AmbiguousMapsToRecoveryRequired(t *testing.T) {
	decision := m14RequireDecision(t, m14ReconcileEvidence(CampaignReconcileAmbiguous))
	if decision.Stage != CampaignStageNeedsReconciliation {
		t.Fatalf("ambiguous 必须进入 needs_reconciliation，实际 %s", decision.Stage)
	}
	if decision.RunStatus != RunStatusRecoveryRequired {
		t.Fatalf("ambiguous 必须映射到 recovery_required，实际 %s", decision.RunStatus)
	}
	if !decision.NeedsHuman || decision.Escalated || decision.AutoRetry {
		t.Fatalf("ambiguous 必须人工且禁止自动重试，实际 needsHuman=%v escalated=%v autoRetry=%v", decision.NeedsHuman, decision.Escalated, decision.AutoRetry)
	}
	if decision.Reason != CampaignReconcileReasonAmbiguous {
		t.Fatalf("ambiguous 原因码错误: %s", decision.Reason)
	}
}

func TestM14BS06BlockedMapsToManualIntervention(t *testing.T) {
	decision := m14RequireDecision(t, m14ReconcileEvidence(CampaignReconcileBlocked))
	if decision.Stage != CampaignStageNeedsReconciliation || decision.RunStatus != RunStatusManualIntervention {
		t.Fatalf("blocked 应判为 needs_reconciliation/manual_intervention，实际 stage=%s status=%s", decision.Stage, decision.RunStatus)
	}
	if !decision.NeedsHuman || !decision.Escalated || decision.AutoRetry {
		t.Fatalf("blocked 必须升级人工并禁止自动重试，实际 needsHuman=%v escalated=%v autoRetry=%v", decision.NeedsHuman, decision.Escalated, decision.AutoRetry)
	}
	if decision.Reason != CampaignReconcileReasonBlocked {
		t.Fatalf("blocked 原因码错误: %s", decision.Reason)
	}
}

func TestM14BS06UnknownEffectNeverSettles(t *testing.T) {
	for _, state := range []CampaignReconcileState{
		CampaignReconcileAbsent, CampaignReconcileRetryable, CampaignReconcileSettled, CampaignReconcileInFlight,
	} {
		evidence := CampaignReconcileEvidence{State: state, EffectUnknown: true}
		decision := m14RequireDecision(t, evidence)
		if decision.Stage != CampaignStageNeedsReconciliation {
			t.Fatalf("未知副作用 %s 必须进入 needs_reconciliation，实际 %s", state, decision.Stage)
		}
		if decision.RunStatus != RunStatusManualIntervention || !decision.NeedsHuman || !decision.Escalated {
			t.Fatalf("未知副作用 %s 必须升级人工，实际 status=%s needsHuman=%v escalated=%v", state, decision.RunStatus, decision.NeedsHuman, decision.Escalated)
		}
		if decision.AutoRetry {
			t.Fatalf("未知副作用 %s 不得自动重试", state)
		}
		if decision.Reason != CampaignReconcileReasonUnknown {
			t.Fatalf("未知副作用原因码错误: %s", decision.Reason)
		}
	}
	unknown := m14RequireDecision(t, CampaignReconcileEvidence{State: CampaignReconcileAmbiguous, EffectUnknown: true})
	if unknown.Stage != CampaignStageNeedsReconciliation || unknown.RunStatus != RunStatusRecoveryRequired {
		t.Fatalf("未知副作用 + ambiguous 应保持 recovery_required，实际 status=%s", unknown.RunStatus)
	}
}

func TestM14BS06LedgerSettledReconciliationRetryableBlocks(t *testing.T) {
	evidence := CampaignReconcileEvidence{
		State:               CampaignReconcileSettled,
		LedgerState:         CampaignReconcileSettled,
		ReconciliationState: CampaignReconcileRetryable,
	}
	if !CampaignReconcileConflicts(evidence) {
		t.Fatalf("账已送达但核对为未送达必须判定冲突")
	}
	decision := m14RequireDecision(t, evidence)
	if decision.Stage != CampaignStageNeedsReconciliation || decision.RunStatus != RunStatusManualIntervention {
		t.Fatalf("冲突必须升级为 blocked，实际 stage=%s status=%s", decision.Stage, decision.RunStatus)
	}
	if decision.Reason != CampaignReconcileReasonConflict || !decision.Escalated || decision.AutoRetry {
		t.Fatalf("冲突原因码/升级/重试标记错误: %+v", decision)
	}
}

func TestM14BS06LedgerRetryableReconciliationSettledBlocks(t *testing.T) {
	evidence := CampaignReconcileEvidence{
		State:               CampaignReconcileRetryable,
		LedgerState:         CampaignReconcileRetryable,
		ReconciliationState: CampaignReconcileSettled,
	}
	if !CampaignReconcileConflicts(evidence) {
		t.Fatalf("账未送达但核对为已送达必须判定冲突")
	}
	decision := m14RequireDecision(t, evidence)
	if decision.State != CampaignReconcileBlocked || decision.RunStatus != RunStatusManualIntervention {
		t.Fatalf("反向冲突必须升级为 blocked，实际 state=%s status=%s", decision.State, decision.RunStatus)
	}
	if decision.AutoRetry {
		t.Fatalf("冲突结论不得自动重试")
	}
}

func TestM14BS06OnlyRetryableAutoRetries(t *testing.T) {
	states := []CampaignReconcileState{
		CampaignReconcileAbsent, CampaignReconcileRetryable, CampaignReconcileSettled,
		CampaignReconcileInFlight, CampaignReconcileAmbiguous, CampaignReconcileBlocked,
	}
	for _, state := range states {
		decision := m14RequireDecision(t, m14ReconcileEvidence(state))
		if state.AutoRetryAllowed() != (state == CampaignReconcileRetryable) {
			t.Fatalf("%s 的状态级自动重试判定错误: %v", state, state.AutoRetryAllowed())
		}
		if decision.AutoRetry != state.AutoRetryAllowed() {
			t.Fatalf("%s 的自动重试判定与状态级判定不一致: %v", state, decision.AutoRetry)
		}
		if decision.NeedsHuman != state.RequiresManualReview() {
			t.Fatalf("%s 的人工判定与 journal 语义不一致: %v", state, decision.NeedsHuman)
		}
		if !decision.State.Valid() {
			t.Fatalf("%s 的判定状态非法", state)
		}
	}
}

func TestM14BS06InvalidInputRejected(t *testing.T) {
	if _, err := DecideCampaignReconciliation(CampaignReconcileEvidence{}); !errors.Is(err, ErrCampaignReconcileInput) {
		t.Fatalf("空状态必须报错并包装原因，实际 %v", err)
	}
	if _, err := DecideCampaignReconciliation(CampaignReconcileEvidence{State: "unknown"}); !errors.Is(err, ErrCampaignReconcileInput) {
		t.Fatalf("未知状态必须报错，实际 %v", err)
	}
	bad := CampaignReconcileEvidence{State: CampaignReconcileSettled, LedgerState: "delivered_like"}
	if _, err := DecideCampaignReconciliation(bad); !errors.Is(err, ErrCampaignReconcileInput) {
		t.Fatalf("非法账状态必须报错，实际 %v", err)
	}
	if _, err := CampaignReconcileStateOf(" nope "); !errors.Is(err, ErrCampaignReconcileInput) {
		t.Fatalf("字符串解析必须报错，实际 %v", err)
	}
	if state, err := CampaignReconcileStateOf(" retryable "); err != nil || state != CampaignReconcileRetryable {
		t.Fatalf("合法字符串解析失败: state=%s err=%v", state, err)
	}
}

func TestM14BS06StagesStayConsistent(t *testing.T) {
	pairs := map[CampaignReconcileState]struct {
		stage  CampaignStageState
		status TaskRunStatus
	}{
		CampaignReconcileAbsent:    {CampaignStageQueued, RunStatusQueued},
		CampaignReconcileRetryable: {CampaignStageQueued, RunStatusQueued},
		CampaignReconcileSettled:   {CampaignStageSucceeded, RunStatusSucceeded},
		CampaignReconcileInFlight:  {CampaignStageRunning, RunStatusRunning},
		CampaignReconcileAmbiguous: {CampaignStageNeedsReconciliation, RunStatusRecoveryRequired},
		CampaignReconcileBlocked:   {CampaignStageNeedsReconciliation, RunStatusManualIntervention},
	}
	for state, want := range pairs {
		decision := m14RequireDecision(t, m14ReconcileEvidence(state))
		if decision.Stage != want.stage || decision.RunStatus != want.status {
			t.Fatalf("%s 的映射错误: stage=%s/%s status=%s/%s", state, decision.Stage, want.stage, decision.RunStatus, want.status)
		}
		if !decision.Stage.Valid() {
			t.Fatalf("%s 映射出的阶段非法", state)
		}
		if decision.Stage.NeedsHuman() && !decision.NeedsHuman {
			t.Fatalf("%s 进入 needs_reconciliation 却未标记人工", state)
		}
		if decision.Stage == CampaignStageSucceeded && state != CampaignReconcileSettled {
			t.Fatalf("%s 不得映射到终态成功", state)
		}
		if decision.Reason == "" {
			t.Fatalf("%s 缺少原因码", state)
		}
	}
}
