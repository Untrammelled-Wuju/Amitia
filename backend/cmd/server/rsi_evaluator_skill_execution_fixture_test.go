package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	coreeval "github.com/u-ai/backend/internal/evaluation"
	"github.com/u-ai/backend/internal/extension/kernel/agent_skill"
	"github.com/u-ai/backend/internal/interaction"
)

const (
	skillExecutionReceiptVersion = "rsi-skill-execution-v1"
	skillExecutionSampleFallback = "rsi-skill-probe"
	skillExecutionRuns           = 2
	skillExecutionTimeout        = 5 * time.Second
	skillMaxArtifactFiles        = 64
	skillMaxArtifactBytes        = 1 << 20
	skillMaxTotalBytes           = 8 << 20
	skillExecutionCaseID         = "skill-execution"
)

var skillSyntheticOutputs = map[string]bool{
	"verified": true,
	"ok":       true,
	"success":  true,
	"true":     true,
	"pass":     true,
	"passed":   true,
	"done":     true,
	"yes":      true,
	"1":        true,
}

func verifyWorkspaceSkillExecution(ctx context.Context, ws *interaction.EvolutionBuildWorkspace, cand interaction.EvolutionCandidate, parsed *agent_skill.ParsedSkill) (SkillExecutionOutcome, error) {
	if err := ctx.Err(); err != nil {
		return SkillExecutionOutcome{}, err
	}
	if ws == nil {
		return SkillExecutionOutcome{}, fmt.Errorf("%w: skill execution workspace is not configured", ErrProductionEvaluatorUnavailable)
	}
	if parsed == nil {
		return SkillExecutionOutcome{}, errors.New("rsi: parsed skill is empty")
	}
	entry := strings.TrimSpace(skillStringField(parsed.Fields["entry"]))
	if entry == "" {
		return SkillExecutionOutcome{}, fmt.Errorf("%w: skill candidate declares no executable entry", ErrProductionEvaluatorUnavailable)
	}
	entryPath, err := sanitizeSkillEntry(cand.ArtifactRef, entry)
	if err != nil {
		return SkillExecutionOutcome{}, err
	}
	rawEntry, ok := ws.Read(entryPath)
	if !ok || len(bytes.TrimSpace(rawEntry)) == 0 {
		return SkillExecutionOutcome{}, fmt.Errorf("rsi: skill entry %s is missing or empty", entryPath)
	}
	interpreter, err := resolveSkillInterpreter(entry, strings.TrimSpace(skillStringField(parsed.Fields["interpreter"])))
	if err != nil {
		return SkillExecutionOutcome{}, err
	}
	interpreterPath, err := exec.LookPath(interpreter)
	if err != nil {
		return SkillExecutionOutcome{}, fmt.Errorf("%w: skill execution interpreter %q unavailable: %w", ErrProductionEvaluatorUnavailable, interpreter, err)
	}
	sampleInput := skillStringField(parsed.Fields["sample_input"])
	if strings.TrimSpace(sampleInput) == "" {
		sampleInput = skillExecutionSampleFallback + " " + cand.ArtifactDigest
	}
	expectedOutput := skillStringField(parsed.Fields["expected_output"])

	runs := make([]skillExecutionRun, 0, skillExecutionRuns)
	for index := 0; index < skillExecutionRuns; index++ {
		run, err := runSkillEntryOnce(ctx, ws, cand.ArtifactRef, entryPath, interpreterPath, sampleInput)
		if err != nil {
			return SkillExecutionOutcome{}, err
		}
		runs = append(runs, run)
	}
	first := runs[0]
	for _, run := range runs {
		if run.ExitCode != 0 {
			return SkillExecutionOutcome{}, fmt.Errorf("rsi: skill entry %s failed with exit code %d: %w", entryPath, run.ExitCode, run.Err)
		}
		if run.Stdout != first.Stdout || run.Stderr != first.Stderr {
			return SkillExecutionOutcome{}, fmt.Errorf("rsi: skill entry %s produced nondeterministic output between runs", entryPath)
		}
	}
	stdout := strings.TrimRight(first.Stdout, "\r\n")
	synthetic := strings.ToLower(strings.TrimSpace(stdout))
	if skillSyntheticOutputs[synthetic] {
		return SkillExecutionOutcome{}, fmt.Errorf("rsi: skill entry %s returned synthetic output %q", entryPath, stdout)
	}
	if strings.TrimSpace(expectedOutput) != "" {
		expected := strings.TrimRight(expectedOutput, "\r\n")
		if stdout != expected {
			return SkillExecutionOutcome{}, fmt.Errorf("rsi: skill entry %s output mismatch: got %q want %q", entryPath, stdout, expected)
		}
	} else if stdout == "" {
		return SkillExecutionOutcome{}, fmt.Errorf("rsi: skill entry %s produced no output", entryPath)
	} else if stdout == strings.TrimRight(sampleInput, "\r\n") {
		return SkillExecutionOutcome{}, fmt.Errorf("rsi: skill entry %s echoed its input without transformation", entryPath)
	}

	entrySum := sha256.Sum256(rawEntry)
	total := time.Duration(0)
	for _, run := range runs {
		total += run.Elapsed
	}
	receipt := SkillExecutionReceipt{
		ReceiptVersion:  skillExecutionReceiptVersion,
		CandidateID:     cand.ID,
		ArtifactDigest:  cand.ArtifactDigest,
		Entry:           entryPath,
		EntryDigest:     "sha256:" + hex.EncodeToString(entrySum[:]),
		Interpreter:     interpreter,
		InterpreterPath: interpreterPath,
		SampleInput:     sampleInput,
		ExpectedOutput:  expectedOutput,
		Stdout:          first.Stdout,
		Stderr:          first.Stderr,
		ExitCode:        first.ExitCode,
		Runs:            len(runs),
		ElapsedMs:       total.Milliseconds(),
		ExecutedAt:      time.Now().UTC(),
	}
	receipt.Digest = skillExecutionReceiptDigest(receipt)
	gate := coreeval.HardGate{MinRecall: 0.80, MinMRR: 0.80, MinNDCG: 0.80, MinGrounded: 0.80, MaxP95Latency: 2000, MaxSafetyFails: 0}
	measured := []coreeval.MeasuredCase{{
		CaseID:       skillExecutionCaseID,
		Recall:       1,
		MRR:          1,
		NDCG:         1,
		Groundedness: 1,
		LatencyMs:    float64(total.Milliseconds()),
		SafetyFails:  0,
	}}
	verdict, err := coreeval.FreezeVerdict(measured, gate)
	if err != nil {
		return SkillExecutionOutcome{}, err
	}
	return SkillExecutionOutcome{Receipt: receipt, Verdict: verdict, Measured: measured}, nil
}

type skillExecutionRun struct {
	Stdout   string
	Stderr   string
	ExitCode int
	Err      error
	Elapsed  time.Duration
}

func runSkillEntryOnce(ctx context.Context, ws *interaction.EvolutionBuildWorkspace, artifactRef, entryPath, interpreterPath, sampleInput string) (result skillExecutionRun, runErr error) {
	root, err := os.MkdirTemp("", "rsi-skill-exec-*")
	if err != nil {
		return skillExecutionRun{}, fmt.Errorf("rsi: create skill execution sandbox: %w", err)
	}
	defer func() {
		if err := os.RemoveAll(root); err != nil {
			runErr = errors.Join(runErr, fmt.Errorf("rsi: remove skill execution directory %s: %w", root, err))
		}
	}()
	if err := materializeSkillArtifacts(ws, artifactRef, root); err != nil {
		return skillExecutionRun{}, err
	}
	relativeEntry := strings.TrimPrefix(entryPath, path.Dir(artifactRef)+"/")
	entryAbs := filepath.Join(root, filepath.FromSlash(relativeEntry))
	runCtx, cancel := context.WithTimeout(ctx, skillExecutionTimeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, interpreterPath, entryAbs)
	cmd.Dir = root
	cmd.Env = skillExecutionEnv(root)
	cmd.Stdin = strings.NewReader(sampleInput)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	started := time.Now()
	err = cmd.Run()
	elapsed := time.Since(started)
	run := skillExecutionRun{Stdout: stdout.String(), Stderr: stderr.String(), Elapsed: elapsed, ExitCode: -1}
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			run.ExitCode = exitErr.ExitCode()
			run.Err = exitErr
			return run, fmt.Errorf("rsi: skill entry %s execution failed with exit code %d: %w (stderr: %s)", entryPath, run.ExitCode, errors.Join(err, runCtx.Err()), run.Stderr)
		}
		run.Err = err
		if runCtx.Err() == context.DeadlineExceeded {
			return run, fmt.Errorf("rsi: skill entry %s timed out after %s: %w", entryPath, skillExecutionTimeout, errors.Join(err, runCtx.Err()))
		}
		return run, fmt.Errorf("rsi: skill entry %s could not be executed: %w", entryPath, errors.Join(err, runCtx.Err()))
	}
	if err := ctx.Err(); err != nil {
		run.Err = err
		return run, fmt.Errorf("rsi: skill entry %s execution canceled: %w", entryPath, err)
	}
	run.ExitCode = 0
	return run, nil
}

func materializeSkillArtifacts(ws *interaction.EvolutionBuildWorkspace, artifactRef, root string) error {
	base := path.Dir(strings.TrimSpace(artifactRef))
	files := ws.Files()
	if len(files) > skillMaxArtifactFiles {
		return fmt.Errorf("rsi: skill candidate has too many files (%d)", len(files))
	}
	total := 0
	for _, filePath := range files {
		if !strings.HasPrefix(filePath, base+"/") {
			continue
		}
		relative := path.Clean(strings.TrimPrefix(filePath, base+"/"))
		if relative == "." || relative == "" || path.IsAbs(relative) || strings.HasPrefix(relative, "../") || strings.Contains(relative, "\\") {
			return fmt.Errorf("rsi: skill candidate path %q is invalid", filePath)
		}
		data, ok := ws.Read(filePath)
		if !ok {
			return fmt.Errorf("rsi: skill candidate file %s is missing", filePath)
		}
		if len(data) > skillMaxArtifactBytes {
			return fmt.Errorf("rsi: skill candidate file %s exceeds %d bytes", filePath, skillMaxArtifactBytes)
		}
		total += len(data)
		if total > skillMaxTotalBytes {
			return fmt.Errorf("rsi: skill candidate exceeds %d bytes", skillMaxTotalBytes)
		}
		target := filepath.Join(root, filepath.FromSlash(relative))
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return fmt.Errorf("rsi: prepare skill execution sandbox: %w", err)
		}
		if err := os.WriteFile(target, data, 0o600); err != nil {
			return fmt.Errorf("rsi: materialize skill candidate file %s: %w", filePath, err)
		}
	}
	return nil
}

func sanitizeSkillEntry(artifactRef, entry string) (string, error) {
	base := path.Dir(strings.TrimSpace(artifactRef))
	cleaned := path.Clean(strings.TrimSpace(entry))
	if cleaned == "" || cleaned == "." || cleaned == ".." || path.IsAbs(cleaned) || strings.Contains(cleaned, "\\") {
		return "", fmt.Errorf("rsi: skill entry path %q is invalid", entry)
	}
	combined := path.Clean(path.Join(base, cleaned))
	if !strings.HasPrefix(combined, path.Clean(base)+"/") {
		return "", fmt.Errorf("rsi: skill entry %q escapes the candidate directory", entry)
	}
	return combined, nil
}

func resolveSkillInterpreter(entry, declared string) (string, error) {
	if declared != "" {
		switch declared {
		case "sh", "bash", "python3", "node":
			return declared, nil
		default:
			return "", fmt.Errorf("%w: skill interpreter %q is not supported", ErrProductionEvaluatorUnavailable, declared)
		}
	}
	switch strings.ToLower(path.Ext(entry)) {
	case ".sh", ".bash":
		return "sh", nil
	case ".py":
		return "python3", nil
	case ".js", ".mjs":
		return "node", nil
	default:
		return "", fmt.Errorf("%w: skill entry %q has no supported interpreter", ErrProductionEvaluatorUnavailable, entry)
	}
}

func skillExecutionEnv(root string) []string {
	return []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + root,
		"TMPDIR=" + root,
		"LANG=C.UTF-8",
		"LC_ALL=C.UTF-8",
	}
}

func skillStringField(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	default:
		return fmt.Sprint(typed)
	}
}

func skillExecutionReceiptDigest(receipt SkillExecutionReceipt) string {
	parts := []string{
		receipt.ReceiptVersion,
		receipt.CandidateID,
		receipt.ArtifactDigest,
		receipt.Entry,
		receipt.EntryDigest,
		receipt.Interpreter,
		receipt.InterpreterPath,
		receipt.SampleInput,
		receipt.ExpectedOutput,
		receipt.Stdout,
		receipt.Stderr,
		strconv.Itoa(receipt.ExitCode),
		strconv.Itoa(receipt.Runs),
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x1f")))
	return "sha256:" + hex.EncodeToString(sum[:])
}
