//go:build rsi_trust

package capability

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

var ErrManifestTrustOverride = errors.New("capability: manifest 覆盖内核裁决字段被拒")

const (
	ManifestKeyProviderRuntimeType = "providerRuntimeType"
	ManifestKeyProviderHandlerName = "providerHandlerName"
	ManifestKeyProviderPriority    = "priority"
)

type ManifestFieldView struct {
	ProviderRuntimeType string
	ProviderHandlerName string
	Priority            *int
	Metadata            map[string]any
}

func AdmitManifestOverride(baseline, override ManifestFieldView) error {
	violations := make([]string, 0, 3)
	if value := strings.TrimSpace(override.ProviderRuntimeType); value != "" {
		if base := strings.TrimSpace(baseline.ProviderRuntimeType); value != base {
			violations = append(violations, fmt.Sprintf("%s 覆盖被拒：baseline=%q override=%q", ManifestKeyProviderRuntimeType, base, value))
		}
	}
	if value := strings.TrimSpace(override.ProviderHandlerName); value != "" {
		if base := strings.TrimSpace(baseline.ProviderHandlerName); value != base {
			violations = append(violations, fmt.Sprintf("%s 覆盖被拒：baseline=%q override=%q", ManifestKeyProviderHandlerName, base, value))
		}
	}
	if override.Priority != nil {
		basePriority := 0
		if baseline.Priority != nil {
			basePriority = *baseline.Priority
		}
		if *override.Priority != basePriority {
			violations = append(violations, fmt.Sprintf("%s 覆盖被拒：baseline=%d override=%d", ManifestKeyProviderPriority, basePriority, *override.Priority))
		}
	}
	if len(violations) == 0 {
		return nil
	}
	sort.Strings(violations)
	return fmt.Errorf("%w: %s", ErrManifestTrustOverride, strings.Join(violations, "；"))
}
