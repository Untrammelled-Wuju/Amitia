package interaction

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	pathpkg "path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/agent_skill"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	"github.com/u-ai/backend/internal/migration"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const EvolutionBuildArtifactsPrefix = "artifacts/rsi/m15-s05/"

var EvolutionBuildForbiddenDeclarations = []string{"write", "writes", "publish", "publishes", "deploy", "sideeffects"}

type EvolutionBuilder interface {
	Kind() string
	Build(proposal EvolutionProposal, snapshot CandidateSnapshot) (EvolutionCandidate, error)
}

type EvolutionBuildWorkspace struct {
	mu       sync.RWMutex
	files    map[string][]byte
	order    []string
	db       *gorm.DB
	readonly bool
}

type evolutionArtifactRecord struct {
	Path   string `gorm:"column:path;primaryKey"`
	Digest string `gorm:"column:digest;not null"`
	Data   []byte `gorm:"column:data;not null"`
}

func (evolutionArtifactRecord) TableName() string { return "rsi_evolution_artifacts" }

func NewEvolutionBuildWorkspace() *EvolutionBuildWorkspace {
	return &EvolutionBuildWorkspace{files: make(map[string][]byte)}
}

func NewPersistentEvolutionBuildWorkspace(db *gorm.DB) (*EvolutionBuildWorkspace, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: artifact database is required", ErrEvolutionDomain)
	}
	if err := migration.ValidateModels(db, &evolutionArtifactRecord{}); err != nil {
		return nil, fmt.Errorf("evolution artifact schema: %w", err)
	}
	var records []evolutionArtifactRecord
	if err := db.Order("path ASC").Find(&records).Error; err != nil {
		return nil, fmt.Errorf("evolution artifact load: %w", err)
	}
	w := NewEvolutionBuildWorkspace()
	w.db = db
	for _, record := range records {
		sum := sha256.Sum256(record.Data)
		if !EvolutionBuildPathAllowed(record.Path) || pathpkg.Clean(record.Path) != record.Path || record.Digest != "sha256:"+hex.EncodeToString(sum[:]) {
			return nil, fmt.Errorf("%w: invalid persisted artifact %q", ErrEvolutionDomain, record.Path)
		}
		w.files[record.Path] = append([]byte(nil), record.Data...)
		w.order = append(w.order, record.Path)
	}
	return w, nil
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
	return w.WriteBatch(map[string][]byte{path: data})
}

func (w *EvolutionBuildWorkspace) WriteBatch(files map[string][]byte) error {
	if w == nil {
		return fmt.Errorf("%w: 构建工作区为空", ErrEvolutionDomain)
	}
	items := make(map[string][]byte, len(files))
	paths := make([]string, 0, len(files))
	for path, data := range files {
		if !EvolutionBuildPathAllowed(path) {
			return fmt.Errorf("%w: 构建产物只能写入 %s 前缀（请求路径 %q）", ErrEvolutionDomain, EvolutionBuildArtifactsPrefix, path)
		}
		cleaned := pathpkg.Clean(strings.TrimSpace(path))
		if _, exists := items[cleaned]; exists {
			return fmt.Errorf("%w: duplicate artifact path %q", ErrEvolutionDomain, cleaned)
		}
		items[cleaned] = append([]byte{}, data...)
		paths = append(paths, cleaned)
	}
	sort.Strings(paths)
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.readonly {
		return fmt.Errorf("%w: candidate artifact snapshot is read-only", ErrEvolutionDomain)
	}
	if w.db != nil {
		if err := w.db.Transaction(func(tx *gorm.DB) error {
			for _, path := range paths {
				data := items[path]
				sum := sha256.Sum256(data)
				record := evolutionArtifactRecord{Path: path, Digest: "sha256:" + hex.EncodeToString(sum[:]), Data: data}
				result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&record)
				if result.Error != nil {
					return fmt.Errorf("evolution artifact write %q: %w", path, result.Error)
				}
				if result.RowsAffected == 0 {
					var stored evolutionArtifactRecord
					if err := tx.Where("path = ?", path).Take(&stored).Error; err != nil {
						return fmt.Errorf("evolution artifact read existing %q: %w", path, err)
					}
					if stored.Digest != record.Digest || !bytes.Equal(stored.Data, data) {
						return fmt.Errorf("%w: artifact path %q already contains different data", ErrEvolutionDomain, path)
					}
				}
			}
			return nil
		}); err != nil {
			return fmt.Errorf("evolution artifact batch: %w", err)
		}
	}
	if w.files == nil {
		w.files = make(map[string][]byte)
	}
	for _, path := range paths {
		if _, exists := w.files[path]; !exists {
			w.order = append(w.order, path)
		}
		w.files[path] = items[path]
	}
	return nil
}

func (w *EvolutionBuildWorkspace) Read(path string) ([]byte, bool) {
	if w == nil {
		return nil, false
	}
	w.mu.RLock()
	defer w.mu.RUnlock()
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
	w.mu.RLock()
	defer w.mu.RUnlock()
	files := append([]string(nil), w.order...)
	sort.Strings(files)
	return files
}

func (w *EvolutionBuildWorkspace) SkillArtifactDigest(artifactRef string) (string, error) {
	if w == nil {
		return "", fmt.Errorf("%w: 构建工作区为空", ErrEvolutionDomain)
	}
	if !EvolutionBuildPathAllowed(artifactRef) || pathpkg.Clean(artifactRef) != artifactRef || pathpkg.Base(artifactRef) != "SKILL.md" {
		return "", fmt.Errorf("%w: skill 产物路径无效 %q", ErrEvolutionDomain, artifactRef)
	}
	w.mu.RLock()
	defer w.mu.RUnlock()
	return skillArtifactDigest(artifactRef, w.files)
}

func (w *EvolutionBuildWorkspace) SnapshotSkillCandidate(candidate EvolutionCandidate) (*EvolutionBuildWorkspace, error) {
	if w == nil {
		return nil, fmt.Errorf("%w: 构建工作区为空", ErrEvolutionDomain)
	}
	ref := candidate.ArtifactRef
	if !EvolutionBuildPathAllowed(ref) || pathpkg.Clean(ref) != ref || pathpkg.Base(ref) != "SKILL.md" {
		return nil, fmt.Errorf("%w: skill 产物路径无效 %q", ErrEvolutionDomain, ref)
	}
	w.mu.RLock()
	defer w.mu.RUnlock()
	digest, err := skillArtifactDigest(ref, w.files)
	if err != nil {
		return nil, err
	}
	if digest != candidate.ArtifactDigest {
		return nil, fmt.Errorf("%w: 候选 %s 产物摘要不匹配 got=%s want=%s", ErrEvolutionDomain, candidate.ID, digest, candidate.ArtifactDigest)
	}
	snapshot := NewEvolutionBuildWorkspace()
	snapshot.readonly = true
	prefix := pathpkg.Dir(ref) + "/"
	for name, data := range w.files {
		if strings.HasPrefix(name, prefix) {
			snapshot.files[name] = append([]byte(nil), data...)
			snapshot.order = append(snapshot.order, name)
		}
	}
	return snapshot, nil
}

func (w *EvolutionBuildWorkspace) SnapshotPluginCandidate(candidate EvolutionCandidate) (*EvolutionBuildWorkspace, error) {
	if w == nil {
		return nil, fmt.Errorf("%w: 构建工作区为空", ErrEvolutionDomain)
	}
	ref := candidate.ArtifactRef
	if candidate.TargetKind != EvolutionTargetKindPlugin || !EvolutionBuildPathAllowed(ref) || pathpkg.Clean(ref) != ref || pathpkg.Base(ref) != "manifest.json" || candidate.EntryPoint != "index.js" {
		return nil, fmt.Errorf("%w: plugin 候选产物路径或入口无效 %q", ErrEvolutionDomain, ref)
	}
	w.mu.RLock()
	defer w.mu.RUnlock()
	manifest, exists := w.files[ref]
	if !exists || len(bytes.TrimSpace(manifest)) == 0 {
		return nil, fmt.Errorf("%w: plugin 产物文件缺失或为空 %q", ErrEvolutionDomain, ref)
	}
	dir := pathpkg.Dir(ref) + "/"
	collected := make(map[string][]byte)
	for name, data := range w.files {
		if strings.HasPrefix(name, dir) {
			collected[strings.TrimPrefix(name, dir)] = append([]byte(nil), data...)
		}
	}
	entry, exists := collected[strings.TrimSpace(candidate.EntryPoint)]
	if !exists || len(bytes.TrimSpace(entry)) == 0 {
		return nil, fmt.Errorf("%w: plugin 入口文件缺失或为空 (%s)", ErrEvolutionDomain, candidate.EntryPoint)
	}
	digest, err := evolutionPluginArtifactDigest(manifest, entry, pluginExtraCandidateFiles(collected))
	if err != nil {
		return nil, err
	}
	if digest != candidate.ArtifactDigest {
		return nil, fmt.Errorf("%w: 候选 %s 产物摘要不匹配 got=%s want=%s", ErrEvolutionDomain, candidate.ID, digest, candidate.ArtifactDigest)
	}
	snapshot := NewEvolutionBuildWorkspace()
	snapshot.readonly = true
	for name, data := range w.files {
		if !strings.HasPrefix(name, dir) {
			continue
		}
		snapshot.files[name] = append([]byte(nil), data...)
		snapshot.order = append(snapshot.order, name)
	}
	return snapshot, nil
}

func pluginExtraCandidateFiles(files map[string][]byte) map[string][]byte {
	extra := make(map[string][]byte)
	for name, data := range files {
		if name == "manifest.json" || name == candidatePluginEntryPoint {
			continue
		}
		extra[name] = append([]byte(nil), data...)
	}
	return extra
}

const candidatePluginEntryPoint = "index.js"

func evolutionPluginArtifactDigest(manifest, entry []byte, extra map[string][]byte) (string, error) {
	if len(bytes.TrimSpace(manifest)) == 0 {
		return "", fmt.Errorf("%w: plugin manifest 为空", ErrEvolutionDomain)
	}
	if len(bytes.TrimSpace(entry)) == 0 {
		return "", fmt.Errorf("%w: plugin 入口为空", ErrEvolutionDomain)
	}
	envelope := struct {
		Manifest []byte            `json:"manifest"`
		Entry    []byte            `json:"entry"`
		Files    map[string][]byte `json:"files,omitempty"`
	}{Manifest: manifest, Entry: entry, Files: extra}
	encoded, err := json.Marshal(envelope)
	if err != nil {
		return "", fmt.Errorf("%w: encode plugin artifact: %w", ErrEvolutionDomain, err)
	}
	sum := sha256.Sum256(encoded)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

func skillArtifactDigest(artifactRef string, artifacts map[string][]byte) (string, error) {
	prefix := pathpkg.Dir(artifactRef) + "/"
	if data, ok := artifacts[artifactRef]; !ok || len(bytes.TrimSpace(data)) == 0 {
		return "", fmt.Errorf("%w: skill 产物文件缺失或为空 %q", ErrEvolutionDomain, artifactRef)
	}
	type artifactFile struct {
		Path string `json:"path"`
		Data []byte `json:"data"`
	}
	files := make([]artifactFile, 0)
	for name, data := range artifacts {
		if strings.HasPrefix(name, prefix) {
			files = append(files, artifactFile{Path: strings.TrimPrefix(name, prefix), Data: append([]byte(nil), data...)})
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	if len(files) == 0 {
		return "", fmt.Errorf("%w: skill 产物目录为空 %q", ErrEvolutionDomain, prefix)
	}
	encoded, err := json.Marshal(files)
	if err != nil {
		return "", fmt.Errorf("%w: encode skill artifacts: %w", ErrEvolutionDomain, err)
	}
	sum := sha256.Sum256(encoded)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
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

func parseSkillCandidateFiles(raw string) (map[string][]byte, error) {
	files := make(map[string][]byte)
	seen := make(map[string]bool)
	if strings.TrimSpace(raw) == "" {
		return files, nil
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	token, err := decoder.Token()
	if err != nil {
		return nil, fmt.Errorf("%w: decode skill files: %w", ErrEvolutionDomain, err)
	}
	if token != json.Delim('{') {
		return nil, fmt.Errorf("%w: skill files must be an object", ErrEvolutionDomain)
	}
	total := 0
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, fmt.Errorf("%w: decode skill file path: %w", ErrEvolutionDomain, err)
		}
		name, ok := token.(string)
		if !ok || name == "" || name == "." || name != strings.TrimSpace(name) || pathpkg.Clean(name) != name || pathpkg.IsAbs(name) || name == ".." || strings.HasPrefix(name, "../") || strings.ContainsAny(name, "\\:\x00\r\n\t") || strings.EqualFold(name, "SKILL.md") {
			return nil, fmt.Errorf("%w: invalid skill file path %q", ErrEvolutionDomain, name)
		}
		if seen[strings.ToLower(name)] {
			return nil, fmt.Errorf("%w: duplicate skill file path %q", ErrEvolutionDomain, name)
		}
		seen[strings.ToLower(name)] = true
		var encoded json.RawMessage
		if err := decoder.Decode(&encoded); err != nil {
			return nil, fmt.Errorf("%w: decode skill file %q: %w", ErrEvolutionDomain, name, err)
		}
		var content string
		if string(encoded) == "null" {
			return nil, fmt.Errorf("%w: skill file %q must be text", ErrEvolutionDomain, name)
		}
		if err := json.Unmarshal(encoded, &content); err != nil {
			return nil, fmt.Errorf("%w: decode skill file %q: %w", ErrEvolutionDomain, name, err)
		}
		total += len(content)
		if len(files) >= 63 || len(content) > 1<<20 || total > 8<<20 {
			return nil, fmt.Errorf("%w: skill files exceed size or count limits", ErrEvolutionDomain)
		}
		files[name] = []byte(content)
	}
	if _, err := decoder.Token(); err != nil {
		return nil, fmt.Errorf("%w: close skill files object: %w", ErrEvolutionDomain, err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			err = fmt.Errorf("multiple JSON values")
		}
		return nil, fmt.Errorf("%w: trailing skill files data: %w", ErrEvolutionDomain, err)
	}
	return files, nil
}

// ParseSkillCandidateFiles 解析并校验 skillFiles 的相对路径与大小上限。
func ParseSkillCandidateFiles(raw string) (map[string][]byte, error) {
	return parseSkillCandidateFiles(raw)
}

// ParsePluginCandidateFiles 解析并校验 pluginFiles 的相对路径与大小上限。
// manifest.json 与 index.js 由专用候选字段承载，不得出现在 pluginFiles 中。
func ParsePluginCandidateFiles(raw string) (map[string][]byte, error) {
	return parsePluginCandidateFiles(raw)
}

func parsePluginCandidateFiles(raw string) (map[string][]byte, error) {
	files := make(map[string][]byte)
	seen := make(map[string]bool)
	if strings.TrimSpace(raw) == "" {
		return files, nil
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	token, err := decoder.Token()
	if err != nil {
		return nil, fmt.Errorf("%w: decode plugin files: %w", ErrEvolutionDomain, err)
	}
	if token != json.Delim('{') {
		return nil, fmt.Errorf("%w: plugin files must be an object", ErrEvolutionDomain)
	}
	total := 0
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, fmt.Errorf("%w: decode plugin file path: %w", ErrEvolutionDomain, err)
		}
		name, ok := token.(string)
		if !ok || name == "" || name == "." || name != strings.TrimSpace(name) || pathpkg.Clean(name) != name || pathpkg.IsAbs(name) || name == ".." || strings.HasPrefix(name, "../") || strings.ContainsAny(name, "\\:\x00\r\n\t") {
			return nil, fmt.Errorf("%w: invalid plugin file path %q", ErrEvolutionDomain, name)
		}
		if strings.EqualFold(name, "manifest.json") || strings.EqualFold(name, "index.js") {
			return nil, fmt.Errorf("%w: plugin file path %q is reserved for the dedicated candidate field", ErrEvolutionDomain, name)
		}
		if seen[strings.ToLower(name)] {
			return nil, fmt.Errorf("%w: duplicate plugin file path %q", ErrEvolutionDomain, name)
		}
		seen[strings.ToLower(name)] = true
		var encoded json.RawMessage
		if err := decoder.Decode(&encoded); err != nil {
			return nil, fmt.Errorf("%w: decode plugin file %q: %w", ErrEvolutionDomain, name, err)
		}
		var content string
		if string(encoded) == "null" {
			return nil, fmt.Errorf("%w: plugin file %q must be text", ErrEvolutionDomain, name)
		}
		if err := json.Unmarshal(encoded, &content); err != nil {
			return nil, fmt.Errorf("%w: decode plugin file %q: %w", ErrEvolutionDomain, name, err)
		}
		total += len(content)
		if len(files) >= 63 || len(content) > 1<<20 || total > 8<<20 {
			return nil, fmt.Errorf("%w: plugin files exceed size or count limits", ErrEvolutionDomain)
		}
		files[name] = []byte(content)
	}
	if _, err := decoder.Token(); err != nil {
		return nil, fmt.Errorf("%w: close plugin files object: %w", ErrEvolutionDomain, err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			err = fmt.Errorf("multiple JSON values")
		}
		return nil, fmt.Errorf("%w: trailing plugin files data: %w", ErrEvolutionDomain, err)
	}
	return files, nil
}

func evolutionBuildArtifact(kind string, proposal EvolutionProposal, snapshot CandidateSnapshot, hash string) (entryPoint string, contractVersion string, files map[string][]byte, mainPath string, err error) {
	prefix := EvolutionBuildArtifactsPrefix + kind + "/" + strings.TrimPrefix(hash, EvolutionSnapshotHashPrefix)
	files = make(map[string][]byte)
	switch kind {
	case EvolutionTargetKindStrategy:
		schema, known := LookupStrategyTargetSchema(snapshot.Target)
		if !known {
			return "", "", nil, "", fmt.Errorf("%w: 策略目标 %q 未登记专属 schema，拒绝回落为通用检索策略", ErrEvolutionDomain, snapshot.Target)
		}
		payload := strategyPayloadWithoutMeta(snapshot.Payload)
		switch schema.Kind {
		case StrategySchemaKindToolRanking:
			if err := ValidateStrategyPayloadAgainstSchema(schema, payload); err != nil {
				return "", "", nil, "", err
			}
			spec, err := NewToolRankingCandidateConfig(snapshot, hash)
			if err != nil {
				return "", "", nil, "", err
			}
			raw, err := json.Marshal(spec)
			if err != nil {
				return "", "", nil, "", fmt.Errorf("%w: encode tool ranking candidate: %w", ErrEvolutionDomain, err)
			}
			mainPath = prefix + ".json"
			files[mainPath] = append(raw, '\n')
			return "tool-ranking.json", ToolRankingContractVersion, files, mainPath, nil
		case StrategySchemaKindRetrieval:
			normalizedPayload, err := NormalizeStrategyPayload(schema, payload)
			if err != nil {
				return "", "", nil, "", err
			}
			vecW, err := strconv.ParseFloat(normalizedPayload["vectorWeight"], 64)
			if err != nil {
				return "", "", nil, "", fmt.Errorf("%w: parse vectorWeight: %v", ErrEvolutionDomain, err)
			}
			kwW, err := strconv.ParseFloat(normalizedPayload["keywordWeight"], 64)
			if err != nil {
				return "", "", nil, "", fmt.Errorf("%w: parse keywordWeight: %v", ErrEvolutionDomain, err)
			}
			recW, err := strconv.ParseFloat(normalizedPayload["recencyWeight"], 64)
			if err != nil {
				return "", "", nil, "", fmt.Errorf("%w: parse recencyWeight: %v", ErrEvolutionDomain, err)
			}
			topK, err := strconv.Atoi(normalizedPayload["topK"])
			if err != nil {
				return "", "", nil, "", fmt.Errorf("%w: parse topK: %v", ErrEvolutionDomain, err)
			}
			spec := StrategyCandidateConfig{
				Target:          snapshot.Target,
				Version:         snapshot.Revision,
				ContractVersion: schema.ContractVersion,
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
			return "strategy.json", schema.ContractVersion, files, mainPath, nil
		default:
			raw, err := BuildStrategyTargetArtifact(schema, snapshot, hash)
			if err != nil {
				return "", "", nil, "", err
			}
			mainPath = prefix + ".json"
			files[mainPath] = raw
			return "strategy.json", schema.ContractVersion, files, mainPath, nil
		}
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
		parsed, err := agent_skill.NewSkillParser().Parse([]byte(skillMD))
		if err != nil {
			return "", "", nil, "", fmt.Errorf("%w: parse skill candidate: %w", ErrEvolutionDomain, err)
		}
		candidateFiles, err := parseSkillCandidateFiles(snapshot.Payload["skillFiles"])
		if err != nil {
			return "", "", nil, "", err
		}
		if entry, exists := parsed.Fields["entry"]; exists {
			entryName, ok := entry.(string)
			content, found := candidateFiles[entryName]
			if !ok || !found || len(bytes.TrimSpace(content)) == 0 {
				return "", "", nil, "", fmt.Errorf("%w: skill declared entry %v missing or empty", ErrEvolutionDomain, entry)
			}
		}
		for name, content := range candidateFiles {
			files[prefix+"/"+name] = content
		}
		mainPath = prefix + "/SKILL.md"
		files[mainPath] = []byte(skillMD)
		return "SKILL.md", "skill-v1", files, mainPath, nil
	case EvolutionTargetKindPlugin:
		manifestRaw := strings.TrimSpace(evolutionSnapshotPayloadValue(snapshot.Payload, "manifestJson"))
		entryCode := strings.TrimSpace(evolutionSnapshotPayloadValue(snapshot.Payload, "entryCode"))
		if manifestRaw == "" {
			return "", "", nil, "", fmt.Errorf("%w: plugin 候选缺少 manifest.json", ErrEvolutionDomain)
		}
		manifest, parseErr := plugincontract.Parse([]byte(manifestRaw))
		if parseErr != nil {
			return "", "", nil, "", fmt.Errorf("%w: plugin manifest.json 非法: %w", ErrEvolutionDomain, parseErr)
		}
		if report := manifest.Validate(); report.HasErrors() {
			return "", "", nil, "", fmt.Errorf("%w: plugin manifest.json 校验失败: %+v", ErrEvolutionDomain, report.Issues)
		}
		if entryCode == "" {
			return "", "", nil, "", fmt.Errorf("%w: plugin 候选缺少入口源码", ErrEvolutionDomain)
		}
		pluginFiles, parseErr := ParsePluginCandidateFiles(snapshot.Payload["pluginFiles"])
		if parseErr != nil {
			return "", "", nil, "", parseErr
		}
		entries := make(map[string]bool, len(pluginFiles)+1)
		entries["index.js"] = true
		for name := range pluginFiles {
			entries[name] = true
		}
		javascriptModules := 0
		for _, module := range manifest.Modules {
			if module.Runtime == nil || module.EffectiveType() == "data_only" {
				continue
			}
			if module.EffectiveType() != "javascript" {
				return "", "", nil, "", fmt.Errorf("%w: plugin 模块 %s 运行时 %q 不受当前候选源码支持", ErrEvolutionDomain, module.ID, module.Runtime.Adapter)
			}
			entry := strings.TrimSpace(module.Runtime.Entry)
			if entry == "" {
				entry = "index.js"
			}
			if pathpkg.Clean(entry) != entry || !entries[entry] {
				return "", "", nil, "", fmt.Errorf("%w: plugin 模块 %s 入口 %q 不在候选源码中", ErrEvolutionDomain, module.ID, module.Runtime.Entry)
			}
			javascriptModules++
		}
		if javascriptModules == 0 {
			return "", "", nil, "", fmt.Errorf("%w: plugin 候选没有可执行的 JavaScript 模块", ErrEvolutionDomain)
		}
		mainPath = prefix + "/manifest.json"
		files[mainPath] = []byte(manifestRaw + "\n")
		files[prefix+"/index.js"] = []byte(entryCode)
		for name, content := range pluginFiles {
			files[prefix+"/"+name] = content
		}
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
	var actualDigest string
	var err error
	switch cand.TargetKind {
	case EvolutionTargetKindSkill:
		actualDigest, err = ws.SkillArtifactDigest(cand.ArtifactRef)
	case EvolutionTargetKindPlugin:
		var entry []byte
		var extra map[string][]byte
		entry, extra, err = collectPluginCandidateFiles(ws, cand.ArtifactRef, cand.EntryPoint)
		if err == nil {
			actualDigest, err = evolutionPluginArtifactDigest(data, entry, extra)
		}
	default:
		actualDigest, err = evolutionArtifactDigest(data)
	}
	if err != nil {
		return err
	}
	if actualDigest != cand.ArtifactDigest {
		return fmt.Errorf("%w: 候选 %s 产物摘要不匹配 got=%s want=%s", ErrEvolutionDomain, cand.ID, actualDigest, cand.ArtifactDigest)
	}
	return nil
}

// pluginFilesUnderDir 把候选产物映射收敛到 artifactRef 所在目录的相对路径视图。
func pluginFilesUnderDir(files map[string][]byte, artifactRef string) map[string][]byte {
	prefix := pathpkg.Dir(artifactRef) + "/"
	out := make(map[string][]byte)
	for name, data := range files {
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		out[strings.TrimPrefix(name, prefix)] = append([]byte(nil), data...)
	}
	return out
}

// collectPluginCandidateFiles 汇总插件候选目录下的入口与附加源码，用于摘要绑定。
// 摘要必须覆盖 manifest、入口和全部附加文件，避免多文件产物被部分篡改。
func collectPluginCandidateFiles(ws *EvolutionBuildWorkspace, artifactRef, entryPoint string) ([]byte, map[string][]byte, error) {
	if ws == nil {
		return nil, nil, fmt.Errorf("%w: 构建工作区为空", ErrEvolutionDomain)
	}
	if pathpkg.Base(artifactRef) != "manifest.json" || strings.TrimSpace(entryPoint) != candidatePluginEntryPoint {
		return nil, nil, fmt.Errorf("%w: plugin 产物路径或入口无效", ErrEvolutionDomain)
	}
	entryRef := pathpkg.Join(pathpkg.Dir(artifactRef), candidatePluginEntryPoint)
	entry, ok := ws.Read(entryRef)
	if !ok || len(bytes.TrimSpace(entry)) == 0 {
		return nil, nil, fmt.Errorf("%w: plugin 入口文件缺失或为空 (%s)", ErrEvolutionDomain, entryRef)
	}
	prefix := pathpkg.Dir(artifactRef) + "/"
	files := make(map[string][]byte)
	for _, name := range ws.Files() {
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		data, ok := ws.Read(name)
		if !ok {
			continue
		}
		files[strings.TrimPrefix(name, prefix)] = append([]byte(nil), data...)
	}
	return entry, pluginExtraCandidateFiles(files), nil
}

func evolutionArtifactDigest(data []byte) (string, error) {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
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
	if err := b.workspace.WriteBatch(files); err != nil {
		return EvolutionCandidate{}, err
	}
	var digest string
	switch b.kind {
	case EvolutionTargetKindSkill:
		digest, err = skillArtifactDigest(mainPath, files)
	case EvolutionTargetKindPlugin:
		digest, err = evolutionPluginArtifactDigest(files[mainPath], files[pathpkg.Join(pathpkg.Dir(mainPath), entryPoint)], pluginExtraCandidateFiles(pluginFilesUnderDir(files, mainPath)))
	default:
		digest, err = evolutionArtifactDigest(files[mainPath])
	}
	if err != nil {
		return EvolutionCandidate{}, err
	}
	candidate, err := EvolutionCandidateFromSnapshot(proposal.ID, normalized, time.Now())
	if err != nil {
		return EvolutionCandidate{}, err
	}
	candidate.GoalID = proposal.GoalID
	candidate.TargetKind = b.kind
	candidate.TargetID = normalized.Target
	candidate.ArtifactRef = mainPath
	candidate.ArtifactDigest = digest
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
