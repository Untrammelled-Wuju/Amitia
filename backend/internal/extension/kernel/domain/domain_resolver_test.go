package domain

import "testing"

func TestResolveGeneralDomain(t *testing.T) {
	contribs := []ContributionDefinition{
		{Kind: ContributionKindTool, Adapter: ContributionAdapterTool},
		{Kind: ContributionKindWorkflow, Adapter: ContributionAdapterWorkflow},
		{Kind: ContributionKindProvider, Adapter: ContributionAdapterProvider},
	}
	domain, err := ResolveExtensionDomain(contribs)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if domain != ExtensionDomainGeneral {
		t.Errorf("expected general, got %s", domain)
	}
}

func TestEmptyContributionsDefaultGeneral(t *testing.T) {
	domain, err := ResolveExtensionDomain(nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if domain != ExtensionDomainGeneral {
		t.Errorf("expected general for empty contributions, got %s", domain)
	}
}

func TestResolveDomainFromKinds(t *testing.T) {
	domain, err := ResolveDomainFromKinds([]ContributionKind{ContributionKindTool, ContributionKindProvider})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if domain != ExtensionDomainGeneral {
		t.Errorf("expected general, got %s", domain)
	}
}

func TestSkillMCPWorkflowRemainGeneral(t *testing.T) {
	skillContribs := []ContributionDefinition{{Kind: ContributionKindAgentSkill}}
	if domain, err := ResolveExtensionDomain(skillContribs); err != nil || domain != ExtensionDomainGeneral {
		t.Errorf("expected general for skill, got %s, err=%v", domain, err)
	}

	mcpContribs := []ContributionDefinition{{Kind: ContributionKindMCPServer}}
	if domain, err := ResolveExtensionDomain(mcpContribs); err != nil || domain != ExtensionDomainGeneral {
		t.Errorf("expected general for mcp_server, got %s, err=%v", domain, err)
	}

	workflowContribs := []ContributionDefinition{{Kind: ContributionKindWorkflow}}
	if domain, err := ResolveExtensionDomain(workflowContribs); err != nil || domain != ExtensionDomainGeneral {
		t.Errorf("expected general for workflow, got %s, err=%v", domain, err)
	}
}

func TestIsExclusiveContributionKind(t *testing.T) {
	if IsExclusiveContributionKind(ContributionKindTool) {
		t.Error("expected tool to not be exclusive")
	}
	if IsExclusiveContributionKind(ContributionKindProvider) {
		t.Error("expected provider to not be exclusive")
	}
	if IsExclusiveContributionKind(ContributionKindWorkflow) {
		t.Error("expected workflow to not be exclusive")
	}
}

func TestClassifyExtension(t *testing.T) {
	classification, err := ClassifyExtension([]ContributionDefinition{{Kind: ContributionKindTool, Adapter: ContributionAdapterTool}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if classification.Domain != ExtensionDomainGeneral {
		t.Errorf("expected general domain, got %s", classification.Domain)
	}
	if classification.ManagementTarget != ManagementTargetExtensionCenter {
		t.Errorf("expected extension_center target, got %s", classification.ManagementTarget)
	}
	if len(classification.ExclusiveContributions) != 0 {
		t.Errorf("expected no exclusive contributions, got %v", classification.ExclusiveContributions)
	}
}
