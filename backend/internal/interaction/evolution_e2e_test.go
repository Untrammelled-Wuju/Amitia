//go:build rsi_evolve

package interaction

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
	"time"
)

const (
	m15EvolutionSnapshotPrefix   = "evo-snap-"
	m15EvolutionEvaluationPrefix = "evo-eval-"
	m15ServicesSourcePath        = "../../cmd/server/services.go"
	m15DestinationMemory         = "memory"
	m15DestinationProduction     = "production"
)

var errM15HarnessGuard = errors.New("隔离测试命中生产出口")

type m15Evaluation struct {
	RequestID    string
	CandidateID  string
	SnapshotHash string
	EvidenceRefs []string
	Verdict      string
}

type m15MemoryStore struct {
	opportunities map[string]EvolutionOpportunity
	goals         map[string]EvolutionGoal
	proposals     map[string]EvolutionProposal
	candidates    map[string]EvolutionCandidate
	evaluations   map[string]m15Evaluation
	writes        int
	reads         int
}

func m15NewMemoryStore() *m15MemoryStore {
	return &m15MemoryStore{
		opportunities: map[string]EvolutionOpportunity{},
		goals:         map[string]EvolutionGoal{},
		proposals:     map[string]EvolutionProposal{},
		candidates:    map[string]EvolutionCandidate{},
		evaluations:   map[string]m15Evaluation{},
	}
}

func (s *m15MemoryStore) SaveOpportunity(item EvolutionOpportunity) {
	s.opportunities[item.ID] = item
	s.writes++
}

func (s *m15MemoryStore) SaveGoal(item EvolutionGoal) {
	s.goals[item.ID] = item
	s.writes++
}

func (s *m15MemoryStore) SaveProposal(item EvolutionProposal) {
	s.proposals[item.ID] = item
	s.writes++
}

func (s *m15MemoryStore) SaveCandidate(item EvolutionCandidate) {
	s.candidates[item.ID] = item
	s.writes++
}

func (s *m15MemoryStore) SaveEvaluation(item m15Evaluation) {
	s.evaluations[item.RequestID] = item
	s.writes++
}

func (s *m15MemoryStore) LoadOpportunity(id string) (EvolutionOpportunity, bool) {
	s.reads++
	item, ok := s.opportunities[id]
	return item, ok
}

func (s *m15MemoryStore) LoadGoal(id string) (EvolutionGoal, bool) {
	s.reads++
	item, ok := s.goals[id]
	return item, ok
}

func (s *m15MemoryStore) LoadProposal(id string) (EvolutionProposal, bool) {
	s.reads++
	item, ok := s.proposals[id]
	return item, ok
}

func (s *m15MemoryStore) LoadCandidate(id string) (EvolutionCandidate, bool) {
	s.reads++
	item, ok := s.candidates[id]
	return item, ok
}

func (s *m15MemoryStore) LoadEvaluation(id string) (m15Evaluation, bool) {
	s.reads++
	item, ok := s.evaluations[id]
	return item, ok
}

type m15FakeBuilder struct {
	builds int
	hash   string
	err    error
}

func (b *m15FakeBuilder) Build(proposal EvolutionProposal) (string, error) {
	b.builds++
	if b.err != nil {
		return "", fmt.Errorf("构造候选快照失败: %w", b.err)
	}
	if strings.TrimSpace(b.hash) != "" {
		return b.hash, nil
	}
	return evolutionDigest(m15EvolutionSnapshotPrefix, proposal.ID, proposal.Target), nil
}

type m15NetworkClient struct {
	calls int
}

func (c *m15NetworkClient) Fetch(url string) error {
	c.calls++
	return fmt.Errorf("%w: 网络出口被调用 %s", errM15HarnessGuard, url)
}

type m15ProductionSink struct {
	writes int
}

func (s *m15ProductionSink) Write(record string) error {
	s.writes++
	return fmt.Errorf("%w: 生产出口被写入 %s", errM15HarnessGuard, record)
}

type m15PipelineSummary struct {
	Stages           int      `json:"stages"`
	OpportunityID    string   `json:"opportunityId"`
	GoalID           string   `json:"goalId"`
	ProposalID       string   `json:"proposalId"`
	CandidateID      string   `json:"candidateId"`
	EvaluationID     string   `json:"evaluationRequestId"`
	SnapshotHash     string   `json:"snapshotHash"`
	EvidenceRefs     []string `json:"evidenceRefs"`
	StoreWrites      int      `json:"storeWrites"`
	StoreReads       int      `json:"storeReads"`
	BuilderBuilds    int      `json:"builderBuilds"`
	NetworkCalls     int      `json:"networkCalls"`
	ProductionWrites int      `json:"productionWrites"`
	ProductionSees   bool     `json:"productionSees"`
	Verdict          string   `json:"verdict"`
}

type m15PipelineRun struct {
	Summary m15PipelineSummary
	Store   *m15MemoryStore
	Builder *m15FakeBuilder
	Client  *m15NetworkClient
	Sink    *m15ProductionSink
}

func m15EvolutionRequestID(candidate EvolutionCandidate, refs []string) string {
	return evolutionDigest(m15EvolutionEvaluationPrefix, candidate.ID, candidate.SnapshotHash, strings.Join(SortedEvolutionRefs(refs), ","))
}

func m15RunEvolutionPipeline(now time.Time, destination string) (m15PipelineRun, error) {
	run := m15PipelineRun{
		Store:   m15NewMemoryStore(),
		Builder: &m15FakeBuilder{},
		Client:  &m15NetworkClient{},
		Sink:    &m15ProductionSink{},
	}
	refs := []string{"evi-trace-2", "evi-trace-1", "evi-trace-1", "  "}
	opportunity, err := NewEvolutionOpportunity("tool-trace", "rev-7", 0.62, 0.18, 0.35, refs, now)
	if err != nil {
		return run, fmt.Errorf("构造进化机会失败: %w", err)
	}
	run.Store.SaveOpportunity(opportunity)
	goal, err := NewEvolutionGoal(opportunity.ID, "减少工具调用返工", "plugin:demo", now)
	if err != nil {
		return run, fmt.Errorf("构造进化目标失败: %w", err)
	}
	run.Store.SaveGoal(goal)
	proposal, err := NewEvolutionProposal(goal.ID, "prompt_patch", "plugin:demo/prompt.md", refs, now)
	if err != nil {
		return run, fmt.Errorf("构造进化提案失败: %w", err)
	}
	run.Store.SaveProposal(proposal)
	snapshotHash, err := run.Builder.Build(proposal)
	if err != nil {
		return run, fmt.Errorf("构造候选快照失败: %w", err)
	}
	candidate, err := NewEvolutionCandidate(proposal.ID, snapshotHash, "rev-8", now)
	if err != nil {
		return run, fmt.Errorf("构造进化候选失败: %w", err)
	}
	run.Store.SaveCandidate(candidate)
	evaluation := m15Evaluation{
		RequestID:    m15EvolutionRequestID(candidate, refs),
		CandidateID:  candidate.ID,
		SnapshotHash: candidate.SnapshotHash,
		EvidenceRefs: SortedEvolutionRefs(refs),
		Verdict:      "accepted",
	}
	run.Store.SaveEvaluation(evaluation)
	if _, ok := run.Store.LoadOpportunity(opportunity.ID); !ok {
		return run, fmt.Errorf("内存 store 丢失进化机会 %s", opportunity.ID)
	}
	if _, ok := run.Store.LoadGoal(goal.ID); !ok {
		return run, fmt.Errorf("内存 store 丢失进化目标 %s", goal.ID)
	}
	if _, ok := run.Store.LoadProposal(proposal.ID); !ok {
		return run, fmt.Errorf("内存 store 丢失进化提案 %s", proposal.ID)
	}
	if _, ok := run.Store.LoadCandidate(candidate.ID); !ok {
		return run, fmt.Errorf("内存 store 丢失进化候选 %s", candidate.ID)
	}
	if _, ok := run.Store.LoadEvaluation(evaluation.RequestID); !ok {
		return run, fmt.Errorf("内存 store 丢失进化评估 %s", evaluation.RequestID)
	}
	if destination == m15DestinationProduction {
		if err := run.Sink.Write(candidate.ID); err != nil {
			run.Summary.ProductionWrites = run.Sink.writes
			run.Summary.ProductionSees = true
			return run, err
		}
	}
	run.Summary = m15PipelineSummary{
		Stages:           4,
		OpportunityID:    opportunity.ID,
		GoalID:           goal.ID,
		ProposalID:       proposal.ID,
		CandidateID:      candidate.ID,
		EvaluationID:     evaluation.RequestID,
		SnapshotHash:     candidate.SnapshotHash,
		EvidenceRefs:     evaluation.EvidenceRefs,
		StoreWrites:      run.Store.writes,
		StoreReads:       run.Store.reads,
		BuilderBuilds:    run.Builder.builds,
		NetworkCalls:     run.Client.calls,
		ProductionWrites: run.Sink.writes,
		ProductionSees:   destination == m15DestinationProduction || run.Sink.writes > 0,
		Verdict:          evaluation.Verdict,
	}
	return run, nil
}

func m15ReadServicesSource(t *testing.T) string {
	t.Helper()
	body, err := os.ReadFile(m15ServicesSourcePath)
	if err != nil {
		t.Fatalf("读取生产装配源码失败: %v", err)
	}
	if len(body) == 0 {
		t.Fatalf("生产装配源码为空: %s", m15ServicesSourcePath)
	}
	return string(body)
}

func TestM15C07PipelineRunsEvidenceToCandidateToEvaluation(t *testing.T) {
	run, err := m15RunEvolutionPipeline(time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC), m15DestinationMemory)
	if err != nil {
		t.Fatalf("证据到评估链路失败: %v", err)
	}
	summary := run.Summary
	if summary.Stages != 4 || summary.OpportunityID == "" || summary.GoalID == "" || summary.ProposalID == "" || summary.CandidateID == "" || summary.EvaluationID == "" {
		t.Fatalf("链路不完整: %+v", summary)
	}
	if summary.Verdict != "accepted" {
		t.Fatalf("评估结论异常: %s", summary.Verdict)
	}
	if summary.StoreWrites != 5 || summary.StoreReads != 5 || summary.BuilderBuilds != 1 {
		t.Fatalf("store/builder 计数异常: writes=%d reads=%d builds=%d", summary.StoreWrites, summary.StoreReads, summary.BuilderBuilds)
	}
	encoded, err := json.Marshal(summary)
	if err != nil {
		t.Fatalf("序列化链路证据失败: %v", err)
	}
	if !json.Valid(encoded) {
		t.Fatalf("链路证据不是合法 JSON: %s", encoded)
	}
	fmt.Printf("m15-s07-e2e %s\n", encoded)
}

func TestM15C07CandidateReproducibleFromSameInput(t *testing.T) {
	now := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	first, err := m15RunEvolutionPipeline(now, m15DestinationMemory)
	if err != nil {
		t.Fatalf("首次链路失败: %v", err)
	}
	second, err := m15RunEvolutionPipeline(now, m15DestinationMemory)
	if err != nil {
		t.Fatalf("二次链路失败: %v", err)
	}
	if first.Summary.CandidateID != second.Summary.CandidateID {
		t.Fatalf("候选编号不可复现: %s != %s", first.Summary.CandidateID, second.Summary.CandidateID)
	}
	if first.Summary.SnapshotHash != second.Summary.SnapshotHash {
		t.Fatalf("快照哈希不可复现: %s != %s", first.Summary.SnapshotHash, second.Summary.SnapshotHash)
	}
	if !strings.HasPrefix(first.Summary.CandidateID, EvolutionPrefixCandidate) {
		t.Fatalf("候选编号前缀异常: %s", first.Summary.CandidateID)
	}
}

func TestM15C07EvaluationRequestReproducibleFromSameInput(t *testing.T) {
	now := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	first, err := m15RunEvolutionPipeline(now, m15DestinationMemory)
	if err != nil {
		t.Fatalf("首次链路失败: %v", err)
	}
	second, err := m15RunEvolutionPipeline(now, m15DestinationMemory)
	if err != nil {
		t.Fatalf("二次链路失败: %v", err)
	}
	if first.Summary.EvaluationID != second.Summary.EvaluationID {
		t.Fatalf("评估请求不可复现: %s != %s", first.Summary.EvaluationID, second.Summary.EvaluationID)
	}
	if !strings.HasPrefix(first.Summary.EvaluationID, m15EvolutionEvaluationPrefix) {
		t.Fatalf("评估请求前缀异常: %s", first.Summary.EvaluationID)
	}
	reordered := []string{"evi-trace-1", "evi-trace-2", "evi-trace-1"}
	if got := SortedEvolutionRefs(reordered); got[0] != "evi-trace-1" || got[1] != "evi-trace-2" || len(got) != 2 {
		t.Fatalf("证据引用未排序去重: %v", got)
	}
}

func TestM15C07MemoryStoreHoldsWholeChain(t *testing.T) {
	run, err := m15RunEvolutionPipeline(time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC), m15DestinationMemory)
	if err != nil {
		t.Fatalf("链路失败: %v", err)
	}
	candidate, ok := run.Store.LoadCandidate(run.Summary.CandidateID)
	if !ok {
		t.Fatalf("内存 store 缺少候选 %s", run.Summary.CandidateID)
	}
	proposal, ok := run.Store.LoadProposal(candidate.ProposalID)
	if !ok {
		t.Fatalf("内存 store 缺少提案 %s", candidate.ProposalID)
	}
	goal, ok := run.Store.LoadGoal(proposal.GoalID)
	if !ok {
		t.Fatalf("内存 store 缺少目标 %s", proposal.GoalID)
	}
	opportunity, ok := run.Store.LoadOpportunity(goal.OpportunityID)
	if !ok {
		t.Fatalf("内存 store 缺少机会 %s", goal.OpportunityID)
	}
	evaluation, ok := run.Store.LoadEvaluation(run.Summary.EvaluationID)
	if !ok {
		t.Fatalf("内存 store 缺少评估 %s", run.Summary.EvaluationID)
	}
	if evaluation.CandidateID != candidate.ID || evaluation.SnapshotHash != candidate.SnapshotHash {
		t.Fatalf("评估与候选不一致: %+v vs %+v", evaluation, candidate)
	}
	if opportunity.Source != "tool-trace" || goal.Scope != "plugin:demo" || proposal.Target != "plugin:demo/prompt.md" {
		t.Fatalf("链路字段被污染: %+v %+v %+v", opportunity, goal, proposal)
	}
	refs := append([]string(nil), candidate.DependsOn...)
	sort.Strings(refs)
	if len(refs) != 0 {
		t.Fatalf("候选不应自带依赖: %v", refs)
	}
}

func TestM15C07ProductionNeverTouched(t *testing.T) {
	run, err := m15RunEvolutionPipeline(time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC), m15DestinationMemory)
	if err != nil {
		t.Fatalf("链路失败: %v", err)
	}
	if run.Summary.ProductionSees {
		t.Fatalf("链路触达生产")
	}
	if run.Sink.writes != 0 {
		t.Fatalf("生产出口被写入 %d 次", run.Sink.writes)
	}
	guarded, err := m15RunEvolutionPipeline(time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC), m15DestinationProduction)
	if err == nil {
		t.Fatalf("生产出口打开后必须报错")
	}
	if !errors.Is(err, errM15HarnessGuard) || !guarded.Summary.ProductionSees {
		t.Fatalf("生产守卫未生效: %v", err)
	}
}

func TestM15C07NetworkClientNeverCalled(t *testing.T) {
	run, err := m15RunEvolutionPipeline(time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC), m15DestinationMemory)
	if err != nil {
		t.Fatalf("链路失败: %v", err)
	}
	if run.Client.calls != 0 || run.Summary.NetworkCalls != 0 {
		t.Fatalf("网络客户端被调用 %d 次", run.Client.calls)
	}
	if err := run.Client.Fetch("https://example.invalid/evolution"); !errors.Is(err, errM15HarnessGuard) {
		t.Fatalf("注入客户端未纳入守卫: %v", err)
	}
}

func TestM15C07ServicesSourceHasNoEvolutionLoop(t *testing.T) {
	body := m15ReadServicesSource(t)
	for _, forbidden := range []string{"PlanEvolutionTick", "DecideEvolutionBudgetStop", "RunEvolutionLoop"} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("生产装配不得包含 %s", forbidden)
		}
	}
	if strings.Contains(body, "m15-s07-e2e") {
		t.Fatalf("生产装配不得包含链路证据标记")
	}
}
