package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
	"github.com/u-ai/backend/internal/interaction"
)

const (
	// RSITrustedCaseSourceRegistered marks cases registered through the operator-facing store.
	RSITrustedCaseSourceRegistered = "registered"
	// RSITrustedCaseSourceGenerated marks cases derived deterministically from the capability contract.
	RSITrustedCaseSourceGenerated = "generated-contract-v1"

	rsiGeneratedCaseTimeout     = 5 * time.Second
	rsiGeneratedCaseMaxOutput   = 8192
	rsiGeneratedProbeInputBytes = 64
)

var rsiGeneratedNegativePermissionCandidates = []string{"system:admin", "admin", "*:write"}

type RSITrustedCaseProposal struct {
	Capability       string                                 `json:"capability"`
	Source           string                                 `json:"source"`
	RequiresApproval bool                                   `json:"requiresApproval"`
	Cases            []acquisition.CandidateContractCase    `json:"cases"`
}

func rsiGeneratedCaseDigest(capability string) string {
	sum := sha256.Sum256([]byte("rsi-trusted-generated-case-v1|" + capability))
	return hex.EncodeToString(sum[:8])
}

func rsiGeneratedNegativePermission(declared []string) (string, error) {
	granted := make(map[string]struct{}, len(declared))
	for _, item := range declared {
		normalized := strings.ToLower(strings.TrimSpace(item))
		if normalized != "" {
			granted[normalized] = struct{}{}
		}
	}
	for _, candidate := range rsiGeneratedNegativePermissionCandidates {
		if _, ok := granted[candidate]; !ok {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("rsi: no ungranted negative permission candidate for declared set %v", declared)
}

func GeneratePluginContractCases(capability string, declaredPermissions []string) ([]acquisition.CandidateContractCase, error) {
	capability = strings.TrimSpace(capability)
	if capability == "" {
		return nil, fmt.Errorf("rsi: capability is required for generated trusted cases")
	}
	negativePermission, err := rsiGeneratedNegativePermission(declaredPermissions)
	if err != nil {
		return nil, err
	}
	digest := rsiGeneratedCaseDigest(capability)
	probe := map[string]string{"capability": capability, "probe": digest}
	probeJSON, err := json.Marshal(probe)
	if err != nil {
		return nil, fmt.Errorf("rsi: encode generated probe input: %w", err)
	}
	if len(probeJSON) > rsiGeneratedProbeInputBytes {
		return nil, fmt.Errorf("rsi: generated probe input exceeds %d bytes", rsiGeneratedProbeInputBytes)
	}
	cases := []acquisition.CandidateContractCase{
		{
			Name:           capability + ":functional.contract-echo",
			Kind:           acquisition.HarnessFunctional,
			Capability:     capability,
			Input:          probeJSON,
			Timeout:        rsiGeneratedCaseTimeout,
			MaxOutputBytes: rsiGeneratedCaseMaxOutput,
		},
		{
			Name:           capability + ":boundary.empty-input",
			Kind:           acquisition.HarnessBoundary,
			Capability:     capability,
			Input:          []byte("{}"),
			Timeout:        rsiGeneratedCaseTimeout,
			MaxOutputBytes: rsiGeneratedCaseMaxOutput,
		},
		{
			Name:              capability + ":negative.ungranted-permission",
			Kind:              acquisition.HarnessNegativePermission,
			Capability:        capability,
			RequirePermission: negativePermission,
			Timeout:           rsiGeneratedCaseTimeout,
			MaxOutputBytes:    rsiGeneratedCaseMaxOutput,
		},
	}
	return cases, nil
}

func (s *RSITrustedCaseStore) declaredCapabilityPermissions(capabilityName string) []string {
	if s == nil {
		return nil
	}
	set := s.Snapshot()
	var out []string
	for _, item := range set.PluginCases[capabilityName] {
		if permission := strings.TrimSpace(item.RequirePermission); permission != "" {
			out = append(out, permission)
		}
	}
	return out
}

// RSITrustedPluginCaseSource prefers operator-registered cases and falls back to contract-derived
// generation so a brand-new capability without pre-registered cases can still be verified.
// Candidate-supplied cases are never consulted here: they may only ever be suggestions.
func RSITrustedPluginCaseSource(store *RSITrustedCaseStore) PluginTrustedCaseSource {
	return func(ctx context.Context, cand interaction.EvolutionCandidate, capability string) ([]acquisition.CandidateContractCase, error) {
		cases, err := store.PluginCases(ctx, cand, capability)
		if err != nil {
			return nil, err
		}
		if len(cases) > 0 {
			return cases, nil
		}
		return GeneratePluginContractCases(capability, store.declaredCapabilityPermissions(capability))
	}
}
