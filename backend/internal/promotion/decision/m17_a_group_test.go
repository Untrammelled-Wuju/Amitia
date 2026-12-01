//go:build rsi_promote

package decision

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/promotion/core"
)

func m17Subject(kind string) core.PromotionSubject {
	return core.PromotionSubject{
		Kind:       kind,
		ID:         "cand-1",
		Generation: "gen-1",
		Principal:  core.Principal{ID: "cand-1", Type: core.PrincipalCandidate},
	}
}

func m17Evidence() core.Evidence {
	return core.Evidence{
		Digest:     core.PromotionDigest(core.PrefixEvidence, "cand-1", "gen-1", "receipt-a"),
		ReceiptIDs: []string{"receipt-a", "receipt-b"},
		GatePassed: true,
		Coverage:   87,
	}
}

func m17Decision(subject core.PromotionSubject, decider core.Principal, evidence core.Evidence, decidedAt time.Time) *core.Decision {
	return &core.Decision{
		DecisionID:     DecisionDigest(subject, decider, evidence.Digest, decidedAt),
		CandidateID:    subject.ID,
		DecidedBy:      decider,
		EvidenceDigest: evidence.Digest,
		Reason:         "gate passed",
		DecidedAt:      decidedAt,
	}
}

func TestM17AS01Decision(t *testing.T) {
	fixed := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

	t.Run("rejects_self_approval_by_id", func(t *testing.T) {
		subject := m17Subject("plugin")
		evidence := m17Evidence()
		decidedBy := core.Principal{ID: subject.Principal.ID, Type: core.PrincipalOperator}
		result, err := DecidePromotion(subject, m17Decision(subject, decidedBy, evidence, fixed), evidence)
		if !errors.Is(err, core.ErrPromotionSelfApproval) {
			t.Fatalf("期望自我批准错误，实际 err=%v", err)
		}
		if result.Allowed {
			t.Fatalf("自我批准不得放行 result=%+v", result)
		}
	})

	t.Run("rejects_candidate_principal", func(t *testing.T) {
		subject := m17Subject("plugin")
		evidence := m17Evidence()
		decidedBy := core.Principal{ID: "cand-2", Type: core.PrincipalCandidate}
		result, err := DecidePromotion(subject, m17Decision(subject, decidedBy, evidence, fixed), evidence)
		if !errors.Is(err, core.ErrPromotionSelfApproval) {
			t.Fatalf("期望候选主体拒绝，实际 err=%v", err)
		}
		if result.Allowed {
			t.Fatalf("候选主体不得放行 result=%+v", result)
		}
	})

	t.Run("rejects_missing_approval", func(t *testing.T) {
		subject := m17Subject("plugin")
		evidence := m17Evidence()
		if _, err := DecidePromotion(subject, nil, evidence); !errors.Is(err, core.ErrPromotionNoApproval) {
			t.Fatalf("空记录期望 ErrPromotionNoApproval，实际 err=%v", err)
		}
		empty := &core.Decision{EvidenceDigest: evidence.Digest, DecidedAt: fixed}
		if _, err := DecidePromotion(subject, empty, evidence); !errors.Is(err, core.ErrPromotionNoApproval) {
			t.Fatalf("缺主体期望 ErrPromotionNoApproval，实际 err=%v", err)
		}
		system := &core.Decision{DecidedBy: core.Principal{ID: "sys", Type: core.PrincipalSystem}, EvidenceDigest: evidence.Digest}
		if _, err := DecidePromotion(subject, system, evidence); !errors.Is(err, core.ErrPromotionNoApproval) {
			t.Fatalf("系统主体期望 ErrPromotionNoApproval，实际 err=%v", err)
		}
	})

	t.Run("rejects_evidence_mismatch", func(t *testing.T) {
		subject := m17Subject("plugin")
		evidence := m17Evidence()
		decidedBy := core.Principal{ID: "op-1", Type: core.PrincipalOperator}
		decision := m17Decision(subject, decidedBy, evidence, fixed)
		decision.EvidenceDigest = core.PromotionDigest(core.PrefixEvidence, "cand-1", "gen-1", "forged")
		result, err := DecidePromotion(subject, decision, evidence)
		if !errors.Is(err, core.ErrPromotionEvidence) {
			t.Fatalf("期望证据不一致错误，实际 err=%v", err)
		}
		if result.Allowed {
			t.Fatalf("证据不一致不得放行 result=%+v", result)
		}
		tampered := evidence
		tampered.Digest = core.PromotionDigest(core.PrefixEvidence, "cand-1", "gen-1", "tampered")
		if _, err := DecidePromotion(subject, m17Decision(subject, decidedBy, evidence, fixed), tampered); !errors.Is(err, core.ErrPromotionEvidence) {
			t.Fatalf("证据被篡改期望 ErrPromotionEvidence，实际 err=%v", err)
		}
		unpassed := evidence
		unpassed.GatePassed = false
		if _, err := DecidePromotion(subject, m17Decision(subject, decidedBy, evidence, fixed), unpassed); !errors.Is(err, core.ErrPromotionEvidence) {
			t.Fatalf("门禁未过期望 ErrPromotionEvidence，实际 err=%v", err)
		}
	})

	t.Run("rejects_cross_scope_without_operator", func(t *testing.T) {
		for _, kind := range []string{"core", "plugin", "plugin.bundle", "core.adapter"} {
			subject := m17Subject(kind)
			evidence := m17Evidence()
			decidedBy := core.Principal{ID: "user-7", Type: core.PrincipalUser}
			result, err := DecidePromotion(subject, m17Decision(subject, decidedBy, evidence, fixed), evidence)
			if !errors.Is(err, core.ErrPromotionNoApproval) {
				t.Fatalf("kind=%s 跨 scope 普通用户期望拒绝，实际 err=%v", kind, err)
			}
			if !result.RequiresOperator {
				t.Fatalf("kind=%s 必须标记 RequiresOperator", kind)
			}
			if result.Allowed {
				t.Fatalf("kind=%s 不得放行 result=%+v", kind, result)
			}
		}
	})

	t.Run("allows_operator_consistent_evidence", func(t *testing.T) {
		subject := m17Subject("plugin")
		evidence := m17Evidence()
		decidedBy := core.Principal{ID: "op-1", Type: core.PrincipalOperator}
		result, err := DecidePromotion(subject, m17Decision(subject, decidedBy, evidence, fixed), evidence)
		if err != nil {
			t.Fatalf("operator 审批期望放行，实际 err=%v", err)
		}
		if !result.Allowed || !result.RequiresOperator {
			t.Fatalf("operator 审批结果异常 result=%+v", result)
		}
		if !strings.HasPrefix(result.DecisionID, core.PrefixDecision) || len(result.DecisionID) != len(core.PrefixDecision)+32 {
			t.Fatalf("decisionID 格式异常 %s", result.DecisionID)
		}
		if strings.TrimSpace(result.Reason) == "" {
			t.Fatalf("放行必须给出理由")
		}
	})

	t.Run("allows_user_same_scope", func(t *testing.T) {
		subject := m17Subject("role")
		evidence := m17Evidence()
		decidedBy := core.Principal{ID: "user-7", Type: core.PrincipalUser}
		result, err := DecidePromotion(subject, m17Decision(subject, decidedBy, evidence, fixed), evidence)
		if err != nil {
			t.Fatalf("同 scope 用户审批期望放行，实际 err=%v", err)
		}
		if !result.Allowed || result.RequiresOperator {
			t.Fatalf("同 scope 用户审批结果异常 result=%+v", result)
		}
	})

	t.Run("digest_deterministic", func(t *testing.T) {
		subject := m17Subject("plugin")
		evidence := m17Evidence()
		decidedBy := core.Principal{ID: "op-1", Type: core.PrincipalOperator}
		first := DecisionDigest(subject, decidedBy, evidence.Digest, fixed)
		second := DecisionDigest(subject, decidedBy, evidence.Digest, fixed)
		if first != second {
			t.Fatalf("摘要不稳定 %s != %s", first, second)
		}
		later := DecisionDigest(subject, decidedBy, evidence.Digest, fixed.Add(time.Second))
		if later == first {
			t.Fatalf("时间变化后摘要未变 %s", later)
		}
		otherEvidence := DecisionDigest(subject, decidedBy, evidence.Digest+"x", fixed)
		if otherEvidence == first {
			t.Fatalf("证据变化后摘要未变 %s", otherEvidence)
		}
		if !RequiresOperator("plugin") || !RequiresOperator("core") || RequiresOperator("role") {
			t.Fatalf("跨 scope 判定错误")
		}
	})

	t.Run("rejects_tampered_decision_id", func(t *testing.T) {
		subject := m17Subject("plugin")
		evidence := m17Evidence()
		decidedBy := core.Principal{ID: "op-1", Type: core.PrincipalOperator}
		decision := m17Decision(subject, decidedBy, evidence, fixed)
		decision.DecisionID = core.PromotionDigest(core.PrefixDecision, "forged")
		result, err := DecidePromotion(subject, decision, evidence)
		if !errors.Is(err, core.ErrPromotionConflict) {
			t.Fatalf("期望冲突错误，实际 err=%v", err)
		}
		if result.Allowed {
			t.Fatalf("篡改审批 ID 不得放行 result=%+v", result)
		}
		mismatch := m17Decision(subject, decidedBy, evidence, fixed)
		mismatch.CandidateID = "cand-9"
		if _, err := DecidePromotion(subject, mismatch, evidence); !errors.Is(err, core.ErrPromotionConflict) {
			t.Fatalf("候选不一致期望 ErrPromotionConflict，实际 err=%v", err)
		}
	})
}

func TestM17AS02Observation(t *testing.T) {
	t.Run("shadow_only_returns_champion", func(t *testing.T) {
		rule := core.ScopeRule{ScopeKey: "scope-a", ServiceID: "svc", ProviderID: "p1", Dimension: "entity", ShadowOnly: true, Percentage: 100}
		for index := 0; index < 200; index++ {
			variant, err := DecideRoute(rule, fmt.Sprintf("entity-%d", index), "seed-a")
			if err != nil {
				t.Fatalf("shadow 路由失败 err=%v", err)
			}
			if variant != core.VariantChampion {
				t.Fatalf("shadow 不得产生 candidate 流量，entity-%d 得到 %s", index, variant)
			}
		}
	})

	t.Run("bucket_deterministic", func(t *testing.T) {
		rule := core.ScopeRule{ScopeKey: "scope-a", ServiceID: "svc", ProviderID: "p1", Dimension: "entity", Percentage: 50}
		candidates := 0
		differs := false
		for index := 0; index < 300; index++ {
			entity := fmt.Sprintf("entity-%d", index)
			first, err := DecideRoute(rule, entity, "seed-a")
			if err != nil {
				t.Fatalf("路由失败 err=%v", err)
			}
			second, err := DecideRoute(rule, entity, "seed-a")
			if err != nil {
				t.Fatalf("路由失败 err=%v", err)
			}
			if first != second {
				t.Fatalf("同 seed 同实体结果不稳定 %s != %s", first, second)
			}
			if first == core.VariantCandidate {
				candidates++
			}
			other, err := DecideRoute(rule, entity, "seed-b")
			if err != nil {
				t.Fatalf("路由失败 err=%v", err)
			}
			if other != first {
				differs = true
			}
		}
		if candidates < 90 || candidates > 210 {
			t.Fatalf("50%% 分桶严重偏离 candidates=%d/300", candidates)
		}
		if !differs {
			t.Fatalf("不同 seed 必须改变分配结果")
		}
	})

	t.Run("full_percentage_routes_candidate", func(t *testing.T) {
		full := core.ScopeRule{ScopeKey: "scope-a", ServiceID: "svc", ProviderID: "p1", Dimension: "entity", Percentage: 100}
		zero := core.ScopeRule{ScopeKey: "scope-a", ServiceID: "svc", ProviderID: "p1", Dimension: "entity", Percentage: 0}
		for index := 0; index < 50; index++ {
			entity := fmt.Sprintf("entity-%d", index)
			variant, err := DecideRoute(full, entity, "seed-a")
			if err != nil || variant != core.VariantCandidate {
				t.Fatalf("100%% 期望 candidate，实际 %s err=%v", variant, err)
			}
			variant, err = DecideRoute(zero, entity, "seed-a")
			if err != nil || variant != core.VariantChampion {
				t.Fatalf("0%% 期望 champion，实际 %s err=%v", variant, err)
			}
		}
		if _, err := DecideRoute(full, "", "seed-a"); !errors.Is(err, core.ErrPromotionInput) {
			t.Fatalf("空实体期望 ErrPromotionInput，实际 err=%v", err)
		}
	})

	t.Run("aggregate_rates", func(t *testing.T) {
		observations := make([]core.Observation, 0, 10)
		for index := 0; index < 8; index++ {
			observations = append(observations, core.Observation{ScopeKey: "scope-a", Variant: core.VariantCandidate, Success: true, LatencyMs: 10})
		}
		observations = append(observations, core.Observation{ScopeKey: "scope-a", Variant: core.VariantCandidate, Errored: true, LatencyMs: 20})
		observations = append(observations, core.Observation{ScopeKey: "scope-a", Variant: core.VariantCandidate, Crashed: true, LatencyMs: 30})
		metrics := Aggregate(observations)
		if metrics.Samples != 10 || metrics.CrashCount != 1 {
			t.Fatalf("样本/崩溃计数异常 %+v", metrics)
		}
		if !near(metrics.SuccessRate, 0.8) || !near(metrics.ErrorRate, 0.2) {
			t.Fatalf("成功率/错误率异常 %+v", metrics)
		}
		empty := Aggregate(nil)
		if empty.Samples != 0 || empty.SuccessRate != 0 || empty.P95Latency != 0 {
			t.Fatalf("空观测必须零值 %+v", empty)
		}
	})

	t.Run("aggregate_p95", func(t *testing.T) {
		observations := make([]core.Observation, 0, 100)
		for index := 1; index <= 100; index++ {
			observations = append(observations, core.Observation{ScopeKey: "scope-a", Variant: core.VariantChampion, Success: true, LatencyMs: float64(index)})
		}
		metrics := Aggregate(observations)
		if !near(metrics.P95Latency, 95) {
			t.Fatalf("P95 最近秩期望 95，实际 %v", metrics.P95Latency)
		}
		if !near(percentile([]float64{7}, 0.95), 7) {
			t.Fatalf("单样本 P95 期望 7")
		}
	})

	t.Run("shadow_rejects_sensitive_effect", func(t *testing.T) {
		rule := core.ScopeRule{ScopeKey: "scope-a", ServiceID: "svc", ProviderID: "p1", Dimension: "entity", ShadowOnly: true, Percentage: 50}
		for _, class := range []string{"write", "payment", "message_send", "message-send", "WRITE", "delete", "external_write", "money_move"} {
			allowed, err := ShadowAllowed(rule, class)
			if err != nil {
				t.Fatalf("class=%s 期望无错误，实际 err=%v", class, err)
			}
			if allowed {
				t.Fatalf("敏感副作用 %s 不得进入 shadow", class)
			}
		}
		if _, err := ShadowAllowed(rule, ""); !errors.Is(err, core.ErrPromotionInput) {
			t.Fatalf("空副作用类期望 ErrPromotionInput，实际 err=%v", err)
		}
	})

	t.Run("shadow_allows_read_effect", func(t *testing.T) {
		shadow := core.ScopeRule{ScopeKey: "scope-a", ServiceID: "svc", ProviderID: "p1", Dimension: "entity", ShadowOnly: true, Percentage: 50}
		allowed, err := ShadowAllowed(shadow, "read")
		if err != nil || !allowed {
			t.Fatalf("只读副作用应允许 shadow allowed=%v err=%v", allowed, err)
		}
		live := core.ScopeRule{ScopeKey: "scope-a", ServiceID: "svc", ProviderID: "p1", Dimension: "entity", Percentage: 50}
		allowed, err = ShadowAllowed(live, "read")
		if err != nil || allowed {
			t.Fatalf("非 shadow 规则不应声明 shadow 允许 allowed=%v err=%v", allowed, err)
		}
	})

	t.Run("gate_error_rate_absolute", func(t *testing.T) {
		policy := GatePolicy{MaxErrorRate: 0.05}
		verdict, err := EvaluateGate(policy, core.Metrics{Samples: 100, ErrorRate: 0.2, SuccessRate: 0.8, P95Latency: 50}, core.Metrics{})
		if err != nil {
			t.Fatalf("门禁评估失败 err=%v", err)
		}
		if !verdict.ShouldDemote || len(verdict.Reasons) != 1 || !strings.Contains(verdict.Reasons[0], "错误率") {
			t.Fatalf("绝对错误率未触发 %+v", verdict)
		}
		healthy, err := EvaluateGate(policy, core.Metrics{Samples: 100, ErrorRate: 0.01, SuccessRate: 0.99}, core.Metrics{})
		if err != nil || healthy.ShouldDemote {
			t.Fatalf("健康指标不应降级 %+v err=%v", healthy, err)
		}
	})

	t.Run("gate_error_rate_relative", func(t *testing.T) {
		policy := GatePolicy{MaxErrorRate: 1, MaxErrorRateRatio: 2}
		verdict, err := EvaluateGate(policy,
			core.Metrics{Samples: 100, ErrorRate: 0.05, SuccessRate: 0.95, P95Latency: 100},
			core.Metrics{Samples: 1000, ErrorRate: 0.01, SuccessRate: 0.99, P95Latency: 100})
		if err != nil {
			t.Fatalf("门禁评估失败 err=%v", err)
		}
		if !verdict.ShouldDemote || len(verdict.Reasons) != 1 || !strings.Contains(verdict.Reasons[0], "基线") {
			t.Fatalf("相对错误率未触发 %+v", verdict)
		}
	})

	t.Run("gate_p95_regression", func(t *testing.T) {
		policy := GatePolicy{MaxErrorRate: 1, MaxP95LatencyRatio: 1.2, MaxCrashes: 10}
		verdict, err := EvaluateGate(policy,
			core.Metrics{Samples: 100, ErrorRate: 0, SuccessRate: 1, P95Latency: 200},
			core.Metrics{Samples: 1000, ErrorRate: 0, SuccessRate: 1, P95Latency: 100})
		if err != nil {
			t.Fatalf("门禁评估失败 err=%v", err)
		}
		if !verdict.ShouldDemote || len(verdict.Reasons) != 1 || !strings.Contains(verdict.Reasons[0], "P95") {
			t.Fatalf("P95 回退未触发 %+v", verdict)
		}
	})

	t.Run("gate_crash_count", func(t *testing.T) {
		policy := GatePolicy{MaxErrorRate: 1, MaxCrashes: 0}
		verdict, err := EvaluateGate(policy, core.Metrics{Samples: 100, ErrorRate: 0, SuccessRate: 1, CrashCount: 3}, core.Metrics{})
		if err != nil {
			t.Fatalf("门禁评估失败 err=%v", err)
		}
		if !verdict.ShouldDemote || len(verdict.Reasons) != 1 || !strings.Contains(verdict.Reasons[0], "崩溃数") {
			t.Fatalf("崩溃数未触发 %+v", verdict)
		}
	})

	t.Run("gate_success_floor", func(t *testing.T) {
		policy := GatePolicy{MaxErrorRate: 1, MaxCrashes: 0, MinSuccessRate: 0.95, MinSamples: 50}
		verdict, err := EvaluateGate(policy, core.Metrics{Samples: 100, ErrorRate: 0.1, SuccessRate: 0.9}, core.Metrics{})
		if err != nil {
			t.Fatalf("门禁评估失败 err=%v", err)
		}
		if !verdict.ShouldDemote || len(verdict.Reasons) != 1 || !strings.Contains(verdict.Reasons[0], "成功率") {
			t.Fatalf("成功率下限未触发 %+v", verdict)
		}
		thin, err := EvaluateGate(policy, core.Metrics{Samples: 5, ErrorRate: 0, SuccessRate: 1}, core.Metrics{})
		if err != nil {
			t.Fatalf("门禁评估失败 err=%v", err)
		}
		if !thin.Insufficient || thin.ShouldDemote {
			t.Fatalf("样本不足应标记 Insufficient 而非直接降级 %+v", thin)
		}
		if _, err := EvaluateGate(GatePolicy{MaxErrorRate: 2}, core.Metrics{Samples: 1}, core.Metrics{}); !errors.Is(err, core.ErrPromotionInput) {
			t.Fatalf("非法策略期望 ErrPromotionInput，实际 err=%v", err)
		}
	})
}

func TestM17AS10Provider(t *testing.T) {
	rules := []ProviderRule{
		{ServiceID: "svc-a", ProviderID: "pa", Mode: ProviderModeCanary, Percentage: 30},
		{ServiceID: "svc-a", ProviderID: "pb", Mode: ProviderModeCanary, Percentage: 40},
	}

	t.Run("rules_reject_duplicate_provider", func(t *testing.T) {
		duplicated := []ProviderRule{
			{ServiceID: "svc-a", ProviderID: "pa", Mode: ProviderModeCanary, Percentage: 10},
			{ServiceID: "svc-a", ProviderID: "pa", Mode: ProviderModeCanary, Percentage: 20},
		}
		if err := ValidateProviderRules(duplicated); !errors.Is(err, core.ErrPromotionConflict) {
			t.Fatalf("重复 provider 期望 ErrPromotionConflict，实际 err=%v", err)
		}
		if err := ValidateProviderRules(rules); err != nil {
			t.Fatalf("合法规则不应报错 err=%v", err)
		}
		if err := ValidateProviderRules(nil); err != nil {
			t.Fatalf("空规则不应报错 err=%v", err)
		}
	})

	t.Run("rules_reject_percent_overflow", func(t *testing.T) {
		overflow := []ProviderRule{
			{ServiceID: "svc-a", ProviderID: "pa", Mode: ProviderModeCanary, Percentage: 60},
			{ServiceID: "svc-a", ProviderID: "pb", Mode: ProviderModeCanary, Percentage: 50},
		}
		if err := ValidateProviderRules(overflow); !errors.Is(err, core.ErrPromotionConflict) {
			t.Fatalf("百分比溢出期望 ErrPromotionConflict，实际 err=%v", err)
		}
		crossService := []ProviderRule{
			{ServiceID: "svc-a", ProviderID: "pa", Mode: ProviderModeCanary, Percentage: 80},
			{ServiceID: "svc-b", ProviderID: "pb", Mode: ProviderModeCanary, Percentage: 80},
		}
		if err := ValidateProviderRules(crossService); err != nil {
			t.Fatalf("不同 service 各自计数不应报错 err=%v", err)
		}
	})

	t.Run("rules_reject_shadow_and_canary", func(t *testing.T) {
		mixed := []ProviderRule{
			{ServiceID: "svc-a", ProviderID: "pa", Mode: ProviderModeShadow, Percentage: 20},
			{ServiceID: "svc-a", ProviderID: "pa", Mode: ProviderModeCanary, Percentage: 20},
		}
		err := ValidateProviderRules(mixed)
		if !errors.Is(err, core.ErrPromotionConflict) {
			t.Fatalf("shadow+canary 期望 ErrPromotionConflict，实际 err=%v", err)
		}
		if !strings.Contains(err.Error(), "shadow") {
			t.Fatalf("错误信息必须点名 shadow/canary，实际 %v", err)
		}
	})

	t.Run("rules_reject_invalid_percentage", func(t *testing.T) {
		for _, percentage := range []int{-1, 101} {
			invalid := []ProviderRule{{ServiceID: "svc-a", ProviderID: "pa", Mode: ProviderModeCanary, Percentage: percentage}}
			if err := ValidateProviderRules(invalid); !errors.Is(err, core.ErrPromotionInput) {
				t.Fatalf("percentage=%d 期望 ErrPromotionInput，实际 err=%v", percentage, err)
			}
		}
		badMode := []ProviderRule{{ServiceID: "svc-a", ProviderID: "pa", Mode: ProviderMode("burst"), Percentage: 10}}
		if err := ValidateProviderRules(badMode); !errors.Is(err, core.ErrPromotionInput) {
			t.Fatalf("非法模式期望 ErrPromotionInput，实际 err=%v", err)
		}
	})

	t.Run("assign_deterministic", func(t *testing.T) {
		primary := 0
		for index := 0; index < 400; index++ {
			entity := fmt.Sprintf("entity-%d", index)
			first, err := AssignProvider(rules, "svc-a", entity, "seed-a")
			if err != nil {
				t.Fatalf("分配失败 err=%v", err)
			}
			second, err := AssignProvider(rules, "svc-a", entity, "seed-a")
			if err != nil {
				t.Fatalf("分配失败 err=%v", err)
			}
			if first.ProviderID != second.ProviderID || first.Bucket != second.Bucket {
				t.Fatalf("同 seed 分配不稳定 %+v != %+v", first, second)
			}
			if first.Bucket < 0 || first.Bucket >= BucketSpace {
				t.Fatalf("桶越界 bucket=%d", first.Bucket)
			}
			if first.ProviderID == "pa" {
				primary++
			}
		}
		if primary < 80 || primary > 160 {
			t.Fatalf("pa 30%% 分桶偏离 primary=%d/400", primary)
		}
	})

	t.Run("assign_independent_services", func(t *testing.T) {
		split := []ProviderRule{
			{ServiceID: "svc-a", ProviderID: "pa", Mode: ProviderModeCanary, Percentage: 100},
			{ServiceID: "svc-b", ProviderID: "pb", Mode: ProviderModeCanary, Percentage: 100},
		}
		for index := 0; index < 100; index++ {
			entity := fmt.Sprintf("entity-%d", index)
			a, err := AssignProvider(split, "svc-a", entity, "seed-a")
			if err != nil {
				t.Fatalf("分配失败 err=%v", err)
			}
			b, err := AssignProvider(split, "svc-b", entity, "seed-a")
			if err != nil {
				t.Fatalf("分配失败 err=%v", err)
			}
			if a.ProviderID != "pa" || b.ProviderID != "pb" {
				t.Fatalf("service 维度必须独立 a=%+v b=%+v", a, b)
			}
			if a.ServiceID != "svc-a" || b.ServiceID != "svc-b" {
				t.Fatalf("分配结果必须绑定请求的 service a=%+v b=%+v", a, b)
			}
		}
		if _, err := AssignProvider(split, "", "entity-1", "seed-a"); !errors.Is(err, core.ErrPromotionInput) {
			t.Fatalf("空 service 期望 ErrPromotionInput，实际 err=%v", err)
		}
	})

	t.Run("assign_shadow_takes_no_traffic", func(t *testing.T) {
		withShadow := []ProviderRule{
			{ServiceID: "svc-a", ProviderID: "pc", Mode: ProviderModeShadow, Percentage: 50},
			{ServiceID: "svc-a", ProviderID: "pa", Mode: ProviderModeCanary, Percentage: 30},
		}
		for index := 0; index < 300; index++ {
			entity := fmt.Sprintf("entity-%d", index)
			assignment, err := AssignProvider(withShadow, "svc-a", entity, "seed-a")
			if err != nil {
				t.Fatalf("分配失败 err=%v", err)
			}
			if assignment.ProviderID == "pc" {
				t.Fatalf("shadow provider 不得承接线上流量 entity=%s", entity)
			}
			if len(assignment.Shadows) != 1 || assignment.Shadows[0] != "pc" {
				t.Fatalf("shadow 列表异常 %+v", assignment.Shadows)
			}
			if assignment.ProviderID == "" && assignment.Live() {
				t.Fatalf("未命中时 Live 必须为 false %+v", assignment)
			}
		}
	})

	t.Run("assign_default_outside_buckets", func(t *testing.T) {
		partial := []ProviderRule{
			{ServiceID: "svc-a", ProviderID: "pa", Mode: ProviderModeCanary, Percentage: 30},
			{ServiceID: "svc-a", ProviderID: "pb", Mode: ProviderModeCanary, Percentage: 30},
		}
		found := false
		for index := 0; index < 500; index++ {
			entity := fmt.Sprintf("entity-%d", index)
			assignment, err := AssignProvider(partial, "svc-a", entity, "seed-a")
			if err != nil {
				t.Fatalf("分配失败 err=%v", err)
			}
			if assignment.Bucket >= 60 {
				if assignment.ProviderID != "" || assignment.Live() {
					t.Fatalf("超出累计百分比必须回落默认 provider %+v", assignment)
				}
				found = true
			}
			if assignment.ProviderID != "" && assignment.Mode != ProviderModeCanary {
				t.Fatalf("命中 provider 模式异常 %+v", assignment)
			}
		}
		if !found {
			t.Fatalf("500 个实体中未出现桶外分配")
		}
	})
}

func near(left, right float64) bool {
	delta := left - right
	if delta < 0 {
		delta = -delta
	}
	return delta < 1e-9
}
