package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	acquisition "github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
	"github.com/u-ai/backend/internal/interaction"
	coresystem "github.com/u-ai/backend/internal/system"
)

const rsiTrustedCasesStorageKey = "rsi.trusted.cases.v1"

type RSIToolRankingCase struct {
	CaseID      string   `json:"caseId"`
	Query       string   `json:"query"`
	RelevantIDs []string `json:"relevantIds"`
	Limit       int      `json:"limit"`
	SpaceID     string   `json:"spaceId"`
}

type RSISkillTrustedCase struct {
	CaseID         string `json:"caseId"`
	SampleInput    string `json:"sampleInput"`
	ExpectedOutput string `json:"expectedOutput"`
}

type RSITrustedCaseSet struct {
	StrategyBenchmarks map[string][]StrategyBenchmarkCase             `json:"strategyBenchmarks,omitempty"`
	ToolRankingCases   []RSIToolRankingCase                           `json:"toolRankingCases,omitempty"`
	SkillCases         map[string][]RSISkillTrustedCase               `json:"skillCases,omitempty"`
	PluginCases        map[string][]acquisition.CandidateContractCase `json:"pluginCases,omitempty"`
}

type RSITrustedCaseStore struct {
	mu            sync.RWMutex
	settingsStore *coresystem.SettingsStore
	revision      int64
	data          RSITrustedCaseSet
}

func NewRSITrustedCaseStore(settingsStore *coresystem.SettingsStore) (*RSITrustedCaseStore, error) {
	store := &RSITrustedCaseStore{
		settingsStore: settingsStore,
		data: RSITrustedCaseSet{
			StrategyBenchmarks: map[string][]StrategyBenchmarkCase{},
			SkillCases:         map[string][]RSISkillTrustedCase{},
			PluginCases:        map[string][]acquisition.CandidateContractCase{},
		},
	}
	if err := store.reloadLocked(); err != nil {
		return nil, err
	}
	return store, nil
}

func (s *RSITrustedCaseStore) reloadLocked() error {
	if s.settingsStore == nil {
		return nil
	}
	raw, rev, err := s.settingsStore.Get(rsiTrustedCasesStorageKey)
	if err != nil {
		return fmt.Errorf("rsi: read trusted cases: %w", err)
	}
	s.revision = rev
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var decoded RSITrustedCaseSet
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		return fmt.Errorf("rsi: decode trusted cases: %w", err)
	}
	if decoded.StrategyBenchmarks == nil {
		decoded.StrategyBenchmarks = map[string][]StrategyBenchmarkCase{}
	}
	if decoded.SkillCases == nil {
		decoded.SkillCases = map[string][]RSISkillTrustedCase{}
	}
	if decoded.PluginCases == nil {
		decoded.PluginCases = map[string][]acquisition.CandidateContractCase{}
	}
	s.data = decoded
	return nil
}

func (s *RSITrustedCaseStore) persistLocked() error {
	if s.settingsStore == nil {
		return nil
	}
	encoded, err := json.Marshal(s.data)
	if err != nil {
		return fmt.Errorf("rsi: encode trusted cases: %w", err)
	}
	_, currentRev, err := s.settingsStore.Get(rsiTrustedCasesStorageKey)
	if err != nil {
		return fmt.Errorf("rsi: read trusted cases revision: %w", err)
	}
	nextRev, err := s.settingsStore.SetWithCAS(rsiTrustedCasesStorageKey, string(encoded), currentRev)
	if err != nil {
		return fmt.Errorf("rsi: persist trusted cases: %w", err)
	}
	s.revision = nextRev
	return nil
}

func (s *RSITrustedCaseStore) Snapshot() RSITrustedCaseSet {
	if s == nil {
		return RSITrustedCaseSet{}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := RSITrustedCaseSet{
		StrategyBenchmarks: make(map[string][]StrategyBenchmarkCase, len(s.data.StrategyBenchmarks)),
		ToolRankingCases:   append([]RSIToolRankingCase(nil), s.data.ToolRankingCases...),
		SkillCases:         make(map[string][]RSISkillTrustedCase, len(s.data.SkillCases)),
		PluginCases:        make(map[string][]acquisition.CandidateContractCase, len(s.data.PluginCases)),
	}
	for k, v := range s.data.StrategyBenchmarks {
		out.StrategyBenchmarks[k] = append([]StrategyBenchmarkCase(nil), v...)
	}
	for k, v := range s.data.SkillCases {
		out.SkillCases[k] = append([]RSISkillTrustedCase(nil), v...)
	}
	for k, v := range s.data.PluginCases {
		out.PluginCases[k] = append([]acquisition.CandidateContractCase(nil), v...)
	}
	return out
}

func (s *RSITrustedCaseStore) SetStrategyBenchmarks(targetID string, cases []StrategyBenchmarkCase) error {
	if s == nil {
		return errors.New("rsi: trusted case store unavailable")
	}
	targetID = strings.TrimSpace(targetID)
	if targetID == "" {
		return errors.New("rsi: targetId is required")
	}
	if len(cases) == 0 {
		return errors.New("rsi: strategy benchmark cases must not be empty")
	}
	for i, item := range cases {
		if strings.TrimSpace(item.CaseID) == "" || len(item.Items) == 0 || len(item.RelevantIDs) == 0 {
			return fmt.Errorf("rsi: strategy benchmark case %d is incomplete", i)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.StrategyBenchmarks[targetID] = append([]StrategyBenchmarkCase(nil), cases...)
	return s.persistLocked()
}

func (s *RSITrustedCaseStore) SetToolRankingCases(cases []RSIToolRankingCase) error {
	if s == nil {
		return errors.New("rsi: trusted case store unavailable")
	}
	if len(cases) == 0 {
		return errors.New("rsi: tool ranking cases must not be empty")
	}
	for i, item := range cases {
		if strings.TrimSpace(item.CaseID) == "" || strings.TrimSpace(item.Query) == "" || len(item.RelevantIDs) == 0 {
			return fmt.Errorf("rsi: tool ranking case %d requires caseId, query, and relevantIds", i)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.ToolRankingCases = append([]RSIToolRankingCase(nil), cases...)
	return s.persistLocked()
}

func (s *RSITrustedCaseStore) SetSkillCases(targetID string, cases []RSISkillTrustedCase) error {
	if s == nil {
		return errors.New("rsi: trusted case store unavailable")
	}
	targetID = strings.TrimSpace(targetID)
	if targetID == "" {
		return errors.New("rsi: targetId is required")
	}
	if len(cases) == 0 {
		return errors.New("rsi: skill cases must not be empty")
	}
	for i, item := range cases {
		if strings.TrimSpace(item.CaseID) == "" || strings.TrimSpace(item.SampleInput) == "" || strings.TrimSpace(item.ExpectedOutput) == "" {
			return fmt.Errorf("rsi: skill trusted case %d requires caseId, sampleInput, and expectedOutput", i)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.SkillCases[targetID] = append([]RSISkillTrustedCase(nil), cases...)
	return s.persistLocked()
}

func (s *RSITrustedCaseStore) SetPluginCases(capabilityName string, cases []acquisition.CandidateContractCase) error {
	if s == nil {
		return errors.New("rsi: trusted case store unavailable")
	}
	capabilityName = strings.TrimSpace(capabilityName)
	if capabilityName == "" {
		return errors.New("rsi: capability is required")
	}
	if len(cases) == 0 {
		return errors.New("rsi: plugin trusted cases must not be empty")
	}
	functional, negative := 0, 0
	for i, item := range cases {
		if strings.TrimSpace(item.Name) == "" {
			return fmt.Errorf("rsi: plugin trusted case %d requires name", i)
		}
		switch item.Kind {
		case acquisition.HarnessNegativePermission:
			if strings.TrimSpace(item.RequirePermission) == "" {
				return fmt.Errorf("rsi: plugin negative case %q requires permission", item.Name)
			}
			negative++
		case "", acquisition.HarnessFunctional, acquisition.HarnessBoundary:
			if len(item.Input) == 0 {
				return fmt.Errorf("rsi: plugin case %q requires input", item.Name)
			}
			functional++
		default:
			return fmt.Errorf("rsi: unsupported plugin case kind %q", item.Kind)
		}
	}
	if functional == 0 || negative == 0 {
		return errors.New("rsi: plugin trusted cases require both functional and negative permission cases")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	copied := make([]acquisition.CandidateContractCase, len(cases))
	for i, item := range cases {
		if item.Kind == "" {
			item.Kind = acquisition.HarnessFunctional
		}
		if item.Capability == "" {
			item.Capability = capabilityName
		}
		copied[i] = item
	}
	s.data.PluginCases[capabilityName] = copied
	return s.persistLocked()
}

func (s *RSITrustedCaseStore) StrategyBenchmarks(targetID string) []StrategyBenchmarkCase {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]StrategyBenchmarkCase(nil), s.data.StrategyBenchmarks[strings.TrimSpace(targetID)]...)
}

func (s *RSITrustedCaseStore) ToolRankingCases() []RSIToolRankingCase {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]RSIToolRankingCase(nil), s.data.ToolRankingCases...)
}

func (s *RSITrustedCaseStore) SkillCases(targetID string) []RSISkillTrustedCase {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]RSISkillTrustedCase(nil), s.data.SkillCases[strings.TrimSpace(targetID)]...)
}

func (s *RSITrustedCaseStore) PluginCases(_ context.Context, _ interaction.EvolutionCandidate, capabilityName string) ([]acquisition.CandidateContractCase, error) {
	if s == nil {
		return nil, fmt.Errorf("%w: trusted case store unavailable", ErrProductionEvaluatorUnavailable)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	cases := s.data.PluginCases[strings.TrimSpace(capabilityName)]
	if len(cases) == 0 {
		return nil, nil
	}
	return append([]acquisition.CandidateContractCase(nil), cases...), nil
}
