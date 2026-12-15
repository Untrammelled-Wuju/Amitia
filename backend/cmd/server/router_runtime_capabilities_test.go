package main

import (
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/u-ai/backend/internal/runtimeprofile"
)

func runtimeCapability(t *testing.T, payload gin.H, key string) bool {
	t.Helper()
	caps, ok := payload["capabilities"].(gin.H)
	if !ok {
		t.Fatalf("capabilities has unexpected type %T", payload["capabilities"])
	}
	value, ok := caps[key].(bool)
	if !ok {
		t.Fatalf("capabilities[%q] has unexpected type %T", key, caps[key])
	}
	return value
}

func TestPublicRuntimeCapabilitiesDeviceAgentPolicy(t *testing.T) {
	services := &AppServices{
		RuntimeProfile: runtimeprofile.ProfileDeviceAgent,
		RuntimePolicy:  runtimeprofile.PolicyFor(runtimeprofile.ProfileDeviceAgent),
	}
	payload := publicRuntimeCapabilities(services)
	if !runtimeCapability(t, payload, "devicePluginRuntime") || !runtimeCapability(t, payload, "deviceExecutionPlane") || !runtimeCapability(t, payload, "localUIEndpoints") {
		t.Fatalf("unexpected device agent capabilities: %+v", payload)
	}
}

func TestPublicRuntimeCapabilitiesFailClosedOnProfilePolicyMismatch(t *testing.T) {
	services := &AppServices{
		RuntimeProfile: runtimeprofile.ProfileCloudCore,
		RuntimePolicy:  runtimeprofile.PolicyFor(runtimeprofile.ProfileLocal),
	}
	payload := publicRuntimeCapabilities(services)
	if payload["runtimeProfile"] != "unknown" {
		t.Fatalf("runtimeProfile = %v, want unknown for inconsistent profile/policy", payload["runtimeProfile"])
	}
	for _, key := range []string{"devicePluginRuntime", "deviceExecutionPlane", "localUIEndpoints"} {
		if runtimeCapability(t, payload, key) {
			t.Fatalf("capabilities[%q] = true, want fail-closed false", key)
		}
	}
}
