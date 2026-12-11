package chat

import (
	"strings"
	"testing"
)

// TestBubbleMessageInstructionScopedToRequest 守住生产组装路径中的气泡分隔符
// 作用域：只允许出现在系统前缀，绝不泄漏进历史或用户消息。
func TestBubbleMessageInstructionScopedToRequest(t *testing.T) {
	for _, style := range []string{"", "flow", "bubble"} {
		ctx, inference, _ := cachePromptFixture(t, "bubble-style-"+style, 0)
		inference.MessageStyle = style
		messages, err := ownedPromptContext(ctx, inference)
		if err != nil {
			t.Fatal(err)
		}
		if len(messages) == 0 || messages[0]["role"] != "system" {
			t.Fatalf("missing system prompt for %q", style)
		}
		system, _ := messages[0]["content"].(string)
		if strings.Contains(system, "[AMITIA_BR]") != (style == "bubble") {
			t.Fatalf("incorrect delimiter instruction for %q", style)
		}
		if !strings.Contains(system, "负责项目资料整理的中文助手") || !strings.Contains(system, "回答只依据已提供资料") {
			t.Fatalf("character instructions were lost for %q", style)
		}
		for _, message := range messages[1:] {
			content, _ := message["content"].(string)
			if strings.Contains(content, "[AMITIA_BR]") {
				t.Fatalf("delimiter instruction leaked into %q message for %q", message["role"], style)
			}
		}
	}
}

func TestNormalizeMessageStyle(t *testing.T) {
	for input, expected := range map[string]string{"": "flow", "flow": "flow", " bubble ": "bubble", "BUBBLE": "bubble"} {
		actual, err := NormalizeMessageStyle(input)
		if err != nil || actual != expected {
			t.Fatalf("%q normalized to %q: %v", input, actual, err)
		}
	}
	if _, err := NormalizeMessageStyle("arbitrary prompt"); err == nil {
		t.Fatal("invalid style accepted")
	}
}
