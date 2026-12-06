package evaluation

import "context"

type CaseOutcome struct {
	CaseID      string
	Ranked      []string
	EvidenceIDs []string
	AnswerState string
	LatencyMs   float64
	Errored     bool
}

type SearchPort func(ctx context.Context, tenant string, query string, k int) (CaseOutcome, error)

type CapabilityKind string

const (
	CapabilityKindRetrieval CapabilityKind = "retrieval"
	CapabilityKindStrategy  CapabilityKind = "strategy"
	CapabilityKindSkill     CapabilityKind = "skill"
	CapabilityKindPlugin    CapabilityKind = "plugin"
	CapabilityKindUI        CapabilityKind = "ui"
	CapabilityKindWorkflow  CapabilityKind = "workflow"
)

const (
	CapabilityContractSearch            = "search"
	CapabilityContractStrategyRanking   = "strategy-ranking"
	CapabilityContractSkillDraft        = "skill-draft"
	CapabilityContractSkillExecution    = "skill-execution"
	CapabilityContractPluginHarness     = "plugin-harness"
	CapabilityContractUIDefinition      = "ui-definition"
	CapabilityContractUISlot            = "ui-slot"
	CapabilityContractWorkflowPreflight = "workflow-preflight"
)

type CapabilityContract struct {
	Kind CapabilityKind
	Name string
}

type CapabilityRequest struct {
	CaseID   string
	Payload  []byte
	Metadata map[string]string
}

type CapabilityMetrics map[string]float64

type CapabilityObservation struct {
	Metrics    CapabilityMetrics
	Violations []string
	Errored    bool
	Error      string
}

type CapabilityChecker interface {
	Contract() CapabilityContract
	Check(ctx context.Context, request CapabilityRequest) (CapabilityObservation, error)
}
