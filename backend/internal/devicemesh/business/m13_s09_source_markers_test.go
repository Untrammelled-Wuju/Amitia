package business

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/u-ai/backend/internal/devicemesh/coordination"
	kernelsqlite "github.com/u-ai/backend/internal/extension/kernel/persistence/sqlite"
)

type a13VectorModel struct {
	*testModel
	mu     sync.Mutex
	inputs []string
}

func (m *a13VectorModel) OwnedQueryVector(_ context.Context, text string) ([]float32, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.inputs = append(m.inputs, text)
	return []float32{0.25, 0.5}, "m13-vector-fingerprint", nil
}

func (m *a13VectorModel) lastInput() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.inputs) == 0 {
		return ""
	}
	return m.inputs[len(m.inputs)-1]
}

func a13EngineHarness(t *testing.T) (*Engine, *sql.DB, *a13VectorModel) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "kernel.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := kernelsqlite.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO kernel_devices(device_id,space_id,trust_state,created_at,last_seen_at) VALUES('a','core','trusted','now','now')`); err != nil {
		t.Fatal(err)
	}
	model := &a13VectorModel{testModel: &testModel{}}
	data := testDataPort{db: db, role: coordination.Role{ID: "role", Revision: 1, Profile: json.RawMessage(`{"characterId":"role","name":"device-role"}`)}, attachmentBytes: map[string][]byte{}}
	return NewEngine(coordination.NewService(db), data, model), db, model
}

func a13CreateMemory(t *testing.T, engine *Engine, request *Request, key, value string) map[string]json.RawMessage {
	t.Helper()
	if request.ExpectedScope == nil {
		view, err := engine.Query(t.Context(), *request, coordination.DataQuery{Management: true, ResourceKind: "memory"})
		if err != nil {
			t.Fatal(err)
		}
		request.ExpectedScope = &view.Scope
	}
	created, err := engine.ManageOwnedMemory(t.Context(), *request, MemoryManagementInput{Action: "create", Key: key, Value: value, RetentionLevel: 3, Importance: 7})
	if err != nil {
		t.Fatal(err)
	}
	for _, resource := range created.Resources {
		if resource.Kind != "memory" {
			continue
		}
		var document map[string]json.RawMessage
		if err := json.Unmarshal(resource.Body, &document); err != nil {
			t.Fatal(err)
		}
		var content map[string]json.RawMessage
		if err := json.Unmarshal(document["content"], &content); err != nil {
			t.Fatal(err)
		}
		return content
	}
	t.Fatal("记忆写入没有产出记忆资源")
	return nil
}

func TestM13S09MarkerKeysFixed(t *testing.T) {
	expected := []string{"source", "sourceRef", "reflection", "userCorrection"}
	if !reflect.DeepEqual(MemorySourceMarkerKeys(), expected) {
		t.Fatalf("来源标记键集合漂移: %v", MemorySourceMarkerKeys())
	}
	if MemorySourceKey != expected[0] || MemorySourceRefKey != expected[1] || MemorySourceReflectionKey != expected[2] || MemorySourceCorrectionKey != expected[3] {
		t.Fatal("来源标记键常量与集合不一致")
	}
}

func TestM13S09MarkerValuesFixed(t *testing.T) {
	expected := []MemorySource{MemorySourceManual, MemorySourceReviewed, MemorySourceReflection, MemorySourceUserCorrection, MemorySourceImport}
	if !reflect.DeepEqual(MemorySources(), expected) {
		t.Fatalf("来源标记取值漂移: %v", MemorySources())
	}
	if string(MemorySourceManual) != "manual" || string(MemorySourceReviewed) != "reviewed" || string(MemorySourceReflection) != "reflection" || string(MemorySourceUserCorrection) != "user_correction" || string(MemorySourceImport) != "import" {
		t.Fatal("来源标记字面量漂移")
	}
}

func TestM13S09SingleConstructor(t *testing.T) {
	markers, err := NewMemorySourceMarkers(MemorySourceReflection, " reflection/1 ")
	if err != nil {
		t.Fatal(err)
	}
	content := markers.Content()
	if content[MemorySourceKey] != "reflection" || content[MemorySourceRefKey] != "reflection/1" || content[MemorySourceReflectionKey] != true {
		t.Fatalf("单点构造函数输出异常: %+v", content)
	}
	if _, exists := content[MemorySourceCorrectionKey]; exists {
		t.Fatal("反思来源写入了纠正标记")
	}
	if _, err := NewMemorySourceMarkers(MemorySource("guessed"), ""); err == nil {
		t.Fatal("未知来源被接受")
	}
	if (MemorySourceMarkers{}).Content() != nil {
		t.Fatal("空标记产出了正文")
	}
}

func TestM13S09MarkerWritesDefaultOn(t *testing.T) {
	SetMemorySourceMarkerWrites(MemorySourceMarkerWriteDefault)
	if !MemorySourceMarkerWriteDefault {
		t.Fatal("来源标记写入默认未开启")
	}
	if MemorySourceMarkerWritesEnabled() != MemorySourceMarkerWriteDefault {
		t.Fatal("运行时开关与默认值不一致")
	}
}

func TestM13S09MarkerWrittenOnlyWhenEnabled(t *testing.T) {
	engine, _, _ := a13EngineHarness(t)
	request := Request{SpaceID: "core", DeviceID: "a", CoreID: "core", RoleID: "role", RequestID: "m13-s09-on"}
	SetMemorySourceMarkerWrites(true)
	t.Cleanup(func() { SetMemorySourceMarkerWrites(MemorySourceMarkerWriteDefault) })
	enabled := a13CreateMemory(t, engine, &request, "饮品", "喜欢茶")
	if MemoryText(enabled, MemorySourceKey) != "manual" || MemoryText(enabled, MemorySourceRefKey) != "m13-s09-on" {
		t.Fatalf("开启后缺少来源标记: %v", enabled)
	}
	SetMemorySourceMarkerWrites(false)
	request.RequestID = "m13-s09-off"
	disabled := a13CreateMemory(t, engine, &request, "饮品二", "喜欢咖啡")
	if _, exists := disabled[MemorySourceRefKey]; exists {
		t.Fatalf("关闭后仍写入来源引用: %v", disabled)
	}
	if MemoryText(disabled, MemorySourceKey) != "manual" {
		t.Fatalf("关闭后来源取值漂移: %v", disabled)
	}
}

func TestM13S09MarkersNeverReachValueFallback(t *testing.T) {
	markers := map[string]json.RawMessage{MemorySourceKey: body("manual"), MemorySourceRefKey: body("request/1"), MemorySourceReflectionKey: body(true), MemorySourceCorrectionKey: body(true)}
	if value := MemoryValue(markers); value != "" {
		t.Fatalf("纯标记正文被当作取值: %q", value)
	}
	withValue := map[string]json.RawMessage{"value": body("茶")}
	for key, raw := range markers {
		withValue[key] = raw
	}
	if value := MemoryValue(withValue); value != "茶" {
		t.Fatalf("标记干扰了正文取值: %q", value)
	}
	fallback := map[string]json.RawMessage{"attributeName": body("饮品"), "customFact": body("未知")}
	for key, raw := range markers {
		fallback[key] = raw
	}
	if value := MemoryValue(fallback); strings.Contains(value, MemorySourceRefKey) || strings.Contains(value, MemorySourceReflectionKey) || strings.Contains(value, MemorySourceCorrectionKey) {
		t.Fatalf("标记漏进了值回退结果: %q", value)
	}
}

func TestM13S09MarkersEnterEmbeddingInputOnlyWhenEnabled(t *testing.T) {
	engine, _, model := a13EngineHarness(t)
	request := Request{SpaceID: "core", DeviceID: "a", CoreID: "core", RoleID: "role", RequestID: "m13-s09-vector-off"}
	SetMemorySourceMarkerWrites(false)
	a13CreateMemory(t, engine, &request, "饮品", "喜欢茶")
	if input := model.lastInput(); strings.Contains(input, MemorySourceRefKey) || strings.Contains(input, MemorySourceReflectionKey) {
		t.Fatalf("默认关闭时向量输入含来源标记: %s", input)
	}
	SetMemorySourceMarkerWrites(true)
	t.Cleanup(func() { SetMemorySourceMarkerWrites(MemorySourceMarkerWriteDefault) })
	request.RequestID = "m13-s09-vector-on"
	a13CreateMemory(t, engine, &request, "饮品三", "喜欢红茶")
	if input := model.lastInput(); !strings.Contains(input, MemorySourceRefKey) {
		t.Fatalf("开启后向量输入应包含来源引用: %s", input)
	}
}

func TestM13S09MarkerKeysRegistered(t *testing.T) {
	registered := map[string]bool{}
	for _, key := range MemoryContentMetadataKeys() {
		registered[key] = true
	}
	for _, key := range append(MemorySourceMarkerKeys(), MemoryEvolutionContentKey) {
		if !registered[key] {
			t.Fatalf("元数据键 %s 未登记到 MemoryValue 白名单", key)
		}
	}
}

func TestM13S09MarkersAddNoKind(t *testing.T) {
	_, db, _ := a13EngineHarness(t)
	store := coordination.NewOwnershipStore(db, "a")
	for _, kind := range MemorySourceMarkerKeys() {
		if coordination.MemoryKind(kind) || coordination.CoreOwnedKind(kind) {
			t.Fatalf("来源标记引入了新的资源类型 %s", kind)
		}
		if _, err := store.Get(context.Background(), kind, "memory/1"); !errors.Is(err, coordination.ErrWrongOwner) {
			t.Fatalf("来源标记键被当作资源类型接受 %s: %v", kind, err)
		}
	}
}

func TestM13S09ReflectionMarkerSet(t *testing.T) {
	markers, err := NewMemorySourceMarkers(MemorySourceReflection, "")
	if err != nil {
		t.Fatal(err)
	}
	content := markers.Content()
	if len(content) != 2 || content[MemorySourceReflectionKey] != true || content[MemorySourceKey] != "reflection" {
		t.Fatalf("反思标记集合异常: %+v", content)
	}
	if markers.UserCorrection {
		t.Fatal("反思来源被标记为纠正")
	}
}

func TestM13S09CorrectionMarkerSeparated(t *testing.T) {
	correction, err := NewMemorySourceMarkers(MemorySourceUserCorrection, "correction/1")
	if err != nil {
		t.Fatal(err)
	}
	if !correction.UserCorrection || correction.Reflection || correction.Content()[MemorySourceKey] != "user_correction" {
		t.Fatalf("纠正标记异常: %+v", correction.Content())
	}
	for _, source := range []MemorySource{MemorySourceReviewed, MemorySourceManual, MemorySourceImport} {
		other, err := NewMemorySourceMarkers(source, "")
		if err != nil {
			t.Fatal(err)
		}
		if other.UserCorrection || other.Reflection || other.Content()[MemorySourceReflectionKey] != nil || other.Content()[MemorySourceCorrectionKey] != nil {
			t.Fatalf("来源 %s 误带标记: %+v", source, other.Content())
		}
	}
}

func TestM13S09RefBounded(t *testing.T) {
	if _, err := NewMemorySourceMarkers(MemorySourceManual, strings.Repeat("长", MemorySourceRefLimit)); err != nil {
		t.Fatalf("边界内引用被拒绝: %v", err)
	}
	if _, err := NewMemorySourceMarkers(MemorySourceManual, strings.Repeat("长", MemorySourceRefLimit+1)); err == nil {
		t.Fatal("超限引用被接受")
	}
	if _, err := NewMemorySourceMarkers(MemorySourceManual, "bad\x00ref"); err == nil {
		t.Fatal("含非法字符的引用被接受")
	}
}
