package interaction

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
)

const ToolRankingStrategyTarget = "tools.ranking"
const ToolRankingContractVersion = "tool-ranking-v1"

type ToolRankingCandidateConfig struct {
	Target          string  `json:"target"`
	Version         string  `json:"version"`
	ContractVersion string  `json:"contractVersion"`
	SnapshotHash    string  `json:"snapshotHash"`
	Lexical         float64 `json:"lexical"`
	Domain          float64 `json:"domain"`
	Usage           float64 `json:"usage"`
	Explicit        float64 `json:"explicit"`
}

func (c ToolRankingCandidateConfig) Validate() error {
	if c.Target != ToolRankingStrategyTarget || c.ContractVersion != ToolRankingContractVersion || strings.TrimSpace(c.Version) == "" || strings.TrimSpace(c.SnapshotHash) == "" {
		return fmt.Errorf("%w: invalid tool ranking target, contract, version or snapshot", ErrEvolutionDomain)
	}
	total := 0.0
	for _, value := range []float64{c.Lexical, c.Domain, c.Usage, c.Explicit} {
		if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
			return fmt.Errorf("%w: tool ranking weights must be finite and non-negative", ErrEvolutionDomain)
		}
		total += value
	}
	if total <= 0 || math.IsInf(total, 0) {
		return fmt.Errorf("%w: tool ranking weights must have a finite positive sum", ErrEvolutionDomain)
	}
	return nil
}

func NewToolRankingCandidateConfig(snapshot CandidateSnapshot, hash string) (ToolRankingCandidateConfig, error) {
	seen := make(map[string]bool, len(snapshot.Payload))
	for key := range snapshot.Payload {
		cleaned := strings.ToLower(strings.TrimSpace(key))
		if seen[cleaned] {
			return ToolRankingCandidateConfig{}, fmt.Errorf("%w: duplicate tool ranking payload key %q", ErrEvolutionDomain, cleaned)
		}
		seen[cleaned] = true
	}
	values := make([]float64, 0, 4)
	for _, key := range []string{"lexical", "domain", "usage", "explicit"} {
		raw := strings.TrimSpace(evolutionSnapshotPayloadValue(snapshot.Payload, key))
		if raw == "" {
			return ToolRankingCandidateConfig{}, fmt.Errorf("%w: tool ranking weight %s is required", ErrEvolutionDomain, key)
		}
		value, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return ToolRankingCandidateConfig{}, fmt.Errorf("%w: parse tool ranking weight %s: %w", ErrEvolutionDomain, key, err)
		}
		values = append(values, value)
	}
	cfg := ToolRankingCandidateConfig{Target: snapshot.Target, Version: snapshot.Revision, ContractVersion: ToolRankingContractVersion, SnapshotHash: hash, Lexical: values[0], Domain: values[1], Usage: values[2], Explicit: values[3]}
	if err := cfg.Validate(); err != nil {
		return ToolRankingCandidateConfig{}, err
	}
	return cfg, nil
}

func LoadToolRankingCandidate(ws *EvolutionBuildWorkspace, cand EvolutionCandidate) (ToolRankingCandidateConfig, error) {
	if cand.TargetKind != EvolutionTargetKindStrategy || cand.TargetID != ToolRankingStrategyTarget || cand.ContractVersion != ToolRankingContractVersion {
		return ToolRankingCandidateConfig{}, fmt.Errorf("%w: candidate is not a tool ranking strategy", ErrEvolutionDomain)
	}
	if err := ValidateCandidateArtifact(ws, cand); err != nil {
		return ToolRankingCandidateConfig{}, err
	}
	raw, ok := ws.Read(cand.ArtifactRef)
	if !ok {
		return ToolRankingCandidateConfig{}, fmt.Errorf("%w: tool ranking artifact disappeared: %s", ErrEvolutionDomain, cand.ArtifactRef)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var cfg ToolRankingCandidateConfig
	if err := decoder.Decode(&cfg); err != nil {
		return cfg, fmt.Errorf("%w: decode tool ranking candidate: %w", ErrEvolutionDomain, err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return cfg, fmt.Errorf("%w: extra tool ranking data", ErrEvolutionDomain)
		}
		return cfg, fmt.Errorf("%w: decode trailing tool ranking data: %w", ErrEvolutionDomain, err)
	}
	if err := cfg.Validate(); err != nil {
		return cfg, err
	}
	if cfg.SnapshotHash != cand.SnapshotHash || cfg.Target != cand.TargetID || cfg.Version != cand.TargetRevision {
		return cfg, fmt.Errorf("%w: tool ranking candidate identity mismatch", ErrEvolutionDomain)
	}
	return cfg, nil
}
