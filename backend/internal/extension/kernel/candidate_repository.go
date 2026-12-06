package kernel

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/domain"
)

type CandidateRepository struct {
	db *sql.DB
}

func NewCandidateRepository(db *sql.DB) *CandidateRepository {
	return &CandidateRepository{db: db}
}

func (r *CandidateRepository) Save(ctx context.Context, record *CandidateRecord) error {
	if r == nil || r.db == nil {
		return nil
	}
	contribsJSON, err := json.Marshal(record.Contribs)
	if err != nil {
		return fmt.Errorf("candidate-repo: marshal contribs: %w", err)
	}
	instanceIDsJSON, err := json.Marshal(record.InstanceIDs)
	if err != nil {
		return fmt.Errorf("candidate-repo: marshal instance IDs: %w", err)
	}
	scheduleIDsJSON, err := json.Marshal(record.ScheduleIDs)
	if err != nil {
		return fmt.Errorf("candidate-repo: marshal schedule IDs: %w", err)
	}
	promoteStartedAt := ""
	if !record.PromoteStartedAt.IsZero() {
		promoteStartedAt = record.PromoteStartedAt.Format(time.RFC3339Nano)
	}
	promoteCommittedAt := ""
	if !record.PromoteCommittedAt.IsZero() {
		promoteCommittedAt = record.PromoteCommittedAt.Format(time.RFC3339Nano)
	}
	rollbackStartedAt := ""
	if !record.RollbackStartedAt.IsZero() {
		rollbackStartedAt = record.RollbackStartedAt.Format(time.RFC3339Nano)
	}
	rollbackFinishedAt := ""
	if !record.RollbackFinishedAt.IsZero() {
		rollbackFinishedAt = record.RollbackFinishedAt.Format(time.RFC3339Nano)
	}
	_, err = r.db.ExecContext(ctx, `
		INSERT OR REPLACE INTO kernel_candidate_contributions
		(candidate_id, extension_id, instance_ids_json, generation_id, candidate_generation,
		 expected_stable_generation,
		 contribs_json, schedule_ids_json, artifact_path, definition_hash, status, created_at, updated_at,
		 promote_started_at, promote_committed_at, rollback_started_at, rollback_finished_at, module_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		record.CandidateID,
		string(record.ExtensionID),
		string(instanceIDsJSON),
		record.GenerationID,
		record.CandidateGeneration,
		record.ExpectedStableGeneration,
		string(contribsJSON),
		string(scheduleIDsJSON),
		record.ArtifactPath,
		record.DefinitionHash,
		string(record.Status),
		record.CreatedAt.Format(time.RFC3339Nano),
		record.UpdatedAt.Format(time.RFC3339Nano),
		promoteStartedAt,
		promoteCommittedAt,
		rollbackStartedAt,
		rollbackFinishedAt,
		record.ModuleID,
	)
	if err != nil {
		return fmt.Errorf("candidate-repo: save %s: %w", record.CandidateID, err)
	}
	return nil
}

func (r *CandidateRepository) UpdateStatus(ctx context.Context, candidateID string, status CandidateStatus) error {
	if r == nil || r.db == nil {
		return nil
	}
	_, err := r.db.ExecContext(ctx, `
		UPDATE kernel_candidate_contributions
		SET status = ?, updated_at = ?
		WHERE candidate_id = ?`,
		string(status),
		time.Now().UTC().Format(time.RFC3339Nano),
		candidateID,
	)
	if err != nil {
		return fmt.Errorf("candidate-repo: update status %s: %w", candidateID, err)
	}
	return nil
}

func (r *CandidateRepository) UpdatePromoteStarted(ctx context.Context, candidateID string, startedAt time.Time) error {
	if r == nil || r.db == nil {
		return nil
	}
	_, err := r.db.ExecContext(ctx, `
		UPDATE kernel_candidate_contributions
		SET promote_started_at = ?, updated_at = ?
		WHERE candidate_id = ?`,
		startedAt.Format(time.RFC3339Nano),
		time.Now().UTC().Format(time.RFC3339Nano),
		candidateID,
	)
	if err != nil {
		return fmt.Errorf("candidate-repo: update promote_started_at %s: %w", candidateID, err)
	}
	return nil
}

func (r *CandidateRepository) UpdatePromoteCommitted(ctx context.Context, candidateID string, committedAt time.Time) error {
	if r == nil || r.db == nil {
		return nil
	}
	_, err := r.db.ExecContext(ctx, `
		UPDATE kernel_candidate_contributions
		SET promote_committed_at = ?, updated_at = ?
		WHERE candidate_id = ?`,
		committedAt.Format(time.RFC3339Nano),
		time.Now().UTC().Format(time.RFC3339Nano),
		candidateID,
	)
	if err != nil {
		return fmt.Errorf("candidate-repo: update promote_committed_at %s: %w", candidateID, err)
	}
	return nil
}

func (r *CandidateRepository) Delete(ctx context.Context, candidateID string) error {
	if r == nil || r.db == nil {
		return nil
	}
	_, err := r.db.ExecContext(ctx, `DELETE FROM kernel_candidate_contributions WHERE candidate_id = ?`, candidateID)
	if err != nil {
		return fmt.Errorf("candidate-repo: delete %s: %w", candidateID, err)
	}
	return nil
}

func (r *CandidateRepository) ListAll(ctx context.Context) ([]*CandidateRecord, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT candidate_id, extension_id, instance_ids_json, generation_id, candidate_generation,
		       expected_stable_generation,
		       contribs_json, schedule_ids_json, artifact_path, definition_hash, status, created_at, updated_at,
		       promote_started_at, promote_committed_at, rollback_started_at, rollback_finished_at, module_id
		FROM kernel_candidate_contributions`)
	if err != nil {
		return nil, fmt.Errorf("candidate-repo: list all: %w", err)
	}
	defer rows.Close()

	var records []*CandidateRecord
	for rows.Next() {
		record, err := scanCandidateRecord(rows)
		if err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	return records, rows.Err()
}

func (r *CandidateRepository) Get(ctx context.Context, candidateID string) (*CandidateRecord, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	row := r.db.QueryRowContext(ctx, `
		SELECT candidate_id, extension_id, instance_ids_json, generation_id, candidate_generation,
		       expected_stable_generation,
		       contribs_json, schedule_ids_json, artifact_path, definition_hash, status, created_at, updated_at,
		       promote_started_at, promote_committed_at, rollback_started_at, rollback_finished_at, module_id
		FROM kernel_candidate_contributions
		WHERE candidate_id = ?`, candidateID)
	return scanCandidateRow(row)
}

func (r *CandidateRepository) ListByStatus(ctx context.Context, status CandidateStatus) ([]*CandidateRecord, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT candidate_id, extension_id, instance_ids_json, generation_id, candidate_generation,
		       expected_stable_generation,
		       contribs_json, schedule_ids_json, artifact_path, definition_hash, status, created_at, updated_at,
		       promote_started_at, promote_committed_at, rollback_started_at, rollback_finished_at, module_id
		FROM kernel_candidate_contributions
		WHERE status = ?`, string(status))
	if err != nil {
		return nil, fmt.Errorf("candidate-repo: list by status %s: %w", status, err)
	}
	defer rows.Close()

	var records []*CandidateRecord
	for rows.Next() {
		record, err := scanCandidateRecord(rows)
		if err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	return records, rows.Err()
}

func scanCandidateRecord(rows *sql.Rows) (*CandidateRecord, error) {
	var (
		record              CandidateRecord
		extID               string
		instanceIDsStr      string
		contribsStr         string
		scheduleIDsStr      string
		statusStr           string
		createdAtStr        string
		updatedAtStr        string
		promoteStartedStr   string
		promoteCommittedStr string
		rollbackStartedStr  string
		rollbackFinishedStr string
	)
	if err := rows.Scan(
		&record.CandidateID,
		&extID,
		&instanceIDsStr,
		&record.GenerationID,
		&record.CandidateGeneration,
		&record.ExpectedStableGeneration,
		&contribsStr,
		&scheduleIDsStr,
		&record.ArtifactPath,
		&record.DefinitionHash,
		&statusStr,
		&createdAtStr,
		&updatedAtStr,
		&promoteStartedStr,
		&promoteCommittedStr,
		&rollbackStartedStr,
		&rollbackFinishedStr,
		&record.ModuleID,
	); err != nil {
		return nil, fmt.Errorf("candidate-repo: scan row: %w", err)
	}
	record.ExtensionID = domain.ExtensionID(extID)
	record.Status = CandidateStatus(statusStr)
	if createdAtStr != "" {
		t, err := time.Parse(time.RFC3339Nano, createdAtStr)
		if err != nil {
			return nil, fmt.Errorf("candidate-repo: parse CreatedAt for %s: %w", record.CandidateID, err)
		}
		record.CreatedAt = t
	}
	if updatedAtStr != "" {
		t, err := time.Parse(time.RFC3339Nano, updatedAtStr)
		if err != nil {
			return nil, fmt.Errorf("candidate-repo: parse UpdatedAt for %s: %w", record.CandidateID, err)
		}
		record.UpdatedAt = t
	}
	if promoteStartedStr != "" {
		t, err := time.Parse(time.RFC3339Nano, promoteStartedStr)
		if err != nil {
			return nil, fmt.Errorf("candidate-repo: parse PromoteStartedAt for %s: %w", record.CandidateID, err)
		}
		record.PromoteStartedAt = t
	}
	if promoteCommittedStr != "" {
		t, err := time.Parse(time.RFC3339Nano, promoteCommittedStr)
		if err != nil {
			return nil, fmt.Errorf("candidate-repo: parse PromoteCommittedAt for %s: %w", record.CandidateID, err)
		}
		record.PromoteCommittedAt = t
	}
	if rollbackStartedStr != "" {
		t, err := time.Parse(time.RFC3339Nano, rollbackStartedStr)
		if err != nil {
			return nil, fmt.Errorf("candidate-repo: parse RollbackStartedAt for %s: %w", record.CandidateID, err)
		}
		record.RollbackStartedAt = t
	}
	if rollbackFinishedStr != "" {
		t, err := time.Parse(time.RFC3339Nano, rollbackFinishedStr)
		if err != nil {
			return nil, fmt.Errorf("candidate-repo: parse RollbackFinishedAt for %s: %w", record.CandidateID, err)
		}
		record.RollbackFinishedAt = t
	}
	if instanceIDsStr != "" {
		if err := json.Unmarshal([]byte(instanceIDsStr), &record.InstanceIDs); err != nil {
			return nil, fmt.Errorf("candidate-repo: decode InstanceIDs for %s: %w", record.CandidateID, err)
		}
	}
	if contribsStr != "" {
		if err := json.Unmarshal([]byte(contribsStr), &record.Contribs); err != nil {
			return nil, fmt.Errorf("candidate-repo: decode Contribs for %s: %w", record.CandidateID, err)
		}
	}
	if scheduleIDsStr != "" {
		if err := json.Unmarshal([]byte(scheduleIDsStr), &record.ScheduleIDs); err != nil {
			return nil, fmt.Errorf("candidate-repo: decode ScheduleIDs for %s: %w", record.CandidateID, err)
		}
	}
	return &record, nil
}

func scanCandidateRow(row *sql.Row) (*CandidateRecord, error) {
	var (
		record              CandidateRecord
		extID               string
		instanceIDsStr      string
		contribsStr         string
		scheduleIDsStr      string
		statusStr           string
		createdAtStr        string
		updatedAtStr        string
		promoteStartedStr   string
		promoteCommittedStr string
		rollbackStartedStr  string
		rollbackFinishedStr string
	)
	if err := row.Scan(
		&record.CandidateID,
		&extID,
		&instanceIDsStr,
		&record.GenerationID,
		&record.CandidateGeneration,
		&record.ExpectedStableGeneration,
		&contribsStr,
		&scheduleIDsStr,
		&record.ArtifactPath,
		&record.DefinitionHash,
		&statusStr,
		&createdAtStr,
		&updatedAtStr,
		&promoteStartedStr,
		&promoteCommittedStr,
		&rollbackStartedStr,
		&rollbackFinishedStr,
		&record.ModuleID,
	); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, fmt.Errorf("candidate-repo: scan row: %w", err)
	}
	record.ExtensionID = domain.ExtensionID(extID)
	record.Status = CandidateStatus(statusStr)
	if createdAtStr != "" {
		t, err := time.Parse(time.RFC3339Nano, createdAtStr)
		if err != nil {
			return nil, fmt.Errorf("candidate-repo: parse CreatedAt for %s: %w", record.CandidateID, err)
		}
		record.CreatedAt = t
	}
	if updatedAtStr != "" {
		t, err := time.Parse(time.RFC3339Nano, updatedAtStr)
		if err != nil {
			return nil, fmt.Errorf("candidate-repo: parse UpdatedAt for %s: %w", record.CandidateID, err)
		}
		record.UpdatedAt = t
	}
	if promoteStartedStr != "" {
		t, err := time.Parse(time.RFC3339Nano, promoteStartedStr)
		if err != nil {
			return nil, fmt.Errorf("candidate-repo: parse PromoteStartedAt for %s: %w", record.CandidateID, err)
		}
		record.PromoteStartedAt = t
	}
	if promoteCommittedStr != "" {
		t, err := time.Parse(time.RFC3339Nano, promoteCommittedStr)
		if err != nil {
			return nil, fmt.Errorf("candidate-repo: parse PromoteCommittedAt for %s: %w", record.CandidateID, err)
		}
		record.PromoteCommittedAt = t
	}
	if rollbackStartedStr != "" {
		t, err := time.Parse(time.RFC3339Nano, rollbackStartedStr)
		if err != nil {
			return nil, fmt.Errorf("candidate-repo: parse RollbackStartedAt for %s: %w", record.CandidateID, err)
		}
		record.RollbackStartedAt = t
	}
	if rollbackFinishedStr != "" {
		t, err := time.Parse(time.RFC3339Nano, rollbackFinishedStr)
		if err != nil {
			return nil, fmt.Errorf("candidate-repo: parse RollbackFinishedAt for %s: %w", record.CandidateID, err)
		}
		record.RollbackFinishedAt = t
	}
	if instanceIDsStr != "" {
		if err := json.Unmarshal([]byte(instanceIDsStr), &record.InstanceIDs); err != nil {
			return nil, fmt.Errorf("candidate-repo: decode InstanceIDs for %s: %w", record.CandidateID, err)
		}
	}
	if contribsStr != "" {
		if err := json.Unmarshal([]byte(contribsStr), &record.Contribs); err != nil {
			return nil, fmt.Errorf("candidate-repo: decode Contribs for %s: %w", record.CandidateID, err)
		}
	}
	if scheduleIDsStr != "" {
		if err := json.Unmarshal([]byte(scheduleIDsStr), &record.ScheduleIDs); err != nil {
			return nil, fmt.Errorf("candidate-repo: decode ScheduleIDs for %s: %w", record.CandidateID, err)
		}
	}
	return &record, nil
}
