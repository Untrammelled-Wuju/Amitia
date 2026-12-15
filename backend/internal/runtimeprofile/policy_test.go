package runtimeprofile

import "testing"

func TestPolicyForDeviceAgentKeepsExecutionDeviceLocal(t *testing.T) {
	policy := PolicyFor(ProfileDeviceAgent)
	if policy.FullHTTPAPI || policy.CoreBusinessServices {
		t.Fatal("device-agent must not enable cloud business HTTP services")
	}
	if !policy.DeviceExecutionPlane || !policy.LocalUIEndpoints {
		t.Fatal("device-agent runtime requires device execution and local UI endpoints")
	}
}

func TestPolicyForCloudCoreRetainsBusinessAuthority(t *testing.T) {
	policy := PolicyFor(ProfileCloudCore)
	if policy.DeviceExecutionPlane || policy.LocalUIEndpoints {
		t.Fatal("cloud-core must not host device execution plane or local UI endpoints")
	}
	if !policy.FullHTTPAPI || !policy.CoreBusinessServices {
		t.Fatal("cloud-core must retain business API authority")
	}
}
