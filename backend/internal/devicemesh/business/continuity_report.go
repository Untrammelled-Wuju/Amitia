package business

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/u-ai/backend/internal/continuity"
)

func continuityReportPrompt(title, goal, summary, waitDescription, result string) string {
	var builder strings.Builder
	builder.WriteString("向用户发送一条持续事项进展报告。这是主动报告，不是回复用户的消息；只依据下面授权可见的事项信息生成，不要读取或推断其他角色的私有记忆。")
	if strings.TrimSpace(title) != "" {
		builder.WriteString("\n标题：")
		builder.WriteString(title)
	}
	if strings.TrimSpace(goal) != "" {
		builder.WriteString("\n目标：")
		builder.WriteString(goal)
	}
	if strings.TrimSpace(summary) != "" {
		builder.WriteString("\n当前摘要：")
		builder.WriteString(summary)
	}
	if strings.TrimSpace(waitDescription) != "" {
		builder.WriteString("\n本次触发：")
		builder.WriteString(waitDescription)
	}
	if strings.TrimSpace(result) != "" {
		builder.WriteString("\n本次进展：")
		builder.WriteString(result)
	}
	return builder.String()
}

func (e *Engine) reportContinuityProgress(ctx context.Context, document OwnedContinuity, wait continuity.Wait, result string) (ScheduledMessage, error) {
	if strings.TrimSpace(result) == "" {
		return ScheduledMessage{}, nil
	}
	if document.Thread.ID == "" || document.Lease == nil || strings.TrimSpace(document.Lease.RequestID) == "" {
		return ScheduledMessage{}, errors.New("持续事项执行上下文不完整，无法生成报告")
	}
	scope := document.Scope
	device := scope.TargetDeviceID
	if strings.TrimSpace(device) == "" {
		device = scope.InitiatorDeviceID
	}
	request := Request{
		SpaceID:         scope.SpaceID,
		DeviceID:        device,
		TargetDeviceID:  scope.TargetDeviceID,
		CoreID:          scope.CoreID,
		ResourceOwnerID: scope.ResourceOwnerID,
		RoleOwnerID:     scope.RoleOwnerID,
		RequestID:       "continuity-report/" + document.Thread.ID + "/wait/" + wait.ID + "/" + document.Lease.RequestID,
		Message:         continuityReportPrompt(document.Thread.Title, document.Thread.Goal, document.Thread.Summary, wait.Description, result),
	}
	role, err := e.resolveTrustedDefaultRole(ctx, request)
	if err != nil {
		return ScheduledMessage{}, err
	}
	if role.ID == document.Thread.CharacterID {
		return ScheduledMessage{}, nil
	}
	binding, err := json.Marshal(scope)
	if err != nil {
		return ScheduledMessage{}, err
	}
	return e.SendScheduledMessage(ctx, request, binding, document.Thread.Title, "continuity")
}
