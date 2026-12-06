package main

import (
	"context"
	"time"

	coreeval "github.com/u-ai/backend/internal/evaluation"
	"github.com/u-ai/backend/internal/extension/kernel/agent_skill"
	"github.com/u-ai/backend/internal/interaction"
)

type SkillExecutionReceipt struct {
	ReceiptVersion  string
	Digest          string
	CandidateID     string
	ArtifactDigest  string
	Entry           string
	EntryDigest     string
	Interpreter     string
	InterpreterPath string
	SampleInput     string
	ExpectedOutput  string
	Stdout          string
	Stderr          string
	ExitCode        int
	Runs            int
	ElapsedMs       int64
	ExecutedAt      time.Time
}

type SkillExecutionOutcome struct {
	Receipt  SkillExecutionReceipt
	Verdict  coreeval.FrozenVerdict
	Measured []coreeval.MeasuredCase
}

type SkillExecutionVerificationFunc func(ctx context.Context, ws *interaction.EvolutionBuildWorkspace, cand interaction.EvolutionCandidate, parsed *agent_skill.ParsedSkill) (SkillExecutionOutcome, error)
