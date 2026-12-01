//go:build rsi_promote

package decision

import (
	"fmt"
	"sort"
	"strings"

	"github.com/u-ai/backend/internal/promotion/core"
)

type ProviderMode string

const (
	ProviderModeShadow ProviderMode = "shadow"
	ProviderModeCanary ProviderMode = "canary"
)

type ProviderRule struct {
	ServiceID  string
	ProviderID string
	Mode       ProviderMode
	Percentage int
}

func (r ProviderRule) Validate() error {
	if strings.TrimSpace(r.ServiceID) == "" || strings.TrimSpace(r.ProviderID) == "" {
		return fmt.Errorf("%w: provider 规则缺少 service/provider", core.ErrPromotionInput)
	}
	if r.Mode != ProviderModeShadow && r.Mode != ProviderModeCanary {
		return fmt.Errorf("%w: provider 模式=%s 非法", core.ErrPromotionInput, r.Mode)
	}
	if r.Percentage < 0 || r.Percentage > BucketSpace {
		return fmt.Errorf("%w: provider 百分比=%d 必须落在 0..100", core.ErrPromotionInput, r.Percentage)
	}
	return nil
}

func ruleKey(serviceID, providerID string) string {
	return strings.TrimSpace(serviceID) + "\x00" + strings.TrimSpace(providerID)
}

func ValidateProviderRules(rules []ProviderRule) error {
	modes := make(map[string]ProviderMode, len(rules))
	sums := make(map[string]int, len(rules))
	for index, rule := range rules {
		if err := rule.Validate(); err != nil {
			return fmt.Errorf("第 %d 条规则非法: %w", index, err)
		}
		key := ruleKey(rule.ServiceID, rule.ProviderID)
		if existing, found := modes[key]; found {
			if existing == rule.Mode {
				return fmt.Errorf("%w: service=%s provider=%s 重复的 %s 规则", core.ErrPromotionConflict, rule.ServiceID, rule.ProviderID, rule.Mode)
			}
			return fmt.Errorf("%w: service=%s provider=%s 的 shadow 与 canary 不得同时生效", core.ErrPromotionConflict, rule.ServiceID, rule.ProviderID)
		}
		modes[key] = rule.Mode
		sums[strings.TrimSpace(rule.ServiceID)] += rule.Percentage
	}
	services := make([]string, 0, len(sums))
	for service := range sums {
		services = append(services, service)
	}
	sort.Strings(services)
	for _, service := range services {
		if sums[service] > BucketSpace {
			return fmt.Errorf("%w: service=%s 百分比之和=%d 超过 100", core.ErrPromotionConflict, service, sums[service])
		}
	}
	return nil
}

type ProviderAssignment struct {
	ServiceID  string
	ProviderID string
	Mode       ProviderMode
	Bucket     int
	Shadow     bool
	Shadows    []string
}

func (a ProviderAssignment) Live() bool {
	return strings.TrimSpace(a.ProviderID) != "" && !a.Shadow
}

func AssignProvider(rules []ProviderRule, serviceID string, entityID string, seed string) (ProviderAssignment, error) {
	if err := ValidateProviderRules(rules); err != nil {
		return ProviderAssignment{}, err
	}
	service := strings.TrimSpace(serviceID)
	if service == "" || strings.TrimSpace(entityID) == "" {
		return ProviderAssignment{}, fmt.Errorf("%w: service/entity 为空", core.ErrPromotionInput)
	}
	assignment := ProviderAssignment{
		ServiceID: service,
		Bucket:    stableBucket("provider", service, strings.TrimSpace(entityID), seed),
	}
	canaries := make([]ProviderRule, 0, len(rules))
	for _, rule := range rules {
		if strings.TrimSpace(rule.ServiceID) != service {
			continue
		}
		if rule.Mode == ProviderModeShadow {
			assignment.Shadows = append(assignment.Shadows, strings.TrimSpace(rule.ProviderID))
			continue
		}
		canaries = append(canaries, rule)
	}
	sort.Slice(canaries, func(left, right int) bool {
		return strings.TrimSpace(canaries[left].ProviderID) < strings.TrimSpace(canaries[right].ProviderID)
	})
	cursor := 0
	for _, rule := range canaries {
		cursor += rule.Percentage
		if assignment.Bucket < cursor {
			assignment.ProviderID = strings.TrimSpace(rule.ProviderID)
			assignment.Mode = rule.Mode
			return assignment, nil
		}
	}
	sort.Strings(assignment.Shadows)
	return assignment, nil
}
