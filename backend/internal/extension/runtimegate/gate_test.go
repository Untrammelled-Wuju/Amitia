package runtimegate

import "testing"

func TestFeatureGateDefaultsAndOverrides(t *testing.T) {
	if IsEnabled("com.example/feature") {
		t.Fatal("optional plugin must default to disabled")
	}
	Set("com.example/feature", true)
	t.Cleanup(func() { Set("com.example/feature", false) })
	if !IsEnabled("com.example/feature") {
		t.Fatal("optional plugin override must enable the gate")
	}
}

func TestHostRuntimeAllowlist(t *testing.T) {
	if !HostRuntimeAllowed(HostRuntimeCharacterActiveTask) {
		t.Fatal("active task host runtime must be allowed")
	}
	if !HostRuntimeAllowed(HostRuntimeChannelsHub) {
		t.Fatal("channels hub host runtime must be allowed")
	}
	if !HostRuntimeAllowed(HostRuntimeUserSpace) {
		t.Fatal("user space host runtime must be allowed")
	}
	if !HostRuntimeAllowed(HostRuntimeMobileNativePage) {
		t.Fatal("mobile native page host runtime must be allowed")
	}
	for _, runtimeID := range []string{
		HostRuntimeKernelWasm,
		HostRuntimeKernelHooks,
		HostRuntimeKernelTrusted,
		HostRuntimeKernelTasks,
		HostRuntimeKernelEvents,
		HostRuntimeKernelSchedules,
		HostRuntimeKernelDesktop,
		HostRuntimeKernelUpdates,
		HostRuntimeKernelDevConsole,
		HostRuntimeKernelDevMode,
	} {
		if !HostRuntimeAllowed(runtimeID) {
			t.Fatalf("%s host runtime must be allowed", runtimeID)
		}
	}
	if HostRuntimeAllowed("host.character.unknown") {
		t.Fatal("unknown host runtime must be rejected")
	}
}
