package acquisition

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/u-ai/backend/internal/extension/kernel/agent_skill"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
)

var (
	ErrCandidatePackageInvalid      = errors.New("acquisition: candidate package invalid")
	ErrCandidatePackageEntryMissing = errors.New("acquisition: candidate package entry missing")
	ErrCandidatePackageFrontmatter  = errors.New("acquisition: candidate package frontmatter invalid")
	ErrCandidatePackageDependency   = errors.New("acquisition: candidate package dependency lock invalid")
	ErrCandidatePackageDigest       = errors.New("acquisition: candidate package digest unavailable")
)

const (
	candidatePackageDigestDomain = "amitia.candidate-package.v1"
	candidatePackageSkillEntry   = "SKILL.md"
	maxCandidatePackageName      = 128
	maxCandidatePackageVersion   = 64
	maxCandidatePackageFiles     = 4096
)

// CandidatePackage 是插件/Skill 候选在发布前的不可变内容快照。摘要覆盖
// manifest、入口代码、依赖锁与全部包内文件，因此单独修改 entryCode 或依赖
// 都会改变摘要与后续审批/签名绑定。Files 的键是规范化后的相对路径。
type CandidatePackage struct {
	Namespace      string
	Name           string
	Version        string
	CapabilityID   capability.CapabilityID
	Manifest       json.RawMessage
	Files          map[string][]byte
	EntryRef       string
	DependencyLock json.RawMessage
}

// NewCandidatePackage 构造候选包并执行完整校验链：身份、文件路径、入口、
// SKILL.md frontmatter、依赖锁。任一失败都返回带 %w 原因的错误，不产生半成品包。
func NewCandidatePackage(namespace, name, version string, capabilityID capability.CapabilityID, manifest json.RawMessage, files map[string][]byte, entryRef string, dependencyLock json.RawMessage) (*CandidatePackage, error) {
	pkg := &CandidatePackage{
		Namespace:      strings.TrimSpace(namespace),
		Name:           strings.TrimSpace(name),
		Version:        strings.TrimSpace(version),
		CapabilityID:   capability.CapabilityID(strings.TrimSpace(string(capabilityID))),
		Manifest:       append(json.RawMessage(nil), manifest...),
		Files:          make(map[string][]byte, len(files)),
		EntryRef:       strings.TrimSpace(entryRef),
		DependencyLock: append(json.RawMessage(nil), dependencyLock...),
	}
	for rawPath, content := range files {
		cleaned := normalizeWorkspaceSkillPath(rawPath)
		if cleaned == "" {
			return nil, fmt.Errorf("%w: file path %q is invalid", ErrCandidatePackageInvalid, rawPath)
		}
		if _, exists := pkg.Files[cleaned]; exists {
			return nil, fmt.Errorf("%w: duplicate file path %q", ErrCandidatePackageInvalid, cleaned)
		}
		pkg.Files[cleaned] = append([]byte(nil), content...)
	}
	if err := pkg.Validate(); err != nil {
		return nil, err
	}
	return pkg, nil
}

// Clone 返回深拷贝，保证调用方无法在签名后篡改已 stage 的包内容。
func (p *CandidatePackage) Clone() *CandidatePackage {
	if p == nil {
		return nil
	}
	cloned := &CandidatePackage{
		Namespace:      p.Namespace,
		Name:           p.Name,
		Version:        p.Version,
		CapabilityID:   p.CapabilityID,
		Manifest:       append(json.RawMessage(nil), p.Manifest...),
		Files:          make(map[string][]byte, len(p.Files)),
		EntryRef:       p.EntryRef,
		DependencyLock: append(json.RawMessage(nil), p.DependencyLock...),
	}
	for path, content := range p.Files {
		cloned.Files[path] = append([]byte(nil), content...)
	}
	return cloned
}

// Validate 依序校验文件集合、SKILL.md frontmatter、代码入口与锁定依赖。
func (p *CandidatePackage) Validate() error {
	if p == nil {
		return fmt.Errorf("%w: package is nil", ErrCandidatePackageInvalid)
	}
	if !artifactNamePattern.MatchString(p.Namespace) {
		return fmt.Errorf("%w: namespace=%q", ErrCandidatePackageInvalid, p.Namespace)
	}
	if p.Name == "" || len(p.Name) > maxCandidatePackageName || strings.ContainsAny(p.Name, " \t\r\n") {
		return fmt.Errorf("%w: name=%q", ErrCandidatePackageInvalid, p.Name)
	}
	if p.Version == "" || len(p.Version) > maxCandidatePackageVersion || strings.ContainsAny(p.Version, " \t\r\n") {
		return fmt.Errorf("%w: version=%q", ErrCandidatePackageInvalid, p.Version)
	}
	if strings.TrimSpace(string(p.CapabilityID)) == "" {
		return fmt.Errorf("%w: capabilityId is required", ErrCandidatePackageInvalid)
	}
	if len(strings.TrimSpace(string(p.Manifest))) == 0 {
		return fmt.Errorf("%w: manifest is required", ErrCandidatePackageInvalid)
	}
	var manifestDoc any
	if err := json.Unmarshal(p.Manifest, &manifestDoc); err != nil {
		return fmt.Errorf("%w: manifest is not valid JSON: %w", ErrCandidatePackageInvalid, err)
	}
	if len(p.Files) == 0 {
		return fmt.Errorf("%w: package has no files", ErrCandidatePackageInvalid)
	}
	if len(p.Files) > maxCandidatePackageFiles {
		return fmt.Errorf("%w: package has %d files, limit is %d", ErrCandidatePackageInvalid, len(p.Files), maxCandidatePackageFiles)
	}
	for cleaned := range p.Files {
		if normalizeWorkspaceSkillPath(cleaned) == "" {
			return fmt.Errorf("%w: file path %q is invalid", ErrCandidatePackageInvalid, cleaned)
		}
	}
	if err := p.validateFrontmatter(); err != nil {
		return err
	}
	entryCode, err := p.entryCode()
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(entryCode))) == 0 {
		return fmt.Errorf("%w: entry=%s is empty", ErrCandidatePackageEntryMissing, p.EntryRef)
	}
	if err := ValidateDependencyLock(p.DependencyLock); err != nil {
		return err
	}
	return nil
}

func (p *CandidatePackage) validateFrontmatter() error {
	entry := ""
	for cleaned := range p.Files {
		if path.Base(cleaned) == candidatePackageSkillEntry {
			if entry == "" || len(cleaned) < len(entry) {
				entry = cleaned
			}
		}
	}
	if entry == "" {
		return nil
	}
	raw, ok := p.Files[entry]
	if !ok {
		return fmt.Errorf("%w: %s missing", ErrCandidatePackageFrontmatter, entry)
	}
	parsed, err := agent_skill.NewSkillParser().Parse(raw)
	if err != nil {
		return fmt.Errorf("%w: parse %s: %w", ErrCandidatePackageFrontmatter, entry, err)
	}
	name := strings.TrimSpace(fmt.Sprint(parsed.Fields["name"]))
	if name != p.Name {
		return fmt.Errorf("%w: %s name=%q package=%q", ErrCandidatePackageFrontmatter, entry, name, p.Name)
	}
	version := ""
	if metadata, ok := parsed.Fields["metadata"].(map[string]any); ok {
		version = strings.TrimSpace(fmt.Sprint(metadata["version"]))
	}
	if version == "" {
		return fmt.Errorf("%w: %s metadata.version is required", ErrCandidatePackageFrontmatter, entry)
	}
	if version != p.Version {
		return fmt.Errorf("%w: %s metadata.version=%q package=%q", ErrCandidatePackageFrontmatter, entry, version, p.Version)
	}
	return nil
}

func (p *CandidatePackage) entryCode() ([]byte, error) {
	entry := strings.TrimSpace(p.EntryRef)
	if entry == "" {
		return nil, fmt.Errorf("%w: entry ref is required", ErrCandidatePackageEntryMissing)
	}
	cleaned := normalizeWorkspaceSkillPath(entry)
	if cleaned == "" {
		return nil, fmt.Errorf("%w: entry ref %q is invalid", ErrCandidatePackageEntryMissing, entry)
	}
	code, ok := p.Files[cleaned]
	if !ok {
		return nil, fmt.Errorf("%w: entry=%s not found in package files", ErrCandidatePackageEntryMissing, cleaned)
	}
	return code, nil
}

// Digest 计算覆盖身份、manifest、入口、依赖锁与全部文件的规范摘要。
func (p *CandidatePackage) Digest() (string, error) {
	if p == nil {
		return "", fmt.Errorf("%w: package is nil", ErrCandidatePackageDigest)
	}
	if err := p.Validate(); err != nil {
		return "", err
	}
	entryCode, err := p.entryCode()
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	writeString := func(value string) {
		var size [8]byte
		binary.BigEndian.PutUint64(size[:], uint64(len(value)))
		hash.Write(size[:])
		hash.Write([]byte(value))
	}
	writeBytes := func(value []byte) {
		var size [8]byte
		binary.BigEndian.PutUint64(size[:], uint64(len(value)))
		hash.Write(size[:])
		hash.Write(value)
	}
	writeString(candidatePackageDigestDomain)
	writeString(p.Namespace)
	writeString(p.Name)
	writeString(p.Version)
	writeString(string(p.CapabilityID))
	writeBytes(p.Manifest)
	writeString(p.EntryRef)
	writeBytes(entryCode)
	writeBytes(p.DependencyLock)
	paths := make([]string, 0, len(p.Files))
	for path := range p.Files {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		writeString(path)
		sum := sha256.Sum256(p.Files[path])
		hash.Write(sum[:])
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// ArtifactIdentity 把完整包摘要绑定到发布身份；签名与审批均以此为准。
func (p *CandidatePackage) ArtifactIdentity() (ArtifactIdentity, error) {
	digest, err := p.Digest()
	if err != nil {
		return ArtifactIdentity{}, err
	}
	return ArtifactIdentity{
		Namespace:    p.Namespace,
		Name:         p.Name,
		Version:      p.Version,
		ArtifactHash: digest,
	}, nil
}

// ValidateDependencyLock 要求依赖锁存在时必须是「精确版本」映射：拒绝通配符、
// latest 与区间操作符，避免未锁定的依赖随时间漂移。
func ValidateDependencyLock(raw json.RawMessage) error {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	decoded := map[string]any{}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return fmt.Errorf("%w: dependency lock is not a JSON object: %w", ErrCandidatePackageDependency, err)
	}
	if len(decoded) == 0 {
		return nil
	}
	names := make([]string, 0, len(decoded))
	for name := range decoded {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if strings.TrimSpace(name) == "" {
			return fmt.Errorf("%w: dependency name is empty", ErrCandidatePackageDependency)
		}
		version := strings.TrimSpace(fmt.Sprint(decoded[name]))
		if version == "" || version == "nil" {
			return fmt.Errorf("%w: dependency %s has no version", ErrCandidatePackageDependency, name)
		}
		if strings.ContainsAny(version, " \t\r\n") {
			return fmt.Errorf("%w: dependency %s version=%q is not exact", ErrCandidatePackageDependency, name, version)
		}
		if strings.ContainsAny(version, "*^xX~><=|") {
			return fmt.Errorf("%w: dependency %s version=%q is not pinned", ErrCandidatePackageDependency, name, version)
		}
		switch strings.ToLower(version) {
		case "latest", "next", "any", "stable", "":
			return fmt.Errorf("%w: dependency %s version=%q is not pinned", ErrCandidatePackageDependency, name, version)
		}
	}
	return nil
}
