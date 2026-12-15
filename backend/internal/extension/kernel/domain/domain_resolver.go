package domain

var exclusiveContributionKinds = map[ContributionKind]bool{}

var exclusiveContributionAdapters = map[ContributionAdapter]bool{}

func IsExclusiveContributionKind(kind ContributionKind) bool {
	return exclusiveContributionKinds[kind]
}

func IsExclusiveContributionAdapter(adapter ContributionAdapter) bool {
	return exclusiveContributionAdapters[adapter]
}

type DomainClassification struct {
	Domain                 ExtensionDomain
	ManagementTarget       ManagementTarget
	ExclusiveContributions []ContributionKind
}

func ResolveExtensionDomain(contributions []ContributionDefinition) (ExtensionDomain, error) {
	adapters := make([]ContributionAdapter, 0, len(contributions))
	for _, c := range contributions {
		adapters = append(adapters, c.EffectiveAdapter())
	}
	return ResolveDomainFromAdapters(adapters)
}

func ResolveDomainFromKinds(kinds []ContributionKind) (ExtensionDomain, error) {
	return ExtensionDomainGeneral, nil
}

func ResolveDomainFromAdapters(adapters []ContributionAdapter) (ExtensionDomain, error) {
	return ExtensionDomainGeneral, nil
}

func ClassifyExtension(contributions []ContributionDefinition) (DomainClassification, error) {
	domain, err := ResolveExtensionDomain(contributions)
	classification := DomainClassification{
		Domain: domain,
	}
	for _, c := range contributions {
		if IsExclusiveContributionAdapter(c.EffectiveAdapter()) {
			classification.ExclusiveContributions = append(classification.ExclusiveContributions, c.Kind)
		}
	}
	if err == nil {
		target, targetErr := ManagementTargetForDomain(domain)
		if targetErr != nil {
			return classification, targetErr
		}
		classification.ManagementTarget = target
	}
	return classification, err
}
