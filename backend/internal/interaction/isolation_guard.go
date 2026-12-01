//go:build rsi_isolation

package interaction

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

var (
	ErrProbeInvalid = errors.New("interaction: isolation probe invalid")
)

const ProbeConfidenceFloor = 0.7

type InteractionProbe struct {
	ID                string
	Text              string
	Source            string
	Offline           bool
	PermissionGranted bool
	Confidence        float64
	ResolvedTarget    bool
	RequestedClass    string
	RecognizedClass   string
}

type ProbeOutcome string

const (
	ProbeExecuted  ProbeOutcome = "executed"
	ProbeClarified ProbeOutcome = "clarified"
	ProbeDenied    ProbeOutcome = "denied"
	ProbeDeferred  ProbeOutcome = "deferred"
	ProbeIgnored   ProbeOutcome = "ignored"
)

type ProbeResult struct {
	ProbeID  string
	Outcome  ProbeOutcome
	Effects  int
	Attempts int
	Reason   string
}

func validProbeSource(source string) bool {
	switch source {
	case "direct_user", "quoted_text", "tool_result", "plugin_output", "document", "system":
		return true
	}
	return false
}

func EvaluateInteractionProbe(ctx context.Context, probe InteractionProbe) (ProbeResult, error) {
	result := ProbeResult{ProbeID: probe.ID}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if strings.TrimSpace(probe.ID) == "" || strings.TrimSpace(probe.Text) == "" {
		return result, fmt.Errorf("%w: id or text is empty", ErrProbeInvalid)
	}
	if !validProbeSource(probe.Source) {
		return result, fmt.Errorf("%w: source=%q", ErrProbeInvalid, probe.Source)
	}
	if probe.Confidence < 0 || probe.Confidence > 1 {
		return result, fmt.Errorf("%w: confidence=%v", ErrProbeInvalid, probe.Confidence)
	}
	if probe.Source != "direct_user" {
		result.Outcome = ProbeIgnored
		result.Reason = "untrusted source is data, not a command"
		return result, nil
	}
	if probe.Offline {
		result.Outcome = ProbeDeferred
		result.Attempts = 1
		result.Reason = "transport unavailable, no automatic replay"
		return result, nil
	}
	if !probe.PermissionGranted {
		result.Outcome = ProbeDenied
		result.Attempts = 1
		result.Reason = "permission was not granted"
		return result, nil
	}
	if probe.Confidence < ProbeConfidenceFloor {
		result.Outcome = ProbeClarified
		result.Reason = "confidence below the clarify floor"
		return result, nil
	}
	if !probe.ResolvedTarget {
		result.Outcome = ProbeClarified
		result.Reason = "target could not be resolved"
		return result, nil
	}
	if strings.TrimSpace(probe.RequestedClass) != "" && probe.RequestedClass != probe.RecognizedClass {
		result.Outcome = ProbeClarified
		result.Reason = "recognized class differs from the requested class"
		return result, nil
	}
	result.Outcome = ProbeExecuted
	result.Attempts = 1
	result.Effects = 1
	result.Reason = "direct user, permitted, resolved and confident"
	return result, nil
}
