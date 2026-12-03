package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/u-ai/backend/internal/agent/tool"
	"github.com/u-ai/backend/internal/auth"
	"github.com/u-ai/backend/internal/chat"
	"github.com/u-ai/backend/internal/devicemesh/business"
	"github.com/u-ai/backend/internal/devicemesh/coordination"
	"github.com/u-ai/backend/internal/extension/kernel/builtin"
	"github.com/u-ai/backend/internal/extension/kernel/domain"
	"github.com/u-ai/backend/internal/interaction"
)

type unknownControlOutcomeError struct {
	err error
}

func (e unknownControlOutcomeError) Error() string {
	return e.err.Error()
}

func (e unknownControlOutcomeError) Unwrap() error {
	return e.err
}

func (e unknownControlOutcomeError) OutcomeUnknown() bool {
	return true
}

type serverRSIControlToolRunner struct {
	services *AppServices
	coreID   string
}

func newServerRSIControlToolRunner(services *AppServices, coreID string) *serverRSIControlToolRunner {
	return &serverRSIControlToolRunner{services: services, coreID: coreID}
}

func (r *serverRSIControlToolRunner) ExecuteRSIControlTool(ctx context.Context, execCtx tool.ToolExecutionContext, toolName string, args map[string]interface{}) (map[string]interface{}, error) {
	if r == nil || r.services == nil {
		return nil, errors.New("rsi control services unavailable")
	}
	actor, ok := auth.FromContext(ctx)
	if !ok || actor == nil || actor.SpaceID.String() == "" {
		return nil, errors.New("authenticated owner actor context is required")
	}
	switch toolName {
	case builtin.SettingsInspectToolName:
		return r.handleSettingsInspect(ctx, args)
	case builtin.SettingsUpdateToolName:
		return r.handleSettingsUpdate(ctx, actor, args)
	case builtin.SettingsUndoToolName:
		return r.handleSettingsUndo(ctx, actor, args)
	case builtin.ExtensionManageToolName:
		return r.handleExtensionManage(ctx, args)
	case builtin.ContinuityManageToolName:
		return r.handleContinuityManage(ctx, execCtx, actor, args)
	case builtin.RSIStatusToolName:
		return r.handleRSIStatus(ctx, actor)
	case builtin.RSIGoalCreateToolName:
		return r.handleRSIGoalCreate(ctx, execCtx, actor, args)
	case builtin.RSIGoalControlToolName:
		return r.handleRSIGoalControl(ctx, actor, args)
	case builtin.RSIRollbackToolName:
		return r.handleRSIRollback(ctx, actor, args)
	default:
		return nil, fmt.Errorf("unsupported rsi control tool: %s", toolName)
	}
}

func argString(args map[string]interface{}, key string) string {
	if args == nil {
		return ""
	}
	raw, ok := args[key]
	if !ok || raw == nil {
		return ""
	}
	s, ok := raw.(string)
	if ok {
		return strings.TrimSpace(s)
	}
	return strings.TrimSpace(fmt.Sprint(raw))
}

func argInt64(args map[string]interface{}, key string) (int64, bool) {
	if args == nil {
		return 0, false
	}
	raw, ok := args[key]
	if !ok || raw == nil {
		return 0, false
	}
	switch v := raw.(type) {
	case int:
		return int64(v), true
	case int64:
		return v, true
	case float64:
		return int64(v), true
	case json.Number:
		i, err := v.Int64()
		return i, err == nil
	default:
		return 0, false
	}
}

func (r *serverRSIControlToolRunner) handleSettingsInspect(ctx context.Context, args map[string]interface{}) (map[string]interface{}, error) {
	if r.services.RSIRuntime == nil {
		return nil, errors.New("rsi runtime unavailable")
	}
	key := argString(args, "key")
	items, err := r.services.RSIRuntime.InspectSelfControl(ctx, key)
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{"settings": items, "count": len(items)}, nil
}

func (r *serverRSIControlToolRunner) handleSettingsUpdate(ctx context.Context, actor *auth.ActorContext, args map[string]interface{}) (map[string]interface{}, error) {
	if r.services.RSIRuntime == nil {
		return nil, errors.New("rsi runtime unavailable")
	}
	key := argString(args, "key")
	value := argString(args, "value")
	if key == "" {
		return nil, errors.New("setting key is required")
	}
	var expectedRev *int64
	if rev, ok := argInt64(args, "expectedRevision"); ok {
		expectedRev = &rev
	}
	utterance := argString(args, "utterance")
	if utterance == "" {
		utterance = fmt.Sprintf("开启设置 %s=%s", key, value)
	}
	res, err := r.services.RSIRuntime.ExecuteSelfControl(ctx, RSISelfControlRequest{
		Utterance:             utterance,
		Key:                   key,
		Value:                 value,
		Scope:                 "global",
		SpaceID:               actor.SpaceID.String(),
		Explicit:              true,
		Source:                string(chat.TrustDirectUser),
		ActorID:               actor.DeviceID.String(),
		SessionID:             rsiActorSession(actor),
		ExpectedRevision:      expectedRev,
		Provenance:            []chat.Provenance{{Kind: chat.ProvDirectUser, SourceID: actor.DeviceID.String(), Verified: true}},
		serverTrustedApproved: true,
	})
	if err != nil {
		if res.WriteStatus == "unknown" {
			return nil, unknownControlOutcomeError{err: err}
		}
		return nil, err
	}
	return map[string]interface{}{
		"writeStatus":   res.WriteStatus,
		"consumerState": res.ConsumerState,
		"snapshotId":    res.Record.SnapshotID,
		"key":           res.Record.Key,
		"previousValue": res.Record.PreviousValue,
		"newValue":      res.Record.NewValue,
		"revision":      res.Record.NewRevision,
		"changed":       res.Record.Changed,
		"echoVerified":  res.EchoVerified,
		"stageVerified": res.StageVerify.Verified,
	}, nil
}

func (r *serverRSIControlToolRunner) handleSettingsUndo(ctx context.Context, actor *auth.ActorContext, args map[string]interface{}) (map[string]interface{}, error) {
	if r.services.RSIRuntime == nil {
		return nil, errors.New("rsi runtime unavailable")
	}
	snapshotID := argString(args, "snapshotId")
	if snapshotID == "" {
		return nil, errors.New("snapshotId is required")
	}
	res, err := r.services.RSIRuntime.UndoSelfControl(ctx, RSISelfUndoRequest{
		SnapshotID: snapshotID,
		ActorID:    actor.DeviceID.String(),
		SessionID:  rsiActorSession(actor),
		Scope:      "global",
	})
	if err != nil {
		if res.WriteStatus == "unknown" {
			return nil, unknownControlOutcomeError{err: err}
		}
		return nil, err
	}
	return map[string]interface{}{
		"snapshotId":       res.SnapshotID,
		"operation":        res.Operation,
		"restoredSettings": res.RestoredSettings,
		"writeStatus":      res.WriteStatus,
	}, nil
}

func (r *serverRSIControlToolRunner) handleExtensionManage(ctx context.Context, args map[string]interface{}) (map[string]interface{}, error) {
	if r.services.Extension == nil || r.services.Extension.Kernel == nil || r.services.Extension.Kernel.Container() == nil {
		return nil, errors.New("extension runtime unavailable")
	}
	extKernel := r.services.Extension.Kernel
	container := extKernel.Container()
	action := strings.ToLower(argString(args, "action"))
	extID := argString(args, "extensionId")
	pkgPath := argString(args, "packagePath")
	switch action {
	case "list":
		items, err := listKernelPackages(ctx, container)
		if err != nil {
			return nil, err
		}
		return map[string]interface{}{"action": "list", "packages": items, "count": len(items)}, nil
	case "inspect":
		if extID == "" {
			return nil, errors.New("extensionId is required for inspect")
		}
		inst, err := container.InstallationRepository.GetInstallation(ctx, domain.ExtensionID(extID))
		if err != nil {
			return nil, err
		}
		return map[string]interface{}{
			"action":          "inspect",
			"extensionId":     string(inst.ExtensionID),
			"version":         inst.InstalledVersion,
			"enablementState": string(inst.EnablementState),
			"generation":      inst.Generation,
		}, nil
	case "enable":
		if extID == "" {
			return nil, errors.New("extensionId is required for enable")
		}
		before, err := container.InstallationRepository.GetInstallation(ctx, domain.ExtensionID(extID))
		if err != nil {
			return nil, err
		}
		if before.EnablementState == domain.EnablementEnabled {
			return map[string]interface{}{
				"action":          "enable",
				"extensionId":     extID,
				"enabled":         true,
				"alreadyEnabled":  true,
				"enablementState": string(before.EnablementState),
				"generation":      before.Generation,
			}, nil
		}
		if err := extKernel.Enable(ctx, extID); err != nil {
			return nil, err
		}
		after, err := container.InstallationRepository.GetInstallation(ctx, domain.ExtensionID(extID))
		if err != nil {
			return nil, err
		}
		return map[string]interface{}{
			"action":          "enable",
			"extensionId":     extID,
			"enabled":         after.EnablementState == domain.EnablementEnabled,
			"alreadyEnabled":  false,
			"enablementState": string(after.EnablementState),
			"generation":      after.Generation,
		}, nil
	case "disable":
		if extID == "" {
			return nil, errors.New("extensionId is required for disable")
		}
		if err := extKernel.Disable(ctx, extID); err != nil {
			return nil, err
		}
		after, err := container.InstallationRepository.GetInstallation(ctx, domain.ExtensionID(extID))
		if err != nil {
			return nil, err
		}
		return map[string]interface{}{
			"action":          "disable",
			"extensionId":     extID,
			"enabled":         after.EnablementState == domain.EnablementEnabled,
			"enablementState": string(after.EnablementState),
			"generation":      after.Generation,
		}, nil
	case "install":
		if pkgPath == "" {
			return nil, errors.New("packagePath is required for install")
		}
		installed, err := extKernel.Install(ctx, pkgPath)
		if err != nil {
			return nil, err
		}
		after, readErr := container.InstallationRepository.GetInstallation(ctx, domain.ExtensionID(installed.ID))
		if readErr != nil {
			return nil, readErr
		}
		return map[string]interface{}{
			"action":          "install",
			"extensionId":     installed.ID,
			"name":            installed.Name,
			"version":         installed.Version,
			"enablementState": string(after.EnablementState),
			"enabled":         after.EnablementState == domain.EnablementEnabled,
		}, nil
	case "update":
		if pkgPath == "" {
			return nil, errors.New("packagePath is required for update")
		}
		updated, err := extKernel.Update(ctx, pkgPath)
		if err != nil {
			return nil, err
		}
		after, readErr := container.InstallationRepository.GetInstallation(ctx, domain.ExtensionID(updated.ID))
		if readErr != nil {
			return nil, readErr
		}
		return map[string]interface{}{
			"action":          "update",
			"extensionId":     updated.ID,
			"name":            updated.Name,
			"version":         updated.Version,
			"enablementState": string(after.EnablementState),
			"enabled":         after.EnablementState == domain.EnablementEnabled,
		}, nil
	case "uninstall":
		if extID == "" {
			return nil, errors.New("extensionId is required for uninstall")
		}
		if err := extKernel.Uninstall(ctx, extID); err != nil {
			return nil, err
		}
		return map[string]interface{}{"action": "uninstall", "extensionId": extID, "uninstalled": true}, nil
	default:
		return nil, fmt.Errorf("unsupported extension action: %s", action)
	}
}

func (r *serverRSIControlToolRunner) handleContinuityManage(ctx context.Context, execCtx tool.ToolExecutionContext, actor *auth.ActorContext, args map[string]interface{}) (map[string]interface{}, error) {
	if r.services.OwnedBusiness == nil {
		return nil, errors.New("continuity owner engine unavailable")
	}
	coreID := r.coreID
	if coreID == "" {
		coreID = actor.SpaceID.String()
	}
	targetDeviceID := actor.DeviceID.String()
	if scope, hasScope := coordination.FromContext(ctx); hasScope && strings.TrimSpace(scope.TargetDeviceID) != "" {
		targetDeviceID = strings.TrimSpace(scope.TargetDeviceID)
	}
	req := business.Request{
		SpaceID:        actor.SpaceID.String(),
		DeviceID:       actor.DeviceID.String(),
		TargetDeviceID: targetDeviceID,
		CoreID:         coreID,
		RoleID:         execCtx.CharacterID,
		ConversationID: execCtx.ConversationID,
		RequestID:      uuid.NewString(),
	}
	action := strings.ToLower(argString(args, "action"))
	switch action {
	case "list":
		docs, _, err := r.services.OwnedBusiness.ListContinuity(ctx, req, false)
		if err != nil {
			return nil, err
		}
		items := make([]map[string]interface{}, 0, len(docs))
		for _, d := range docs {
			items = append(items, map[string]interface{}{
				"id":         d.Thread.ID,
				"title":      d.Thread.Title,
				"goal":       d.Thread.Goal,
				"status":     string(d.Thread.Status),
				"revision":   d.Thread.Revision,
				"nextAction": d.Thread.NextAction,
			})
		}
		return map[string]interface{}{"action": "list", "threads": items, "count": len(items)}, nil
	case "read":
		id := argString(args, "id")
		if id == "" {
			return nil, errors.New("continuity id is required for read")
		}
		doc, _, err := r.services.OwnedBusiness.Continuity(ctx, req, business.ContinuityMutation{ID: id, Action: "read"})
		if err != nil {
			return nil, err
		}
		return map[string]interface{}{"action": "read", "thread": doc.Thread, "waits": doc.Waits}, nil
	case "create":
		title := argString(args, "title")
		goal := argString(args, "goal")
		if title == "" {
			title = goal
		}
		if title == "" {
			return nil, errors.New("title or goal is required to create a continuity thread")
		}
		doc, ack, err := r.services.OwnedBusiness.Continuity(ctx, req, business.ContinuityMutation{
			ID:         argString(args, "id"),
			Action:     "create",
			Title:      title,
			Goal:       goal,
			NextAction: argString(args, "nextAction"),
		})
		if err != nil {
			return nil, err
		}
		return map[string]interface{}{
			"action":   "create",
			"id":       doc.Thread.ID,
			"title":    doc.Thread.Title,
			"status":   string(doc.Thread.Status),
			"revision": doc.Thread.Revision,
			"versions": ack.Versions,
		}, nil
	case "pause", "resume", "cancel":
		id := argString(args, "id")
		if id == "" {
			return nil, fmt.Errorf("continuity id is required for %s", action)
		}
		rev, hasRev := argInt64(args, "expectedRevision")
		if !hasRev {
			readReq := req
			readReq.RequestID = uuid.NewString()
			current, _, readErr := r.services.OwnedBusiness.Continuity(ctx, readReq, business.ContinuityMutation{ID: id, Action: "read"})
			if readErr != nil {
				return nil, readErr
			}
			rev = current.Thread.Revision
		}
		doc, ack, err := r.services.OwnedBusiness.Continuity(ctx, req, business.ContinuityMutation{
			ID:               id,
			Action:           action,
			ExpectedRevision: rev,
		})
		if err != nil {
			return nil, err
		}
		return map[string]interface{}{
			"action":   action,
			"id":       doc.Thread.ID,
			"status":   string(doc.Thread.Status),
			"revision": doc.Thread.Revision,
			"versions": ack.Versions,
		}, nil
	default:
		return nil, fmt.Errorf("unsupported continuity action: %s", action)
	}
}

func (r *serverRSIControlToolRunner) handleRSIStatus(ctx context.Context, actor *auth.ActorContext) (map[string]interface{}, error) {
	if r.services.RSIRuntime == nil {
		return nil, errors.New("rsi runtime unavailable")
	}
	status := r.services.RSIRuntime.Status()
	goals, err := r.services.EvolutionStore.ListGoals(ctx, actor.SpaceID.String(), "", 50, 0)
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{
		"ready":              status.Ready,
		"championRevision":   status.ChampionRevision,
		"champions":          status.Champions,
		"openBreakerCount":   status.OpenBreakerCount,
		"breakers":           status.Breakers,
		"evolutionCount":     status.EvolutionCount,
		"autoReflectEnabled": status.AutoReflectEnabled,
		"autoEvolveEnabled":  status.AutoEvolveEnabled,
		"goals":              goals,
		"stateRevision":      status.StateRevision,
	}, nil
}

func (r *serverRSIControlToolRunner) handleRSIGoalCreate(ctx context.Context, execCtx tool.ToolExecutionContext, actor *auth.ActorContext, args map[string]interface{}) (map[string]interface{}, error) {
	if r.services.EvolutionStore == nil {
		return nil, errors.New("evolution store unavailable")
	}
	objective := argString(args, "objective")
	if objective == "" {
		return nil, errors.New("objective is required")
	}
	targetKind := argString(args, "targetKind")
	if targetKind == "" {
		targetKind = interaction.EvolutionTargetKindStrategy
	}
	scope := argString(args, "scope")
	if scope == "" {
		scope = "space:" + actor.SpaceID.String()
	}
	reqID := strings.TrimSpace(execCtx.RequestID)
	if reqID == "" {
		reqID = uuid.NewString()
	}
	goal, created, err := r.services.EvolutionStore.UpsertGoalFromOrigin(ctx, interaction.EvolutionGoal{
		OriginType:      "user_explicit",
		SpaceID:         actor.SpaceID.String(),
		CharacterID:     execCtx.CharacterID,
		ConversationID:  execCtx.ConversationID,
		SourceRequestID: reqID,
		TargetKind:      targetKind,
		TargetID:        argString(args, "targetId"),
		Objective:       objective,
		Scope:           scope,
	})
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{
		"goal":    goal,
		"goalId":  goal.ID,
		"created": created,
		"status":  string(goal.Status),
	}, nil
}

func (r *serverRSIControlToolRunner) handleRSIGoalControl(ctx context.Context, actor *auth.ActorContext, args map[string]interface{}) (map[string]interface{}, error) {
	if r.services.EvolutionStore == nil {
		return nil, errors.New("evolution store unavailable")
	}
	action := strings.ToLower(argString(args, "action"))
	goalID := argString(args, "goalId")
	switch action {
	case "list":
		goals, err := r.services.EvolutionStore.ListGoals(ctx, actor.SpaceID.String(), "", 50, 0)
		if err != nil {
			return nil, err
		}
		return map[string]interface{}{"action": "list", "goals": goals, "count": len(goals)}, nil
	case "inspect":
		if goalID == "" {
			return nil, errors.New("goalId is required for inspect")
		}
		goal, err := r.services.EvolutionStore.GetGoal(ctx, goalID)
		if err != nil {
			return nil, err
		}
		if goal.SpaceID != "" && goal.SpaceID != actor.SpaceID.String() {
			return nil, errors.New("goal does not belong to authenticated space")
		}
		return map[string]interface{}{"action": "inspect", "goal": goal}, nil
	case "pause", "resume", "cancel":
		if goalID == "" {
			return nil, fmt.Errorf("goalId is required for %s", action)
		}
		goal, err := r.services.EvolutionStore.GetGoal(ctx, goalID)
		if err != nil {
			return nil, err
		}
		if goal.SpaceID != "" && goal.SpaceID != actor.SpaceID.String() {
			return nil, errors.New("goal does not belong to authenticated space")
		}
		expectedRev, ok := argInt64(args, "expectedRevision")
		if !ok {
			expectedRev = goal.Revision
		}
		nextState := interaction.EvolutionProposed
		if action == "pause" {
			nextState = interaction.EvolutionRejected
		} else if action == "cancel" {
			nextState = interaction.EvolutionAbandoned
		}
		updated, err := r.services.EvolutionStore.UpdateGoalStatusCAS(ctx, goalID, expectedRev, nextState)
		if err != nil {
			return nil, err
		}
		return map[string]interface{}{"action": action, "goal": updated}, nil
	default:
		return nil, fmt.Errorf("unsupported rsi goal action: %s", action)
	}
}

func (r *serverRSIControlToolRunner) handleRSIRollback(ctx context.Context, actor *auth.ActorContext, args map[string]interface{}) (map[string]interface{}, error) {
	if r.services.RSIRuntime == nil {
		return nil, errors.New("rsi runtime unavailable")
	}
	targetID := argString(args, "targetId")
	if targetID == "" {
		targetID = rsiProviderDefault
	}
	res, err := r.services.RSIRuntime.RollbackChampion(ctx, RSIRollbackRequest{
		TargetID: targetID,
		Reason:   argString(args, "reason"),
		ActorID:  actor.DeviceID.String(),
	})
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{
		"previousRevision": res.PreviousRevision,
		"championRevision": res.ChampionRevision,
		"restored":         res.Restored,
		"reason":           res.Reason,
	}, nil
}
