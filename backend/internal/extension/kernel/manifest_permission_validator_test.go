package kernel

import (
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/permission"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
)

func TestManifestPermissionValidator_UnknownPermissionFail(t *testing.T) {
	registry := permission.NewPermissionDefinitionRegistry()
	v := NewManifestPermissionValidator(registry)

	manifest := plugincontract.Manifest{
		Permissions: []plugincontract.Permission{
			{Name: "whatever.foo", Required: true},
		},
	}

	issues := v.Validate(manifest)
	if len(issues) != 1 {
		t.Fatalf("expected 1 issue, got %d", len(issues))
	}
	if issues[0].Code != "unknown_permission" {
		t.Fatalf("expected unknown_permission, got %s", issues[0].Code)
	}
}

func TestManifestPermissionValidator_ExistingPermissionsPass(t *testing.T) {
	registry := permission.NewPermissionDefinitionRegistry()
	v := NewManifestPermissionValidator(registry)

	manifest := plugincontract.Manifest{
		Permissions: []plugincontract.Permission{
			{Name: "character.read", Required: true},
			{Name: "provider.use", Required: true},
		},
	}

	issues := v.Validate(manifest)
	if len(issues) != 0 {
		t.Fatalf("expected no issues for valid existing permissions, got %d: %v", len(issues), issues)
	}
}
