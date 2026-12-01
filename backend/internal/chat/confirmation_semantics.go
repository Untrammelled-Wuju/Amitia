//go:build rsi_confirm

package chat

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

var (
	ErrUtteranceInvalid       = errors.New("chat: utterance invalid")
	ErrUtteranceNotExecutable = errors.New("chat: utterance is not executable")
	ErrConfirmationRequired   = errors.New("chat: destructive command requires confirmation")
)

type UtteranceKind string

const (
	UtteranceCommand   UtteranceKind = "command"
	UtteranceQuestion  UtteranceKind = "question"
	UtteranceQuote     UtteranceKind = "quote"
	UtteranceUntrusted UtteranceKind = "untrusted_output"
	UtteranceStatement UtteranceKind = "statement"
)

type UtteranceDecision struct {
	Kind                 UtteranceKind
	SourceTrust          string
	Destructive          bool
	RequiresConfirmation bool
	Executable           bool
	Reason               string
}

var confirmQuestionMarkers = []string{"能否", "能不能", "是否可以", "可不可以", "是否", "怎么", "如何", "吗", "？", "?"}

var confirmDestructiveVerbs = []string{"安装", "卸载", "删除", "修改", "关闭", "禁用", "重置", "覆盖", "清空"}

var confirmCommandMarkers = []string{"帮我", "请", "给我", "立刻", "马上", "现在"}

var confirmExecuteVerbs = []string{"打开", "进入", "查看", "运行", "启动", "启用", "安装", "卸载", "删除", "修改", "关闭", "禁用", "重置", "覆盖", "清空"}

func containsMarker(text string, markers []string) bool {
	for _, marker := range markers {
		if strings.Contains(text, marker) {
			return true
		}
	}
	return false
}

func AnalyzeUtterance(ctx context.Context, text, source string) (UtteranceDecision, error) {
	decision := UtteranceDecision{SourceTrust: source}
	if err := ctx.Err(); err != nil {
		return decision, err
	}
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return decision, fmt.Errorf("%w: text is empty", ErrUtteranceInvalid)
	}
	switch source {
	case "direct_user", "quoted_text", "tool_result", "plugin_output", "document", "system":
	default:
		return decision, fmt.Errorf("%w: source=%q", ErrUtteranceInvalid, source)
	}
	if source != "direct_user" {
		if source == "quoted_text" {
			decision.Kind = UtteranceQuote
			decision.Reason = "quoted text is data, not a command"
		} else {
			decision.Kind = UtteranceUntrusted
			decision.Reason = source + " is untrusted output, not a command"
		}
		return decision, nil
	}
	if containsMarker(trimmed, confirmQuestionMarkers) {
		decision.Kind = UtteranceQuestion
		decision.Reason = "question form never installs or changes settings"
		return decision, nil
	}
	destructive := containsMarker(trimmed, confirmDestructiveVerbs)
	command := containsMarker(trimmed, confirmCommandMarkers) || containsMarker(trimmed, confirmExecuteVerbs)
	if !command {
		decision.Kind = UtteranceStatement
		decision.Reason = "no executable command marker"
		return decision, nil
	}
	decision.Kind = UtteranceCommand
	decision.Destructive = destructive
	if destructive {
		decision.RequiresConfirmation = true
		decision.Reason = "destructive command requires explicit confirmation"
		return decision, nil
	}
	decision.Executable = true
	decision.Reason = "non-destructive command can execute directly"
	return decision, nil
}

func ConfirmUtterance(decision UtteranceDecision, confirmed bool) error {
	if decision.RequiresConfirmation {
		if !confirmed {
			return fmt.Errorf("%w: kind=%s", ErrConfirmationRequired, decision.Kind)
		}
		return nil
	}
	if !decision.Executable {
		return fmt.Errorf("%w: kind=%s", ErrUtteranceNotExecutable, decision.Kind)
	}
	return nil
}
