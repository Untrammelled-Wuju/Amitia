package contract

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
)

type InvokeRequest struct {
	ServiceID      string
	ContractHash   string
	ProviderID     string
	ScopeKey       string
	InvocationID   string
	IdempotencyKey string
	Attempt        int
	Input          json.RawMessage
}

type InvokeResult struct {
	Output  json.RawMessage
	Receipt json.RawMessage
}

type DispatchRequest struct {
	ServiceID      string
	ContractHash   string
	ScopeKey       string
	InvocationID   string
	IdempotencyKey string
	Input          json.RawMessage

	Placement           string
	ApprovalToken       string
	PreferredProviderID string
	Scope               plugincontract.ServiceScope
	ReadOnly            bool
	ExpectedGeneration  uint64
	RootID              string
	ParentID            string
	DeviceID            string
	TraceID             string
}

type DispatchResult struct {
	ProviderID   string
	Output       json.RawMessage
	Trace        Trace
	Receipt      Receipt
	Fallback     bool
	FallbackFrom string
	Attempts     []DispatchAttempt
}

type DispatchAttempt struct {
	ProviderID string `json:"providerId"`
	Error      string `json:"error,omitempty"`
}

// ReceiptEvidence 是回退成功后写入最终回执 evidence 的失败链账本：既保留实际
// 服务者的原始回执证据，也记录每个真实调用过的 provider 及其原始失败原因。
type ReceiptEvidence struct {
	ProviderReceipt json.RawMessage   `json:"providerReceipt,omitempty"`
	Fallback        bool              `json:"fallback,omitempty"`
	FallbackFrom    string            `json:"fallbackFrom,omitempty"`
	Attempts        []DispatchAttempt `json:"attempts,omitempty"`
}

type Candidate struct {
	ProviderID string
	Priority   int
	Trust      string
}

type Rejection struct {
	ProviderID string
	Gate       string
	Reason     string
}

type Trace struct {
	TraceID      string
	RootID       string
	InvocationID string
	ParentID     string
	DeviceID     string
	ServiceID    string
	ProviderID   string
	Selection    []Candidate
	Rejections   []Rejection
}

type ReceiptState string

const (
	ReceiptInvoked   ReceiptState = "invoked"
	ReceiptReceipted ReceiptState = "receipted"
	ReceiptVerified  ReceiptState = "verified"
)

func (s ReceiptState) Valid() bool {
	switch s {
	case ReceiptInvoked, ReceiptReceipted, ReceiptVerified:
		return true
	}
	return false
}

func (s ReceiptState) Rank() int {
	switch s {
	case ReceiptInvoked:
		return 0
	case ReceiptReceipted:
		return 1
	case ReceiptVerified:
		return 2
	}
	return -1
}

func (s ReceiptState) ReceiptPresent() bool {
	return s.Rank() >= ReceiptReceipted.Rank()
}

type Receipt struct {
	ScopeKey       string
	IdempotencyKey string
	Attempt        int
	InvocationID   string
	ServiceID      string
	ProviderID     string
	ContractHash   string
	InputDigest    string
	State          ReceiptState
	Output         json.RawMessage
	Receipt        json.RawMessage
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (r Receipt) Clone() Receipt {
	r.Output = CloneRaw(r.Output)
	r.Receipt = CloneRaw(r.Receipt)
	return r
}

func CloneRaw(value json.RawMessage) json.RawMessage {
	if value == nil {
		return nil
	}
	return append(json.RawMessage(nil), value...)
}

var (
	ErrNoBuiltin   = errors.New("providerrouter: 该服务没有任何内置实现")
	ErrUnavailable = errors.New("providerrouter: 该服务有实现但当前不可用")
	ErrUnknown     = errors.New("providerrouter: 已派发但回执未知，禁止重试")
	ErrRejected    = errors.New("providerrouter: 前置闸拒绝派发")
	ErrTrustOrder  = errors.New("providerrouter: 选中提供者的信任等级低于被压制的候选")

	// ErrIdempotencyConflict 表示同一 scopeKey+idempotencyKey 下出现了与既有回执
	// 不一致的 service/contractHash/scope/input 指纹；此时必须拒绝，不得复用旧结果。
	ErrIdempotencyConflict = errors.New("providerrouter: 幂等键请求指纹冲突")
)

type Reason string

const (
	ReasonNoBuiltin   Reason = "no_builtin"
	ReasonUnavailable Reason = "unavailable"
	ReasonUnknown     Reason = "unknown"
	ReasonRejected    Reason = "rejected"
)

func (r Reason) Sentinel() error {
	switch r {
	case ReasonNoBuiltin:
		return ErrNoBuiltin
	case ReasonUnavailable:
		return ErrUnavailable
	case ReasonUnknown:
		return ErrUnknown
	case ReasonRejected:
		return ErrRejected
	}
	return nil
}

func (r Reason) Valid() bool {
	return r.Sentinel() != nil
}

func (r Reason) RetrySafe() bool {
	return r.Valid() && r != ReasonUnknown
}

type DispatchError struct {
	Reason     Reason
	ServiceID  string
	ProviderID string
	Cause      error
	Attempts   []DispatchAttempt
}

func (e *DispatchError) Error() string {
	if e == nil {
		return ""
	}
	message := "providerrouter: 服务派发失败"
	if e.ServiceID != "" {
		message += fmt.Sprintf("，service=%q", e.ServiceID)
	}
	if e.ProviderID != "" {
		message += fmt.Sprintf("，provider=%q", e.ProviderID)
	}
	message += fmt.Sprintf("，reason=%s", e.Reason)
	if e.Cause != nil {
		message += "：" + e.Cause.Error()
	}
	return message
}

func (e *DispatchError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

func (e *DispatchError) DispatchReason() Reason {
	if e == nil {
		return ""
	}
	return e.Reason
}

func (e *DispatchError) RetrySafe() bool {
	if e == nil {
		return false
	}
	return e.Reason.RetrySafe()
}

func (e *DispatchError) Is(target error) bool {
	if e == nil || target == nil {
		return false
	}
	if target == e.Reason.Sentinel() {
		return true
	}
	return errors.Is(e.Cause, target)
}

type Reasoned interface {
	error
	DispatchReason() Reason
}

func ReasonOf(err error) Reason {
	if err == nil {
		return ""
	}
	var reasoned Reasoned
	if errors.As(err, &reasoned) {
		return reasoned.DispatchReason()
	}
	switch {
	case errors.Is(err, ErrNoBuiltin):
		return ReasonNoBuiltin
	case errors.Is(err, ErrUnavailable):
		return ReasonUnavailable
	case errors.Is(err, ErrUnknown):
		return ReasonUnknown
	case errors.Is(err, ErrTrustOrder), errors.Is(err, ErrRejected):
		return ReasonRejected
	}
	return ""
}
