// SPDX-FileCopyrightText: 2026 彭旭
// SPDX-License-Identifier: AGPL-3.0-only
package chat

import (
	"strings"
	"time"

	"github.com/u-ai/backend/internal/devicemesh/business"
)

type EvolutionGateDecision struct {
	Evolution bool
	Allowed   bool
	Blocked   bool
	Reason    string
}

func isEvolutionMemory(m business.Memory) bool {
	if strings.EqualFold(strings.TrimSpace(m.MemoryType), business.EvolutionStrategyMemoryType) {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(m.MemorySubtype), business.EvolutionStrategyMemorySubtype)
}

func evolutionExpired(m business.Memory, now time.Time) (bool, bool) {
	if m.ExpiresAt == nil {
		return false, true
	}
	text := strings.TrimSpace(*m.ExpiresAt)
	if text == "" {
		return false, true
	}
	expiresAt, err := time.Parse(time.RFC3339Nano, text)
	if err != nil {
		return false, false
	}
	if now.IsZero() {
		now = time.Now()
	}
	return !now.Before(expiresAt), true
}

func EvolutionGate(m business.Memory, now time.Time) EvolutionGateDecision {
	decision := EvolutionGateDecision{Evolution: isEvolutionMemory(m), Allowed: true}
	if !decision.Evolution {
		decision.Reason = "普通记忆不适用进化门闸"
		return decision
	}
	status := strings.ToLower(strings.TrimSpace(m.VerifiedStatus))
	switch status {
	case "verified":
	case "":
		decision.Blocked = true
		decision.Allowed = false
		decision.Reason = "进化策略未经确认，不进入上下文"
		return decision
	default:
		decision.Blocked = true
		decision.Allowed = false
		decision.Reason = "进化策略状态为" + status + "，不进入上下文"
		return decision
	}
	if m.AllowContextUse != nil && !*m.AllowContextUse {
		decision.Blocked = true
		decision.Allowed = false
		decision.Reason = "进化策略已禁止用于上下文"
		return decision
	}
	expired, parsed := evolutionExpired(m, now)
	if !parsed {
		decision.Blocked = true
		decision.Allowed = false
		decision.Reason = "进化策略有效期无法解析，不进入上下文"
		return decision
	}
	if expired {
		decision.Blocked = true
		decision.Allowed = false
		decision.Reason = "进化策略已过期，不进入上下文"
		return decision
	}
	return decision
}

func EvolutionStrategyEntry(m business.Memory) bool {
	return isEvolutionMemory(m)
}
