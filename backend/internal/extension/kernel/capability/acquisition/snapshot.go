package acquisition

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
)

var (
	ErrPackageSnapshotInvalid     = errors.New("acquisition: package snapshot invalid")
	ErrPackageSnapshotNotFound    = errors.New("acquisition: package snapshot not found")
	ErrPackageSnapshotConflict    = errors.New("acquisition: package snapshot conflicts with existing state")
	ErrPackageSnapshotNotHidden   = errors.New("acquisition: package snapshot is not hidden")
	ErrPackageSnapshotNoRollback  = errors.New("acquisition: package snapshot has no rollback point")
	ErrPackageSnapshotPersistence = errors.New("acquisition: package snapshot persistence failed")
)

// PackageSnapshotState 描述候选包在消费者侧的可见状态：hidden 仅评审可见，
// active 为当前生效版本，rollback 为可恢复的真实快照。
type PackageSnapshotState string

const (
	PackageSnapshotStateHidden   PackageSnapshotState = "hidden"
	PackageSnapshotStateActive   PackageSnapshotState = "active"
	PackageSnapshotStateRollback PackageSnapshotState = "rollback"
)

const PackageSnapshotSetVersion = 1

// PackageSnapshot 保存已 stage 的真实包内容（含文件体），回滚直接复用该内容，
// 绝不重新构建或重新下载。
type PackageSnapshot struct {
	Key               string               `json:"key"`
	Namespace         string               `json:"namespace"`
	Name              string               `json:"name"`
	Version           string               `json:"version"`
	CapabilityID      string               `json:"capabilityId,omitempty"`
	State             PackageSnapshotState `json:"state"`
	Digest            string               `json:"digest"`
	Signature         ReleaseSignature     `json:"signature"`
	Revision          uint64               `json:"revision"`
	Manifest          json.RawMessage      `json:"manifest,omitempty"`
	EntryRef          string               `json:"entryRef,omitempty"`
	DependencyLock    json.RawMessage      `json:"dependencyLock,omitempty"`
	Files             map[string][]byte    `json:"files"`
	CapturedAt        time.Time            `json:"capturedAt"`
	PromotedAt        time.Time            `json:"promotedAt,omitempty"`
	RollbackSourceKey string               `json:"rollbackSourceKey,omitempty"`
}

// MarshalJSON 以 base64 保存 manifest 与依赖锁的原始字节：encoding/json 默认
// 会压缩内嵌 RawMessage 的空白，导致重启重算摘要与原始摘要不一致。
func (s PackageSnapshot) MarshalJSON() ([]byte, error) {
	type snapshotJSON struct {
		Key               string               `json:"key"`
		Namespace         string               `json:"namespace"`
		Name              string               `json:"name"`
		Version           string               `json:"version"`
		CapabilityID      string               `json:"capabilityId,omitempty"`
		State             PackageSnapshotState `json:"state"`
		Digest            string               `json:"digest"`
		Signature         ReleaseSignature     `json:"signature"`
		Revision          uint64               `json:"revision"`
		ManifestBase64    string               `json:"manifestB64,omitempty"`
		EntryRef          string               `json:"entryRef,omitempty"`
		DependencyLockB64 string               `json:"dependencyLockB64,omitempty"`
		Files             map[string][]byte    `json:"files"`
		CapturedAt        time.Time            `json:"capturedAt"`
		PromotedAt        time.Time            `json:"promotedAt,omitempty"`
		RollbackSourceKey string               `json:"rollbackSourceKey,omitempty"`
	}
	return json.Marshal(snapshotJSON{
		Key:               s.Key,
		Namespace:         s.Namespace,
		Name:              s.Name,
		Version:           s.Version,
		CapabilityID:      s.CapabilityID,
		State:             s.State,
		Digest:            s.Digest,
		Signature:         s.Signature,
		Revision:          s.Revision,
		ManifestBase64:    encodeBase64(s.Manifest),
		EntryRef:          s.EntryRef,
		DependencyLockB64: encodeBase64(s.DependencyLock),
		Files:             s.Files,
		CapturedAt:        s.CapturedAt,
		PromotedAt:        s.PromotedAt,
		RollbackSourceKey: s.RollbackSourceKey,
	})
}

func (s *PackageSnapshot) UnmarshalJSON(data []byte) error {
	type snapshotJSON struct {
		Key               string               `json:"key"`
		Namespace         string               `json:"namespace"`
		Name              string               `json:"name"`
		Version           string               `json:"version"`
		CapabilityID      string               `json:"capabilityId,omitempty"`
		State             PackageSnapshotState `json:"state"`
		Digest            string               `json:"digest"`
		Signature         ReleaseSignature     `json:"signature"`
		Revision          uint64               `json:"revision"`
		ManifestBase64    string               `json:"manifestB64,omitempty"`
		EntryRef          string               `json:"entryRef,omitempty"`
		DependencyLockB64 string               `json:"dependencyLockB64,omitempty"`
		Files             map[string][]byte    `json:"files"`
		CapturedAt        time.Time            `json:"capturedAt"`
		PromotedAt        time.Time            `json:"promotedAt,omitempty"`
		RollbackSourceKey string               `json:"rollbackSourceKey,omitempty"`
	}
	var decoded snapshotJSON
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	manifest, err := decodeBase64(decoded.ManifestBase64)
	if err != nil {
		return err
	}
	lock, err := decodeBase64(decoded.DependencyLockB64)
	if err != nil {
		return err
	}
	s.Key = decoded.Key
	s.Namespace = decoded.Namespace
	s.Name = decoded.Name
	s.Version = decoded.Version
	s.CapabilityID = decoded.CapabilityID
	s.State = decoded.State
	s.Digest = decoded.Digest
	s.Signature = decoded.Signature
	s.Revision = decoded.Revision
	s.Manifest = manifest
	s.EntryRef = decoded.EntryRef
	s.DependencyLock = lock
	s.Files = decoded.Files
	s.CapturedAt = decoded.CapturedAt
	s.PromotedAt = decoded.PromotedAt
	s.RollbackSourceKey = decoded.RollbackSourceKey
	return nil
}

func encodeBase64(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}
	return base64.StdEncoding.EncodeToString(raw)
}

func decodeBase64(encoded string) ([]byte, error) {
	if encoded == "" {
		return nil, nil
	}
	return base64.StdEncoding.DecodeString(encoded)
}

// PackageSnapshotSet 是快照存储的持久化形态；版本字段保证旧结构无法静默载入。
type PackageSnapshotSet struct {
	Version   int                        `json:"version"`
	SavedAt   time.Time                  `json:"savedAt"`
	Snapshots map[string]PackageSnapshot `json:"snapshots"`
}

type PackageSnapshotPersistence interface {
	Load(ctx context.Context) (PackageSnapshotSet, error)
	Save(ctx context.Context, set PackageSnapshotSet) error
}

// PackageSnapshotStore 以单锁串行化 hidden staging、promote 与 rollback：
// 任一持久化失败都会回滚内存改动，旧 active 不会被半成品覆盖。
type PackageSnapshotStore struct {
	mu          sync.Mutex
	snapshots   map[string]PackageSnapshot
	revision    uint64
	persistence PackageSnapshotPersistence
	now         func() time.Time
}

func NewPackageSnapshotStore(persistence PackageSnapshotPersistence) *PackageSnapshotStore {
	return &PackageSnapshotStore{
		snapshots:   make(map[string]PackageSnapshot),
		persistence: persistence,
		now:         time.Now,
	}
}

func candidatePackageKey(namespace, name, version string) string {
	return namespace + "/" + name + "@" + version
}

// Stage 原子地把通过校验与签名核对的候选包写入 hidden staging。同一版本已存在
// hidden 且摘要一致时幂等返回；与 active/rollback 冲突时拒绝，绝不覆盖旧状态。
func (s *PackageSnapshotStore) Stage(ctx context.Context, pkg *CandidatePackage, signature ReleaseSignature, verify ReleaseSignatureVerifier) (PackageSnapshot, error) {
	if s == nil {
		return PackageSnapshot{}, fmt.Errorf("%w: store is nil", ErrPackageSnapshotInvalid)
	}
	if pkg == nil {
		return PackageSnapshot{}, fmt.Errorf("%w: package is nil", ErrPackageSnapshotInvalid)
	}
	digest, err := pkg.Digest()
	if err != nil {
		return PackageSnapshot{}, err
	}
	identity := ArtifactIdentity{Namespace: pkg.Namespace, Name: pkg.Name, Version: pkg.Version, ArtifactHash: digest}
	if strings.TrimSpace(signature.KeyID) == "" || len(signature.Signature) == 0 {
		return PackageSnapshot{}, fmt.Errorf("%w: artifact=%s", ErrReleaseUnsigned, releaseKey(identity))
	}
	if len(signature.Signature) != ed25519.SignatureSize {
		return PackageSnapshot{}, fmt.Errorf("%w: artifact=%s key=%s", ErrReleaseSignature, releaseKey(identity), signature.KeyID)
	}
	if verify != nil {
		if err := verify(identity, signature); err != nil {
			return PackageSnapshot{}, err
		}
	} else if signature.Digest != identity.IdentityDigest() {
		return PackageSnapshot{}, fmt.Errorf("%w: artifact=%s signed=%s expected=%s", ErrReleaseDigestMismatch, releaseKey(identity), signature.Digest, identity.IdentityDigest())
	}

	key := candidatePackageKey(pkg.Namespace, pkg.Name, pkg.Version)
	s.mu.Lock()
	defer s.mu.Unlock()
	if existing, found := s.snapshots[key]; found {
		if existing.Digest == digest && existing.State == PackageSnapshotStateHidden {
			return clonePackageSnapshot(existing), nil
		}
		return PackageSnapshot{}, fmt.Errorf("%w: artifact=%s state=%s digest=%s incoming=%s", ErrPackageSnapshotConflict, key, existing.State, existing.Digest, digest)
	}
	staged := PackageSnapshot{
		Key:            key,
		Namespace:      pkg.Namespace,
		Name:           pkg.Name,
		Version:        pkg.Version,
		CapabilityID:   string(pkg.CapabilityID),
		State:          PackageSnapshotStateHidden,
		Digest:         digest,
		Signature:      signature,
		Revision:       s.revision + 1,
		Manifest:       append(json.RawMessage(nil), pkg.Manifest...),
		EntryRef:       pkg.EntryRef,
		DependencyLock: append(json.RawMessage(nil), pkg.DependencyLock...),
		Files:          clonePackageFiles(pkg.Files),
		CapturedAt:     s.now().UTC(),
	}
	s.snapshots[key] = staged
	s.revision = staged.Revision
	if err := s.persistLocked(ctx); err != nil {
		delete(s.snapshots, key)
		s.revision = staged.Revision - 1
		return PackageSnapshot{}, err
	}
	return clonePackageSnapshot(staged), nil
}

// Promote 把 hidden 快照原子提升为 active：旧 active 被降级为 rollback 快照
// （保留其真实内容），更早的 rollback 点被丢弃。只有 hidden 能被提升。
func (s *PackageSnapshotStore) Promote(ctx context.Context, key string) (PackageSnapshot, error) {
	if s == nil {
		return PackageSnapshot{}, fmt.Errorf("%w: store is nil", ErrPackageSnapshotInvalid)
	}
	trimmed := strings.TrimSpace(key)
	s.mu.Lock()
	defer s.mu.Unlock()
	target, found := s.snapshots[trimmed]
	if !found {
		return PackageSnapshot{}, fmt.Errorf("%w: artifact=%s", ErrPackageSnapshotNotFound, trimmed)
	}
	if target.State != PackageSnapshotStateHidden {
		return PackageSnapshot{}, fmt.Errorf("%w: artifact=%s state=%s", ErrPackageSnapshotNotHidden, trimmed, target.State)
	}
	previousKey := ""
	for candidateKey, snapshot := range s.snapshots {
		if candidateKey == trimmed || snapshot.State != PackageSnapshotStateActive {
			continue
		}
		if snapshot.Namespace == target.Namespace && snapshot.Name == target.Name {
			previousKey = candidateKey
			break
		}
	}
	backup := clonePackageSnapshotMap(s.snapshots)
	revisionBackup := s.revision
	if previousKey != "" {
		previous := s.snapshots[previousKey]
		previous.State = PackageSnapshotStateRollback
		previous.RollbackSourceKey = trimmed
		previous.PromotedAt = time.Time{}
		previous.Revision = s.revision + 1
		s.snapshots[previousKey] = previous
		s.revision = previous.Revision
	}
	for candidateKey, snapshot := range s.snapshots {
		if snapshot.State != PackageSnapshotStateRollback || candidateKey == previousKey {
			continue
		}
		if snapshot.Namespace == target.Namespace && snapshot.Name == target.Name {
			delete(s.snapshots, candidateKey)
		}
	}
	target.State = PackageSnapshotStateActive
	target.PromotedAt = s.now().UTC()
	target.RollbackSourceKey = ""
	target.Revision = s.revision + 1
	s.snapshots[trimmed] = target
	s.revision = target.Revision
	if err := s.persistLocked(ctx); err != nil {
		s.snapshots = backup
		s.revision = revisionBackup
		return PackageSnapshot{}, err
	}
	return clonePackageSnapshot(target), nil
}

// Abort 移除未生效的 hidden 快照；对 active/rollback 一律拒绝，避免误删生效版本。
func (s *PackageSnapshotStore) Abort(ctx context.Context, key string) error {
	if s == nil {
		return fmt.Errorf("%w: store is nil", ErrPackageSnapshotInvalid)
	}
	trimmed := strings.TrimSpace(key)
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, found := s.snapshots[trimmed]
	if !found {
		return nil
	}
	if existing.State != PackageSnapshotStateHidden {
		return fmt.Errorf("%w: artifact=%s state=%s", ErrPackageSnapshotNotHidden, trimmed, existing.State)
	}
	delete(s.snapshots, trimmed)
	if err := s.persistLocked(ctx); err != nil {
		s.snapshots[trimmed] = existing
		return err
	}
	return nil
}

// Rollback 复用已保存的真实 rollback 快照恢复生效版本，不重新构建或重新下载；
// 当前 active 被降级为新的 rollback 点。
func (s *PackageSnapshotStore) Rollback(ctx context.Context, namespace, name string) (PackageSnapshot, error) {
	if s == nil {
		return PackageSnapshot{}, fmt.Errorf("%w: store is nil", ErrPackageSnapshotInvalid)
	}
	namespace = strings.TrimSpace(namespace)
	name = strings.TrimSpace(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	rollbackPoint := PackageSnapshot{}
	rollbackKey := ""
	for candidateKey, snapshot := range s.snapshots {
		if snapshot.State != PackageSnapshotStateRollback || snapshot.Namespace != namespace || snapshot.Name != name {
			continue
		}
		if rollbackKey == "" || snapshot.Revision > rollbackPoint.Revision {
			rollbackPoint = snapshot
			rollbackKey = candidateKey
		}
	}
	if rollbackKey == "" {
		return PackageSnapshot{}, fmt.Errorf("%w: namespace=%s name=%s", ErrPackageSnapshotNoRollback, namespace, name)
	}
	activeKey := ""
	for candidateKey, snapshot := range s.snapshots {
		if snapshot.State == PackageSnapshotStateActive && snapshot.Namespace == namespace && snapshot.Name == name {
			activeKey = candidateKey
			break
		}
	}
	if activeKey == rollbackKey {
		return PackageSnapshot{}, fmt.Errorf("%w: namespace=%s name=%s already active", ErrPackageSnapshotInvalid, namespace, name)
	}
	backup := clonePackageSnapshotMap(s.snapshots)
	revisionBackup := s.revision
	restored := backup[rollbackKey]
	restored.State = PackageSnapshotStateActive
	restored.PromotedAt = s.now().UTC()
	restored.Revision = s.revision + 1
	s.snapshots[rollbackKey] = restored
	s.revision = restored.Revision
	if activeKey != "" {
		active := s.snapshots[activeKey]
		active.State = PackageSnapshotStateRollback
		active.PromotedAt = time.Time{}
		active.RollbackSourceKey = rollbackKey
		active.Revision = s.revision + 1
		s.snapshots[activeKey] = active
		s.revision = active.Revision
	}
	if err := s.persistLocked(ctx); err != nil {
		s.snapshots = backup
		s.revision = revisionBackup
		return PackageSnapshot{}, err
	}
	return clonePackageSnapshot(restored), nil
}

// Restore 从持久化快照重建状态并逐条重算摘要对账：任何文件被篡改都会被发现。
func (s *PackageSnapshotStore) Restore(_ context.Context, set PackageSnapshotSet) error {
	if s == nil {
		return fmt.Errorf("%w: store is nil", ErrPackageSnapshotInvalid)
	}
	if set.Version != PackageSnapshotSetVersion {
		return fmt.Errorf("%w: version=%d expected=%d", ErrPackageSnapshotInvalid, set.Version, PackageSnapshotSetVersion)
	}
	restored := make(map[string]PackageSnapshot, len(set.Snapshots))
	activeCounts := map[string]int{}
	rollbackCounts := map[string]int{}
	var maxRevision uint64
	for key, snapshot := range set.Snapshots {
		if key != snapshot.Key || key != candidatePackageKey(snapshot.Namespace, snapshot.Name, snapshot.Version) {
			return fmt.Errorf("%w: record key=%q identity=%q", ErrPackageSnapshotInvalid, key, snapshot.Key)
		}
		if err := validatePackageSnapshotState(snapshot.State); err != nil {
			return err
		}
		pkg := &CandidatePackage{
			Namespace:      snapshot.Namespace,
			Name:           snapshot.Name,
			Version:        snapshot.Version,
			CapabilityID:   capability.CapabilityID(snapshot.CapabilityID),
			Manifest:       append(json.RawMessage(nil), snapshot.Manifest...),
			Files:          clonePackageFiles(snapshot.Files),
			EntryRef:       snapshot.EntryRef,
			DependencyLock: append(json.RawMessage(nil), snapshot.DependencyLock...),
		}
		digest, err := pkg.Digest()
		if err != nil {
			return fmt.Errorf("%w: artifact=%s: %w", ErrPackageSnapshotInvalid, key, err)
		}
		if digest != snapshot.Digest {
			return fmt.Errorf("%w: artifact=%s stored=%s computed=%s", ErrPackageSnapshotInvalid, key, snapshot.Digest, digest)
		}
		if signatureCount := len(snapshot.Signature.Signature); signatureCount != 0 && signatureCount != ed25519.SignatureSize {
			return fmt.Errorf("%w: artifact=%s signature size=%d", ErrPackageSnapshotInvalid, key, signatureCount)
		}
		group := snapshot.Namespace + "/" + snapshot.Name
		if snapshot.State == PackageSnapshotStateActive {
			activeCounts[group]++
		}
		if snapshot.State == PackageSnapshotStateRollback {
			rollbackCounts[group]++
		}
		if snapshot.Revision > maxRevision {
			maxRevision = snapshot.Revision
		}
		restored[key] = snapshot
	}
	for group, count := range activeCounts {
		if count > 1 {
			return fmt.Errorf("%w: namespace=%s has %d active snapshots", ErrPackageSnapshotInvalid, group, count)
		}
	}
	for group, count := range rollbackCounts {
		if count > 1 {
			return fmt.Errorf("%w: namespace=%s has %d rollback snapshots", ErrPackageSnapshotInvalid, group, count)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.snapshots = restored
	s.revision = maxRevision
	return nil
}

func (s *PackageSnapshotStore) SetPersistence(persistence PackageSnapshotPersistence) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.persistence = persistence
}

// Snapshot 返回指定版本的快照副本（含真实文件内容）。
func (s *PackageSnapshotStore) Snapshot(key string) (PackageSnapshot, bool) {
	if s == nil {
		return PackageSnapshot{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	snapshot, found := s.snapshots[strings.TrimSpace(key)]
	if !found {
		return PackageSnapshot{}, false
	}
	return clonePackageSnapshot(snapshot), true
}

func (s *PackageSnapshotStore) Active(namespace, name string) (PackageSnapshot, bool) {
	return s.findByState(namespace, name, PackageSnapshotStateActive)
}

func (s *PackageSnapshotStore) Hidden(namespace, name string) (PackageSnapshot, bool) {
	return s.findByState(namespace, name, PackageSnapshotStateHidden)
}

func (s *PackageSnapshotStore) RollbackSnapshot(namespace, name string) (PackageSnapshot, bool) {
	return s.findByState(namespace, name, PackageSnapshotStateRollback)
}

func (s *PackageSnapshotStore) findByState(namespace, name string, state PackageSnapshotState) (PackageSnapshot, bool) {
	if s == nil {
		return PackageSnapshot{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, snapshot := range s.snapshots {
		if snapshot.State == state && snapshot.Namespace == namespace && snapshot.Name == name {
			return clonePackageSnapshot(snapshot), true
		}
	}
	return PackageSnapshot{}, false
}

// List 返回某 namespace/name 下全部状态的快照，按版本与状态排序。
func (s *PackageSnapshotStore) List(namespace, name string) []PackageSnapshot {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	views := make([]PackageSnapshot, 0)
	for _, snapshot := range s.snapshots {
		if snapshot.Namespace == namespace && snapshot.Name == name {
			views = append(views, clonePackageSnapshot(snapshot))
		}
	}
	sort.Slice(views, func(i, j int) bool {
		if views[i].Version != views[j].Version {
			return views[i].Version < views[j].Version
		}
		return views[i].State < views[j].State
	})
	return views
}

// Views 是面向普通 UI 的只读投影，不暴露包内文件体。
type PackageSnapshotView struct {
	Key               string               `json:"key"`
	Namespace         string               `json:"namespace"`
	Name              string               `json:"name"`
	Version           string               `json:"version"`
	State             PackageSnapshotState `json:"state"`
	Digest            string               `json:"digest"`
	SignatureKeyID    string               `json:"signatureKeyId,omitempty"`
	SignatureDigest   string               `json:"signatureDigest,omitempty"`
	Revision          uint64               `json:"revision"`
	FileCount         int                  `json:"fileCount"`
	Files             []PackageFileDigest  `json:"files,omitempty"`
	CapturedAt        time.Time            `json:"capturedAt"`
	PromotedAt        time.Time            `json:"promotedAt,omitempty"`
	RollbackSourceKey string               `json:"rollbackSourceKey,omitempty"`
}

// PackageFileDigest 是快照内单个文件的摘要，供普通 UI 核对源码/资源未被替换。
type PackageFileDigest struct {
	Path   string `json:"path"`
	Digest string `json:"digest"`
}

// AllViews 返回全部快照的 UI 投影，供普通状态面一次性展示 hidden/active/rollback。
func (s *PackageSnapshotStore) AllViews() []PackageSnapshotView {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	keys := make([]string, 0, len(s.snapshots))
	for key := range s.snapshots {
		keys = append(keys, key)
	}
	snapshots := make([]PackageSnapshot, 0, len(keys))
	for _, key := range keys {
		snapshots = append(snapshots, clonePackageSnapshot(s.snapshots[key]))
	}
	s.mu.Unlock()
	sort.Slice(snapshots, func(i, j int) bool {
		if snapshots[i].Namespace != snapshots[j].Namespace {
			return snapshots[i].Namespace < snapshots[j].Namespace
		}
		if snapshots[i].Name != snapshots[j].Name {
			return snapshots[i].Name < snapshots[j].Name
		}
		if snapshots[i].Version != snapshots[j].Version {
			return snapshots[i].Version < snapshots[j].Version
		}
		return snapshots[i].State < snapshots[j].State
	})
	views := make([]PackageSnapshotView, 0, len(snapshots))
	for _, snapshot := range snapshots {
		views = append(views, packageSnapshotView(snapshot))
	}
	return views
}

func packageSnapshotView(snapshot PackageSnapshot) PackageSnapshotView {
	paths := make([]string, 0, len(snapshot.Files))
	for path := range snapshot.Files {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	files := make([]PackageFileDigest, 0, len(paths))
	for _, path := range paths {
		sum := sha256.Sum256(snapshot.Files[path])
		files = append(files, PackageFileDigest{Path: path, Digest: hex.EncodeToString(sum[:])})
	}
	return PackageSnapshotView{
		Key:               snapshot.Key,
		Namespace:         snapshot.Namespace,
		Name:              snapshot.Name,
		Version:           snapshot.Version,
		State:             snapshot.State,
		Digest:            snapshot.Digest,
		SignatureKeyID:    snapshot.Signature.KeyID,
		SignatureDigest:   snapshot.Signature.Digest,
		Revision:          snapshot.Revision,
		FileCount:         len(snapshot.Files),
		Files:             files,
		CapturedAt:        snapshot.CapturedAt,
		PromotedAt:        snapshot.PromotedAt,
		RollbackSourceKey: snapshot.RollbackSourceKey,
	}
}

func (s *PackageSnapshotStore) persistLocked(ctx context.Context) error {
	if s.persistence == nil {
		return nil
	}
	set := PackageSnapshotSet{
		Version:   PackageSnapshotSetVersion,
		SavedAt:   s.now().UTC(),
		Snapshots: make(map[string]PackageSnapshot, len(s.snapshots)),
	}
	for key, snapshot := range s.snapshots {
		set.Snapshots[key] = clonePackageSnapshot(snapshot)
	}
	if err := s.persistence.Save(ctx, set); err != nil {
		return fmt.Errorf("%w: %w", ErrPackageSnapshotPersistence, err)
	}
	return nil
}

func clonePackageSnapshot(snapshot PackageSnapshot) PackageSnapshot {
	cloned := snapshot
	cloned.Manifest = append(json.RawMessage(nil), snapshot.Manifest...)
	cloned.DependencyLock = append(json.RawMessage(nil), snapshot.DependencyLock...)
	cloned.Files = clonePackageFiles(snapshot.Files)
	cloned.Signature = ReleaseSignature{
		KeyID:     snapshot.Signature.KeyID,
		Digest:    snapshot.Signature.Digest,
		Signature: append([]byte(nil), snapshot.Signature.Signature...),
	}
	return cloned
}

func clonePackageFiles(files map[string][]byte) map[string][]byte {
	cloned := make(map[string][]byte, len(files))
	for path, content := range files {
		cloned[path] = append([]byte(nil), content...)
	}
	return cloned
}

func clonePackageSnapshotMap(snapshots map[string]PackageSnapshot) map[string]PackageSnapshot {
	cloned := make(map[string]PackageSnapshot, len(snapshots))
	for key, snapshot := range snapshots {
		cloned[key] = clonePackageSnapshot(snapshot)
	}
	return cloned
}

func validatePackageSnapshotState(state PackageSnapshotState) error {
	switch state {
	case PackageSnapshotStateHidden, PackageSnapshotStateActive, PackageSnapshotStateRollback:
		return nil
	default:
		return fmt.Errorf("%w: unknown state %q", ErrPackageSnapshotInvalid, state)
	}
}
