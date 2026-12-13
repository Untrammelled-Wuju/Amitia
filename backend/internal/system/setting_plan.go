package system

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

var (
	ErrSettingPlanInvalid      = errors.New("system: setting plan invalid")
	ErrSettingRevisionConflict = errors.New("system: setting revision conflict")
	ErrSettingVerifyFailed     = errors.New("system: setting readback mismatch")
	ErrSettingNoConsumer       = errors.New("system: setting has no verified runtime consumer")
	ErrSettingNotWritable      = errors.New("system: setting is not writable")
)

type RevisionConflictError struct {
	Key      string
	Expected int64
	Actual   int64
}

func (e *RevisionConflictError) Error() string {
	return fmt.Sprintf("system: setting %q revision conflict: expected=%d actual=%d", e.Key, e.Expected, e.Actual)
}

func (e *RevisionConflictError) Unwrap() error {
	return ErrSettingRevisionConflict
}

type SettingCASStore interface {
	Get(key string) (string, int64, error)
	SetWithCAS(key, value string, baseRevision int64) (int64, error)
}

type SettingPlan struct {
	Key              string
	ExpectedRevision int64
	TargetValue      string
}

type SettingApplyResult struct {
	Key              string `json:"key"`
	PreviousValue    string `json:"previousValue"`
	PreviousRevision int64  `json:"previousRevision"`
	Value            string `json:"value"`
	Revision         int64  `json:"revision"`
	Changed          bool   `json:"changed"`
	WriteStatus      string `json:"writeStatus"`
	Class            string `json:"class,omitempty"`
}

func ApplySettingPlan(ctx context.Context, store SettingCASStore, plan SettingPlan) (SettingApplyResult, error) {
	return applySettingPlan(ctx, store, plan, false)
}

func applySettingPlan(ctx context.Context, store SettingCASStore, plan SettingPlan, allowEmptyValue bool) (SettingApplyResult, error) {
	result := SettingApplyResult{Key: plan.Key, WriteStatus: "not_applied"}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if store == nil {
		return result, fmt.Errorf("%w: store is nil", ErrSettingPlanInvalid)
	}
	if strings.TrimSpace(plan.Key) == "" {
		return result, fmt.Errorf("%w: key is empty", ErrSettingPlanInvalid)
	}
	if plan.ExpectedRevision < 0 {
		return result, fmt.Errorf("%w: expected revision=%d", ErrSettingPlanInvalid, plan.ExpectedRevision)
	}
	if !allowEmptyValue && strings.TrimSpace(plan.TargetValue) == "" {
		return result, fmt.Errorf("%w: target value is empty", ErrSettingPlanInvalid)
	}
	currentValue, currentRevision, err := store.Get(plan.Key)
	if err != nil {
		return result, fmt.Errorf("system: read setting %q: %w", plan.Key, err)
	}
	result.PreviousValue = currentValue
	result.PreviousRevision = currentRevision
	if plan.ExpectedRevision != currentRevision {
		return result, &RevisionConflictError{Key: plan.Key, Expected: plan.ExpectedRevision, Actual: currentRevision}
	}
	if currentValue == plan.TargetValue {
		result.Value = currentValue
		result.Revision = currentRevision
		result.Changed = false
		return result, nil
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	result.Value = plan.TargetValue
	result.WriteStatus = "unknown"
	newRevision, err := store.SetWithCAS(plan.Key, plan.TargetValue, currentRevision)
	if err != nil {
		return result, fmt.Errorf("system: write setting %q: %w", plan.Key, err)
	}
	result.Revision = newRevision
	result.Changed = true
	result.WriteStatus = "applied_unverified"
	readback, readbackRevision, err := store.Get(plan.Key)
	if err != nil {
		return result, fmt.Errorf("system: read back setting %q: %w", plan.Key, err)
	}
	if readback != plan.TargetValue {
		return result, fmt.Errorf("%w: key=%q got=%q want=%q", ErrSettingVerifyFailed, plan.Key, readback, plan.TargetValue)
	}
	if readbackRevision != newRevision {
		return result, fmt.Errorf("%w: key=%q revision got=%d want=%d", ErrSettingVerifyFailed, plan.Key, readbackRevision, newRevision)
	}
	result.Value = readback
	result.Revision = readbackRevision
	result.Changed = true
	result.WriteStatus = "verified"
	return result, nil
}
