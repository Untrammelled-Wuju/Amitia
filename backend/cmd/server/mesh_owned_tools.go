package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/u-ai/backend/internal/agent/tool"
	"github.com/u-ai/backend/internal/auth"
	"github.com/u-ai/backend/internal/chat"
	"github.com/u-ai/backend/internal/devicemesh/business"
	"github.com/u-ai/backend/internal/devicemesh/coordination"
	"github.com/u-ai/backend/internal/devicemesh/gamemode"
	"github.com/u-ai/backend/internal/execution"
	"github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/builtin"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	kernelExecution "github.com/u-ai/backend/internal/extension/kernel/execution"
	"github.com/u-ai/backend/internal/extension/kernel/scope"
	"github.com/u-ai/backend/internal/runtimeidentity"
)

type meshOwnedToolRuntime struct {
	services *AppServices
	native   *chatMultiAgentRuntime
	parentMu sync.Mutex
	inviteMu sync.Mutex
	invites  map[string][]business.GroupInviteProposal
}

type ownedToolResultDocument struct {
	ConversationID string                       `json:"conversationId,omitempty"`
	Scope          coordination.ExecutionScope  `json:"executionScope"`
	Fingerprint    string                       `json:"fingerprint"`
	Result         capability.UnifiedToolResult `json:"result"`
}

func ownedNavigationAllowed(inference business.Inference) bool {
	return !inference.InternalWorker && !inference.ScheduledMessage && !inference.Preview && (inference.Ingress == nil || !inference.Ingress.IsInternal)
}

func ownedToolScope(inference business.Inference, call string) kernel.InvocationScope {
	scope := inference.Scope
	exec := execution.NewExecutionContext(scope.ExecutionID, scope.SpaceID)
	exec.ExecutionID = scope.ExecutionID
	exec.ConversationID = inference.ConversationID
	exec.PrimaryWorkspaceID = inference.PrimaryWorkspaceID
	exec.WorkspaceID = inference.PrimaryWorkspaceID
	exec.WorkspaceBindings = make([]execution.WorkspaceBinding, 0, len(inference.Workspaces))
	for _, workspace := range inference.Workspaces {
		exec.WorkspaceBindings = append(exec.WorkspaceBindings, execution.WorkspaceBinding{ID: workspace.ID, DeviceID: workspace.DeviceID, Name: workspace.Name, Kind: workspace.Kind, RootURI: workspace.RootURI, ReadOnly: workspace.ReadOnly})
		if workspace.ID == inference.PrimaryWorkspaceID {
			exec.Metadata = map[string]any{"workspaceId": workspace.ID, "workspaceDeviceId": workspace.DeviceID, "workspaceName": workspace.Name, "workspaceKind": workspace.Kind, "workspaceRootUri": workspace.RootURI}
		}
	}
	exec.RuntimeTarget = &execution.RuntimeTarget{Placement: "device", SpaceID: runtimeidentity.SpaceID(scope.SpaceID), DeviceID: runtimeidentity.DeviceID(scope.TargetDeviceID)}
	if exec.Metadata == nil {
		exec.Metadata = map[string]any{}
	}
	exec.Metadata["deviceMeshScope"] = scope
	exec.Metadata["ownedDeviceTarget"] = true
	exec.Metadata["projectId"] = inference.ProjectID
	exec.Metadata["workingDirectory"] = inference.WorkingDirectory
	if root := strings.TrimSpace(inference.SandboxRoot); root != "" {
		exec.Sandbox = &execution.SandboxConstraint{Root: root, AllowNetwork: inference.SandboxAllowNetwork}
		exec.Metadata["sandboxRoot"] = root
		exec.Metadata["sandboxAllowNetwork"] = inference.SandboxAllowNetwork
	}
	permissionMode := strings.TrimSpace(inference.PermissionMode)
	if permissionMode == "" {
		permissionMode = "request_approval"
	}
	invocation := kernel.InvocationScope{SpaceID: scope.SpaceID, DeviceID: scope.TargetDeviceID, PrincipalType: "device", CharacterID: scope.RoleID, ConversationID: inference.ConversationID, Channel: "device-mesh", RequestID: scope.RequestID, ToolCallID: call, PermissionMode: permissionMode, Message: inference.Message, Source: "owned", ExecContext: &exec}
	if inference.Ingress != nil {
		invocation.Source, invocation.Channel, invocation.SessionID, invocation.IsInternal = inference.Ingress.Source, inference.Ingress.Channel, inference.Ingress.SessionID, inference.Ingress.IsInternal
	}
	return invocation
}

func (r *meshOwnedToolRuntime) executionScope(ctx context.Context, inference business.Inference, call string) (kernel.InvocationScope, error) {
	scope := ownedToolScope(inference, call)
	if r == nil || r.services == nil || r.services.GameMode == nil || scope.ExecContext == nil {
		return scope, nil
	}
	session, err := r.services.GameMode.Get(ctx, inference.Scope.SpaceID)
	if err != nil {
		return scope, fmt.Errorf("read game mode for owned tool scope: %w", err)
	}
	if session.DeviceID == "" || (session.State != gamemode.StateActive && session.State != gamemode.StatePaused) {
		return scope, nil
	}
	scope.ExecContext.Metadata["gameHostDeviceId"] = session.DeviceID
	return scope, nil
}

func (r *meshOwnedToolRuntime) definition(ctx context.Context, inference business.Inference, name string) (capability.ToolDefinition, error) {
	if err := coordination.ValidateCurrent(ctx); err != nil {
		return capability.ToolDefinition{}, err
	}
	if r.services == nil || r.services.DeviceMesh == nil || r.services.KernelContainer == nil || r.services.KernelContainer.ToolRegistry == nil || r.services.KernelContainer.ToolFacade == nil {
		return capability.ToolDefinition{}, errors.New("Core 能力调用端口未就绪")
	}
	mesh := r.services.DeviceMesh
	if err := mesh.Coordination.Validate(ctx, inference.Scope); err != nil {
		return capability.ToolDefinition{}, err
	}
	if err := coordination.ValidateRoleRevision(ctx, mesh, inference.Scope); err != nil {
		return capability.ToolDefinition{}, err
	}
	definition, ok := r.services.KernelContainer.ToolRegistry.GetByModelName(ctx, name)
	if !ok || !definition.Enabled || definition.Internal {
		return capability.ToolDefinition{}, errors.New("能力不存在、未启用或不允许模型调用")
	}
	return r.authorizeDefinition(ctx, inference, definition)
}

func (r *meshOwnedToolRuntime) authorizeDefinition(ctx context.Context, inference business.Inference, definition capability.ToolDefinition) (capability.ToolDefinition, error) {
	if err := coordination.ValidateCurrent(ctx); err != nil {
		return capability.ToolDefinition{}, err
	}
	mesh := r.services.DeviceMesh
	if err := mesh.Coordination.Validate(ctx, inference.Scope); err != nil {
		return capability.ToolDefinition{}, err
	}
	if err := coordination.ValidateRoleRevision(ctx, mesh, inference.Scope); err != nil {
		return capability.ToolDefinition{}, err
	}
	if !definition.Enabled {
		return capability.ToolDefinition{}, errors.New("能力未启用")
	}
	if definition.Source == capability.ToolSourcePlugin && strings.TrimSpace(definition.ExtensionID) != "" {
		if err := r.authorizeExtensionTool(ctx, inference, definition); err != nil {
			return capability.ToolDefinition{}, err
		}
	}
	capabilityID := string(definition.CapabilityID)
	if capabilityID == "" {
		capabilityID = definition.ID
	}
	if err := mesh.Coordination.RequireCapability(ctx, inference.Scope.SpaceID, inference.Scope.InitiatorDeviceID, inference.Scope.TargetDeviceID, capabilityID); err != nil {
		return capability.ToolDefinition{}, err
	}
	if definition.Runtime.RuntimeType == capability.RuntimeTypeGameHost {
		session, err := r.services.GameMode.Get(ctx, inference.Scope.SpaceID)
		if err != nil {
			return capability.ToolDefinition{}, err
		}
		if session.DeviceID != "" && (session.State == gamemode.StateActive || session.State == gamemode.StatePaused) {
			if err := mesh.Coordination.RequireCapability(ctx, inference.Scope.SpaceID, inference.Scope.InitiatorDeviceID, session.DeviceID, "game.execute"); err != nil {
				return capability.ToolDefinition{}, fmt.Errorf("game host device %s: %w", session.DeviceID, err)
			}
		}
	}
	if !inference.Scope.Coordinated && (definition.Runtime.RuntimeType == capability.RuntimeTypeInternal || definition.Runtime.RuntimeType == capability.RuntimeTypeTask || definition.Runtime.RuntimeType == capability.RuntimeTypeWorkflow) {
		aware, _ := definition.Metadata["deviceMeshOwnershipAware"].(bool)
		if !aware {
			return capability.ToolDefinition{}, errors.New("该能力尚未适配设备数据归属，拒绝向 Core 的本地数据写入")
		}
	}
	return definition, nil
}

// authorizeExtensionTool 是普通聊天对插件贡献工具的最小授权门禁：扩展 scope
// 必须由既有 ScopeManager 判定允许，且能力必须有已注册、可执行的提供者实例。
// 不满足时按契约拒绝并保留原因，绝不静默降级为「已发现但不可用」。
func (r *meshOwnedToolRuntime) authorizeExtensionTool(ctx context.Context, inference business.Inference, definition capability.ToolDefinition) error {
	container := r.services.KernelContainer
	if container == nil {
		return errors.New("Core 能力调用端口未就绪")
	}
	if container.ScopeManager != nil {
		decision := container.ScopeManager.Evaluate(ctx, scope.ScopeEvaluationRequest{
			SubjectType:    scope.SubjectTool,
			SubjectID:      definition.ID,
			CharacterID:    inference.Scope.RoleID,
			ConversationID: inference.ConversationID,
			ExtensionID:    definition.ExtensionID,
			ModuleID:       definition.ModuleID,
		})
		if !decision.Allowed {
			return fmt.Errorf("能力 %s（扩展 %s）未通过 scope 授权：%s", definition.ID, definition.ExtensionID, describeScopeReasons(decision.Reasons))
		}
	}
	if definition.Runtime.RuntimeType == capability.RuntimeTypeGameHost {
		return nil
	}
	if container.CapabilityProviders != nil && strings.TrimSpace(string(definition.CapabilityID)) != "" {
		if instances := container.CapabilityProviders.ListExecutableInstances(definition.CapabilityID); len(instances) == 0 {
			return fmt.Errorf("能力 %s（扩展 %s）无已注册且可执行的提供者：扩展未安装或运行时不可用", definition.ID, definition.ExtensionID)
		}
	}
	return nil
}

func describeScopeReasons(reasons []scope.ScopeReason) string {
	if len(reasons) == 0 {
		return "无匹配的 scope 绑定"
	}
	parts := make([]string, 0, len(reasons))
	for _, reason := range reasons {
		text := reason.Code
		if strings.TrimSpace(reason.Description) != "" {
			text += "：" + reason.Description
		}
		parts = append(parts, text)
	}
	return strings.Join(parts, "；")
}

func (r *meshOwnedToolRuntime) Tools(ctx context.Context, inference business.Inference) ([]tool.Tool, error) {
	if r.services == nil || r.services.KernelContainer == nil || r.services.KernelContainer.ToolFacade == nil {
		return nil, errors.New("Core 能力调用端口未就绪")
	}
	invocationScope, err := r.executionScope(ctx, inference, "")
	if err != nil {
		return nil, err
	}
	available, err := r.services.KernelContainer.ToolFacade.ModelToolsForTask(ctx, invocationScope, buildOwnedToolQuery(inference), 8192, 0)
	if err != nil {
		return nil, err
	}
	allowed := make([]tool.Tool, 0, len(available)+8)
	seen := make(map[string]bool, len(available)+8)
	appendIfAuthorized := func(definition tool.Tool) {
		name := strings.TrimSpace(definition.Function.Name)
		if name == "" || seen[name] {
			return
		}
		if name == builtin.UIAgentNavigationToolName && !ownedNavigationAllowed(inference) {
			return
		}
		authorized, authErr := r.definition(ctx, inference, name)
		if authErr == nil && workerToolAllowed(inference.WorkerRole, authorized) {
			allowed = append(allowed, definition)
			seen[name] = true
		}
	}
	appendByName := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			return
		}
		definition, ok := r.services.KernelContainer.ToolFacade.ModelToolByName(ctx, invocationScope, name)
		if ok {
			appendIfAuthorized(definition)
		}
	}
	for _, definition := range available {
		appendIfAuthorized(definition)
	}
	for _, pinned := range []string{
		builtin.CapabilityDiscoverToolName,
		builtin.UIAgentAppearanceToolName,
		builtin.UIAgentNavigationToolName,
	} {
		appendByName(pinned)
	}
	if !seen[RSIControlCapabilitiesToolName] {
		allowed = append(allowed, rsiControlCapabilitiesToolDefinition())
		seen[RSIControlCapabilitiesToolName] = true
	}
	for _, sessionTool := range ownedSessionActiveToolNames(inference, 12) {
		appendByName(sessionTool)
	}
	for _, definition := range allowed {
		if isChatMultiAgentTool(definition.Function.Name) || definition.Function.Name == chatAttachmentReadTool || definition.Function.Name == chatAttachmentExtractTool {
			return nil, errors.New("原生任务工具名称与已注册能力冲突")
		}
	}
	if r.services.DeviceMesh != nil && inference.ConversationID != "" {
		allowed = append(allowed, chatAttachmentToolDefinition(), chatAttachmentExtractToolDefinition())
	}
	if r.native != nil {
		allowed = append(allowed, r.native.ModelTools(ctx, r.nativeScope(ctx, inference))...)
	}
	if inference.Group != nil && inference.Group.State.Settings.AllowCharacterMentions && len(inference.Group.State.Members) > 1 {
		allowed = append(allowed, tool.Tool{Type: "function", Function: tool.Function{Name: business.GroupInviteReplyTool, Description: "邀请当前群聊中的另一位有效角色查看已保存的公开回复并接话。仅能邀请已有成员，不能邀请群外角色或修改群设置。", Parameters: tool.Parameters{Type: "object", Properties: map[string]tool.Property{"memberId": {Type: "string", Description: "当前群成员列表中要邀请的成员编号"}}, Required: []string{"memberId"}}}})
	}
	return allowed, nil
}

func buildOwnedToolQuery(inference business.Inference) string {
	current := strings.TrimSpace(inference.Message)
	if current == "" {
		return ""
	}
	recent := make([]string, 0, 2)
	for _, row := range inference.Snapshot.Resources {
		if row.Deleted || row.Kind != "message" {
			continue
		}
		var message struct {
			Role           string `json:"role"`
			Content        string `json:"content"`
			ConversationID string `json:"conversationId"`
		}
		if json.Unmarshal(row.Body, &message) != nil || message.Role != "user" {
			continue
		}
		if inference.ConversationID != "" && message.ConversationID != "" && message.ConversationID != inference.ConversationID {
			continue
		}
		content := strings.TrimSpace(message.Content)
		if content == "" || content == current {
			continue
		}
		recent = append(recent, content)
	}
	if len(recent) > 2 {
		recent = recent[len(recent)-2:]
	}
	parts := append([]string{current}, recent...)
	combined := strings.Join(parts, " ")
	runes := []rune(combined)
	if len(runes) > 600 {
		return string(runes[:600])
	}
	return combined
}

func ownedSessionActiveToolNames(inference business.Inference, limit int) []string {
	if limit <= 0 {
		return nil
	}
	records := make([]business.OwnedToolExecutionRecord, 0)
	if inference.HistoricalSnapshot != nil {
		records = append(records, business.OwnedCheckpointToolExecutions(inference.HistoricalSnapshot.Resources, inference.ConversationID)...)
	}
	records = append(records, business.OwnedCheckpointToolExecutions(inference.Snapshot.Resources, inference.ConversationID)...)
	if len(records) == 0 {
		return nil
	}
	seen := make(map[string]bool, limit)
	names := make([]string, 0, limit)
	for i := len(records) - 1; i >= 0 && len(names) < limit; i-- {
		name := strings.TrimSpace(records[i].ToolName)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		names = append(names, name)
	}
	return names
}

func (r *meshOwnedToolRuntime) Execute(ctx context.Context, inference business.Inference, call, name string, input json.RawMessage) (output chat.ToolResult, executionErr error) {
	startedAt := time.Now()
	if err := emitOwnedToolEvent(inference, "tool-started", call, name, input, chat.ToolResult{}, nil, startedAt); err != nil {
		return chat.ToolResult{}, err
	}
	defer func() {
		elapsed := time.Since(startedAt).Milliseconds()
		if elapsed < 1 {
			elapsed = 1
		}
		if output.DurationMS < elapsed {
			output.DurationMS = elapsed
		}
		if err := emitOwnedToolEvent(inference, "tool-completed", call, name, input, output, executionErr, startedAt); err != nil {
			executionErr = errors.Join(executionErr, err)
		}
	}()
	if name == builtin.UIAgentNavigationToolName && !ownedNavigationAllowed(inference) {
		return chat.ToolResult{}, errors.New("ui navigation requires a foreground user conversation")
	}
	if name == RSIControlCapabilitiesToolName {
		return r.executeRSICapabilities(ctx, input)
	}
	if name == business.GroupInviteReplyTool {
		return r.executeGroupInvite(inference, call, input)
	}
	if name == chatAttachmentReadTool {
		return r.readChatAttachment(ctx, inference, input)
	}
	if name == chatAttachmentExtractTool {
		return r.extractChatAttachment(ctx, inference, input)
	}
	if isChatMultiAgentTool(name) || isAgentRunMessageTool(name) {
		if r.native == nil || (inference.InternalWorker && isChatMultiAgentTool(name)) {
			return chat.ToolResult{}, coordination.ErrWrongOwner
		}
		if err := r.services.OwnedBusiness.WithExecutionScope(ctx, inference.Scope, func(context.Context) error { return nil }); err != nil {
			return chat.ToolResult{}, err
		}
		result := r.native.Execute(ctx, name, input, r.nativeScope(ctx, inference))
		if result.Error == nil && inference.Emit != nil {
			var task business.TaskEvent
			if json.Unmarshal(result.Output, &task) == nil && task.CoordinationID != "" {
				if err := inference.Emit(business.Event{Type: "task", Task: &task, Round: inference.Round}); err != nil {
					return result, err
				}
			}
		}
		return result, nil
	}
	definition, err := r.definition(ctx, inference, name)
	if err != nil {
		return chat.ToolResult{}, err
	}
	return r.executeDefinition(ctx, inference, call, input, definition)
}

func (r *meshOwnedToolRuntime) executeGroupInvite(inference business.Inference, call string, input json.RawMessage) (chat.ToolResult, error) {
	if inference.Group == nil || !inference.Group.State.Settings.AllowCharacterMentions {
		return chat.ToolResult{}, errors.New("当前会话未允许角色互相邀请")
	}
	var payload struct {
		MemberID string `json:"memberId"`
	}
	if json.Unmarshal(input, &payload) != nil || strings.TrimSpace(payload.MemberID) == "" {
		result := chat.ToolResult{Status: "FAILED", Error: &chat.ToolError{Code: "INVALID_ARGUMENTS", Message: "成员编号无效"}, VisibleText: "邀请失败：成员编号无效"}
		encoded, _ := json.Marshal(map[string]any{"status": "rejected", "message": "成员编号无效"})
		result.Output = encoded
		return result, nil
	}
	member, ok := inference.Group.State.MemberByID(strings.TrimSpace(payload.MemberID))
	if !ok || member.CharacterID == inference.Scope.RoleID {
		result := chat.ToolResult{Status: "FAILED", Error: &chat.ToolError{Code: "GROUP_TARGET_INVALID", Message: "目标不是有效群成员"}, VisibleText: "邀请失败：目标不是有效群成员"}
		encoded, _ := json.Marshal(map[string]any{"status": "rejected", "message": "目标不是有效群成员"})
		result.Output = encoded
		return result, nil
	}
	proposal := business.GroupInviteProposal{InvitationID: call, TargetMemberID: member.MemberID, TargetCharacterID: member.CharacterID, TargetCharacterName: member.CharacterName}
	r.inviteMu.Lock()
	if r.invites == nil {
		r.invites = make(map[string][]business.GroupInviteProposal)
	}
	current := r.invites[inference.Scope.ExecutionID]
	for _, existing := range current {
		if existing.TargetMemberID == proposal.TargetMemberID {
			r.inviteMu.Unlock()
			encoded, _ := json.Marshal(map[string]any{"status": business.GroupInvitationAccepted, "memberId": member.MemberID, "characterId": member.CharacterID, "characterName": member.CharacterName})
			return chat.ToolResult{Status: "SUCCESS", Output: encoded, VisibleText: "已邀请" + member.CharacterName + "接话"}, nil
		}
	}
	if len(current) >= 3 {
		r.inviteMu.Unlock()
		result := chat.ToolResult{Status: "FAILED", Error: &chat.ToolError{Code: "GROUP_INVITE_LIMIT", Message: "单次回复最多邀请 3 位角色"}, VisibleText: "邀请失败：单次回复最多邀请 3 位角色"}
		encoded, _ := json.Marshal(map[string]any{"status": "rejected", "message": "单次回复最多邀请 3 位角色"})
		result.Output = encoded
		return result, nil
	}
	r.invites[inference.Scope.ExecutionID] = append(current, proposal)
	if len(r.invites) > 256 {
		for key := range r.invites {
			if key != inference.Scope.ExecutionID {
				delete(r.invites, key)
				break
			}
		}
	}
	r.inviteMu.Unlock()
	encoded, _ := json.Marshal(map[string]any{"status": business.GroupInvitationAccepted, "memberId": member.MemberID, "characterId": member.CharacterID, "characterName": member.CharacterName})
	return chat.ToolResult{Status: "SUCCESS", Output: encoded, VisibleText: "已邀请" + member.CharacterName + "接话"}, nil
}

func (r *meshOwnedToolRuntime) takeGroupInvites(executionID string) []business.GroupInviteProposal {
	r.inviteMu.Lock()
	defer r.inviteMu.Unlock()
	proposals := append([]business.GroupInviteProposal(nil), r.invites[executionID]...)
	delete(r.invites, executionID)
	return proposals
}

func emitOwnedToolEvent(inference business.Inference, eventType, call, name string, input json.RawMessage, result chat.ToolResult, executionErr error, startedAt time.Time) error {
	if inference.Emit == nil {
		return nil
	}
	content := result.VisibleText
	if len(result.Output) > 0 {
		content = string(result.Output)
	}
	durationMS := result.DurationMS
	if eventType == "tool-completed" && !startedAt.IsZero() {
		elapsed := time.Since(startedAt).Milliseconds()
		if elapsed < 1 {
			elapsed = 1
		}
		if durationMS < elapsed {
			durationMS = elapsed
		}
	}
	payload := map[string]any{"toolCallId": call, "toolName": name, "arguments": string(input), "result": content, "durationMs": durationMS, "status": result.Status, "forceVoice": result.ForceVoice}
	if !startedAt.IsZero() {
		payload["startedAt"] = startedAt.UTC().Format(time.RFC3339Nano)
	}
	if result.Error != nil {
		payload["errorCode"], payload["error"] = result.Error.Code, result.Error.Message
	}
	if eventType == "tool-completed" && result.Error == nil && result.Status != "" && !strings.EqualFold(result.Status, "SUCCESS") && !strings.EqualFold(result.Status, "SUCCEEDED") {
		payload["errorCode"] = "TOOL_" + strings.ToUpper(result.Status)
		payload["error"] = "工具未成功完成"
	}
	if executionErr != nil {
		originalError := executionErr.Error()
		payload["error"] = originalError
		payload["errorDetail"] = originalError
		if result.Error == nil {
			payload["errorCode"] = "TOOL_EXECUTION_FAILED"
		} else if _, ok := payload["errorCode"]; !ok {
			payload["errorCode"] = result.Error.Code
		}
		if strings.TrimSpace(content) == "" {
			content = originalError
			payload["result"] = content
		}
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	return inference.Emit(business.Event{
		Type:     eventType,
		Progress: encoded,
		Round:    inference.Round,
	})
}

func (r *meshOwnedToolRuntime) executeDefinition(ctx context.Context, inference business.Inference, call string, input json.RawMessage, definition capability.ToolDefinition) (chat.ToolResult, error) {
	digest := sha256.Sum256([]byte(inference.Scope.CoreID + "\x00" + inference.Scope.ExecutionID + "\x00" + call))
	key := "owned/" + hex.EncodeToString(digest[:])
	fingerprint := kernelExecution.BuildRequestFingerprintSHA(input, definition.ToolVersion, 0)
	if !inference.Scope.Coordinated {
		resource, err := r.services.DeviceMesh.Resource(ctx, inference.Scope, "tool-result", key)
		if err != nil {
			return chat.ToolResult{}, err
		}
		if resource != nil {
			var saved ownedToolResultDocument
			if resource.Deleted || resource.OwnerID != inference.Scope.ResourceOwnerID || resource.RoleID != inference.Scope.RoleID || json.Unmarshal(resource.Body, &saved) != nil || saved.Fingerprint != fingerprint || saved.Scope != inference.Scope {
				return chat.ToolResult{}, coordination.ErrRequestConflict
			}
			return kernelToolResultToChat(kernel.ToolDispatchResultFromUnified(saved.Result)), nil
		}
		ctx = kernelExecution.WithOwnedToolResultStore(ctx, func(current context.Context, result capability.UnifiedToolResult) (kernelExecution.OwnedToolResultReference, error) {
			return r.saveOwnedToolResult(current, inference.Scope, key, fingerprint, result, inference.ConversationID)
		})
	}
	ctx = kernel.WithValidatedConversationAuthority(
		ctx,
		inference.ConversationID,
		inference.Scope.SpaceID,
		inference.Scope.RoleID,
		inference.Scope.ResourceOwnerID,
		inference.Scope.CoreID,
	)
	invocationScope, err := r.executionScope(ctx, inference, call)
	if err != nil {
		return chat.ToolResult{}, err
	}
	result, _, executionErr := r.services.KernelContainer.ToolFacade.ExecuteModelToolStream(ctx, definition.ID, input, invocationScope, key, ownedToolProgressSink{inference: inference, call: call, name: definition.ModelName})
	if executionErr != nil {
		return chat.ToolResult{}, executionErr
	}
	if result.Error != nil && result.Error.Code == "TOOL_NOT_FOUND" {
		return chat.ToolResult{}, errors.New("Core 无法解析所选能力，未执行替代能力")
	}
	if err := r.services.DeviceMesh.Coordination.Validate(ctx, inference.Scope); err != nil {
		return chat.ToolResult{}, err
	}
	if err := coordination.ValidateRoleRevision(ctx, r.services.DeviceMesh, inference.Scope); err != nil {
		return chat.ToolResult{}, err
	}
	var reference kernelExecution.OwnedToolResultReference
	if json.Unmarshal(result.Output, &reference) == nil && reference.OwnedToolResult {
		if inference.Scope.Coordinated || reference.OwnerID != inference.Scope.ResourceOwnerID || reference.ResourceID != key {
			return chat.ToolResult{}, coordination.ErrWrongOwner
		}
		resource, err := r.services.DeviceMesh.Resource(ctx, inference.Scope, "tool-result", key)
		if err != nil {
			return chat.ToolResult{}, err
		}
		if resource == nil || resource.Deleted || resource.OwnerID != reference.OwnerID || resource.RoleID != inference.Scope.RoleID {
			return chat.ToolResult{}, coordination.ErrWrongOwner
		}
		hash := sha256.Sum256(resource.Body)
		var saved ownedToolResultDocument
		if hex.EncodeToString(hash[:]) != reference.SHA256 || json.Unmarshal(resource.Body, &saved) != nil || saved.Scope != inference.Scope || saved.Fingerprint != fingerprint {
			return chat.ToolResult{}, errors.New("设备工具结果完整性校验失败")
		}
		result = kernel.ToolDispatchResultFromUnified(saved.Result)
	}
	return kernelToolResultToChat(result), nil
}

func (r *meshOwnedToolRuntime) saveOwnedToolResult(ctx context.Context, scope coordination.ExecutionScope, id, fingerprint string, result capability.UnifiedToolResult, conversation ...string) (kernelExecution.OwnedToolResultReference, error) {
	conversationID := ""
	if len(conversation) > 0 {
		conversationID = conversation[0]
	}
	encoded, err := json.Marshal(ownedToolResultDocument{Scope: scope, Fingerprint: fingerprint, Result: result, ConversationID: conversationID})
	if err != nil {
		return kernelExecution.OwnedToolResultReference{}, err
	}
	scope.RequestID = id + "/result"
	dependencies, err := coordination.CommitDependencies(ctx)
	if err != nil {
		return kernelExecution.OwnedToolResultReference{}, err
	}
	commit := coordination.Commit{Scope: scope, LeaseProof: coordination.CommitLease(ctx), Dependencies: dependencies, Mutations: []coordination.Mutation{{Kind: "tool-result", ID: id, RoleID: scope.RoleID, Body: encoded}}}
	ack, err := r.services.DeviceMesh.Commit(ctx, commit)
	if err != nil {
		if errors.Is(err, coordination.ErrRequestConflict) || errors.Is(err, coordination.ErrResourceVersion) || errors.Is(err, coordination.ErrWrongOwner) || errors.Is(err, coordination.ErrScopeExpired) || errors.Is(err, coordination.ErrRoleRequired) {
			return kernelExecution.OwnedToolResultReference{}, err
		}
		if queueErr := r.services.DeviceMesh.Coordination.Enqueue(ctx, commit); queueErr != nil {
			return kernelExecution.OwnedToolResultReference{}, errors.Join(err, queueErr)
		}
		return kernelExecution.OwnedToolResultReference{}, err
	}
	if ack.OwnerID != scope.ResourceOwnerID || ack.RequestID != scope.RequestID || ack.Versions["tool-result/"+id] != 1 {
		return kernelExecution.OwnedToolResultReference{}, errors.New("工具结果所有者尚未确认保存")
	}
	digest := sha256.Sum256(encoded)
	return kernelExecution.OwnedToolResultReference{OwnedToolResult: true, OwnerID: ack.OwnerID, ResourceID: id, SHA256: hex.EncodeToString(digest[:])}, nil
}

var _ chat.OwnedToolRuntime = (*meshOwnedToolRuntime)(nil)

func rsiControlCapabilitiesToolDefinition() tool.Tool {
	return tool.Tool{Type: "function", Function: tool.Function{
		Name:        RSIControlCapabilitiesToolName,
		Description: "Discover the real controllable capabilities of this space: settings, pages, plugins, devices and feature contracts. Every entry names its authoritative owner, whether it is read-only browsing or has side effects, and which actions are executable now. 发现本空间可控制的设置、页面、插件、设备与功能开关；默认 dry-run，只读浏览，不产生副作用。",
		Parameters: tool.Parameters{Type: "object", Properties: map[string]tool.Property{
			"query":  {Type: "string", Description: "Search keywords matched against real capability names, identifiers and descriptions; empty lists all (bounded by limit)"},
			"kinds":  {Type: "array", Items: &tool.Property{Type: "string"}, Description: "Optional filter: setting, page, plugin, device, feature"},
			"dryRun": {Type: "boolean", Description: "When true (default) only read-only browse actions are returned; when false side-effect actions appear with executable/approval requirements"},
			"limit":  {Type: "integer", Description: "Maximum entries to return (1-200, default 50)"},
		}},
	}}
}

func (r *meshOwnedToolRuntime) executeRSICapabilities(ctx context.Context, input json.RawMessage) (chat.ToolResult, error) {
	if r == nil || r.services == nil {
		return chat.ToolResult{}, errors.New("rsi capabilities runtime unavailable")
	}
	actor, ok := auth.FromContext(ctx)
	if !ok || actor == nil || actor.SpaceID.String() == "" {
		return chat.ToolResult{}, errors.New("rsi capabilities require authenticated owner context")
	}
	var payload struct {
		Query  string   `json:"query"`
		Kinds  []string `json:"kinds"`
		DryRun *bool    `json:"dryRun"`
		Limit  *int64   `json:"limit"`
	}
	if len(input) > 0 {
		if err := json.Unmarshal(input, &payload); err != nil {
			return chat.ToolResult{}, fmt.Errorf("decode rsi capabilities request: %w", err)
		}
	}
	args := map[string]any{"query": payload.Query}
	if len(payload.Kinds) > 0 {
		args["kinds"] = payload.Kinds
	}
	if payload.DryRun != nil {
		args["dryRun"] = *payload.DryRun
	}
	if payload.Limit != nil {
		args["limit"] = *payload.Limit
	}
	discovery, err := newServerRSIControlToolRunner(r.services, r.services.LocalSpaceID).DiscoverRSIControlCapabilities(ctx, actor, args)
	if err != nil {
		return chat.ToolResult{}, err
	}
	encoded, err := json.Marshal(discovery)
	if err != nil {
		return chat.ToolResult{}, fmt.Errorf("encode rsi capabilities result: %w", err)
	}
	return chat.ToolResult{Status: "SUCCESS", Output: encoded}, nil
}
