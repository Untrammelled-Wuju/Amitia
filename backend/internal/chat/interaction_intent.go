package chat

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

var (
	ErrInteractionInvalid = errors.New("chat: interaction intent invalid")
)

type InteractionClass string

const (
	ClassChat      InteractionClass = "CHAT"
	ClassOperate   InteractionClass = "OPERATE"
	ClassConfigure InteractionClass = "CONFIGURE"
	ClassNavigate  InteractionClass = "NAVIGATE"
	ClassUIChange  InteractionClass = "UI_CHANGE"
	ClassCreate    InteractionClass = "CREATE"
	ClassEvolve    InteractionClass = "EVOLVE"
)

type SourceTrust string

const (
	TrustDirectUser SourceTrust = "direct_user"
	TrustQuotedText SourceTrust = "quoted_text"
	TrustToolOutput SourceTrust = "tool_output"
	TrustPlugin     SourceTrust = "plugin_output"
	TrustSystem     SourceTrust = "system"
)

type IntentScope string

const (
	ScopeConversation IntentScope = "conversation"
	ScopeWorkspace    IntentScope = "workspace"
	ScopeDevice       IntentScope = "device"
	ScopeGlobal       IntentScope = "global"
)

type InteractionInput struct {
	Text       string
	Source     SourceTrust
	Scope      IntentScope
	Explicit   bool
	TargetHint string
}

type InteractionIntent struct {
	Class       InteractionClass `json:"class"`
	Scope       IntentScope      `json:"scope"`
	Target      string           `json:"target,omitempty"`
	SourceTrust SourceTrust      `json:"sourceTrust"`
	Confidence  float64          `json:"confidence"`
	Reason      string           `json:"reason"`
	Actionable  bool             `json:"actionable"`
}

func validClass(class InteractionClass) bool {
	switch class {
	case ClassChat, ClassOperate, ClassConfigure, ClassNavigate, ClassUIChange, ClassCreate, ClassEvolve:
		return true
	}
	return false
}

func validTrust(trust SourceTrust) bool {
	switch trust {
	case TrustDirectUser, TrustQuotedText, TrustToolOutput, TrustPlugin, TrustSystem:
		return true
	}
	return false
}

func validScope(scope IntentScope) bool {
	switch scope {
	case ScopeConversation, ScopeWorkspace, ScopeDevice, ScopeGlobal:
		return true
	}
	return false
}

func (i InteractionIntent) Validate() error {
	if !validClass(i.Class) {
		return fmt.Errorf("%w: class=%q", ErrInteractionInvalid, i.Class)
	}
	if !validTrust(i.SourceTrust) {
		return fmt.Errorf("%w: source=%q", ErrInteractionInvalid, i.SourceTrust)
	}
	if !validScope(i.Scope) {
		return fmt.Errorf("%w: scope=%q", ErrInteractionInvalid, i.Scope)
	}
	if i.Confidence < 0 || i.Confidence > 1 {
		return fmt.Errorf("%w: confidence=%v", ErrInteractionInvalid, i.Confidence)
	}
	if i.Class != ClassChat && i.Class != ClassEvolve && strings.TrimSpace(i.Target) == "" {
		return fmt.Errorf("%w: class=%s needs a target", ErrInteractionInvalid, i.Class)
	}
	return nil
}

func stripQuotedSpans(text string) string {
	var b strings.Builder
	b.Grow(len(text))
	var quoteCloser rune
	for _, r := range text {
		if quoteCloser != 0 {
			if r == quoteCloser {
				quoteCloser = 0
			}
			continue
		}
		switch r {
		case '"', '\'', '`':
			quoteCloser = r
		case '“':
			quoteCloser = '”'
		case '‘':
			quoteCloser = '’'
		case '「':
			quoteCloser = '」'
		case '『':
			quoteCloser = '』'
		default:
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}

func isInterrogativeOrDiscussion(lowered string) bool {
	return containsAny(lowered, "是什么意思", "什么意思", "怎么用", "如何工作", "原理是什么", "解释一下", "讨论一下", "explain ", "what does ", "how does ", "meaning of ")
}

func containsAny(text string, needles ...string) bool {
	for _, needle := range needles {
		if strings.Contains(text, needle) {
			return true
		}
	}
	return false
}

func extractTarget(text string) string {
	trimmed := strings.TrimSpace(text)
	for _, prefix := range []string{"打开", "进入", "切换到", "跳转到", "open ", "navigate to "} {
		if index := strings.Index(strings.ToLower(trimmed), strings.ToLower(prefix)); index >= 0 {
			trimmed = strings.TrimSpace(trimmed[index+len(prefix):])
			break
		}
	}
	trimmed = strings.Trim(trimmed, "。！？!?，, \t\n的页面")
	if trimmed == "" {
		return ""
	}
	return trimmed
}

func ClassifyInteraction(ctx context.Context, input InteractionInput) (InteractionIntent, error) {
	if err := ctx.Err(); err != nil {
		return InteractionIntent{}, err
	}
	text := strings.TrimSpace(input.Text)
	if text == "" {
		return InteractionIntent{}, fmt.Errorf("%w: text is empty", ErrInteractionInvalid)
	}
	if !validTrust(input.Source) {
		return InteractionIntent{}, fmt.Errorf("%w: source=%q", ErrInteractionInvalid, input.Source)
	}
	scope := input.Scope
	if scope == "" {
		scope = ScopeConversation
	}
	if !validScope(scope) {
		return InteractionIntent{}, fmt.Errorf("%w: scope=%q", ErrInteractionInvalid, scope)
	}
	intent := InteractionIntent{Scope: scope, SourceTrust: input.Source, Reason: "no matching operation keyword"}
	if input.Source != TrustDirectUser {
		intent.Class = ClassChat
		intent.Confidence = 0.9
		intent.Reason = "non-direct source is treated as data, never as a command"
		return intent, nil
	}
	unquoted := stripQuotedSpans(text)
	lowered := strings.ToLower(unquoted)
	switch {
	case unquoted == "" || isInterrogativeOrDiscussion(lowered):
		intent.Class = ClassChat
		intent.Confidence = 0.85
		intent.Reason = "quoted or interrogative discussion is not an execution command"
	case containsAny(lowered, "自我进化", "提升能力", "进化自己", "研究提升", "evolve yourself", "self-improve"):
		intent.Class = ClassEvolve
		intent.Confidence = 0.85
		intent.Reason = "text asks to improve the assistant itself"
	case strings.Contains(lowered, "能力") && containsAny(lowered, "给自己", "增加", "获得", "拥有", "新增", "掌握", "习得", "学会"):
		intent.Class = ClassEvolve
		intent.Confidence = 0.78
		intent.Reason = "text asks to add or acquire a capability for the assistant"
	case containsAny(lowered, "创建插件", "生成插件", "新建插件", "写一个插件", "create plugin", "generate plugin") || (strings.Contains(lowered, "插件") && containsAny(lowered, "创建", "生成", "新建")):
		intent.Class = ClassCreate
		intent.Target = input.TargetHint
		if intent.Target == "" {
			intent.Target = extractTarget(text)
		}
		intent.Confidence = 0.8
		intent.Reason = "text asks to create a plugin"
	case containsAny(lowered, "修改界面", "改样式", "调整布局", "换个颜色", "ui change", "restyle"):
		intent.Class = ClassUIChange
		intent.Target = input.TargetHint
		if intent.Target == "" {
			intent.Target = extractTarget(text)
		}
		intent.Confidence = 0.8
		intent.Reason = "text asks to change the interface"
	case containsAny(lowered, "打开开关", "关闭开关", "开启设置", "关闭设置", "把开关", "toggle", "enable setting", "disable setting"):
		intent.Class = ClassConfigure
		intent.Target = input.TargetHint
		intent.Confidence = 0.75
		intent.Reason = "text asks to change a setting"
	case containsAny(lowered, "打开", "进入", "切换到", "跳转到", "open ", "navigate to "):
		intent.Class = ClassNavigate
		intent.Target = input.TargetHint
		if intent.Target == "" {
			intent.Target = extractTarget(text)
		}
		intent.Confidence = 0.75
		intent.Reason = "text asks to open a page or section"
	case containsAny(lowered, "安装", "卸载", "运行", "执行命令", "install ", "uninstall ", "run command"):
		intent.Class = ClassOperate
		intent.Target = input.TargetHint
		if intent.Target == "" {
			intent.Target = extractTarget(text)
		}
		intent.Confidence = 0.7
		intent.Reason = "text asks to operate an installed capability"
	default:
		intent.Class = ClassChat
		intent.Confidence = 0.6
	}
	if input.Explicit {
		intent.Confidence = minFloat(1, intent.Confidence+0.1)
	}
	intent.Actionable = intent.Class != ClassChat
	if err := intent.Validate(); err != nil {
		return InteractionIntent{}, err
	}
	return intent, nil
}

func minFloat(left, right float64) float64 {
	if left < right {
		return left
	}
	return right
}
