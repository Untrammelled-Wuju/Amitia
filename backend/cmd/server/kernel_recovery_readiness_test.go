package main

import (
	"errors"
	"testing"

	"github.com/u-ai/backend/internal/desktoppet/readiness"
)

func TestKernelRecoveryReadinessPreservesFailure(t *testing.T) {
	for _, tc := range []struct {
		name    string
		err     error
		status  readiness.SystemStatus
		message string
	}{
		{name: "ready", status: readiness.StatusReady, message: "kernel recovery completed"},
		{name: "failed", err: errors.New("candidate stop: original failure"), status: readiness.StatusDegraded, message: "candidate stop: original failure"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := readiness.NewReadinessService()
			if err := registerKernelRecoveryReadiness(svc, tc.err); err != nil {
				t.Fatal(err)
			}
			check := svc.Snapshot().Checks["kernel_recovery"]
			if check.Status != tc.status || check.Message != tc.message || check.Required {
				t.Fatalf("unexpected recovery check: %+v", check)
			}
		})
	}
}
