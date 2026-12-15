package domain

type ExtensionDomain string

const (
	ExtensionDomainGeneral   ExtensionDomain = "general"
	ExtensionDomainMemory    ExtensionDomain = "memory"
	ExtensionDomainProfile   ExtensionDomain = "profile"
	ExtensionDomainEpisodic  ExtensionDomain = "episodic"
	ExtensionDomainCompanion ExtensionDomain = "companion"
)

func DefaultExtensionDomain() ExtensionDomain {
	return ExtensionDomainGeneral
}

func IsValidExtensionDomain(domain ExtensionDomain) bool {
	switch domain {
	case ExtensionDomainGeneral,
		ExtensionDomainMemory, ExtensionDomainProfile, ExtensionDomainEpisodic,
		ExtensionDomainCompanion:
		return true
	default:
		return false
	}
}

func NormalizeExtensionDomain(domain ExtensionDomain) ExtensionDomain {
	switch domain {
	case "":
		return ExtensionDomainGeneral
	default:
		return domain
	}
}

func (d ExtensionDomain) IsGeneral() bool {
	return d == ExtensionDomainGeneral
}

func DomainConflict(kinds []ContributionKind) bool {
	return false
}

func DomainFromContributionKinds(kinds []ContributionKind) ExtensionDomain {
	domain, err := ResolveDomainFromKinds(kinds)
	if err != nil {
		return ExtensionDomainGeneral
	}
	return domain
}
