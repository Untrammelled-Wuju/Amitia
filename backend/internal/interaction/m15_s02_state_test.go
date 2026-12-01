//go:build rsi_evolve

package interaction

import (
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
)

const casWorkers = 32

var evolutionAllStates = []EvolutionState{
	EvolutionProposed,
	EvolutionSnapshot,
	EvolutionTrialing,
	EvolutionEvaluated,
	EvolutionPromoted,
	EvolutionRejected,
	EvolutionAbandoned,
	EvolutionInvalidated,
}

func evolutionCandidateAt(id string, state EvolutionState, revision int64) EvolutionCandidate {
	return EvolutionCandidate{
		ID:             id,
		ProposalID:     "evo-prop-" + id,
		SnapshotHash:   "hash-" + id,
		TargetRevision: "rev-1",
		State:          state,
		Revision:       revision,
		CreatedAt:      evolutionTestNow(),
	}
}

func TestM15AS02TransitionTableExhaustive(t *testing.T) {
	if len(validEvolutionTransitions) != len(evolutionAllStates) {
		t.Fatalf("转移表行数=%d 期望 %d", len(validEvolutionTransitions), len(evolutionAllStates))
	}
	for _, from := range evolutionAllStates {
		if !EvolutionStateKnown(from) {
			t.Fatalf("状态 %s 未登记", from)
		}
		edges := validEvolutionTransitions[from]
		declared := make(map[EvolutionState]bool, len(edges))
		for _, to := range edges {
			if declared[to] {
				t.Fatalf("%s→%s 边重复声明", from, to)
			}
			declared[to] = true
			if !EvolutionStateKnown(to) {
				t.Fatalf("%s→%s 目标状态未定义", from, to)
			}
			if EvolutionStateTerminal(from) {
				t.Fatalf("终态 %s 不得有出边 %s", from, to)
			}
			candidate := evolutionCandidateAt("evo-cand-table", from, 7)
			changed, err := candidate.Transition(to)
			if to == from {
				if changed || err != nil {
					t.Fatalf("%s→%s 同态应幂等, changed=%v err=%v", from, to, changed, err)
				}
				if candidate.State != from || candidate.Revision != 7 {
					t.Fatalf("%s→%s 同态改变了状态或版本", from, to)
				}
				continue
			}
			if err != nil {
				t.Fatalf("%s→%s 应合法: %v", from, to, err)
			}
			if !changed || candidate.State != to || candidate.Revision != 8 {
				t.Fatalf("%s→%s 未生效 changed=%v state=%s revision=%d", from, to, changed, candidate.State, candidate.Revision)
			}
		}
		for _, to := range evolutionAllStates {
			if declared[to] || to == from {
				continue
			}
			candidate := evolutionCandidateAt("evo-cand-table", from, 7)
			changed, err := candidate.Transition(to)
			if !errors.Is(err, ErrEvolutionState) {
				t.Fatalf("%s→%s 应被拒绝, err=%v", from, to, err)
			}
			if changed || candidate.State != from || candidate.Revision != 7 {
				t.Fatalf("%s→%s 拒绝后改变了候选", from, to)
			}
			if !strings.Contains(err.Error(), string(from)) || !strings.Contains(err.Error(), string(to)) {
				t.Fatalf("%s→%s 错误文案缺少状态: %v", from, to, err)
			}
		}
	}
}

func TestM15AS02TransitionIdempotentSameState(t *testing.T) {
	for _, state := range evolutionAllStates {
		candidate := evolutionCandidateAt("evo-cand-same", state, 3)
		changed, err := candidate.Transition(state)
		if err != nil {
			t.Fatalf("%s 同态返回错误: %v", state, err)
		}
		if changed {
			t.Fatalf("%s 同态不应变更", state)
		}
		if candidate.State != state || candidate.Revision != 3 {
			t.Fatalf("%s 同态改变了候选 state=%s revision=%d", state, candidate.State, candidate.Revision)
		}
	}
}

func TestM15AS02TerminalStatesRejectEveryTarget(t *testing.T) {
	terminals := []EvolutionState{EvolutionPromoted, EvolutionRejected, EvolutionAbandoned, EvolutionInvalidated}
	for _, terminal := range terminals {
		if !EvolutionStateTerminal(terminal) {
			t.Fatalf("%s 应判定为终态", terminal)
		}
		for _, target := range evolutionAllStates {
			if target == terminal {
				continue
			}
			candidate := evolutionCandidateAt("evo-cand-terminal", terminal, 9)
			changed, err := candidate.Transition(target)
			if !errors.Is(err, ErrEvolutionState) {
				t.Fatalf("终态 %s→%s 应被拒绝, err=%v", terminal, target, err)
			}
			if changed || candidate.State != terminal || candidate.Revision != 9 {
				t.Fatalf("终态 %s→%s 拒绝后仍变更", terminal, target)
			}
		}
	}
}

func TestM15AS02TransitionAdvancesRevisionThroughHappyPath(t *testing.T) {
	candidate := evolutionCandidateAt("evo-cand-path", EvolutionProposed, 1)
	path := []EvolutionState{EvolutionSnapshot, EvolutionTrialing, EvolutionEvaluated, EvolutionPromoted}
	for index, target := range path {
		changed, err := candidate.Transition(target)
		if err != nil {
			t.Fatalf("第 %d 步 %s 失败: %v", index, target, err)
		}
		if !changed {
			t.Fatalf("第 %d 步 %s 未变更", index, target)
		}
		if candidate.Revision != int64(index+2) {
			t.Fatalf("第 %d 步版本=%d 期望 %d", index, candidate.Revision, index+2)
		}
		if candidate.State != target {
			t.Fatalf("第 %d 步状态=%s 期望 %s", index, candidate.State, target)
		}
	}
	if changed, err := candidate.Transition(EvolutionRejected); !errors.Is(err, ErrEvolutionState) || changed {
		t.Fatalf("promoted 后仍可变: changed=%v err=%v", changed, err)
	}
	if !reflect.DeepEqual(ValidEvolutionTransitions(EvolutionProposed), []EvolutionState{EvolutionAbandoned, EvolutionRejected, EvolutionSnapshot}) {
		t.Fatalf("proposed 出边=%v", ValidEvolutionTransitions(EvolutionProposed))
	}
}

func TestM15AS02TransitionRejectsUnknownState(t *testing.T) {
	var nilCandidate *EvolutionCandidate
	if _, err := nilCandidate.Transition(EvolutionSnapshot); !errors.Is(err, ErrEvolutionDomain) {
		t.Fatalf("空候选: %v", err)
	}
	unknown := evolutionCandidateAt("evo-cand-unknown", EvolutionState("ghost"), 1)
	if _, err := unknown.Transition(EvolutionSnapshot); !errors.Is(err, ErrEvolutionState) {
		t.Fatalf("未知当前状态: %v", err)
	}
	valid := evolutionCandidateAt("evo-cand-unknown", EvolutionProposed, 1)
	if _, err := valid.Transition(EvolutionState("")); !errors.Is(err, ErrEvolutionState) {
		t.Fatalf("未知目标状态: %v", err)
	}
}

func TestM15AS02TrialAttemptScope(t *testing.T) {
	candidate := evolutionCandidateAt("evo-cand-trial", EvolutionTrialing, 3)
	changed, err := candidate.TransitionAttempt(EvolutionTrialing, 2, 2)
	if err != nil || changed {
		t.Fatalf("同 attempt 重复进入应幂等: changed=%v err=%v", changed, err)
	}
	if candidate.Revision != 3 {
		t.Fatalf("同 attempt 重复进入改变了版本 %d", candidate.Revision)
	}
	if changed, err := candidate.TransitionAttempt(EvolutionTrialing, 3, 2); !errors.Is(err, ErrEvolutionState) || changed {
		t.Fatalf("跨 attempt 重复进入应拒绝: changed=%v err=%v", changed, err)
	}
	if changed, err := candidate.TransitionAttempt(EvolutionTrialing, 0, 2); !errors.Is(err, ErrEvolutionState) || changed {
		t.Fatalf("非法 attempt 应拒绝: changed=%v err=%v", changed, err)
	}
	if candidate.State != EvolutionTrialing || candidate.Revision != 3 {
		t.Fatalf("拒绝后候选被改动 state=%s revision=%d", candidate.State, candidate.Revision)
	}
	changed, err = candidate.TransitionAttempt(EvolutionEvaluated, 0, 2)
	if err != nil || !changed || candidate.State != EvolutionEvaluated {
		t.Fatalf("trial→evaluated 应放行: changed=%v err=%v state=%s", changed, err, candidate.State)
	}
}

func TestM15AS02CASConcurrentSingleWinner(t *testing.T) {
	store := NewEvolutionStore()
	base := evolutionCandidateAt("evo-cand-cas", EvolutionProposed, 1)
	if err := store.Add(base); err != nil {
		t.Fatalf("写入候选: %v", err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	conflicts := 0
	failures := make([]string, 0)
	for worker := 0; worker < casWorkers; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			next, err := store.TransitionCAS(base.ID, 1, EvolutionSnapshot, EvolutionActorPlanner)
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				successes++
				if next.State != EvolutionSnapshot || next.Revision != 2 {
					failures = append(failures, "成功者状态不正确")
				}
				return
			}
			if errors.Is(err, ErrEvolutionVersion) {
				conflicts++
				return
			}
			failures = append(failures, err.Error())
		}(worker)
	}
	wg.Wait()
	if len(failures) > 0 {
		t.Fatalf("并发 CAS 出现非版本冲突: %v", failures)
	}
	if successes != 1 || conflicts != casWorkers-1 {
		t.Fatalf("并发 CAS 成功=%d 冲突=%d 期望 1/%d", successes, conflicts, casWorkers-1)
	}
	stored, err := store.Get(base.ID)
	if err != nil {
		t.Fatalf("读取候选: %v", err)
	}
	if stored.State != EvolutionSnapshot || stored.Revision != 2 {
		t.Fatalf("最终状态=%s 版本=%d", stored.State, stored.Revision)
	}
	if len(store.Snapshot()) != 1 || store.Count() != 1 {
		t.Fatalf("快照数量=%d 期望 1", len(store.Snapshot()))
	}
}

func TestM15AS02CASActorDeniedKeepsState(t *testing.T) {
	store := NewEvolutionStore()
	base := evolutionCandidateAt("evo-cand-actor", EvolutionEvaluated, 4)
	if err := store.Add(base); err != nil {
		t.Fatalf("写入候选: %v", err)
	}
	next, err := store.TransitionCAS(base.ID, 4, EvolutionPromoted, EvolutionActorPlanner)
	if !errors.Is(err, ErrEvolutionDomain) {
		t.Fatalf("越权 actor 应拒绝: %v", err)
	}
	if next.State != EvolutionEvaluated || next.Revision != 4 {
		t.Fatalf("越权返回候选被改动 state=%s revision=%d", next.State, next.Revision)
	}
	stored, err := store.Get(base.ID)
	if err != nil {
		t.Fatalf("读取候选: %v", err)
	}
	if stored.State != EvolutionEvaluated || stored.Revision != 4 {
		t.Fatalf("越权后存储被改动 state=%s revision=%d", stored.State, stored.Revision)
	}
	if _, err := store.TransitionCAS(base.ID, 4, EvolutionPromoted, EvolutionActor("")); !errors.Is(err, ErrEvolutionDomain) {
		t.Fatalf("空 actor 应拒绝: %v", err)
	}
	promoted, err := store.TransitionCAS(base.ID, 4, EvolutionPromoted, EvolutionActorOperator)
	if err != nil || promoted.State != EvolutionPromoted || promoted.Revision != 5 {
		t.Fatalf("operator 应放行: state=%s revision=%d err=%v", promoted.State, promoted.Revision, err)
	}
}

func TestM15AS02CASRejectsStaleRevisionAndDuplicate(t *testing.T) {
	store := NewEvolutionStore()
	base := evolutionCandidateAt("evo-cand-stale", EvolutionProposed, 2)
	if err := store.Add(base); err != nil {
		t.Fatalf("写入候选: %v", err)
	}
	if err := store.Add(base); !errors.Is(err, ErrEvolutionVersion) {
		t.Fatalf("重复写入应冲突: %v", err)
	}
	next, err := store.TransitionCAS(base.ID, 1, EvolutionSnapshot, EvolutionActorPlanner)
	if !errors.Is(err, ErrEvolutionVersion) {
		t.Fatalf("旧版本应冲突: %v", err)
	}
	message := err.Error()
	if !strings.Contains(message, "1") || !strings.Contains(message, "2") {
		t.Fatalf("版本冲突文案缺少新旧版本: %s", message)
	}
	if next.Revision != 2 {
		t.Fatalf("冲突返回版本=%d 期望 2", next.Revision)
	}
	if _, err := store.TransitionCAS("evo-cand-missing", 1, EvolutionSnapshot, EvolutionActorPlanner); !errors.Is(err, ErrEvolutionDomain) {
		t.Fatalf("未知候选应报域错误: %v", err)
	}
	if err := store.Add(evolutionCandidateAt("", EvolutionProposed, 1)); !errors.Is(err, ErrEvolutionDomain) {
		t.Fatalf("空 ID 应报域错误: %v", err)
	}
	if err := store.Add(evolutionCandidateAt("evo-cand-bad", EvolutionState("ghost"), 1)); !errors.Is(err, ErrEvolutionDomain) {
		t.Fatalf("未知状态应报域错误: %v", err)
	}
}

func TestM15AS02StoreSnapshotDeterministic(t *testing.T) {
	store := NewEvolutionStore()
	ids := []string{"evo-cand-c", "evo-cand-a", "evo-cand-b"}
	for _, id := range ids {
		if err := store.Add(evolutionCandidateAt(id, EvolutionProposed, 1)); err != nil {
			t.Fatalf("写入 %s: %v", id, err)
		}
	}
	first := store.Snapshot()
	second := store.Snapshot()
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("两次快照不一致")
	}
	for index, id := range []string{"evo-cand-a", "evo-cand-b", "evo-cand-c"} {
		if first[index].ID != id {
			t.Fatalf("快照第 %d 项=%s 期望 %s", index, first[index].ID, id)
		}
	}
	edges := ValidEvolutionTransitions(EvolutionEvaluated)
	edges[0] = EvolutionProposed
	if !reflect.DeepEqual(ValidEvolutionTransitions(EvolutionEvaluated), []EvolutionState{EvolutionAbandoned, EvolutionInvalidated, EvolutionPromoted, EvolutionRejected}) {
		t.Fatalf("出边返回共享底层数组")
	}
}
