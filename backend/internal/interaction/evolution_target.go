//go:build rsi_evolve

package interaction

import (
	"fmt"
	"strings"

	"github.com/u-ai/backend/internal/devicemesh/business"
)

const (
	EvolutionTargetKindStrategy = "strategy"
	EvolutionTargetKindSkill    = "skill"
	EvolutionTargetKindPlugin   = "plugin"
)

var EvolutionEvolvableTargetKinds = []string{EvolutionTargetKindStrategy, EvolutionTargetKindSkill, EvolutionTargetKindPlugin}

type EvolvableTarget struct {
	Kind        string
	ID          string
	StrategyKey string
}

func EvolvableTargetKindKnown(kind string) bool {
	cleaned := strings.ToLower(strings.TrimSpace(kind))
	for _, known := range EvolutionEvolvableTargetKinds {
		if cleaned == known {
			return true
		}
	}
	return false
}

func ValidateEvolvableTarget(target EvolvableTarget) (EvolvableTarget, error) {
	kind := strings.ToLower(strings.TrimSpace(target.Kind))
	id := strings.TrimSpace(target.ID)
	if id == "" {
		return EvolvableTarget{}, fmt.Errorf("%w: 可进化对象 ID 为空", ErrEvolutionTarget)
	}
	if !EvolvableTargetKindKnown(kind) {
		return EvolvableTarget{}, fmt.Errorf("%w: kind=%q 不在白名单 strategy/skill/plugin 内，普通记忆与偏好不可进化", ErrEvolutionTarget, strings.TrimSpace(target.Kind))
	}
	normalized := EvolvableTarget{Kind: kind, ID: id}
	if kind != EvolutionTargetKindStrategy {
		if strings.TrimSpace(target.StrategyKey) != "" {
			return EvolvableTarget{}, fmt.Errorf("%w: kind=%s 不得携带策略键 %q", ErrEvolutionTarget, kind, strings.TrimSpace(target.StrategyKey))
		}
		return normalized, nil
	}
	strategyKey := strings.TrimSpace(target.StrategyKey)
	if strategyKey == "" {
		strategyKey = strings.TrimPrefix(id, "memory/")
	}
	if strategyKey == "" {
		return EvolvableTarget{}, fmt.Errorf("%w: 策略对象 %s 缺少策略键", ErrEvolutionTarget, id)
	}
	normalized.StrategyKey = business.EvolutionStrategyMemoryKey(strategyKey)
	return normalized, nil
}

func (t EvolvableTarget) String() string {
	if strings.TrimSpace(t.StrategyKey) == "" {
		return fmt.Sprintf("%s:%s", t.Kind, t.ID)
	}
	return fmt.Sprintf("%s:%s#%s", t.Kind, t.ID, t.StrategyKey)
}

func EvolutionTargetConversionBlocked(previous, next EvolvableTarget) bool {
	from := strings.ToLower(strings.TrimSpace(previous.Kind))
	to := strings.ToLower(strings.TrimSpace(next.Kind))
	if from == to {
		return false
	}
	if business.EvolutionTypeConversionBlocked(from, to) {
		return true
	}
	return !EvolvableTargetKindKnown(from) && EvolvableTargetKindKnown(to)
}

func ValidateTargetConversion(previous, next EvolvableTarget) error {
	from := strings.ToLower(strings.TrimSpace(previous.Kind))
	to := strings.ToLower(strings.TrimSpace(next.Kind))
	if !EvolutionTargetConversionBlocked(previous, next) {
		return nil
	}
	if business.EvolutionTypeConversionBlocked(from, to) {
		return fmt.Errorf("%w: 偏好 %q 不能转换为策略 %q，必须新建策略对象", ErrEvolutionTarget, strings.TrimSpace(previous.ID), strings.TrimSpace(next.ID))
	}
	return fmt.Errorf("%w: 非进化对象 %q（kind=%s）不能转换为 %s %q", ErrEvolutionTarget, strings.TrimSpace(previous.ID), from, to, strings.TrimSpace(next.ID))
}

func ResolveTargetRevision(target EvolvableTarget, revision string) (string, error) {
	normalized, err := ValidateEvolvableTarget(target)
	if err != nil {
		return "", err
	}
	cleaned := strings.TrimSpace(revision)
	if cleaned == "" {
		return "", fmt.Errorf("%w: 对象 %s 的目标版本为空", ErrEvolutionTarget, normalized.String())
	}
	if strings.ContainsAny(cleaned, " \t\r\n@#/\\") {
		return "", fmt.Errorf("%w: 对象 %s 的目标版本 %q 含非法字符", ErrEvolutionTarget, normalized.String(), cleaned)
	}
	return fmt.Sprintf("%s:%s@%s", normalized.Kind, normalized.ID, cleaned), nil
}
