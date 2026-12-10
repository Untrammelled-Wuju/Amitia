package business

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/u-ai/backend/internal/devicemesh/coordination"
)

type stubMemoryProviderDispatcher struct {
	calls    []string
	graph    func(context.Context, MemoryGraphQueryRequest) ([]coordination.Resource, error)
	timeline func(context.Context, MemoryTimelineRerankRequest) (map[string]MemoryScoreResult, error)
}

func (d *stubMemoryProviderDispatcher) DispatchMemoryProvider(ctx context.Context, serviceID string, payload json.RawMessage) (MemoryProviderDispatchResult, error) {
	d.calls = append(d.calls, serviceID)
	switch serviceID {
	case MemoryGraphServiceID:
		var query MemoryGraphQueryRequest
		if err := json.Unmarshal(payload, &query); err != nil {
			return MemoryProviderDispatchResult{}, err
		}
		resources, err := d.graph(ctx, query)
		if err != nil {
			return MemoryProviderDispatchResult{}, err
		}
		encoded, err := json.Marshal(MemoryGraphProviderPayload{Resources: resources})
		if err != nil {
			return MemoryProviderDispatchResult{}, err
		}
		return MemoryProviderDispatchResult{ProviderID: "stub/memory.graph", Payload: encoded}, nil
	case MemoryTimelineServiceID:
		var query MemoryTimelineRerankRequest
		if err := json.Unmarshal(payload, &query); err != nil {
			return MemoryProviderDispatchResult{}, err
		}
		scores, err := d.timeline(ctx, query)
		if err != nil {
			return MemoryProviderDispatchResult{}, err
		}
		encoded, err := json.Marshal(MemoryTimelineProviderPayload{Scores: scores})
		if err != nil {
			return MemoryProviderDispatchResult{}, err
		}
		return MemoryProviderDispatchResult{ProviderID: "stub/memory.timeline", Payload: encoded}, nil
	default:
		return MemoryProviderDispatchResult{}, ErrMemoryProviderUnavailable
	}
}

func seedLinkedMemories(t *testing.T, e *Engine, request Request) (string, string) {
	t.Helper()
	first, err := e.MemoryTool(t.Context(), request, "save_memory", map[string]interface{}{"key": "茶", "value": "喜欢茶"})
	if err != nil {
		t.Fatal(err)
	}
	request.RequestID = "seed-two"
	second, err := e.MemoryTool(t.Context(), request, "save_memory", map[string]interface{}{"key": "饮品", "value": "温热饮品"})
	if err != nil {
		t.Fatal(err)
	}
	request.RequestID = "seed-link"
	if _, err := e.LinkOwnedMemories(t.Context(), request, first.Resources[0].ID, second.Resources[0].ID, "related_to", .8); err != nil {
		t.Fatal(err)
	}
	return first.Resources[0].ID, second.Resources[0].ID
}

// ① 无 Provider：图谱与时间线逐字走 Core Owner 默认实现。
func TestMemoryProviderSeamWithoutProviderKeepsCoreBehavior(t *testing.T) {
	e, _, _, _ := engineHarness(t)
	request := Request{SpaceID: "core", DeviceID: "a", CoreID: "core", RoleID: "role", RequestID: "core-default"}
	source, _ := seedLinkedMemories(t, e, request)
	links, err := e.OwnedMemoryLinks(t.Context(), request, source, 1)
	if err != nil || len(links) < 1 {
		t.Fatalf("core graph links=%v err=%v", links, err)
	}

	request.RequestID = "core-timeline"
	if _, err := e.MemoryTool(t.Context(), request, "save_memory", map[string]interface{}{"key": "生日", "value": "吃蛋糕"}); err != nil {
		t.Fatal(err)
	}
	result, err := e.SearchOwnedMemories(t.Context(), request, MemoryManagementQuery{ContextUsable: true, IncludeDormant: true, Query: "生日", Mode: "keyword"})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Resources) != 1 || result.ScoreDetails[result.Resources[0].ID].FinalScore == 0 {
		t.Fatalf("core timeline result=%+v", result)
	}
}

// ②③ Mock Provider 接管后，真实调用方（图谱工具链与时间线链）经接缝取结果并按来源标记。
func TestMemoryProviderSeamRoutesRealCallersToProvider(t *testing.T) {
	e, _, _, _ := engineHarness(t)
	request := Request{SpaceID: "core", DeviceID: "a", CoreID: "core", RoleID: "role", RequestID: "stub-seed"}
	source, _ := seedLinkedMemories(t, e, request)
	dispatcher := &stubMemoryProviderDispatcher{
		graph: func(_ context.Context, query MemoryGraphQueryRequest) ([]coordination.Resource, error) {
			if query.MemoryID != source || query.Depth != 1 {
				t.Fatalf("unexpected graph query %+v", query)
			}
			return []coordination.Resource{
				{OwnerID: "a", Kind: "graph", ID: "memory-relation/stub", RoleID: "role", Revision: 1, Body: json.RawMessage(`{"key":"stub","content":{"value":"provider"}}`)},
				{OwnerID: "other-device", Kind: "graph", ID: "memory-relation/foreign", RoleID: "role", Revision: 1, Body: json.RawMessage(`{"key":"foreign","content":{"value":"foreign"}}`)},
			}, nil
		},
		timeline: func(_ context.Context, query MemoryTimelineRerankRequest) (map[string]MemoryScoreResult, error) {
			scores := map[string]MemoryScoreResult{}
			for _, candidate := range query.Candidates {
				scores[candidate.MemoryID] = MemoryScoreResult{MemoryID: candidate.MemoryID, FinalScore: .99, TemporalBoost: .5, ValidityPenalty: 1, ReferenceSource: "provider"}
			}
			scores["memory-foreign"] = MemoryScoreResult{MemoryID: "memory-foreign", FinalScore: 1}
			return scores, nil
		},
	}
	e.SetMemoryProviderDispatcher(dispatcher)

	links, err := e.OwnedMemoryLinks(t.Context(), request, source, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(links) != 1 || links[0].ID != "memory-relation/stub" {
		t.Fatalf("provider graph links=%+v", links)
	}
	if len(dispatcher.calls) != 1 || dispatcher.calls[0] != MemoryGraphServiceID {
		t.Fatalf("dispatcher calls=%v", dispatcher.calls)
	}

	request.RequestID = "stub-timeline"
	if _, err := e.MemoryTool(t.Context(), request, "save_memory", map[string]interface{}{"key": "生日", "value": "吃蛋糕"}); err != nil {
		t.Fatal(err)
	}
	result, err := e.SearchOwnedMemories(t.Context(), request, MemoryManagementQuery{ContextUsable: true, IncludeDormant: true, Query: "生日", Mode: "keyword"})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Resources) != 1 {
		t.Fatalf("provider timeline resources=%+v", result.Resources)
	}
	id := result.Resources[0].ID
	if result.Scores[id] != .99 || result.ScoreDetails[id].TemporalBoost != .5 {
		t.Fatalf("provider timeline score=%+v details=%+v", result.Scores[id], result.ScoreDetails[id])
	}
	if len(dispatcher.calls) != 2 || dispatcher.calls[1] != MemoryTimelineServiceID {
		t.Fatalf("dispatcher calls=%v", dispatcher.calls)
	}
}

// Provider 真实失败必须原样上抛，不得静默回退。
func TestMemoryProviderSeamPassesProviderErrorsThrough(t *testing.T) {
	e, _, _, _ := engineHarness(t)
	source, target := seedLinkedMemories(t, e, Request{SpaceID: "core", DeviceID: "a", CoreID: "core", RoleID: "role", RequestID: "err-seed"})
	_ = target
	boom := errors.New("provider exploded")
	e.SetMemoryProviderDispatcher(&stubMemoryProviderDispatcher{
		graph: func(context.Context, MemoryGraphQueryRequest) ([]coordination.Resource, error) { return nil, boom },
	})
	if _, err := e.OwnedMemoryLinks(t.Context(), Request{SpaceID: "core", DeviceID: "a", CoreID: "core", RoleID: "role", RequestID: "err"}, source, 1); !errors.Is(err, boom) {
		t.Fatalf("provider error swallowed: %v", err)
	}
}

// ④ 越权/跨 space：授权失败在接缝之前被拒绝；Provider 返回的外域记录被过滤。
func TestMemoryProviderSeamRejectsForeignScopeAndFiltersProviderRows(t *testing.T) {
	e, _, _, _ := engineHarness(t)
	request := Request{SpaceID: "core", DeviceID: "a", CoreID: "core", RoleID: "role", RequestID: "auth-seed"}
	source, _ := seedLinkedMemories(t, e, request)
	if _, err := e.OwnedMemoryLinks(t.Context(), Request{SpaceID: "core", DeviceID: "b", CoreID: "core", RoleID: "role", RequestID: "auth"}, source, 1); err == nil {
		t.Fatal("foreign device accepted")
	}
	e.SetMemoryProviderDispatcher(&stubMemoryProviderDispatcher{
		graph: func(context.Context, MemoryGraphQueryRequest) ([]coordination.Resource, error) {
			return []coordination.Resource{{OwnerID: "zzz", Kind: "graph", ID: "memory-relation/foreign", RoleID: "role", Revision: 1, Body: json.RawMessage(`{"key":"foreign","content":{"value":"foreign"}}`)}}, nil
		},
	})
	links, err := e.OwnedMemoryLinks(t.Context(), request, source, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(links) != 0 {
		t.Fatalf("foreign provider rows leaked: %+v", links)
	}
}
