package business

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestM13S02LearningRequestDetected(t *testing.T) {
	for _, text := range []string{
		"希望你以后学会先确认再动手",
		"下次别再犯同样的错误",
		"你要学会自己判断",
		"你以后改进一下处理方式",
		"you should learn to ask before editing",
		"别再这样了，你下次要注意",
	} {
		intent := ClassifyEvolutionIntent(text)
		if !intent.Detected {
			t.Fatalf("未识别学习意图 %q signals=%v", text, intent.Signals)
		}
		if intent.DedupeKey == "" || intent.Normalized == "" {
			t.Fatalf("缺少去重键 %q intent=%+v", text, intent)
		}
	}
}

func TestM13S02SameTextSameResult(t *testing.T) {
	text := "希望你以后学会先确认再动手"
	baseline := ClassifyEvolutionIntent(text)
	for attempt := 0; attempt < 64; attempt++ {
		if current := ClassifyEvolutionIntent(text); !reflect.DeepEqual(current, baseline) {
			t.Fatalf("第 %d 次分类结果漂移: %+v 与 %+v", attempt, current, baseline)
		}
	}
	if baseline.Signals == nil || len(baseline.Signals) == 0 {
		t.Fatal("识别到意图却缺少命中信号")
	}
}

func TestM13S02NonIntentNotDetected(t *testing.T) {
	for _, text := range []string{
		"",
		"   ",
		"我喜欢喝茶",
		"今天天气不错",
		"你能帮我改进这段代码吗",
		"帮我改进这个方案",
		"你叫什么名字",
		"记住我喜欢茶",
		"这篇文章写得不错",
		"下次一起去吃饭",
	} {
		if intent := ClassifyEvolutionIntent(text); intent.Detected {
			t.Fatalf("非意图文本被误判 %q signals=%v", text, intent.Signals)
		}
	}
}

func TestM13S02NormalizationStable(t *testing.T) {
	if got := NormalizeEvolutionText("　下次　别再犯！"); got != "下次 别再犯" {
		t.Fatalf("全角与空白未归一: %q", got)
	}
	if got := NormalizeEvolutionText("ＡＢＣ　ＸＹＺ"); got != "abc xyz" {
		t.Fatalf("全角字母未归一: %q", got)
	}
	if got := NormalizeEvolutionText("下次别再犯！！！"); got != "下次别再犯" {
		t.Fatalf("标点未剥离: %q", got)
	}
	if got := NormalizeEvolutionText(" \u200b 你 好 "); got != "你 好" {
		t.Fatalf("零宽字符未剥离: %q", got)
	}
}

func TestM13S02DedupeKeyStable(t *testing.T) {
	base := EvolutionIntentDedupeKey("希望你以后学会先确认再动手")
	if base == "" {
		t.Fatal("去重键为空")
	}
	for _, variant := range []string{"希望你以后学会先确认再动手。", "  希望你以后学会先确认再动手  ", "希望你以后学会先确认再动手！"} {
		if EvolutionIntentDedupeKey(variant) != base {
			t.Fatalf("规范化后去重键不一致 %q", variant)
		}
	}
	if EvolutionIntentDedupeKey("下次别再犯同样的错误") == base {
		t.Fatal("不同文本得到同一去重键")
	}
	if EvolutionIntentDedupeKey("") != "" || EvolutionIntentDedupeKey("   ") != "" {
		t.Fatal("空文本产生了去重键")
	}
	if len(base) != 32 {
		t.Fatalf("去重键长度漂移: %d", len(base))
	}
}

func TestM13S02ExplicitPhraseDetected(t *testing.T) {
	for _, text := range []string{"记住这个教训", "吸取这次教训", "learn from this"} {
		if intent := ClassifyEvolutionIntent(text); !intent.Detected {
			t.Fatalf("显式教训表述未识别 %q", text)
		}
	}
	if intent := ClassifyEvolutionIntent("记住这个教训"); len(intent.Signals) == 0 || !strings.HasPrefix(intent.Signals[0], "strong:") {
		t.Fatalf("显式表述未产生强信号: %v", intent.Signals)
	}
}

func TestM13S02DedupeDefaultOn(t *testing.T) {
	if !MemoryEvolutionIntentDedupeDefault {
		t.Fatal("演进意图去重默认未开启")
	}
	if MemoryEvolutionIntentDedupeEnabled() != MemoryEvolutionIntentDedupeDefault {
		t.Fatal("运行时开关与默认值不一致")
	}
}

func TestM13S02DuplicateSubmissionSuppressed(t *testing.T) {
	engine, _, _, model := engineHarness(t)
	model.extract = func(context.Context, Inference, Generation) ([]DerivedMemory, error) { return nil, nil }
	request := Request{SpaceID: "core", DeviceID: "a", CoreID: "core", RoleID: "role", RequestID: "m13-s02-seed", ConversationID: "chat", Message: "以后先确认再动手"}
	if _, err := engine.Run(t.Context(), request); err != nil {
		t.Fatal(err)
	}
	SetMemoryEvolutionIntentDedupe(true)
	t.Cleanup(func() { SetMemoryEvolutionIntentDedupe(MemoryEvolutionIntentDedupeDefault) })
	value := "希望你以后学会先确认再动手"
	request.RequestID = "m13-s02-first"
	first, err := engine.SubmitMemoryCandidate(t.Context(), request, MemoryCandidateInput{Key: "协作方式", Value: value, MemoryType: "habit", Importance: 7})
	if err != nil || len(first.Resources) != 1 {
		t.Fatalf("首次提交失败: %+v %v", first, err)
	}
	request.RequestID = "m13-s02-second"
	second, err := engine.SubmitMemoryCandidate(t.Context(), request, MemoryCandidateInput{Key: "协作方式", Value: value + "！", MemoryType: "habit", Importance: 7})
	if err != nil || len(second.Resources) != 1 {
		t.Fatalf("重复提交失败: %+v %v", second, err)
	}
	if second.Resources[0].ID != first.Resources[0].ID {
		t.Fatalf("同一文本产生了第二条候选: %s 与 %s", second.Resources[0].ID, first.Resources[0].ID)
	}
	pending := countPendingCandidates(t, engine, request)
	if pending != 1 {
		t.Fatalf("pending 候选数量=%d，期望 1", pending)
	}
}

func TestM13S02SuppressionWhenDisabled(t *testing.T) {
	engine, _, _, model := engineHarness(t)
	model.extract = func(context.Context, Inference, Generation) ([]DerivedMemory, error) { return nil, nil }
	SetMemoryEvolutionIntentDedupe(false)
	t.Cleanup(func() { SetMemoryEvolutionIntentDedupe(MemoryEvolutionIntentDedupeDefault) })
	request := Request{SpaceID: "core", DeviceID: "a", CoreID: "core", RoleID: "role", RequestID: "m13-s02-off-seed", ConversationID: "chat", Message: "以后先确认再动手"}
	if _, err := engine.Run(t.Context(), request); err != nil {
		t.Fatal(err)
	}
	value := "希望你以后学会先确认再动手"
	request.RequestID = "m13-s02-off-first"
	first, err := engine.SubmitMemoryCandidate(t.Context(), request, MemoryCandidateInput{Key: "协作方式", Value: value, MemoryType: "habit", Importance: 7})
	if err != nil || len(first.Resources) != 1 {
		t.Fatalf("首次提交失败: %+v %v", first, err)
	}
	request.RequestID = "m13-s02-off-second"
	second, err := engine.SubmitMemoryCandidate(t.Context(), request, MemoryCandidateInput{Key: "协作方式", Value: value, MemoryType: "habit", Importance: 7})
	if err != nil || len(second.Resources) != 1 {
		t.Fatalf("重复提交失败: %+v %v", second, err)
	}
	if second.Resources[0].ID == first.Resources[0].ID {
		t.Fatal("默认关闭时仍然去重")
	}
	if pending := countPendingCandidates(t, engine, request); pending != 2 {
		t.Fatalf("默认关闭时 pending 数量=%d，期望 2", pending)
	}
}

func TestM13S02DedupedCandidateKeepsProvenance(t *testing.T) {
	engine, _, _, model := engineHarness(t)
	model.extract = func(context.Context, Inference, Generation) ([]DerivedMemory, error) { return nil, nil }
	request := Request{SpaceID: "core", DeviceID: "a", CoreID: "core", RoleID: "role", RequestID: "m13-s02-prov-seed", ConversationID: "chat", Message: "以后先确认再动手"}
	if _, err := engine.Run(t.Context(), request); err != nil {
		t.Fatal(err)
	}
	SetMemoryEvolutionIntentDedupe(true)
	t.Cleanup(func() { SetMemoryEvolutionIntentDedupe(MemoryEvolutionIntentDedupeDefault) })
	value := "希望你以后学会先确认再动手"
	request.RequestID = "m13-s02-prov-first"
	if _, err := engine.SubmitMemoryCandidate(t.Context(), request, MemoryCandidateInput{Key: "协作方式", Value: value, MemoryType: "habit", Importance: 7}); err != nil {
		t.Fatal(err)
	}
	request.RequestID = "m13-s02-prov-second"
	replayed, err := engine.SubmitMemoryCandidate(t.Context(), request, MemoryCandidateInput{Key: "协作方式", Value: value, MemoryType: "habit", Importance: 7})
	if err != nil || len(replayed.Resources) != 1 {
		t.Fatalf("去重返回失败: %+v %v", replayed, err)
	}
	var candidate OwnedMemoryCandidate
	if err := json.Unmarshal(replayed.Resources[0].Body, &candidate); err != nil {
		t.Fatal(err)
	}
	if candidate.ProvenanceHash == "" || !strings.Contains(string(replayed.Resources[0].Body), `"dependencies"`) {
		t.Fatalf("去重候选丢失来源证据: %s", string(replayed.Resources[0].Body))
	}
	if candidate.State != "pending" || candidate.Type != "owned-memory-candidate" {
		t.Fatalf("去重候选状态异常: %+v", candidate)
	}
	if replayed.Acknowledgement.Versions["checkpoint/"+candidate.ID] != replayed.Resources[0].Revision {
		t.Fatalf("去重回执版本不一致: %+v", replayed.Acknowledgement.Versions)
	}
}

func TestM13S02DifferentTextNotSuppressed(t *testing.T) {
	engine, _, _, model := engineHarness(t)
	model.extract = func(context.Context, Inference, Generation) ([]DerivedMemory, error) { return nil, nil }
	request := Request{SpaceID: "core", DeviceID: "a", CoreID: "core", RoleID: "role", RequestID: "m13-s02-diff-seed", ConversationID: "chat", Message: "以后先确认再动手"}
	if _, err := engine.Run(t.Context(), request); err != nil {
		t.Fatal(err)
	}
	SetMemoryEvolutionIntentDedupe(true)
	t.Cleanup(func() { SetMemoryEvolutionIntentDedupe(MemoryEvolutionIntentDedupeDefault) })
	request.RequestID = "m13-s02-diff-first"
	first, err := engine.SubmitMemoryCandidate(t.Context(), request, MemoryCandidateInput{Key: "协作方式", Value: "希望你以后学会先确认再动手", MemoryType: "habit", Importance: 7})
	if err != nil || len(first.Resources) != 1 {
		t.Fatalf("首次提交失败: %+v %v", first, err)
	}
	request.RequestID = "m13-s02-diff-second"
	second, err := engine.SubmitMemoryCandidate(t.Context(), request, MemoryCandidateInput{Key: "协作方式", Value: "下次别再犯同样的错误", MemoryType: "habit", Importance: 7})
	if err != nil || len(second.Resources) != 1 {
		t.Fatalf("第二次提交失败: %+v %v", second, err)
	}
	if second.Resources[0].ID == first.Resources[0].ID {
		t.Fatal("不同文本被错误去重")
	}
	if pending := countPendingCandidates(t, engine, request); pending != 2 {
		t.Fatalf("不同文本 pending 数量=%d，期望 2", pending)
	}
}

func TestM13S02NonIntentChannelUnchanged(t *testing.T) {
	engine, _, _, model := engineHarness(t)
	model.extract = func(context.Context, Inference, Generation) ([]DerivedMemory, error) { return nil, nil }
	request := Request{SpaceID: "core", DeviceID: "a", CoreID: "core", RoleID: "role", RequestID: "m13-s02-plain-seed", ConversationID: "chat", Message: "我喜欢喝茶"}
	if _, err := engine.Run(t.Context(), request); err != nil {
		t.Fatal(err)
	}
	SetMemoryEvolutionIntentDedupe(true)
	t.Cleanup(func() { SetMemoryEvolutionIntentDedupe(MemoryEvolutionIntentDedupeDefault) })
	request.RequestID = "m13-s02-plain-first"
	first, err := engine.SubmitMemoryCandidate(t.Context(), request, MemoryCandidateInput{Key: "饮品", Value: "喜欢茶", MemoryType: "preference", Importance: 7})
	if err != nil || len(first.Resources) != 1 {
		t.Fatalf("首次提交失败: %+v %v", first, err)
	}
	request.RequestID = "m13-s02-plain-second"
	second, err := engine.SubmitMemoryCandidate(t.Context(), request, MemoryCandidateInput{Key: "饮品", Value: "喜欢茶", MemoryType: "preference", Importance: 7})
	if err != nil || len(second.Resources) != 1 {
		t.Fatalf("第二次提交失败: %+v %v", second, err)
	}
	if second.Resources[0].ID == first.Resources[0].ID {
		t.Fatal("非意图文本被纳入演进去重")
	}
	if pending := countPendingCandidates(t, engine, request); pending != 2 {
		t.Fatalf("非意图文本 pending 数量=%d，期望 2", pending)
	}
}

func countPendingCandidates(t *testing.T, engine *Engine, request Request) int {
	t.Helper()
	listing, err := engine.ListOwnedMemoryCandidates(t.Context(), request, MemoryManagementQuery{})
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, row := range listing.Resources {
		var candidate OwnedMemoryCandidate
		if err := json.Unmarshal(row.Body, &candidate); err != nil {
			t.Fatal(err)
		}
		if candidate.State == "pending" {
			count++
		}
	}
	return count
}
