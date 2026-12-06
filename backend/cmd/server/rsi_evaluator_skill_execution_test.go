package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/agent_skill"
	"github.com/u-ai/backend/internal/interaction"
)

const skillExecSuccessMarkdown = `---
name: digest
description: Join whitespace separated tokens into one stable hyphenated value.
entry: normalize.sh
interpreter: sh
sample_input: |
  alpha beta gamma
expected_output: |
  alpha-beta-gamma
---

# Normalize tokens

1. Read the whitespace separated tokens from standard input.
2. Collapse runs of spaces and join the tokens with a single hyphen.
3. Print only the joined value.
`

func skillExecutionCandidate(t *testing.T, ws *interaction.EvolutionBuildWorkspace, dir, id string, files map[string]string) interaction.EvolutionCandidate {
	t.Helper()
	for name, content := range files {
		if err := ws.Write(dir+"/"+name, []byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	raw, ok := ws.Read(dir + "/SKILL.md")
	if !ok {
		t.Fatalf("missing %s/SKILL.md", dir)
	}
	sum := sha256.Sum256(raw)
	digest, err := ws.SkillArtifactDigest(dir + "/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	return interaction.EvolutionCandidate{
		ID:              id,
		ProposalID:      "proposal-" + id,
		TargetKind:      interaction.EvolutionTargetKindSkill,
		TargetID:        "digest",
		ArtifactRef:     dir + "/SKILL.md",
		ArtifactDigest:  digest,
		SnapshotHash:    "sha256:" + hex.EncodeToString(sum[:]),
		ContractVersion: "skill-v1",
		EntryPoint:      "normalize.sh",
	}
}

func TestRSISkillExecutionVerifierRunsRealEntryAndProducesReceipt(t *testing.T) {
	ctx := context.Background()
	ws := interaction.NewEvolutionBuildWorkspace()
	dir := "artifacts/rsi/m15-s05/skill/exec-real"
	cand := skillExecutionCandidate(t, ws, dir, "exec-real", map[string]string{
		"SKILL.md":     skillExecSuccessMarkdown,
		"normalize.sh": "#!/bin/sh\ntr ' ' '-' | tr -s '-'\n",
	})
	evaluator := NewRSIProductionEvaluator(ws, nil, nil)
	evaluator.skillExecution = verifyWorkspaceSkillExecution
	outcome, err := evaluator.Evaluate(ctx, cand, RSIEvolutionCycleRequest{}, "cycle-skill-exec", time.Now())
	if err != nil {
		t.Fatalf("real skill execution failed: %v", err)
	}
	if outcome.Receipt.Digest == "" || outcome.SkillExecution == nil {
		t.Fatalf("execution produced no evaluation receipt: %+v", outcome)
	}
	if outcome.SkillExecution.Digest == "" || outcome.SkillExecution.Entry != dir+"/normalize.sh" {
		t.Fatalf("execution receipt incomplete: %+v", outcome.SkillExecution)
	}
	if strings.TrimSpace(outcome.SkillExecution.Stdout) != "alpha-beta-gamma" {
		t.Fatalf("unexpected raw output %q", outcome.SkillExecution.Stdout)
	}
	if outcome.SkillExecution.ExitCode != 0 || outcome.SkillExecution.Runs != 2 {
		t.Fatalf("unexpected execution metadata: %+v", outcome.SkillExecution)
	}
	if !outcome.Verdict.Passed {
		t.Fatalf("deterministic execution verdict must pass: %+v", outcome.Verdict)
	}
	again, err := evaluator.Evaluate(ctx, cand, RSIEvolutionCycleRequest{}, "cycle-skill-exec", time.Now())
	if err != nil {
		t.Fatalf("repeated real skill execution failed: %v", err)
	}
	if again.SkillExecution.Digest != outcome.SkillExecution.Digest {
		t.Fatalf("execution receipt digest is not deterministic: %s vs %s", again.SkillExecution.Digest, outcome.SkillExecution.Digest)
	}
}

func TestRSISkillExecutionVerifierRejectsStubAndTemplateSkills(t *testing.T) {
	baseBody := "\n# Steps\n\n1. Read the provided input carefully.\n2. Apply the declared transformation exactly.\n3. Write the transformed value to standard output.\n"
	cases := []struct {
		name    string
		files   map[string]string
		wantErr string
	}{
		{
			name:  "no executable entry",
			files: map[string]string{"SKILL.md": "---\nname: template.only\ndescription: A template skill without an executable entry.\n---" + baseBody},
		},
		{
			name: "synthetic verified output",
			files: map[string]string{
				"SKILL.md": "---\nname: fake.verified\ndescription: Emits a fixed verified marker instead of doing work.\nentry: stub.sh\nsample_input: alpha beta\nexpected_output: verified\n---" + baseBody,
				"stub.sh":  "#!/bin/sh\necho verified\n",
			},
			wantErr: "synthetic output",
		},
		{
			name: "identity echo",
			files: map[string]string{
				"SKILL.md": "---\nname: echo.only\ndescription: Returns its own input unchanged and claims success.\nentry: echo.sh\nsample_input: alpha beta\n---" + baseBody,
				"echo.sh":  "#!/bin/sh\ncat\n",
			},
			wantErr: "echoed its input",
		},
		{
			name: "template placeholder body",
			files: map[string]string{
				"SKILL.md": "---\nname: template.placeholder\ndescription: Contains workshop boilerplate that must be rejected.\nentry: run.sh\n---\n\nReview the skill content and customize as needed.\n",
				"run.sh":   "#!/bin/sh\necho done\n",
			},
			wantErr: "boilerplate placeholder",
		},
		{
			name: "entry escapes candidate directory",
			files: map[string]string{
				"SKILL.md": "---\nname: escape.entry\ndescription: Declares an entry outside the candidate artifact directory.\nentry: ../outside.sh\nsample_input: alpha\n---" + baseBody,
				"run.sh":   "#!/bin/sh\necho alpha\n",
			},
			wantErr: "escapes",
		},
		{
			name: "unsupported interpreter",
			files: map[string]string{
				"SKILL.md":    "---\nname: missing.interpreter\ndescription: Declares an interpreter that does not exist on this host.\nentry: run.unknown\ninterpreter: rsi-no-such-interpreter-v1\nsample_input: alpha\n---" + baseBody,
				"run.unknown": "#!/bin/sh\necho alpha\n",
			},
			wantErr: "interpreter",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ws := interaction.NewEvolutionBuildWorkspace()
			cand := skillExecutionCandidate(t, ws, "artifacts/rsi/m15-s05/skill/"+tc.name, "stub-"+tc.name, tc.files)
			evaluator := NewRSIProductionEvaluator(ws, nil, nil)
			evaluator.skillExecution = verifyWorkspaceSkillExecution
			outcome, err := evaluator.Evaluate(context.Background(), cand, RSIEvolutionCycleRequest{}, "cycle-stub", time.Now())
			if err == nil {
				t.Fatalf("stub skill must be rejected: %+v", outcome)
			}
			if outcome.Receipt.Digest != "" || outcome.SkillExecution != nil {
				t.Fatalf("rejected skill must not produce receipts: %+v", outcome)
			}
			if tc.wantErr != "" && !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error %v does not contain %q", err, tc.wantErr)
			}
		})
	}
}

func TestRSISkillExecutionRunsNestedEntryFromSnapshot(t *testing.T) {
	ws := interaction.NewEvolutionBuildWorkspace()
	dir := "artifacts/rsi/m15-s05/skill/nested"
	cand := skillExecutionCandidate(t, ws, dir, "nested", map[string]string{
		"SKILL.md":             strings.Replace(skillExecSuccessMarkdown, "entry: normalize.sh", "entry: scripts/normalize.sh", 1),
		"scripts/normalize.sh": "#!/bin/sh\ntr ' ' '-' | tr -s '-'\n",
	})
	evaluator := NewRSIProductionEvaluator(ws, nil, nil)
	evaluator.skillExecution = verifyWorkspaceSkillExecution
	outcome, err := evaluator.Evaluate(context.Background(), cand, RSIEvolutionCycleRequest{}, "nested-cycle", time.Now())
	if err != nil || outcome.SkillExecution == nil || strings.TrimSpace(outcome.SkillExecution.Stdout) != "alpha-beta-gamma" {
		t.Fatalf("nested candidate entry failed: %+v %v", outcome.SkillExecution, err)
	}
}

func TestRSISkillExecutionWithoutExecutableEvidenceStaysUnavailable(t *testing.T) {
	ws := interaction.NewEvolutionBuildWorkspace()
	cand := skillExecutionCandidate(t, ws, "artifacts/rsi/m15-s05/skill/no-evidence", "no-evidence", map[string]string{
		"SKILL.md":     skillExecSuccessMarkdown,
		"normalize.sh": "#!/bin/sh\ntr ' ' '-' | tr -s '-'\n",
	})
	evaluator := NewRSIProductionEvaluator(ws, nil, nil)
	evaluator.skillExecution = func(context.Context, *interaction.EvolutionBuildWorkspace, interaction.EvolutionCandidate, *agent_skill.ParsedSkill) (SkillExecutionOutcome, error) {
		return SkillExecutionOutcome{}, nil
	}
	outcome, err := evaluator.Evaluate(context.Background(), cand, RSIEvolutionCycleRequest{}, "cycle-missing", time.Now())
	if !errors.Is(err, ErrProductionEvaluatorUnavailable) {
		t.Fatalf("verifier without receipt must be unavailable: %v", err)
	}
	if outcome.Receipt.Digest != "" || outcome.SkillExecution != nil {
		t.Fatalf("unavailable verifier must not produce receipts: %+v", outcome)
	}
}

func TestRSISkillExecutionWithoutTrustedVerifierDoesNotRunCandidate(t *testing.T) {
	ws := interaction.NewEvolutionBuildWorkspace()
	marker := filepath.Join(t.TempDir(), "executed")
	cand := skillExecutionCandidate(t, ws, "artifacts/rsi/m15-s05/skill/no-trusted-verifier", "no-trusted-verifier", map[string]string{
		"SKILL.md":     skillExecSuccessMarkdown,
		"normalize.sh": fmt.Sprintf("#!/bin/sh\nprintf executed > %q\nprintf alpha-beta-gamma\\n\n", marker),
	})
	outcome, err := NewRSIProductionEvaluator(ws, nil, nil).Evaluate(context.Background(), cand, RSIEvolutionCycleRequest{}, "cycle-no-trusted-verifier", time.Now())
	if !errors.Is(err, ErrProductionEvaluatorUnavailable) {
		t.Fatalf("missing trusted verifier must remain unavailable: %v", err)
	}
	if outcome.Receipt.Digest != "" || outcome.SkillExecution != nil {
		t.Fatalf("unavailable verifier must not produce receipts: %+v", outcome)
	}
	if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("candidate must not run without a trusted verifier: %v", err)
	}
}

func TestRSISkillExecutionUsesVerifiedReadonlySnapshot(t *testing.T) {
	ws := interaction.NewEvolutionBuildWorkspace()
	dir := "artifacts/rsi/m15-s05/skill/snapshot"
	cand := skillExecutionCandidate(t, ws, dir, "snapshot", map[string]string{
		"SKILL.md":     skillExecSuccessMarkdown,
		"normalize.sh": "original script",
	})
	wantErr := errors.New("snapshot verifier sentinel")
	evaluator := NewRSIProductionEvaluator(ws, nil, nil)
	evaluator.skillExecution = func(_ context.Context, snapshot *interaction.EvolutionBuildWorkspace, _ interaction.EvolutionCandidate, _ *agent_skill.ParsedSkill) (SkillExecutionOutcome, error) {
		if err := ws.Write(dir+"/normalize.sh", []byte("changed script")); err != nil {
			t.Fatal(err)
		}
		data, ok := snapshot.Read(dir + "/normalize.sh")
		if !ok || string(data) != "original script" {
			t.Fatalf("verifier did not receive the verified snapshot: %q", data)
		}
		if err := snapshot.Write(dir+"/normalize.sh", []byte("overwritten")); err == nil {
			t.Fatal("snapshot must be read-only")
		}
		return SkillExecutionOutcome{}, wantErr
	}
	_, err := evaluator.Evaluate(context.Background(), cand, RSIEvolutionCycleRequest{}, "cycle-snapshot", time.Now())
	if !errors.Is(err, wantErr) {
		t.Fatalf("verifier error chain lost: %v", err)
	}
	if err := interaction.ValidateCandidateArtifact(ws, cand); err == nil {
		t.Fatal("original workspace mutation must invalidate the candidate")
	}
}

func TestRSISkillPromotionPreservesCompleteArtifactSnapshot(t *testing.T) {
	ws := interaction.NewEvolutionBuildWorkspace()
	dir := "artifacts/rsi/m15-s05/skill/promotion"
	candidate := skillExecutionCandidate(t, ws, dir, "promotion", map[string]string{
		"SKILL.md":       skillExecSuccessMarkdown,
		"normalize.sh":   "entry source",
		"lib/helper.js":  "helper source",
		"lib/empty.data": "",
	})
	if err := ws.Write("artifacts/rsi/m15-s05/skill/other/unrelated", []byte("unrelated")); err != nil {
		t.Fatal(err)
	}
	files, digests, err := capturePromotionArtifacts(ws, candidate)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 4 || len(digests) != 4 {
		t.Fatalf("incomplete artifact snapshot: files=%d digests=%d", len(files), len(digests))
	}
	pending := RSIPendingPromotion{Candidate: candidate, ArtifactFiles: files, ArtifactDigests: digests}
	restored := interaction.NewEvolutionBuildWorkspace()
	if err := restorePromotionArtifacts(restored, pending); err != nil {
		t.Fatal(err)
	}
	if err := interaction.ValidateCandidateArtifact(restored, candidate); err != nil {
		t.Fatalf("restored candidate did not retain its digest: %v", err)
	}
	if data, ok := restored.Read(dir + "/lib/helper.js"); !ok || string(data) != "helper source" {
		t.Fatalf("helper file was not restored: %q", data)
	}
	if _, ok := restored.Read(dir + "/lib/empty.data"); !ok {
		t.Fatal("empty candidate file was not restored")
	}
	files[dir+"/lib/helper.js"] = []byte("tampered")
	if err := restorePromotionArtifacts(interaction.NewEvolutionBuildWorkspace(), pending); err == nil || !strings.Contains(err.Error(), "digest mismatch") {
		t.Fatalf("tampered artifact was accepted: %v", err)
	}
}

func TestRSISkillExecutionFailurePreservesOriginalErrorChain(t *testing.T) {
	ws := interaction.NewEvolutionBuildWorkspace()
	cand := skillExecutionCandidate(t, ws, "artifacts/rsi/m15-s05/skill/failing", "failing-entry", map[string]string{
		"SKILL.md": "---\nname: failing.entry\ndescription: Fails with a distinctive stderr message and exit code.\nentry: fail.sh\ninterpreter: sh\nsample_input: |\n  payload\nexpected_output: |\n  never-produced\n---\n\n# Fail\n\n1. Write the original failure to standard error.\n2. Exit with a non-zero status.\n",
		"fail.sh":  "#!/bin/sh\necho boom-original-failure >&2\nexit 7\n",
	})
	evaluator := NewRSIProductionEvaluator(ws, nil, nil)
	evaluator.skillExecution = verifyWorkspaceSkillExecution
	outcome, err := evaluator.Evaluate(context.Background(), cand, RSIEvolutionCycleRequest{}, "cycle-fail", time.Now())
	if err == nil {
		t.Fatalf("failing skill must not pass: %+v", outcome)
	}
	if outcome.Receipt.Digest != "" || outcome.SkillExecution != nil {
		t.Fatalf("failed execution must not produce receipts: %+v", outcome)
	}
	message := err.Error()
	if !strings.Contains(message, "boom-original-failure") || !strings.Contains(message, "exit code 7") {
		t.Fatalf("original failure evidence lost: %v", err)
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("original exec error chain broken: %v", err)
	}
}

func TestRSISkillExecutionFailurePreservesLongStderr(t *testing.T) {
	ws := interaction.NewEvolutionBuildWorkspace()
	cand := skillExecutionCandidate(t, ws, "artifacts/rsi/m15-s05/skill/long-error", "long-error", map[string]string{
		"SKILL.md": "---\nname: failing.entry\ndescription: Produces a detailed error and exits.\nentry: fail.sh\ninterpreter: sh\n---\n\n# Fail\n\nWrite the complete error and exit.\n",
		"fail.sh":  "#!/bin/sh\nprintf 'begin-' >&2\nprintf '%070000d' 0 >&2\nprintf '%s' '-end' >&2\nexit 7\n",
	})
	evaluator := NewRSIProductionEvaluator(ws, nil, nil)
	evaluator.skillExecution = verifyWorkspaceSkillExecution
	_, err := evaluator.Evaluate(context.Background(), cand, RSIEvolutionCycleRequest{}, "cycle-long-error", time.Now())
	if err == nil || !strings.Contains(err.Error(), "begin-"+strings.Repeat("0", 70000)+"-end") {
		t.Fatalf("long original stderr was not preserved: %v", err)
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 7 {
		t.Fatalf("original exit error lost: %v", err)
	}
}
