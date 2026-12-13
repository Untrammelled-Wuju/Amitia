package business

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/u-ai/backend/internal/devicemesh/coordination"
)

type ScheduledMessage struct {
	MessageID      string                      `json:"messageId"`
	ConversationID string                      `json:"conversationId"`
	Content        string                      `json:"content"`
	Saved          bool                        `json:"saved"`
	Scope          coordination.ExecutionScope `json:"executionScope"`
}

func sameScheduledOwner(saved, current coordination.ExecutionScope) bool {
	return saved.SpaceID == current.SpaceID && saved.InitiatorDeviceID == current.InitiatorDeviceID && saved.TargetDeviceID == current.TargetDeviceID && saved.CoreID == current.CoreID && saved.RoleID == current.RoleID && saved.ResourceOwnerID == current.ResourceOwnerID && saved.RoleOwnerID == current.RoleOwnerID && saved.Coordinated == current.Coordinated
}

func sameScheduledOwnerExceptSender(saved, current coordination.ExecutionScope) bool {
	return saved.SpaceID == current.SpaceID && saved.InitiatorDeviceID == current.InitiatorDeviceID && saved.TargetDeviceID == current.TargetDeviceID && saved.CoreID == current.CoreID && saved.ResourceOwnerID == current.ResourceOwnerID && saved.RoleOwnerID == current.RoleOwnerID && saved.Coordinated == current.Coordinated
}

func selectDefaultScheduledRole(roles []coordination.Role) (coordination.Role, error) {
	matches := make([]coordination.Role, 0, 1)
	for _, role := range roles {
		if role.Disabled || !role.IsDefault {
			continue
		}
		matches = append(matches, role)
	}
	if len(matches) == 0 {
		return coordination.Role{}, errors.New("未配置有效默认角色，无法确定发送者")
	}
	if len(matches) > 1 {
		return coordination.Role{}, errors.New("默认角色不唯一，无法确定发送者")
	}
	return matches[0], nil
}

func (e *Engine) resolveTrustedDefaultRole(ctx context.Context, request Request) (coordination.Role, error) {
	target := request.TargetDeviceID
	if target == "" {
		target = request.DeviceID
	}
	roleOwner := request.RoleOwnerID
	if roleOwner == "" {
		roleOwner = request.CoreID
	}
	lookupCtx, scope, finish, err := e.coordination.BeginWithOwners(ctx, request.SpaceID, request.DeviceID, target, request.CoreID, "", request.RequestID, request.ResourceOwnerID, roleOwner)
	if err != nil {
		return coordination.Role{}, err
	}
	defer finish()
	roles, err := e.data.Roles(lookupCtx, scope)
	if err != nil {
		return coordination.Role{}, err
	}
	return selectDefaultScheduledRole(roles)
}

func findScheduledCheckpoint(ctx context.Context, port coordination.ResourcePort, scope coordination.ExecutionScope, roles []coordination.Role, checkpointID string) (*coordination.Resource, error) {
	candidates := make([]coordination.Role, 0, len(roles)+1)
	if strings.TrimSpace(scope.RoleID) != "" {
		candidates = append(candidates, coordination.Role{ID: scope.RoleID, Revision: scope.RoleRevision})
	}
	for _, role := range roles {
		if role.Disabled || role.ID == "" || role.ID == scope.RoleID {
			continue
		}
		candidates = append(candidates, role)
	}
	seen := map[string]bool{}
	existsForOtherSender := false
	for _, candidate := range candidates {
		if seen[candidate.ID] {
			continue
		}
		seen[candidate.ID] = true
		probe := scope
		probe.RoleID = candidate.ID
		probe.RoleRevision = candidate.Revision
		resource, err := port.Resource(ctx, probe, "checkpoint", checkpointID)
		if err != nil {
			if errors.Is(err, coordination.ErrWrongOwner) {
				existsForOtherSender = true
				continue
			}
			return nil, err
		}
		if resource != nil {
			return resource, nil
		}
	}
	if existsForOtherSender {
		return nil, ErrUncertainExecution
	}
	return nil, nil
}

func (e *Engine) AuthorizeScheduledMessage(ctx context.Context, request Request, binding json.RawMessage) (coordination.ExecutionScope, error) {
	if strings.TrimSpace(request.RoleID) == "" {
		role, err := e.resolveTrustedDefaultRole(ctx, request)
		if err != nil {
			return coordination.ExecutionScope{}, err
		}
		request.RoleID = role.ID
	}
	ctx, scope, finish, err := e.continuityAuthority(ctx, request)
	if err != nil {
		return scope, err
	}
	defer finish()
	if len(binding) > 0 {
		var saved coordination.ExecutionScope
		if err := json.Unmarshal(binding, &saved); err != nil {
			return scope, err
		}
		if saved.SpaceID != scope.SpaceID || saved.CoreID != scope.CoreID || saved.ResourceOwnerID != scope.ResourceOwnerID || saved.RoleOwnerID != scope.RoleOwnerID || saved.RoleID != scope.RoleID || saved.Coordinated != scope.Coordinated {
			return scope, coordination.ErrWrongOwner
		}
	}
	if request.ConversationID != "" {
		port, ok := e.data.(coordination.ResourcePort)
		if !ok {
			return scope, errors.New("日程对话数据端口未接通")
		}
		resource, err := port.Resource(ctx, scope, "conversation", request.ConversationID)
		if err != nil {
			return scope, err
		}
		if resource == nil {
			return scope, errors.New("来源对话不存在")
		}
		if resource.Deleted || resource.OwnerID != scope.ResourceOwnerID || resource.RoleID != scope.RoleID {
			return scope, coordination.ErrWrongOwner
		}
	}
	return scope, nil
}

func validateScheduledOwner(binding json.RawMessage, scope coordination.ExecutionScope) error {
	if len(binding) == 0 {
		return nil
	}
	var saved coordination.ExecutionScope
	if err := json.Unmarshal(binding, &saved); err != nil {
		return err
	}
	if !sameScheduledOwner(saved, scope) {
		return coordination.ErrWrongOwner
	}
	return nil
}

func validateScheduledOwnerExceptSender(binding json.RawMessage, scope coordination.ExecutionScope) error {
	if len(binding) == 0 {
		return nil
	}
	var saved coordination.ExecutionScope
	if err := json.Unmarshal(binding, &saved); err != nil {
		return err
	}
	if !sameScheduledOwnerExceptSender(saved, scope) {
		return coordination.ErrWrongOwner
	}
	return nil
}

type ScheduledCommitFence func(context.Context, func(context.Context) error) error

func (e *Engine) SendScheduledMessage(ctx context.Context, request Request, binding json.RawMessage, title, source string, fences ...ScheduledCommitFence) (ScheduledMessage, error) {
	if request.RequestID == "" || strings.TrimSpace(request.Message) == "" {
		return ScheduledMessage{}, errors.New("任务编号和内容不能为空")
	}
	defaultSender := strings.TrimSpace(request.RoleID) == ""
	var saved coordination.ExecutionScope
	hasBinding := false
	if len(binding) > 0 {
		if err := json.Unmarshal(binding, &saved); err != nil {
			return ScheduledMessage{}, err
		}
		hasBinding = true
	}
	lookupRequest := request
	if defaultSender && hasBinding && strings.TrimSpace(saved.RoleID) != "" {
		lookupRequest.RoleID = saved.RoleID
	}
	request.ConversationID = uuid.NewSHA1(uuid.NameSpaceOID, []byte(request.SpaceID+"\x00"+request.DeviceID+"\x00"+request.RequestID+"/conversation")).String()
	unlock := e.lock(request.SpaceID + "\x00" + request.DeviceID + "\x00" + request.ConversationID)
	defer unlock()
	port, ok := e.data.(coordination.ResourcePort)
	if !ok {
		return ScheduledMessage{}, errors.New("任务消息数据端口未接通")
	}
	runCtx, scope, finish, err := e.continuityAuthority(ctx, lookupRequest)
	if err != nil && defaultSender {
		role, resolveErr := e.resolveTrustedDefaultRole(ctx, request)
		if resolveErr != nil {
			return ScheduledMessage{}, err
		}
		lookupRequest.RoleID = role.ID
		runCtx, scope, finish, err = e.continuityAuthority(ctx, lookupRequest)
	}
	if err != nil {
		return ScheduledMessage{}, err
	}
	defer func() { finish() }()
	checkpointID := "scheduled/" + request.RequestID
	var previous *coordination.Resource
	if defaultSender {
		roles, rolesErr := e.data.Roles(runCtx, scope)
		if rolesErr != nil {
			return ScheduledMessage{}, rolesErr
		}
		previous, err = findScheduledCheckpoint(runCtx, port, scope, roles, checkpointID)
		if err != nil {
			return ScheduledMessage{}, err
		}
		if previous == nil {
			role, selectErr := selectDefaultScheduledRole(roles)
			if selectErr != nil {
				return ScheduledMessage{}, selectErr
			}
			if role.ID != scope.RoleID || role.Revision != scope.RoleRevision {
				finish()
				request.RoleID = role.ID
				runCtx, scope, finish, err = e.continuityAuthority(ctx, request)
				if err != nil {
					return ScheduledMessage{}, err
				}
			}
		}
	} else {
		previous, err = port.Resource(runCtx, scope, "checkpoint", checkpointID)
		if err != nil {
			return ScheduledMessage{}, err
		}
	}
	if previous != nil {
		var result ScheduledMessage
		if err := json.Unmarshal(previous.Body, &result); err != nil {
			return ScheduledMessage{}, err
		}
		if previous.Deleted || !result.Saved || result.ConversationID != request.ConversationID {
			return ScheduledMessage{}, ErrUncertainExecution
		}
		if len(fences) > 0 && fences[0] != nil {
			if err := coordination.CommitCurrentContext(runCtx, func(guarded context.Context) error {
				return fences[0](guarded, func(context.Context) error { return nil })
			}); err != nil {
				return ScheduledMessage{}, err
			}
		}
		return result, nil
	}
	if defaultSender {
		if err := validateScheduledOwnerExceptSender(binding, scope); err != nil {
			return ScheduledMessage{}, err
		}
	} else {
		if err := validateScheduledOwner(binding, scope); err != nil {
			return ScheduledMessage{}, err
		}
	}
	snapshot, err := e.data.Snapshot(runCtx, scope, coordination.DataQuery{RequestID: request.RequestID, ConversationID: request.ConversationID, Limit: 128})
	if err != nil {
		return ScheduledMessage{}, err
	}
	if err := coordination.ValidateSnapshot(scope, snapshot); err != nil {
		return ScheduledMessage{}, err
	}
	generation, err := e.model.GenerateOwnedReply(runCtx, Inference{Scope: scope, ConversationID: request.ConversationID, Snapshot: snapshot, PermissionMode: "ask", Message: request.Message, ScheduledMessage: true})
	if err != nil {
		return ScheduledMessage{}, err
	}
	if strings.TrimSpace(generation.Text) == "" {
		return ScheduledMessage{}, errors.New("AI 任务未生成有效内容")
	}
	if err := coordination.ValidateCurrent(runCtx); err != nil {
		return ScheduledMessage{}, err
	}
	if err := coordination.ValidateRoleRevision(runCtx, e.data, scope); err != nil {
		return ScheduledMessage{}, err
	}
	scope.TurnID = uuid.NewSHA1(uuid.NameSpaceOID, []byte(request.RequestID+"/turn")).String()
	scope.ExecutionID = uuid.NewSHA1(uuid.NameSpaceOID, []byte(request.RequestID+"/execution")).String()
	result := ScheduledMessage{MessageID: request.RequestID + "/assistant", ConversationID: request.ConversationID, Content: generation.Text, Saved: true, Scope: scope}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	preview := ownedMessagePreview(generation.Text)
	mutations := []coordination.Mutation{
		{Kind: "conversation", ID: request.ConversationID, RoleID: scope.RoleID, Body: body(map[string]any{"id": request.ConversationID, "conversationId": request.ConversationID, "characterId": scope.RoleID, "title": title, "ownerId": scope.ResourceOwnerID, "coreId": scope.CoreID, "channel": "web", "source": source, "lastMessageSequence": 1, "lastMessagePreview": preview, "lastMessage": preview, "lastMessageRole": "assistant", "lastMessageType": "text", "createdAt": now, "updatedAt": now})},
		{Kind: "message", ID: result.MessageID, RoleID: scope.RoleID, Body: body(map[string]any{"id": result.MessageID, "conversationId": request.ConversationID, "characterId": scope.RoleID, "role": "assistant", "sequence": 1, "content": generation.Text, "reasoningContent": generation.Reasoning, "requestId": request.RequestID, "source": source, "executionScope": scope, "createdAt": now, "updatedAt": now})},
		{Kind: "checkpoint", ID: checkpointID, RoleID: scope.RoleID, Body: body(result)},
	}
	commit := func(commitCtx context.Context) error {
		return e.submit(coordination.WithScope(commitCtx, scope), scope, "scheduled-message", mutations)
	}
	if len(fences) > 0 && fences[0] != nil {
		err = coordination.CommitCurrentContext(runCtx, func(guarded context.Context) error {
			return fences[0](guarded, commit)
		})
	} else {
		err = commit(runCtx)
	}
	if err != nil {
		return ScheduledMessage{}, err
	}
	return result, nil
}
