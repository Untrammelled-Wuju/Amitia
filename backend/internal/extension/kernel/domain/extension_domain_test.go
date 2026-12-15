package domain

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestExtensionDomainValues(t *testing.T) {
	if string(ExtensionDomainGeneral) != "general" {
		t.Errorf("expected general, got %s", ExtensionDomainGeneral)
	}
}

func TestDefaultExtensionDomain(t *testing.T) {
	if d := DefaultExtensionDomain(); d != ExtensionDomainGeneral {
		t.Errorf("expected general, got %s", d)
	}
}

func TestIsValidExtensionDomain(t *testing.T) {
	valid := []ExtensionDomain{ExtensionDomainGeneral, ExtensionDomainMemory, ExtensionDomainProfile}
	for _, d := range valid {
		if !IsValidExtensionDomain(d) {
			t.Errorf("expected %s to be valid", d)
		}
	}
	invalid := []ExtensionDomain{"", "unknown", "minecraft", "gamex", "pet", "petx", "channel", "provider", "foobar"}
	for _, d := range invalid {
		if IsValidExtensionDomain(d) {
			t.Errorf("expected %s to be invalid", d)
		}
	}
}

func TestNormalizeExtensionDomain(t *testing.T) {
	if d := NormalizeExtensionDomain(""); d != ExtensionDomainGeneral {
		t.Errorf("expected empty to normalize to general, got %s", d)
	}
	if d := NormalizeExtensionDomain(ExtensionDomainGeneral); d != ExtensionDomainGeneral {
		t.Errorf("expected general to stay general, got %s", d)
	}
	if d := NormalizeExtensionDomain("foobar"); d != "foobar" {
		t.Errorf("expected foobar to stay foobar, got %s", d)
	}
}

func TestExtensionDomainHelpers(t *testing.T) {
	if !ExtensionDomainGeneral.IsGeneral() {
		t.Errorf("expected general.IsGeneral() to be true")
	}
}

func TestExtensionDefinitionDefaultDomainGeneral(t *testing.T) {
	v, _ := ParseVersion("1.0.0")
	def := ExtensionDefinition{
		ID:              "com.example/test",
		Version:         v,
		ManifestVersion: 1,
		Name:            LocalizedText{Default: "Test"},
		Modules:         []ModuleDefinition{{ID: "main", ExtensionID: "com.example/test", Type: ModuleTypeBuiltin}},
	}
	if err := def.Validate(); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if def.Domain != ExtensionDomainGeneral {
		t.Errorf("expected default domain to be general, got %s", def.Domain)
	}
}

func TestExtensionDefinitionInvalidDomain(t *testing.T) {
	v, _ := ParseVersion("1.0.0")
	def := ExtensionDefinition{
		ID:              "com.example/invalid",
		Version:         v,
		ManifestVersion: 1,
		Name:            LocalizedText{Default: "Invalid"},
		Domain:          "gamex",
		Modules:         []ModuleDefinition{{ID: "main", ExtensionID: "com.example/invalid", Type: ModuleTypeBuiltin}},
	}
	if err := def.Validate(); err == nil {
		t.Errorf("expected error for invalid domain 'gamex'")
	}
}

func TestExtensionDomainJSONSerialization(t *testing.T) {
	v, _ := ParseVersion("1.0.0")
	def := ExtensionDefinition{
		ID:              "com.example/test",
		Version:         v,
		ManifestVersion: 1,
		Name:            LocalizedText{Default: "Test"},
		Domain:          ExtensionDomainGeneral,
		Modules:         []ModuleDefinition{{ID: "main", ExtensionID: "com.example/test", Type: ModuleTypeBuiltin}},
	}
	data, err := json.Marshal(def)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !bytes.Contains(data, []byte(`"domain":"general"`)) {
		t.Errorf("expected domain:general in JSON, got: %s", string(data))
	}
}

func TestDomainFromContributionKinds(t *testing.T) {
	if d := DomainFromContributionKinds([]ContributionKind{ContributionKindTool}); d != ExtensionDomainGeneral {
		t.Errorf("expected general for tool contribution, got %s", d)
	}
}
