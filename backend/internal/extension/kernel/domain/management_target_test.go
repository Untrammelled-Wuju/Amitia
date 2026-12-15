package domain

import "testing"

func TestManagementTargetValues(t *testing.T) {
	if string(ManagementTargetExtensionCenter) != "extension_center" {
		t.Errorf("expected extension_center, got %s", ManagementTargetExtensionCenter)
	}
}

func TestIsValidManagementTarget(t *testing.T) {
	valid := []ManagementTarget{
		ManagementTargetExtensionCenter,
	}
	for _, target := range valid {
		if !IsValidManagementTarget(target) {
			t.Errorf("expected %s to be valid", target)
		}
	}
	invalid := []ManagementTarget{"", "game_center", "pet_center", "plugin_center", "normal_center", "game", "extension", "provider_center", "channel_center"}
	for _, target := range invalid {
		if IsValidManagementTarget(target) {
			t.Errorf("expected %s to be invalid", target)
		}
	}
}

func TestManagementTargetForDomains(t *testing.T) {
	target, err := ManagementTargetForDomain(ExtensionDomainGeneral)
	if err != nil || target != ManagementTargetExtensionCenter {
		t.Fatalf("unexpected result: target=%s err=%v", target, err)
	}
	if _, err := ManagementTargetForDomain("unknown"); err == nil {
		t.Error("expected error for unknown domain")
	}
}

func TestManagementTargetHelpers(t *testing.T) {
	if !ManagementTargetExtensionCenter.IsExtensionCenter() {
		t.Error("unexpected helper state for extension_center")
	}
}
