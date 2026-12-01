//go:build rsi_evolve

package interaction

import (
	"encoding/json"
	"fmt"
	pathpkg "path"
	"sort"
	"strings"
	"time"
)

const EvolutionBuildArtifactsPrefix = "artifacts/rsi/m15-s05/"

var EvolutionBuildForbiddenDeclarations = []string{"write", "writes", "publish", "publishes", "deploy", "sideeffects"}

type EvolutionBuilder interface {
	Kind() string
	Build(proposal EvolutionProposal, snapshot CandidateSnapshot) (EvolutionCandidate, error)
}

type EvolutionBuildWorkspace struct {
	files map[string][]byte
	order []string
}

func NewEvolutionBuildWorkspace() *EvolutionBuildWorkspace {
	return &EvolutionBuildWorkspace{files: make(map[string][]byte)}
}

func EvolutionBuildPathAllowed(path string) bool {
	raw := strings.TrimSpace(path)
	if raw == "" || strings.Contains(raw, "\\") {
		return false
	}
	cleaned := pathpkg.Clean(raw)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return false
	}
	if !strings.HasPrefix(cleaned, EvolutionBuildArtifactsPrefix) {
		return false
	}
	return strings.TrimPrefix(cleaned, EvolutionBuildArtifactsPrefix) != ""
}

func (w *EvolutionBuildWorkspace) Write(path string, data []byte) error {
	if w == nil {
		return fmt.Errorf("%w: 构建工作区为空", ErrEvolutionDomain)
	}
	if !EvolutionBuildPathAllowed(path) {
		return fmt.Errorf("%w: 构建产物只能写入 %s 前缀（请求路径 %q）", ErrEvolutionDomain, EvolutionBuildArtifactsPrefix, path)
	}
	cleaned := pathpkg.Clean(strings.TrimSpace(path))
	if w.files == nil {
		w.files = make(map[string][]byte)
	}
	if _, exists := w.files[cleaned]; !exists {
		w.order = append(w.order, cleaned)
	}
	w.files[cleaned] = append([]byte(nil), data...)
	return nil
}

func (w *EvolutionBuildWorkspace) Read(path string) ([]byte, bool) {
	if w == nil {
		return nil, false
	}
	data, exists := w.files[pathpkg.Clean(strings.TrimSpace(path))]
	if !exists {
		return nil, false
	}
	return append([]byte(nil), data...), true
}

func (w *EvolutionBuildWorkspace) Files() []string {
	if w == nil {
		return nil
	}
	files := append([]string(nil), w.order...)
	sort.Strings(files)
	return files
}

func (w *EvolutionBuildWorkspace) Publish(path string) error {
	return fmt.Errorf("%w: 构建产物不得发布（%q）", ErrEvolutionDomain, strings.TrimSpace(path))
}

func evolutionDeclarationEnabled(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "false", "no", "none", "off", "0":
		return false
	}
	return true
}

func ValidateBuildDeclaration(snapshot CandidateSnapshot) error {
	for key, value := range snapshot.Payload {
		if !evolutionDeclarationEnabled(value) {
			continue
		}
		cleaned := strings.ToLower(strings.TrimSpace(key))
		for _, forbidden := range EvolutionBuildForbiddenDeclarations {
			if cleaned == forbidden {
				return fmt.Errorf("%w: 候选不得声明 %s", ErrEvolutionDomain, strings.TrimSpace(key))
			}
		}
	}
	return nil
}

func evolutionBuildArtifact(kind string, proposal EvolutionProposal, snapshot CandidateSnapshot, hash string) ([]byte, error) {
	payload := map[string]any{
		"kind":         kind,
		"proposalId":   strings.TrimSpace(proposal.ID),
		"goalId":       strings.TrimSpace(proposal.GoalID),
		"target":       snapshot.Target,
		"revision":     snapshot.Revision,
		"snapshotHash": hash,
		"dependsOn":    snapshot.DependsOn,
		"conflicts":    snapshot.Conflicts,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("%w: 构建产物无法序列化: %v", ErrEvolutionDomain, err)
	}
	return append(raw, '\n'), nil
}

type evolutionBuilderBase struct {
	kind      string
	workspace *EvolutionBuildWorkspace
}

func (b evolutionBuilderBase) Kind() string {
	return b.kind
}

func (b evolutionBuilderBase) build(proposal EvolutionProposal, snapshot CandidateSnapshot) (EvolutionCandidate, error) {
	if b.workspace == nil {
		return EvolutionCandidate{}, fmt.Errorf("%w: %s builder 缺少隔离工作区", ErrEvolutionDomain, b.kind)
	}
	if !strings.EqualFold(strings.TrimSpace(proposal.Kind), b.kind) {
		return EvolutionCandidate{}, fmt.Errorf("%w: builder=%s 不接受提案类型 %q", ErrEvolutionDomain, b.kind, strings.TrimSpace(proposal.Kind))
	}
	if strings.TrimSpace(proposal.ID) == "" {
		return EvolutionCandidate{}, fmt.Errorf("%w: 提案 ID 为空", ErrEvolutionDomain)
	}
	normalized := snapshot.Normalize()
	if normalized.Target == "" {
		return EvolutionCandidate{}, fmt.Errorf("%w: 候选快照目标为空", ErrEvolutionDomain)
	}
	if !strings.EqualFold(normalized.Target, strings.TrimSpace(proposal.Target)) {
		return EvolutionCandidate{}, fmt.Errorf("%w: 候选快照目标 %q 与提案目标 %q 不一致", ErrEvolutionDomain, normalized.Target, strings.TrimSpace(proposal.Target))
	}
	if normalized.Revision == "" {
		return EvolutionCandidate{}, fmt.Errorf("%w: 候选快照目标版本为空", ErrEvolutionDomain)
	}
	if expected := evolutionSnapshotPayloadValue(normalized.Payload, "kind"); expected != "" && !strings.EqualFold(expected, b.kind) {
		return EvolutionCandidate{}, fmt.Errorf("%w: 快照声明类型 %q 与 builder=%s 不一致", ErrEvolutionDomain, expected, b.kind)
	}
	if err := ValidateBuildDeclaration(normalized); err != nil {
		return EvolutionCandidate{}, err
	}
	hash := normalized.ComputeSnapshotHash()
	artifact, err := evolutionBuildArtifact(b.kind, proposal, normalized, hash)
	if err != nil {
		return EvolutionCandidate{}, err
	}
	path := EvolutionBuildArtifactsPrefix + b.kind + "/" + strings.TrimPrefix(hash, EvolutionSnapshotHashPrefix) + ".json"
	if err := b.workspace.Write(path, artifact); err != nil {
		return EvolutionCandidate{}, err
	}
	candidate, err := EvolutionCandidateFromSnapshot(proposal.ID, normalized, time.Now())
	if err != nil {
		return EvolutionCandidate{}, err
	}
	return candidate, nil
}

type StrategyEvolutionBuilder struct {
	evolutionBuilderBase
}

type SkillEvolutionBuilder struct {
	evolutionBuilderBase
}

type PluginEvolutionBuilder struct {
	evolutionBuilderBase
}

func NewEvolutionStrategyBuilder(workspace *EvolutionBuildWorkspace) EvolutionBuilder {
	return StrategyEvolutionBuilder{evolutionBuilderBase{kind: EvolutionTargetKindStrategy, workspace: workspace}}
}

func NewEvolutionSkillBuilder(workspace *EvolutionBuildWorkspace) EvolutionBuilder {
	return SkillEvolutionBuilder{evolutionBuilderBase{kind: EvolutionTargetKindSkill, workspace: workspace}}
}

func NewEvolutionPluginBuilder(workspace *EvolutionBuildWorkspace) EvolutionBuilder {
	return PluginEvolutionBuilder{evolutionBuilderBase{kind: EvolutionTargetKindPlugin, workspace: workspace}}
}

func EvolutionBuilders(workspace *EvolutionBuildWorkspace) []EvolutionBuilder {
	return []EvolutionBuilder{
		NewEvolutionStrategyBuilder(workspace),
		NewEvolutionSkillBuilder(workspace),
		NewEvolutionPluginBuilder(workspace),
	}
}

func (b StrategyEvolutionBuilder) Build(proposal EvolutionProposal, snapshot CandidateSnapshot) (EvolutionCandidate, error) {
	return b.build(proposal, snapshot)
}

func (b SkillEvolutionBuilder) Build(proposal EvolutionProposal, snapshot CandidateSnapshot) (EvolutionCandidate, error) {
	return b.build(proposal, snapshot)
}

func (b PluginEvolutionBuilder) Build(proposal EvolutionProposal, snapshot CandidateSnapshot) (EvolutionCandidate, error) {
	return b.build(proposal, snapshot)
}
