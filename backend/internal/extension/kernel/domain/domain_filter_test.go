package domain

import "testing"

func makeExtension(id string, domain ExtensionDomain) ExtensionDefinition {
	v, _ := ParseVersion("1.0.0")
	return ExtensionDefinition{
		ID:              ExtensionID(id),
		Name:            LocalizedText{Default: id},
		Version:         v,
		ManifestVersion: 1,
		Domain:          domain,
		Modules:         []ModuleDefinition{{ID: "main", ExtensionID: ExtensionID(id), Type: ModuleTypeBuiltin}},
	}
}

func TestExtensionCenterFilter(t *testing.T) {
	extensions := []ExtensionDefinition{
		makeExtension("general-a", ExtensionDomainGeneral),
		makeExtension("memory-a", ExtensionDomainMemory),
		makeExtension("general-b", ExtensionDomainGeneral),
	}
	result := FilterExtensionCenter(extensions)
	if len(result) != 2 {
		t.Fatalf("expected 2 extensions, got %d", len(result))
	}
	for _, ext := range result {
		if ext.Domain != ExtensionDomainGeneral {
			t.Errorf("expected only general in extension center, got %s", ext.Domain)
		}
	}
}

func TestFilterByDomain(t *testing.T) {
	extensions := []ExtensionDefinition{
		makeExtension("general-a", ExtensionDomainGeneral),
		makeExtension("memory-a", ExtensionDomainMemory),
	}
	result := FilterByDomain(extensions, DomainFilter{Domains: []ExtensionDomain{ExtensionDomainMemory}})
	if len(result) != 1 || result[0].Domain != ExtensionDomainMemory {
		t.Fatalf("expected 1 memory extension, got %+v", result)
	}
}

func TestFilterByDomainEmpty(t *testing.T) {
	extensions := []ExtensionDefinition{
		makeExtension("general-a", ExtensionDomainGeneral),
		makeExtension("memory-a", ExtensionDomainMemory),
	}
	result := FilterByDomain(extensions, DomainFilter{Domains: nil})
	if len(result) != 2 {
		t.Fatalf("expected all extensions when no domain filter, got %d", len(result))
	}
}

func TestFilterByManagementTarget(t *testing.T) {
	extensions := []ExtensionDefinition{
		makeExtension("general-a", ExtensionDomainGeneral),
		makeExtension("general-b", ExtensionDomainGeneral),
	}
	result, err := FilterByManagementTarget(extensions, ManagementFilter{Targets: []ManagementTarget{ManagementTargetExtensionCenter}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 2 {
		t.Fatalf("expected 2 extensions, got %d", len(result))
	}
}

func TestDomainFilterMatchesEmpty(t *testing.T) {
	filter := DomainFilter{}
	if !filter.Matches(ExtensionDomainGeneral) {
		t.Error("expected any domain to match when filter is empty")
	}
}
