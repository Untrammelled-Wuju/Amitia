package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/u-ai/backend/internal/meta"
	metameasure "github.com/u-ai/backend/internal/meta/measure"
	metapolicy "github.com/u-ai/backend/internal/meta/policy"
	"github.com/u-ai/backend/internal/migration"
	"gorm.io/gorm"
)

func cloneMetric(metric *float64) *float64 {
	if metric == nil {
		return nil
	}
	value := *metric
	return &value
}

func traceOutcomeMean(trace metapolicy.SearchTrace) (float64, bool) {
	sum := 0.0
	count := 0
	for _, node := range trace.Nodes {
		if node.OutcomeMetric == nil {
			continue
		}
		value := *node.OutcomeMetric
		if math.IsNaN(value) || math.IsInf(value, 0) {
			continue
		}
		sum += value
		count++
	}
	if count == 0 {
		return 0, false
	}
	return sum / float64(count), true
}

type RSIMetaStateRecord struct {
	ID                   string    `gorm:"column:id;primaryKey"`
	ActivePolicyJSON     string    `gorm:"column:active_policy_json;not null"`
	BaselinePolicyJSON   string    `gorm:"column:baseline_policy_json;not null"`
	SearchTraceJSON      string    `gorm:"column:search_trace_json;not null"`
	LastAdjudicationJSON string    `gorm:"column:last_adjudication_json;not null"`
	VetoedPoliciesJSON   string    `gorm:"column:vetoed_policies_json;not null"`
	RollbacksCount       int       `gorm:"column:rollbacks_count;not null"`
	NoGainRounds         int       `gorm:"column:no_gain_rounds;not null"`
	Revision             int64     `gorm:"column:revision;not null"`
	UpdatedAt            time.Time `gorm:"column:updated_at;not null"`
}

func (RSIMetaStateRecord) TableName() string {
	return "rsi_meta_states"
}

type RSIMetaSnapshot struct {
	ActivePolicy     metapolicy.MetaPolicy      `json:"activePolicy"`
	BaselinePolicy   metapolicy.MetaPolicy      `json:"baselinePolicy"`
	TraceNodes       int                        `json:"traceNodes"`
	LastPlan         *metapolicy.MetaSearchPlan `json:"lastPlan,omitempty"`
	LastAdjudication *metameasure.Adjudication  `json:"lastAdjudication,omitempty"`
	VetoedPolicies   map[string]string          `json:"vetoedPolicies,omitempty"`
	RollbacksCount   int                        `json:"rollbacksCount"`
	NoGainRounds     int                        `json:"noGainRounds"`
	Revision         int64                      `json:"revision"`
}

type RSIMetaController struct {
	mu                 sync.Mutex
	db                 *gorm.DB
	activePolicy       metapolicy.MetaPolicy
	baselinePolicy     metapolicy.MetaPolicy
	trace              metapolicy.SearchTrace
	lastPlan           *metapolicy.MetaSearchPlan
	lastAdjudication   *metameasure.Adjudication
	rollbacksCount     int
	noGainRounds       int
	revision           int64
	promotionObserved  *float64
	lastPromotedDigest string
	vetoedPolicies     map[string]string
}

type RSIMetaMaintenanceResult struct {
	Proposal     *metapolicy.PolicyProposal
	Adjudication *metameasure.Adjudication
	Applied      bool
	RolledBack   bool
	Vetoed       string
}

func NewRSIMetaController(db *gorm.DB) (*RSIMetaController, error) {
	def := metapolicy.DefaultMetaPolicy()
	ctrl := &RSIMetaController{
		db:             db,
		activePolicy:   def,
		baselinePolicy: def.Clone(),
		trace: metapolicy.SearchTrace{
			RootID: "meta-root",
			Nodes: []metapolicy.SearchNode{
				{ID: "meta-root", Attempt: 1, Order: 1, CostMicro: 0},
			},
		},
		revision:       1,
		vetoedPolicies: make(map[string]string),
	}
	if db != nil {
		if err := migration.ValidateModels(db, &RSIMetaStateRecord{}); err != nil {
			return nil, fmt.Errorf("rsi meta: validate table: %w", err)
		}
		var row RSIMetaStateRecord
		err := db.Where("id = ?", "default").Take(&row).Error
		if err == nil {
			var active, base metapolicy.MetaPolicy
			var trace metapolicy.SearchTrace
			if err := json.Unmarshal([]byte(row.ActivePolicyJSON), &active); err != nil {
				return nil, fmt.Errorf("rsi meta: decode active policy: %w", err)
			}
			if len(active.Selection.Values) > 0 {
				ctrl.activePolicy = active.PruneUnknownKeys()
			}
			if err := json.Unmarshal([]byte(row.BaselinePolicyJSON), &base); err != nil {
				return nil, fmt.Errorf("rsi meta: decode baseline policy: %w", err)
			}
			if len(base.Selection.Values) > 0 {
				ctrl.baselinePolicy = base.PruneUnknownKeys()
			}
			if err := json.Unmarshal([]byte(row.SearchTraceJSON), &trace); err != nil {
				return nil, fmt.Errorf("rsi meta: decode search trace: %w", err)
			}
			if trace.RootID != "" && len(trace.Nodes) > 0 {
				ctrl.trace = trace
			}
			if strings.TrimSpace(row.LastAdjudicationJSON) != "" && row.LastAdjudicationJSON != "null" {
				var adj metameasure.Adjudication
				if err := json.Unmarshal([]byte(row.LastAdjudicationJSON), &adj); err != nil {
					return nil, fmt.Errorf("rsi meta: decode last adjudication: %w", err)
				}
				ctrl.lastAdjudication = &adj
			}
			if strings.TrimSpace(row.VetoedPoliciesJSON) != "" && row.VetoedPoliciesJSON != "null" {
				var vetoed map[string]string
				if err := json.Unmarshal([]byte(row.VetoedPoliciesJSON), &vetoed); err != nil {
					return nil, fmt.Errorf("rsi meta: decode vetoed policies: %w", err)
				}
				if len(vetoed) > 0 {
					ctrl.vetoedPolicies = vetoed
				}
			}
			ctrl.rollbacksCount = row.RollbacksCount
			ctrl.noGainRounds = row.NoGainRounds
			ctrl.revision = row.Revision
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("rsi meta: load state: %w", err)
		}
	}
	return ctrl, nil
}

// ActivePolicy returns a copy of the currently active meta policy so callers
// can feed it into next-round candidate planning without holding the lock.
func (m *RSIMetaController) ActivePolicy() metapolicy.MetaPolicy {
	if m == nil {
		return metapolicy.MetaPolicy{}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.activePolicy.Clone()
}

func (m *RSIMetaController) persistLocked(ctx context.Context) error {
	if m.db == nil {
		return nil
	}
	activeRaw, err := json.Marshal(m.activePolicy)
	if err != nil {
		return err
	}
	baseRaw, err := json.Marshal(m.baselinePolicy)
	if err != nil {
		return err
	}
	traceRaw, err := json.Marshal(m.trace)
	if err != nil {
		return err
	}
	adjRaw, err := json.Marshal(m.lastAdjudication)
	if err != nil {
		return err
	}
	vetoed := m.vetoedPolicies
	if vetoed == nil {
		vetoed = map[string]string{}
	}
	vetoedRaw, err := json.Marshal(vetoed)
	if err != nil {
		return err
	}
	row := RSIMetaStateRecord{
		ID:                   "default",
		ActivePolicyJSON:     string(activeRaw),
		BaselinePolicyJSON:   string(baseRaw),
		SearchTraceJSON:      string(traceRaw),
		LastAdjudicationJSON: string(adjRaw),
		VetoedPoliciesJSON:   string(vetoedRaw),
		RollbacksCount:       m.rollbacksCount,
		NoGainRounds:         m.noGainRounds,
		Revision:             m.revision,
		UpdatedAt:            time.Now().UTC(),
	}
	return m.db.WithContext(ctx).Save(&row).Error
}

func (m *RSIMetaController) RecordSearchOutcome(ctx context.Context, parentID, candidateID string, attempt int, costMicro int64, failureReason string, unexplored ...string) error {
	return m.RecordSearchOutcomeWithMetric(ctx, parentID, candidateID, attempt, costMicro, nil, failureReason, unexplored...)
}

func (m *RSIMetaController) RecordSearchOutcomeWithMetric(ctx context.Context, parentID, candidateID string, attempt int, costMicro int64, outcomeMetric *float64, failureReason string, unexplored ...string) error {
	if m == nil {
		return fmt.Errorf("rsi meta: controller unavailable")
	}
	if outcomeMetric != nil && (math.IsNaN(*outcomeMetric) || math.IsInf(*outcomeMetric, 0)) {
		return fmt.Errorf("%w: 结果指标 %v 非有限值", meta.ErrMetaInput, *outcomeMetric)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	id := strings.TrimSpace(candidateID)
	if id == "" {
		id = fmt.Sprintf("cand-node-%d", len(m.trace.Nodes)+1)
	}
	parent := strings.TrimSpace(parentID)
	if parent == "" {
		parent = m.trace.RootID
	}
	if attempt <= 0 {
		attempt = 1
	}
	if costMicro < 0 {
		costMicro = 0
	}
	nextOrder := 1
	if len(m.trace.Nodes) > 0 {
		nextOrder = m.trace.Nodes[len(m.trace.Nodes)-1].Order + 1
	}
	for _, existing := range m.trace.Nodes {
		if existing.ID == id {
			id = fmt.Sprintf("%s-%d", id, nextOrder)
			break
		}
	}
	node := metapolicy.SearchNode{
		ID:            id,
		ParentID:      parent,
		Attempt:       attempt,
		Order:         nextOrder,
		CostMicro:     costMicro,
		OutcomeMetric: cloneMetric(outcomeMetric),
		FailureReason: strings.TrimSpace(failureReason),
		Unexplored:    unexplored,
	}
	m.trace.Nodes = append(m.trace.Nodes, node)
	if node.OutcomeMetric != nil || node.FailureReason != "" {
		m.noGainRounds = 0
	}
	m.revision++
	return m.persistLocked(ctx)
}

func (m *RSIMetaController) PlanNextSearch() (metapolicy.MetaSearchPlan, error) {
	if m == nil {
		return metapolicy.MetaSearchPlan{}, fmt.Errorf("rsi meta: controller unavailable")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	plan, err := metapolicy.PlanMetaSearchWithConfig(m.trace, m.activePolicy, metapolicy.DefaultMetaSearchConfig())
	if err != nil {
		return metapolicy.MetaSearchPlan{}, err
	}
	m.lastPlan = &plan
	return plan, nil
}

func (m *RSIMetaController) AdjudicateAndApplyPolicy(
	ctx context.Context,
	adjudicatorID string,
	candidateID string,
	nextPolicy metapolicy.MetaPolicy,
	baselineScore float64,
	candidateScore float64,
	budgetFair bool,
	holdoutClean bool,
	stagnation int,
) (metameasure.Adjudication, bool, error) {
	if m == nil {
		return metameasure.Adjudication{}, false, fmt.Errorf("rsi meta: controller unavailable")
	}
	adj, err := metameasure.NewAdjudicator(adjudicatorID, candidateID)
	if err != nil {
		return metameasure.Adjudication{}, false, err
	}
	adj = adj.WithEvidence(budgetFair, holdoutClean)
	m.mu.Lock()
	defer m.mu.Unlock()
	inputVerdict := meta.VerdictNoGain
	if candidateScore > baselineScore+metaGainThreshold(m.activePolicy) {
		inputVerdict = meta.VerdictProven
	} else if candidateScore < baselineScore {
		inputVerdict = meta.VerdictNotProven
	}
	res, err := adj.Adjudicate(inputVerdict, stagnation)
	if err != nil {
		return metameasure.Adjudication{}, false, err
	}
	m.lastAdjudication = &res
	if res.Verdict != meta.VerdictProven {
		if err := m.persistLocked(ctx); err != nil {
			return res, false, fmt.Errorf("rsi meta: persist adjudication: %w", err)
		}
		return res, false, nil
	}
	if err := nextPolicy.Validate(); err != nil {
		return res, false, fmt.Errorf("rsi meta: invalid next policy: %w", err)
	}
	m.baselinePolicy = m.activePolicy.Clone()
	m.activePolicy = nextPolicy.Clone()
	m.noGainRounds = 0
	m.revision++
	if err := m.persistLocked(ctx); err != nil {
		return res, false, err
	}
	return res, true, nil
}

const rsiDefaultMinGainPermille = 25

func metaGainThreshold(policy metapolicy.MetaPolicy) float64 {
	permille := policy.EarlyStopValue("min_gain_permille")
	if permille <= 0 {
		permille = rsiDefaultMinGainPermille
	}
	return float64(permille) / 1000.0
}

func (m *RSIMetaController) ObserveMetaPerformance(ctx context.Context, baselineScore, observedScore float64) (bool, error) {
	if m == nil {
		return false, fmt.Errorf("rsi meta: controller unavailable")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if observedScore+1e-6 >= baselineScore {
		return false, nil
	}
	m.activePolicy = m.baselinePolicy.Clone()
	m.rollbacksCount++
	m.revision++
	if err := m.persistLocked(ctx); err != nil {
		return false, err
	}
	return true, nil
}

func metaStagnation(noGainRounds, plateauLimit int) int {
	if plateauLimit <= 0 || noGainRounds < plateauLimit {
		return 0
	}
	return noGainRounds - plateauLimit + 1
}

func (m *RSIMetaController) bumpNoGainRounds(ctx context.Context) error {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.noGainRounds++
	if err := m.persistLocked(ctx); err != nil {
		return fmt.Errorf("rsi meta: persist no-gain rounds: %w", err)
	}
	return nil
}

func (m *RSIMetaController) MaintainMetaPolicy(ctx context.Context, adjudicatorID, candidateID string) (RSIMetaMaintenanceResult, error) {
	if m == nil {
		return RSIMetaMaintenanceResult{}, fmt.Errorf("rsi meta: controller unavailable")
	}
	m.mu.Lock()
	trace := metapolicy.SearchTrace{RootID: m.trace.RootID, Nodes: append([]metapolicy.SearchNode(nil), m.trace.Nodes...)}
	active := m.activePolicy.Clone()
	observed := cloneMetric(m.promotionObserved)
	lastDigest := m.lastPromotedDigest
	noGainRounds := m.noGainRounds
	vetoed := make(map[string]string, len(m.vetoedPolicies))
	for digest, reason := range m.vetoedPolicies {
		vetoed[digest] = reason
	}
	m.mu.Unlock()

	result := RSIMetaMaintenanceResult{}
	if observed != nil {
		current, known := traceOutcomeMean(trace)
		if known && current+1e-6 < *observed {
			rolled, err := m.ObserveMetaPerformance(ctx, *observed, current)
			if err != nil {
				return result, err
			}
			m.mu.Lock()
			m.promotionObserved = nil
			if lastDigest != "" {
				if m.vetoedPolicies == nil {
					m.vetoedPolicies = make(map[string]string)
				}
				m.vetoedPolicies[lastDigest] = "rolled_back"
				result.Vetoed = lastDigest
			}
			m.lastPromotedDigest = ""
			m.mu.Unlock()
			result.RolledBack = rolled
			return result, m.bumpNoGainRounds(ctx)
		}
	}
	if len(trace.Nodes) < 2 {
		return result, nil
	}
	proposal, err := metapolicy.SelectProposalFromHistory([]metapolicy.SearchTrace{trace}, active)
	if err != nil {
		return result, fmt.Errorf("rsi meta: propose next policy: %w", err)
	}
	if proposal == nil {
		return result, m.bumpNoGainRounds(ctx)
	}
	if _, blocked := vetoed[proposal.Candidate.Digest()]; blocked {
		result.Vetoed = proposal.Candidate.Digest()
		return result, m.bumpNoGainRounds(ctx)
	}
	candidate := strings.TrimSpace(candidateID)
	if candidate == "" {
		candidate = proposal.Candidate.Digest()
	}
	stagnation := metaStagnation(noGainRounds, active.EarlyStopValue("plateau_limit"))
	adj, applied, err := m.AdjudicateAndApplyPolicy(ctx, adjudicatorID, candidate, proposal.Candidate, proposal.BaselineScore, proposal.CandidateScore, true, true, stagnation)
	if err != nil {
		return result, err
	}
	result.Proposal = proposal
	result.Adjudication = &adj
	result.Applied = applied
	if applied {
		m.mu.Lock()
		if observed, ok := traceOutcomeMean(trace); ok {
			m.promotionObserved = &observed
		}
		m.lastPromotedDigest = proposal.Candidate.Digest()
		m.mu.Unlock()
		return result, nil
	}
	return result, m.bumpNoGainRounds(ctx)
}

// RSIMetaExplorationEvidence 汇总自主探索可复用的搜索证据。R06-04 在
// RequireMetaEvidence 打开时用它作为额外门槛，避免仅凭主题目录空转。
type RSIMetaExplorationEvidence struct {
	TraceNodes int `json:"traceNodes"`
	Outcomes   int `json:"outcomes"`
	Rollbacks  int `json:"rollbacks"`
}

// ExplorationEvidence 返回当前搜索轨迹的规模与已产生结果的节点数。
func (m *RSIMetaController) ExplorationEvidence() RSIMetaExplorationEvidence {
	if m == nil {
		return RSIMetaExplorationEvidence{}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	outcomes := 0
	for _, node := range m.trace.Nodes {
		if node.OutcomeMetric != nil || strings.TrimSpace(node.FailureReason) != "" {
			outcomes++
		}
	}
	return RSIMetaExplorationEvidence{
		TraceNodes: len(m.trace.Nodes),
		Outcomes:   outcomes,
		Rollbacks:  m.rollbacksCount,
	}
}

func (m *RSIMetaController) Snapshot() RSIMetaSnapshot {
	if m == nil {
		return RSIMetaSnapshot{}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	vetoed := make(map[string]string, len(m.vetoedPolicies))
	for digest, reason := range m.vetoedPolicies {
		vetoed[digest] = reason
	}
	return RSIMetaSnapshot{
		ActivePolicy:     m.activePolicy.Clone(),
		BaselinePolicy:   m.baselinePolicy.Clone(),
		TraceNodes:       len(m.trace.Nodes),
		LastPlan:         m.lastPlan,
		LastAdjudication: m.lastAdjudication,
		VetoedPolicies:   vetoed,
		RollbacksCount:   m.rollbacksCount,
		NoGainRounds:     m.noGainRounds,
		Revision:         m.revision,
	}
}
