package kernel

import (
	"context"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
)

func TestPromotedProviderRegistrarReflectsRuntimeHealth(t *testing.T) {
	registry := capability.NewProviderRegistry()
	registrar := capability.NewPromotedProviderRegistrar(nil, registry)
	input := capability.PromotedProviderInput{
		TargetID:          "notes.summarize",
		CandidateID:       "candidate-1",
		RuntimeInstanceID: "rt-def-1-instance",
		EntryPoint:        "index.js",
		Digest:            "sha256:abc",
		ContractVersion:   "plugin-v1",
	}
	_, instanceID, err := registrar.RegisterPromoted(context.Background(), input, capability.HealthReady, capability.ProviderAvailabilityAvailable)
	if err != nil {
		t.Fatalf("register healthy: %v", err)
	}
	instance, ok := registry.GetInstanceByID(instanceID)
	if !ok || instance.Health != capability.HealthReady || instance.Availability != capability.ProviderAvailabilityAvailable {
		t.Fatalf("healthy instance=%+v ok=%v", instance, ok)
	}

	next := input
	next.Digest = "sha256:def"
	_, nextID, err := registrar.RegisterPromoted(context.Background(), next, capability.HealthUnhealthy, capability.ProviderAvailabilityUnknown)
	if err != nil {
		t.Fatalf("register failed runtime: %v", err)
	}
	failed, ok := registry.GetInstanceByID(nextID)
	if !ok {
		t.Fatal("failed-runtime instance missing")
	}
	if failed.Health == capability.HealthReady || failed.Availability != capability.ProviderAvailabilityUnknown {
		t.Fatalf("unstarted/failed runtime must not look healthy: %+v", failed)
	}
	if _, ok := registry.GetInstanceByID(instanceID); !ok {
		t.Fatal("previous version instance must remain bound until rollback")
	}
}

func TestPromotedProviderRegistrarDeregisterRemovesBinding(t *testing.T) {
	registry := capability.NewProviderRegistry()
	registrar := capability.NewPromotedProviderRegistrar(nil, registry)
	targetID := "notes.summarize"
	input := capability.PromotedProviderInput{TargetID: targetID, CandidateID: "candidate-2", RuntimeInstanceID: "rt-def-2", Digest: "sha256:xyz"}
	_, instanceID, err := registrar.RegisterPromoted(context.Background(), input, capability.HealthReady, capability.ProviderAvailabilityAvailable)
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := registrar.DeregisterPromoted(context.Background(), targetID); err != nil {
		t.Fatalf("deregister: %v", err)
	}
	if _, ok := registry.GetInstanceByID(instanceID); ok {
		t.Fatal("instance must be removed after deregistration")
	}
	if defs := registry.ListByCapability(capability.ParseCapabilityID(targetID)); len(defs) != 0 {
		t.Fatalf("definitions must be cascaded: %+v", defs)
	}
}

func TestPromotedProviderRegistrarFailsClosedWithoutAuthority(t *testing.T) {
	registrar := capability.NewPromotedProviderRegistrar(nil, nil)
	if _, _, err := registrar.RegisterPromoted(context.Background(), capability.PromotedProviderInput{TargetID: "cap.x", CandidateID: "c"}, capability.HealthReady, capability.ProviderAvailabilityAvailable); err == nil {
		t.Fatal("registration without provider authority must fail closed")
	}
	if err := registrar.DeregisterPromoted(context.Background(), "cap.x"); err == nil {
		t.Fatal("deregistration without provider authority must fail closed")
	}
}
