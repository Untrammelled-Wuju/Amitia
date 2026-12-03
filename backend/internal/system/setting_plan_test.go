package system

import (
	"context"
	"errors"
	"testing"
)

type fakeSettingStore struct {
	values      map[string]string
	revisions   map[string]int64
	gets        int
	sets        int
	getErr      error
	setErr      error
	readback    *string
	readbackRev *int64
}

func newFakeSettingStore() *fakeSettingStore {
	return &fakeSettingStore{values: map[string]string{}, revisions: map[string]int64{}}
}

func (f *fakeSettingStore) Get(key string) (string, int64, error) {
	f.gets++
	if f.getErr != nil {
		return "", 0, f.getErr
	}
	value := f.values[key]
	revision := f.revisions[key]
	if f.readback != nil {
		value = *f.readback
	}
	if f.readbackRev != nil && f.sets > 0 {
		revision = *f.readbackRev
	}
	return value, revision, nil
}

func (f *fakeSettingStore) SetWithCAS(key, value string, baseRevision int64) (int64, error) {
	f.sets++
	if f.setErr != nil {
		return 0, f.setErr
	}
	if f.revisions[key] != baseRevision {
		return 0, errors.New("fake: revision mismatch")
	}
	f.values[key] = value
	f.revisions[key] = baseRevision + 1
	return f.revisions[key], nil
}

func TestSettingPlanWritesAndVerifies(t *testing.T) {
	store := newFakeSettingStore()
	store.values["night_mode"] = "true"
	store.revisions["night_mode"] = 4
	result, err := ApplySettingPlan(context.Background(), store, SettingPlan{Key: "night_mode", ExpectedRevision: 4, TargetValue: "false"})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if !result.Changed || result.Value != "false" || result.Revision != 5 || store.values["night_mode"] != "false" {
		t.Fatalf("result=%+v stored=%q", result, store.values["night_mode"])
	}
	t.Logf("m09-s03 write readback=false revision=5")
}

func TestSettingPlanRejectsStaleRevision(t *testing.T) {
	store := newFakeSettingStore()
	store.values["night_mode"] = "true"
	store.revisions["night_mode"] = 3
	_, err := ApplySettingPlan(context.Background(), store, SettingPlan{Key: "night_mode", ExpectedRevision: 1, TargetValue: "false"})
	if !errors.Is(err, ErrSettingRevisionConflict) {
		t.Fatalf("err=%v", err)
	}
	var conflict *RevisionConflictError
	if !errors.As(err, &conflict) || conflict.Expected != 1 || conflict.Actual != 3 || conflict.Key != "night_mode" {
		t.Fatalf("conflict=%+v", conflict)
	}
	if store.sets != 0 {
		t.Fatalf("stale request wrote: sets=%d", store.sets)
	}
	t.Logf("m09-s03 stale expected=1 actual=3 sets=0")
}

func TestSettingPlanNoOpWhenAlreadyAtTarget(t *testing.T) {
	store := newFakeSettingStore()
	store.values["night_mode"] = "false"
	store.revisions["night_mode"] = 2
	result, err := ApplySettingPlan(context.Background(), store, SettingPlan{Key: "night_mode", ExpectedRevision: 2, TargetValue: "false"})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if result.Changed || store.sets != 0 || result.Revision != 2 {
		t.Fatalf("result=%+v sets=%d", result, store.sets)
	}
	t.Logf("m09-s03 noop changed=false sets=0")
}

func TestSettingPlanDetectsReadbackMismatch(t *testing.T) {
	store := newFakeSettingStore()
	store.revisions["night_mode"] = 1
	mismatch := "true"
	store.readback = &mismatch
	_, err := ApplySettingPlan(context.Background(), store, SettingPlan{Key: "night_mode", ExpectedRevision: 1, TargetValue: "false"})
	if !errors.Is(err, ErrSettingVerifyFailed) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m09-s03 readback_mismatch rejected=true")
}

func TestSettingPlanDetectsRevisionMismatch(t *testing.T) {
	store := newFakeSettingStore()
	store.revisions["night_mode"] = 1
	readbackRev := int64(9)
	store.readbackRev = &readbackRev
	_, err := ApplySettingPlan(context.Background(), store, SettingPlan{Key: "night_mode", ExpectedRevision: 1, TargetValue: "false"})
	if !errors.Is(err, ErrSettingVerifyFailed) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m09-s03 revision_mismatch rejected=true")
}

func TestSettingPlanRejectsInvalidInput(t *testing.T) {
	store := newFakeSettingStore()
	cases := []SettingPlan{
		{Key: "", ExpectedRevision: 0, TargetValue: "false"},
		{Key: "night_mode", ExpectedRevision: -1, TargetValue: "false"},
		{Key: "night_mode", ExpectedRevision: 0, TargetValue: "  "},
	}
	for _, plan := range cases {
		if _, err := ApplySettingPlan(context.Background(), store, plan); !errors.Is(err, ErrSettingPlanInvalid) {
			t.Fatalf("plan=%+v err=%v", plan, err)
		}
	}
	if _, err := ApplySettingPlan(context.Background(), nil, SettingPlan{Key: "k", TargetValue: "v"}); !errors.Is(err, ErrSettingPlanInvalid) {
		t.Fatalf("nil store err=%v", err)
	}
	t.Logf("m09-s03 invalid rejected=4")
}

func TestSettingPlanCanceledDoesNothing(t *testing.T) {
	store := newFakeSettingStore()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ApplySettingPlan(ctx, store, SettingPlan{Key: "night_mode", TargetValue: "false"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v", err)
	}
	if store.gets != 0 || store.sets != 0 {
		t.Fatalf("canceled plan touched store: gets=%d sets=%d", store.gets, store.sets)
	}
	t.Logf("m09-s03 canceled gets=0 sets=0")
}

func TestSettingPlanPreservesReadError(t *testing.T) {
	boom := errors.New("db down")
	store := newFakeSettingStore()
	store.getErr = boom
	if _, err := ApplySettingPlan(context.Background(), store, SettingPlan{Key: "night_mode", ExpectedRevision: 0, TargetValue: "false"}); !errors.Is(err, boom) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m09-s03 read_error preserved=true")
}

func TestSettingPlanPreservesWriteError(t *testing.T) {
	boom := errors.New("write failed")
	store := newFakeSettingStore()
	store.revisions["night_mode"] = 1
	store.setErr = boom
	if _, err := ApplySettingPlan(context.Background(), store, SettingPlan{Key: "night_mode", ExpectedRevision: 1, TargetValue: "false"}); !errors.Is(err, boom) {
		t.Fatalf("err=%v", err)
	}
	if store.gets != 1 {
		t.Fatalf("unexpected readback after write error: gets=%d", store.gets)
	}
	t.Logf("m09-s03 write_error preserved=true")
}

func TestSettingPlanCreatesMissingKey(t *testing.T) {
	store := newFakeSettingStore()
	result, err := ApplySettingPlan(context.Background(), store, SettingPlan{Key: "new_flag", ExpectedRevision: 0, TargetValue: "true"})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if !result.Changed || store.values["new_flag"] != "true" || result.Revision != 1 {
		t.Fatalf("result=%+v", result)
	}
	second, err := ApplySettingPlan(context.Background(), store, SettingPlan{Key: "new_flag", ExpectedRevision: 1, TargetValue: "true"})
	if err != nil || second.Changed || store.sets != 1 {
		t.Fatalf("second=%+v err=%v sets=%d", second, err, store.sets)
	}
	t.Logf("m09-s03 create revision=1 duplicate_noop=true")
}

func TestSettingPlanConflictCarriesNumbers(t *testing.T) {
	store := newFakeSettingStore()
	store.revisions["flag"] = 7
	_, err := ApplySettingPlan(context.Background(), store, SettingPlan{Key: "flag", ExpectedRevision: 2, TargetValue: "false"})
	var conflict *RevisionConflictError
	if !errors.As(err, &conflict) || conflict.Actual != 7 || conflict.Expected != 2 {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m09-s03 conflict_numbers expected=2 actual=7")
}

func TestSettingPlanVerifyValueIsTarget(t *testing.T) {
	store := newFakeSettingStore()
	store.values["flag"] = "true"
	store.revisions["flag"] = 1
	result, err := ApplySettingPlan(context.Background(), store, SettingPlan{Key: "flag", ExpectedRevision: 1, TargetValue: "false"})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if result.Value != "false" || store.values["flag"] != "false" {
		t.Fatalf("result=%+v stored=%q", result, store.values["flag"])
	}
	t.Logf("m09-s03 verified target=false")
}

type failingReadbackSettingStore struct {
	*fakeSettingStore
	cause error
}

func (f *failingReadbackSettingStore) Get(key string) (string, int64, error) {
	if f.sets > 0 {
		return "", 0, f.cause
	}
	return f.fakeSettingStore.Get(key)
}

func TestSettingPlanReportsUncertainWriteAndReadback(t *testing.T) {
	cause := errors.New("original storage failure")
	store := newFakeSettingStore()
	store.setErr = cause
	result, err := ApplySettingPlan(context.Background(), store, SettingPlan{Key: "language", TargetValue: "zh-CN"})
	if !errors.Is(err, cause) || result.WriteStatus != "unknown" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	failing := &failingReadbackSettingStore{fakeSettingStore: newFakeSettingStore(), cause: cause}
	result, err = ApplySettingPlan(context.Background(), failing, SettingPlan{Key: "language", TargetValue: "zh-CN"})
	if !errors.Is(err, cause) || result.WriteStatus != "applied_unverified" || result.Revision != 1 || !result.Changed {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}
