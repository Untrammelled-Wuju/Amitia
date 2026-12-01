package business

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/u-ai/backend/internal/devicemesh/coordination"
	"github.com/u-ai/backend/internal/memorypolicy"
	amitialog "log"
)

type EditRequest struct {
	ExpectedScope    *coordination.ExecutionScope `json:"expectedExecutionScope,omitempty"`
	TargetDeviceID   string                       `json:"targetDeviceId,omitempty"`
	RoleID           string                       `json:"characterId,omitempty"`
	RequestID        string                       `json:"requestId"`
	Kind             string                       `json:"kind"`
	ID               string                       `json:"id"`
	ExpectedRevision int64                        `json:"expectedRevision"`
	Deleted          bool                         `json:"deleted"`
	Clear            bool                         `json:"clear,omitempty"`
	Changes          map[string]json.RawMessage   `json:"changes,omitempty"`
}

func (e *Engine) Edit(ctx context.Context, authority Request, edit EditRequest) (coordination.Acknowledgement, error) {
	if edit.RequestID == "" || len(edit.RequestID) > 128 || edit.ID == "" || len(edit.ID) > 512 || edit.ExpectedRevision < 1 || len(body(edit.Changes)) > 256<<10 {
		return coordination.Acknowledgement{}, errors.New("数据修改参数无效")
	}
	allowed := map[string]bool{}
	switch edit.Kind {
	case "conversation":
		allowed = map[string]bool{"title": true, "archived": true, "pinned": true, "projectId": true, "order": true, "lastReadTurnSequence": true, "modelConfigId": true, "reasoningEffort": true, "reasoningEnabled": true, "permissionMode": true, "messageStyle": true}
		if err := validateSettingsChanges(edit.Changes); err != nil {
			return coordination.Acknowledgement{}, err
		}
	case "project":
		if edit.ExpectedScope == nil {
			return coordination.Acknowledgement{}, errors.New("项目修改缺少原数据归属，请重新加载")
		}
		allowed = map[string]bool{"title": true, "pinned": true, "hidden": true, "workspaces": true, "primaryWorkspaceId": true, "order": true}
	case "message":
		allowed = map[string]bool{"content": true}
	case "memory":
		allowed = map[string]bool{"content": true, "allowContextUse": true, "allowProactiveMention": true, "expiresAt": true, "archivedAt": true, "retentionLevel": true, "memoryStrength": true, "pinned": true, "verifiedStatus": true, "confidence": true, "lastVerifiedAt": true, "validFromUtc": true, "validToUtc": true, "correctionReason": true, "retrievalFeedback": true, "restoreHistoryRevision": true, "counterEvidenceIds": true}
	case "profile":
		allowed = map[string]bool{"content": true}
	case "episodic":
		allowed = map[string]bool{"content": true, "archivedAt": true}
	case "summary":
		allowed = map[string]bool{"content": true}
	case "emotion":
		if !edit.Deleted || len(edit.Changes) != 0 {
			return coordination.Acknowledgement{}, errors.New("情绪历史仅支持删除")
		}
	default:
		return coordination.Acknowledgement{}, errors.New("该类型由系统管理，请修改其原始数据")
	}
	for key, value := range edit.Changes {
		if !allowed[key] || !json.Valid(value) {
			return coordination.Acknowledgement{}, errors.New("禁止修改数据归属、角色、执行状态或系统字段")
		}
		if key == "title" || key == "content" && edit.Kind == "message" {
			var text string
			if json.Unmarshal(value, &text) != nil || len(text) > 128<<10 || strings.TrimSpace(text) == "" {
				return coordination.Acknowledgement{}, errors.New("内容不能为空或超过上限")
			}
			if edit.Kind == "project" && (len(text) > 256 || !utf8.ValidString(text) || strings.ContainsAny(text, "\x00\r\n")) {
				return coordination.Acknowledgement{}, errors.New("项目名称无效或超过上限")
			}
		}
		if key == "archived" || key == "pinned" || key == "hidden" || key == "allowContextUse" || key == "allowProactiveMention" {
			var valueBool bool
			if json.Unmarshal(value, &valueBool) != nil {
				return coordination.Acknowledgement{}, errors.New("开关参数无效")
			}
		}
		if key == "workspaces" {
			var workspaces []ProjectWorkspace
			if json.Unmarshal(value, &workspaces) != nil {
				return coordination.Acknowledgement{}, errors.New("项目工作区参数无效")
			}
			if _, _, err := normalizeProjectWorkspaces(workspaces, workspacesPrimaryCandidate(workspaces)); err != nil {
				return coordination.Acknowledgement{}, err
			}
		}
		if key == "primaryWorkspaceId" {
			var primaryID string
			if json.Unmarshal(value, &primaryID) != nil || len(primaryID) > 512 || strings.ContainsAny(primaryID, "\x00\r\n") {
				return coordination.Acknowledgement{}, errors.New("项目主工作区参数无效")
			}
		}
		if key == "projectId" {
			var projectID string
			if json.Unmarshal(value, &projectID) != nil || len(projectID) > 512 || strings.ContainsAny(projectID, "\x00\r\n") {
				return coordination.Acknowledgement{}, errors.New("对话项目归属无效")
			}
		}
		if key == "expiresAt" || key == "archivedAt" {
			var text string
			if json.Unmarshal(value, &text) != nil {
				return coordination.Acknowledgement{}, errors.New("时间参数无效")
			}
			if text != "" {
				if _, err := time.Parse(time.RFC3339Nano, text); err != nil {
					return coordination.Acknowledgement{}, errors.New("时间参数无效")
				}
			}
		}
		if key == "verifiedStatus" {
			var status string
			if json.Unmarshal(value, &status) != nil {
				return coordination.Acknowledgement{}, errors.New("记忆确认状态参数无效")
			}
			if _, ok := ParseMemoryVerifyState(status); !ok || strings.TrimSpace(status) == "" {
				return coordination.Acknowledgement{}, errors.New("记忆确认状态必须为已验证、用户更正、有争议、未验证、已失效或已过期")
			}
		}
		if key == "confidence" {
			var confidence int
			if json.Unmarshal(value, &confidence) != nil || confidence < 0 || confidence > 100 {
				return coordination.Acknowledgement{}, errors.New("记忆置信度必须为0到100")
			}
		}
		if key == "lastVerifiedAt" || key == "validFromUtc" || key == "validToUtc" {
			var text string
			if json.Unmarshal(value, &text) != nil {
				return coordination.Acknowledgement{}, errors.New("记忆时效时间参数无效")
			}
			if text != "" {
				if _, err := time.Parse(time.RFC3339Nano, text); err != nil {
					return coordination.Acknowledgement{}, errors.New("记忆时效时间必须使用带时区的 RFC3339 格式")
				}
			}
		}
		if key == "correctionReason" {
			var reason string
			if json.Unmarshal(value, &reason) != nil || len(reason) > 4096 || !utf8.ValidString(reason) || strings.ContainsRune(reason, 0) {
				return coordination.Acknowledgement{}, errors.New("记忆更正说明无效或超过上限")
			}
		}
		if key == "retrievalFeedback" {
			var feedback string
			if json.Unmarshal(value, &feedback) != nil {
				return coordination.Acknowledgement{}, errors.New("记忆召回反馈参数无效")
			}
			switch feedback {
			case "helpful", "not_helpful":
			default:
				return coordination.Acknowledgement{}, errors.New("记忆召回反馈必须为有用或无用")
			}
		}
		if key == "restoreHistoryRevision" {
			var revision int64
			if json.Unmarshal(value, &revision) != nil || revision < 1 {
				return coordination.Acknowledgement{}, errors.New("记忆历史版本参数无效")
			}
		}
		if key == "counterEvidenceIds" {
			var identifiers []string
			if json.Unmarshal(value, &identifiers) != nil || len(identifiers) > 64 {
				return coordination.Acknowledgement{}, errors.New("记忆反例证据参数无效")
			}
			for _, identifier := range identifiers {
				if trimmed := strings.TrimSpace(identifier); trimmed == "" || len(trimmed) > 512 || strings.ContainsRune(trimmed, 0) || !utf8.ValidString(trimmed) {
					return coordination.Acknowledgement{}, errors.New("记忆反例证据标识无效或超过上限")
				}
			}
		}
		if key == "order" {
			var order int64
			if json.Unmarshal(value, &order) != nil || order < 0 {
				return coordination.Acknowledgement{}, errors.New("排序位置无效")
			}
		}
		if key == "lastReadTurnSequence" {
			var sequence int64
			if json.Unmarshal(value, &sequence) != nil || sequence < 0 {
				return coordination.Acknowledgement{}, errors.New("已读位置无效")
			}
		}
	}
	if edit.Clear && (edit.Kind != "conversation" || edit.Deleted) {
		return coordination.Acknowledgement{}, errors.New("清空操作仅适用于现有对话")
	}
	if !edit.Deleted && !edit.Clear && len(edit.Changes) == 0 {
		return coordination.Acknowledgement{}, errors.New("没有需要修改的内容")
	}
	resourceOwner := ""
	roleOwner := ""
	targetDeviceID := edit.TargetDeviceID
	if targetDeviceID == "" {
		targetDeviceID = authority.DeviceID
	}
	if edit.ExpectedScope != nil {
		resourceOwner = edit.ExpectedScope.ResourceOwnerID
		roleOwner = edit.ExpectedScope.RoleOwnerID
		if resourceOwner != targetDeviceID && resourceOwner != authority.CoreID {
			return coordination.Acknowledgement{}, coordination.ErrScopeExpired
		}
	}
	ctx, scope, finish, err := e.coordination.BeginWithOwners(ctx, authority.SpaceID, authority.DeviceID, targetDeviceID, authority.CoreID, edit.RoleID, edit.RequestID, resourceOwner, roleOwner)
	if err != nil {
		return coordination.Acknowledgement{}, fmt.Errorf("修改数据范围初始化失败: %w", err)
	}
	defer finish()
	if err := e.coordination.RequireCapability(ctx, scope.SpaceID, scope.InitiatorDeviceID, scope.TargetDeviceID, "ai.chat"); err != nil {
		return coordination.Acknowledgement{}, err
	}
	roles, err := e.data.Roles(ctx, scope)
	if err != nil {
		return coordination.Acknowledgement{}, err
	}
	role, err := coordination.ResolveRole(edit.RoleID, roles)
	if err != nil {
		return coordination.Acknowledgement{}, err
	}
	scope.RoleID, scope.RoleRevision = role.ID, role.Revision
	view := ""
	if edit.ExpectedScope != nil {
		if edit.ExpectedScope.MemoryRoleID == coordination.GlobalMemoryRole {
			view = "global"
		} else if edit.ExpectedScope.MemoryRoleID != "" {
			view = "role:" + edit.ExpectedScope.MemoryRoleID
		}
	}
	if err := coordination.ResolveMemoryScope(&scope, view); err != nil {
		return coordination.Acknowledgement{}, err
	}
	if edit.ExpectedScope != nil {
		expected, current := *edit.ExpectedScope, scope
		expected.RequestID, expected.TurnID, expected.ExecutionID = scope.RequestID, scope.TurnID, scope.ExecutionID
		expected.MemoryViewAll, current.MemoryViewAll = false, false
		if expected != current {
			return coordination.Acknowledgement{}, fmt.Errorf("修改页面的数据范围已变化: expected=%+v current=%+v: %w", expected, current, coordination.ErrScopeExpired)
		}
	}
	ctx = coordination.WithScope(ctx, scope)
	port, ok := e.data.(coordination.ResourcePort)
	if !ok {
		return coordination.Acknowledgement{}, errors.New("数据来源不支持修改")
	}
	unlock := e.lock(scope.SpaceID + "\x00" + scope.TargetDeviceID + "\x00edit\x00" + edit.RequestID)
	defer unlock()
	encoded := body(struct {
		Core   string
		Caller string
		Owner  string
		Role   string
		Edit   EditRequest
	}{scope.CoreID, scope.InitiatorDeviceID, scope.ResourceOwnerID, scope.RoleID, edit})
	digest := sha256.Sum256(encoded)
	fingerprint := hex.EncodeToString(digest[:])
	receiptID := "edit/" + edit.RequestID
	if pending, _, err := e.pendingMutation(ctx, scope, receiptID, fingerprint); err != nil {
		return coordination.Acknowledgement{}, err
	} else if pending != nil {
		return e.commit(ctx, *pending)
	}
	receipt, err := port.Resource(ctx, scope, "checkpoint", receiptID)
	if err != nil {
		return coordination.Acknowledgement{}, err
	}
	if receipt != nil {
		var saved struct {
			Hash            string                       `json:"hash"`
			RoleRevision    int64                        `json:"roleRevision"`
			Acknowledgement coordination.Acknowledgement `json:"acknowledgement"`
		}
		if receipt.Deleted || json.Unmarshal(receipt.Body, &saved) != nil || saved.Hash != fingerprint {
			return coordination.Acknowledgement{}, coordination.ErrRequestConflict
		}
		if saved.RoleRevision != scope.RoleRevision {
			return coordination.Acknowledgement{}, coordination.ErrScopeExpired
		}
		if err := e.coordination.Validate(ctx, scope); err != nil {
			return coordination.Acknowledgement{}, err
		}
		return saved.Acknowledgement, nil
	}
	resource, err := port.Resource(ctx, scope, edit.Kind, edit.ID)
	if err != nil {
		return coordination.Acknowledgement{}, err
	}
	if resource == nil || resource.Deleted || resource.Revision != edit.ExpectedRevision {
		return coordination.Acknowledgement{}, coordination.ErrResourceVersion
	}
	var document map[string]json.RawMessage
	if err := json.Unmarshal(resource.Body, &document); err != nil || document == nil {
		return coordination.Acknowledgement{}, errors.New("数据格式不支持修改")
	}
	preMutations := []coordination.Mutation{}
	if edit.Kind == "memory" {
		historyMutation, err := memoryHistoryMutation(ctx, port, scope, *resource, time.Now())
		if err != nil {
			return coordination.Acknowledgement{}, err
		}
		preMutations = append(preMutations, historyMutation)
	}
	if raw, exists := edit.Changes["restoreHistoryRevision"]; exists && edit.Kind == "memory" {
		var revision int64
		if err := json.Unmarshal(raw, &revision); err != nil {
			return coordination.Acknowledgement{}, err
		}
		document, err = memoryHistorySnapshot(ctx, port, scope, edit.ID, revision)
		if err != nil {
			return coordination.Acknowledgement{}, err
		}
		document["restoredFromRevision"], document["restoredAt"] = body(revision), body(time.Now().UTC().Format(time.RFC3339Nano))
	}
	var previousContent json.RawMessage
	var verifyOrigin memoryVerifyOrigin
	if edit.Kind == "memory" {
		verifyOrigin = memoryVerifyOriginOf(document)
		previousContent = append(json.RawMessage(nil), document["content"]...)
		if err := editMemoryLifecycle(document, edit.Changes, time.Now()); err != nil {
			return coordination.Acknowledgement{}, err
		}
		if err := guardMemoryEvolutionConversion(verifyOrigin.MemoryType, edit.Changes); err != nil {
			return coordination.Acknowledgement{}, err
		}
	}
	for key, value := range edit.Changes {
		if edit.Kind == "memory" && (key == "retentionLevel" || key == "memoryStrength" || key == "pinned") {
			continue
		}
		if edit.Kind == "memory" && (key == "retrievalFeedback" || key == "restoreHistoryRevision") {
			continue
		}
		document[key] = value
		if (edit.Kind == "conversation" || edit.Kind == "project") && (key == "archived" || key == "pinned" || key == "hidden") {
			var enabled bool
			json.Unmarshal(value, &enabled)
			var timestamp any
			if enabled {
				timestamp = time.Now().UTC().Format(time.RFC3339Nano)
			}
			document[key+"At"] = body(timestamp)
		}
	}
	if edit.Kind == "memory" {
		if err := applyMemoryVerificationChanges(document, edit.Changes, previousContent, verifyOrigin, time.Now()); err != nil {
			return coordination.Acknowledgement{}, err
		}
		applyMemoryRetrievalFeedback(document, edit.Changes, time.Now())
	}
	if edit.Kind == "conversation" {
		if raw, changed := edit.Changes["projectId"]; changed {
			var projectID string
			if err := json.Unmarshal(raw, &projectID); err != nil {
				amitialog.Printf("[original-error] %v", err)
			}
			projectID = strings.TrimSpace(projectID)
			document["projectId"] = body(projectID)
			if projectID != "" {
				project, err := port.Resource(ctx, scope, "project", projectID)
				if err != nil {
					return coordination.Acknowledgement{}, err
				}
				if project == nil || project.Deleted || project.OwnerID != scope.ResourceOwnerID || project.RoleID != scope.RoleID {
					return coordination.Acknowledgement{}, coordination.ErrWrongOwner
				}
				var document Project
				if json.Unmarshal(project.Body, &document) != nil || document.ID != projectID {
					return coordination.Acknowledgement{}, errors.New("项目数据格式无效")
				}
				if document.HiddenAt != nil {
					return coordination.Acknowledgement{}, errors.New("该项目已从侧边栏移除")
				}
			}
		}
	}
	if edit.Kind == "project" {
		var project Project
		if encoded, err := json.Marshal(document); err != nil || json.Unmarshal(encoded, &project) != nil {
			return coordination.Acknowledgement{}, errors.New("项目数据格式无效")
		}
		workspaces, primaryID, err := normalizeProjectWorkspaces(project.Workspaces, project.PrimaryWorkspaceID)
		if err != nil || !projectWorkspacesBelongToDevice(workspaces, scope.TargetDeviceID) {
			return coordination.Acknowledgement{}, errors.New("项目工作区无效或不属于当前执行设备")
		}
		document["workspaces"] = body(workspaces)
		document["primaryWorkspaceId"] = body(primaryID)
	}
	if edit.Clear {
		document["clearRevision"] = body(resource.Revision + 1)
	}
	readStateOnly := len(edit.Changes) == 1 && edit.Changes["lastReadTurnSequence"] != nil && !edit.Deleted && !edit.Clear
	if !readStateOnly {
		document["updatedAt"] = body(time.Now().UTC().Format(time.RFC3339Nano))
	}
	ack := coordination.Acknowledgement{RequestID: scope.RequestID, OwnerID: scope.ResourceOwnerID, Versions: map[string]int64{edit.Kind + "/" + edit.ID: resource.Revision + 1, "checkpoint/" + receiptID: 1}}
	proof := body(map[string]any{"hash": fingerprint, "roleRevision": scope.RoleRevision, "acknowledgement": ack})
	mutations := append(preMutations, coordination.Mutation{Kind: edit.Kind, ID: edit.ID, RoleID: coordination.StorageRole(scope, edit.Kind), SourceID: resource.SourceID, ExpectedRevision: resource.Revision, Deleted: edit.Deleted, KeepConversationMemories: edit.Kind == "conversation" && edit.Deleted, Body: body(document)})
	if edit.Kind == "memory" {
		if raw, exists := edit.Changes["retrievalFeedback"]; exists {
			var feedback string
			if err := json.Unmarshal(raw, &feedback); err != nil {
				return coordination.Acknowledgement{}, err
			}
			profileMutation, err := e.memoryRankingProfileMutation(ctx, scope, document, feedback, time.Now())
			if err != nil {
				return coordination.Acknowledgement{}, err
			}
			mutations = append(mutations, *profileMutation)
		}
	}
	mutations = append(mutations, coordination.Mutation{Kind: "checkpoint", ID: receiptID, RoleID: scope.RoleID, Body: proof})
	ack, err = e.commit(ctx, coordination.Commit{Scope: scope, Mutations: mutations})
	if err != nil {
		return ack, err
	}
	if edit.Kind == "message" && edit.Deleted {
		var message struct {
			Attachments []Attachment `json:"attachments"`
		}
		if err := json.Unmarshal(resource.Body, &message); err != nil {
			return ack, fmt.Errorf("解析已删除消息附件失败: %w", err)
		}
		if err := e.removeChatAttachmentReferences(context.WithoutCancel(ctx), scope, message.Attachments, edit.ID); err != nil {
			return ack, fmt.Errorf("清理已删除消息附件引用失败: %w", err)
		}
	}
	return ack, nil
}

func applyMemoryVerificationChanges(document map[string]json.RawMessage, changes map[string]json.RawMessage, previousContent json.RawMessage, origin memoryVerifyOrigin, now time.Time) error {
	nowText := now.UTC().Format(time.RFC3339Nano)
	content := memoryDocumentContent(document)
	target := ""
	if raw, exists := changes["verifiedStatus"]; exists {
		if err := json.Unmarshal(raw, &target); err != nil {
			amitialog.Printf("[original-error] %v", err)
			return err
		}
	}
	_, corrected := changes["content"]
	_, evidenced := changes["counterEvidenceIds"]
	status := ""
	memoryType, subtype := origin.MemoryType, origin.Subtype
	if next, err := memoryEvolutionChangeType(changes); err != nil {
		return err
	} else if next != "" {
		memoryType = next
	}
	if corrected || target != "" || evidenced && origin.Previous == string(MemoryVerifyVerified) {
		decisionTarget := target
		if corrected {
			decisionTarget = string(MemoryVerifyUserCorrected)
		}
		if decisionTarget == "" && evidenced && MemoryVerificationApplicable(memoryType, subtype) {
			decisionTarget = string(MemoryVerifyDisputed)
		}
		if decisionTarget != "" {
			decision := EvaluateMemoryVerification(MemoryVerifyInput{
				Current:            origin.Previous,
				Target:             decisionTarget,
				MemoryType:         memoryType,
				Subtype:            subtype,
				Correction:         corrected,
				CounterEvidenceIDs: memoryVerifyCounterEvidence(document),
				ValidToUtc:         memoryOptionalText(document, "validToUtc"),
				ExpiresAt:          memoryOptionalText(document, "expiresAt"),
				Now:                now,
			})
			if !decision.Allowed {
				return errors.New("记忆验证状态变更被拒绝：" + decision.Reason)
			}
			status = string(decision.Status)
		}
	}
	if corrected {
		document["previousContentHash"] = body(memoryManagementHash(previousContent))
		document["correctedAt"] = body(nowText)
		document["archivedAt"] = body(nil)
		document["validFromUtc"] = body(nowText)
		document["validToUtc"] = body(nil)
		document["allowContextUse"] = body(true)
		if content != nil {
			content["source"] = body("user_correction")
		}
	}
	if reason, exists := changes["correctionReason"]; exists {
		document["correctionReason"] = reason
	}
	if status != "" {
		document["verifiedStatus"] = body(status)
		if content != nil {
			content["verifiedStatus"] = body(status)
		}
	}
	switch status {
	case "disputed":
		document["confidence"], document["allowContextUse"], document["disputedAt"] = body(0), body(false), body(nowText)
		if content != nil {
			content["confidence"] = body(0)
		}
	case "invalidated":
		document["allowContextUse"], document["invalidatedAt"] = body(false), body(nowText)
	case "expired":
		document["allowContextUse"], document["expiredAt"] = body(false), body(nowText)
	case "verified", "user_corrected":
		document["lastVerifiedAt"], document["allowContextUse"] = body(nowText), body(true)
		if _, exists := changes["confidence"]; !exists {
			document["confidence"] = body(100)
			if content != nil {
				content["confidence"] = body(100)
			}
		}
		if content != nil {
			content["lastVerifiedAt"] = body(nowText)
		}
	}
	if raw, exists := changes["confidence"]; exists {
		document["confidence"] = raw
		if content != nil {
			content["confidence"] = raw
		}
	}
	if raw, exists := changes["lastVerifiedAt"]; exists {
		document["lastVerifiedAt"] = raw
		if content != nil {
			content["lastVerifiedAt"] = raw
		}
	}
	if raw, exists := changes["validFromUtc"]; exists {
		document["validFromUtc"] = raw
		if content != nil {
			content["validFromUtc"] = raw
		}
	}
	if raw, exists := changes["validToUtc"]; exists {
		document["validToUtc"] = raw
		if content != nil {
			content["validToUtc"] = raw
		}
	}
	if content != nil {
		document["content"] = body(content)
	}
	return nil
}

func applyMemoryRetrievalFeedback(document map[string]json.RawMessage, changes map[string]json.RawMessage, now time.Time) {
	raw, exists := changes["retrievalFeedback"]
	if !exists {
		return
	}
	var feedback string
	if err := json.Unmarshal(raw, &feedback); err != nil {
		amitialog.Printf("[original-error] %v", err)
		return
	}
	switch feedback {
	case "helpful":
		document["helpfulRetrievalCount"] = body(memoryInt(document, "helpfulRetrievalCount") + 1)
	case "not_helpful":
		document["unhelpfulRetrievalCount"] = body(memoryInt(document, "unhelpfulRetrievalCount") + 1)
	}
	helpful, unhelpful := memoryInt(document, "helpfulRetrievalCount"), memoryInt(document, "unhelpfulRetrievalCount")
	document["retrievalUtility"] = body(float64(helpful+1) / float64(helpful+unhelpful+2))
	document["lastRetrievalFeedbackAt"] = body(now.UTC().Format(time.RFC3339Nano))
	state := memorypolicy.ReadLifecycle(document, now)
	if feedback == "helpful" {
		state.StabilityDays = math.Min(1095, math.Max(1, state.StabilityDays*1.2))
		state.Difficulty = math.Max(0, state.Difficulty-.05)
		state.ReviewCount++
	} else {
		state.StabilityDays = math.Max(1, state.StabilityDays*.8)
		state.Difficulty = math.Min(1, state.Difficulty+.05)
		state.LapseCount++
	}
	state.NextReviewAt = now.Add(time.Duration(state.StabilityDays * float64(24*time.Hour))).UTC().Format(time.RFC3339Nano)
	memorypolicy.WriteLifecycle(document, state)
}

func workspacesPrimaryCandidate(items []ProjectWorkspace) string {
	if len(items) == 0 {
		return ""
	}
	return strings.TrimSpace(items[0].ID)
}

func (e *Engine) ReadResource(ctx context.Context, authority Request, kind, id string) (*coordination.Resource, coordination.ExecutionScope, error) {
	ctx, scope, finish, err := e.beginRequest(ctx, authority, authority.RoleID, authority.RequestID)
	if err != nil {
		return nil, scope, err
	}
	defer finish()
	if err := e.coordination.RequireCapability(ctx, scope.SpaceID, scope.InitiatorDeviceID, scope.TargetDeviceID, "ai.chat"); err != nil {
		return nil, scope, err
	}
	roles, err := e.data.Roles(ctx, scope)
	if err != nil {
		return nil, scope, err
	}
	role, err := coordination.ResolveRole(authority.RoleID, roles)
	if err != nil {
		return nil, scope, err
	}
	scope.RoleID, scope.RoleRevision = role.ID, role.Revision
	if err := coordination.ResolveMemoryScope(&scope, authority.MemoryView); err != nil {
		return nil, scope, err
	}
	scope.ResourceOwnerID = coordination.DataOwnerID(scope, kind)
	if scope.ResourceOwnerID == scope.CoreID {
		scope.RoleOwnerID = scope.CoreID
	}
	port, ok := e.data.(coordination.ResourcePort)
	if !ok {
		return nil, scope, errors.New("数据来源不支持记录查询")
	}
	ctx = coordination.WithScope(ctx, scope)
	resource, err := port.Resource(ctx, scope, kind, id)
	if err != nil {
		return nil, scope, err
	}
	if err := e.coordination.Validate(ctx, scope); err != nil {
		return nil, scope, err
	}
	if resource != nil && (resource.OwnerID != scope.ResourceOwnerID || resource.RoleID != coordination.StorageRole(scope, kind) || resource.Kind != kind || resource.ID != id || resource.Revision < 1 || !json.Valid(resource.Body)) {
		return nil, scope, coordination.ErrWrongOwner
	}
	if err := coordination.ValidateRoleRevision(ctx, e.data, scope); err != nil {
		return nil, scope, err
	}
	return resource, scope, nil
}
