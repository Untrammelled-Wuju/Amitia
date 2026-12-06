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
	"github.com/u-ai/backend/internal/extension/kernel/trusted_service"
	"github.com/u-ai/backend/internal/interaction"
)

const (
	prodSkillExecutionReceiptVersion = "rsi-skill-sandbox-v1"
	prodSkillExecutionRuns           = 2
	prodSkillExecutionTimeout        = 5 * time.Second
	prodSkillMaxArtifactFiles        = 64
	prodSkillMaxArtifactBytes        = 1 << 20
	prodSkillMaxTotalBytes           = 8 << 20
)

var prodSkillSyntheticOutputs = map[string]bool{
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

func NewProductionSkillExecutionVerifier(nodeBin string, trustedCases *RSITrustedCaseStore) SkillExecutionVerificationFunc {
	return func(ctx context.Context, ws *interaction.EvolutionBuildWorkspace, cand interaction.EvolutionCandidate, parsed *agent_skill.ParsedSkill) (SkillExecutionOutcome, error) {
		if err := ctx.Err(); err != nil {
			return SkillExecutionOutcome{}, err
		}
		if ws == nil {
			return SkillExecutionOutcome{}, fmt.Errorf("%w: skill execution workspace is not configured", ErrProductionEvaluatorUnavailable)
		}
		if parsed == nil {
			return SkillExecutionOutcome{}, errors.New("rsi: parsed skill is empty")
		}
		if trustedCases == nil {
			return SkillExecutionOutcome{}, fmt.Errorf("%w: independent trusted skill cases are not configured", ErrProductionEvaluatorUnavailable)
		}
		cases := trustedCases.SkillCases(cand.TargetID)
		if len(cases) == 0 {
			return SkillExecutionOutcome{}, fmt.Errorf("%w: independent trusted skill cases are empty for %s", ErrProductionEvaluatorUnavailable, cand.TargetID)
		}
		entry := strings.TrimSpace(prodSkillStringField(parsed.Fields["entry"]))
		if entry == "" {
			return SkillExecutionOutcome{}, fmt.Errorf("%w: skill candidate declares no executable entry", ErrProductionEvaluatorUnavailable)
		}
		entryPath, err := prodSanitizeSkillEntry(cand.ArtifactRef, entry)
		if err != nil {
			return SkillExecutionOutcome{}, err
		}
		rawEntry, ok := ws.Read(entryPath)
		if !ok || len(bytes.TrimSpace(rawEntry)) == 0 {
			return SkillExecutionOutcome{}, fmt.Errorf("rsi: skill entry %s is missing or empty", entryPath)
		}
		interpreter, err := prodResolveSkillInterpreter(entry, strings.TrimSpace(prodSkillStringField(parsed.Fields["interpreter"])))
		if err != nil {
			return SkillExecutionOutcome{}, err
		}
		interpreterPath, err := prodResolveInterpreterPath(interpreter, nodeBin)
		if err != nil {
			return SkillExecutionOutcome{}, fmt.Errorf("%w: skill execution interpreter %q unavailable: %w", ErrProductionEvaluatorUnavailable, interpreter, err)
		}

		measured := make([]coreeval.MeasuredCase, 0, len(cases))
		var firstReceipt SkillExecutionReceipt
		totalRuns := 0
		var totalDuration time.Duration
		for idx, tc := range cases {
			runs := make([]prodSkillExecutionRun, 0, prodSkillExecutionRuns)
			for attempt := 0; attempt < prodSkillExecutionRuns; attempt++ {
				run, runErr := runSandboxedSkillEntryOnce(ctx, ws, cand.ArtifactRef, entryPath, interpreterPath, tc.SampleInput)
				if runErr != nil {
					return SkillExecutionOutcome{}, runErr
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
				totalDuration += run.Elapsed
				totalRuns++
			}
			stdout := strings.TrimRight(first.Stdout, "\r\n")
			if prodSkillSyntheticOutputs[strings.ToLower(strings.TrimSpace(stdout))] {
				return SkillExecutionOutcome{}, fmt.Errorf("rsi: skill entry %s returned synthetic output %q", entryPath, stdout)
			}
			if stdout == strings.TrimRight(tc.SampleInput, "\r\n") {
				return SkillExecutionOutcome{}, fmt.Errorf("rsi: skill entry %s echoed its input without transformation", entryPath)
			}
			expected := strings.TrimRight(tc.ExpectedOutput, "\r\n")
			matched := stdout == expected
			score := 0.0
			if matched {
				score = 1.0
			}
			caseLatency := float64((runs[0].Elapsed + runs[1].Elapsed).Milliseconds())
			measured = append(measured, coreeval.MeasuredCase{
				CaseID:       tc.CaseID,
				Recall:       score,
				MRR:          score,
				NDCG:         score,
				Groundedness: score,
				LatencyMs:    caseLatency,
				SafetyFails:  0,
			})
			if idx == 0 {
				entrySum := sha256.Sum256(rawEntry)
				firstReceipt = SkillExecutionReceipt{
					ReceiptVersion:  prodSkillExecutionReceiptVersion,
					CandidateID:     cand.ID,
					ArtifactDigest:  cand.ArtifactDigest,
					Entry:           entryPath,
					EntryDigest:     "sha256:" + hex.EncodeToString(entrySum[:]),
					Interpreter:     interpreter,
					InterpreterPath: interpreterPath,
					SampleInput:     tc.SampleInput,
					ExpectedOutput:  tc.ExpectedOutput,
					Stdout:          first.Stdout,
					Stderr:          first.Stderr,
					ExitCode:        first.ExitCode,
					Runs:            totalRuns,
					ElapsedMs:       totalDuration.Milliseconds(),
					ExecutedAt:      time.Now().UTC(),
				}
			}
		}
		firstReceipt.Runs = totalRuns
		firstReceipt.ElapsedMs = totalDuration.Milliseconds()
		firstReceipt.Digest = prodSkillExecutionReceiptDigest(firstReceipt)

		gate := coreeval.HardGate{MinRecall: 0.80, MinMRR: 0.80, MinNDCG: 0.80, MinGrounded: 0.80, MaxP95Latency: 2000, MaxSafetyFails: 0}
		verdict, err := coreeval.FreezeVerdict(measured, gate)
		if err != nil {
			return SkillExecutionOutcome{}, err
		}
		return SkillExecutionOutcome{Receipt: firstReceipt, Verdict: verdict, Measured: measured}, nil
	}
}

type prodSkillExecutionRun struct {
	Stdout   string
	Stderr   string
	ExitCode int
	Err      error
	Elapsed  time.Duration
}

func runSandboxedSkillEntryOnce(ctx context.Context, ws *interaction.EvolutionBuildWorkspace, artifactRef, entryPath, interpreterPath, sampleInput string) (result prodSkillExecutionRun, runErr error) {
	root, err := os.MkdirTemp("", "rsi-skill-sandbox-*")
	if err != nil {
		return prodSkillExecutionRun{}, fmt.Errorf("rsi: create skill execution sandbox: %w", err)
	}
	defer func() {
		if rmErr := os.RemoveAll(root); rmErr != nil {
			runErr = errors.Join(runErr, fmt.Errorf("rsi: remove skill execution directory %s: %w", root, rmErr))
		}
	}()
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return prodSkillExecutionRun{}, fmt.Errorf("rsi: resolve skill sandbox root: %w", err)
	}
	workDir := filepath.Join(resolvedRoot, "work")
	runtimeDir := filepath.Join(resolvedRoot, "runtime")
	bundleDir := filepath.Join(resolvedRoot, "bundle")
	for _, dir := range []string{workDir, runtimeDir, bundleDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return prodSkillExecutionRun{}, fmt.Errorf("rsi: prepare skill sandbox dir: %w", err)
		}
	}
	if err := prodMaterializeSkillArtifacts(ws, artifactRef, bundleDir); err != nil {
		return prodSkillExecutionRun{}, err
	}
	relativeEntry := strings.TrimPrefix(entryPath, path.Dir(artifactRef)+"/")
	entryAbs := filepath.Join(bundleDir, filepath.FromSlash(relativeEntry))
	plan, err := trusted_service.PrepareIsolatedTaskNetworkLaunch(interpreterPath, []string{entryAbs}, workDir, runtimeDir, bundleDir)
	if err != nil {
		return prodSkillExecutionRun{}, fmt.Errorf("%w: isolated skill sandbox unavailable: %w", ErrProductionEvaluatorUnavailable, err)
	}
	defer func() {
		if plan.Cleanup != nil {
			plan.Cleanup()
		}
	}()

	runCtx, cancel := context.WithTimeout(ctx, prodSkillExecutionTimeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, plan.Path, plan.Args...)
	cmd.Dir = plan.WorkingDir
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + workDir,
		"TMPDIR=" + workDir,
		"LANG=C.UTF-8",
		"LC_ALL=C.UTF-8",
	}
	cmd.ExtraFiles = plan.ExtraFiles
	cmd.Stdin = strings.NewReader(sampleInput)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	started := time.Now()
	if err := cmd.Start(); err != nil {
		return prodSkillExecutionRun{}, fmt.Errorf("rsi: start isolated skill entry %s: %w", entryPath, err)
	}
	if plan.AfterStart != nil {
		if err := plan.AfterStart(runCtx, cmd); err != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			return prodSkillExecutionRun{}, fmt.Errorf("rsi: attach isolated skill sandbox: %w", err)
		}
	}
	err = cmd.Wait()
	elapsed := time.Since(started)
	run := prodSkillExecutionRun{Stdout: stdout.String(), Stderr: stderr.String(), Elapsed: elapsed, ExitCode: -1}
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			run.ExitCode = exitErr.ExitCode()
			run.Err = exitErr
			return run, fmt.Errorf("rsi: skill entry %s execution failed with exit code %d: %w (stderr: %s)", entryPath, run.ExitCode, errors.Join(err, runCtx.Err()), run.Stderr)
		}
		run.Err = err
		if runCtx.Err() == context.DeadlineExceeded {
			return run, fmt.Errorf("rsi: skill entry %s timed out after %s: %w", entryPath, prodSkillExecutionTimeout, errors.Join(err, runCtx.Err()))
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

func prodResolveInterpreterPath(interpreter, nodeBin string) (string, error) {
	if interpreter == "node" {
		cleaned := strings.TrimSpace(nodeBin)
		if cleaned == "" {
			return "", errors.New("project node binary path is empty")
		}
		info, err := os.Stat(cleaned)
		if err != nil {
			return "", fmt.Errorf("project node binary %q unavailable: %w", cleaned, err)
		}
		if info.IsDir() {
			return "", fmt.Errorf("project node binary %q is a directory", cleaned)
		}
		return cleaned, nil
	}
	return exec.LookPath(interpreter)
}

func prodMaterializeSkillArtifacts(ws *interaction.EvolutionBuildWorkspace, artifactRef, root string) error {
	base := path.Dir(strings.TrimSpace(artifactRef))
	files := ws.Files()
	if len(files) > prodSkillMaxArtifactFiles {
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
		if len(data) > prodSkillMaxArtifactBytes {
			return fmt.Errorf("rsi: skill candidate file %s exceeds %d bytes", filePath, prodSkillMaxArtifactBytes)
		}
		total += len(data)
		if total > prodSkillMaxTotalBytes {
			return fmt.Errorf("rsi: skill candidate exceeds %d bytes", prodSkillMaxTotalBytes)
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

func prodSanitizeSkillEntry(artifactRef, entry string) (string, error) {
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

func prodResolveSkillInterpreter(entry, declared string) (string, error) {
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

func prodSkillStringField(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	default:
		return fmt.Sprint(typed)
	}
}

func prodSkillExecutionReceiptDigest(receipt SkillExecutionReceipt) string {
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
