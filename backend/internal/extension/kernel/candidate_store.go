package kernel

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/domain"
	"github.com/u-ai/backend/internal/extension/kernel/runtime_supervisor"
	"github.com/u-ai/backend/internal/extension/kernel/update"
)

type CandidateKey struct {
	ExtensionID         string
	ModuleID            string
	CandidateGeneration int64
	ContributionID      string
	DefinitionHash      string
}

func (k CandidateKey) String() string {
	return fmt.Sprintf("%s:%s:%d:%s:%s", k.ExtensionID, k.ModuleID, k.CandidateGeneration, k.ContributionID, k.DefinitionHash)
}

type CandidateStatus string

type CandidateRecoveryFailure struct {
	CandidateID string
	ExtensionID domain.ExtensionID
	Err         error
}

type CandidateRecoveryError struct {
	Failures []CandidateRecoveryFailure
}

func (e *CandidateRecoveryError) Error() string {
	return errors.Join(e.Unwrap()...).Error()
}

func (e *CandidateRecoveryError) Unwrap() []error {
	errs := make([]error, 0, len(e.Failures))
	for _, failure := range e.Failures {
		errs = append(errs, fmt.Errorf("candidate-manager: recover orphan candidate %s for extension %s: %w", failure.CandidateID, failure.ExtensionID, failure.Err))
	}
	return errs
}

const (
	CandidateStatusRegistered       CandidateStatus = "registered"
	CandidateStatusPromoting        CandidateStatus = "promoting"
	CandidateStatusPromoted         CandidateStatus = "promoted"
	CandidateStatusFailed           CandidateStatus = "failed"
	CandidateStatusRequiresRecovery CandidateStatus = "requires_recovery"
)

type CandidateRecord struct {
	CandidateID              string
	ExtensionID              domain.ExtensionID
	ModuleID                 string
	InstanceIDs              []string
	GenerationID             string
	CandidateGeneration      int64
	ExpectedStableGeneration int64
	Contribs                 []domain.ContributionDefinition
	ScheduleIDs              []string
	ArtifactPath             string
	DefinitionHash           string
	Status                   CandidateStatus
	CreatedAt                time.Time
	UpdatedAt                time.Time
	PromoteStartedAt         time.Time
	PromoteCommittedAt       time.Time
	RollbackStartedAt        time.Time
	RollbackFinishedAt       time.Time
}

type StableSnapshot struct {
	Contributions   []domain.ContributionDefinition
	GenerationID    string
	Generation      int64
	DefinitionHash  string
	EnablementState domain.EnablementState
	CapturedAt      time.Time
}

func (r *CandidateRecord) CandidateKeys() []CandidateKey {
	keys := make([]CandidateKey, 0, len(r.Contribs))
	for _, contrib := range r.Contribs {
		keys = append(keys, CandidateKey{
			ExtensionID:         string(contrib.ExtensionID),
			ModuleID:            string(contrib.ModuleID),
			CandidateGeneration: r.CandidateGeneration,
			ContributionID:      string(contrib.ID),
			DefinitionHash:      r.DefinitionHash,
		})
	}
	return keys
}

type CandidateContributionManager struct {
	installer     *TypedContributionInstaller
	generationMgr *update.GenerationManager
	supervisor    runtime_supervisor.Supervisor
	repo          *CandidateRepository
	namespace     *CandidateNamespace
	snapshotRepo  *StableSnapshotRepository

	mu              sync.RWMutex
	candidates      map[string]*CandidateRecord
	promotedRecords map[string]*CandidateRecord
	snapshots       map[string]*StableSnapshot
	recoveryErrors  map[domain.ExtensionID]error
	recoveryGlobal  error
}

func NewCandidateContributionManager(
	installer *TypedContributionInstaller,
	generationMgr *update.GenerationManager,
	supervisor runtime_supervisor.Supervisor,
	repo *CandidateRepository,
	namespace *CandidateNamespace,
) *CandidateContributionManager {
	if namespace == nil {
		namespace = NewCandidateNamespace()
	}
	return &CandidateContributionManager{
		installer:       installer,
		generationMgr:   generationMgr,
		supervisor:      supervisor,
		repo:            repo,
		namespace:       namespace,
		candidates:      make(map[string]*CandidateRecord),
		promotedRecords: make(map[string]*CandidateRecord),
		snapshots:       make(map[string]*StableSnapshot),
	}
}

func NewCandidateContributionManagerWithSnapshotRepo(
	installer *TypedContributionInstaller,
	generationMgr *update.GenerationManager,
	supervisor runtime_supervisor.Supervisor,
	repo *CandidateRepository,
	namespace *CandidateNamespace,
	snapshotRepo *StableSnapshotRepository,
) *CandidateContributionManager {
	mgr := NewCandidateContributionManager(installer, generationMgr, supervisor, repo, namespace)
	mgr.snapshotRepo = snapshotRepo
	return mgr
}

func (m *CandidateContributionManager) RegisterCandidate(ctx context.Context, record *CandidateRecord) error {
	if m == nil {
		return fmt.Errorf("candidate-manager: not initialized")
	}
	if record.CandidateID == "" {
		return fmt.Errorf("candidate-manager: candidateID is required")
	}
	now := time.Now().UTC()
	record.Status = CandidateStatusRegistered
	record.CreatedAt = now
	record.UpdatedAt = now

	if err := m.installer.RegisterCandidateContributions(
		ctx,
		record.CandidateID,
		record.ExtensionID,
		record.InstanceIDs,
		record.GenerationID,
		record.CandidateGeneration,
		record.Contribs,
		record.DefinitionHash,
		record.ArtifactPath,
	); err != nil {
		return fmt.Errorf("candidate-manager: register candidate contributions in namespace: %w", err)
	}

	if m.repo != nil {
		if err := m.repo.Save(ctx, record); err != nil {
			m.namespace.Remove(record.CandidateID)
			return fmt.Errorf("candidate-manager: persist candidate %s: %w", record.CandidateID, err)
		}
	}

	m.mu.Lock()
	m.candidates[record.CandidateID] = record
	m.mu.Unlock()

	log.Printf("[candidate-manager] registered candidate %s for extension %s (generation=%d, contribs=%d) in isolated namespace",
		record.CandidateID, record.ExtensionID, record.CandidateGeneration, len(record.Contribs))
	return nil
}

func (m *CandidateContributionManager) HealthCandidate(ctx context.Context, candidateID string) error {
	if m == nil {
		return fmt.Errorf("candidate-manager: not initialized")
	}

	if err := m.installer.ValidateCandidateContributions(ctx, candidateID); err != nil {
		return fmt.Errorf("candidate-manager: validate candidate contributions in namespace: %w", err)
	}

	m.mu.RLock()
	record, ok := m.candidates[candidateID]
	m.mu.RUnlock()
	if !ok {
		if promoted, pok := m.promotedRecords[candidateID]; pok {
			record = promoted
		} else {
			return fmt.Errorf("candidate-manager: candidate %s not found", candidateID)
		}
	}

	for _, instID := range record.InstanceIDs {
		snap, err := m.supervisor.GetInstance(ctx, instID)
		if err != nil {
			return fmt.Errorf("candidate-manager: get instance %s: %w", instID, err)
		}
		if snap.Health != runtime_supervisor.HealthHealthy && snap.Health != runtime_supervisor.HealthDegraded {
			return fmt.Errorf("candidate-manager: instance %s unhealthy (status=%s)", instID, snap.Health)
		}
		if snap.Actual != runtime_supervisor.ActualReady && snap.Actual != runtime_supervisor.ActualDegraded {
			return fmt.Errorf("candidate-manager: instance %s not ready (state=%s)", instID, snap.Actual)
		}
	}

	return nil
}

func (m *CandidateContributionManager) PromoteCandidate(ctx context.Context, candidateID string) error {
	if m == nil {
		return fmt.Errorf("candidate-manager: not initialized")
	}

	m.mu.Lock()
	record, ok := m.candidates[candidateID]
	if !ok {
		m.mu.Unlock()
		return fmt.Errorf("candidate-manager: candidate %s not found", candidateID)
	}
	if record.Status == CandidateStatusPromoted {
		m.mu.Unlock()
		return nil
	}
	if record.Status == CandidateStatusPromoting {
		m.mu.Unlock()
		return fmt.Errorf("candidate-manager: candidate %s is already being promoted", candidateID)
	}
	if record.Status != CandidateStatusRegistered {
		m.mu.Unlock()
		return fmt.Errorf("candidate-manager: candidate %s cannot be promoted in state %s", candidateID, record.Status)
	}

	if record.ExpectedStableGeneration > 0 {
		activeGen := m.generationMgr.Active(ctx, string(record.ExtensionID))
		if activeGen == nil || int64(activeGen.Generation) != record.ExpectedStableGeneration {
			m.mu.Unlock()
			return fmt.Errorf("candidate-manager: CAS check failed for candidate %s: expected stable generation %d, got %v",
				candidateID, record.ExpectedStableGeneration, activeGen)
		}
	}

	record.Status = CandidateStatusPromoting
	record.UpdatedAt = time.Now().UTC()
	record.PromoteStartedAt = record.UpdatedAt
	m.mu.Unlock()

	var beginErrs []error
	if m.repo != nil {
		if err := m.repo.UpdateStatus(ctx, candidateID, CandidateStatusPromoting); err != nil {
			beginErrs = append(beginErrs, fmt.Errorf("candidate-manager: persist promote status: %w", err))
		}
		if err := m.repo.UpdatePromoteStarted(ctx, candidateID, record.PromoteStartedAt); err != nil {
			beginErrs = append(beginErrs, fmt.Errorf("candidate-manager: persist promote started: %w", err))
		}
	}
	if err := errors.Join(beginErrs...); err != nil {
		return err
	}

	stableSnap, err := m.captureStableSnapshot(ctx, record.ExtensionID)
	if err != nil {
		return fmt.Errorf("candidate-manager: capture stable snapshot before promote: %w", err)
	}
	m.mu.Lock()
	m.snapshots[candidateID] = stableSnap
	m.mu.Unlock()

	if m.snapshotRepo != nil && stableSnap != nil {
		if err := m.snapshotRepo.SaveSnapshot(ctx, candidateID, record.ExtensionID, stableSnap); err != nil {
			return fmt.Errorf("candidate-manager: persist stable snapshot before promote: %w", err)
		}
	}

	newScheduleIDs, err := m.installer.PromoteCandidateContributions(ctx, candidateID)
	if err != nil {
		return m.abortPromotionAfterInstallFailure(ctx, candidateID, record, stableSnap,
			fmt.Errorf("candidate-manager: promote candidate contributions: %w", err))
	}

	record.ScheduleIDs = append(record.ScheduleIDs, newScheduleIDs...)

	if m.repo != nil && len(record.ScheduleIDs) > 0 {
		if err := m.repo.Save(ctx, record); err != nil {
			return m.abortPromotionBeforeActivation(ctx, candidateID, record, stableSnap,
				fmt.Errorf("candidate-manager: persist promoted schedules: %w", err))
		}
	}

	if err := m.generationMgr.CASActive(ctx, string(record.ExtensionID), record.GenerationID, int(record.ExpectedStableGeneration)); err != nil {
		return m.abortPromotionBeforeActivation(ctx, candidateID, record, stableSnap,
			fmt.Errorf("candidate-manager: promote generation: %w", err))
	}

	var commitErrs []error
	if err := m.installer.RemoveCandidateNamespaceAfterCommit(ctx, candidateID); err != nil {
		commitErrs = append(commitErrs, fmt.Errorf("candidate-manager: remove candidate namespace after commit: %w", err))
	}

	m.mu.Lock()
	record.Status = CandidateStatusPromoted
	record.UpdatedAt = time.Now().UTC()
	record.PromoteCommittedAt = record.UpdatedAt
	m.promotedRecords[candidateID] = record
	delete(m.candidates, candidateID)
	delete(m.snapshots, candidateID)
	m.mu.Unlock()

	if m.repo != nil {
		if err := m.repo.UpdatePromoteCommitted(ctx, candidateID, record.PromoteCommittedAt); err != nil {
			commitErrs = append(commitErrs, fmt.Errorf("candidate-manager: persist promote committed: %w", err))
		}
		if err := m.repo.Delete(ctx, candidateID); err != nil {
			commitErrs = append(commitErrs, fmt.Errorf("candidate-manager: delete promoted candidate record: %w", err))
		}
	}

	if err := m.deleteCandidateSnapshots(ctx, candidateID); err != nil {
		commitErrs = append(commitErrs, err)
	}

	log.Printf("[candidate-manager] promoted candidate %s for extension %s (generation=%d) - atomic namespace switch complete",
		candidateID, record.ExtensionID, record.CandidateGeneration)
	return errors.Join(commitErrs...)
}

// abortPromotionBeforeActivation rolls a promotion back before its candidate
// generation becomes active: candidate contributions are discarded, stable
// contributions are restored, the record is marked failed, and in-memory and
// persisted snapshots are removed. The original cause stays first in the
// returned error chain; every compensation failure is joined after it with
// its own %w wrapping so callers can inspect each link.
func (m *CandidateContributionManager) abortPromotionBeforeActivation(ctx context.Context, candidateID string, record *CandidateRecord, stableSnap *StableSnapshot, cause error) error {
	var errs []error
	if err := m.installer.DiscardCandidateContributions(ctx, record.ExtensionID, record.CandidateGeneration, record.Contribs, record.ScheduleIDs); err != nil {
		errs = append(errs, fmt.Errorf("candidate-manager: discard candidate contributions: %w", err))
	}
	errs = append(errs, m.restoreStableForPromotionFailure(ctx, candidateID, record, stableSnap)...)
	if err := m.markFailed(ctx, candidateID, record); err != nil {
		errs = append(errs, err)
	}
	m.mu.Lock()
	delete(m.snapshots, candidateID)
	m.mu.Unlock()
	if err := m.deleteCandidateSnapshots(ctx, candidateID); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(append([]error{cause}, errs...)...)
}

// abortPromotionAfterInstallFailure handles a failure reported by the
// contribution installer itself. The installer may have partially installed
// candidate contributions, so stable contributions are restored directly
// without an extra discard pass; the original installer error stays first in
// the returned chain.
func (m *CandidateContributionManager) abortPromotionAfterInstallFailure(ctx context.Context, candidateID string, record *CandidateRecord, stableSnap *StableSnapshot, cause error) error {
	var errs []error
	errs = append(errs, m.restoreStableForPromotionFailure(ctx, candidateID, record, stableSnap)...)
	if err := m.markFailed(ctx, candidateID, record); err != nil {
		errs = append(errs, err)
	}
	m.mu.Lock()
	delete(m.snapshots, candidateID)
	m.mu.Unlock()
	if err := m.deleteCandidateSnapshots(ctx, candidateID); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(append([]error{cause}, errs...)...)
}

// restoreStableForPromotionFailure restores the captured stable snapshot after
// a promotion failure. A failed restore marks the extension requires_recovery
// and both the restore error and the recovery-marking error are returned so
// neither is swallowed.
func (m *CandidateContributionManager) restoreStableForPromotionFailure(ctx context.Context, candidateID string, record *CandidateRecord, stableSnap *StableSnapshot) []error {
	restoreErr := m.restoreStableFromSnapshot(ctx, candidateID, record.ExtensionID, stableSnap)
	if restoreErr == nil {
		return nil
	}
	var errs []error
	if markErr := m.markRequiresRecovery(ctx, record.ExtensionID); markErr != nil {
		errs = append(errs, fmt.Errorf("candidate-manager: mark %s requires_recovery: %w", record.ExtensionID, markErr))
	}
	errs = append(errs, fmt.Errorf("candidate-manager: restore stable after promote failure: %w", restoreErr))
	return errs
}

func (m *CandidateContributionManager) deleteCandidateSnapshots(ctx context.Context, candidateID string) error {
	if m.snapshotRepo == nil {
		return nil
	}
	if err := m.snapshotRepo.DeleteSnapshotsByCandidate(ctx, candidateID); err != nil {
		return fmt.Errorf("candidate-manager: delete candidate snapshots: %w", err)
	}
	return nil
}

func (m *CandidateContributionManager) DiscardCandidate(ctx context.Context, candidateID string) error {
	if m == nil {
		return fmt.Errorf("candidate-manager: not initialized")
	}

	m.mu.Lock()
	stored, ok := m.candidates[candidateID]
	if !ok {
		m.mu.Unlock()
		if err := m.installer.DiscardCandidateNamespace(ctx, candidateID); err != nil {
			return fmt.Errorf("candidate-manager: discard namespace: %w", err)
		}
		return nil
	}

	if stored.Status == CandidateStatusPromoted {
		m.mu.Unlock()
		return nil
	}
	if stored.Status == CandidateStatusRequiresRecovery || stored.Status == CandidateStatusPromoting {
		m.mu.Unlock()
		return fmt.Errorf("candidate-manager: candidate %s requires recovery before cleanup can continue", candidateID)
	}
	snapshot := *stored
	snapshot.InstanceIDs = append([]string(nil), stored.InstanceIDs...)
	snapshot.Contribs = append([]domain.ContributionDefinition(nil), stored.Contribs...)
	stored.Status = CandidateStatusRequiresRecovery
	stored.UpdatedAt = time.Now().UTC()
	recoverySnapshot := *stored
	m.mu.Unlock()
	record := &snapshot
	fail := func(err error) error {
		if m.repo != nil {
			if saveErr := m.repo.Save(ctx, &recoverySnapshot); saveErr != nil {
				return errors.Join(err, fmt.Errorf("candidate-manager: persist recovery status: %w", saveErr))
			}
		}
		return err
	}
	if m.repo != nil {
		if err := m.repo.Save(ctx, &recoverySnapshot); err != nil {
			return fmt.Errorf("candidate-manager: persist cleanup intent: %w", err)
		}
	}
	gen, err := m.generationMgr.Get(ctx, string(record.ExtensionID), record.GenerationID)
	if err != nil {
		return fail(fmt.Errorf("candidate-manager: get candidate generation: %w", err))
	}

	if record.Status == CandidateStatusFailed {
		if gen.State != update.GenerationStateStopped && gen.State != update.GenerationStateFailed {
			if err := m.installer.DiscardCandidateContributions(ctx, record.ExtensionID, record.CandidateGeneration, record.Contribs, record.ScheduleIDs); err != nil {
				return fail(fmt.Errorf("candidate-manager: discard candidate contributions: %w", err))
			}
		}
	}

	var stopErrors []error
	for _, instID := range record.InstanceIDs {
		if err := m.supervisor.Stop(ctx, instID, runtime_supervisor.StopReasonRollback); err != nil {
			stopErrors = append(stopErrors, fmt.Errorf("candidate-manager: stop candidate instance %s: %w", instID, err))
		}
	}
	if err := errors.Join(stopErrors...); err != nil {
		return fail(err)
	}

	if err := m.installer.DiscardCandidateNamespace(ctx, candidateID); err != nil {
		return fail(fmt.Errorf("candidate-manager: discard candidate namespace: %w", err))
	}
	if gen.State != update.GenerationStateFailed && gen.State != update.GenerationStateStopped {
		if err := m.generationMgr.Transition(ctx, string(record.ExtensionID), record.GenerationID, update.GenerationStateFailed); err != nil {
			return fail(fmt.Errorf("candidate-manager: fail candidate generation: %w", err))
		}
	}
	if err := m.generationMgr.RemoveGeneration(ctx, string(record.ExtensionID), record.GenerationID); err != nil {
		return fail(fmt.Errorf("candidate-manager: remove candidate generation: %w", err))
	}

	if m.repo != nil {
		if err := m.repo.Delete(ctx, candidateID); err != nil {
			return fail(fmt.Errorf("candidate-manager: delete candidate record: %w", err))
		}
	}
	m.mu.Lock()
	delete(m.candidates, candidateID)
	m.mu.Unlock()

	log.Printf("[candidate-manager] discarded candidate %s for extension %s (status=%s) - namespace and production cleaned",
		candidateID, record.ExtensionID, record.Status)
	return nil
}

func (m *CandidateContributionManager) RecoverOrphanCandidates(ctx context.Context) ([]string, error) {
	if m == nil || m.repo == nil {
		return nil, nil
	}
	records, err := m.repo.ListAll(ctx)
	if err != nil {
		err = fmt.Errorf("candidate-manager: list orphan candidates: %w", err)
		m.setRecoveryErrors(nil, err)
		return nil, err
	}
	var cleaned []string
	failures := &CandidateRecoveryError{}
	blocked := make(map[domain.ExtensionID]bool)
	for _, record := range records {
		if record.ExtensionID == "" {
			err := fmt.Errorf("candidate-manager: orphan candidate %s has no extension identity", record.CandidateID)
			m.setRecoveryErrors(nil, err)
			return nil, err
		}
		switch record.Status {
		case CandidateStatusRegistered, CandidateStatusPromoted:
		default:
			blocked[record.ExtensionID] = true
			failures.Failures = append(failures.Failures, CandidateRecoveryFailure{CandidateID: record.CandidateID, ExtensionID: record.ExtensionID, Err: fmt.Errorf("candidate %s requires recovery; outcome of state %s cannot be established", record.CandidateID, record.Status)})
		}
	}
	for _, record := range records {
		if blocked[record.ExtensionID] {
			continue
		}
		if err := m.recoverOrphanCandidate(ctx, record); err != nil {
			blocked[record.ExtensionID] = true
			failures.Failures = append(failures.Failures, CandidateRecoveryFailure{CandidateID: record.CandidateID, ExtensionID: record.ExtensionID, Err: err})
			if ctx.Err() != nil {
				err := errors.Join(failures, ctx.Err())
				m.setRecoveryErrors(nil, err)
				return cleaned, err
			}
			continue
		}
		cleaned = append(cleaned, record.CandidateID)
	}
	if len(failures.Failures) > 0 {
		m.setRecoveryErrors(failures, nil)
		return cleaned, failures
	}
	m.setRecoveryErrors(nil, nil)
	return cleaned, nil
}

func (m *CandidateContributionManager) setRecoveryErrors(failures *CandidateRecoveryError, global error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.recoveryGlobal = global
	m.recoveryErrors = make(map[domain.ExtensionID]error)
	if failures != nil {
		for _, failure := range failures.Failures {
			m.recoveryErrors[failure.ExtensionID] = errors.Join(m.recoveryErrors[failure.ExtensionID], fmt.Errorf("candidate %s: %w", failure.CandidateID, failure.Err))
		}
	}
}

func (m *CandidateContributionManager) RecoveryError(extensionID domain.ExtensionID) error {
	if m == nil {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return errors.Join(m.recoveryGlobal, m.recoveryErrors[extensionID])
}

func (m *CandidateContributionManager) recoverOrphanCandidate(ctx context.Context, record *CandidateRecord) error {
	switch record.Status {
	case CandidateStatusRequiresRecovery, CandidateStatusPromoting, CandidateStatusFailed:
		return fmt.Errorf("candidate %s requires recovery; outcome of state %s cannot be established", record.CandidateID, record.Status)
	case CandidateStatusRegistered:
		if m.generationMgr == nil {
			return fmt.Errorf("candidate generation manager is unavailable")
		}
		gen, err := m.generationMgr.Get(ctx, string(record.ExtensionID), record.GenerationID)
		if err != nil {
			return fmt.Errorf("get candidate generation: %w", err)
		}
		if gen.State == update.GenerationStateActive || gen.State == update.GenerationStateDraining {
			return fmt.Errorf("candidate generation %s has unsafe state %s", gen.GenerationID, gen.State)
		}
		recoveryRecord := *record
		recoveryRecord.Status = CandidateStatusRequiresRecovery
		recoveryRecord.UpdatedAt = time.Now().UTC()
		if err := m.repo.Save(ctx, &recoveryRecord); err != nil {
			return fmt.Errorf("persist cleanup intent: %w", err)
		}
		m.mu.Lock()
		m.candidates[record.CandidateID] = &recoveryRecord
		m.mu.Unlock()
		for _, instID := range record.InstanceIDs {
			if m.supervisor == nil {
				return fmt.Errorf("candidate instance %s cannot be stopped: supervisor unavailable", instID)
			}
			if err := m.supervisor.Stop(ctx, instID, runtime_supervisor.StopReasonRollback); err != nil {
				return fmt.Errorf("stop candidate instance %s: %w", instID, err)
			}
		}
		if err := m.installer.DiscardCandidateNamespace(ctx, record.CandidateID); err != nil {
			return fmt.Errorf("discard candidate namespace: %w", err)
		}
		if gen.State != update.GenerationStateFailed && gen.State != update.GenerationStateStopped {
			if err := m.generationMgr.Transition(ctx, string(record.ExtensionID), record.GenerationID, update.GenerationStateFailed); err != nil {
				return fmt.Errorf("fail candidate generation: %w", err)
			}
		}
		if err := m.generationMgr.RemoveGeneration(ctx, string(record.ExtensionID), record.GenerationID); err != nil {
			return fmt.Errorf("remove candidate generation: %w", err)
		}
	case CandidateStatusPromoted:
		if err := m.installer.DiscardCandidateNamespace(ctx, record.CandidateID); err != nil {
			return fmt.Errorf("discard candidate namespace: %w", err)
		}
	default:
		return fmt.Errorf("candidate %s has unknown state %q", record.CandidateID, record.Status)
	}
	if m.snapshotRepo != nil {
		if err := m.snapshotRepo.DeleteSnapshotsByCandidate(ctx, record.CandidateID); err != nil {
			return fmt.Errorf("delete candidate snapshots: %w", err)
		}
	}
	if err := m.repo.Delete(ctx, record.CandidateID); err != nil {
		return fmt.Errorf("delete candidate record: %w", err)
	}
	m.mu.Lock()
	delete(m.candidates, record.CandidateID)
	m.mu.Unlock()
	return nil
}

func (m *CandidateContributionManager) GetCandidate(candidateID string) (*CandidateRecord, bool) {
	if m == nil {
		return nil, false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if record, ok := m.candidates[candidateID]; ok {
		return record, true
	}
	if record, ok := m.promotedRecords[candidateID]; ok {
		return record, true
	}
	return nil, false
}

func (m *CandidateContributionManager) RemovePromotedRecord(candidateID string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	delete(m.promotedRecords, candidateID)
	m.mu.Unlock()
}

func (m *CandidateContributionManager) LoadFromStore(ctx context.Context) error {
	if m == nil || m.repo == nil {
		return nil
	}
	records, err := m.repo.ListAll(ctx)
	if err != nil {
		return fmt.Errorf("candidate-manager: load from store: %w", err)
	}
	m.mu.Lock()
	for _, record := range records {
		if record.Status == CandidateStatusRegistered {
			if err := m.installer.RegisterCandidateContributions(
				ctx,
				record.CandidateID,
				record.ExtensionID,
				record.InstanceIDs,
				record.GenerationID,
				record.CandidateGeneration,
				record.Contribs,
				record.DefinitionHash,
				record.ArtifactPath,
			); err != nil {
				m.mu.Unlock()
				return fmt.Errorf("candidate-manager: register persisted candidate %s: %w", record.CandidateID, err)
			}
		}
		m.candidates[record.CandidateID] = record
	}
	m.mu.Unlock()
	return nil
}

func (m *CandidateContributionManager) markFailed(ctx context.Context, candidateID string, record *CandidateRecord) error {
	now := time.Now().UTC()
	m.mu.Lock()
	record.Status = CandidateStatusFailed
	record.UpdatedAt = now
	record.RollbackStartedAt = now
	record.RollbackFinishedAt = now
	m.mu.Unlock()

	if m.repo != nil {
		if err := m.repo.UpdateStatus(ctx, candidateID, CandidateStatusFailed); err != nil {
			return fmt.Errorf("candidate-manager: persist candidate %s failed status: %w", candidateID, err)
		}
	}
	log.Printf("[candidate-manager] candidate %s marked as failed", candidateID)
	return nil
}

func (m *CandidateContributionManager) captureStableSnapshot(ctx context.Context, extID domain.ExtensionID) (*StableSnapshot, error) {
	if m == nil || m.installer == nil || m.installer.container == nil {
		return nil, nil
	}
	container := m.installer.container
	snap := &StableSnapshot{
		CapturedAt: time.Now().UTC(),
	}
	if activeGen := m.generationMgr.Active(ctx, string(extID)); activeGen != nil {
		snap.GenerationID = activeGen.GenerationID
		snap.Generation = int64(activeGen.Generation)
		snap.DefinitionHash = activeGen.DefinitionHash
	}
	if container.InstallationRepository != nil {
		inst, err := container.InstallationRepository.GetInstallation(ctx, extID)
		if err != nil {
			return nil, fmt.Errorf("candidate-manager: load installation for stable snapshot: %w", err)
		}
		snap.EnablementState = inst.EnablementState
		if snap.Generation == 0 {
			snap.Generation = inst.Generation
		}
	}
	if container.ContributionRepository != nil {
		contribs, err := container.ContributionRepository.ListContributions(ctx, extID)
		if err != nil {
			return nil, fmt.Errorf("candidate-manager: list contributions for stable snapshot: %w", err)
		}
		snap.Contributions = contribs
	}
	return snap, nil
}

func (m *CandidateContributionManager) restoreStableFromSnapshot(ctx context.Context, candidateID string, extID domain.ExtensionID, snap *StableSnapshot) error {
	if m == nil {
		return nil
	}
	if snap == nil && m.snapshotRepo != nil && candidateID != "" {
		persistedSnap, err := m.snapshotRepo.ListSnapshotsByCandidate(ctx, candidateID)
		if err != nil {
			return fmt.Errorf("candidate-manager: load persisted snapshot for %s: %w", candidateID, err)
		}
		if persistedSnap != nil {
			snap = persistedSnap
		}
	}
	if snap == nil {
		return nil
	}
	// 权威贡献库必须一起回到稳定快照：RSI 晋升在激活时会把候选定义写入
	// ContributionRepository，若回滚只恢复注册表，失败晋升的候选工具定义会
	// 残留下来，并在下次重启被 RecoverPromotedContributions 重新带回普通聊天。
	if m.installer != nil && m.installer.container != nil {
		if repo := m.installer.container.ContributionRepository; repo != nil {
			if err := repo.DeleteContributions(ctx, extID); err != nil {
				return fmt.Errorf("candidate-manager: clear promoted contributions for %s: %w", extID, err)
			}
			for _, contrib := range snap.Contributions {
				if err := repo.PutContribution(ctx, contrib); err != nil {
					return fmt.Errorf("candidate-manager: restore stable contribution %s: %w", contrib.ID, err)
				}
			}
		}
	}
	if len(snap.Contributions) == 0 {
		log.Printf("[candidate-manager] restored empty stable contributions for %s (generation=%d)", extID, snap.Generation)
		return nil
	}
	if err := m.installer.InstallContributions(ctx, snap.Contributions, snap.Generation); err != nil {
		return fmt.Errorf("candidate-manager: restore stable contributions: %w", err)
	}
	if snap.EnablementState == domain.EnablementEnabled {
		if err := m.installer.ActivateContributions(ctx, extID); err != nil {
			return fmt.Errorf("candidate-manager: activate restored stable contributions: %w", err)
		}
	}
	log.Printf("[candidate-manager] restored stable contributions for %s (generation=%d, contribs=%d)",
		extID, snap.Generation, len(snap.Contributions))
	return nil
}

func (m *CandidateContributionManager) markRequiresRecovery(ctx context.Context, extID domain.ExtensionID) error {
	if m == nil || m.installer == nil || m.installer.container == nil {
		return fmt.Errorf("candidate-manager: cannot mark %s requires_recovery: container unavailable", extID)
	}
	container := m.installer.container
	if container.InstallationRepository == nil {
		return fmt.Errorf("candidate-manager: cannot mark %s requires_recovery: installation repository unavailable", extID)
	}
	inst, err := container.InstallationRepository.GetInstallation(ctx, extID)
	if err != nil {
		return fmt.Errorf("candidate-manager: load installation to mark %s requires_recovery: %w", extID, err)
	}
	inst.EnablementState = domain.EnablementRequiresRecovery
	inst.UpdatedAt = time.Now().UTC()
	if err := container.InstallationRepository.PutInstallation(ctx, inst); err != nil {
		return fmt.Errorf("candidate-manager: persist %s requires_recovery: %w", extID, err)
	}
	log.Printf("[candidate-manager] extension %s marked as requires_recovery", extID)
	return nil
}
