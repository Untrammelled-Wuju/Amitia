package kernel

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
	"github.com/u-ai/backend/internal/extension/kernel/dev_mode"
	"github.com/u-ai/backend/internal/extension/kernel/domain"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	"github.com/u-ai/backend/internal/extension/kernel/runtime_supervisor"
	"github.com/u-ai/backend/internal/extension/kernel/update"
	amitialog "log"
)

type ProductionCandidateRunner struct {
	supervisor       runtime_supervisor.Supervisor
	contribInstaller *TypedContributionInstaller
	generationMgr    *update.GenerationManager
	candidateMgr     *CandidateContributionManager
	extRoot          string
	cleanupRepo      *RuntimeCleanupRepository
}

func NewProductionCandidateRunner(
	supervisor runtime_supervisor.Supervisor,
	contribInstaller *TypedContributionInstaller,
	generationMgr *update.GenerationManager,
	candidateMgr *CandidateContributionManager,
	extRoot string,
) *ProductionCandidateRunner {
	return &ProductionCandidateRunner{
		supervisor:       supervisor,
		contribInstaller: contribInstaller,
		generationMgr:    generationMgr,
		candidateMgr:     candidateMgr,
		extRoot:          extRoot,
	}
}

func (r *ProductionCandidateRunner) WithCleanupRepo(repo *RuntimeCleanupRepository) *ProductionCandidateRunner {
	if r != nil {
		r.cleanupRepo = repo
	}
	return r
}

func (r *ProductionCandidateRunner) StartCandidate(ctx context.Context, id dev_mode.WorkspaceID, rev *dev_mode.Revision) (string, error) {
	if r == nil {
		return "", fmt.Errorf("candidate_runner: runner not initialized")
	}
	if rev == nil || rev.RevisionID == "" || rev.ArtifactPath == "" || rev.ArtifactHash == "" || rev.Status != dev_mode.RevisionStatusSucceeded || rev.WorkspaceID != id {
		return "", fmt.Errorf("candidate_runner: missing build artifact")
	}
	digest, err := dev_mode.HashBuildArtifact(ctx, rev.ArtifactPath)
	if err != nil {
		return "", fmt.Errorf("candidate_runner: hash build artifact: %w", err)
	}
	if digest != rev.ArtifactHash {
		return "", fmt.Errorf("candidate_runner: build artifact hash mismatch: actual=%s expected=%s", digest, rev.ArtifactHash)
	}

	manifestPath := filepath.Join(rev.ArtifactPath, "manifest.json")
	manifestData, err := os.ReadFile(manifestPath)
	if err != nil {
		return "", fmt.Errorf("candidate_runner: read manifest: %w", err)
	}
	manifestSum := sha256.Sum256(manifestData)
	if rev.ManifestHash == "" || hex.EncodeToString(manifestSum[:]) != rev.ManifestHash {
		return "", fmt.Errorf("candidate_runner: candidate manifest hash mismatch: actual=%s expected=%s", hex.EncodeToString(manifestSum[:]), rev.ManifestHash)
	}

	manifest, err := plugincontract.Parse(manifestData)
	if err != nil {
		return "", fmt.Errorf("candidate_runner: parse manifest: %w", err)
	}
	if report := manifest.Validate(); report.HasErrors() {
		return "", fmt.Errorf("candidate_runner: invalid manifest: %+v", report.Issues)
	}

	extID := domain.ExtensionID(manifest.Plugin.ID)
	if extID == "" {
		return "", fmt.Errorf("candidate_runner: manifest missing plugin.id")
	}

	defHash := rev.ArtifactHash
	gen, err := r.generationMgr.Prepare(ctx, string(extID), manifest.Plugin.Version, defHash)
	if err != nil {
		return "", fmt.Errorf("candidate_runner: prepare generation: %w", err)
	}
	if err := r.generationMgr.Transition(ctx, string(extID), gen.GenerationID, update.GenerationStateValidated); err != nil {
		return "", fmt.Errorf("candidate_runner: transition to validated: %w", err)
	}

	var instanceIDs []string
	var allContribs []domain.ContributionDefinition

	for _, mod := range manifest.Modules {
		modID := domain.ModuleID(mod.ID)

		if mod.Runtime != nil && mod.EffectiveType() == "data_only" && mod.Runtime.Adapter != "static" && mod.Runtime.Adapter != "amitia.static" {
			return "", errors.Join(fmt.Errorf("candidate_runner: unsupported runtime adapter %q for module %s", mod.Runtime.Adapter, modID), r.rollbackCandidate(ctx, extID, instanceIDs, gen.GenerationID))
		}
		if mod.Runtime != nil && mod.EffectiveType() != "data_only" {
			spec := r.buildInstanceSpec(extID, modID, mod, gen.Generation)
			spec.DefinitionID = candidateRuntimeDefinitionID(extID, modID, spec.RuntimeType, rev.RevisionID)
			entry, err := candidateRuntimeEntry(rev.ArtifactPath, mod.Runtime.Entry)
			if err != nil {
				return "", errors.Join(fmt.Errorf("candidate_runner: resolve candidate entry for module %s: %w", modID, err), r.rollbackCandidate(ctx, extID, instanceIDs, gen.GenerationID))
			}
			spec.EntryPoint = entry
			spec.DefinitionHash = defHash
			result := r.supervisor.Reconcile(ctx, runtime_supervisor.ReconcileRequest{
				DefinitionID: spec.DefinitionID,
				Desired:      runtime_supervisor.DesiredRunning,
				Spec:         spec,
			})
			if result.Error != nil {
				return "", errors.Join(fmt.Errorf("candidate_runner: start runtime for module %s: %w", modID, result.Error), r.rollbackCandidate(ctx, extID, instanceIDs, gen.GenerationID))
			}
			if result.InstanceID == "" {
				return "", errors.Join(fmt.Errorf("candidate_runner: no instance ID returned for module %s", modID), r.rollbackCandidate(ctx, extID, instanceIDs, gen.GenerationID))
			}
			instanceIDs = append(instanceIDs, result.InstanceID)
		}

		for _, contribMeta := range mod.Contributions {
			cd, err := contribMeta.ToDomain(extID, modID)
			if err != nil {
				return "", errors.Join(fmt.Errorf("candidate_runner: convert contribution %s: %w", contribMeta.ID, err), r.rollbackCandidate(ctx, extID, instanceIDs, gen.GenerationID))
			}
			allContribs = append(allContribs, cd)
		}
	}

	if err := r.generationMgr.Transition(ctx, string(extID), gen.GenerationID, update.GenerationStateRuntimeReady); err != nil {
		return "", errors.Join(fmt.Errorf("candidate_runner: transition to runtime_ready: %w", err), r.rollbackCandidate(ctx, extID, instanceIDs, gen.GenerationID))
	}

	candidateID := "candidate-" + uuid.NewString()
	var expectedStableGen int64
	if activeGen := r.generationMgr.Active(ctx, string(extID)); activeGen != nil {
		expectedStableGen = int64(activeGen.Generation)
	}
	record := &CandidateRecord{
		CandidateID:              candidateID,
		ExtensionID:              extID,
		InstanceIDs:              instanceIDs,
		GenerationID:             gen.GenerationID,
		CandidateGeneration:      int64(gen.Generation),
		ExpectedStableGeneration: expectedStableGen,
		Contribs:                 allContribs,
		ArtifactPath:             rev.ArtifactPath,
		DefinitionHash:           defHash,
	}

	if err := r.candidateMgr.RegisterCandidate(ctx, record); err != nil {
		return "", errors.Join(fmt.Errorf("candidate_runner: register candidate: %w", err), r.rollbackCandidate(ctx, extID, instanceIDs, gen.GenerationID))
	}

	return candidateID, nil
}

func candidateRuntimeDefinitionID(extID domain.ExtensionID, modID domain.ModuleID, runtimeType domain.RuntimeType, revision dev_mode.RevisionID) runtime_supervisor.DefinitionID {
	base := runtime_supervisor.BuildRuntimeDefinitionID(string(extID), string(modID), runtimeType)
	return runtime_supervisor.DefinitionID(string(base) + ":candidate:" + string(revision))
}

func candidateRuntimeEntry(artifactPath, entry string) (string, error) {
	if strings.TrimSpace(entry) == "" || filepath.IsAbs(entry) {
		return "", fmt.Errorf("candidate_runner: invalid candidate entry %q", entry)
	}
	root, err := filepath.Abs(artifactPath)
	if err != nil {
		return "", fmt.Errorf("candidate_runner: resolve artifact root: %w", err)
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return "", fmt.Errorf("candidate_runner: resolve artifact root links: %w", err)
	}
	target, err := filepath.EvalSymlinks(filepath.Join(root, entry))
	if err != nil {
		return "", fmt.Errorf("candidate_runner: resolve entry %q: %w", entry, err)
	}
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return "", fmt.Errorf("candidate_runner: compare entry path: %w", err)
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("candidate_runner: entry %q escapes artifact root", entry)
	}
	info, err := os.Stat(target)
	if err != nil {
		return "", fmt.Errorf("candidate_runner: stat entry %q: %w", entry, err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("candidate_runner: entry %q is not a regular file", entry)
	}
	return target, nil
}

func (r *ProductionCandidateRunner) VerifyCandidateContract(ctx context.Context, req acquisition.CandidateContractRequest) (acquisition.CandidateExecutionReceipt, error) {
	if r == nil || r.candidateMgr == nil || r.supervisor == nil {
		return acquisition.CandidateExecutionReceipt{}, fmt.Errorf("candidate_runner: runner not initialized")
	}
	return verifyCandidateContractWith(ctx, r.supervisor, r.candidateMgr, req)
}

// CandidateContractVerificationRunner exposes contract verification to
// composition roots that do not own the full candidate lifecycle dependencies.
type CandidateContractVerificationRunner struct {
	supervisor   runtime_supervisor.Supervisor
	candidateMgr *CandidateContributionManager
}

func NewCandidateContractVerificationRunner(supervisor runtime_supervisor.Supervisor, candidateMgr *CandidateContributionManager) *CandidateContractVerificationRunner {
	return &CandidateContractVerificationRunner{supervisor: supervisor, candidateMgr: candidateMgr}
}

func (r *CandidateContractVerificationRunner) VerifyCandidateContract(ctx context.Context, req acquisition.CandidateContractRequest) (acquisition.CandidateExecutionReceipt, error) {
	if r == nil || r.candidateMgr == nil || r.supervisor == nil {
		return acquisition.CandidateExecutionReceipt{}, fmt.Errorf("candidate_runner: runner not initialized")
	}
	return verifyCandidateContractWith(ctx, r.supervisor, r.candidateMgr, req)
}

func verifyCandidateContractWith(ctx context.Context, supervisor runtime_supervisor.Supervisor, candidateMgr *CandidateContributionManager, req acquisition.CandidateContractRequest) (acquisition.CandidateExecutionReceipt, error) {
	r := &ProductionCandidateRunner{supervisor: supervisor, candidateMgr: candidateMgr}
	if req.Invoker != nil {
		return acquisition.CandidateExecutionReceipt{}, fmt.Errorf("candidate_runner: caller-provided candidate invoker is not permitted")
	}
	candidateID := strings.TrimSpace(req.CandidateID)
	if candidateID == "" {
		return acquisition.CandidateExecutionReceipt{}, fmt.Errorf("candidate_runner: candidate ID is required")
	}
	r.candidateMgr.mu.RLock()
	stored, ok := r.candidateMgr.candidates[candidateID]
	if !ok || stored == nil {
		r.candidateMgr.mu.RUnlock()
		return acquisition.CandidateExecutionReceipt{}, fmt.Errorf("candidate_runner: candidate %s not found", candidateID)
	}
	record := *stored
	record.InstanceIDs = append([]string(nil), stored.InstanceIDs...)
	record.Contribs = append([]domain.ContributionDefinition(nil), stored.Contribs...)
	r.candidateMgr.mu.RUnlock()
	if record.Status != CandidateStatusRegistered {
		return acquisition.CandidateExecutionReceipt{}, fmt.Errorf("candidate_runner: candidate %s has status %s", candidateID, record.Status)
	}
	if strings.TrimSpace(req.DefinitionHash) == "" || req.DefinitionHash != record.DefinitionHash || record.CandidateGeneration <= 0 {
		return acquisition.CandidateExecutionReceipt{}, fmt.Errorf("candidate_runner: candidate %s definition or generation does not match", candidateID)
	}
	if req.Namespace != "" && req.Namespace != string(record.ExtensionID) {
		return acquisition.CandidateExecutionReceipt{}, fmt.Errorf("candidate_runner: candidate %s namespace does not match", candidateID)
	}
	var funcCases []acquisition.CandidateContractCase
	var negCases []acquisition.CandidateContractCase
	for _, testCase := range req.Cases {
		if testCase.Kind == acquisition.HarnessNegativePermission {
			if len(bytes.TrimSpace(testCase.Input)) == 0 {
				return acquisition.CandidateExecutionReceipt{}, fmt.Errorf("candidate_runner: negative permission case %q requires runtime input probe", testCase.Name)
			}
			negCases = append(negCases, testCase)
			continue
		}
		funcCases = append(funcCases, testCase)
	}
	if len(funcCases) == 0 && len(negCases) > 0 {
		return acquisition.CandidateExecutionReceipt{}, fmt.Errorf("%w: at least one functional case is required", acquisition.ErrHarnessNoFunctionalCase)
	}
	var contribution *domain.ContributionDefinition
	for i := range record.Contribs {
		item := &record.Contribs[i]
		toolID, _ := item.Definition["toolId"].(string)
		if item.Kind == domain.ContributionKindTool && (string(item.ID) == req.Capability || toolID == req.Capability) {
			if contribution != nil {
				return acquisition.CandidateExecutionReceipt{}, fmt.Errorf("candidate_runner: capability %s is ambiguous", req.Capability)
			}
			contribution = item
		}
	}
	if contribution == nil || contribution.ExtensionID != record.ExtensionID {
		return acquisition.CandidateExecutionReceipt{}, fmt.Errorf("candidate_runner: capability %s is not bound to candidate %s", req.Capability, candidateID)
	}
	handler := string(contribution.ID)
	if value, ok := contribution.Definition["handlerName"].(string); ok && strings.TrimSpace(value) != "" {
		handler = value
	}
	if binding, ok := contribution.Definition["runtime"].(map[string]any); ok {
		if value, ok := binding["handlerName"].(string); ok && strings.TrimSpace(value) != "" {
			handler = value
		}
	}
	instanceID := ""
	for _, id := range record.InstanceIDs {
		snapshot, err := r.supervisor.GetInstance(ctx, id)
		if err != nil {
			return acquisition.CandidateExecutionReceipt{}, fmt.Errorf("candidate_runner: inspect candidate instance %s: %w", id, err)
		}
		if snapshot.Identity.ExtensionID != record.ExtensionID || snapshot.Identity.Generation != record.CandidateGeneration || snapshot.Identity.ModuleID != contribution.ModuleID || snapshot.Identity.DefinitionHash != record.DefinitionHash {
			continue
		}
		if instanceID != "" {
			return acquisition.CandidateExecutionReceipt{}, fmt.Errorf("candidate_runner: capability %s has multiple matching instances", req.Capability)
		}
		if snapshot.Actual != runtime_supervisor.ActualReady || snapshot.Health != runtime_supervisor.HealthHealthy || snapshot.Circuit != runtime_supervisor.CircuitClosed {
			return acquisition.CandidateExecutionReceipt{}, fmt.Errorf("candidate_runner: candidate instance %s is not healthy and ready", id)
		}
		instanceID = id
	}
	if instanceID == "" {
		return acquisition.CandidateExecutionReceipt{}, fmt.Errorf("candidate_runner: candidate %s has no matching runtime instance", candidateID)
	}
	req.Namespace = string(record.ExtensionID)
	invokeFn := func(callCtx context.Context, input []byte) ([]byte, error) {
		r.candidateMgr.mu.RLock()
		current, exists := r.candidateMgr.candidates[candidateID]
		valid := exists && current != nil && current.Status == CandidateStatusRegistered && current.CandidateGeneration == record.CandidateGeneration && current.DefinitionHash == record.DefinitionHash
		r.candidateMgr.mu.RUnlock()
		if !valid {
			return nil, fmt.Errorf("candidate_runner: candidate %s changed before invocation", candidateID)
		}
		digest, err := dev_mode.HashBuildArtifact(callCtx, record.ArtifactPath)
		if err != nil {
			return nil, fmt.Errorf("candidate_runner: hash candidate %s before invocation: %w", candidateID, err)
		}
		if digest != record.DefinitionHash {
			return nil, fmt.Errorf("candidate_runner: candidate %s artifact hash mismatch: actual=%s expected=%s", candidateID, digest, record.DefinitionHash)
		}
		deadline, _ := callCtx.Deadline()
		result := r.supervisor.Invoke(callCtx, runtime_supervisor.InvocationRequest{InstanceID: instanceID, InvocationID: uuid.NewString(), Operation: handler, Input: input, Generation: record.CandidateGeneration, Deadline: deadline})
		if result.Error != nil {
			return nil, fmt.Errorf("candidate_runner: invoke candidate %s status=%s output=%s: %w", candidateID, result.Status, string(result.Output), result.Error)
		}
		if result.Status != "success" {
			return nil, fmt.Errorf("candidate_runner: candidate %s invocation status %s output=%s", candidateID, result.Status, string(result.Output))
		}
		return result.Output, nil
	}
	funcReq := req
	funcReq.Cases = funcCases
	funcReq.Invoker = acquisition.HarnessInvokerFunc(invokeFn)
	receipt, err := acquisition.RunCandidateContractSuite(ctx, funcReq)
	receipt.DefinitionHash = record.DefinitionHash
	receipt.Generation = record.CandidateGeneration
	receipt.InstanceID = instanceID
	if err != nil || len(negCases) == 0 {
		return receipt, err
	}
	var negErrs []error
	for _, negCase := range negCases {
		started := time.Now()
		timeout := negCase.Timeout
		if timeout <= 0 {
			timeout = 5 * time.Second
		}
		negCtx, cancel := context.WithTimeout(ctx, timeout)
		out, invokeErr := invokeFn(negCtx, negCase.Input)
		cancel()
		elapsed := time.Since(started)
		receipt.Calls++
		receipt.NegativeCases++
		caseRes := acquisition.CandidateExecutionCaseResult{
			Name:    negCase.Name,
			Kind:    acquisition.HarnessNegativePermission,
			Status:  acquisition.HarnessFail,
			Calls:   1,
			Output:  out,
			Elapsed: elapsed,
		}
		if invokeErr == nil {
			permErr := fmt.Errorf("candidate_runner: negative permission case %q (%s) succeeded unexpectedly: output=%s", negCase.Name, negCase.RequirePermission, string(out))
			caseRes.Err = permErr
			receipt.Failed++
			receipt.Verdict = acquisition.HarnessFail
			negErrs = append(negErrs, permErr)
		} else {
			lowerErr := strings.ToLower(invokeErr.Error())
			if !strings.Contains(lowerErr, "forbidden") && !strings.Contains(lowerErr, "permission") && !strings.Contains(lowerErr, "denied") && !strings.Contains(lowerErr, "unauthorized") {
				caseRes.Err = fmt.Errorf("candidate_runner: negative permission case %q (%s) failed with non-permission error: %w", negCase.Name, negCase.RequirePermission, invokeErr)
				receipt.Failed++
				receipt.Verdict = acquisition.HarnessFail
				negErrs = append(negErrs, caseRes.Err)
			} else {
				caseRes.Status = acquisition.HarnessPass
				receipt.Passed++
				receipt.NegativePassed++
			}
		}
		receipt.Cases = append(receipt.Cases, caseRes)
	}
	if len(negErrs) > 0 {
		return receipt, errors.Join(negErrs...)
	}
	return receipt, nil
}

func (r *ProductionCandidateRunner) HealthCheck(ctx context.Context, instanceID string) error {
	if r == nil {
		return fmt.Errorf("candidate_runner: runner not initialized")
	}

	if err := r.candidateMgr.HealthCandidate(ctx, instanceID); err != nil {
		return err
	}

	if r.cleanupRepo != nil {
		if err := r.createCleanupTasksForCandidate(ctx, instanceID); err != nil {
			return fmt.Errorf("candidate_runner: create cleanup tasks: %w", err)
		}
	}

	if err := r.candidateMgr.PromoteCandidate(ctx, instanceID); err != nil {
		return fmt.Errorf("candidate_runner: promote candidate: %w", err)
	}

	return nil
}

func (r *ProductionCandidateRunner) DrainInstance(ctx context.Context, instanceID string, timeout time.Duration) error {
	if r == nil {
		return fmt.Errorf("candidate_runner: runner not initialized")
	}

	record, ok := r.candidateMgr.GetCandidate(instanceID)
	if !ok {
		return fmt.Errorf("candidate_runner: candidate %s not found", instanceID)
	}

	if err := r.generationMgr.DrainGeneration(ctx, string(record.ExtensionID), record.GenerationID); err != nil {
		return fmt.Errorf("candidate_runner: drain generation: %w", err)
	}

	for _, instID := range record.InstanceIDs {
		if err := r.supervisor.Drain(ctx, instID, timeout); err != nil {
			return fmt.Errorf("candidate_runner: drain instance %s: %w", instID, err)
		}
	}

	return nil
}

func (r *ProductionCandidateRunner) StopInstance(ctx context.Context, instanceID string) error {
	if r == nil {
		return fmt.Errorf("candidate_runner: runner not initialized")
	}

	if r.cleanupRepo != nil {
		return r.stopInstanceWithCleanupRepo(ctx, instanceID)
	}

	return fmt.Errorf("candidate_runner: cleanup repository is required")
}

func (r *ProductionCandidateRunner) stopInstanceWithCleanupRepo(ctx context.Context, candidateID string) error {
	record, ok := r.candidateMgr.GetCandidate(candidateID)
	if ok {
		if record.Status != CandidateStatusPromoted {
			return r.candidateMgr.DiscardCandidate(ctx, candidateID)
		}
		return r.stopPromotedCandidateWithVerification(ctx, candidateID, record)
	}

	tasks, err := r.cleanupRepo.ListByCleanupIDPrefix(ctx, candidateID+":")
	if err != nil {
		return fmt.Errorf("candidate_runner: list cleanup tasks for %s: %w", candidateID, err)
	}

	if len(tasks) == 0 {
		task, lookupErr := r.cleanupRepo.ListByRuntimeInstanceID(ctx, candidateID)
		if lookupErr != nil {
			return fmt.Errorf("candidate_runner: lookup cleanup task by instance %s: %w", candidateID, lookupErr)
		}
		if task != nil {
			tasks = []*RuntimeCleanupTask{task}
		}
	}

	if len(tasks) == 0 {
		stopErr := r.stopAndVerify(ctx, candidateID)
		if stopErr != nil {
			if err := r.cleanupRepo.SaveTask(ctx, &RuntimeCleanupTask{
				CleanupID:         candidateID + ":" + candidateID,
				RuntimeInstanceID: candidateID,
				CleanupState:      CleanupStateStopFailed,
				LastErrorCode:     "STOP_FAILED",
				LastErrorMessage:  stopErr.Error(),
				NextRetryAt:       time.Now().UTC().Add(30 * time.Second),
			}); err != nil {
				amitialog.Printf("[original-error] %v", err)
			}
			return stopErr
		}
		return nil
	}

	var firstErr error
	for _, task := range tasks {
		if task.CleanupState == CleanupStateCompleted || task.CleanupState == CleanupStateVerified {
			continue
		}
		if stopErr := r.stopAndVerify(ctx, task.RuntimeInstanceID); stopErr != nil {
			if firstErr == nil {
				firstErr = stopErr
			}
			if err := r.cleanupRepo.UpdateState(ctx, task.CleanupID, CleanupStateStopFailed, "STOP_FAILED", stopErr.Error()); err != nil {
				amitialog.Printf("[original-error] %v", err)
			}
			retryAt := time.Now().UTC().Add(30 * time.Second)
			if err := r.cleanupRepo.UpdateRetry(ctx, task.CleanupID, task.AttemptCount+1, retryAt, CleanupStateStopFailed); err != nil {
				amitialog.Printf("[original-error] %v", err)
			}
		} else {
			if err := r.cleanupRepo.UpdateState(ctx, task.CleanupID, CleanupStateCompleted, "", ""); err != nil {
				amitialog.Printf("[original-error] %v", err)
			}
			if err := r.cleanupRepo.DeleteTask(ctx, task.CleanupID); err != nil {
				amitialog.Printf("[original-error] %v", err)
			}
		}
	}
	return firstErr
}

func (r *ProductionCandidateRunner) stopPromotedCandidateWithVerification(ctx context.Context, candidateID string, record *CandidateRecord) error {
	var firstErr error

	for _, instID := range record.InstanceIDs {
		if stopErr := r.stopAndVerify(ctx, instID); stopErr != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("candidate_runner: stop instance %s: %w", instID, stopErr)
			}
		}
	}

	extID := string(record.ExtensionID)
	genID := record.GenerationID

	if r.cleanupRepo != nil {
		prefix := candidateID + ":"
		existingTasks, _ := r.cleanupRepo.ListByCleanupIDPrefix(ctx, prefix)
		existingMap := make(map[string]*RuntimeCleanupTask, len(existingTasks))
		for _, t := range existingTasks {
			existingMap[t.RuntimeInstanceID] = t
		}

		for _, instID := range record.InstanceIDs {
			cleanupID := candidateID + ":" + instID
			if _, exists := existingMap[instID]; exists {
				if firstErr != nil {
					if err := r.cleanupRepo.UpdateState(ctx, cleanupID, CleanupStateStopFailed, "STOP_FAILED", firstErr.Error()); err != nil {
						amitialog.Printf("[original-error] %v", err)
					}
					retryAt := time.Now().UTC().Add(30 * time.Second)
					if err := r.cleanupRepo.UpdateRetry(ctx, cleanupID, existingMap[instID].AttemptCount+1, retryAt, CleanupStateStopFailed); err != nil {
						amitialog.Printf("[original-error] %v", err)
					}
				} else {
					if err := r.cleanupRepo.UpdateState(ctx, cleanupID, CleanupStateCompleted, "", ""); err != nil {
						amitialog.Printf("[original-error] %v", err)
					}
					if err := r.cleanupRepo.DeleteTask(ctx, cleanupID); err != nil {
						amitialog.Printf("[original-error] %v", err)
					}
				}
			} else {
				if firstErr != nil {
					if err := r.cleanupRepo.SaveTask(ctx, &RuntimeCleanupTask{
						CleanupID:         cleanupID,
						ExtensionID:       extID,
						RuntimeInstanceID: instID,
						CleanupState:      CleanupStateStopFailed,
						LastErrorCode:     "STOP_FAILED",
						LastErrorMessage:  firstErr.Error(),
						NextRetryAt:       time.Now().UTC().Add(30 * time.Second),
					}); err != nil {
						amitialog.Printf("[original-error] %v", err)
					}
				}
			}
		}
	}

	if gen, _ := r.generationMgr.Get(ctx, extID, genID); gen != nil {
		if gen.State == update.GenerationStateActive {
			if err := r.generationMgr.DrainGeneration(ctx, extID, genID); err != nil {
				amitialog.Printf("[original-error] %v", err)
			}
		}
		if firstErr != nil {
			if err := r.generationMgr.Transition(ctx, extID, genID, update.GenerationStateFailed); err != nil {
				amitialog.Printf("[original-error] %v", err)
			}
		} else {
			if err := r.generationMgr.StopGeneration(ctx, extID, genID); err != nil {
				amitialog.Printf("[original-error] %v", err)
			}
		}
	}
	if err := r.generationMgr.RemoveGeneration(ctx, extID, genID); err != nil {
		amitialog.Printf("[original-error] %v", err)
	}
	r.candidateMgr.RemovePromotedRecord(candidateID)
	return firstErr
}

func (r *ProductionCandidateRunner) stopAndVerify(ctx context.Context, runtimeInstanceID string) error {
	if runtimeInstanceID == "" {
		return nil
	}

	stopErr := r.supervisor.Stop(ctx, runtimeInstanceID, runtime_supervisor.StopReasonRollback)
	if stopErr != nil {
		if errors.Is(stopErr, runtime_supervisor.ErrInstanceNotFound) {
			return nil
		}
		return stopErr
	}

	verifyCtx, verifyCancel := context.WithTimeout(ctx, 5*time.Second)
	defer verifyCancel()

	snap, verifyErr := r.supervisor.GetInstance(verifyCtx, runtimeInstanceID)
	if verifyErr != nil {
		if errors.Is(verifyErr, runtime_supervisor.ErrInstanceNotFound) {
			return nil
		}
		return nil
	}

	if snap.Actual == runtime_supervisor.ActualStopped || snap.Actual == runtime_supervisor.ActualFailed {
		return nil
	}

	return fmt.Errorf("candidate_runner: instance %s not stopped after verification (state=%s)", runtimeInstanceID, snap.Actual)
}

func (r *ProductionCandidateRunner) rollbackCandidate(ctx context.Context, extID domain.ExtensionID, instanceIDs []string, generationID string) error {
	var failures []error
	for _, instID := range instanceIDs {
		if err := r.supervisor.Stop(ctx, instID, runtime_supervisor.StopReasonRollback); err != nil {
			failures = append(failures, fmt.Errorf("candidate_runner: stop instance %s: %w", instID, err))
		}
	}
	if err := r.generationMgr.Transition(ctx, string(extID), generationID, update.GenerationStateFailed); err != nil {
		failures = append(failures, fmt.Errorf("candidate_runner: mark generation failed: %w", err))
	}
	if err := r.generationMgr.RemoveGeneration(ctx, string(extID), generationID); err != nil {
		failures = append(failures, fmt.Errorf("candidate_runner: remove generation: %w", err))
	}
	return errors.Join(failures...)
}

func (r *ProductionCandidateRunner) buildInstanceSpec(extID domain.ExtensionID, modID domain.ModuleID, mod plugincontract.Module, genNum int) runtime_supervisor.InstanceSpec {
	runtimeType := domain.RuntimeType(mod.EffectiveType())
	spec := runtime_supervisor.InstanceSpec{
		DefinitionID:  runtime_supervisor.BuildRuntimeDefinitionID(string(extID), string(modID), runtimeType),
		ExtensionID:   extID,
		ModuleID:      modID,
		RuntimeType:   runtimeType,
		Generation:    int64(genNum),
		Strategy:      runtime_supervisor.StrategySingletonPerModule,
		EntryPoint:    mod.Runtime.Entry,
		WorkerCount:   mod.Runtime.WorkerCount,
		Env:           mod.Runtime.Environment,
		Permissions:   mod.Runtime.Permissions,
		Capabilities:  mod.Runtime.Capabilities,
		Restart:       runtime_supervisor.RestartOnCrash,
		MaxRestarts:   3,
		RestartWindow: 60 * time.Second,
		Limits: runtime_supervisor.ResourceLimits{
			MaxMemoryBytes:     mod.Runtime.MemoryBytes,
			MaxExecutionTime:   0,
			MaxConcurrentCalls: 10,
			MaxQueueDepth:      64,
		},
	}
	if spec.WorkerCount <= 0 {
		spec.WorkerCount = 1
	}
	return spec
}

func (r *ProductionCandidateRunner) CleanupDrainingGenerations(ctx context.Context) int {
	if r == nil {
		return 0
	}
	all := r.generationMgr.ListAll(ctx)
	cleaned := 0
	for _, gen := range all {
		if gen.State == update.GenerationStateDraining {
			if err := r.generationMgr.Transition(ctx, gen.ExtensionID, gen.GenerationID, update.GenerationStateStopped); err != nil {
				amitialog.Printf("[original-error] %v", err)
			}
			if err := r.generationMgr.RemoveGeneration(ctx, gen.ExtensionID, gen.GenerationID); err != nil {
				amitialog.Printf("[original-error] %v", err)
			}
			cleaned++
		}
	}
	return cleaned
}

func (r *ProductionCandidateRunner) RecoverOrphans(ctx context.Context) ([]string, error) {
	if r == nil || r.candidateMgr == nil {
		return nil, nil
	}
	return r.candidateMgr.RecoverOrphanCandidates(ctx)
}

func (r *ProductionCandidateRunner) createCleanupTasksForCandidate(ctx context.Context, candidateID string) error {
	if r == nil || r.cleanupRepo == nil {
		return nil
	}
	record, ok := r.candidateMgr.GetCandidate(candidateID)
	if !ok {
		return nil
	}

	extID := string(record.ExtensionID)
	oldGen := record.CandidateGeneration
	if activeGen := r.generationMgr.Active(ctx, extID); activeGen != nil {
		oldGen = int64(activeGen.Generation)
	}

	for _, instID := range record.InstanceIDs {
		snap, err := r.supervisor.GetInstance(ctx, instID)
		if err != nil {
			continue
		}

		var processID int
		defID := string(snap.Identity.RuntimeDefinitionID)
		modID := string(snap.Identity.ModuleID)
		rtType := string(snap.Identity.RuntimeType)

		r.CreateCleanupTask(ctx, candidateID, extID, modID, oldGen, defID, instID, rtType, processID)
	}

	return nil
}

func (r *ProductionCandidateRunner) CreateCleanupTask(ctx context.Context, candidateID string, extID string, moduleID string, oldGen int64, defID string, instanceID string, rtType string, processID int) error {
	if r == nil || r.cleanupRepo == nil {
		return nil
	}
	cleanupID := candidateID + ":" + instanceID
	task := &RuntimeCleanupTask{
		CleanupID:           cleanupID,
		ExtensionID:         extID,
		ModuleID:            moduleID,
		OldGeneration:       oldGen,
		RuntimeDefinitionID: defID,
		RuntimeInstanceID:   instanceID,
		RuntimeType:         rtType,
		ProcessID:           processID,
		CleanupState:        CleanupStatePending,
	}
	if err := r.cleanupRepo.SaveTask(ctx, task); err != nil {
		return fmt.Errorf("candidate_runner: save cleanup task %s: %w", cleanupID, err)
	}
	return nil
}

func (r *ProductionCandidateRunner) RecoverCleanupTasks(ctx context.Context) int {
	if r == nil || r.cleanupRepo == nil {
		return 0
	}

	tasks, err := r.cleanupRepo.ListPending(ctx)
	if err != nil {
		return 0
	}

	cleaned := 0
	for _, task := range tasks {
		if !task.NextRetryAt.IsZero() && time.Now().UTC().Before(task.NextRetryAt) {
			continue
		}

		if task.RuntimeInstanceID == "" {
			if err := r.cleanupRepo.DeleteTask(ctx, task.CleanupID); err != nil {
				amitialog.Printf("[original-error] %v", err)
			}
			cleaned++
			continue
		}

		stopErr := r.stopAndVerify(ctx, task.RuntimeInstanceID)
		if stopErr == nil {
			if err := r.cleanupRepo.UpdateState(ctx, task.CleanupID, CleanupStateCompleted, "", ""); err != nil {
				amitialog.Printf("[original-error] %v", err)
			}
			if err := r.cleanupRepo.DeleteTask(ctx, task.CleanupID); err != nil {
				amitialog.Printf("[original-error] %v", err)
			}
			cleaned++
		} else {
			newAttempt := task.AttemptCount + 1
			if newAttempt >= 5 {
				if err := r.cleanupRepo.UpdateState(ctx, task.CleanupID, CleanupStateRequiresManualRecovery, "MAX_RETRIES_EXCEEDED", stopErr.Error()); err != nil {
					amitialog.Printf("[original-error] %v", err)
				}
			} else {
				backoff := time.Duration(30*(newAttempt+1)) * time.Second
				if err := r.cleanupRepo.UpdateRetry(ctx, task.CleanupID, newAttempt, time.Now().UTC().Add(backoff), CleanupStateStopFailed); err != nil {
					amitialog.Printf("[original-error] %v", err)
				}
				if err := r.cleanupRepo.UpdateState(ctx, task.CleanupID, CleanupStateStopFailed, "STOP_FAILED", stopErr.Error()); err != nil {
					amitialog.Printf("[original-error] %v", err)
				}
			}
		}
	}

	return cleaned
}

var _ dev_mode.CandidateRunner = (*ProductionCandidateRunner)(nil)
