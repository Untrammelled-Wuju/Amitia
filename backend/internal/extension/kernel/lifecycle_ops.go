package kernel

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/domain"
	"github.com/u-ai/backend/internal/extension/kernel/enablement"
	"github.com/u-ai/backend/internal/extension/kernel/extension_page_host"
	"github.com/u-ai/backend/internal/extension/kernel/persistence/sqlite"
	"github.com/u-ai/backend/internal/extension/kernel/runtime_supervisor"
	"github.com/u-ai/backend/internal/extension/kernel/scope"
	"github.com/u-ai/backend/internal/extension/kernel/ui_contribution"
	"github.com/u-ai/backend/internal/extension/runtimegate"
)

type moduleEnablementSnapshot struct {
	subject        enablement.StateSubject
	prevEnablement enablement.EnablementState
	prevDesired    enablement.DesiredRuntimeState
}

type enableTransaction struct {
	runtime                    *Runtime
	extID                      domain.ExtensionID
	extensionID                string
	operationID                string
	sagaRepo                   *LifecycleSagaRepository
	prevInst                   domain.ExtensionInstallation
	prevExtEnablement          enablement.EnablementState
	prevExtDesired             enablement.DesiredRuntimeState
	moduleSnapshots            []moduleEnablementSnapshot
	startedInstanceIDs         []string
	instCommitted              bool
	extEnablementCommitted     bool
	modulesCommitted           int
	contributionsActivated     bool
	servicesActivated          bool
	providerInstancesActivated bool
	providerInstanceIDs        []capability.ProviderInstanceID
	uiRegistered               bool
	scopeSeeded                bool
}

func (r *Runtime) Enable(ctx context.Context, extensionID string) error {
	return r.enable(ctx, extensionID, false)
}

func (r *Runtime) enable(ctx context.Context, extensionID string, force bool) error {
	if r.container == nil {
		return errors.New("kernel: container not attached")
	}
	extID := domain.ExtensionID(extensionID)

	lock := r.getEnableLock(extensionID)
	lock.Lock()
	defer lock.Unlock()
	if r.container.CandidateMgr != nil {
		if err := r.container.CandidateMgr.RecoveryError(extID); err != nil {
			return fmt.Errorf("kernel: extension %s candidate recovery: %w", extensionID, err)
		}
	}

	inst, err := r.container.InstallationRepository.GetInstallation(ctx, extID)
	if err != nil {
		return fmt.Errorf("kernel: get installation: %w", err)
	}
	if !inst.AllowsEnable() {
		return fmt.Errorf("kernel: extension %s requires recovery before it can be enabled", extensionID)
	}
	if inst.EnablementState == domain.EnablementEnabled && !force {
		return nil
	}
	if inst.Metadata == nil {
		inst.Metadata = map[string]any{}
	}
	inst.Metadata["user.enabled"] = true
	inst.Metadata["user.disabled"] = false
	prevInst := inst
	prevExtEnablement := enablement.EnablementDisabled
	prevExtDesired := enablement.DesiredRuntimeStopped
	if inst.EnablementState == domain.EnablementEnabled {
		prevExtEnablement = enablement.EnablementEnabled
		prevExtDesired = enablement.DesiredRuntimeStarted
	}

	modules, err := r.container.ModuleRepository.ListModules(ctx, extID)
	if err != nil {
		return fmt.Errorf("kernel: list modules: %w", err)
	}
	gameHostOwnedModules, err := r.gameHostOwnedRuntimeModules(ctx, extID)
	if err != nil {
		return fmt.Errorf("kernel: resolve game runtime ownership: %w", err)
	}
	if err := r.validateInstalledPluginServiceChange(extID, true); err != nil {
		return fmt.Errorf("kernel: validate plugin service activation: %w", err)
	}

	moduleSnapshots := make([]moduleEnablementSnapshot, 0, len(modules))
	for _, mod := range modules {
		modSubject := enablement.StateSubject{
			Kind:     enablement.SubjectModule,
			ID:       string(mod.ID),
			ParentID: extensionID,
		}
		prevModState, _ := r.container.EnablementStore.Get(ctx, modSubject)
		moduleSnapshots = append(moduleSnapshots, moduleEnablementSnapshot{
			subject:        modSubject,
			prevEnablement: prevModState.Enablement,
			prevDesired:    prevModState.DesiredRuntime,
		})
	}

	candidateGeneration := inst.Generation + 1
	if err := r.registerServiceModuleDefinitions(ctx, extID, inst.InstalledVersion, modules); err != nil {
		return fmt.Errorf("kernel: register service runtimes for %s: %w", extensionID, err)
	}
	operationID := fmt.Sprintf("enable-%s-%d", extensionID, time.Now().UnixNano())
	r.logEnableStep(operationID, extensionID, "acquire_lock", "succeeded", nil)

	tx := &enableTransaction{
		runtime:           r,
		extID:             extID,
		extensionID:       extensionID,
		operationID:       operationID,
		sagaRepo:          r.sagaRepo,
		prevInst:          prevInst,
		prevExtEnablement: prevExtEnablement,
		prevExtDesired:    prevExtDesired,
		moduleSnapshots:   moduleSnapshots,
	}

	if r.sagaRepo != nil {
		now := time.Now().UTC()
		op := &LifecycleOperation{
			OperationID:         operationID,
			ExtensionID:         extensionID,
			OperationType:       "enable",
			FromState:           string(prevInst.EnablementState),
			TargetState:         string(domain.EnablementEnabled),
			StableGeneration:    inst.Generation,
			CandidateGeneration: candidateGeneration,
			Status:              LifecycleOperationRunning,
			CurrentStep:         "acquire_lock",
			CreatedAt:           now,
			UpdatedAt:           now,
		}
		if err := r.sagaRepo.CreateOperation(ctx, op); err != nil {
			log.Printf("[enable-tx] failed to persist lifecycle operation %s: %v", operationID, err)
		}
		r.persistLifecycleStep(ctx, operationID, "acquire_lock", LifecycleStepSucceeded, nil)
	}

	if r.container.ScopeManager != nil {
		tx.scopeSeeded = true
		if err := r.seedExtensionScopeBindings(ctx, extensionID, modules); err != nil {
			rbErr := tx.rollback(ctx)
			r.logEnableStep(operationID, extensionID, "seed_scope_bindings", "failed", err)
			r.persistLifecycleStep(ctx, operationID, "seed_scope_bindings", LifecycleStepFailed, err)
			r.updateLifecycleOperationStatus(ctx, operationID, LifecycleOperationCompensating, "seed_scope_bindings", err)
			return errors.Join(fmt.Errorf("kernel: seed scope bindings: %w", err), rbErr)
		}
		r.logEnableStep(operationID, extensionID, "seed_scope_bindings", "succeeded", nil)
		r.persistLifecycleStep(ctx, operationID, "seed_scope_bindings", LifecycleStepSucceeded, nil)
	}

	var startedInstanceIDs []string
	if r.container.RuntimeSupervisor != nil {
		for _, mod := range modules {
			if isGameHostOwnedRuntimeModule(gameHostOwnedModules, mod.ID) {
				continue
			}
			if mod.Runtime != nil && mod.Runtime.Type != "" && mod.Runtime.Type != domain.RuntimeTypeBuiltin {
				spec := buildModuleInstanceSpec(extID, mod.ID, mod.Runtime, candidateGeneration)
				result := r.container.RuntimeSupervisor.Reconcile(ctx, runtime_supervisor.ReconcileRequest{
					DefinitionID: spec.DefinitionID,
					Desired:      runtime_supervisor.DesiredRunning,
					Spec:         spec,
				})
				if result.Error != nil || result.Actual != runtime_supervisor.ActualReady {
					stopErr := r.stopInstances(ctx, startedInstanceIDs)
					if stopErr != nil {
						r.markRequiresRecovery(ctx, extID, prevInst)
						r.logEnableStep(operationID, extensionID, "stop_runtime_on_failure", "failed", stopErr)
					}
					rtErr := runtime_supervisor.ClassifyReconcileError(result)
					if rtErr == nil {
						rtErr = runtime_supervisor.NewRuntimeError(
							runtime_supervisor.CodeRuntimeReconcileFailed,
							fmt.Sprintf("extension=%s module=%s actual=%s", extensionID, mod.ID, result.Actual),
							result.Error,
						)
					}
					r.recordRuntimeOperation(ctx, extID, "enable", rtErr)
					r.logEnableStep(operationID, extensionID, "start_runtime", "failed", rtErr)
					r.persistLifecycleStep(ctx, operationID, "start_runtime", LifecycleStepFailed, rtErr)
					r.updateLifecycleOperationStatus(ctx, operationID, LifecycleOperationCompensating, "start_runtime", rtErr)
					return errors.Join(fmt.Errorf("kernel: enable extension %s: runtime reconcile failed: %w", extensionID, rtErr), stopErr)
				}
				if result.InstanceID != "" {
					startedInstanceIDs = append(startedInstanceIDs, result.InstanceID)
				}
			}
		}
	}
	tx.startedInstanceIDs = startedInstanceIDs
	r.logEnableStep(operationID, extensionID, "start_runtime", "succeeded", nil)
	r.persistLifecycleStep(ctx, operationID, "start_runtime", LifecycleStepSucceeded, nil)

	if r.container.RuntimeSupervisor != nil {
		for _, sid := range startedInstanceIDs {
			snap, hcErr := r.container.RuntimeSupervisor.GetInstance(ctx, sid)
			if hcErr != nil {
				rbErr := tx.rollback(ctx)
				r.logEnableStep(operationID, extensionID, "health_check", "failed", hcErr)
				r.persistLifecycleStep(ctx, operationID, "health_check", LifecycleStepFailed, hcErr)
				r.updateLifecycleOperationStatus(ctx, operationID, LifecycleOperationCompensating, "health_check", hcErr)
				return errors.Join(fmt.Errorf("kernel: health check instance %s: %w", sid, hcErr), rbErr)
			}
			if snap.Health != runtime_supervisor.HealthHealthy && snap.Health != runtime_supervisor.HealthDegraded {
				rbErr := tx.rollback(ctx)
				hErr := fmt.Errorf("kernel: instance %s unhealthy: %s", sid, snap.Health)
				r.logEnableStep(operationID, extensionID, "health_check", "failed", hErr)
				r.persistLifecycleStep(ctx, operationID, "health_check", LifecycleStepFailed, hErr)
				r.updateLifecycleOperationStatus(ctx, operationID, LifecycleOperationCompensating, "health_check", hErr)
				return errors.Join(hErr, rbErr)
			}
		}
	}
	r.logEnableStep(operationID, extensionID, "health_check", "succeeded", nil)
	r.persistLifecycleStep(ctx, operationID, "health_check", LifecycleStepSucceeded, nil)

	inst.EnablementState = domain.EnablementEnabled
	inst.UpdatedAt = time.Now().UTC()
	inst.Generation = candidateGeneration
	if err := r.container.InstallationRepository.PutInstallation(ctx, inst); err != nil {
		rbErr := tx.rollback(ctx)
		r.logEnableStep(operationID, extensionID, "commit_installation", "failed", err)
		r.persistLifecycleStep(ctx, operationID, "commit_installation", LifecycleStepFailed, err)
		r.updateLifecycleOperationStatus(ctx, operationID, LifecycleOperationCompensating, "commit_installation", err)
		return errors.Join(fmt.Errorf("kernel: commit installation enabled: %w", err), rbErr)
	}
	tx.instCommitted = true
	r.logEnableStep(operationID, extensionID, "commit_installation", "succeeded", nil)
	r.persistLifecycleStep(ctx, operationID, "commit_installation", LifecycleStepSucceeded, nil)

	extSubject := enablement.StateSubject{Kind: enablement.SubjectExtension, ID: extensionID}
	if err := r.container.EnablementStore.SetEnablement(ctx, extSubject, enablement.EnablementEnabled); err != nil {
		rbErr := tx.rollback(ctx)
		r.logEnableStep(operationID, extensionID, "commit_enablement", "failed", err)
		return errors.Join(fmt.Errorf("kernel: set extension enablement: %w", err), rbErr)
	}
	if err := r.container.EnablementStore.SetDesiredRuntime(ctx, extSubject, enablement.DesiredRuntimeStarted); err != nil {
		tx.extEnablementCommitted = true
		rbErr := tx.rollback(ctx)
		r.logEnableStep(operationID, extensionID, "commit_enablement", "failed", err)
		return errors.Join(fmt.Errorf("kernel: set desired runtime: %w", err), rbErr)
	}
	tx.extEnablementCommitted = true
	r.logEnableStep(operationID, extensionID, "commit_enablement", "succeeded", nil)

	for i, mod := range modules {
		modSubject := enablement.StateSubject{
			Kind:     enablement.SubjectModule,
			ID:       string(mod.ID),
			ParentID: extensionID,
		}
		if err := r.container.EnablementStore.SetEnablement(ctx, modSubject, enablement.EnablementEnabled); err != nil {
			rbErr := tx.rollback(ctx)
			r.logEnableStep(operationID, extensionID, "commit_enablement", "failed", err)
			return errors.Join(fmt.Errorf("kernel: set module %s enablement: %w", mod.ID, err), rbErr)
		}
		if err := r.container.EnablementStore.SetDesiredRuntime(ctx, modSubject, enablement.DesiredRuntimeStarted); err != nil {
			tx.modulesCommitted = i + 1
			rbErr := tx.rollback(ctx)
			r.logEnableStep(operationID, extensionID, "commit_enablement", "failed", err)
			return errors.Join(fmt.Errorf("kernel: set module %s desired runtime: %w", mod.ID, err), rbErr)
		}
		tx.modulesCommitted = i + 1
	}
	r.logEnableStep(operationID, extensionID, "commit_enablement", "succeeded", nil)
	r.persistLifecycleStep(ctx, operationID, "commit_enablement", LifecycleStepSucceeded, nil)
	r.logEnableStep(operationID, extensionID, "promote_generation", "succeeded", nil)
	r.persistLifecycleStep(ctx, operationID, "promote_generation", LifecycleStepSucceeded, nil)

	if r.container.ContributionInstaller != nil {
		if err := r.container.ContributionInstaller.ActivateContributions(ctx, extID); err != nil {
			rbErr := tx.rollback(ctx)
			r.logEnableStep(operationID, extensionID, "activate_contributions", "failed", err)
			r.persistLifecycleStep(ctx, operationID, "activate_contributions", LifecycleStepFailed, err)
			r.updateLifecycleOperationStatus(ctx, operationID, LifecycleOperationCompensating, "activate_contributions", err)
			return errors.Join(fmt.Errorf("kernel: activate contributions: %w", err), rbErr)
		}
		tx.contributionsActivated = true
	}
	r.logEnableStep(operationID, extensionID, "activate_contributions", "succeeded", nil)
	r.persistLifecycleStep(ctx, operationID, "activate_contributions", LifecycleStepSucceeded, nil)
	if err := r.setInstalledPluginServices(extID, true); err != nil {
		rbErr := tx.rollback(ctx)
		r.logEnableStep(operationID, extensionID, "activate_services", "failed", err)
		r.persistLifecycleStep(ctx, operationID, "activate_services", LifecycleStepFailed, err)
		r.updateLifecycleOperationStatus(ctx, operationID, LifecycleOperationCompensating, "activate_services", err)
		return errors.Join(fmt.Errorf("kernel: activate plugin services: %w", err), rbErr)
	}
	tx.servicesActivated = true
	r.logEnableStep(operationID, extensionID, "activate_services", "succeeded", nil)
	r.persistLifecycleStep(ctx, operationID, "activate_services", LifecycleStepSucceeded, nil)

	if r.container.ProviderInstanceReconciler != nil && r.container.DefinitionRepository != nil {
		def, defErr := r.container.DefinitionRepository.GetExtension(ctx, extID, inst.InstalledVersion)
		if defErr == nil {
			runtimeResults := make(map[domain.ModuleID]capability.RuntimeReadyResult)
			for _, sid := range startedInstanceIDs {
				if r.container.RuntimeSupervisor != nil {
					snap, _ := r.container.RuntimeSupervisor.GetInstance(ctx, sid)
					if snap.Identity.ModuleID != "" {
						runtimeResults[snap.Identity.ModuleID] = capability.RuntimeReadyResult{
							InstanceID: sid,
							Health:     string(snap.Health),
						}
					}
				}
			}
			if providerIDs, piErr := r.container.ProviderInstanceReconciler.ActivateExtension(def, runtimeResults); piErr != nil {
				rbErr := tx.rollback(ctx)
				r.logEnableStep(operationID, extensionID, "activate_provider_instances", "failed", piErr)
				r.persistLifecycleStep(ctx, operationID, "activate_provider_instances", LifecycleStepFailed, piErr)
				r.updateLifecycleOperationStatus(ctx, operationID, LifecycleOperationCompensating, "activate_provider_instances", piErr)
				return errors.Join(fmt.Errorf("kernel: activate provider instances: %w", piErr), rbErr)
			} else {
				tx.providerInstancesActivated = true
				tx.providerInstanceIDs = providerIDs
			}
		}
	}

	if r.container.DesktopPetPluginBoundary != nil {
		if err := r.container.DesktopPetPluginBoundary.HandleExtensionEnabled(ctx, extID, inst.InstalledVersion.String(), operationID); err != nil {
			log.Printf("[enable-tx] petx boundary error: %v", err)
		}
	}

	if r.container.UIContributionRepo != nil {
		uiDefs, uiErr := r.container.UIContributionRepo.ListByExtension(ctx, extensionID)
		if uiErr != nil {
			rbErr := tx.rollback(ctx)
			r.logEnableStep(operationID, extensionID, "register_ui", "failed", uiErr)
			return errors.Join(fmt.Errorf("kernel: list ui contributions: %w", uiErr), rbErr)
		}
		for _, uiDef := range uiDefs {
			if _, err := r.container.UIHost.GetContribution(uiDef.ContributionID); err != nil {
				if err := r.container.UIHost.RegisterContribution(uiDef); err != nil {
					rbErr := tx.rollback(ctx)
					r.logEnableStep(operationID, extensionID, "register_ui", "failed", err)
					return errors.Join(fmt.Errorf("kernel: register ui contribution %s: %w", uiDef.ContributionID, err), rbErr)
				}
				tx.uiRegistered = true
			}
			if strings.TrimSpace(uiDef.Entry.RuntimeID) == "" && (uiDef.Kind == ui_contribution.UIContributionWebPage || uiDef.Kind == ui_contribution.UIContributionSchemaPage) {
				entryKind := extension_page_host.PageKindWeb
				if uiDef.Kind == ui_contribution.UIContributionSchemaPage {
					entryKind = extension_page_host.PageKindSchema
				}
				perms := make([]string, 0, len(uiDef.Permissions))
				for _, p := range uiDef.Permissions {
					perms = append(perms, p.Name)
				}
				pageDef := extension_page_host.NewExtensionPageDefinition(extension_page_host.PageRegistrationInput{
					PageID:          extension_page_host.PageID(uiDef.ContributionID),
					ExtensionID:     extension_page_host.ExtensionID(uiDef.ExtensionID),
					ModuleID:        string(uiDef.ModuleID),
					ContributionID:  extension_page_host.ContributionID(uiDef.ContributionID),
					Generation:      candidateGeneration,
					ContractVersion: uiDef.ContractVersion,
					EntryKind:       entryKind,
					EntryPath:       uiDef.Entry.Path,
					SchemaPath:      uiDef.Entry.SchemaPath,
					Title: extension_page_host.LocalizedText{
						Default:      uiDef.Display.Title.Default,
						Translations: uiDef.Display.Title.I18n,
					},
					Description: extension_page_host.LocalizedText{
						Default:      uiDef.Display.Description.Default,
						Translations: uiDef.Display.Description.I18n,
					},
					Icon:        uiDef.Display.Icon,
					Permissions: perms,
				})
				if err := r.container.PageHost.RegisterPage(ctx, pageDef); err != nil && !errors.Is(err, extension_page_host.ErrPageExists) {
					rbErr := tx.rollback(ctx)
					r.logEnableStep(operationID, extensionID, "register_page", "failed", err)
					return errors.Join(fmt.Errorf("kernel: register page %s: %w", uiDef.ContributionID, err), rbErr)
				}
			}
		}
	}
	r.logEnableStep(operationID, extensionID, "register_ui", "succeeded", nil)
	r.persistLifecycleStep(ctx, operationID, "register_ui", LifecycleStepSucceeded, nil)

	r.container.ensureGameHostServicePermissionGrants(ctx, extID, gameHostOwnedModules, modules)

	if err := r.reconcileGameHostExtension(ctx, extensionID); err != nil {
		rbErr := tx.rollback(ctx)
		var rollbackReconcileErr error
		if recErr := r.reconcileGameHostExtension(ctx, extensionID); recErr != nil {
			rollbackReconcileErr = fmt.Errorf("kernel: reconcile game host during rollback: %w", recErr)
		}
		r.logEnableStep(operationID, extensionID, "reconcile_game_host", "failed", err)
		r.persistLifecycleStep(ctx, operationID, "reconcile_game_host", LifecycleStepFailed, err)
		r.updateLifecycleOperationStatus(ctx, operationID, LifecycleOperationCompensating, "reconcile_game_host", err)
		return errors.Join(fmt.Errorf("kernel: reconcile game host after enable: %w", err), rbErr, rollbackReconcileErr)
	}
	r.logEnableStep(operationID, extensionID, "reconcile_game_host", "succeeded", nil)
	r.persistLifecycleStep(ctx, operationID, "reconcile_game_host", LifecycleStepSucceeded, nil)
	r.updateLifecycleOperationStatus(ctx, operationID, LifecycleOperationCompleted, "reconcile_game_host", nil)

	if r.container != nil && r.container.UIHostNotifier != nil {
		r.container.UIHostNotifier.BroadcastExtensionChange("extension_enabled", extensionID, nil)
		r.container.UIHostNotifier.BroadcastExtensionChange("extension_generation_changed", extensionID, map[string]interface{}{"generation": candidateGeneration})
		r.container.UIHostNotifier.BroadcastExtensionChange("extension_contributions_changed", extensionID, nil)
	}
	runtimegate.Set(extensionID, true)

	return nil
}

func (tx *enableTransaction) rollback(ctx context.Context) error {
	var rollbackErrs []error

	if tx.sagaRepo != nil {
		if err := tx.sagaRepo.UpdateOperationStatus(ctx, tx.operationID, LifecycleOperationCompensating, "rollback", ""); err != nil {
			rollbackErrs = append(rollbackErrs, fmt.Errorf("update compensating status: %w", err))
		}
	}

	if tx.uiRegistered {
		if tx.runtime.container.UIHost != nil {
			tx.runtime.container.UIHost.DisableExtension(ui_contribution.ExtensionID(tx.extID))
		}
		if tx.runtime.container.PageHost != nil {
			tx.runtime.container.PageHost.HandleExtensionDisabled(ctx, extension_page_host.ExtensionID(tx.extID))
		}
		tx.saveCompensation(ctx, "register_ui", "unregister_ui")
	}

	if tx.contributionsActivated && tx.runtime.container.ContributionInstaller != nil {
		if err := tx.runtime.container.ContributionInstaller.DeactivateContributions(ctx, tx.extID); err != nil {
			rollbackErrs = append(rollbackErrs, fmt.Errorf("deactivate contributions: %w", err))
			tx.saveCompensationWithError(ctx, "activate_contributions", "deactivate_contributions", err)
		} else {
			tx.saveCompensation(ctx, "activate_contributions", "deactivate_contributions")
		}
	}
	if tx.servicesActivated {
		if err := tx.runtime.setInstalledPluginServices(tx.extID, false); err != nil {
			rollbackErrs = append(rollbackErrs, fmt.Errorf("deactivate plugin services: %w", err))
			tx.saveCompensationWithError(ctx, "activate_services", "deactivate_services", err)
		} else {
			tx.saveCompensation(ctx, "activate_services", "deactivate_services")
		}
	}

	if tx.providerInstancesActivated && tx.runtime.container.ProviderInstanceReconciler != nil {
		if err := tx.runtime.container.ProviderInstanceReconciler.DeactivateExtension(string(tx.extID)); err != nil {
			rollbackErrs = append(rollbackErrs, fmt.Errorf("deactivate provider instances: %w", err))
			tx.saveCompensationWithError(ctx, "activate_provider_instances", "deactivate_provider_instances", err)
		} else {
			tx.saveCompensation(ctx, "activate_provider_instances", "deactivate_provider_instances")
		}
	}

	for i := tx.modulesCommitted - 1; i >= 0; i-- {
		snap := tx.moduleSnapshots[i]
		if err := tx.runtime.container.EnablementStore.SetEnablement(ctx, snap.subject, snap.prevEnablement); err != nil {
			rollbackErrs = append(rollbackErrs, fmt.Errorf("restore module %s enablement: %w", snap.subject.ID, err))
		}
		if err := tx.runtime.container.EnablementStore.SetDesiredRuntime(ctx, snap.subject, snap.prevDesired); err != nil {
			rollbackErrs = append(rollbackErrs, fmt.Errorf("restore module %s desired runtime: %w", snap.subject.ID, err))
		}
	}

	if tx.extEnablementCommitted {
		extSubject := enablement.StateSubject{Kind: enablement.SubjectExtension, ID: tx.extensionID}
		if err := tx.runtime.container.EnablementStore.SetEnablement(ctx, extSubject, tx.prevExtEnablement); err != nil {
			rollbackErrs = append(rollbackErrs, fmt.Errorf("restore extension enablement: %w", err))
		}
		if err := tx.runtime.container.EnablementStore.SetDesiredRuntime(ctx, extSubject, tx.prevExtDesired); err != nil {
			rollbackErrs = append(rollbackErrs, fmt.Errorf("restore extension desired runtime: %w", err))
		}
	}

	if tx.instCommitted {
		tx.prevInst.UpdatedAt = time.Now().UTC()
		if err := tx.runtime.container.InstallationRepository.PutInstallation(ctx, tx.prevInst); err != nil {
			rollbackErrs = append(rollbackErrs, fmt.Errorf("restore installation: %w", err))
		}
	}

	if tx.runtime.container.RuntimeSupervisor != nil {
		for _, sid := range tx.startedInstanceIDs {
			if err := tx.runtime.container.RuntimeSupervisor.Stop(ctx, sid, runtime_supervisor.StopReasonRollback); err != nil {
				rollbackErrs = append(rollbackErrs, fmt.Errorf("stop runtime instance %s: %w", sid, err))
			}
		}
	}
	if tx.scopeSeeded && tx.runtime.container.ScopeManager != nil {
		if err := tx.runtime.removeExtensionScopeBindings(ctx, tx.extensionID); err != nil {
			rollbackErrs = append(rollbackErrs, fmt.Errorf("remove scope bindings: %w", err))
		}
	}

	if len(rollbackErrs) > 0 {
		tx.runtime.markRequiresRecovery(ctx, tx.extID, tx.prevInst)
		tx.runtime.recordLifecycleOperation(ctx, tx.extID, tx.operationID, "enable_rollback_failed", rollbackErrs)
		tx.runtime.logEnableStep(tx.operationID, tx.extensionID, "rollback", "failed", fmt.Errorf("%d errors: %v", len(rollbackErrs), rollbackErrs))
		if tx.sagaRepo != nil {
			if err := tx.sagaRepo.UpdateOperationStatus(ctx, tx.operationID, LifecycleOperationRequiresRecovery, "rollback", fmt.Sprintf("%d errors", len(rollbackErrs))); err != nil {
				rollbackErrs = append(rollbackErrs, fmt.Errorf("update requires-recovery status: %w", err))
			}
		}
		return errors.Join(rollbackErrs...)
	} else {
		tx.runtime.logEnableStep(tx.operationID, tx.extensionID, "rollback", "succeeded", nil)
		if tx.sagaRepo != nil {
			if err := tx.sagaRepo.UpdateOperationStatus(ctx, tx.operationID, LifecycleOperationFailed, "rollback", ""); err != nil {
				return fmt.Errorf("update failed status after rollback: %w", err)
			}
		}
	}
	return nil
}

func (r *Runtime) recordLifecycleOperation(ctx context.Context, extID domain.ExtensionID, operationID, opType string, errs []error) {
	if r.container == nil || r.container.OperationRepository == nil {
		return
	}
	now := time.Now().UTC()
	errMsg := ""
	if len(errs) > 0 {
		parts := make([]string, 0, len(errs))
		for _, e := range errs {
			parts = append(parts, e.Error())
		}
		errMsg = fmt.Sprintf("%v", parts)
	}
	if err := r.container.OperationRepository.PutOperation(ctx, sqlite.Operation{
		OperationID:   operationID,
		OperationType: opType,
		ExtensionID:   extID,
		Status:        "failed",
		ErrorMessage:  errMsg,
		StartedAt:     now,
		FinishedAt:    &now,
	}); err != nil {
		log.Printf("[original-error] %v", err)
	}
}

func (r *Runtime) markRequiresRecovery(ctx context.Context, extID domain.ExtensionID, inst domain.ExtensionInstallation) {
	inst.EnablementState = domain.EnablementRequiresRecovery
	inst.UpdatedAt = time.Now().UTC()
	if err := r.container.InstallationRepository.PutInstallation(ctx, inst); err != nil {
		log.Printf("[enable-tx] failed to mark requires_recovery for %s: %v", extID, err)
	}
}

func (r *Runtime) logEnableStep(operationID, extensionID, step, status string, err error) {
	errStr := ""
	if err != nil {
		errStr = err.Error()
	}
	log.Printf("[enable-tx] operationID=%s extensionID=%s step=%s status=%s error=%s",
		operationID, extensionID, step, status, errStr)
}

func (r *Runtime) persistLifecycleStep(ctx context.Context, operationID, stepName string, status LifecycleStepStatus, err error) {
	if r == nil || r.sagaRepo == nil {
		return
	}
	stepID := fmt.Sprintf("%s-%s", operationID, stepName)
	step := &LifecycleStep{
		StepID:      stepID,
		OperationID: operationID,
		StepName:    stepName,
		Status:      status,
	}
	now := time.Now().UTC()
	if status == LifecycleStepRunning {
		step.StartedAt = &now
	} else if status == LifecycleStepSucceeded || status == LifecycleStepFailed || status == LifecycleStepSkipped {
		step.StartedAt = &now
		step.FinishedAt = &now
	}
	if err != nil {
		step.ErrorCode = err.Error()
	}
	if saveErr := r.sagaRepo.SaveStep(ctx, step); saveErr != nil {
		log.Printf("[enable-tx] failed to persist step %s: %v", stepID, saveErr)
	}
}

func (r *Runtime) updateLifecycleOperationStatus(ctx context.Context, operationID string, status LifecycleOperationStatus, currentStep string, err error) {
	if r == nil || r.sagaRepo == nil {
		return
	}
	errorCode := ""
	if err != nil {
		errorCode = err.Error()
	}
	if updateErr := r.sagaRepo.UpdateOperationStatus(ctx, operationID, status, currentStep, errorCode); updateErr != nil {
		log.Printf("[enable-tx] failed to update operation status %s: %v", operationID, updateErr)
	}
}

func (tx *enableTransaction) saveCompensation(ctx context.Context, stepName, compensationName string) {
	if tx.sagaRepo == nil {
		return
	}
	compID := fmt.Sprintf("%s-comp-%s", tx.operationID, stepName)
	comp := &LifecycleCompensation{
		CompensationID:   compID,
		OperationID:      tx.operationID,
		StepName:         stepName,
		CompensationName: compensationName,
		Status:           LifecycleCompensationSucceeded,
	}
	now := time.Now().UTC()
	comp.StartedAt = &now
	comp.FinishedAt = &now
	if err := tx.sagaRepo.SaveCompensation(ctx, comp); err != nil {
		log.Printf("[enable-tx] failed to persist compensation %s: %v", compID, err)
	}
}

func (tx *enableTransaction) saveCompensationWithError(ctx context.Context, stepName, compensationName string, err error) {
	if tx.sagaRepo == nil {
		return
	}
	compID := fmt.Sprintf("%s-comp-%s", tx.operationID, stepName)
	comp := &LifecycleCompensation{
		CompensationID:   compID,
		OperationID:      tx.operationID,
		StepName:         stepName,
		CompensationName: compensationName,
		Status:           LifecycleCompensationFailed,
	}
	now := time.Now().UTC()
	comp.StartedAt = &now
	comp.FinishedAt = &now
	if err != nil {
		comp.ErrorCode = err.Error()
	}
	if saveErr := tx.sagaRepo.SaveCompensation(ctx, comp); saveErr != nil {
		log.Printf("[enable-tx] failed to persist compensation %s: %v", compID, saveErr)
	}
}

func (r *Runtime) RecoverLifecycleOperations(ctx context.Context) error {
	if r == nil || r.sagaRepo == nil {
		return nil
	}
	pendingOps, err := r.sagaRepo.ListPendingOperations(ctx)
	if err != nil {
		return fmt.Errorf("kernel: list pending lifecycle operations: %w", err)
	}
	for _, op := range pendingOps {
		steps, stepErr := r.sagaRepo.ListStepsByOperation(ctx, op.OperationID)
		if stepErr != nil {
			log.Printf("[lifecycle-recovery] failed to list steps for operation %s: %v", op.OperationID, stepErr)
			continue
		}
		lastCompletedStep := ""
		for _, step := range steps {
			if step.Status == LifecycleStepSucceeded {
				lastCompletedStep = step.StepName
			}
		}
		log.Printf("[lifecycle-recovery] operation %s (type=%s, status=%s, lastStep=%s) - attempting recovery",
			op.OperationID, op.OperationType, op.Status, lastCompletedStep)

		switch op.Status {
		case LifecycleOperationRunning:
			if op.OperationType == "enable" {
				if lastCompletedStep == "register_ui" {
					if err := r.sagaRepo.UpdateOperationStatus(ctx, op.OperationID, LifecycleOperationCompleted, "register_ui", ""); err != nil {
						log.Printf("[original-error] %v", err)
					}
					continue
				}
				extInst, instErr := r.container.InstallationRepository.GetInstallation(ctx, domain.ExtensionID(op.ExtensionID))
				if instErr != nil {
					if err := r.sagaRepo.UpdateOperationStatus(ctx, op.OperationID, LifecycleOperationRequiresRecovery, lastCompletedStep, instErr.Error()); err != nil {
						log.Printf("[original-error] %v", err)
					}
					continue
				}
				if extInst.EnablementState == domain.EnablementEnabled {
					if err := r.sagaRepo.UpdateOperationStatus(ctx, op.OperationID, LifecycleOperationCompleted, lastCompletedStep, ""); err != nil {
						log.Printf("[original-error] %v", err)
					}
				} else {
					if err := r.sagaRepo.UpdateOperationStatus(ctx, op.OperationID, LifecycleOperationRequiresRecovery, lastCompletedStep, "extension not enabled after recovery"); err != nil {
						log.Printf("[original-error] %v", err)
					}
				}
			}
		case LifecycleOperationCompensating, LifecycleOperationRequiresRecovery:
			r.markRequiresRecovery(ctx, domain.ExtensionID(op.ExtensionID), domain.ExtensionInstallation{
				ExtensionID:     domain.ExtensionID(op.ExtensionID),
				EnablementState: domain.EnablementRequiresRecovery,
			})
			if err := r.sagaRepo.UpdateOperationStatus(ctx, op.OperationID, LifecycleOperationRequiresRecovery, lastCompletedStep, ""); err != nil {
				log.Printf("[original-error] %v", err)
			}
		}
	}
	return nil
}

func (r *Runtime) Disable(ctx context.Context, extensionID string) error {
	if r.container == nil {
		return errors.New("kernel: container not attached")
	}
	extID := domain.ExtensionID(extensionID)

	inst, err := r.container.InstallationRepository.GetInstallation(ctx, extID)
	if err != nil {
		return fmt.Errorf("kernel: get installation: %w", err)
	}
	if inst.Metadata == nil {
		inst.Metadata = map[string]any{}
	}
	inst.Metadata["user.enabled"] = false
	inst.Metadata["user.disabled"] = true

	modules, err := r.container.ModuleRepository.ListModules(ctx, extID)
	if err != nil {
		return fmt.Errorf("kernel: list modules: %w", err)
	}
	gameHostOwnedModules, err := r.gameHostOwnedRuntimeModules(ctx, extID)
	if err != nil {
		return fmt.Errorf("kernel: resolve game runtime ownership: %w", err)
	}
	if err := r.validateInstalledPluginServiceChange(extID, false); err != nil {
		return fmt.Errorf("kernel: validate plugin service deactivation: %w", err)
	}

	extSubject := enablement.StateSubject{Kind: enablement.SubjectExtension, ID: extensionID}
	var disableErrs []error
	if err := r.container.EnablementStore.SetEnablement(ctx, extSubject, enablement.EnablementDisabled); err != nil {
		disableErrs = append(disableErrs, fmt.Errorf("set extension enablement: %w", err))
	}
	if err := r.container.EnablementStore.SetDesiredRuntime(ctx, extSubject, enablement.DesiredRuntimeStopped); err != nil {
		disableErrs = append(disableErrs, fmt.Errorf("set extension desired runtime: %w", err))
	}

	if r.container.ProviderInstanceReconciler != nil && r.container.ProviderLifecycle != nil {
		r.container.ProviderLifecycle.DrainExtension(extensionID)
	}

	for _, mod := range modules {
		modSubject := enablement.StateSubject{
			Kind:     enablement.SubjectModule,
			ID:       string(mod.ID),
			ParentID: extensionID,
		}
		if err := r.container.EnablementStore.SetEnablement(ctx, modSubject, enablement.EnablementDisabled); err != nil {
			disableErrs = append(disableErrs, fmt.Errorf("set module %s enablement: %w", mod.ID, err))
		}
		if err := r.container.EnablementStore.SetDesiredRuntime(ctx, modSubject, enablement.DesiredRuntimeStopped); err != nil {
			disableErrs = append(disableErrs, fmt.Errorf("set module %s desired runtime: %w", mod.ID, err))
		}
	}

	var stopErrs []error
	if r.container.RuntimeSupervisor != nil {
		for _, mod := range modules {
			if isGameHostOwnedRuntimeModule(gameHostOwnedModules, mod.ID) {
				continue
			}
			if mod.Runtime != nil && mod.Runtime.Type != "" && mod.Runtime.Type != domain.RuntimeTypeBuiltin {
				defID := runtime_supervisor.BuildRuntimeDefinitionID(extensionID, string(mod.ID), mod.Runtime.Type)
				snap := r.container.RuntimeSupervisor.Snapshot(ctx, defID)
				for _, instance := range snap.Instances {
					if stopErr := r.container.RuntimeSupervisor.Stop(ctx, instance.InstanceID, runtime_supervisor.StopReasonDisable); stopErr != nil {
						r.recordRuntimeStopFailure(ctx, extID, "disable", instance.InstanceID, stopErr)
						stopErrs = append(stopErrs, stopErr)
					}
				}
			}
		}
	}

	r.container.UIHost.DisableExtension(ui_contribution.ExtensionID(extensionID))
	r.container.PageHost.HandleExtensionDisabled(ctx, extension_page_host.ExtensionID(extensionID))

	if r.container.ContributionInstaller != nil {
		if err := r.container.ContributionInstaller.DeactivateContributions(ctx, extID); err != nil {
			inst.EnablementState = domain.EnablementPartiallyDisabled
			inst.UpdatedAt = time.Now().UTC()
			if putErr := r.container.InstallationRepository.PutInstallation(ctx, inst); putErr != nil {
				log.Printf("[disable-tx] failed to persist partially_disabled state for %s: %v", extensionID, putErr)
			}
			return fmt.Errorf("kernel: deactivate contributions: %w", err)
		}
	}
	if err := r.setInstalledPluginServices(extID, false); err != nil {
		disableErrs = append(disableErrs, fmt.Errorf("deactivate plugin services: %w", err))
	}

	if r.container.DesktopPetPluginBoundary != nil {
		disableOpID := fmt.Sprintf("disable-%s-%d", extensionID, time.Now().UnixNano())
		if err := r.container.DesktopPetPluginBoundary.HandleExtensionDisabled(ctx, extID, inst.InstalledVersion.String(), disableOpID, ""); err != nil {
			log.Printf("[disable-tx] petx boundary error: %v", err)
		}
	}

	if r.container.GameHost != nil && r.container.GameHost.SecretSubscriptions != nil {
		r.container.GameHost.SecretSubscriptions.OnExtensionDisabled(extensionID)
	}

	if r.container.ProviderInstanceReconciler != nil {
		if err := r.container.ProviderInstanceReconciler.DeactivateExtension(extensionID); err != nil {
			log.Printf("[disable-tx] failed to deactivate provider instances for %s: %v", extensionID, err)
		}
	}

	finalState := domain.EnablementDisabled
	if len(stopErrs) > 0 || len(disableErrs) > 0 {
		finalState = domain.EnablementPartiallyDisabled
	}
	inst.EnablementState = finalState
	inst.UpdatedAt = time.Now().UTC()
	inst.Generation++
	newGeneration := inst.Generation
	if err := r.container.InstallationRepository.PutInstallation(ctx, inst); err != nil {
		return fmt.Errorf("kernel: update installation: %w", err)
	}

	if err := r.reconcileGameHostExtension(ctx, extensionID); err != nil {
		inst.EnablementState = domain.EnablementPartiallyDisabled
		inst.UpdatedAt = time.Now().UTC()
		if putErr := r.container.InstallationRepository.PutInstallation(ctx, inst); putErr != nil {
			return errors.Join(fmt.Errorf("kernel: reconcile game host after disable: %w", err), fmt.Errorf("persist partially disabled state: %w", putErr))
		}
		return fmt.Errorf("kernel: reconcile game host after disable: %w", err)
	}

	if r.container.UIHostNotifier != nil {
		r.container.UIHostNotifier.BroadcastExtensionChange("extension_disabled", extensionID, nil)
		r.container.UIHostNotifier.BroadcastExtensionChange("extension_generation_changed", extensionID, map[string]interface{}{"generation": newGeneration})
		r.container.UIHostNotifier.BroadcastExtensionChange("extension_contributions_changed", extensionID, nil)
	}
	runtimegate.Set(extensionID, false)

	return nil
}

func (r *Runtime) Uninstall(ctx context.Context, extensionID string) error {
	if r.container == nil {
		return errors.New("kernel: container not attached")
	}
	extID := domain.ExtensionID(extensionID)

	inst, err := r.container.InstallationRepository.GetInstallation(ctx, extID)
	version := ""
	dataPolicy := extensionDataPolicy{Uninstall: "retain"}
	if err == nil {
		version = inst.InstalledVersion.String()
		if r.container.DefinitionRepository != nil {
			if definition, definitionErr := r.container.DefinitionRepository.GetExtension(ctx, extID, inst.InstalledVersion); definitionErr == nil {
				dataPolicy = extensionDataPolicyFromDefinition(definition)
			}
		}
	}

	gameHostOwnedModules, ownershipErr := r.gameHostOwnedRuntimeModules(ctx, extID)
	if ownershipErr != nil {
		return fmt.Errorf("kernel: resolve game runtime ownership: %w", ownershipErr)
	}
	if err == nil {
		if err := r.validateInstalledPluginServiceRemoval(extID); err != nil {
			return fmt.Errorf("kernel: validate plugin service removal: %w", err)
		}
	}
	if r.container.GameHost != nil {
		if err := r.container.GameHost.QuiesceExtension(ctx, extensionID); err != nil {
			return fmt.Errorf("kernel: quiesce game runtime before uninstall: %w", err)
		}
	}

	if r.container.RuntimeSupervisor != nil {
		uninstallModules, modErr := r.container.ModuleRepository.ListModules(ctx, extID)
		if modErr == nil {
			var stopErrs []error
			for _, mod := range uninstallModules {
				if isGameHostOwnedRuntimeModule(gameHostOwnedModules, mod.ID) {
					continue
				}
				if mod.Runtime != nil && mod.Runtime.Type != "" && mod.Runtime.Type != domain.RuntimeTypeBuiltin {
					defID := runtime_supervisor.BuildRuntimeDefinitionID(extensionID, string(mod.ID), mod.Runtime.Type)
					snap := r.container.RuntimeSupervisor.Snapshot(ctx, defID)
					for _, instance := range snap.Instances {
						if stopErr := r.container.RuntimeSupervisor.Stop(ctx, instance.InstanceID, runtime_supervisor.StopReasonUninstall); stopErr != nil {
							r.recordRuntimeStopFailure(ctx, extID, "uninstall", instance.InstanceID, stopErr)
							stopErrs = append(stopErrs, fmt.Errorf("stop runtime instance %s: %w", instance.InstanceID, stopErr))
						}
					}
				}
			}
			if len(stopErrs) > 0 {
				if inst.InstallationID != "" {
					inst.InstallationState = domain.InstallationStateUninstallFailed
					inst.EnablementState = domain.EnablementRequiresRecovery
					inst.UpdatedAt = time.Now().UTC()
					if putErr := r.container.InstallationRepository.PutInstallation(ctx, inst); putErr != nil {
						log.Printf("[uninstall-tx] failed to persist uninstall_failed state for %s: %v", extensionID, putErr)
					}
				}
				return fmt.Errorf("kernel: uninstall %s blocked: runtime stop failed with %d error(s): %v", extensionID, len(stopErrs), stopErrs)
			}
		}
	}

	if r.container.ContributionInstaller != nil {
		if err := r.container.ContributionInstaller.UninstallContributions(ctx, extID); err != nil {
			if inst.InstallationID != "" {
				inst.InstallationState = domain.InstallationStateUninstallFailed
				inst.EnablementState = domain.EnablementRequiresRecovery
				inst.UpdatedAt = time.Now().UTC()
				if putErr := r.container.InstallationRepository.PutInstallation(ctx, inst); putErr != nil {
					log.Printf("[uninstall-tx] failed to persist uninstall_failed state for %s: %v", extensionID, putErr)
				}
			}
			return fmt.Errorf("kernel: uninstall contributions: %w", err)
		}
	}
	if err := r.removeInstalledPluginServices(extID); err != nil {
		if inst.InstallationID != "" {
			inst.InstallationState = domain.InstallationStateUninstallFailed
			inst.EnablementState = domain.EnablementRequiresRecovery
			inst.UpdatedAt = time.Now().UTC()
			if putErr := r.container.InstallationRepository.PutInstallation(ctx, inst); putErr != nil {
				log.Printf("[uninstall-tx] failed to persist uninstall_failed state for %s: %v", extensionID, putErr)
			}
		}
		return fmt.Errorf("kernel: uninstall plugin services: %w", err)
	}
	if err := r.removeInstalledAdapterProviders(extID); err != nil {
		return fmt.Errorf("kernel: uninstall adapter providers: %w", err)
	}

	if r.container.ExtensionProviderReconciler != nil {
		if err := r.container.ExtensionProviderReconciler.RemoveExtension(extensionID); err != nil {
			if inst.InstallationID != "" {
				inst.InstallationState = domain.InstallationStateUninstallFailed
				inst.EnablementState = domain.EnablementRequiresRecovery
				inst.UpdatedAt = time.Now().UTC()
				if putErr := r.container.InstallationRepository.PutInstallation(ctx, inst); putErr != nil {
					log.Printf("[uninstall-tx] failed to persist uninstall_failed state for %s: %v", extensionID, putErr)
				}
			}
			return fmt.Errorf("kernel: uninstall providers: %w", err)
		}
	}

	var cleanupErrs []error
	if r.container.DesktopPetPluginBoundary != nil {
		if err := r.container.DesktopPetPluginBoundary.HandleExtensionUninstalled(ctx, extID, version, "", ""); err != nil {
			cleanupErrs = append(cleanupErrs, fmt.Errorf("uninstall petx boundary: %w", err))
		}
	}

	if r.container.GameHost != nil && r.container.GameHost.SecretSubscriptions != nil {
		r.container.GameHost.SecretSubscriptions.OnExtensionUninstalled(extensionID)
	}

	if r.container.HookService != nil && r.container.HookService.Lifecycle != nil {
		if err := r.container.HookService.Lifecycle.UninstallByExtension(ctx, extensionID); err != nil {
			cleanupErrs = append(cleanupErrs, fmt.Errorf("uninstall hooks: %w", err))
		}
	}
	if r.container.EventService != nil {
		if err := r.container.EventService.RemoveSubscriptionsByExtension(ctx, extensionID); err != nil {
			cleanupErrs = append(cleanupErrs, fmt.Errorf("remove event subscriptions: %w", err))
		}
	}
	if r.container.ScheduleService != nil {
		if err := r.container.ScheduleService.DeleteAllByExtension(ctx, extensionID); err != nil {
			cleanupErrs = append(cleanupErrs, fmt.Errorf("delete schedules: %w", err))
		}
	}
	if r.container.ScopeManager != nil {
		if err := r.removeExtensionScopeBindings(ctx, extensionID); err != nil {
			cleanupErrs = append(cleanupErrs, fmt.Errorf("remove scope bindings: %w", err))
		}
	}
	if r.container.TaskRuntimeService != nil {
		if err := r.container.TaskRuntimeService.DeleteByExtension(ctx, extensionID); err != nil {
			cleanupErrs = append(cleanupErrs, fmt.Errorf("delete tasks: %w", err))
		}
	}

	if err := r.container.ContributionRepository.DeleteContributions(ctx, extID); err != nil {
		cleanupErrs = append(cleanupErrs, fmt.Errorf("delete contribution records: %w", err))
	}
	for _, uiDef := range r.container.UIHost.ListAll() {
		if string(uiDef.ExtensionID) == extensionID {
			if err := r.container.UIHost.UnregisterContribution(uiDef.ContributionID); err != nil {
				cleanupErrs = append(cleanupErrs, fmt.Errorf("unregister ui contribution %s: %w", uiDef.ContributionID, err))
			}
		}
	}
	if _, err := r.container.PageHost.HandleExtensionUninstalled(ctx, extension_page_host.ExtensionID(extensionID)); err != nil {
		cleanupErrs = append(cleanupErrs, fmt.Errorf("handle extension uninstalled pages: %w", err))
	}
	if r.container.UIContributionRepo != nil {
		if err := r.container.UIContributionRepo.DeleteByExtension(ctx, extensionID); err != nil {
			cleanupErrs = append(cleanupErrs, fmt.Errorf("delete ui contribution records: %w", err))
		}
	}
	if err := r.finalizeGameHostExtensionUninstall(ctx, extensionID); err != nil {
		cleanupErrs = append(cleanupErrs, fmt.Errorf("cleanup gamehost authority: %w", err))
	}

	if len(cleanupErrs) > 0 {
		if inst.InstallationID != "" {
			inst.InstallationState = domain.InstallationStateUninstallFailed
			inst.EnablementState = domain.EnablementRequiresRecovery
			inst.UpdatedAt = time.Now().UTC()
			if putErr := r.container.InstallationRepository.PutInstallation(ctx, inst); putErr != nil {
				log.Printf("[uninstall-tx] failed to persist uninstall_failed state for %s: %v", extensionID, putErr)
			}
		}
		return fmt.Errorf("kernel: uninstall %s failed with %d errors: %v", extensionID, len(cleanupErrs), cleanupErrs)
	}

	if dataPolicy.Uninstall == "export" {
		if r.container.ExtensionStateStore == nil {
			return errors.New("kernel: extension state store unavailable for export uninstall policy")
		}
		if _, err := r.writeExtensionStateSnapshot(ctx, extensionID, "uninstall-"+extensionID, "exports"); err != nil {
			return fmt.Errorf("kernel: export extension data before uninstall: %w", err)
		}
	}
	if dataPolicy.Uninstall == "delete" || dataPolicy.Uninstall == "export" {
		if r.container.ExtensionStateStore == nil {
			return errors.New("kernel: extension state store unavailable for uninstall data policy")
		}
		if err := r.container.ExtensionStateStore.DeleteByExtension(ctx, extensionID); err != nil {
			return fmt.Errorf("kernel: delete extension data: %w", err)
		}
		if err := r.deleteExtensionPluginData(extensionID); err != nil {
			return err
		}
	}
	if err := r.container.ModuleRepository.DeleteModules(ctx, extID); err != nil {
		return fmt.Errorf("kernel: delete modules: %w", err)
	}
	if err := r.container.InstallationRepository.DeleteInstallation(ctx, extID); err != nil {
		return fmt.Errorf("kernel: delete installation: %w", err)
	}
	if version != "" {
		if parsed, pErr := domain.ParseVersion(version); pErr == nil {
			if err := r.container.DefinitionRepository.DeleteExtension(ctx, extID, parsed); err != nil {
				log.Printf("[original-error] %v", err)
			}
		}
	}

	safeID := safeDirectoryName(extensionID)
	if version != "" {
		installDir := filepath.Join(r.root, "installed", safeID, version)
		if err := os.RemoveAll(installDir); err != nil {
			return fmt.Errorf("kernel: remove install directory %s: %w", installDir, err)
		}
	} else {
		installDir := filepath.Join(r.root, "installed", safeID)
		if err := os.RemoveAll(installDir); err != nil {
			return fmt.Errorf("kernel: remove install directory %s: %w", installDir, err)
		}
	}

	extSubject := enablement.StateSubject{Kind: enablement.SubjectExtension, ID: extensionID}
	if err := r.container.EnablementStore.SetEnablement(ctx, extSubject, enablement.EnablementDisabled); err != nil {
		log.Printf("[uninstall-tx] failed to set extension enablement disabled for %s: %v", extensionID, err)
	}
	if err := r.container.EnablementStore.SetDesiredRuntime(ctx, extSubject, enablement.DesiredRuntimeStopped); err != nil {
		log.Printf("[uninstall-tx] failed to set desired runtime stopped for %s: %v", extensionID, err)
	}

	r.mu.Lock()
	delete(r.installed, extensionID)
	r.mu.Unlock()

	if err := r.reconcileGameHostExtension(ctx, extensionID); err != nil {
		return fmt.Errorf("kernel: reconcile game host after uninstall: %w", err)
	}

	if r.container.UIHostNotifier != nil {
		r.container.UIHostNotifier.BroadcastExtensionChange("extension_uninstalled", extensionID, nil)
		r.container.UIHostNotifier.BroadcastExtensionChange("extension_contributions_changed", extensionID, nil)
	}
	runtimegate.Set(extensionID, false)

	return nil
}

func (r *Runtime) ResumeUninstall(ctx context.Context, extensionID string) error {
	if r.container == nil {
		return errors.New("kernel: container not attached")
	}
	extID := domain.ExtensionID(extensionID)

	inst, err := r.container.InstallationRepository.GetInstallation(ctx, extID)
	if err != nil {
		return fmt.Errorf("kernel: get installation for resume uninstall: %w", err)
	}
	if inst.InstallationState != domain.InstallationStateUninstallFailed {
		return fmt.Errorf("kernel: cannot resume uninstall: installation state is %s, expected %s", inst.InstallationState, domain.InstallationStateUninstallFailed)
	}
	return r.Uninstall(ctx, extensionID)
}

func (r *Runtime) stopInstances(ctx context.Context, instanceIDs []string) error {
	if r.container == nil || r.container.RuntimeSupervisor == nil {
		return nil
	}
	var errs []error
	for _, sid := range instanceIDs {
		if err := r.container.RuntimeSupervisor.Stop(ctx, sid, runtime_supervisor.StopReasonRollback); err != nil {
			errs = append(errs, fmt.Errorf("stop instance %s: %w", sid, err))
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("stop instances failed with %d errors: %v", len(errs), errs)
	}
	return nil
}

func (r *Runtime) seedExtensionScopeBindings(ctx context.Context, extensionID string, modules []domain.ModuleDefinition) error {
	if err := ensureScopeBinding(ctx, r.container.ScopeManager, scope.SubjectExtension, extensionID, scope.NewExtensionScope(extensionID)); err != nil {
		return err
	}
	for _, mod := range modules {
		if err := ensureScopeBinding(ctx, r.container.ScopeManager, scope.SubjectModule, string(mod.ID), scope.NewModuleScope(extensionID, string(mod.ID))); err != nil {
			return err
		}
	}
	return nil
}

func (r *Runtime) removeExtensionScopeBindings(ctx context.Context, extensionID string) error {
	if err := deleteScopeBindings(ctx, r.container.ScopeManager, scope.SubjectExtension, extensionID); err != nil {
		return err
	}
	modules, err := r.container.ModuleRepository.ListModules(ctx, domain.ExtensionID(extensionID))
	if err != nil {
		return err
	}
	for _, mod := range modules {
		if err := deleteScopeBindings(ctx, r.container.ScopeManager, scope.SubjectModule, string(mod.ID)); err != nil {
			return err
		}
	}
	return nil
}

func ensureScopeBinding(ctx context.Context, manager scope.ScopeManager, subjectType scope.ScopeSubjectType, subjectID string, scopeRef scope.ScopeRef) error {
	existing, err := manager.ListBindings(ctx, scope.ScopeBindingFilter{SubjectType: subjectType, SubjectID: subjectID})
	if err != nil {
		return err
	}
	for _, b := range existing {
		if b.IsActive() && b.Scope.Type == scopeRef.Type && b.Scope.ExtensionID == scopeRef.ExtensionID && b.Scope.ModuleID == scopeRef.ModuleID {
			return nil
		}
	}
	_, err = manager.Bind(ctx, scope.ScopeBindRequest{SubjectType: subjectType, SubjectID: subjectID, Scope: scopeRef, Source: scope.SourceSystem})
	return err
}

func ensureCoreToolScopeBindings(ctx context.Context, registry *capability.ToolRegistry, manager scope.ScopeManager) error {
	if registry == nil || manager == nil {
		return nil
	}
	definitions := registry.List(ctx, capability.ToolFilter{IncludeInternal: true})
	for _, definition := range definitions {
		if strings.TrimSpace(definition.ExtensionID) != "" {
			continue
		}
		if definition.Source != capability.ToolSourceBuiltin && definition.Source != capability.ToolSourceInternal {
			continue
		}
		if err := ensureScopeBinding(ctx, manager, scope.SubjectTool, definition.ID, scope.NewGlobalScope()); err != nil {
			return fmt.Errorf("tool %s: %w", definition.ID, err)
		}
	}
	return nil
}

func deleteScopeBindings(ctx context.Context, manager scope.ScopeManager, subjectType scope.ScopeSubjectType, subjectID string) error {
	existing, err := manager.ListBindings(ctx, scope.ScopeBindingFilter{SubjectType: subjectType, SubjectID: subjectID})
	if err != nil {
		return err
	}
	for _, b := range existing {
		if err := manager.Unbind(ctx, b.BindingID); err != nil {
			return err
		}
	}
	return nil
}
