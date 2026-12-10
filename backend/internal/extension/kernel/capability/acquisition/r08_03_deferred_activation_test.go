package acquisition

import (
	"context"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
)

type r08LifecycleCounter struct {
	enabled  []capability.ProviderID
	disabled []capability.ProviderID
}

func (c *r08LifecycleCounter) Enable(id capability.ProviderID) error {
	c.enabled = append(c.enabled, id)
	return nil
}

func (c *r08LifecycleCounter) Disable(id capability.ProviderID) error {
	c.disabled = append(c.disabled, id)
	return nil
}

type r08InstallOnlyInstaller struct {
	installs int
}

func (f *r08InstallOnlyInstaller) Method() InstallMethod { return InstallExtension }

func (f *r08InstallOnlyInstaller) Install(_ context.Context, candidate CapabilityCandidate, target DeploymentTarget) (InstalledCapability, error) {
	f.installs++
	installed := InstalledCapability{
		Candidate:     candidate,
		Target:        target,
		CapabilityIDs: candidate.Capabilities,
		InstalledAt:   time.Now(),
	}
	return installed, nil
}

func (f *r08InstallOnlyInstaller) Rollback(context.Context, InstalledCapability) error { return nil }

func (f *r08InstallOnlyInstaller) VerifyPackageInstalled(context.Context, InstalledCapability) (bool, error) {
	return true, nil
}

// R08-03：扩展包的安装态（installOnly）只落安装元数据，不得调用 Provider 生命周期
// 去启用/启动宿主；启用必须由后续按需触发产生。
func TestR08InstallOnlyAcquisitionDefersProviderActivation(t *testing.T) {
	ctx := context.Background()
	installer := &r08InstallOnlyInstaller{}
	installerRegistry := &InstallerRegistry{installers: map[InstallMethod]Installer{}}
	installerRegistry.Register(InstallExtension, installer)

	sourceRegistry := NewSourceRegistry()
	sourceRegistry.Register(NewExplicitSource())

	lifecycle := &r08LifecycleCounter{}
	service := &AcquisitionService{
		planner:           NewPlanner(NewSourceSearchService(sourceRegistry), NewPolicyEngine(), NewDeploymentPlanner()),
		registry:          sourceRegistry,
		installerRegistry: installerRegistry,
		providerRegistry:  capability.NewProviderRegistry(),
		providerLifecycle: lifecycle,
		resumeContexts:    map[string]CapabilityResumeContext{},
		discovered:        map[string]discoveredCandidate{},
	}
	request := AcquisitionRequest{
		CapabilityID: "automation.demo",
		SpaceID:      "space-1",
		ExtensionID:  "com.example/demo",
		Install: &CandidateInstallDescriptor{
			Method:           InstallExtension,
			ExtensionPackage: &ExtensionInstallDescriptor{PackageURI: "file:///tmp/demo.amitia"},
		},
	}
	result, err := service.Acquire(ctx, request, true)
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	if !result.Installed {
		t.Fatalf("result not installed: %+v", result)
	}
	if result.Enabled {
		t.Fatal("install-only acquisition reported enabled")
	}
	if installer.installs != 1 {
		t.Fatalf("installs=%d want 1", installer.installs)
	}
	if len(lifecycle.enabled) != 0 {
		t.Fatalf("install-only path activated providers: %v", lifecycle.enabled)
	}
	t.Logf("r08-03 acquisition install_only installs=1 provider_enable_calls=0")
}
