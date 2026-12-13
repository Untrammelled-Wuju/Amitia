package kernel

import (
	"context"
	"fmt"
	"github.com/u-ai/backend/internal/extension/kernel/adapterprovider"
	"github.com/u-ai/backend/internal/extension/kernel/agent_skill"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/contribution"
	"github.com/u-ai/backend/internal/extension/kernel/domain"
	"github.com/u-ai/backend/internal/extension/kernel/package_security"
	"github.com/u-ai/backend/internal/extension/kernel/permission"
	"github.com/u-ai/backend/internal/extension/kernel/persistence/sqlite"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	"github.com/u-ai/backend/internal/extension/kernel/providerrouter"
	"github.com/u-ai/backend/internal/extension/kernel/scope"
	"github.com/u-ai/backend/internal/extension/kernel/secret"
	"github.com/u-ai/backend/internal/extension/kernel/trust"
	"github.com/u-ai/backend/internal/extension/kernel/workflow"
	"log"
	"strings"
	"time"
)

func (s *kernelBuildState) buildWorkflowPackageCapabilityFoundation() error {
	b := s.builder
	ctx := s.ctx
	db := s.db
	instRepo := s.instRepo
	defRepo := s.defRepo
	permBroker := s.permBroker
	scopeManager := s.scopeManager
	trustedSupervisor := s.trustedSupervisor

	contribRegistry := contribution.NewContributionRegistry()

	agentSkillCatalog := agent_skill.NewAgentSkillCatalog()
	b.skillCatalog = agentSkillCatalog

	workflowRegistry := workflow.NewWorkflowRegistry()
	workflowDefRepo := sqlite.NewWorkflowDefinitionRepository(db)
	workflowInstallationRepo := sqlite.NewWorkflowInstallationRepository(db)
	workflowDeviceCatalogRepo := sqlite.NewWorkflowDeviceCatalogRepository(db)
	workflowRegistry.SetDefinitionStore(workflowDefRepo)
	if err := workflowRegistry.LoadFromStore(ctx); err != nil {
		log.Printf("[original-error] %v", err)
	}
	workflowExecutor := workflow.NewWorkflowExecutor(workflowRegistry)
	workflowExecutor.SetRevisionBinder(func(ctx context.Context, ownerSpaceID string, def workflow.WorkflowDefinition) (string, error) {
		ownerSpaceID = strings.TrimSpace(ownerSpaceID)
		if ownerSpaceID == "" {
			// System/internal workflows can legitimately have no user owner. Their
			// immutable definition snapshot/hash is still persisted on the run, but
			// there is no user-scoped revision row to bind.
			return "", nil
		}
		revision, err := workflowDefRepo.EnsurePublishedRevision(ctx, ownerSpaceID, def, "执行时自动绑定")
		if err != nil {
			return "", err
		}
		return revision.RevisionID, nil
	})
	workflowExecutor.SetCheckpointStore(sqlite.NewSQLiteCheckpointStore(db))
	workflowExecRepo := sqlite.NewWorkflowExecutionRepository(db)
	workflowExecutor.SetRunStore(workflowExecRepo)
	workflowTriggerManager := workflow.NewTriggerManager(workflowExecutor)
	workflowTriggerManager.SetStore(workflowDefRepo)
	workflowExecutor.SetStepGuard(&workflow.SecurityGuard{
		PermissionCheck: func(ctx context.Context, extensionID, moduleID string, permissionsRequired []string, background bool) error {
			subject := permission.SubjectForExtension(extensionID)
			if moduleID != "" {
				subject = permission.PermissionSubject{Type: permission.SubjectModule, ID: moduleID, ExtensionID: extensionID, ModuleID: moduleID}
			}
			requirements := make([]permission.PermissionRequirement, 0, len(permissionsRequired))
			for _, permissionID := range permissionsRequired {
				requirements = append(requirements, permission.PermissionRequirement{PermissionID: permissionID, Scope: permission.ScopeForExtension(extensionID)})
			}
			decision := permBroker.Evaluate(ctx, permission.PermissionEvaluationRequest{Subject: subject, Requirements: requirements, IsBackground: background})
			if decision.Decision != permission.DecisionAllow && decision.Decision != permission.DecisionAllowPersistent && decision.Decision != permission.DecisionAllowOnce && decision.Decision != permission.DecisionAllowSession {
				return fmt.Errorf("permission decision %s", decision.Decision)
			}
			return nil
		},
		ScopeCheck: func(ctx context.Context, extensionID, moduleID, scopeName string, executionContext workflow.ExecutionContext) error {
			subjectType := scope.SubjectExtension
			subjectID := extensionID
			if moduleID != "" {
				subjectType = scope.SubjectModule
				subjectID = moduleID
			}
			decision := scopeManager.Evaluate(ctx, scope.ScopeEvaluationRequest{SubjectType: subjectType, SubjectID: subjectID, CharacterID: executionContext.CharacterID, ConversationID: executionContext.ConversationID, ExtensionID: extensionID, ModuleID: moduleID, InvocationID: executionContext.InvocationID, Generation: executionContext.Generation})
			if !decision.Allowed {
				return fmt.Errorf("scope %s denied", scopeName)
			}
			return nil
		},
		GenerationCheck: func(ctx context.Context, extensionID string, generation int64) error {
			installation, err := instRepo.GetInstallation(ctx, domain.ExtensionID(extensionID))
			if err != nil {
				return err
			}
			if installation.Generation != generation {
				return fmt.Errorf("expected generation %d, got %d", installation.Generation, generation)
			}
			return nil
		},
	})

	packageSec := package_security.NewPackageSecurityServiceAtRoot(package_security.DefaultArchivePolicy(), package_security.NewSQLiteAuditWriter(db), b.extRoot)
	packageRepo := NewPackageRepository(db)
	packageArtifactStore := NewPackageArtifactStore(b.extRoot)
	permBroker.SetTrustLevelChecker(newRepositoryPermissionTrustChecker(instRepo, defRepo).
		withBundledProvenance(newBundledInstallationProvenance(packageRepo)))
	packageArtifactStoreAdapter := &kernelArtifactStoreAdapter{store: packageArtifactStore}
	packageRepoAdapter := &kernelArtifactRegistryAdapter{repo: packageRepo}
	packageGenerationStore := NewPackageGenerationStore(b.extRoot)
	packageTrustRepo := NewPackageTrustRepository(db)
	userDataSnapshotStore := NewUserDataSnapshotStore(db)
	resourceSnapshotStore := NewResourceSnapshotStore(db, b.extRoot)
	if err := resourceSnapshotStore.EnsureSchema(ctx); err != nil {
		return fmt.Errorf("kernel: ensure resource snapshot schema: %w", err)
	}
	packageSnapshotRepo := NewPackageSnapshotRepository(db)
	trustService := trust.NewTrustService(trust.TrustServiceConfig{})
	if err := packageTrustRepo.Restore(ctx, trustService); err != nil {
		return fmt.Errorf("kernel: restore package trust: %w", err)
	}
	if err := ensureOfficialPublisherTrust(ctx, trustService); err != nil {
		return fmt.Errorf("kernel: initialize official publisher trust: %w", err)
	}

	adapterRegistry := capability.NewRuntimeAdapterRegistry()
	pluginAdapters, err := plugincontract.NewBuiltinAdapterRegistry()
	if err != nil {
		return fmt.Errorf("kernel: register plugin adapters: %w", err)
	}
	pluginServices := plugincontract.NewServiceCatalog()
	// B05：登记 memory.graph / memory.timeline 的 Core 占位，使共享路由面与
	// host.provider.invoke→BusinessCallerAdapter 能识别这两个只读目标；
	// 插件 Provider 以更高优先级覆盖同名 serviceId，未接管时业务侧回退 Core Owner。
	if err := providerrouter.RegisterMemoryCoreServices(pluginServices); err != nil {
		return fmt.Errorf("kernel: register memory read-only core services: %w", err)
	}
	pluginRoutes := plugincontract.NewContributionRouter(pluginAdapters)
	adapterProviderHandler := adapterprovider.NewSupervisorHandler(pluginAdapters, pluginRoutes)
	if err := trustedSupervisor.RegisterStdioProtocolHandler("adapter-provider", adapterProviderHandler); err != nil {
		return fmt.Errorf("kernel: register adapter provider protocol: %w", err)
	}
	toolRegistry := capability.NewToolRegistry()

	kernelSecretBroker, err := buildKernelSecretBroker(b.extRoot)
	if err != nil {
		return fmt.Errorf("kernel: build secret broker: %w", err)
	}
	if err := purgeRetiredSecretRefs(ctx, b.scopeRelationDB, kernelSecretBroker); err != nil {
		return fmt.Errorf("kernel: purge retired secret refs: %w", err)
	}
	workflowTriggerManager.SetSecretResolver(func(ctx context.Context, rawRef string, event workflow.WorkflowTriggerEvent, binding workflow.TriggerBinding) ([]byte, error) {
		if !workflow.TriggerSecretRefOwnedBySpace(rawRef, event.OwnerSpaceID) {
			return nil, fmt.Errorf("workflow trigger secret does not belong to event owner")
		}
		ref, err := secret.ParseRef(rawRef)
		if err != nil {
			return nil, err
		}
		invocationID := "device-event/" + event.EventID + "/" + binding.BindingID
		const runtimeInstanceID = "workflow-trigger-manager"
		lease, err := kernelSecretBroker.Issue(ctx, secret.LeaseRequest{
			Ref: ref, Purpose: "workflow-trigger-match", InvocationID: invocationID, RuntimeInstanceID: runtimeInstanceID,
			SpaceID: event.OwnerSpaceID, Generation: binding.Generation, TTL: 30 * time.Second, MaxUses: 1,
		})
		if err != nil {
			return nil, err
		}
		return kernelSecretBroker.Consume(ctx, lease.ID, secret.LeaseUseContext{
			InvocationID: invocationID, RuntimeInstanceID: runtimeInstanceID, Generation: binding.Generation,
		})
	})

	s.contribRegistry = contribRegistry
	s.agentSkillCatalog = agentSkillCatalog
	s.workflowRegistry = workflowRegistry
	s.workflowDefRepo = workflowDefRepo
	s.workflowInstallationRepo = workflowInstallationRepo
	s.workflowDeviceCatalogRepo = workflowDeviceCatalogRepo
	s.workflowExecutor = workflowExecutor
	s.workflowExecRepo = workflowExecRepo
	s.workflowTriggerManager = workflowTriggerManager
	s.packageSec = packageSec
	s.packageRepo = packageRepo
	s.packageArtifactStore = packageArtifactStore
	s.packageArtifactStoreAdapter = packageArtifactStoreAdapter
	s.packageRepoAdapter = packageRepoAdapter
	s.packageGenerationStore = packageGenerationStore
	s.packageTrustRepo = packageTrustRepo
	s.userDataSnapshotStore = userDataSnapshotStore
	s.resourceSnapshotStore = resourceSnapshotStore
	s.packageSnapshotRepo = packageSnapshotRepo
	s.trustService = trustService
	s.adapterRegistry = adapterRegistry
	s.pluginAdapters = pluginAdapters
	s.pluginServices = pluginServices
	s.pluginRoutes = pluginRoutes
	s.adapterProviderHandler = adapterProviderHandler
	s.toolRegistry = toolRegistry
	s.kernelSecretBroker = kernelSecretBroker
	return nil
}
