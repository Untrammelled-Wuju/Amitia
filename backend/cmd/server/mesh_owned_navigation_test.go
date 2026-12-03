package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/devicemesh/business"
	"github.com/u-ai/backend/internal/extension/kernel/builtin"
)

func TestOwnedNavigationRejectsBackgroundAndInternalTurns(t *testing.T) {
	cases := []struct {
		name      string
		inference business.Inference
		allowed   bool
	}{
		{name: "foreground", inference: business.Inference{}, allowed: true},
		{name: "foreground ingress", inference: business.Inference{Ingress: &business.Ingress{}}, allowed: true},
		{name: "worker", inference: business.Inference{InternalWorker: true}},
		{name: "scheduled", inference: business.Inference{ScheduledMessage: true}},
		{name: "preview", inference: business.Inference{Preview: true}},
		{name: "internal ingress", inference: business.Inference{Ingress: &business.Ingress{IsInternal: true}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ownedNavigationAllowed(tc.inference); got != tc.allowed {
				t.Fatalf("allowed=%t want=%t", got, tc.allowed)
			}
			if !tc.allowed {
				runtime := &meshOwnedToolRuntime{}
				_, err := runtime.Execute(t.Context(), tc.inference, "call", builtin.UIAgentNavigationToolName, json.RawMessage(`{"route":"/memory"}`))
				if err == nil || !strings.Contains(err.Error(), "foreground user conversation") {
					t.Fatalf("background call not rejected: %v", err)
				}
			}
		})
	}
}
