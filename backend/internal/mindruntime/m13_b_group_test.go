package mindruntime

import (
	"testing"
	"time"
)

func m13ProposalEvidence(now time.Time) ReflectionEvidence {
	return ReflectionEvidence{
		Events: []VerifiedEvent{
			{ID: "evt-1", Kind: "tool_failure", Summary: "工具失败", Importance: 0.8, Timestamp: now},
			{ID: "evt-2", Kind: "tool_failure", Summary: "工具再次失败", Importance: 0.6, Timestamp: now},
		},
		Relations: []VerifiedRelation{
			{ID: "rel-1", CharacterID: "char-x", Kind: "friend", Strength: 0.7, LastUpdated: now},
		},
		Memories: []VerifiedMemory{
			{ID: "mem-1", Topic: "失败模式", Content: "c1", Importance: 0.5, CreatedAt: now},
			{ID: "mem-2", Topic: "失败模式", Content: "c2", Importance: 0.6, CreatedAt: now},
		},
	}
}

func m13BeliefCandidate(now time.Time) ReflectionCandidate {
	return ReflectionCandidate{
		ID:          "ref-m13",
		CharacterID: "char-1",
		Confidence:  0.8,
		CreatedAt:   now,
		BeliefAdjustments: []BeliefAdjustment{
			{BeliefKey: "belief/tool_failure", OldStrength: 0, NewStrength: 0.8, Reason: "事件 evt-1"},
		},
	}
}

func TestM13S05BeliefProposalCarriesEvidenceRefs(t *testing.T) {
	now := time.Now().UTC()
	proposals := DeriveImprovementProposals(m13BeliefCandidate(now), m13ProposalEvidence(now), DefaultImprovementProposalConfig())
	if len(proposals) != 1 {
		t.Fatalf("expected 1 proposal, got %d", len(proposals))
	}
	proposal := proposals[0]
	if len(proposal.EvidenceRefs) != 2 || proposal.EvidenceRefs[0] != "event:evt-1" || proposal.EvidenceRefs[1] != "event:evt-2" {
		t.Fatalf("expected event refs for belief adjustment, got %v", proposal.EvidenceRefs)
	}
	if proposal.Status != ProposalStatusExecutable {
		t.Fatalf("expected executable proposal, got %s", proposal.Status)
	}
	if proposal.Subject != "belief/tool_failure" {
		t.Fatalf("expected belief subject, got %s", proposal.Subject)
	}
	if proposal.CandidateID != "ref-m13" {
		t.Fatalf("expected source candidate id, got %s", proposal.CandidateID)
	}
}

func TestM13S05FabricatedEvidenceRefRejected(t *testing.T) {
	now := time.Now().UTC()
	candidate := m13BeliefCandidate(now)
	candidate.BeliefAdjustments[0].BeliefKey = "belief/not_in_evidence"
	candidate.EvidenceRefs = []string{"event:evt-1", "event:ghost", "memory:ghost"}
	proposals := DeriveImprovementProposals(candidate, m13ProposalEvidence(now), DefaultImprovementProposalConfig())
	if len(proposals) != 1 {
		t.Fatalf("expected 1 proposal, got %d", len(proposals))
	}
	for _, ref := range proposals[0].EvidenceRefs {
		if ref == "event:ghost" || ref == "memory:ghost" {
			t.Fatalf("fabricated ref leaked into proposal: %v", proposals[0].EvidenceRefs)
		}
	}
	if IsImprovementProposalExecutable(proposals[0]) {
		t.Fatal("proposal without real evidence ref must not be executable")
	}
}

func TestM13S05InsufficientRefsNeedsEvidence(t *testing.T) {
	now := time.Now().UTC()
	evidence := ReflectionEvidence{
		Events: []VerifiedEvent{{ID: "evt-1", Kind: "tool_failure", Importance: 0.8, Timestamp: now}},
	}
	proposals := DeriveImprovementProposals(m13BeliefCandidate(now), evidence, DefaultImprovementProposalConfig())
	if len(proposals) != 1 {
		t.Fatalf("expected 1 proposal, got %d", len(proposals))
	}
	if proposals[0].Status != ProposalStatusNeedsEvidence {
		t.Fatalf("expected needs_evidence, got %s", proposals[0].Status)
	}
	if proposals[0].MissingEvidenceRef != 1 {
		t.Fatalf("expected 1 missing ref, got %d", proposals[0].MissingEvidenceRef)
	}
}

func TestM13S05LowConfidenceNotExecutable(t *testing.T) {
	now := time.Now().UTC()
	candidate := m13BeliefCandidate(now)
	candidate.Confidence = 0.2
	proposals := DeriveImprovementProposals(candidate, m13ProposalEvidence(now), DefaultImprovementProposalConfig())
	if len(proposals) != 1 {
		t.Fatalf("expected 1 proposal, got %d", len(proposals))
	}
	if len(proposals[0].EvidenceRefs) != 2 {
		t.Fatalf("expected 2 refs, got %v", proposals[0].EvidenceRefs)
	}
	if proposals[0].Status != ProposalStatusNeedsEvidence {
		t.Fatalf("expected needs_evidence for low confidence, got %s", proposals[0].Status)
	}
}

func TestM13S05ZeroConfidenceNotExecutable(t *testing.T) {
	now := time.Now().UTC()
	candidate := m13BeliefCandidate(now)
	candidate.Confidence = 0
	proposals := DeriveImprovementProposals(candidate, m13ProposalEvidence(now), DefaultImprovementProposalConfig())
	if len(proposals) != 1 {
		t.Fatalf("expected 1 proposal, got %d", len(proposals))
	}
	if IsImprovementProposalExecutable(proposals[0]) {
		t.Fatal("zero confidence proposal must not be executable")
	}
}

func TestM13S05MergeKeepsProposals(t *testing.T) {
	now := time.Now().UTC()
	first := m13BeliefCandidate(now)
	first.Proposals = []ImprovementProposal{{ID: "prop-a", Status: ProposalStatusExecutable, EvidenceRefs: []string{"event:evt-1"}}}
	second := m13BeliefCandidate(now)
	second.ID = "ref-m13-2"
	second.Proposals = []ImprovementProposal{{ID: "prop-b", Status: ProposalStatusExecutable, EvidenceRefs: []string{"event:evt-2"}}}
	merged := MergeReflectionCandidates([]ReflectionCandidate{first, second})
	if len(merged.Proposals) != 2 {
		t.Fatalf("expected 2 merged proposals, got %d", len(merged.Proposals))
	}
	if merged.Proposals[0].ID != "prop-a" || merged.Proposals[1].ID != "prop-b" {
		t.Fatalf("expected stable ordering prop-a,prop-b, got %v", []string{merged.Proposals[0].ID, merged.Proposals[1].ID})
	}
}

func TestM13S05MergeDedupesProposalsStable(t *testing.T) {
	now := time.Now().UTC()
	shared := ImprovementProposal{ID: "prop-shared", Status: ProposalStatusExecutable, EvidenceRefs: []string{"event:evt-1"}, Confidence: 0.7}
	first := m13BeliefCandidate(now)
	first.Proposals = []ImprovementProposal{shared}
	second := m13BeliefCandidate(now)
	second.ID = "ref-m13-2"
	enriched := shared
	enriched.EvidenceRefs = []string{"event:evt-1", "event:evt-2"}
	enriched.Confidence = 0.9
	second.Proposals = []ImprovementProposal{enriched}

	merged := MergeReflectionCandidates([]ReflectionCandidate{first, second})
	if len(merged.Proposals) != 1 {
		t.Fatalf("expected dedup to 1 proposal, got %d", len(merged.Proposals))
	}
	if len(merged.Proposals[0].EvidenceRefs) != 2 {
		t.Fatalf("expected merged evidence refs, got %v", merged.Proposals[0].EvidenceRefs)
	}
	reversed := MergeReflectionCandidates([]ReflectionCandidate{second, first})
	if len(reversed.Proposals) != 1 || reversed.Proposals[0].ID != merged.Proposals[0].ID {
		t.Fatalf("expected stable dedup regardless of order, got %v", reversed.Proposals)
	}
}

func TestM13S05ProposalIDDeterministic(t *testing.T) {
	now := time.Now().UTC()
	first := DeriveImprovementProposals(m13BeliefCandidate(now), m13ProposalEvidence(now), DefaultImprovementProposalConfig())
	second := DeriveImprovementProposals(m13BeliefCandidate(now), m13ProposalEvidence(now), DefaultImprovementProposalConfig())
	if len(first) != 1 || len(second) != 1 {
		t.Fatalf("expected single proposal, got %d and %d", len(first), len(second))
	}
	if first[0].ID != second[0].ID {
		t.Fatalf("expected deterministic proposal id, got %s vs %s", first[0].ID, second[0].ID)
	}
	other := m13BeliefCandidate(now)
	other.BeliefAdjustments[0].BeliefKey = "belief/other_key"
	otherProposals := DeriveImprovementProposals(other, m13ProposalEvidence(now), DefaultImprovementProposalConfig())
	if len(otherProposals) == 0 {
		t.Fatal("expected proposal for other subject")
	}
	if otherProposals[0].ID == first[0].ID {
		t.Fatal("different subject must not share proposal id")
	}
}

func TestM13S05ConditionsStructured(t *testing.T) {
	now := time.Now().UTC()
	proposals := DeriveImprovementProposals(m13BeliefCandidate(now), m13ProposalEvidence(now), DefaultImprovementProposalConfig())
	if len(proposals) != 1 {
		t.Fatalf("expected 1 proposal, got %d", len(proposals))
	}
	keys := make(map[string]bool)
	for _, condition := range proposals[0].Conditions {
		if condition.Key == "" || condition.Operator == "" || len(condition.Values) == 0 {
			t.Fatalf("condition must be structured, got %+v", condition)
		}
		keys[condition.Key] = true
	}
	for _, required := range []string{"candidate_id", "belief_key", "belief_strength", "min_evidence_refs"} {
		if !keys[required] {
			t.Fatalf("missing condition %s in %+v", required, proposals[0].Conditions)
		}
	}
}

func TestM13S05DefaultRunKeepsProposalsEmpty(t *testing.T) {
	now := time.Now().UTC()
	config := DefaultReflectionRunConfig()
	if config.EnableImprovementProposals {
		t.Fatal("improvement proposals must stay disabled by default")
	}
	candidate := RunReflection("char-1", m13ProposalEvidence(now), config, now)
	if len(candidate.Proposals) != 0 {
		t.Fatalf("expected no proposals with default config, got %d", len(candidate.Proposals))
	}
}

func TestM13S05EnabledRunEmitsProposals(t *testing.T) {
	now := time.Now().UTC()
	disabled := DefaultReflectionRunConfig()
	disabled.MinEvidenceForAdjustment = 1
	enabled := disabled
	enabled.EnableImprovementProposals = true
	enabled.ImprovementProposalConfig = ImprovementProposalConfig{MinEvidenceRefs: 1, MinConfidence: 0.5, MaxProposalsPerRun: 5}

	baseline := RunReflection("char-1", m13ProposalEvidence(now), disabled, now)
	candidate := RunReflection("char-1", m13ProposalEvidence(now), enabled, now)
	if len(candidate.Proposals) == 0 {
		t.Fatal("expected proposals when enabled")
	}
	if candidate.ID != baseline.ID {
		t.Fatalf("enabling proposals must not change candidate id, got %s vs %s", candidate.ID, baseline.ID)
	}
	if !IsReflectionCandidateSignificant(candidate, enabled) {
		t.Fatal("candidate with proposals must be significant")
	}
}

func TestM13S05SupervisorProposalCap(t *testing.T) {
	now := time.Now().UTC()
	config := ReflectionApprovalConfig{
		MinEvidenceForApproval:   1,
		MinConfidenceForApproval: 0.1,
		MaxBeliefAdjustPerCycle:  5,
		MaxAbstractionsPerCycle:  10,
		MaxProposalsPerCycle:     1,
	}
	supervisor := NewReflectionSupervisor("char-1", config, DefaultSupervisorConfig())
	candidate := m13BeliefCandidate(now)
	candidate.Proposals = []ImprovementProposal{
		{ID: "prop-a", Status: ProposalStatusExecutable, EvidenceRefs: []string{"event:evt-1"}},
		{ID: "prop-b", Status: ProposalStatusExecutable, EvidenceRefs: []string{"event:evt-2"}},
	}
	result := supervisor.ApproveReflectionCandidateAt(candidate, 5, now)
	if result.Approved {
		t.Fatal("expected rejection when proposals exceed the approval cap")
	}
	found := false
	for _, reason := range result.RejectedReasons {
		if reason == "改进建议数量 2 超出限制 1" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected proposal cap reason, got %v", result.RejectedReasons)
	}
}

func TestM13S05SupervisorProposalCapDefaultUnlimited(t *testing.T) {
	now := time.Now().UTC()
	config := DefaultReflectionApprovalConfig()
	if config.MaxProposalsPerCycle != 0 {
		t.Fatalf("expected unlimited proposals by default, got %d", config.MaxProposalsPerCycle)
	}
	supervisor := NewReflectionSupervisor("char-1", config, SupervisorConfig{MinEvidenceCount: 0, MaxCounterexample: 1, MinAuthority: 0, BudgetThreshold: 0.8})
	candidate := m13BeliefCandidate(now)
	candidate.Proposals = []ImprovementProposal{
		{ID: "prop-a", Status: ProposalStatusExecutable, EvidenceRefs: []string{"event:evt-1"}},
		{ID: "prop-b", Status: ProposalStatusExecutable, EvidenceRefs: []string{"event:evt-2"}},
		{ID: "prop-c", Status: ProposalStatusExecutable, EvidenceRefs: []string{"event:evt-2"}},
	}
	result := supervisor.ApproveReflectionCandidateAt(candidate, 5, now)
	for _, reason := range result.RejectedReasons {
		if reason == "改进建议数量 3 超出限制 0" {
			t.Fatalf("default config must not cap proposals, got %v", result.RejectedReasons)
		}
	}
	if !result.Approved {
		t.Fatalf("expected approval with unlimited proposal cap, got %v", result.RejectedReasons)
	}
}

func TestM13S05ExecutableFilter(t *testing.T) {
	proposals := []ImprovementProposal{
		{ID: "prop-b", Status: ProposalStatusExecutable, EvidenceRefs: []string{"event:evt-1"}},
		{ID: "prop-a", Status: ProposalStatusExecutable, EvidenceRefs: []string{"event:evt-2"}},
		{ID: "prop-c", Status: ProposalStatusNeedsEvidence, MissingEvidenceRef: 2},
		{ID: "prop-d", Status: ProposalStatusExecutable, MissingEvidenceRef: 1},
		{ID: "prop-e"},
	}
	executable := FilterExecutableImprovementProposals(proposals)
	if len(executable) != 2 {
		t.Fatalf("expected 2 executable proposals, got %d", len(executable))
	}
	if executable[0].ID != "prop-a" || executable[1].ID != "prop-b" {
		t.Fatalf("expected sorted executable ids, got %v", []string{executable[0].ID, executable[1].ID})
	}
	if len(proposals) != 5 {
		t.Fatalf("input slice must not be mutated, got %d", len(proposals))
	}
}

func m13Defect(id string, signature string, observedAt time.Time) ReflectionDefect {
	return ReflectionDefect{
		ID:          id,
		TaskID:      "task-" + id,
		Signature:   signature,
		Stage:       "tool_call",
		ErrorCode:   "E_TIMEOUT",
		Summary:     "工具调用超时",
		ObservedAt:  observedAt,
		Importance:  0.8,
		EvidenceRef: "interaction:" + id,
	}
}

func m13DefectSeries(prefix string, signature string, count int, start time.Time) []ReflectionDefect {
	defects := make([]ReflectionDefect, 0, count)
	for i := 0; i < count; i++ {
		defects = append(defects, m13Defect(prefix+"-"+string(rune('a'+i)), signature, start.Add(time.Duration(i)*time.Minute)))
	}
	return defects
}

func TestM13S06SameSignatureSingleCluster(t *testing.T) {
	now := time.Now().UTC()
	clusters := AggregateReflectionDefects(m13DefectSeries("d", "tool_call|e_timeout|工具调用超时", 4, now), DefaultDefectAggregationConfig())
	if len(clusters) != 1 {
		t.Fatalf("expected 1 cluster for one signature, got %d", len(clusters))
	}
	if clusters[0].Occurrences != 4 || len(clusters[0].DefectIDs) != 4 {
		t.Fatalf("expected 4 occurrences, got %d / %d", clusters[0].Occurrences, len(clusters[0].DefectIDs))
	}
}

func TestM13S06DistinctSignaturesSeparateClusters(t *testing.T) {
	now := time.Now().UTC()
	defects := append(m13DefectSeries("a", "tool_call|e_timeout|工具调用超时", 3, now), m13DefectSeries("b", "llm|e_quota|额度不足", 3, now)...)
	clusters := AggregateReflectionDefects(defects, DefaultDefectAggregationConfig())
	if len(clusters) != 2 {
		t.Fatalf("expected 2 clusters, got %d", len(clusters))
	}
	signatures := map[string]bool{clusters[0].Signature: true, clusters[1].Signature: true}
	timeoutSignature := NormalizeDefectSignature("tool_call|e_timeout|工具调用超时", "tool_call", "E_TIMEOUT", "工具调用超时")
	quotaSignature := NormalizeDefectSignature("llm|e_quota|额度不足", "tool_call", "E_TIMEOUT", "工具调用超时")
	if !signatures[timeoutSignature] || !signatures[quotaSignature] {
		t.Fatalf("unexpected signatures: %v", signatures)
	}
}

func TestM13S06BelowMinOccurrencesNoCluster(t *testing.T) {
	now := time.Now().UTC()
	clusters := AggregateReflectionDefects(m13DefectSeries("d", "tool_call|e_timeout|工具调用超时", 2, now), DefaultDefectAggregationConfig())
	if len(clusters) != 0 {
		t.Fatalf("expected no cluster below min occurrences, got %d", len(clusters))
	}
}

func TestM13S06NoiseTasksNoClusterFlood(t *testing.T) {
	now := time.Now().UTC()
	defects := make([]ReflectionDefect, 0, 20)
	for i := 0; i < 20; i++ {
		defects = append(defects, m13Defect("noise-"+string(rune('a'+i)), "noise|variant_"+string(rune('a'+i)), now.Add(time.Duration(i)*time.Minute)))
	}
	clusters := AggregateReflectionDefects(defects, DefaultDefectAggregationConfig())
	if len(clusters) != 0 {
		t.Fatalf("noise tasks must not produce clusters, got %d", len(clusters))
	}
}

func TestM13S06ClusterCountCapped(t *testing.T) {
	now := time.Now().UTC()
	defects := make([]ReflectionDefect, 0, 15)
	for i := 0; i < 5; i++ {
		defects = append(defects, m13DefectSeries("s"+string(rune('a'+i)), "sig"+string(rune('a'+i))+"|e_timeout|工具调用超时", 3, now)...)
	}
	config := DefaultDefectAggregationConfig()
	config.MaxClusters = 2
	clusters := AggregateReflectionDefects(defects, config)
	if len(clusters) != 2 {
		t.Fatalf("expected cluster cap 2, got %d", len(clusters))
	}
}

func TestM13S06AggregationDeterministic(t *testing.T) {
	now := time.Now().UTC()
	defects := append(m13DefectSeries("a", "tool_call|e_timeout|工具调用超时", 3, now), m13DefectSeries("b", "llm|e_quota|额度不足", 3, now)...)
	first := AggregateReflectionDefects(defects, DefaultDefectAggregationConfig())
	reversed := make([]ReflectionDefect, 0, len(defects))
	for i := len(defects) - 1; i >= 0; i-- {
		reversed = append(reversed, defects[i])
	}
	second := AggregateReflectionDefects(reversed, DefaultDefectAggregationConfig())
	if len(first) != len(second) {
		t.Fatalf("expected stable cluster count, got %d vs %d", len(first), len(second))
	}
	for i := range first {
		if first[i].ID != second[i].ID {
			t.Fatalf("expected stable cluster id at %d, got %s vs %s", i, first[i].ID, second[i].ID)
		}
		if len(first[i].DefectIDs) != len(second[i].DefectIDs) {
			t.Fatalf("expected stable defect ids at %d, got %v vs %v", i, first[i].DefectIDs, second[i].DefectIDs)
		}
	}
}

func TestM13S06ClusterKeepsOriginalRefs(t *testing.T) {
	now := time.Now().UTC()
	defects := m13DefectSeries("d", "tool_call|e_timeout|工具调用超时", 3, now)
	clusters := AggregateReflectionDefects(defects, DefaultDefectAggregationConfig())
	if len(clusters) != 1 {
		t.Fatalf("expected 1 cluster, got %d", len(clusters))
	}
	if len(clusters[0].EvidenceRefs) != 3 {
		t.Fatalf("expected 3 evidence refs, got %v", clusters[0].EvidenceRefs)
	}
	for _, ref := range clusters[0].EvidenceRefs {
		if ref[:12] != "interaction:" {
			t.Fatalf("expected original interaction ref, got %s", ref)
		}
	}
	if len(clusters[0].TaskIDs) != 3 {
		t.Fatalf("expected 3 task ids, got %v", clusters[0].TaskIDs)
	}
}

func TestM13S06SignatureVariantsMergeToOneCluster(t *testing.T) {
	now := time.Now().UTC()
	defects := []ReflectionDefect{
		m13Defect("v1", "Tool_Call|E_TIMEOUT|请求 4521 超时", now),
		m13Defect("v2", "tool_call|e_timeout|请求 9930 超时", now.Add(time.Minute)),
		m13Defect("v3", "tool_call|e_timeout|请求 1187 超时", now.Add(2*time.Minute)),
	}
	clusters := AggregateReflectionDefects(defects, DefaultDefectAggregationConfig())
	if len(clusters) != 1 {
		t.Fatalf("expected variants to merge into one cluster, got %d", len(clusters))
	}
	if clusters[0].Occurrences != 3 {
		t.Fatalf("expected 3 occurrences, got %d", clusters[0].Occurrences)
	}
}

func TestM13S06DepthGateBlocksBeyondLimit(t *testing.T) {
	config := ReflectionTriggerConfig{EventCountThreshold: 1, MaxReflectionDepth: 2}
	state := ReflectionTriggerState{Depth: 2}
	result := EvaluateTrigger(state, config, time.Now().UTC(), 5, 0, nil)
	if result.Fired {
		t.Fatal("expected depth gate to block triggering")
	}
	if !result.Suppressed || result.Reason == "" {
		t.Fatalf("expected suppression with reason, got %+v", result)
	}
}

func TestM13S06DepthGateDefaultUnlimited(t *testing.T) {
	config := DefaultReflectionTriggerConfig()
	if config.MaxReflectionDepth != 0 {
		t.Fatalf("expected unlimited depth by default, got %d", config.MaxReflectionDepth)
	}
	config.EventCountThreshold = 1
	state := ReflectionTriggerState{Depth: 9}
	result := EvaluateTrigger(state, config, time.Now().UTC(), 5, 0, nil)
	if !result.Fired || result.Suppressed {
		t.Fatalf("expected firing at any depth by default, got %+v", result)
	}
}

func TestM13S06FrequencyGateConfigurable(t *testing.T) {
	now := time.Now().UTC()
	config := ReflectionTriggerConfig{EventCountThreshold: 1, MinReflectionInterval: time.Hour}
	blocked := EvaluateTrigger(ReflectionTriggerState{LastReflectionAt: now.Add(-10 * time.Minute)}, config, now, 5, 0, nil)
	if blocked.Fired || !blocked.Suppressed || blocked.Reason == "" {
		t.Fatalf("expected frequency gate to suppress, got %+v", blocked)
	}
	allowed := EvaluateTrigger(ReflectionTriggerState{LastReflectionAt: now.Add(-90 * time.Minute)}, config, now, 5, 0, nil)
	if !allowed.Fired || allowed.Suppressed {
		t.Fatalf("expected firing after interval, got %+v", allowed)
	}
}

func TestM13S06SuppressionReasonDeterministic(t *testing.T) {
	config := ReflectionTriggerConfig{EventCountThreshold: 1, MaxReflectionDepth: 3}
	state := ReflectionTriggerState{Depth: 3}
	now := time.Now().UTC()
	first := EvaluateTrigger(state, config, now, 1, 0, nil)
	second := EvaluateTrigger(state, config, now, 1, 0, nil)
	if first.Reason != second.Reason || first.Reason != "反思递归深度 3 达到上限 3" {
		t.Fatalf("expected deterministic reason, got %q vs %q", first.Reason, second.Reason)
	}
}

func TestM13S06LowImportanceNoiseIgnored(t *testing.T) {
	now := time.Now().UTC()
	defects := make([]ReflectionDefect, 0, 4)
	for i := 0; i < 4; i++ {
		defect := m13Defect("low-"+string(rune('a'+i)), "tool_call|e_timeout|工具调用超时", now.Add(time.Duration(i)*time.Minute))
		defect.Importance = 0.01
		defects = append(defects, defect)
	}
	clusters := AggregateReflectionDefects(defects, DefaultDefectAggregationConfig())
	if len(clusters) != 0 {
		t.Fatalf("expected low importance defects ignored, got %d", len(clusters))
	}
}

func TestM13S06SuppressedKeepsCounters(t *testing.T) {
	config := ReflectionTriggerConfig{EventCountThreshold: 1, MaxReflectionDepth: 1}
	result := EvaluateTrigger(ReflectionTriggerState{Depth: 1, EventCountSinceLast: 2}, config, time.Now().UTC(), 3, 4, []float64{0.9})
	if result.State.EventCountSinceLast != 5 || result.State.RelationChangeCount != 4 {
		t.Fatalf("expected counters preserved, got %+v", result.State)
	}
	if result.State.Depth != 1 {
		t.Fatalf("expected depth preserved, got %d", result.State.Depth)
	}
	if len(result.Kinds) != 0 {
		t.Fatalf("suppressed result must carry no trigger kinds, got %v", result.Kinds)
	}
}
