package chat

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/mindruntime"
)

func TestM14C05ToolBudgetBecomesPause(t *testing.T) {
	decision := DecideBudgetPause(mindruntime.ErrOwnedToolBudgetExceeded)
	if !decision.ShouldPause || decision.Reason != BudgetPauseReasonToolExhausted || decision.AutoAbandonAfter != BudgetPauseToolAutoAbandon {
		t.Fatalf("工具预算耗尽未判为预算暂停: %+v", decision)
	}
	if err := decision.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestM14C05ModelBudgetBecomesPause(t *testing.T) {
	decision := DecideBudgetPause(mindruntime.ErrOwnedModelBudgetExceeded)
	if !decision.ShouldPause || decision.Reason != BudgetPauseReasonModelExhausted || decision.AutoAbandonAfter != BudgetPauseModelAutoAbandon {
		t.Fatalf("模型预算耗尽未判为预算暂停: %+v", decision)
	}
	if err := decision.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestM14C05BudgetPauseCarriesAbandonDeadline(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	decision := DecideBudgetPause(mindruntime.ErrOwnedToolBudgetExceeded)
	deadline := decision.After(now)
	if !deadline.Equal(now.Add(BudgetPauseToolAutoAbandon)) || decision.AutoAbandonAfter <= 0 {
		t.Fatalf("预算暂停缺少自动放弃时限: %+v %s", decision, deadline)
	}
	missing := PauseDecision{ShouldPause: true, Reason: BudgetPauseReasonToolExhausted}
	if err := missing.Validate(); err == nil {
		t.Fatal("无自动放弃时限的预算暂停被接受")
	}
	if !missing.After(now).IsZero() {
		t.Fatal("无时限的预算暂停仍给出放弃时间")
	}
	if err := (PauseDecision{Reason: ""}).Validate(); err == nil {
		t.Fatal("无判定原因的决策被接受")
	}
}

func TestM14C05NonBudgetErrorNotPause(t *testing.T) {
	decision := DecideBudgetPause(errors.New("provider 连接被重置"))
	if decision.ShouldPause || decision.AutoAbandonAfter != 0 || decision.Reason != BudgetPauseReasonNotBudget {
		t.Fatalf("非预算错误被误判为暂停: %+v", decision)
	}
	if err := decision.Validate(); err != nil {
		t.Fatal(err)
	}
	empty := DecideBudgetPause(nil)
	if empty.ShouldPause || empty.Reason != BudgetPauseReasonNoError {
		t.Fatalf("无错误被判为暂停: %+v", empty)
	}
	if !empty.After(time.Now()).IsZero() {
		t.Fatal("无错误仍给出放弃时间")
	}
}

func TestM14C05EffectUncertainNotPause(t *testing.T) {
	decision := DecideBudgetPause(mindruntime.ErrOwnedToolEffectUncertain)
	if decision.ShouldPause || decision.Reason != BudgetPauseReasonEffectUncertain {
		t.Fatalf("效果未确认被误判为预算暂停: %+v", decision)
	}
	joined := errors.Join(mindruntime.ErrOwnedToolBudgetExceeded, mindruntime.ErrOwnedToolEffectUncertain)
	if mixed := DecideBudgetPause(joined); mixed.ShouldPause {
		t.Fatalf("效果未确认与预算耗尽混合时被直接暂停: %+v", mixed)
	}
}

func TestM14C05WrappedBudgetErrorStillPause(t *testing.T) {
	cause := fmt.Errorf("chat: 调用工具失败: %w", mindruntime.ErrOwnedToolBudgetExceeded)
	decision := DecideBudgetPause(cause)
	if !decision.ShouldPause || decision.AutoAbandonAfter <= 0 {
		t.Fatalf("包装后的预算错误未被识别: %+v", decision)
	}
	wrapped := BudgetPauseError(decision, cause)
	if wrapped == nil || !errors.Is(wrapped, mindruntime.ErrOwnedToolBudgetExceeded) {
		t.Fatalf("预算暂停包装丢失原因: %v", wrapped)
	}
	if !strings.Contains(wrapped.Error(), "自动放弃") {
		t.Fatalf("预算暂停未说明自动放弃时限: %s", wrapped.Error())
	}
	plain := BudgetPauseError(PauseDecision{Reason: BudgetPauseReasonNotBudget}, cause)
	if !errors.Is(plain, mindruntime.ErrOwnedToolBudgetExceeded) {
		t.Fatalf("非暂停决策改写了原始错误: %v", plain)
	}
}
