package mindruntime

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

type ImprovementProposalStatus string

const (
	ProposalStatusExecutable    ImprovementProposalStatus = "executable"
	ProposalStatusNeedsEvidence ImprovementProposalStatus = "needs_evidence"
)

type ImprovementProposalKind string

const (
	ProposalKindBeliefAdjustment  ImprovementProposalKind = "belief_adjustment"
	ProposalKindRelationUpdate    ImprovementProposalKind = "relation_update"
	ProposalKindMemoryAbstraction ImprovementProposalKind = "memory_abstraction"
)

type ProposalCondition struct {
	Key         string   `json:"key"`
	Operator    string   `json:"operator"`
	Values      []string `json:"values"`
	Description string   `json:"description"`
}

type ImprovementProposal struct {
	ID                 string
	CandidateID        string
	CharacterID        string
	Kind               ImprovementProposalKind
	Subject            string
	Action             string
	Summary            string
	Rationale          string
	EvidenceRefs       []string
	Conditions         []ProposalCondition
	Confidence         float64
	Status             ImprovementProposalStatus
	MissingEvidenceRef int
	Benefit            *float64 `json:"benefit,omitempty"`
	Risk               *float64 `json:"risk,omitempty"`
	Cost               *float64 `json:"cost,omitempty"`
	CreatedAt          time.Time
}

type ImprovementProposalScores struct {
	Benefit float64
	Risk    float64
	Cost    float64
}

// DefaultImprovementProposalScores 是缺少显式打分时的保守兜底：
// 收益取中性偏低、风险取中性偏高，避免缺失指标被当成高价值机会；
// 该兜底只用于机会排序，不参与反思批准门（批准门仍由候选置信度与证据数决定）。
func DefaultImprovementProposalScores(kind ImprovementProposalKind) ImprovementProposalScores {
	switch kind {
	case ProposalKindBeliefAdjustment:
		return ImprovementProposalScores{Benefit: 0.50, Risk: 0.35, Cost: 0.25}
	case ProposalKindRelationUpdate:
		return ImprovementProposalScores{Benefit: 0.55, Risk: 0.20, Cost: 0.15}
	case ProposalKindMemoryAbstraction:
		return ImprovementProposalScores{Benefit: 0.60, Risk: 0.10, Cost: 0.20}
	default:
		return ImprovementProposalScores{Benefit: 0.40, Risk: 0.40, Cost: 0.30}
	}
}

func (p ImprovementProposal) Scores() ImprovementProposalScores {
	scores := DefaultImprovementProposalScores(p.Kind)
	if p.Benefit != nil {
		scores.Benefit = clampStrength(*p.Benefit)
	}
	if p.Risk != nil {
		scores.Risk = clampStrength(*p.Risk)
	}
	if p.Cost != nil {
		scores.Cost = clampStrength(*p.Cost)
	}
	return scores
}

type ImprovementProposalConfig struct {
	MinEvidenceRefs    int
	MinConfidence      float64
	MaxProposalsPerRun int
}

func DefaultImprovementProposalConfig() ImprovementProposalConfig {
	return ImprovementProposalConfig{
		MinEvidenceRefs:    2,
		MinConfidence:      0.5,
		MaxProposalsPerRun: 5,
	}
}

func (c ImprovementProposalConfig) Normalize() ImprovementProposalConfig {
	normalized := c
	if normalized.MinEvidenceRefs <= 0 {
		normalized.MinEvidenceRefs = 2
	}
	if normalized.MinConfidence <= 0 {
		normalized.MinConfidence = 0.5
	}
	if normalized.MaxProposalsPerRun <= 0 {
		normalized.MaxProposalsPerRun = 5
	}
	return normalized
}

func DeriveImprovementProposals(candidate ReflectionCandidate, evidence ReflectionEvidence, config ImprovementProposalConfig) []ImprovementProposal {
	cfg := config.Normalize()
	verifiable := evidenceRefSet(evidence)
	proposals := make([]ImprovementProposal, 0, len(candidate.BeliefAdjustments)+len(candidate.RelationUpdates)+len(candidate.MemoryAbstractions))

	for _, adjustment := range candidate.BeliefAdjustments {
		refs := verifiableRefs(beliefAdjustmentRefs(adjustment, evidence), verifiable, cfg.MinEvidenceRefs)
		conditions := []ProposalCondition{
			proposalCondition("candidate_id", "eq", candidate.ID, "仅对该反思候选生效"),
			proposalCondition("belief_key", "eq", adjustment.BeliefKey, "仅调整该信念键"),
			proposalCondition("belief_strength", "gte", fmt.Sprintf("%.4f", clampStrength(adjustment.NewStrength)), "调整后强度不低于该值"),
		}
		proposals = append(proposals, buildImprovementProposal(candidate, ProposalKindBeliefAdjustment, adjustment.BeliefKey, "adjust_belief",
			fmt.Sprintf("调整信念 %s 至 %.4f", adjustment.BeliefKey, clampStrength(adjustment.NewStrength)),
			firstNonEmptyText(adjustment.Reason, fmt.Sprintf("信念 %s 的反思调整", adjustment.BeliefKey)),
			refs, conditions, cfg))
	}

	for _, update := range candidate.RelationUpdates {
		refs := verifiableRefs(relationUpdateRefs(update, evidence), verifiable, cfg.MinEvidenceRefs)
		conditions := []ProposalCondition{
			proposalCondition("candidate_id", "eq", candidate.ID, "仅对该反思候选生效"),
			proposalCondition("relation_id", "eq", update.RelationID, "仅更新该关系"),
			proposalCondition("relation_evidence_count", "gte", strconv.Itoa(update.EvidenceCount), "关系叙事所需最小证据数"),
		}
		proposals = append(proposals, buildImprovementProposal(candidate, ProposalKindRelationUpdate, update.RelationID, "update_relation_narrative",
			fmt.Sprintf("更新关系 %s 的叙事", update.RelationID),
			fmt.Sprintf("关系 %s 聚合到 %d 条关联证据", update.RelationID, update.EvidenceCount),
			refs, conditions, cfg))
	}

	for _, abstraction := range candidate.MemoryAbstractions {
		refs := verifiableRefs(memoryAbstractionRefs(abstraction), verifiable, cfg.MinEvidenceRefs)
		conditions := []ProposalCondition{
			proposalCondition("candidate_id", "eq", candidate.ID, "仅对该反思候选生效"),
			proposalCondition("topic", "eq", abstraction.Topic, "仅在该主题下生效"),
			proposalCondition("source_memory_count", "gte", strconv.Itoa(len(abstraction.SourceIDs)), "抽象所需最小源记忆数"),
		}
		proposals = append(proposals, buildImprovementProposal(candidate, ProposalKindMemoryAbstraction, abstraction.Topic, "abstract_memory",
			fmt.Sprintf("为主题 %s 生成记忆抽象", abstraction.Topic),
			firstNonEmptyText(abstraction.Abstract, fmt.Sprintf("主题 %s 的记忆抽象", abstraction.Topic)),
			refs, conditions, cfg))
	}

	sort.Slice(proposals, func(i, j int) bool {
		return proposals[i].ID < proposals[j].ID
	})
	if len(proposals) > cfg.MaxProposalsPerRun {
		proposals = proposals[:cfg.MaxProposalsPerRun]
	}
	return proposals
}

func buildImprovementProposal(
	candidate ReflectionCandidate,
	kind ImprovementProposalKind,
	subject string,
	action string,
	summary string,
	rationale string,
	refs []string,
	conditions []ProposalCondition,
	cfg ImprovementProposalConfig,
) ImprovementProposal {
	conditionList := make([]ProposalCondition, 0, len(conditions)+1)
	conditionList = append(conditionList, conditions...)
	conditionList = append(conditionList, proposalCondition("min_evidence_refs", "gte", strconv.Itoa(cfg.MinEvidenceRefs), "可执行所需最小真实证据数"))

	confidence := clampStrength(candidate.Confidence)
	status := ProposalStatusExecutable
	missing := 0
	if len(refs) < cfg.MinEvidenceRefs {
		status = ProposalStatusNeedsEvidence
		missing = cfg.MinEvidenceRefs - len(refs)
	}
	if confidence < cfg.MinConfidence {
		status = ProposalStatusNeedsEvidence
	}
	if len(refs) == 0 {
		status = ProposalStatusNeedsEvidence
		if missing == 0 {
			missing = cfg.MinEvidenceRefs
		}
	}

	return ImprovementProposal{
		ID:                 improvementProposalID(candidate.ID, kind, subject, refs),
		CandidateID:        candidate.ID,
		CharacterID:        strings.TrimSpace(candidate.CharacterID),
		Kind:               kind,
		Subject:            strings.TrimSpace(subject),
		Action:             action,
		Summary:            summary,
		Rationale:          rationale,
		EvidenceRefs:       refs,
		Conditions:         conditionList,
		Confidence:         confidence,
		Status:             status,
		MissingEvidenceRef: missing,
		Benefit:            float64Pointer(DefaultImprovementProposalScores(kind).Benefit),
		Risk:               float64Pointer(DefaultImprovementProposalScores(kind).Risk),
		Cost:               float64Pointer(DefaultImprovementProposalScores(kind).Cost),
		CreatedAt:          candidate.CreatedAt.UTC(),
	}
}

func IsImprovementProposalExecutable(proposal ImprovementProposal) bool {
	if proposal.MissingEvidenceRef > 0 {
		return false
	}
	return proposal.Status == ProposalStatusExecutable && len(proposal.EvidenceRefs) > 0
}

func FilterExecutableImprovementProposals(proposals []ImprovementProposal) []ImprovementProposal {
	executable := make([]ImprovementProposal, 0, len(proposals))
	for _, proposal := range proposals {
		if IsImprovementProposalExecutable(proposal) {
			executable = append(executable, proposal)
		}
	}
	sort.Slice(executable, func(i, j int) bool {
		return executable[i].ID < executable[j].ID
	})
	return executable
}

func MergeImprovementProposals(groups ...[]ImprovementProposal) []ImprovementProposal {
	total := 0
	for _, group := range groups {
		total += len(group)
	}
	if total == 0 {
		return make([]ImprovementProposal, 0)
	}
	seen := make(map[string]ImprovementProposal, total)
	for _, group := range groups {
		for _, proposal := range group {
			if strings.TrimSpace(proposal.ID) == "" {
				continue
			}
			existing, ok := seen[proposal.ID]
			if !ok {
				seen[proposal.ID] = proposal
				continue
			}
			seen[proposal.ID] = mergeImprovementProposal(existing, proposal)
		}
	}
	merged := make([]ImprovementProposal, 0, len(seen))
	for _, proposal := range seen {
		merged = append(merged, proposal)
	}
	sort.Slice(merged, func(i, j int) bool {
		return merged[i].ID < merged[j].ID
	})
	return merged
}

func mergeImprovementProposal(base ImprovementProposal, extra ImprovementProposal) ImprovementProposal {
	merged := base
	merged.EvidenceRefs = mergeUniqueStrings(base.EvidenceRefs, extra.EvidenceRefs)
	merged.Conditions = mergeProposalConditions(base.Conditions, extra.Conditions)
	if extra.Confidence > merged.Confidence {
		merged.Confidence = extra.Confidence
	}
	merged.MissingEvidenceRef = maxInt(base.MissingEvidenceRef, extra.MissingEvidenceRef)
	if merged.Benefit == nil && extra.Benefit != nil {
		merged.Benefit = extra.Benefit
	}
	if merged.Risk == nil && extra.Risk != nil {
		merged.Risk = extra.Risk
	}
	if merged.Cost == nil && extra.Cost != nil {
		merged.Cost = extra.Cost
	}
	if extra.Status == ProposalStatusNeedsEvidence {
		merged.Status = ProposalStatusNeedsEvidence
	}
	if !extra.CreatedAt.IsZero() && (merged.CreatedAt.IsZero() || extra.CreatedAt.Before(merged.CreatedAt)) {
		merged.CreatedAt = extra.CreatedAt
	}
	return merged
}

func mergeProposalConditions(base []ProposalCondition, extra []ProposalCondition) []ProposalCondition {
	seen := make(map[string]bool, len(base)+len(extra))
	merged := make([]ProposalCondition, 0, len(base)+len(extra))
	for _, condition := range append(append(make([]ProposalCondition, 0, len(base)+len(extra)), base...), extra...) {
		key := condition.Key + "|" + condition.Operator + "|" + strings.Join(condition.Values, ",")
		if seen[key] {
			continue
		}
		seen[key] = true
		merged = append(merged, condition)
	}
	return merged
}

func mergeUniqueStrings(base []string, extra []string) []string {
	seen := make(map[string]bool, len(base)+len(extra))
	merged := make([]string, 0, len(base)+len(extra))
	for _, value := range append(append(make([]string, 0, len(base)+len(extra)), base...), extra...) {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" || seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		merged = append(merged, trimmed)
	}
	sort.Strings(merged)
	return merged
}

func improvementProposalID(candidateID string, kind ImprovementProposalKind, subject string, refs []string) string {
	sortedRefs := make([]string, len(refs))
	copy(sortedRefs, refs)
	sort.Strings(sortedRefs)
	raw := strings.Builder{}
	raw.WriteString("improvement-proposal|")
	raw.WriteString(strings.TrimSpace(candidateID))
	raw.WriteString("|")
	raw.WriteString(string(kind))
	raw.WriteString("|")
	raw.WriteString(strings.TrimSpace(subject))
	raw.WriteString("|")
	raw.WriteString(strings.Join(sortedRefs, ","))
	sum := sha256.Sum256([]byte(raw.String()))
	return "prop-" + hex.EncodeToString(sum[:])[:16]
}

func proposalCondition(key string, operator string, value string, description string) ProposalCondition {
	return ProposalCondition{
		Key:         key,
		Operator:    operator,
		Values:      []string{value},
		Description: description,
	}
}

func evidenceRefSet(evidence ReflectionEvidence) map[string]bool {
	refs := make(map[string]bool, len(evidence.Events)+len(evidence.Relations)+len(evidence.Memories))
	for _, event := range evidence.Events {
		if id := strings.TrimSpace(event.ID); id != "" {
			refs["event:"+id] = true
		}
	}
	for _, relation := range evidence.Relations {
		if id := strings.TrimSpace(relation.ID); id != "" {
			refs["relation:"+id] = true
		}
	}
	for _, memory := range evidence.Memories {
		if id := strings.TrimSpace(memory.ID); id != "" {
			refs["memory:"+id] = true
		}
	}
	return refs
}

func verifiableRefs(refs []string, verifiable map[string]bool, maxRefs int) []string {
	kept := make([]string, 0, len(refs))
	seen := make(map[string]bool, len(refs))
	for _, ref := range refs {
		trimmed := strings.TrimSpace(ref)
		if trimmed == "" || seen[trimmed] || !verifiable[trimmed] {
			continue
		}
		seen[trimmed] = true
		kept = append(kept, trimmed)
	}
	sort.Strings(kept)
	if maxRefs > 0 && len(kept) > maxRefs*4 {
		kept = kept[:maxRefs*4]
	}
	return kept
}

func beliefAdjustmentRefs(adjustment BeliefAdjustment, evidence ReflectionEvidence) []string {
	refs := make([]string, 0, 4)
	key := strings.TrimSpace(adjustment.BeliefKey)
	if key == "" {
		return refs
	}
	for _, event := range evidence.Events {
		if strings.TrimSpace(event.ID) == "" {
			continue
		}
		if event.Importance <= 0 {
			continue
		}
		if deriveBeliefKey(event) != key {
			continue
		}
		refs = append(refs, "event:"+strings.TrimSpace(event.ID))
	}
	return refs
}

func relationUpdateRefs(update RelationNarrative, evidence ReflectionEvidence) []string {
	refs := make([]string, 0, 4)
	relationID := strings.TrimSpace(update.RelationID)
	if relationID == "" {
		return refs
	}
	characterID := ""
	for _, relation := range evidence.Relations {
		if strings.TrimSpace(relation.ID) != relationID {
			continue
		}
		refs = append(refs, "relation:"+relationID)
		characterID = strings.TrimSpace(relation.CharacterID)
		break
	}
	if characterID == "" {
		return refs
	}
	for _, event := range filterEventsByRelation(evidence.Events, characterID) {
		if strings.TrimSpace(event.ID) == "" {
			continue
		}
		refs = append(refs, "event:"+strings.TrimSpace(event.ID))
	}
	return refs
}

func memoryAbstractionRefs(abstraction MemoryAbstraction) []string {
	refs := make([]string, 0, len(abstraction.SourceIDs))
	for _, id := range abstraction.SourceIDs {
		trimmed := strings.TrimSpace(id)
		if trimmed == "" {
			continue
		}
		refs = append(refs, "memory:"+trimmed)
	}
	return refs
}

func firstNonEmptyText(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func maxInt(a int, b int) int {
	if a > b {
		return a
	}
	return b
}

func float64Pointer(value float64) *float64 {
	return &value
}
