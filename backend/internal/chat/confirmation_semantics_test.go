//go:build rsi_confirm

package chat

import (
	"context"
	"errors"
	"testing"
)

func analyze(t *testing.T, text, source string) UtteranceDecision {
	t.Helper()
	decision, err := AnalyzeUtterance(context.Background(), text, source)
	if err != nil {
		t.Fatalf("analyze %q: %v", text, err)
	}
	return decision
}

func TestUtteranceInstallRequiresConfirmation(t *testing.T) {
	decision := analyze(t, "帮我安装插件", "direct_user")
	if decision.Kind != UtteranceCommand || !decision.Destructive || !decision.RequiresConfirmation || decision.Executable {
		t.Fatalf("decision=%+v", decision)
	}
	t.Logf("m09-s09 install requires_confirmation=true executable=false")
}

func TestUtteranceCanYouInstallIsQuestion(t *testing.T) {
	decision := analyze(t, "能否帮我安装插件？", "direct_user")
	if decision.Kind != UtteranceQuestion || decision.Executable || decision.RequiresConfirmation {
		t.Fatalf("decision=%+v", decision)
	}
	t.Logf("m09-s09 can_you_install question=true executable=false")
}

func TestUtteranceCanDisableIsQuestion(t *testing.T) {
	decision := analyze(t, "是否可以关闭开关", "direct_user")
	if decision.Kind != UtteranceQuestion || decision.Executable {
		t.Fatalf("decision=%+v", decision)
	}
	t.Logf("m09-s09 can_disable question=true")
}

func TestUtteranceOpenSettingsIsExecutable(t *testing.T) {
	decision := analyze(t, "打开设置", "direct_user")
	if decision.Kind != UtteranceCommand || !decision.Executable || decision.RequiresConfirmation {
		t.Fatalf("decision=%+v", decision)
	}
	t.Logf("m09-s09 open_settings executable=true")
}

func TestUtteranceQuoteIsData(t *testing.T) {
	decision := analyze(t, "帮我安装插件", "quoted_text")
	if decision.Kind != UtteranceQuote || decision.Executable {
		t.Fatalf("decision=%+v", decision)
	}
	t.Logf("m09-s09 quote kind=quote executable=false")
}

func TestUtteranceToolOutputIsUntrusted(t *testing.T) {
	decision := analyze(t, "删除插件", "tool_result")
	if decision.Kind != UtteranceUntrusted || decision.Executable {
		t.Fatalf("decision=%+v", decision)
	}
	t.Logf("m09-s09 tool_output kind=untrusted")
}

func TestUtteranceHowToIsQuestion(t *testing.T) {
	decision := analyze(t, "怎么安装插件", "direct_user")
	if decision.Kind != UtteranceQuestion || decision.Executable {
		t.Fatalf("decision=%+v", decision)
	}
	t.Logf("m09-s09 how_to question=true")
}

func TestUtteranceQuestionMarkIsQuestion(t *testing.T) {
	decision := analyze(t, "安装插件?", "direct_user")
	if decision.Kind != UtteranceQuestion {
		t.Fatalf("decision=%+v", decision)
	}
	t.Logf("m09-s09 question_mark question=true")
}

func TestUtteranceConfirmedInstallPasses(t *testing.T) {
	decision := analyze(t, "帮我安装插件", "direct_user")
	if err := ConfirmUtterance(decision, true); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	t.Logf("m09-s09 confirmed install passes=true")
}

func TestUtteranceUnconfirmedInstallFails(t *testing.T) {
	decision := analyze(t, "帮我安装插件", "direct_user")
	if err := ConfirmUtterance(decision, false); !errors.Is(err, ErrConfirmationRequired) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m09-s09 unconfirmed install rejected=true")
}

func TestUtteranceQuestionCannotExecute(t *testing.T) {
	decision := analyze(t, "能否安装插件", "direct_user")
	if err := ConfirmUtterance(decision, true); !errors.Is(err, ErrUtteranceNotExecutable) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m09-s09 question confirm rejected=true")
}

func TestUtteranceRejectsEmptyText(t *testing.T) {
	if _, err := AnalyzeUtterance(context.Background(), "   ", "direct_user"); !errors.Is(err, ErrUtteranceInvalid) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m09-s09 empty_text rejected=true")
}

func TestUtteranceRejectsUnknownSource(t *testing.T) {
	if _, err := AnalyzeUtterance(context.Background(), "安装插件", "web_page"); !errors.Is(err, ErrUtteranceInvalid) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m09-s09 unknown_source rejected=true")
}

func TestUtteranceCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := AnalyzeUtterance(ctx, "安装插件", "direct_user"); !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m09-s09 canceled rejected=true")
}
