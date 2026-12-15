package kernel

import (
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
)

func TestPackageCompatibilityUsesManifestRuntimeSourceOfTruth(t *testing.T) {
	service := plugincontract.Module{
		ID: "native-runtime",
		Runtime: &plugincontract.RuntimeSpec{
			Adapter: "service",
			Entry:   "bin/plugin",
		},
	}
	if !packageModuleSupported(service, "linux", "1.0.0") {
		t.Fatal("service module/runtime accepted by Manifest v1 must be installable by canonical package preview")
	}

	native := service
	native.Runtime = &plugincontract.RuntimeSpec{Adapter: "native", Entry: "bin/plugin"}
	if !packageModuleSupported(native, "windows", "1.0.0") {
		t.Fatal("native module with service runtime must be installable by canonical package preview")
	}

	unknown := service
	unknown.Runtime = &plugincontract.RuntimeSpec{Adapter: "plugin_service"}
	if packageModuleSupported(unknown, "linux", "1.0.0") {
		t.Fatal("unknown runtime type must remain unsupported")
	}
}

func TestPackagePlatformUsesCanonicalValues(t *testing.T) {
	cases := []struct {
		values   []string
		platform string
		want     bool
	}{
		{[]string{"macos"}, "darwin", true},
		{[]string{"darwin"}, "macos", true},
		{[]string{"win32"}, "windows", true},
		{[]string{"windows"}, "win32", true},
		{[]string{"linux"}, "linux", true},
		{[]string{"darwin"}, "darwin", true},
		{[]string{"windows"}, "windows", true},
		{[]string{"all"}, "darwin", true},
		{[]string{"linux"}, "windows", false},
	}
	for _, tc := range cases {
		if got := packagePlatformMatches(tc.values, tc.platform); got != tc.want {
			t.Fatalf("packagePlatformMatches(%v, %q) = %v, want %v", tc.values, tc.platform, got, tc.want)
		}
	}
}

func TestPackageModuleCompatibilityChecksMinimumHostVersion(t *testing.T) {
	mod := plugincontract.Module{
		ID: "runtime",
		Runtime: &plugincontract.RuntimeSpec{
			Adapter: "service",
		},
		Compatibility: &plugincontract.ModuleCompatibility{MinHostVersion: "2.0.0"},
	}
	if packageModuleSupported(mod, "linux", "1.9.9") {
		t.Fatal("module requiring newer host version was accepted")
	}
	if !packageModuleSupported(mod, "linux", "2.0.0") {
		t.Fatal("module minimum host version should accept equal host version")
	}
}
