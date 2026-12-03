package interaction

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	pathpkg "path"
	"sort"
	"strconv"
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

func evolutionBuildArtifact(kind string, proposal EvolutionProposal, snapshot CandidateSnapshot, hash string) (entryPoint string, contractVersion string, files map[string][]byte, mainPath string, err error) {
	prefix := EvolutionBuildArtifactsPrefix + kind + "/" + strings.TrimPrefix(hash, EvolutionSnapshotHashPrefix)
	files = make(map[string][]byte)
	switch kind {
	case EvolutionTargetKindStrategy:
		vecW := parsePayloadFloat(snapshot.Payload, "vectorWeight", 0.5)
		kwW := parsePayloadFloat(snapshot.Payload, "keywordWeight", 0.35)
		recW := parsePayloadFloat(snapshot.Payload, "recencyWeight", 0.15)
		topK := parsePayloadInt(snapshot.Payload, "topK", 8)
		spec := StrategyCandidateConfig{
			Target:          snapshot.Target,
			Version:         snapshot.Revision,
			ContractVersion: "strategy-v1",
			VectorWeight:    vecW,
			KeywordWeight:   kwW,
			RecencyWeight:   recW,
			TopK:            topK,
			Spec:            evolutionSnapshotPayloadValue(snapshot.Payload, "spec"),
			SnapshotHash:    hash,
		}
		if err := spec.Validate(); err != nil {
			return "", "", nil, "", fmt.Errorf("%w: %v", ErrEvolutionDomain, err)
		}
		raw, marshalErr := json.Marshal(spec)
		if marshalErr != nil {
			return "", "", nil, "", fmt.Errorf("%w: 策略产物无法序列化: %v", ErrEvolutionDomain, marshalErr)
		}
		mainPath = prefix + ".json"
		files[mainPath] = append(raw, '\n')
		return "strategy.json", "strategy-v1", files, mainPath, nil
	case EvolutionTargetKindSkill:
		skillMD := strings.TrimSpace(evolutionSnapshotPayloadValue(snapshot.Payload, "skillMarkdown"))
		if skillMD == "" {
			instructions := strings.TrimSpace(evolutionSnapshotPayloadValue(snapshot.Payload, "instructions"))
			desc := strings.TrimSpace(evolutionSnapshotPayloadValue(snapshot.Payload, "notes"))
			if desc == "" {
				desc = strings.TrimSpace(evolutionSnapshotPayloadValue(snapshot.Payload, "spec"))
			}
			if instructions == "" {
				instructions = strings.TrimSpace(evolutionSnapshotPayloadValue(snapshot.Payload, "spec"))
			}
			if instructions == "" || strings.Contains(instructions, "Review the skill content") {
				return "", "", nil, "", fmt.Errorf("%w: skill 候选缺少可执行指令或 SKILL.md 内容", ErrEvolutionDomain)
			}
			skillMD = fmt.Sprintf("---\nname: %s\ndescription: %s\n---\n\n# %s\n\n%s\n", snapshot.Target, desc, snapshot.Target, instructions)
		}
		if !strings.HasPrefix(skillMD, "---") || !strings.Contains(skillMD, "name:") {
			return "", "", nil, "", fmt.Errorf("%w: skill 候选 SKILL.md 缺少合法 frontmatter", ErrEvolutionDomain)
		}
		mainPath = prefix + "/SKILL.md"
		files[mainPath] = []byte(skillMD)
		return "SKILL.md", "skill-v1", files, mainPath, nil
	case EvolutionTargetKindPlugin:
		manifestRaw := strings.TrimSpace(evolutionSnapshotPayloadValue(snapshot.Payload, "manifestJson"))
		entryCode := strings.TrimSpace(evolutionSnapshotPayloadValue(snapshot.Payload, "entryCode"))
		if manifestRaw == "" {
			if strings.TrimSpace(evolutionSnapshotPayloadValue(snapshot.Payload, "spec")) == "" {
				return "", "", nil, "", fmt.Errorf("%w: plugin 候选缺少 manifest.json", ErrEvolutionDomain)
			}
			manifestObj := map[string]any{
				"schemaVersion": 1,
				"plugin": map[string]any{
					"id":      snapshot.Target,
					"name":    map[string]any{"default": snapshot.Target},
					"version": snapshot.Revision,
				},
				"entryPoint": "index.js",
				"proposalId": proposal.ID,
			}
			encoded, marshalErr := json.Marshal(manifestObj)
			if marshalErr != nil {
				return "", "", nil, "", marshalErr
			}
			manifestRaw = string(encoded)
		}
		var manifestCheck map[string]any
		if unmarshalErr := json.Unmarshal([]byte(manifestRaw), &manifestCheck); unmarshalErr != nil {
			return "", "", nil, "", fmt.Errorf("%w: plugin manifest.json 非法: %v", ErrEvolutionDomain, unmarshalErr)
		}
		if len(manifestCheck) == 0 {
			return "", "", nil, "", fmt.Errorf("%w: plugin manifest.json 不能为空", ErrEvolutionDomain)
		}
		if entryCode == "" {
			entryCode = fmt.Sprintf("export function run(input) { return { target: %q, revision: %q, input }; }\n", snapshot.Target, snapshot.Revision)
		}
		mainPath = prefix + "/manifest.json"
		files[mainPath] = []byte(manifestRaw + "\n")
		files[prefix+"/index.js"] = []byte(entryCode)
		return "index.js", "plugin-v1", files, mainPath, nil
	default:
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
		raw, marshalErr := json.Marshal(payload)
		if marshalErr != nil {
			return "", "", nil, "", fmt.Errorf("%w: 构建产物无法序列化: %v", ErrEvolutionDomain, marshalErr)
		}
		mainPath = prefix + ".json"
		files[mainPath] = append(raw, '\n')
		return "artifact.json", "v1", files, mainPath, nil
	}
}

func parsePayloadFloat(payload map[string]string, key string, fallback float64) float64 {
	raw := strings.TrimSpace(evolutionSnapshotPayloadValue(payload, key))
	if raw == "" {
		return fallback
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return fallback
	}
	return v
}

func parsePayloadInt(payload map[string]string, key string, fallback int) int {
	raw := strings.TrimSpace(evolutionSnapshotPayloadValue(payload, key))
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return v
}

func ValidateCandidateArtifact(ws *EvolutionBuildWorkspace, cand EvolutionCandidate) error {
	if ws == nil {
		return fmt.Errorf("%w: 构建工作区为空", ErrEvolutionDomain)
	}
	if strings.TrimSpace(cand.ArtifactRef) == "" || strings.TrimSpace(cand.ArtifactDigest) == "" {
		return fmt.Errorf("%w: 候选 %s 缺少产物引用或摘要", ErrEvolutionDomain, cand.ID)
	}
	data, ok := ws.Read(cand.ArtifactRef)
	if !ok || len(strings.TrimSpace(string(data))) == 0 {
		return fmt.Errorf("%w: 候选 %s 产物文件缺失或为空 (%s)", ErrEvolutionDomain, cand.ID, cand.ArtifactRef)
	}
	sum := sha256.Sum256(data)
	actualDigest := "sha256:" + hex.EncodeToString(sum[:])
	if actualDigest != cand.ArtifactDigest {
		return fmt.Errorf("%w: 候选 %s 产物摘要不匹配 got=%s want=%s", ErrEvolutionDomain, cand.ID, actualDigest, cand.ArtifactDigest)
	}
	return nil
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
	entryPoint, contractVersion, files, mainPath, err := evolutionBuildArtifact(b.kind, proposal, normalized, hash)
	if err != nil {
		return EvolutionCandidate{}, err
	}
	for filePath, content := range files {
		if err := b.workspace.Write(filePath, content); err != nil {
			return EvolutionCandidate{}, err
		}
	}
	mainContent := files[mainPath]
	sum := sha256.Sum256(mainContent)
	candidate, err := EvolutionCandidateFromSnapshot(proposal.ID, normalized, time.Now())
	if err != nil {
		return EvolutionCandidate{}, err
	}
	candidate.GoalID = proposal.GoalID
	candidate.TargetKind = b.kind
	candidate.TargetID = normalized.Target
	candidate.ArtifactRef = mainPath
	candidate.ArtifactDigest = "sha256:" + hex.EncodeToString(sum[:])
	candidate.ContractVersion = contractVersion
	candidate.EntryPoint = entryPoint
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
