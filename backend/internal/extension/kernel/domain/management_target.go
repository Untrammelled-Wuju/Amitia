package domain

import "fmt"

type ManagementTarget string

const (
	ManagementTargetExtensionCenter ManagementTarget = "extension_center"
)

func IsValidManagementTarget(target ManagementTarget) bool {
	switch NormalizeManagementTarget(target) {
	case ManagementTargetExtensionCenter:
		return true
	default:
		return false
	}
}

func NormalizeManagementTarget(target ManagementTarget) ManagementTarget {
	return target
}

func ManagementTargetForDomain(domain ExtensionDomain) (ManagementTarget, error) {
	switch domain {
	case ExtensionDomainGeneral:
		return ManagementTargetExtensionCenter, nil
	default:
		return "", fmt.Errorf("domain: unknown extension domain: %s", domain)
	}
}

func (m ManagementTarget) IsExtensionCenter() bool {
	return m == ManagementTargetExtensionCenter
}
