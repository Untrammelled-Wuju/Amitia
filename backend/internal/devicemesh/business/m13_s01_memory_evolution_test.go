package business

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/devicemesh/coordination"
)

func TestM13S01MetaRoundtripStable(t *testing.T) {
	content := map[string]json.RawMessage{"value": body("茶"), "memoryType": body("preference")}
	meta := MemoryEvolutionMeta{Goal: "先确认再动手", Trigger: "用户提出改动请求", CounterExamples: []string{"直接改文件", "跳过测试"}, ValidFrom: "2026-11-01", ValidTo: "2026-12-01T00:00:00Z", VerificationState: string(MemoryVerificationVerified), FailureSignature: "未确认即执行"}
	if err := WriteMemoryEvolution(content, meta); err != nil {
		t.Fatal(err)
	}
	first := append(json.RawMessage(nil), content[MemoryEvolutionContentKey]...)
	read, err := ReadMemoryEvolution(content)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(read, meta) {
		t.Fatalf("往返结果不一致: %+v", read)
	}
	if err := WriteMemoryEvolution(content, read); err != nil {
		t.Fatal(err)
	}
	if second := content[MemoryEvolutionContentKey]; string(second) != string(first) {
		t.Fatalf("重复写入字节不稳定: %s 与 %s", second, first)
	}
	if string(content["value"]) != string(body("茶")) {
		t.Fatal("写入演进元数据改动了正文取值")
	}
	interop := map[string]json.RawMessage{}
	if err := WriteMemoryEvolution(interop, MemoryEvolutionMeta{VerificationState: string(MemoryVerificationInvalidated)}); err != nil {
		t.Fatalf("跨状态机校验状态被拒绝: %v", err)
	}
	if read, err := ReadMemoryEvolution(interop); err != nil || read.VerificationState != "invalidated" {
		t.Fatalf("跨状态机校验状态未往返: %+v %v", read, err)
	}
}

func TestM13S01UnknownKeysPreserved(t *testing.T) {
	content := map[string]json.RawMessage{MemoryEvolutionContentKey: json.RawMessage(`{"origin":"m13","goal":"旧目标","nested":{"depth":"1"}}`)}
	if err := WriteMemoryEvolution(content, MemoryEvolutionMeta{Goal: "新目标"}); err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(content[MemoryEvolutionContentKey], &fields); err != nil {
		t.Fatal(err)
	}
	if MemoryText(fields, "origin") != "m13" || string(fields["nested"]) != `{"depth":"1"}` {
		t.Fatalf("未知键丢失: %s", string(content[MemoryEvolutionContentKey]))
	}
	if MemoryText(fields, "goal") != "新目标" {
		t.Fatalf("已知键未更新: %s", string(content[MemoryEvolutionContentKey]))
	}
}

func TestM13S01MissingFieldsTolerated(t *testing.T) {
	for name, content := range map[string]map[string]json.RawMessage{
		"nil":       nil,
		"empty":     {},
		"null":      {MemoryEvolutionContentKey: json.RawMessage(`null`)},
		"absentKey": {"value": body("茶")},
		"emptyObj":  {MemoryEvolutionContentKey: json.RawMessage(`{}`)},
	} {
		meta, err := ReadMemoryEvolution(content)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !meta.Empty() {
			t.Fatalf("%s: 缺字段返回了非空元数据 %+v", name, meta)
		}
	}
	if _, err := ReadMemoryEvolution(map[string]json.RawMessage{MemoryEvolutionContentKey: json.RawMessage(`"字符串"`)}); err == nil {
		t.Fatal("非对象演进元数据未报错")
	}
}

func TestM13S01InvalidMetaRejected(t *testing.T) {
	cases := map[string]MemoryEvolutionMeta{
		"state":   {VerificationState: "guessed"},
		"goal":    {Goal: strings.Repeat("长", memoryEvolutionGoalLimit+1)},
		"trigger": {Trigger: strings.Repeat("长", memoryEvolutionTriggerLimit+1)},
		"failure": {FailureSignature: strings.Repeat("长", memoryEvolutionFailureLimit+1)},
		"example": {CounterExamples: []string{strings.Repeat("长", memoryEvolutionCounterExampleLimit+1)}},
		"from":    {ValidFrom: "昨天"},
		"to":      {ValidTo: "明天"},
	}
	for name, meta := range cases {
		if err := WriteMemoryEvolution(map[string]json.RawMessage{}, meta); err == nil {
			t.Fatalf("%s: 非法元数据被接受", name)
		}
	}
	if err := WriteMemoryEvolution(nil, MemoryEvolutionMeta{Goal: "目标"}); err == nil {
		t.Fatal("空正文被接受")
	}
}

func TestM13S01DocumentWriteIsolated(t *testing.T) {
	document := map[string]json.RawMessage{"key": body("饮品"), "kind": body("fact"), "content": body(map[string]any{"value": "茶", "memoryType": "preference"}), "createdAt": body("2026-11-30T00:00:00Z")}
	meta := MemoryEvolutionMeta{Goal: "偏好稳定", FailureSignature: "推荐了咖啡"}
	if err := WriteMemoryEvolutionDocument(document, meta); err != nil {
		t.Fatal(err)
	}
	if string(document["key"]) != string(body("饮品")) || string(document["kind"]) != string(body("fact")) || string(document["createdAt"]) != string(body("2026-11-30T00:00:00Z")) {
		t.Fatal("文档级写入改动了记忆对象其它字段")
	}
	var content map[string]json.RawMessage
	if err := json.Unmarshal(document["content"], &content); err != nil {
		t.Fatal(err)
	}
	if MemoryText(content, "value") != "茶" || MemoryText(content, "memoryType") != "preference" || len(content) != 3 {
		t.Fatalf("正文写入越界: %s", string(document["content"]))
	}
	read, err := ReadMemoryEvolutionDocument(document)
	if err != nil {
		t.Fatal(err)
	}
	if read.Goal != meta.Goal || read.FailureSignature != meta.FailureSignature {
		t.Fatalf("文档级读取不一致: %+v", read)
	}
}

func TestM13S01ResourceBodyReadable(t *testing.T) {
	entry := MemoryConsumerEntry{Resource: coordination.Resource{Kind: "memory", ID: "memory/1", Revision: 1, Body: body(map[string]any{"key": "饮品", "kind": "fact", "content": map[string]any{"value": "茶", "evolution": map[string]any{"goal": "先确认", "failureSignature": "跳过测试", "counterExamples": []string{"直接改文件"}}}})}}
	meta, err := ReadMemoryEvolutionEntry(entry)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Goal != "先确认" || meta.FailureSignature != "跳过测试" || len(meta.CounterExamples) != 1 {
		t.Fatalf("资源正文读取不一致: %+v", meta)
	}
	if _, err := ReadMemoryEvolutionEntry(MemoryConsumerEntry{Resource: coordination.Resource{Kind: "memory", Body: json.RawMessage(`{}`)}}); err == nil {
		t.Fatal("缺失正文未报错")
	}
}

func TestM13S01NoNewMemoryKind(t *testing.T) {
	for _, kind := range []string{MemoryEvolutionContentKey, "evolution-meta", "memory-evolution"} {
		if coordination.MemoryKind(kind) || coordination.CoreOwnedKind(kind) {
			t.Fatalf("演进元数据引入了新的记忆类型 %s", kind)
		}
	}
	if MemoryEvolutionContentKey != "evolution" {
		t.Fatalf("演进元数据键名漂移: %s", MemoryEvolutionContentKey)
	}
}

func TestM13S01NoNewResourceKind(t *testing.T) {
	_, db, _, _ := engineHarness(t)
	store := coordination.NewOwnershipStore(db, "a")
	if _, err := store.Get(context.Background(), MemoryEvolutionContentKey, "memory/1"); !errors.Is(err, coordination.ErrWrongOwner) {
		t.Fatalf("演进键被当作资源类型接受: %v", err)
	}
	rows, err := db.QueryContext(context.Background(), `SELECT name FROM sqlite_master WHERE type='table'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(strings.ToLower(name), "evolution") {
			t.Fatalf("演进元数据落到了新表 %s", name)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}

func TestM13S01MemoryStructUnchanged(t *testing.T) {
	shape := reflect.TypeOf(Memory{})
	for index := 0; index < shape.NumField(); index++ {
		name := shape.Field(index).Name
		for _, banned := range []string{"Evolution", "Strategy", "VerificationState", "FailureSignature", "CounterExamples"} {
			if strings.Contains(name, banned) {
				t.Fatalf("记忆召回结构被扩展出演进字段 %s", name)
			}
		}
	}
	if MemoryEvolutionKeys() != nil && len(MemoryEvolutionKeys()) != 7 {
		t.Fatalf("演进字段数量漂移: %v", MemoryEvolutionKeys())
	}
}

func TestM13S01ValidWindowOrdering(t *testing.T) {
	if err := WriteMemoryEvolution(map[string]json.RawMessage{}, MemoryEvolutionMeta{ValidFrom: "2026-12-01", ValidTo: "2026-11-01"}); err == nil || !strings.Contains(err.Error(), "早于") {
		t.Fatalf("有效期倒序未拒绝: %v", err)
	}
	if err := WriteMemoryEvolution(map[string]json.RawMessage{}, MemoryEvolutionMeta{ValidFrom: "2026-11-01", ValidTo: "2026-11-01T00:00:00Z"}); err != nil {
		t.Fatalf("同一起始时间被拒绝: %v", err)
	}
}

func TestM13S01CounterExamplesBounded(t *testing.T) {
	examples := make([]string, memoryEvolutionCounterExampleCount)
	for index := range examples {
		examples[index] = "反例"
	}
	if err := WriteMemoryEvolution(map[string]json.RawMessage{}, MemoryEvolutionMeta{CounterExamples: examples}); err != nil {
		t.Fatalf("边界内反例被拒绝: %v", err)
	}
	if err := WriteMemoryEvolution(map[string]json.RawMessage{}, MemoryEvolutionMeta{CounterExamples: append(examples, "多一条")}); err == nil {
		t.Fatal("超限反例被接受")
	}
}

func TestM13S01ClearingRemovesKnownKeys(t *testing.T) {
	content := map[string]json.RawMessage{}
	if err := WriteMemoryEvolution(content, MemoryEvolutionMeta{Goal: "目标", FailureSignature: "特征"}); err != nil {
		t.Fatal(err)
	}
	if _, exists := content[MemoryEvolutionContentKey]; !exists {
		t.Fatal("写入后缺少演进键")
	}
	if err := WriteMemoryEvolution(content, MemoryEvolutionMeta{}); err != nil {
		t.Fatal(err)
	}
	if _, exists := content[MemoryEvolutionContentKey]; exists {
		t.Fatalf("清空后仍保留演进键: %s", string(content[MemoryEvolutionContentKey]))
	}
	unknown := map[string]json.RawMessage{MemoryEvolutionContentKey: json.RawMessage(`{"origin":"m13"}`)}
	if err := WriteMemoryEvolution(unknown, MemoryEvolutionMeta{}); err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(unknown[MemoryEvolutionContentKey], &fields); err != nil {
		t.Fatal(err)
	}
	if MemoryText(fields, "origin") != "m13" || len(fields) != 1 {
		t.Fatalf("清空误删未知键: %s", string(unknown[MemoryEvolutionContentKey]))
	}
}
