package interaction

import (
	"fmt"
	"sort"
	"sync"

	"gorm.io/gorm"
)

type EvolutionActor string

const (
	EvolutionActorPlanner   EvolutionActor = "planner"
	EvolutionActorEvaluator EvolutionActor = "evaluator"
	EvolutionActorOperator  EvolutionActor = "operator"
	EvolutionActorSystem    EvolutionActor = "system"
)

var validEvolutionTransitions = map[EvolutionState][]EvolutionState{
	EvolutionProposed:    {EvolutionSnapshot, EvolutionRejected, EvolutionAbandoned},
	EvolutionSnapshot:    {EvolutionTrialing, EvolutionInvalidated, EvolutionAbandoned},
	EvolutionTrialing:    {EvolutionTrialing, EvolutionEvaluated, EvolutionInvalidated, EvolutionAbandoned},
	EvolutionEvaluated:   {EvolutionPromoted, EvolutionRejected, EvolutionAbandoned, EvolutionInvalidated},
	EvolutionPromoted:    {},
	EvolutionRejected:    {},
	EvolutionAbandoned:   {},
	EvolutionInvalidated: {},
}

var evolutionTransitionActors = map[EvolutionState]map[EvolutionState][]EvolutionActor{
	EvolutionProposed: {
		EvolutionSnapshot:  {EvolutionActorPlanner, EvolutionActorSystem},
		EvolutionRejected:  {EvolutionActorEvaluator, EvolutionActorOperator},
		EvolutionAbandoned: {EvolutionActorOperator, EvolutionActorSystem},
	},
	EvolutionSnapshot: {
		EvolutionTrialing:    {EvolutionActorPlanner, EvolutionActorSystem},
		EvolutionInvalidated: {EvolutionActorSystem},
		EvolutionAbandoned:   {EvolutionActorOperator},
	},
	EvolutionTrialing: {
		EvolutionTrialing:    {EvolutionActorPlanner, EvolutionActorEvaluator},
		EvolutionEvaluated:   {EvolutionActorEvaluator},
		EvolutionInvalidated: {EvolutionActorSystem},
		EvolutionAbandoned:   {EvolutionActorOperator},
	},
	EvolutionEvaluated: {
		EvolutionPromoted:    {EvolutionActorOperator},
		EvolutionRejected:    {EvolutionActorEvaluator, EvolutionActorOperator},
		EvolutionAbandoned:   {EvolutionActorOperator},
		EvolutionInvalidated: {EvolutionActorSystem},
	},
}

func evolutionTransitionAllowed(from, to EvolutionState) bool {
	for _, next := range validEvolutionTransitions[from] {
		if next == to {
			return true
		}
	}
	return false
}

func evolutionActorAllowed(from, to EvolutionState, actor EvolutionActor) bool {
	for _, allowed := range evolutionTransitionActors[from][to] {
		if allowed == actor {
			return true
		}
	}
	return false
}

func (c *EvolutionCandidate) Transition(target EvolutionState) (changed bool, err error) {
	if c == nil {
		return false, fmt.Errorf("%w: 候选为空", ErrEvolutionDomain)
	}
	if !EvolutionStateKnown(c.State) {
		return false, fmt.Errorf("%w: 当前状态 %s 未定义", ErrEvolutionState, c.State)
	}
	if !EvolutionStateKnown(target) {
		return false, fmt.Errorf("%w: 目标状态 %s 未定义", ErrEvolutionState, target)
	}
	if c.State == target {
		return false, nil
	}
	if EvolutionStateTerminal(c.State) {
		return false, fmt.Errorf("%w: %s 为终态不接受转移到 %s", ErrEvolutionState, c.State, target)
	}
	if !evolutionTransitionAllowed(c.State, target) {
		return false, fmt.Errorf("%w: %s→%s 不在转移表内", ErrEvolutionState, c.State, target)
	}
	c.State = target
	c.Revision++
	return true, nil
}

func (c *EvolutionCandidate) TransitionAttempt(target EvolutionState, attempt, currentAttempt int) (bool, error) {
	if c == nil {
		return false, fmt.Errorf("%w: 候选为空", ErrEvolutionDomain)
	}
	if c.State != EvolutionTrialing || target != EvolutionTrialing {
		return c.Transition(target)
	}
	if attempt < 1 || attempt != currentAttempt {
		return false, fmt.Errorf("%w: trial 重复进入必须同 attempt，当前 attempt=%d 请求 attempt=%d", ErrEvolutionState, currentAttempt, attempt)
	}
	return c.Transition(target)
}

func ValidEvolutionTransitions(from EvolutionState) []EvolutionState {
	next := validEvolutionTransitions[from]
	out := make([]EvolutionState, 0, len(next))
	out = append(out, next...)
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

type EvolutionStore struct {
	mu           sync.RWMutex
	db           *gorm.DB
	candidates   map[string]EvolutionCandidate
	goals        map[string]EvolutionGoal
	goalByReq    map[string]string
	trials       []EvolutionTrialTrace
	searchTraces *EvolutionSearchTraceStore
}

func NewEvolutionStore() *EvolutionStore {
	return &EvolutionStore{
		candidates: map[string]EvolutionCandidate{},
		goals:      map[string]EvolutionGoal{},
		goalByReq:  map[string]string{},
		trials:     []EvolutionTrialTrace{},
	}
}

func (s *EvolutionStore) Add(candidate EvolutionCandidate) error {
	if s == nil {
		return fmt.Errorf("%w: 存储为空", ErrEvolutionDomain)
	}
	if candidate.ID == "" {
		return fmt.Errorf("%w: 候选缺少 ID", ErrEvolutionDomain)
	}
	if !EvolutionStateKnown(candidate.State) {
		return fmt.Errorf("%w: 候选 %s 状态 %s 未定义", ErrEvolutionDomain, candidate.ID, candidate.State)
	}
	if candidate.Revision < 1 {
		return fmt.Errorf("%w: 候选 %s 版本 %d 必须为正", ErrEvolutionDomain, candidate.ID, candidate.Revision)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.candidates == nil {
		s.candidates = map[string]EvolutionCandidate{}
	}
	if _, ok := s.candidates[candidate.ID]; ok {
		return fmt.Errorf("%w: 候选 %s 已存在", ErrEvolutionVersion, candidate.ID)
	}
	if s.db != nil {
		if err := s.persistCandidateLocked(candidate); err != nil {
			return err
		}
	}
	s.candidates[candidate.ID] = candidate
	return nil
}

func (s *EvolutionStore) Get(id string) (EvolutionCandidate, error) {
	if s == nil {
		return EvolutionCandidate{}, fmt.Errorf("%w: 存储为空", ErrEvolutionDomain)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	candidate, ok := s.candidates[id]
	if !ok {
		return EvolutionCandidate{}, fmt.Errorf("%w: 候选 %s 不存在", ErrEvolutionDomain, id)
	}
	return candidate, nil
}

func (s *EvolutionStore) CountForSpace(spaceID string) int {
	if s == nil || spaceID == "" {
		return 0
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	count := 0
	for _, candidate := range s.candidates {
		if goal, ok := s.goals[candidate.GoalID]; ok && goal.SpaceID == spaceID {
			count++
		}
	}
	return count
}

func (s *EvolutionStore) TransitionCAS(id string, expectedRevision int64, target EvolutionState, actor EvolutionActor) (EvolutionCandidate, error) {
	if s == nil {
		return EvolutionCandidate{}, fmt.Errorf("%w: 存储为空", ErrEvolutionDomain)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	candidate, ok := s.candidates[id]
	if !ok {
		return EvolutionCandidate{}, fmt.Errorf("%w: 候选 %s 不存在", ErrEvolutionDomain, id)
	}
	if expectedRevision != candidate.Revision {
		return candidate, fmt.Errorf("%w: 候选 %s 期望版本 %d 实际版本 %d", ErrEvolutionVersion, id, expectedRevision, candidate.Revision)
	}
	if !EvolutionStateKnown(target) {
		return candidate, fmt.Errorf("%w: 目标状态 %s 未定义", ErrEvolutionState, target)
	}
	if candidate.State == target {
		return candidate, nil
	}
	if EvolutionStateTerminal(candidate.State) {
		return candidate, fmt.Errorf("%w: %s 为终态不接受转移到 %s", ErrEvolutionState, candidate.State, target)
	}
	if !evolutionTransitionAllowed(candidate.State, target) {
		return candidate, fmt.Errorf("%w: %s→%s 不在转移表内", ErrEvolutionState, candidate.State, target)
	}
	if !evolutionActorAllowed(candidate.State, target, actor) {
		return candidate, fmt.Errorf("%w: actor %q 无权执行 %s→%s", ErrEvolutionDomain, actor, candidate.State, target)
	}
	next := candidate
	next.State = target
	next.Revision = candidate.Revision + 1
	if s.db != nil {
		if err := s.transitionCandidateCASLocked(candidate, next); err != nil {
			return candidate, err
		}
	}
	s.candidates[id] = next
	return next, nil
}

func (s *EvolutionStore) Snapshot() []EvolutionCandidate {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]EvolutionCandidate, 0, len(s.candidates))
	for _, candidate := range s.candidates {
		out = append(out, candidate)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (s *EvolutionStore) Count() int {
	if s == nil {
		return 0
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.candidates)
}
