package kernel

import (
	"fmt"
	"runtime"
	"strings"

	"github.com/u-ai/backend/config"
	"github.com/u-ai/backend/internal/extension/kernel/domain"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	"github.com/u-ai/backend/internal/extension/platformcompat"
)

func currentPackageHostVersion() string {
	return config.AppVersion()
}

func packagePlatformMatches(values []string, platform string) bool {
	return platformcompat.Supports(values, platform)
}

func packageVersionMatches(actual, required string) bool {
	required = strings.TrimSpace(required)
	if required == "" {
		return true
	}
	actualVersion, actualErr := domain.ParseVersion(strings.TrimSpace(actual))
	requiredVersion, requiredErr := domain.ParseVersion(required)
	return actualErr == nil && requiredErr == nil && actualVersion.Compare(requiredVersion) >= 0
}

func packageVersionAtMost(actual, required string) bool {
	required = strings.TrimSpace(required)
	if required == "" {
		return true
	}
	actualVersion, actualErr := domain.ParseVersion(strings.TrimSpace(actual))
	requiredVersion, requiredErr := domain.ParseVersion(required)
	return actualErr == nil && requiredErr == nil && actualVersion.Compare(requiredVersion) <= 0
}

func appendPackageHostCompatibilityIssues(manifest plugincontract.Manifest, preview *InstallPreview) {
	if preview == nil {
		return
	}
	platform := runtime.GOOS
	hostVersion := currentPackageHostVersion()
	if !packagePlatformMatches(manifest.Compatibility.Platforms, platform) {
		preview.Issues = append(preview.Issues, PreviewIssue{
			Category: PreviewNotInstallable,
			Code:     "host_platform_unsupported",
			Message:  fmt.Sprintf("extension does not support host platform %s", platform),
			Path:     "compatibility.platforms",
		})
	}
	if !packageVersionMatches(hostVersion, manifest.Compatibility.MinHostVersion) {
		preview.Issues = append(preview.Issues, PreviewIssue{
			Category: PreviewNotInstallable,
			Code:     "host_version_too_old",
			Message:  fmt.Sprintf("host version %s does not match extension version %s", hostVersion, manifest.Compatibility.MinHostVersion),
			Path:     "compatibility.minHostVersion",
		})
	}
	if strings.TrimSpace(manifest.Compatibility.MaxHostVersion) != "" && !packageVersionAtMost(hostVersion, manifest.Compatibility.MaxHostVersion) {
		preview.Issues = append(preview.Issues, PreviewIssue{
			Category: PreviewNotInstallable,
			Code:     "host_version_too_new",
			Message:  fmt.Sprintf("host version %s does not match extension version %s", hostVersion, manifest.Compatibility.MaxHostVersion),
			Path:     "compatibility.maxHostVersion",
		})
	}
}

func packageModuleSupported(mod plugincontract.Module, platform, hostVersion string) bool {
	if !plugincontract.IsSupportedModuleType(mod.EffectiveType()) {
		return false
	}
	if mod.Runtime != nil && strings.TrimSpace(mod.Runtime.Adapter) != "" && !plugincontract.IsSupportedRuntimeAdapter(mod.Runtime.Adapter) {
		return false
	}
	if mod.Compatibility == nil {
		return true
	}
	if !packagePlatformMatches(mod.Compatibility.Platforms, platform) {
		return false
	}
	return packageVersionMatches(hostVersion, mod.Compatibility.MinHostVersion)
}
