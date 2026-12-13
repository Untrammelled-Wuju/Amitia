package main

import (
	"context"
	"fmt"
	"github.com/u-ai/backend/config"
	"github.com/u-ai/backend/internal/agentrun"
	"github.com/u-ai/backend/internal/chat"
	"github.com/u-ai/backend/internal/desktoppet/readiness"
	"github.com/u-ai/backend/internal/desktoppet/runtime"
	runtimev1 "github.com/u-ai/backend/internal/desktoppet/runtime/protocol/v1"
	"github.com/u-ai/backend/internal/devicemesh"
	devicemeshagent "github.com/u-ai/backend/internal/devicemesh/agent"
	meshaudit "github.com/u-ai/backend/internal/devicemesh/audit"
	"github.com/u-ai/backend/internal/devicemesh/business"
	"github.com/u-ai/backend/internal/devicemesh/coordination"
	devicemeshserver "github.com/u-ai/backend/internal/devicemesh/server"
	"github.com/u-ai/backend/internal/embedding"
	"github.com/u-ai/backend/internal/extension"
	"github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/builtin"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/providerrouter"
	"github.com/u-ai/backend/internal/extension/kernel/task_runtime"
	"github.com/u-ai/backend/internal/interaction"
	"github.com/u-ai/backend/internal/mindruntime"
	"github.com/u-ai/backend/internal/runtimeidentity"
	"github.com/u-ai/backend/internal/runtimeprofile"
	"github.com/u-ai/backend/internal/spaceidentity"
	"github.com/u-ai/backend/internal/workspace"
	"github.com/u-ai/backend/log"
	"github.com/u-ai/backend/pkg/app"
	"github.com/u-ai/backend/pkg/platform"
	amitialog "log"
	goruntime "runtime"
)

func wireDeviceMeshAndStartup(
	services *AppServices,
	ctx *app.AppContext,
	cfg *config.Config,
	extensionRuntime *extension.Runtime,
	kernelContainer *kernel.Container,
	meshHub *devicemeshserver.ConnectionHub,
	pendingInvocationManager *capability.PendingInvocationManager,
	pendingTaskManager *task_runtime.PendingTaskManager,
	taskOwnershipBinding *task_runtime.OwnedRuntimeBinding,
	agentAdminController *serverAgentAdminController,
	nativeMultiAgent *chatMultiAgentRuntime,
	multiAgentCoordinator *interaction.MultiAgentCoordinator,
	codingAllocator *codingWorkerWorktreeAllocator,
	codingReviewer *codingWorktreeReviewerService,
	ownedWorkerPort *ownedWorkerEnginePort,
	kernelMemQuerySvc *kernelMemoryQueryService,
	kernelChatAppender *conversationMessageAppenderAdapter,
	kernelConvReader *kernelConversationReader,
	kernelConversationCreator *conversationCreatorAdapter,
	kernelProjectAdapter *projectAdapter,
	kernelTurnController *conversationTurnControllerAdapter,
	kernelCharReader *kernelCharacterReader,
	rsiRuntime *rsiOrchestrator,
	tracker *interaction.SQLiteInteractionTracker,
	entry *interaction.UnifiedEntry,
	defaultCharProvider *defaultCharacterProvider,
	chatSvc chat.Service,
	artifactRuntime *ArtifactRuntime,
	memoryConsumers *ownedMemoryConsumers,
	workspaceService *workspace.Service,
	behaviorMeshPublisher *desktopPetBehaviorMeshPublisher,
	bootstrapTicketRepo *runtime.BootstrapTicketRepository,
	runtimeV1Facade *runtimev1.RuntimeFacade,
	kernelRecoveryErr error,
	runtimeProfile runtimeprofile.Profile,
	usageStore *mindruntime.ModelUsageStore,
	reflectionMemoryAdapter *reflectionMemoryServiceAdapter,
) error {
	var readinessSvc *readiness.ReadinessService

	dataPortability, dataPortabilityErr := buildDataPortabilityCoordinator(dataPortabilityDeps{
		DataDir:       cfg.Storage.DataDir,
		DB:            ctx.DB,
		KernelDB:      kernelContainer.DeviceRegistry.Database(),
		Memory:        memoryConsumers,
		ExtSvc:        extensionRuntime,
		Workspace:     workspaceService,
		RoleLifecycle: characterAgentLifecycle{platform: services.AgentPlatform},
	})
	if dataPortabilityErr != nil {
		return fmt.Errorf("initialize data portability: %w", dataPortabilityErr)
	}
	services.DataPortability = dataPortability

	sqlDB, err := ctx.DB.DB()
	if err != nil {
		return fmt.Errorf("failed to get sql.DB from gorm: %w", err)
	}
	dispatcher := devicemesh.NewCloudRuntimeDispatcher(kernelContainer.AdapterRegistry)
	{
		if kernelContainer.DeviceRuntimeSessions == nil {
			return fmt.Errorf("cloud/local device mesh requires kernel DeviceRuntimeSessions authority")
		}
		if kernelContainer.DeviceRegistry == nil || kernelContainer.DeviceRegistry.Database() == nil {
			return fmt.Errorf("cloud/local device mesh requires kernel device registry database")
		}
		meshDB := kernelContainer.DeviceRegistry.Database()
		deviceMeshRuntime, meshErr := devicemesh.NewCloudRuntimeWithHubAndSessions(
			meshDB, kernelContainer.DeviceRegistry, meshHub, kernelContainer.DeviceRuntimeSessions,
		)
		if meshErr != nil {
			return fmt.Errorf("failed to construct device mesh runtime: %w", meshErr)
		}
		deviceMeshRuntime.SetPendingInvocations(pendingInvocationManager)
		deviceMeshRuntime.SetPendingTasks(pendingTaskManager)
		deviceMeshRuntime.SetDispatcher(dispatcher)
		if kernelContainer.TaskRuntimeService != nil {
			deviceMeshRuntime.SetTaskRuntime(NewTaskRuntimeExecutor(kernelContainer.TaskRuntimeService))
		}
		services.DeviceMesh = deviceMeshRuntime
		services.Extension.AttachWorkflowDeviceControl(newWorkflowDeviceControlPlane(deviceMeshRuntime))
		localSpace, spaceErr := spaceidentity.Open(mcpDataDirectory(ctx))
		if spaceErr != nil {
			return spaceErr
		}
		coreData, coreDataErr := newMeshLocalDataPort(services, mcpDataDirectory(ctx), localSpace.SpaceID())
		if coreDataErr != nil {
			return coreDataErr
		}
		deviceMeshRuntime.CoreDataPort = coreData
		physicalIdentity, physicalErr := devicemeshagent.NewIdentityStore(mcpDataDirectory(ctx)).Load()
		if physicalErr != nil {
			return physicalErr
		}
		deviceData, deviceDataErr := newMeshLocalDataPort(services, mcpDataDirectory(ctx), physicalIdentity.DeviceID.String())
		if deviceDataErr != nil {
			return deviceDataErr
		}
		deviceMeshRuntime.LocalDeviceID = physicalIdentity.DeviceID.String()
		deviceMeshRuntime.CoreDeviceID = physicalIdentity.DeviceID.String()
		deviceMeshRuntime.LocalSpaceID = localSpace.SpaceID()
		if err := artifactRuntime.Service.SetStorageDeviceID(deviceMeshRuntime.LocalDeviceID); err != nil {
			return err
		}
		deviceMeshRuntime.LocalDeviceDataPort = deviceData
		if err := bindCoreOwnedTaskRuntime(taskOwnershipBinding, deviceMeshRuntime, localSpace.SpaceID()); err != nil {
			return fmt.Errorf("initialize owned task runtime: %w", err)
		}
		ownedModel, modelReady := services.Chat.(business.Model)
		if !modelReady {
			return fmt.Errorf("Core 缺少设备归属计算端口")
		}
		services.OwnedBusiness = business.NewEngine(deviceMeshRuntime.Coordination, deviceMeshRuntime, ownedModel)
		// B05：把共享 ProviderRouter 的可替换 Provider 派发口接到记忆图谱/时间线只读接缝；
		// 无候选时 dispatcher 返回 unavailable，Engine 逐字回退 Core Owner 默认实现。
		memoryOwnerDispatcher, err := providerrouter.NewMemoryOwnerDispatcher(kernelContainer.ProviderRouter)
		if err != nil {
			return fmt.Errorf("wire memory owner dispatcher: %w", err)
		}
		services.OwnedBusiness.SetMemoryProviderDispatcher(memoryOwnerDispatcher)
		services.ContinuityOwner = newOwnedContinuityRuntime(services.OwnedBusiness, chatSvc, embedding.NewService(ctx.DB), localSpace.SpaceID(), deviceMeshRuntime.LocalDeviceID, localSpace.SpaceID())
		multiAgentCoordinator.SetDurableProgressObserver(func(current context.Context, parentID string, ref interaction.MultiAgentRecoveryRef) error {
			if services.AgentRuns != nil {
				assignments := make([]agentrun.Assignment, 0, len(ref.AssignmentRefs))
				for _, assignment := range ref.AssignmentRefs {
					assignments = append(assignments, agentrun.Assignment{
						AssignmentID: assignment.AssignmentID, ChildInteraction: assignment.ChildInteractionID,
						CharacterID: assignment.CharacterID, WorkerRole: assignment.Role,
						Objective: assignment.Objective, Status: assignment.Status,
					})
				}
				if err := services.AgentRuns.SyncCoordination(current, agentrun.Coordination{
					SpaceID: ref.ParentGoalSpaceID, ConversationID: ref.ParentGoalConversationID,
					CoordinationID: ref.CoordinationID, ParentInteractionID: parentID,
					ParentCharacterID: ref.ParentGoalCharacterID, Status: ref.Status,
					Depth: ref.Depth, Assignments: assignments,
				}); err != nil {
					return err
				}
			}
			parent, found, err := tracker.Get(current, parentID)
			if err != nil || !found {
				return err
			}
			return services.ContinuityOwner.ApplyMultiAgentProgress(current, parent, ref)
		})
		usageStore.SetCoreOwnerBudgetReview(func(current context.Context, scope coordination.ExecutionScope) error {
			policy, err := deviceMeshRuntime.Coordination.Get(current, scope.SpaceID, scope.InitiatorDeviceID)
			if err != nil {
				return err
			}
			if !policy.Coordinated || !policy.Administrator || policy.PermissionRevision != scope.PermissionRevision || policy.ProviderEpoch != scope.ProviderEpoch {
				return mindruntime.ErrOwnedBudgetReviewForbidden
			}
			return nil
		})
		wireOwnedContinuityKernelObservers(kernelContainer, services.ContinuityOwner)
		agentAdminController.owned = services.OwnedBusiness
		agentAdminController.ownedData = deviceMeshRuntime
		services.OwnedIngress = newOwnedChatIngress(services, localSpace.SpaceID())
		entry.SetEntryExecutor(services.OwnedIngress)
		builtin.SetRSIControlToolRunner(newServerRSIControlToolRunner(services, localSpace.SpaceID()))
		if kernelContainer != nil && kernelContainer.GameHost != nil {
			kernelContainer.GameHost.SetAgentWakeupPort(&gameHostAgentWakeupAdapter{entry: entry, defaultCharacterProvider: defaultCharProvider, bindLocal: services.OwnedIngress.bindLocalSource, withOwner: services.OwnedBusiness.WithExecutionScope})
		}
		ownedWorkerPort.engine = services.OwnedBusiness
		codingAllocator.services = services
		codingReviewer.services = services
		multiAgentCoordinator.SetOwnedExecution(services.OwnedBusiness.WithExecutionScope)
		kernelMemQuerySvc.engine = services.OwnedBusiness
		kernelChatAppender.engine, kernelChatAppender.coreID = services.OwnedBusiness, localSpace.SpaceID()
		kernelChatAppender.channelDelivery = deviceMeshRuntime
		kernelConvReader.engine, kernelConvReader.coreID = services.OwnedBusiness, localSpace.SpaceID()
		kernelConversationCreator.engine, kernelConversationCreator.coreID = services.OwnedBusiness, localSpace.SpaceID()
		kernelConversationCreator.workspaceService = services.WorkspaceService
		kernelProjectAdapter.engine, kernelProjectAdapter.coreID = services.OwnedBusiness, localSpace.SpaceID()
		kernelProjectAdapter.workspaces = services.WorkspaceService
		kernelTurnController.engine, kernelTurnController.coreID = services.OwnedBusiness, localSpace.SpaceID()
		kernelCharReader.engine, kernelCharReader.catalog, kernelCharReader.coreID = services.OwnedBusiness, deviceMeshRuntime, localSpace.SpaceID()
		var inferenceAuthority chat.InferenceAuthority
		if deviceMeshRuntime.LocalHandler != nil {
			inferenceAuthority = deviceMeshRuntime.LocalHandler.LocalInferenceContext
		}
		memoryRuntime := &canonicalChatMemoryRuntime{engine: services.OwnedBusiness, spaceID: localSpace.SpaceID(), deviceID: deviceMeshRuntime.LocalDeviceID, begin: inferenceAuthority}
		services.LocalSpaceID, services.LocalDeviceID = localSpace.SpaceID(), deviceMeshRuntime.LocalDeviceID
		// memory.ranker 写侧与消费探针共用同一套 Owner/角色作用域语义：写侧在晋升绑定
		// 成功后落 active-strategy/memory.ranker，探针用真实 SearchOwnedMemories 回执
		// 证明该 checkpoint 已被生产召回消费。未接线时该目标 fail-closed。
		rsiRuntime.SetStrategyCheckpointWriter(&rsiMemoryRankerStrategyWriter{
			engine: services.OwnedBusiness,
			base:   business.Request{SpaceID: localSpace.SpaceID(), DeviceID: deviceMeshRuntime.LocalDeviceID, CoreID: deviceMeshRuntime.CoreDeviceID},
		})
		rsiRuntime.SetStrategyBusinessConsumer(business.MemoryRankerStrategyTarget, rsiMemoryRankerConsumer{
			engine: services.OwnedBusiness,
			base:   business.Request{SpaceID: localSpace.SpaceID(), DeviceID: deviceMeshRuntime.LocalDeviceID, CoreID: deviceMeshRuntime.CoreDeviceID},
		})
		// context.prompt 的真实消费者是 chat 生产组装入口本身：只有真实
		// ownedPromptContext 调用回执携带 active StrategyVersion 才算生效。
		if probe, ok := services.Chat.(rsiPromptAssemblyProbe); ok {
			rsiRuntime.SetStrategyBusinessConsumer(interaction.ContextPromptStrategyTarget, rsiPromptAssemblyConsumer{probe: probe})
		}
		rsiRuntime.refreshStrategyConsumerVerification()
		memoryConsumers.runtime, reflectionMemoryAdapter.runtime = memoryRuntime, memoryRuntime
		memoryConsumers.storage = services.KernelContainer.DeviceRegistry.Database()
		if setter, ok := services.Chat.(interface{ SetOwnedToolRuntime(chat.OwnedToolRuntime) }); ok {
			setter.SetOwnedToolRuntime(&meshOwnedToolRuntime{services: services, native: nativeMultiAgent})
		}
		localRuntimeDispatcher := devicemeshagent.NewRuntimeDispatcher()
		ownedDataHandler, ownedDataErr := newDeviceOwnedDataHandler(services, mcpDataDirectory(ctx))
		if ownedDataErr != nil {
			return ownedDataErr
		}
		localRuntimeDispatcher.RegisterCancellable("coordination.data", ownedDataHandler)
		registerSourceTaskHostEventDispatcher(localRuntimeDispatcher, services)
		registerDeviceWorkbenchBrowserHandler(localRuntimeDispatcher, services)
		registerDeviceCodingWorktreeHandler(localRuntimeDispatcher, services)
		extension.RegisterDeviceWorkflowMeshHandlers(localRuntimeDispatcher, services.Extension)
		localRuntimeDispatcher.RegisterCancellable(desktopPetBehaviorMeshResolveHandler, newDesktopPetBehaviorMeshResolveHandler(services))
		localRuntimeDispatcher.RegisterCancellable(desktopPetBehaviorMeshHandler, newDesktopPetBehaviorMeshInvokeHandler(services))
		if kernelContainer.GameHost != nil {
			localRuntimeDispatcher.RegisterCancellable(gameHostManagementInvokeHandler, newGameHostManagementInvokeHandler(services))
		}
		deviceDispatcher := devicemeshagent.NewChainedRuntimeDispatcher(localRuntimeDispatcher, dispatcher)
		if err := deviceMeshRuntime.AttachDeviceAgent(mcpDataDirectory(ctx), devicePlatformFromDescriptor(platform.Get().Descriptor(), goruntime.GOOS), deviceDispatcher, runtimeProfile.IsDeviceAgent(), func(cred *devicemeshagent.StoredCredential) error {
			auditContext := meshaudit.WithActor(context.Background(), meshaudit.Actor{SpaceID: localSpace.SpaceID(), DeviceID: physicalIdentity.DeviceID.String(), PrincipalType: "device_runtime", AuthMethod: "local_provider_authority", Realm: "local"})
			providerCore := deviceAgentProviderCore(runtimeProfile, localSpace.SpaceID(), cred)
			if _, _, err := deviceMeshRuntime.Coordination.BindProvider(auditContext, providerCore); err != nil {
				return err
			}
			if !runtimeProfile.IsDeviceAgent() {
				return nil
			}
			return syncDesktopPetOwnerFromCredential(context.Background(), services, cred)
		}); err != nil {
			return fmt.Errorf("initialize hybrid device Agent: %w", err)
		}
		deviceMeshRuntime.LocalHandler.SetLocalCoreID(localSpace.SpaceID())
		if err := deviceMeshRuntime.StartSecurityAudit(sqlDB, localSpace.SpaceID()); err != nil {
			return fmt.Errorf("initialize durable device security audit: %w", err)
		}
		if setter, ok := services.Chat.(interface{ SetInferenceAuthority(chat.InferenceAuthority) }); ok {
			setter.SetInferenceAuthority(deviceMeshRuntime.LocalHandler.LocalInferenceContext)
		}
		if err := embedding.SetInferenceAuthority(services.DB, deviceMeshRuntime.LocalHandler.LocalInferenceContext); err != nil {
			return err
		}
		if deviceMeshRuntime.Handler != nil && kernelContainer != nil && kernelContainer.WorkflowExecutor != nil {
			deviceMeshRuntime.Handler.SetOnReady(func(spaceID runtimeidentity.SpaceID, deviceID runtimeidentity.DeviceID) {
				go func() {
					if err := deviceMeshRuntime.ResumeDeviceData(context.Background(), deviceID.String()); err != nil {
						log.Warn(fmt.Sprintf("device data pending delivery: %v", err))
					}
				}()
				go func() {
					if _, resumeErr := kernelContainer.WorkflowExecutor.ResumeWaitingDevice(context.Background(), spaceID.String(), deviceID.String()); resumeErr != nil {
						log.Warn(fmt.Sprintf("workflow waiting-device resume failed: spaceId=%s deviceId=%s err=%v", spaceID, deviceID, resumeErr))
					}
				}()
				services.Extension.StartWorkflowDeviceSync(spaceID.String(), deviceID.String())
			})
		}
		if deviceMeshRuntime.Handler != nil && services.ContinuityOwner != nil {
			deviceMeshRuntime.Handler.AddOnReady(func(spaceID runtimeidentity.SpaceID, deviceID runtimeidentity.DeviceID) {
				if err := services.ContinuityOwner.ApplyDeviceReady(context.Background(), spaceID.String(), deviceID.String()); err != nil {
					amitialog.Printf("[original-error] %v", err)
				}
			})
		}
		if deviceMeshRuntime.Handler != nil && services.GameMode != nil {
			deviceMeshRuntime.Handler.AddOnReady(func(spaceID runtimeidentity.SpaceID, deviceID runtimeidentity.DeviceID) {
				if err := reconcileGameModeAfterDeviceReady(context.Background(), services, spaceID, deviceID); err != nil {
					amitialog.Printf("[original-error] %v", err)
				}
			})
		}
		if behaviorMeshPublisher != nil {
			behaviorMeshPublisher.SetRuntime(deviceMeshRuntime)
		}
	}

	if runtimeV1Facade != nil {
		readinessSvc, err = readiness.NewFullStartupReadinessService(readiness.StartupReadinessDeps{
			DB:        ctx.DB,
			Extension: extensionRuntime,
			DesktopSessionReady: func() error {
				sqlDB, err := ctx.DB.DB()
				if err != nil {
					return fmt.Errorf("get underlying db: %w", err)
				}
				return sqlDB.PingContext(context.Background())
			},
			OwnershipReady: func() error {
				if services.OwnershipGuard == nil {
					return fmt.Errorf("ownership guard is nil")
				}
				return nil
			},
			RuntimeTicketReady: func() error {
				return bootstrapTicketRepo.ReadinessCheck(context.Background())
			},
			RuntimeGatewayReady: func() error {
				if services.DesktopPetRuntimeV1 == nil {
					return fmt.Errorf("runtime v1 facade is nil")
				}
				return nil
			},
			PathGuardReady: func() error {
				if services.PathRegistry == nil {
					return fmt.Errorf("path registry is nil")
				}
				return services.PathRegistry.Validate()
			},
			InstallationWorkerReady: func() error {
				if services.InstallationCoordinator == nil {
					return fmt.Errorf("installation coordinator is nil")
				}
				return nil
			},
			BehaviorWorkerReady: func() error {
				if services.BehaviorService == nil {
					return fmt.Errorf("behavior service is nil")
				}
				return nil
			},
			MeshReady: func() error {
				return checkDesktopPetMeshReadiness(services)
			},
		})
		if err != nil {
			return fmt.Errorf("initialize readiness service: %w", err)
		}
		if err := registerKernelRecoveryReadiness(readinessSvc, kernelRecoveryErr); err != nil {
			return fmt.Errorf("register kernel recovery readiness: %w", err)
		}
		services.Readiness = readinessSvc
	} else if kernelRecoveryErr != nil {
		return fmt.Errorf("kernel recovery: %w", kernelRecoveryErr)
	}

	if err := runCanonicalBuildAssertions(services); err != nil {
		return fmt.Errorf("canonical build assertion failed: %w", err)
	}
	if err := validateMeshBusinessWiring(services); err != nil {
		return fmt.Errorf("device coordination wiring failed: %w", err)
	}
	if services.RuntimeProfile.IsCore() {
		services.DeviceMesh.BusinessCoordinationReady = true
	}
	if err := wireReminderService(services); err != nil {
		return err
	}
	if err := registerReminderDataPortability(services, mcpDataDirectory(ctx)); err != nil {
		return fmt.Errorf("register unified reminder backup: %w", err)
	}
	if err := registerSafetyDataPortability(services); err != nil {
		return fmt.Errorf("register safety governance backup: %w", err)
	}
	return nil
}
