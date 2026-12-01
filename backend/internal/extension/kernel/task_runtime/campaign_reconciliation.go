package task_runtime

import (
	"errors"
	"fmt"
	"strings"
)

var ErrCampaignReconcileInput = errors.New("阶段核对：输入非法")

type CampaignStageState string

const (
	CampaignStageQueued              CampaignStageState = "queued"
	CampaignStageRunning             CampaignStageState = "running"
	CampaignStagePaused              CampaignStageState = "paused"
	CampaignStageNeedsReconciliation CampaignStageState = "needs_reconciliation"
	CampaignStageCancelled           CampaignStageState = "cancelled"
	CampaignStageSucceeded           CampaignStageState = "succeeded"
	CampaignStageFailed              CampaignStageState = "failed"
)

func (s CampaignStageState) Valid() bool {
	switch s {
	case CampaignStageQueued, CampaignStageRunning, CampaignStagePaused, CampaignStageNeedsReconciliation,
		CampaignStageCancelled, CampaignStageSucceeded, CampaignStageFailed:
		return true
	}
	return false
}

func (s CampaignStageState) Terminal() bool {
	return s == CampaignStageCancelled || s == CampaignStageSucceeded || s == CampaignStageFailed
}

func (s CampaignStageState) NeedsHuman() bool {
	return s == CampaignStageNeedsReconciliation
}

type CampaignReconcileState string

const (
	CampaignReconcileAbsent    CampaignReconcileState = "absent"
	CampaignReconcileRetryable CampaignReconcileState = "retryable"
	CampaignReconcileSettled   CampaignReconcileState = "settled"
	CampaignReconcileInFlight  CampaignReconcileState = "in_flight"
	CampaignReconcileAmbiguous CampaignReconcileState = "ambiguous"
	CampaignReconcileBlocked   CampaignReconcileState = "blocked"
)

func (s CampaignReconcileState) Valid() bool {
	switch s {
	case CampaignReconcileAbsent, CampaignReconcileRetryable, CampaignReconcileSettled,
		CampaignReconcileInFlight, CampaignReconcileAmbiguous, CampaignReconcileBlocked:
		return true
	}
	return false
}

func (s CampaignReconcileState) AutoRetryAllowed() bool {
	return s == CampaignReconcileRetryable
}

func (s CampaignReconcileState) RequiresManualReview() bool {
	return s == CampaignReconcileInFlight || s == CampaignReconcileAmbiguous || s == CampaignReconcileBlocked
}

func (s CampaignReconcileState) severity() int {
	switch s {
	case CampaignReconcileRetryable:
		return 1
	case CampaignReconcileSettled:
		return 2
	case CampaignReconcileInFlight:
		return 3
	case CampaignReconcileAmbiguous:
		return 4
	case CampaignReconcileBlocked:
		return 5
	}
	return 0
}

const (
	CampaignReconcileReasonAbsent    = "reconcile_absent_stage_not_started"
	CampaignReconcileReasonRetryable = "reconcile_retryable_confirmed_not_delivered"
	CampaignReconcileReasonSettled   = "reconcile_settled_confirmed_delivered"
	CampaignReconcileReasonInFlight  = "reconcile_in_flight_receipt_pending"
	CampaignReconcileReasonAmbiguous = "reconcile_ambiguous_side_effect_unknown"
	CampaignReconcileReasonBlocked   = "reconcile_blocked_irreconcilable"
	CampaignReconcileReasonConflict  = "reconcile_blocked_evidence_conflict"
	CampaignReconcileReasonUnknown   = "reconcile_blocked_unknown_effect_unreconciled"
)

type CampaignReconcileEvidence struct {
	State               CampaignReconcileState
	LedgerState         CampaignReconcileState
	ReconciliationState CampaignReconcileState
	EffectUnknown       bool
}

type CampaignReconcileDecision struct {
	State      CampaignReconcileState
	Stage      CampaignStageState
	RunStatus  TaskRunStatus
	NeedsHuman bool
	AutoRetry  bool
	Escalated  bool
	Reason     string
}

func CampaignReconcileConflicts(evidence CampaignReconcileEvidence) bool {
	ledger := evidence.LedgerState
	reconciliation := evidence.ReconciliationState
	if !ledger.Valid() || !reconciliation.Valid() {
		return false
	}
	return (ledger == CampaignReconcileSettled && reconciliation == CampaignReconcileRetryable) ||
		(ledger == CampaignReconcileRetryable && reconciliation == CampaignReconcileSettled)
}

func DecideCampaignReconciliation(evidence CampaignReconcileEvidence) (CampaignReconcileDecision, error) {
	if !evidence.State.Valid() {
		return CampaignReconcileDecision{}, fmt.Errorf("%w: state=%q", ErrCampaignReconcileInput, evidence.State)
	}
	if evidence.LedgerState != "" && !evidence.LedgerState.Valid() {
		return CampaignReconcileDecision{}, fmt.Errorf("%w: ledgerState=%q", ErrCampaignReconcileInput, evidence.LedgerState)
	}
	if evidence.ReconciliationState != "" && !evidence.ReconciliationState.Valid() {
		return CampaignReconcileDecision{}, fmt.Errorf("%w: reconciliationState=%q", ErrCampaignReconcileInput, evidence.ReconciliationState)
	}
	if evidence.EffectUnknown && evidence.State != CampaignReconcileAmbiguous && evidence.State != CampaignReconcileBlocked {
		return campaignReconcileBlocked(CampaignReconcileReasonUnknown), nil
	}
	if CampaignReconcileConflicts(evidence) {
		return campaignReconcileBlocked(CampaignReconcileReasonConflict), nil
	}
	switch evidence.State {
	case CampaignReconcileAbsent:
		return CampaignReconcileDecision{
			State:     CampaignReconcileAbsent,
			Stage:     CampaignStageQueued,
			RunStatus: RunStatusQueued,
			Reason:    CampaignReconcileReasonAbsent,
		}, nil
	case CampaignReconcileRetryable:
		return CampaignReconcileDecision{
			State:     CampaignReconcileRetryable,
			Stage:     CampaignStageQueued,
			RunStatus: RunStatusQueued,
			AutoRetry: evidence.State.AutoRetryAllowed(),
			Reason:    CampaignReconcileReasonRetryable,
		}, nil
	case CampaignReconcileSettled:
		return CampaignReconcileDecision{
			State:     CampaignReconcileSettled,
			Stage:     CampaignStageSucceeded,
			RunStatus: RunStatusSucceeded,
			Reason:    CampaignReconcileReasonSettled,
		}, nil
	case CampaignReconcileInFlight:
		return CampaignReconcileDecision{
			State:      CampaignReconcileInFlight,
			Stage:      CampaignStageRunning,
			RunStatus:  RunStatusRunning,
			NeedsHuman: true,
			Reason:     CampaignReconcileReasonInFlight,
		}, nil
	case CampaignReconcileAmbiguous:
		return CampaignReconcileDecision{
			State:      CampaignReconcileAmbiguous,
			Stage:      CampaignStageNeedsReconciliation,
			RunStatus:  RunStatusRecoveryRequired,
			NeedsHuman: true,
			Reason:     CampaignReconcileReasonAmbiguous,
		}, nil
	case CampaignReconcileBlocked:
		return campaignReconcileBlocked(CampaignReconcileReasonBlocked), nil
	}
	return CampaignReconcileDecision{}, fmt.Errorf("%w: state=%q 无法判定", ErrCampaignReconcileInput, evidence.State)
}

func campaignReconcileBlocked(reason string) CampaignReconcileDecision {
	return CampaignReconcileDecision{
		State:      CampaignReconcileBlocked,
		Stage:      CampaignStageNeedsReconciliation,
		RunStatus:  RunStatusManualIntervention,
		NeedsHuman: true,
		Escalated:  true,
		Reason:     reason,
	}
}

func CampaignReconcileStateOf(raw string) (CampaignReconcileState, error) {
	state := CampaignReconcileState(strings.TrimSpace(raw))
	if !state.Valid() {
		return "", fmt.Errorf("%w: state=%q", ErrCampaignReconcileInput, raw)
	}
	return state, nil
}
