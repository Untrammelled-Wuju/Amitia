package kernel

import (
	"context"
	"fmt"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/domain"
	"github.com/u-ai/backend/internal/extension/kernel/persistence/sqlite"
	"log"
)

func activateBuiltinUIContributions(
	ctx context.Context,
	installer *TypedContributionInstaller,
	instRepo domain.InstallationRepository,
	defRepo domain.DefinitionRepository,
	contribRepo sqlite.ContributionRepository,
) error {
	if installer == nil || instRepo == nil || defRepo == nil || contribRepo == nil {
		return nil
	}
	installations, err := instRepo.ListInstallations(ctx)
	if err != nil {
		return fmt.Errorf("kernel: list builtin installations: %w", err)
	}
	for _, inst := range installations {
		if !extensionInstallationIsSystemManaged(ctx, defRepo, inst) || inst.EnablementState != domain.EnablementEnabled {
			continue
		}
		contributions, err := contribRepo.ListContributions(ctx, inst.ExtensionID)
		if err != nil {
			return fmt.Errorf("kernel: list builtin contributions %s: %w", inst.ExtensionID, err)
		}
		for _, contrib := range contributions {
			if contrib.EffectiveAdapter() == domain.ContributionAdapterUI {
				if err := installer.activateUI(ctx, contrib, inst.Generation); err != nil {
					return fmt.Errorf("kernel: activate builtin ui contribution %s: %w", contrib.ID, err)
				}
			}
		}
	}
	return nil
}

func reconcileEnabledBuiltinProviderInstances(
	ctx context.Context,
	defs domain.DefinitionRepository,
	installations domain.InstallationRepository,
	reconciler capability.ProviderInstanceReconciler,
) error {
	if defs == nil || installations == nil || reconciler == nil {
		return nil
	}
	items, err := installations.ListInstallations(ctx)
	if err != nil {
		return err
	}
	for _, inst := range items {
		if inst.InstallationState != domain.InstallationStateInstalled ||
			inst.EnablementState != domain.EnablementEnabled {
			continue
		}
		definition, err := defs.GetExtension(ctx, inst.ExtensionID, inst.InstalledVersion)
		if err != nil {
			continue
		}
		if !extensionDefinitionIsSystemManaged(definition) {
			continue
		}
		if instances, err := reconciler.ActivateExtension(definition, nil); err != nil {
			return fmt.Errorf("activate provider instances for %s: %w", inst.ExtensionID, err)
		} else {
			log.Printf("[builtin-provider] %s activated %d provider instances", inst.ExtensionID, len(instances))
		}
	}
	return nil
}

func extensionDefinitionIsSystemManaged(definition domain.ExtensionDefinition) bool {
	managed, _ := definition.Metadata["system.managed"].(bool)
	return managed
}
