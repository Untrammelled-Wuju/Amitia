//go:build rsi_trust

package plugincontract

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

var (
	ErrServiceTrustOrder        = errors.New("plugincontract: 低信任 Provider 以更高优先级覆盖高信任 Provider，缺少显式审批")
	ErrServiceTrustOrderUnknown = errors.New("plugincontract: 信任目录未登记 Provider 的信任等级，拒绝隐式放行")
)

type ServiceTrustApproval struct {
	Token  string
	Actor  string
	Reason string
}

type ProviderTrustRecord struct {
	ProviderID string
	Trust      TrustLevel
}

type ServiceTrustCatalog struct {
	records map[string]TrustLevel
}

func NewServiceTrustCatalog(records ...ProviderTrustRecord) ServiceTrustCatalog {
	catalog := ServiceTrustCatalog{records: make(map[string]TrustLevel, len(records))}
	for _, record := range records {
		catalog.records[strings.TrimSpace(record.ProviderID)] = record.Trust
	}
	return catalog
}

func (c ServiceTrustCatalog) TrustFor(providerID string) (TrustLevel, bool) {
	trust, ok := c.records[strings.TrimSpace(providerID)]
	return trust, ok
}

type ServiceTrustViolation struct {
	ServiceID        string
	WinnerID         string
	WinnerTrust      TrustLevel
	WinnerPriority   int
	ShadowedID       string
	ShadowedTrust    TrustLevel
	ShadowedPriority int
}

func (v ServiceTrustViolation) String() string {
	return fmt.Sprintf("服务 %s 的 Provider %s(priority=%d trust=%s) 覆盖了 Provider %s(priority=%d trust=%s)",
		v.ServiceID, v.WinnerID, v.WinnerPriority, v.WinnerTrust, v.ShadowedID, v.ShadowedPriority, v.ShadowedTrust)
}

func ValidateProviderTrustOrder(binding ServiceBinding, catalog ServiceTrustCatalog, approval *ServiceTrustApproval) error {
	if len(binding.Providers) == 0 {
		return nil
	}
	winner := binding.Providers[0]
	winnerTrust, err := trustOf(catalog, winner, binding.ServiceID)
	if err != nil {
		return err
	}
	violations := make([]ServiceTrustViolation, 0)
	for _, shadowed := range binding.Providers[1:] {
		if shadowed.Priority >= winner.Priority {
			continue
		}
		shadowedTrust, err := trustOf(catalog, shadowed, binding.ServiceID)
		if err != nil {
			return err
		}
		if winnerTrust.Rank() >= shadowedTrust.Rank() {
			continue
		}
		violations = append(violations, ServiceTrustViolation{
			ServiceID:        binding.ServiceID,
			WinnerID:         winner.ProviderID,
			WinnerTrust:      winnerTrust,
			WinnerPriority:   winner.Priority,
			ShadowedID:       shadowed.ProviderID,
			ShadowedTrust:    shadowedTrust,
			ShadowedPriority: shadowed.Priority,
		})
	}
	if len(violations) == 0 {
		return nil
	}
	if approval != nil && strings.TrimSpace(approval.Token) != "" {
		return nil
	}
	sort.Slice(violations, func(i, j int) bool {
		if violations[i].ShadowedID != violations[j].ShadowedID {
			return violations[i].ShadowedID < violations[j].ShadowedID
		}
		return violations[i].WinnerID < violations[j].WinnerID
	})
	parts := make([]string, 0, len(violations))
	for _, violation := range violations {
		parts = append(parts, violation.String())
	}
	return fmt.Errorf("%w: %s", ErrServiceTrustOrder, strings.Join(parts, "；"))
}

func trustOf(catalog ServiceTrustCatalog, provider ServiceDescriptor, serviceID string) (TrustLevel, error) {
	trust, ok := catalog.TrustFor(provider.ProviderID)
	if !ok {
		return "", fmt.Errorf("%w: 服务 %s 的 Provider %s(priority=%d) 未在信任目录登记", ErrServiceTrustOrderUnknown, serviceID, provider.ProviderID, provider.Priority)
	}
	return trust, nil
}
