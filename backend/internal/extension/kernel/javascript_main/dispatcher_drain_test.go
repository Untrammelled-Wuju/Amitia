package javascript_main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/runtime"
)

func TestInvocationDispatcherTimedOutDrainsResponsiveHandler(t *testing.T) {
	dispatcher := NewInvocationDispatcher(runtime.DefaultResourceLimits())
	handlerDone := make(chan struct{})
	deadline := time.Now().Add(50 * time.Millisecond)
	result := dispatcher.Dispatch(context.Background(), HandlerTypeTool, "test", "input", "drain-1", deadline, func(_ interface{}, ctx InvocationContext) (interface{}, error) {
		select {
		case <-ctx.CancelSignal.Done():
			close(handlerDone)
			return nil, errors.New(ctx.CancelSignal.Reason())
		case <-time.After(5 * time.Second):
			close(handlerDone)
			return nil, nil
		}
	})
	if result.Status != InvocationStatusTimedOut {
		t.Fatalf("status=%s want timed_out", result.Status)
	}
	select {
	case <-handlerDone:
	default:
		t.Fatal("timed-out dispatch must wait for the handler to unwind")
	}
}

func TestInvocationDispatcherTimeoutIsBoundedForStuckHandler(t *testing.T) {
	previous := invocationDrainGrace
	invocationDrainGrace = 50 * time.Millisecond
	t.Cleanup(func() { invocationDrainGrace = previous })

	dispatcher := NewInvocationDispatcher(runtime.DefaultResourceLimits())
	deadline := time.Now().Add(20 * time.Millisecond)
	started := time.Now()
	result := dispatcher.Dispatch(context.Background(), HandlerTypeTool, "test", "input", "drain-2", deadline, func(_ interface{}, _ InvocationContext) (interface{}, error) {
		time.Sleep(30 * time.Second)
		return nil, nil
	})
	if result.Status != InvocationStatusTimedOut {
		t.Fatalf("status=%s want timed_out", result.Status)
	}
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		t.Fatalf("stuck handler must not block dispatch beyond the drain grace: %s", elapsed)
	}
}
