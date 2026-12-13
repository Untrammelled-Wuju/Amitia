package providerrouter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/providerrouter/contract"
)

// ReceiptVerdict 是可信执行回执查询对一条未决回执给出的三态结论。
type ReceiptVerdict string

const (
	ReceiptVerdictApplied      ReceiptVerdict = "applied"
	ReceiptVerdictNotApplied   ReceiptVerdict = "not_applied"
	ReceiptVerdictUnverifiable ReceiptVerdict = "unverifiable"
)

func (v ReceiptVerdict) Valid() bool {
	switch v {
	case ReceiptVerdictApplied, ReceiptVerdictNotApplied, ReceiptVerdictUnverifiable:
		return true
	}
	return false
}

// TrustedReceiptQuery 由可信装配注入：对一条未决回执向权威执行面查询真实结果，
// 返回三态结论与权威输出。未提供或查询失败时 Router 一律 fail-closed，绝不凭
// 调用方自带的零散证据放行。
type TrustedReceiptQuery func(ctx context.Context, receipt Receipt) (ReceiptVerdict, json.RawMessage, error)

// ReconcileRequest 定位一条待对账回执。
type ReconcileRequest struct {
	ScopeKey       string
	IdempotencyKey string
	Attempt        int
}

// ReconcileResult 是对账结论：已生效时给出原始输出；确证未生效时允许重试；
// 无法核实时保持未知并拒绝任何状态推进。
type ReconcileResult struct {
	Receipt      Receipt
	Verdict      ReceiptVerdict
	Output       json.RawMessage
	RetryAllowed bool
}

var ErrNoTrustedReceiptQuery = errors.New("providerrouter: 缺少可信回执查询，无法对账")

type receiptVerdictEvidence struct {
	Verdict   string `json:"verdict"`
	Source    string `json:"source"`
	CheckedAt string `json:"checkedAt"`
}

const trustedReceiptEvidenceSource = "trusted-receipt-query"

func encodeReceiptVerdictEvidence(verdict ReceiptVerdict, now time.Time) (json.RawMessage, error) {
	encoded, err := json.Marshal(receiptVerdictEvidence{
		Verdict:   string(verdict),
		Source:    trustedReceiptEvidenceSource,
		CheckedAt: now.UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		return nil, fmt.Errorf("providerrouter: 编码对账结论失败: %w", err)
	}
	return encoded, nil
}

func decodeReceiptVerdictEvidence(raw json.RawMessage) (ReceiptVerdict, bool) {
	if len(raw) == 0 {
		return "", false
	}
	var payload receiptVerdictEvidence
	if err := json.Unmarshal(raw, &payload); err != nil {
		return "", false
	}
	if payload.Source != trustedReceiptEvidenceSource {
		return "", false
	}
	verdict := ReceiptVerdict(strings.TrimSpace(payload.Verdict))
	if !verdict.Valid() {
		return "", false
	}
	return verdict, true
}

// Reconcile 用可信回执查询对一条未决回执做安全对账：
//   - applied：把权威输出落到回执并推进到 verified，之后同键重放原结果，不重复执行；
//   - not_applied：把结论持久化到回执证据，允许后续同键派发开新 attempt 重试一次；
//   - unverifiable / 查询出错 / 缺少可信查询：不回退、不推进、明确 unknown。
//
// 该入口不接受调用方自带的核验证据，杜绝人工点击重试、无指纹或模拟验证绕过。
func (r *Router) Reconcile(ctx context.Context, req ReconcileRequest) (ReconcileResult, error) {
	if r == nil {
		return ReconcileResult{}, errors.New("providerrouter: Router 未初始化")
	}
	if err := ctxErr(ctx); err != nil {
		return ReconcileResult{}, err
	}
	if err := validateReceiptKey(Receipt{ScopeKey: req.ScopeKey, IdempotencyKey: req.IdempotencyKey, Attempt: req.Attempt}); err != nil {
		return ReconcileResult{}, &DispatchError{Reason: ReasonRejected, Cause: err}
	}
	if r.trustedQuery == nil {
		return ReconcileResult{Verdict: ReceiptVerdictUnverifiable},
			&DispatchError{Reason: ReasonUnknown, ServiceID: "", Cause: ErrNoTrustedReceiptQuery}
	}
	current, found, err := r.receipts.Get(ctx, req.ScopeKey, req.IdempotencyKey, req.Attempt)
	if err != nil {
		return ReconcileResult{}, &DispatchError{Reason: ReasonUnavailable, Cause: err}
	}
	if !found {
		return ReconcileResult{Verdict: ReceiptVerdictUnverifiable},
			&DispatchError{
				Reason:    ReasonUnknown,
				ServiceID: current.ServiceID,
				Cause:     fmt.Errorf("待对账回执不存在 scope=%q key=%q attempt=%d", req.ScopeKey, req.IdempotencyKey, req.Attempt),
			}
	}
	if strings.TrimSpace(current.InputDigest) == "" {
		return ReconcileResult{Receipt: current, Verdict: ReceiptVerdictUnverifiable},
			&DispatchError{
				Reason:     ReasonUnknown,
				ServiceID:  current.ServiceID,
				ProviderID: current.ProviderID,
				Cause:      fmt.Errorf("回执缺少请求指纹，无法证明与本次调用同一请求 scope=%q key=%q attempt=%d", req.ScopeKey, req.IdempotencyKey, req.Attempt),
			}
	}
	verdict, output, err := r.trustedQuery(ctx, current)
	if err != nil {
		return ReconcileResult{Receipt: current, Verdict: ReceiptVerdictUnverifiable},
			&DispatchError{Reason: ReasonUnknown, ServiceID: current.ServiceID, ProviderID: current.ProviderID, Cause: err}
	}
	if !verdict.Valid() {
		return ReconcileResult{Receipt: current, Verdict: ReceiptVerdictUnverifiable},
			&DispatchError{
				Reason:     ReasonUnknown,
				ServiceID:  current.ServiceID,
				ProviderID: current.ProviderID,
				Cause:      fmt.Errorf("可信回执查询返回非法结论 %q", verdict),
			}
	}
	switch verdict {
	case ReceiptVerdictApplied:
		settled, settleErr := r.settleReceiptApplied(ctx, current, output)
		if settleErr != nil {
			return ReconcileResult{Receipt: current, Verdict: ReceiptVerdictUnverifiable},
				&DispatchError{Reason: ReasonUnknown, ServiceID: current.ServiceID, ProviderID: current.ProviderID, Cause: settleErr}
		}
		return ReconcileResult{Receipt: settled, Verdict: ReceiptVerdictApplied, Output: contract.CloneRaw(output)}, nil
	case ReceiptVerdictNotApplied:
		settled, settleErr := r.recordReceiptNotApplied(ctx, current)
		if settleErr != nil {
			return ReconcileResult{Receipt: current, Verdict: ReceiptVerdictUnverifiable},
				&DispatchError{Reason: ReasonUnknown, ServiceID: current.ServiceID, ProviderID: current.ProviderID, Cause: settleErr}
		}
		return ReconcileResult{Receipt: settled, Verdict: ReceiptVerdictNotApplied, RetryAllowed: true}, nil
	default:
		return ReconcileResult{Receipt: current, Verdict: ReceiptVerdictUnverifiable},
			&DispatchError{
				Reason:     ReasonUnknown,
				ServiceID:  current.ServiceID,
				ProviderID: current.ProviderID,
				Cause:      fmt.Errorf("可信回执查询无法核实 scope=%q key=%q attempt=%d", req.ScopeKey, req.IdempotencyKey, req.Attempt),
			}
	}
}

func (r *Router) settleReceiptApplied(ctx context.Context, receipt Receipt, output json.RawMessage) (Receipt, error) {
	current := receipt
	if current.State == ReceiptInvoked {
		evidence, err := encodeReceiptVerdictEvidence(ReceiptVerdictApplied, r.now())
		if err != nil {
			return Receipt{}, err
		}
		advanced, err := r.receipts.Advance(ctx, current.ScopeKey, current.IdempotencyKey, current.Attempt, ReceiptReceipted, nil, evidence)
		if err != nil {
			return Receipt{}, err
		}
		current = advanced
	}
	if current.State == ReceiptReceipted {
		encoded, err := encodeReceiptVerdictEvidence(ReceiptVerdictApplied, r.now())
		if err != nil {
			return Receipt{}, err
		}
		settledOutput := contract.CloneRaw(output)
		if len(settledOutput) == 0 {
			settledOutput = contract.CloneRaw(current.Output)
		}
		advanced, err := r.receipts.Advance(ctx, current.ScopeKey, current.IdempotencyKey, current.Attempt, ReceiptVerified, settledOutput, encoded)
		if err != nil {
			return Receipt{}, err
		}
		current = advanced
	}
	if current.State != ReceiptVerified {
		return Receipt{}, fmt.Errorf("%w: scope=%q key=%q attempt=%d 当前状态 %q 不能推进为已生效",
			ErrReceiptStateConflict, current.ScopeKey, current.IdempotencyKey, current.Attempt, current.State)
	}
	return current, nil
}

func (r *Router) recordReceiptNotApplied(ctx context.Context, receipt Receipt) (Receipt, error) {
	if receipt.State == ReceiptVerified {
		return Receipt{}, fmt.Errorf("%w: scope=%q key=%q attempt=%d 已核验回执不得改判为未生效",
			ErrReceiptStateConflict, receipt.ScopeKey, receipt.IdempotencyKey, receipt.Attempt)
	}
	if receipt.State == ReceiptReceipted {
		verdict, ok := decodeReceiptVerdictEvidence(receipt.Receipt)
		if ok && verdict == ReceiptVerdictNotApplied {
			return receipt, nil
		}
	}
	evidence, err := encodeReceiptVerdictEvidence(ReceiptVerdictNotApplied, r.now())
	if err != nil {
		return Receipt{}, err
	}
	advanced, err := r.receipts.Advance(ctx, receipt.ScopeKey, receipt.IdempotencyKey, receipt.Attempt, ReceiptReceipted, nil, evidence)
	if err != nil {
		return Receipt{}, err
	}
	return advanced, nil
}
