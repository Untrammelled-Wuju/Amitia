package capability

import (
	"context"
	"fmt"
)

// PromotedProviderInput describes a promoted candidate that must be exposed as
// a production provider through the authoritative provider lifecycle.
type PromotedProviderInput struct {
	TargetID          string
	CandidateID       string
	RuntimeInstanceID string
	EntryPoint        string
	Digest            string
	ContractVersion   string
}

type PromotedProviderRegistrar interface {
	RegisterPromoted(ctx context.Context, input PromotedProviderInput, health HealthStatus, availability ProviderAvailabilityState) (ProviderID, ProviderInstanceID, error)
	DeregisterPromoted(ctx context.Context, targetID string) error
}

type providerPromotedRegistrar struct {
	lifecycle *ProviderLifecycleService
	registry  *ProviderRegistry
}

func NewPromotedProviderRegistrar(lifecycle *ProviderLifecycleService, registry *ProviderRegistry) PromotedProviderRegistrar {
	return &providerPromotedRegistrar{lifecycle: lifecycle, registry: registry}
}

const promotedProviderPrefix = "rsi.promoted."

func (r *providerPromotedRegistrar) RegisterPromoted(ctx context.Context, input PromotedProviderInput, health HealthStatus, availability ProviderAvailabilityState) (ProviderID, ProviderInstanceID, error) {
	if err := ctx.Err(); err != nil {
		return "", "", err
	}
	targetID := input.TargetID
	providerID := ParseProviderID(promotedProviderPrefix + targetID)
	capabilityID := ParseCapabilityID(targetID)
	definition := CapabilityProviderDefinition{
		ID:           providerID,
		CapabilityID: capabilityID,
		Kind:         ProviderKindExtension,
		Placement:    ProviderPlacementCore,
		ExtensionID:  targetID,
		RoutingMode:  RoutingModeProviderPreferred,
		Runtime: RuntimeBinding{
			RuntimeType: RuntimeTypePluginService,
			RuntimeID:   input.RuntimeInstanceID,
			HandlerName: input.EntryPoint,
		},
		Metadata: map[string]interface{}{
			"promotedProvider":  true,
			"rsiCandidateId":    input.CandidateID,
			"artifactDigest":    input.Digest,
			"contractVersion":   input.ContractVersion,
			"runtimeInstanceId": input.RuntimeInstanceID,
		},
	}
	if r.lifecycle != nil {
		if err := r.lifecycle.RegisterProvider(definition); err != nil {
			return "", "", err
		}
	} else if r.registry != nil {
		if err := r.registry.RegisterDefinition(definition); err != nil {
			return "", "", err
		}
	} else {
		return "", "", fmt.Errorf("promoted provider registration has no provider authority")
	}
	instanceID := ParseProviderInstanceID(promotedProviderPrefix + targetID + "@" + input.Digest)
	if health == "" {
		health = HealthUnknown
	}
	if availability == "" {
		availability = ProviderAvailabilityUnknown
	}
	instance := CapabilityProviderInstance{
		ID:                instanceID,
		ProviderID:        providerID,
		CapabilityID:      capabilityID,
		Placement:         ProviderPlacementCore,
		ExtensionID:       targetID,
		RuntimeInstanceID: input.RuntimeInstanceID,
		Health:            health,
		Availability:      availability,
	}
	if err := instance.Validate(); err != nil {
		return "", "", fmt.Errorf("promoted provider instance invalid: %w", err)
	}
	if r.lifecycle != nil {
		if err := r.lifecycle.RegisterInstance(instance); err != nil {
			return "", "", err
		}
	} else if r.registry != nil {
		if err := r.registry.RegisterInstance(instance); err != nil {
			return "", "", err
		}
	}
	return providerID, instanceID, nil
}

func (r *providerPromotedRegistrar) DeregisterPromoted(ctx context.Context, targetID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	providerID := ParseProviderID(promotedProviderPrefix + targetID)
	if r.lifecycle != nil {
		_, err := r.lifecycle.UnregisterProvider(providerID)
		return err
	}
	if r.registry != nil {
		_, err := r.registry.DeregisterDefinitionCascade(providerID)
		return err
	}
	return fmt.Errorf("promoted provider deregistration has no provider authority")
}
