package main

import (
	"context"
	"fmt"
	"github.com/u-ai/backend/config"
	"github.com/u-ai/backend/internal/agentplatform"
	"github.com/u-ai/backend/internal/devicemesh/business"
	"github.com/u-ai/backend/internal/mindruntime"
	"github.com/u-ai/backend/internal/nativebridge"
	"github.com/u-ai/backend/internal/notificationruntime"
	"github.com/u-ai/backend/internal/runtimeprofile"
	syncpkg "github.com/u-ai/backend/internal/sync"
)

func (b *appServicesBuilder) buildNotificationAndAgentPlatform() error {
	var err error

	b.syncApplier = syncpkg.NewBusinessApplier(b.ctx.DB)
	b.syncService = syncpkg.NewService(b.ctx.DB, b.syncApplier)

	if !b.runtimeProfile.IsDeviceAgent() {
		var notificationBridge nativebridge.Bridge
		preferNativeNotification := false
		if b.runtimeProfile == runtimeprofile.ProfileLocal && b.bootstrap != nil {
			if bridge := b.bootstrap.IOSNativeBridge(); bridge != nil {
				notificationBridge = bridge
			} else if bridge := b.bootstrap.AndroidNativeBridge(); bridge != nil {
				notificationBridge = bridge
			}
			preferNativeNotification = notificationBridge != nil
		}
		b.notificationRuntime = notificationruntime.NewRuntime(b.ctx.DB, notificationBridge, preferNativeNotification)
		if b.notificationRuntime.Repository() == nil {
			return fmt.Errorf("initialize notification runtime: repository unavailable")
		}
		if schemaErr := b.notificationRuntime.Repository().InitSchema(); schemaErr != nil {
			return fmt.Errorf("initialize notification runtime schema: %w", schemaErr)
		}
		b.notificationRuntime.RegisterManager(business.RuntimeManager())
		notificationContext := context.Background()
		if b.ctx != nil && b.ctx.Context != nil {
			notificationContext = b.ctx.Context
		}
		b.notificationRuntime.Start(notificationContext)
	}

	if b.runtimeProfile.IsDeviceAgent() {
		b.desktopPetOwnerMapper, err = newDesktopPetOwnerMapper(b.ctx.DB)
		if err != nil {
			return fmt.Errorf("initialize desktop pet owner mapper: %w", err)
		}
	}
	b.agentPlatformService, err = agentplatform.NewService(b.ctx.DB, agentplatform.ServiceConfig{
		DataDir: config.AppCfg.Storage.DataDir,
	})
	if err != nil {
		return fmt.Errorf("initialize agent platform: %w", err)
	}
	if err := b.agentPlatformService.ReconcileRoleAgents(context.Background()); err != nil {
		return fmt.Errorf("reconcile role agents: %w", err)
	}
	b.usageStore.SetFinishObserver(func(current context.Context, usage mindruntime.ModelUsageRecord) error {
		return b.agentPlatformService.RecordModelUsageActivity(current, usage.SpaceID, agentplatform.ModelUsageActivityInput{
			UsageID: usage.ID, CharacterID: usage.RoleID, Model: usage.Model, Provider: usage.Provider,
			Status: usage.Status, InputTokens: usage.InputTokens, OutputTokens: usage.OutputTokens,
			TotalTokens: usage.TotalTokens, UsageReported: usage.UsageReported,
			ReservedTokens: usage.ReservedTokens, InputRate: usage.BudgetInputRate,
			OutputRate: usage.BudgetOutputRate, ReservedCost: usage.ReservedCostMicroUSD,
		})
	})
	return nil
}
