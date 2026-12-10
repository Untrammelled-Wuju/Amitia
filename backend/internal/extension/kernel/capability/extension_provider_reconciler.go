package capability

import (
	"fmt"
	"strings"

	"github.com/u-ai/backend/internal/extension/kernel/domain"
)

type ExtensionProviderReconciler struct {
	lifecycle *ProviderLifecycleService
	registry  *ProviderRegistry
}

func NewExtensionProviderReconciler(lifecycle *ProviderLifecycleService, registry *ProviderRegistry) *ExtensionProviderReconciler {
	return &ExtensionProviderReconciler{
		lifecycle: lifecycle,
		registry:  registry,
	}
}

func (r *ExtensionProviderReconciler) ReconcileDefinitions(def domain.ExtensionDefinition) error {
	defs, err := ProviderDefinitionsFromExtension(def)
	if err != nil {
		return fmt.Errorf("reconcile provider definitions: %w", err)
	}

	existing := r.registry.ListByExtension(string(def.ID))
	existingByID := make(map[ProviderID]*CapabilityProviderDefinition)
	for _, d := range existing {
		if d != nil {
			existingByID[d.ID] = d
		}
	}

	defByID := make(map[ProviderID]CapabilityProviderDefinition)
	for _, d := range defs {
		defByID[d.ID] = d
	}

	for id := range existingByID {
		if _, ok := defByID[id]; !ok {
			if existingByID[id] != nil && existingByID[id].Kind == ProviderKindBuiltin {
				continue
			}
			if r.lifecycle != nil {
				if _, err := r.lifecycle.UnregisterProvider(id); err != nil {
					return fmt.Errorf("unregister provider %s: %w", id, err)
				}
			} else {
				r.registry.DeregisterDefinitionCascade(id)
			}
		}
	}

	for _, d := range defs {
		if r.lifecycle != nil {
			if err := r.lifecycle.RegisterProvider(d); err != nil {
				return fmt.Errorf("register provider %s: %w", d.ID, err)
			}
		} else {
			if err := r.registry.RegisterDefinition(d); err != nil {
				return fmt.Errorf("register provider %s: %w", d.ID, err)
			}
		}
	}

	return nil
}

func (r *ExtensionProviderReconciler) RemoveExtension(extensionID string) error {
	defs := r.registry.ListByExtension(extensionID)
	for _, d := range defs {
		if d == nil {
			continue
		}
		if r.lifecycle != nil {
			if _, err := r.lifecycle.UnregisterProvider(d.ID); err != nil {
				return fmt.Errorf("unregister provider %s: %w", d.ID, err)
			}
		} else {
			r.registry.DeregisterDefinitionCascade(d.ID)
		}
	}
	return nil
}

func (r *ExtensionProviderReconciler) SnapshotExtension(extensionID string) []*CapabilityProviderDefinition {
	return r.registry.ListByExtension(extensionID)
}

func (r *ExtensionProviderReconciler) RestoreExtension(defs []*CapabilityProviderDefinition) error {
	if len(defs) == 0 {
		return nil
	}
	extensionID := defs[0].ExtensionID
	current := r.registry.ListByExtension(extensionID)
	currentByID := make(map[ProviderID]*CapabilityProviderDefinition)
	for _, d := range current {
		if d != nil {
			currentByID[d.ID] = d
		}
	}

	for _, d := range current {
		if d == nil {
			continue
		}
		if _, ok := findProviderDefByID(defs, d.ID); !ok {
			if r.lifecycle != nil {
				if _, err := r.lifecycle.UnregisterProvider(d.ID); err != nil {
					return fmt.Errorf("restore: unregister provider %s: %w", d.ID, err)
				}
			} else {
				r.registry.DeregisterDefinitionCascade(d.ID)
			}
		}
	}

	for _, d := range defs {
		if d == nil {
			continue
		}
		if r.lifecycle != nil {
			if err := r.lifecycle.RegisterProvider(*d); err != nil {
				return fmt.Errorf("restore: register provider %s: %w", d.ID, err)
			}
		} else {
			if err := r.registry.RegisterDefinition(*d); err != nil {
				return fmt.Errorf("restore: register provider %s: %w", d.ID, err)
			}
		}
	}
	return nil
}

// ReconcileRuntimeHealth 依据真实宿主探测结果，增量刷新指定扩展/模块下所有
// provider 实例的健康与可用性。它只触及匹配 provider 的实例，不重建定义、
// 不重排其他扩展，也不把「存在注册记录」当作健康依据。
func (r *ExtensionProviderReconciler) ReconcileRuntimeHealth(extensionID, moduleID string, health HealthStatus) error {
	extensionID = strings.TrimSpace(extensionID)
	moduleID = strings.TrimSpace(moduleID)
	if extensionID == "" || moduleID == "" {
		return nil
	}
	defs := r.registry.ListByExtension(extensionID)
	availability := ProviderAvailabilityUnknown
	switch health {
	case HealthReady, HealthDegraded:
		availability = ProviderAvailabilityAvailable
	case HealthUnhealthy:
		availability = ProviderAvailabilityUnavailable
	}
	for _, def := range defs {
		if def == nil || def.ModuleID != moduleID {
			continue
		}
		instances := r.registry.ListInstancesByProvider(def.ID)
		for _, inst := range instances {
			if inst == nil {
				continue
			}
			if err := r.updateInstanceHealth(inst.ID, health); err != nil {
				return fmt.Errorf("reconcile runtime health for provider %s instance %s: %w", def.ID, inst.ID, err)
			}
			if availability == ProviderAvailabilityUnknown {
				continue
			}
			if err := r.updateInstanceAvailability(inst.ID, availability); err != nil {
				return fmt.Errorf("reconcile runtime availability for provider %s instance %s: %w", def.ID, inst.ID, err)
			}
		}
	}
	return nil
}

func (r *ExtensionProviderReconciler) updateInstanceHealth(id ProviderInstanceID, health HealthStatus) error {
	if r.lifecycle != nil {
		return r.lifecycle.UpdateInstanceHealth(id, health)
	}
	return r.registry.UpdateInstanceHealth(id, health)
}

func (r *ExtensionProviderReconciler) updateInstanceAvailability(id ProviderInstanceID, availability ProviderAvailabilityState) error {
	if r.lifecycle != nil {
		return r.lifecycle.UpdateInstanceAvailability(id, availability)
	}
	return r.registry.UpdateInstanceAvailability(id, availability)
}

func findProviderDefByID(defs []*CapabilityProviderDefinition, id ProviderID) (*CapabilityProviderDefinition, bool) {
	for _, d := range defs {
		if d != nil && d.ID == id {
			return d, true
		}
	}
	return nil, false
}
