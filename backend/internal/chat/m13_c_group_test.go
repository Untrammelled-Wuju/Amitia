// SPDX-FileCopyrightText: 2026 彭旭
// SPDX-License-Identifier: AGPL-3.0-only
package chat

import (
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/devicemesh/business"
)

func c13AllowContext(value bool) *bool {
	return &value
}

func c13Strategy(value, status string) business.Memory {
	return business.Memory{ID: "memory/strategy", MemoryType: business.EvolutionStrategyMemoryType, Key: "沟通方式", Value: value, VerifiedStatus: status}
}

func c13Preference(value, status string) business.Memory {
	return business.Memory{ID: "memory/preference", MemoryType: string(business.MemoryTypePreference), Key: "饮品", Value: value, VerifiedStatus: status}
}

func TestM13S07PreferenceNotEvolutionTarget(t *testing.T) {
	memory := c13Preference("喜欢乌龙茶", "")
	decision := EvolutionGate(memory, time.Now())
	if decision.Evolution || decision.Blocked || !decision.Allowed {
		t.Fatalf("普通偏好被判为进化条目: %+v", decision)
	}
	if EvolutionStrategyEntry(memory) {
		t.Fatal("普通偏好被识别为进化目标")
	}
	if isMemoryBlocked(memory) {
		t.Fatal("未确认的普通偏好被阻断")
	}
	if !EvolutionStrategyEntry(c13Strategy("先共情", "verified")) {
		t.Fatal("进化目标未被识别")
	}
}

func TestM13S07UnverifiedStrategyBlocked(t *testing.T) {
	memory := c13Strategy("先共情再给建议", "")
	decision := EvolutionGate(memory, time.Now())
	if !decision.Evolution || !decision.Blocked || decision.Allowed {
		t.Fatalf("未验证策略未被阻断: %+v", decision)
	}
	if !strings.Contains(decision.Reason, "未经确认") {
		t.Fatalf("阻断原因不符合预期: %s", decision.Reason)
	}
	if !isMemoryBlocked(memory) {
		t.Fatal("未验证策略进入上下文注入")
	}
	unverified := c13Strategy("先共情再给建议", "unverified")
	if !isMemoryBlocked(unverified) || EvolutionGate(unverified, time.Now()).Allowed {
		t.Fatal("显式未验证策略未被阻断")
	}
}

func TestM13S07VerifiedStrategyAllowed(t *testing.T) {
	memory := c13Strategy("先共情再给建议", "verified")
	decision := EvolutionGate(memory, time.Now())
	if !decision.Evolution || decision.Blocked || !decision.Allowed || decision.Reason != "" {
		t.Fatalf("已验证策略被阻断: %+v", decision)
	}
	if isMemoryBlocked(memory) {
		t.Fatal("已验证策略无法进入上下文注入")
	}
}

func TestM13S07UserCorrectedStrategyBlocked(t *testing.T) {
	memory := c13Strategy("先共情再给建议", "user_corrected")
	decision := EvolutionGate(memory, time.Now())
	if decision.Allowed || !decision.Blocked {
		t.Fatalf("用户更正策略被直接放行: %+v", decision)
	}
	if !isMemoryBlocked(memory) {
		t.Fatal("用户更正策略未被阻断")
	}
}

func TestM13S07TerminalStrategyBlocked(t *testing.T) {
	for _, status := range []string{"invalidated", "expired", "disputed"} {
		decision := EvolutionGate(c13Strategy("先共情再给建议", status), time.Now())
		if decision.Allowed || !decision.Blocked {
			t.Fatalf("策略状态 %s 未被阻断: %+v", status, decision)
		}
		if !isMemoryBlocked(c13Strategy("先共情再给建议", status)) {
			t.Fatalf("策略状态 %s 进入上下文注入", status)
		}
	}
}

func TestM13S07InjectSectionFiltersUnverifiedStrategy(t *testing.T) {
	service := &service{}
	results := []business.HybridSearchResult{
		{Memory: c13Preference("喜欢乌龙茶", "")},
		{Memory: c13Strategy("先共情再给建议", "")},
		{Memory: c13Strategy("先确认预算再推荐", "verified")},
	}
	section := service.buildMemoryInjectItems(results)
	if !strings.Contains(section, "喜欢乌龙茶") {
		t.Fatalf("普通偏好被错误过滤: %s", section)
	}
	if strings.Contains(section, "先共情再给建议") {
		t.Fatalf("未验证策略进入注入段: %s", section)
	}
	if !strings.Contains(section, "先确认预算再推荐") {
		t.Fatalf("已验证策略被错误过滤: %s", section)
	}
}

func TestM13S07StrategyContextDisallowedBlocked(t *testing.T) {
	disabled := c13Strategy("先共情再给建议", "verified")
	disabled.AllowContextUse = c13AllowContext(false)
	if decision := EvolutionGate(disabled, time.Now()); decision.Allowed || !decision.Blocked {
		t.Fatalf("已关闭上下文使用的策略被放行: %+v", decision)
	}
	past := time.Now().Add(-time.Minute).UTC().Format(time.RFC3339Nano)
	expired := c13Strategy("先共情再给建议", "verified")
	expired.ExpiresAt = &past
	if decision := EvolutionGate(expired, time.Now()); decision.Allowed || !strings.Contains(decision.Reason, "已过期") {
		t.Fatalf("已过期策略被放行: %+v", decision)
	}
	broken := "not-a-time"
	unparsable := c13Strategy("先共情再给建议", "verified")
	unparsable.ExpiresAt = &broken
	if decision := EvolutionGate(unparsable, time.Now()); decision.Allowed || !strings.Contains(decision.Reason, "无法解析") {
		t.Fatalf("有效期无法解析的策略被放行: %+v", decision)
	}
	future := time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano)
	valid := c13Strategy("先共情再给建议", "verified")
	valid.ExpiresAt = &future
	if decision := EvolutionGate(valid, time.Now()); !decision.Allowed {
		t.Fatalf("有效期内的已验证策略被阻断: %+v", decision)
	}
}

func TestM13S10ChatInjectionBlocksInvalidated(t *testing.T) {
	for _, status := range []string{"invalidated", "expired"} {
		memory := c13Preference("喜欢乌龙茶", status)
		if !isMemoryBlocked(memory) {
			t.Fatalf("状态 %s 的记忆进入上下文注入", status)
		}
	}
	service := &service{}
	section := service.buildMemoryInjectItems([]business.HybridSearchResult{{Memory: c13Preference("喜欢乌龙茶", "invalidated")}})
	if strings.Contains(section, "喜欢乌龙茶") {
		t.Fatalf("已失效记忆进入注入段: %s", section)
	}
	if isMemoryBlocked(c13Preference("喜欢乌龙茶", "verified")) {
		t.Fatal("已验证偏好被阻断")
	}
}
