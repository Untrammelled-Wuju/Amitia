package event

import (
	"context"
	"errors"
	"testing"
)

type recordedActivation struct {
	extensionID string
	trigger     ActivationTrigger
}

type fakeActivationFunc struct {
	calls   []recordedActivation
	err     error
	lastErr error
}

func (f *fakeActivationFunc) activate(_ context.Context, extensionID string, trigger ActivationTrigger) error {
	f.calls = append(f.calls, recordedActivation{extensionID: extensionID, trigger: trigger})
	return f.err
}

func r08EventLog(t *testing.T, format string, args ...any) {
	t.Helper()
	t.Logf("r08-03 "+format, args...)
}

func TestR08DeliveryActivatesBeforeInnerCallback(t *testing.T) {
	activate := &fakeActivationFunc{}
	innerCalls := 0
	interceptor := NewDeliveryActivationInterceptor(func(_ context.Context, _ Delivery, _ EventEnvelope, _ *ResolvedSubscription) error {
		innerCalls++
		if innerCalls != 1 {
			t.Fatalf("inner called %d times", innerCalls)
		}
		if len(activate.calls) != 1 {
			t.Fatalf("inner ran before activation: %+v", activate.calls)
		}
		return nil
	}, activate.activate)

	err := interceptor.HandleDelivery(context.Background(), Delivery{ExtensionID: "com.example/plugin"}, EventEnvelope{}, nil)
	if err != nil {
		t.Fatalf("handle delivery: %v", err)
	}
	if len(activate.calls) != 1 || activate.calls[0].extensionID != "com.example/plugin" || activate.calls[0].trigger != ActivationTriggerEvent {
		t.Fatalf("calls=%+v", activate.calls)
	}
	r08EventLog(t, "event_trigger activation=1 inner=1")
}

func TestR08DeliveryActivationErrorPropagates(t *testing.T) {
	failure := errors.New("spawn offline")
	activate := &fakeActivationFunc{err: failure}
	innerCalls := 0
	interceptor := NewDeliveryActivationInterceptor(func(_ context.Context, _ Delivery, _ EventEnvelope, _ *ResolvedSubscription) error {
		innerCalls++
		return nil
	}, activate.activate)
	err := interceptor.HandleDelivery(context.Background(), Delivery{ExtensionID: "com.example/plugin"}, EventEnvelope{}, nil)
	if !errors.Is(err, failure) {
		t.Fatalf("err=%v want wrapping %v", err, failure)
	}
	if innerCalls != 0 {
		t.Fatalf("inner ran despite activation failure: %d", innerCalls)
	}
	r08EventLog(t, "activation_error inner=0 chain=true")
}

func TestR08DeliveryWithoutActivatorOrExtensionIsPassthrough(t *testing.T) {
	activate := &fakeActivationFunc{}
	innerCalls := 0
	interceptor := NewDeliveryActivationInterceptor(func(_ context.Context, _ Delivery, _ EventEnvelope, _ *ResolvedSubscription) error {
		innerCalls++
		return nil
	}, activate.activate)
	if err := interceptor.HandleDelivery(context.Background(), Delivery{}, EventEnvelope{}, nil); err != nil {
		t.Fatalf("passthrough: %v", err)
	}
	if len(activate.calls) != 0 || innerCalls != 1 {
		t.Fatalf("calls=%+v inner=%d", activate.calls, innerCalls)
	}
	if !ActivationTriggerEvent.Valid() || !ActivationTriggerTask.Valid() || !ActivationTriggerPage.Valid() {
		t.Fatalf("declared triggers must be valid")
	}
	if ActivationTrigger("bogus").Valid() {
		t.Fatal("unknown trigger reported valid")
	}
	r08EventLog(t, "passthrough activation=0 inner=1")
}
