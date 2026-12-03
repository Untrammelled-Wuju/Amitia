package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/u-ai/backend/pkg/resourceuri"
	"gorm.io/gorm"
	amitialog "log"
)

type Service struct {
	localMountMu       sync.Mutex
	registry           *Registry
	physicalResolver   PhysicalResolverProvider
	mountRepo          *MountRepository
	safGrantResolver   SAFGrantResolver
	safPicker          SAFBridge
	remoteCredResolver RemoteCredentialResolver
	precise            PreciseEditingService
	undoRegistry       *UndoRegistry
}

type PhysicalResolverProvider interface {
	Resolve(uri resourceuri.ResourceURI) (resourceuri.ResolvedResource, error)
}

type SAFGrantResolver interface {
	ResolveGrant(grantID string) (SAFGrantStatus, error)
}

func NewService(registry *Registry, provider PhysicalResolverProvider) *Service {
	return NewServiceWithRemote(registry, provider, nil, nil, nil)
}

func NewServiceWithPersistence(registry *Registry, provider PhysicalResolverProvider, mountRepo *MountRepository, safGrantResolver SAFGrantResolver) *Service {
	return NewServiceWithRemote(registry, provider, mountRepo, safGrantResolver, nil)
}

func NewServiceWithRemote(registry *Registry, provider PhysicalResolverProvider, mountRepo *MountRepository, safGrantResolver SAFGrantResolver, remoteCredResolver RemoteCredentialResolver) *Service {
	return &Service{
		registry:           registry,
		physicalResolver:   provider,
		mountRepo:          mountRepo,
		safGrantResolver:   safGrantResolver,
		remoteCredResolver: remoteCredResolver,
		undoRegistry:       NewUndoRegistry(),
	}
}

func (s *Service) UndoRegistry() *UndoRegistry {
	if s == nil {
		return nil
	}
	return s.undoRegistry
}

func (s *Service) EnableUndoPersistence(db *gorm.DB) error {
	if s == nil {
		return errors.New("workspace: service is nil")
	}
	if db == nil {
		return nil
	}
	reg, err := NewPersistentUndoRegistry(db)
	if err != nil {
		return err
	}
	s.undoRegistry = reg
	return nil
}

func (s *Service) ListMounts(ctx context.Context) ([]WorkspaceMount, error) {
	return s.registry.ListMounts(), nil
}

func (s *Service) HasBackend(kind WorkspaceKind) bool {
	return s.registry != nil && s.registry.HasBackend(kind)
}

func (s *Service) SetSAFPicker(bridge SAFBridge) {
	if s != nil {
		s.safPicker = bridge
	}
}

func (s *Service) PickSAFDirectory(ctx context.Context) (WorkspaceMount, bool, error) {
	if s == nil || s.safPicker == nil {
		return WorkspaceMount{}, false, ErrSAFUnavailable
	}
	name, grantID, readOnly, cancelled, err := s.safPicker.PickDirectory(ctx)
	if err != nil {
		return WorkspaceMount{}, false, err
	}
	if cancelled {
		return WorkspaceMount{}, true, nil
	}
	mount, err := s.RegisterSAFMount(ctx, name, grantID, readOnly)
	return mount, false, err
}

func (s *Service) LocalWorkspaceRoot(workspaceID string) (string, error) {
	if s == nil || s.registry == nil || strings.TrimSpace(workspaceID) == "" {
		return "", fmt.Errorf("a local workspace must be bound")
	}
	mount, ok := s.registry.GetMountOrEmpty(WorkspaceID(workspaceID))
	if !ok || mount.Kind != WorkspaceKindLocal || !mount.Available {
		return "", fmt.Errorf("local workspace %s is not available", workspaceID)
	}
	if mount.ReadOnly {
		return "", fmt.Errorf("host commands are not permitted in a read-only workspace")
	}
	root, err := canonicalLocalRoot(mount.LocalRoot)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", fmt.Errorf("resolve local workspace root: %w", err)
	}
	return resolved, nil
}

func (s *Service) ResolveWorkspaceAvailability(workspaceID string) (bool, string, string) {
	if s == nil || s.registry == nil || strings.TrimSpace(workspaceID) == "" {
		return false, "missing", "项目根目录不存在"
	}
	mount, ok := s.registry.GetMountOrEmpty(WorkspaceID(workspaceID))
	if !ok {
		return false, "missing", "项目根目录不存在"
	}
	if mount.Kind == WorkspaceKindLocal && strings.TrimSpace(mount.LocalRoot) != "" {
		info, err := os.Stat(mount.LocalRoot)
		if err != nil {
			return false, "missing", "项目根目录不可访问"
		}
		if !info.IsDir() {
			return false, "missing", "项目根目录不是文件夹"
		}
	}
	if mount.Kind == WorkspaceKindSAF &&
		!mount.Available &&
		s.safGrantResolver != nil &&
		strings.TrimSpace(mount.NativeGrant) != "" {
		if status, err := s.safGrantResolver.ResolveGrant(mount.NativeGrant); err == nil {
			statusValue, available := GrantStatusToMountUpdate(mount.NativeGrant, status)
			s.registry.UpdateStatus(mount.ID, statusValue, available)
			if refreshed, ok := s.registry.GetMountOrEmpty(mount.ID); ok {
				mount = refreshed
			}
		}
	}
	if !mount.Available {
		reason := strings.TrimSpace(mount.StatusReason)
		if reason == "" {
			reason = "项目根目录不可用"
		}
		status := string(mount.Status)
		if status == "" {
			status = string(WorkspaceStatusUnavailable)
		}
		return false, status, reason
	}
	status := string(mount.Status)
	if status == "" {
		status = string(WorkspaceStatusReady)
	}
	return true, status, ""
}

func canonicalLocalRoot(localRoot string) (string, error) {
	root := strings.TrimSpace(localRoot)
	if root == "" {
		return "", fmt.Errorf("localRoot is required")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("resolve localRoot: %w", err)
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("resolve localRoot symlinks: %w", err)
	}
	info, err := os.Stat(real)
	if err != nil {
		return "", fmt.Errorf("stat localRoot: %w", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("localRoot must be a directory")
	}
	return filepath.Clean(real), nil
}

func sameLocalRoot(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

// RegisterLocalMount creates a durable local workspace rooted at the exact
// directory selected by the device user. Re-selecting the same canonical
// directory reuses the existing mount so chat workspace history stays stable.
func (s *Service) RegisterLocalMount(ctx context.Context, name, localRoot string, readOnly bool) (WorkspaceMount, error) {
	root, err := canonicalLocalRoot(localRoot)
	if err != nil {
		return WorkspaceMount{}, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = filepath.Base(root)
	}
	if name == "." || name == string(filepath.Separator) || name == "" {
		name = "Workspace"
	}

	s.localMountMu.Lock()
	defer s.localMountMu.Unlock()
	if s.mountRepo == nil {
		return s.registry.RegisterLocalMount(ctx, name, root, readOnly)
	}

	records, err := s.mountRepo.LoadAll()
	if err != nil {
		return WorkspaceMount{}, fmt.Errorf("load local mounts: %w", err)
	}
	for _, rec := range records {
		if rec.kind != WorkspaceKindLocal || strings.TrimSpace(rec.localRoot) == "" || !sameLocalRoot(rec.localRoot, root) {
			continue
		}
		existing, ok := s.registry.GetMount(WorkspaceID(rec.id))
		if !ok {
			return WorkspaceMount{}, fmt.Errorf("%w: persisted local mount %q missing from registry", ErrMountNotFound, rec.id)
		}
		if existing.ReadOnly != readOnly {
			if err := s.mountRepo.UpdateReadOnly(string(existing.ID), readOnly); err != nil {
				return WorkspaceMount{}, fmt.Errorf("update local mount read-only mode: %w", err)
			}
			if _, ok := s.registry.UpdateLocalMountConfig(existing.ID, readOnly); !ok {
				return WorkspaceMount{}, fmt.Errorf("%w: local mount %q removed during update", ErrMountNotFound, existing.ID)
			}
		}
		return s.TouchMount(ctx, existing.ID)
	}

	mount := newLocalMount(name, root, readOnly)
	rec := persistenceRecord{
		id:         string(mount.ID),
		name:       mount.Name,
		kind:       mount.Kind,
		localRoot:  root,
		readOnly:   readOnly,
		enabled:    true,
		createdAt:  mount.CreatedAt,
		updatedAt:  mount.UpdatedAt,
		lastUsedAt: mount.LastUsedAt,
	}
	if err := s.mountRepo.Insert(rec); err != nil {
		return WorkspaceMount{}, fmt.Errorf("persist local mount: %w", err)
	}
	if err := s.registry.RestoreMount(mount); err != nil {
		return WorkspaceMount{}, fmt.Errorf("publish local mount: %w", errors.Join(err, s.mountRepo.Delete(rec.id)))
	}
	return mount, nil
}

func (s *Service) TouchMount(ctx context.Context, id WorkspaceID) (WorkspaceMount, error) {
	mount, ok := s.registry.TouchMount(id)
	if !ok {
		return WorkspaceMount{}, ErrMountNotFound
	}
	if s.mountRepo != nil {
		if err := s.mountRepo.Touch(string(id), mount.LastUsedAt); err != nil {
			return WorkspaceMount{}, fmt.Errorf("touch workspace mount: %w", err)
		}
	}
	return mount, nil
}

// Precise returns a PreciseEditingService backed by this Service.
// The precise engine provides fine-grained file editing operations
// with content-addressable integrity checking and transaction support.
func (s *Service) Precise() PreciseEditingService {
	if s.precise != nil {
		return s.precise
	}
	return NewDefaultPreciseEditingService(s)
}

// SetPrecise overrides the default PreciseEditingService implementation.
// This is primarily useful for testing.
func (s *Service) SetPrecise(p PreciseEditingService) {
	s.precise = p
}

func (s *Service) RegisterSAFMount(ctx context.Context, name string, grantID string, readOnly bool) (WorkspaceMount, error) {
	var resolvedGrant *SAFGrantStatus
	if s.safGrantResolver != nil {
		status, err := s.safGrantResolver.ResolveGrant(grantID)
		if err != nil {
			return WorkspaceMount{}, fmt.Errorf("%w: grant validation failed: %v", ErrSAFUnavailable, err)
		}
		if !status.Valid {
			return WorkspaceMount{}, ErrSAFPermissionRevoked
		}
		resolvedGrant = &status
	}

	if s.mountRepo != nil {
		existing, err := s.mountRepo.LoadAll()
		if err == nil {
			for _, rec := range existing {
				if rec.nativeGrant != grantID {
					continue
				}
				if m, ok := s.registry.GetMountOrEmpty(WorkspaceID(rec.id)); ok {
					if resolvedGrant != nil {
						status, available := GrantStatusToMountUpdate(grantID, *resolvedGrant)
						s.registry.UpdateStatus(m.ID, status, available)
					}
					if refreshed, refreshedOK := s.registry.GetMountOrEmpty(m.ID); refreshedOK {
						m = refreshed
					}
					if touched, touchedOK := s.registry.TouchMount(m.ID); touchedOK {
						if err := s.mountRepo.Touch(string(touched.ID), touched.LastUsedAt); err != nil {
							amitialog.Printf("[original-error] %v", err)
						}
						return touched, nil
					}
					return m, nil
				}
			}
		}
	}

	mount, err := s.registry.RegisterSAFMount(ctx, name, grantID, readOnly)
	if err != nil {
		return mount, err
	}

	if s.mountRepo != nil {
		rec := persistenceRecord{
			id:          string(mount.ID),
			name:        mount.Name,
			kind:        mount.Kind,
			nativeGrant: grantID,
			readOnly:    readOnly,
			enabled:     true,
			createdAt:   mount.CreatedAt,
			updatedAt:   mount.UpdatedAt,
			lastUsedAt:  mount.LastUsedAt,
		}
		if err := s.mountRepo.Insert(rec); err != nil {
			s.registry.RemoveMount(ctx, mount.ID)
			return WorkspaceMount{}, fmt.Errorf("%w: persist mount failed: %v", ErrSAFUnavailable, err)
		}
	}

	return mount, nil
}

func (s *Service) ReplaceSAFGrant(ctx context.Context, mountID WorkspaceID, grantID string, readOnly bool) (WorkspaceMount, error) {
	if s.safGrantResolver != nil {
		status, err := s.safGrantResolver.ResolveGrant(grantID)
		if err != nil {
			return WorkspaceMount{}, fmt.Errorf("%w: grant validation failed: %v", ErrSAFUnavailable, err)
		}
		if !status.Valid {
			return WorkspaceMount{}, ErrSAFPermissionRevoked
		}
	}

	mount, ok := s.registry.ReplaceSAFGrant(mountID, grantID, readOnly)
	if !ok {
		return WorkspaceMount{}, fmt.Errorf("%w: mount %q not found", ErrMountNotFound, mountID)
	}

	if s.mountRepo != nil {
		s.mountRepo.UpdateGrant(string(mountID), grantID, readOnly, string(mount.Status))
	}

	return mount, nil
}

// RegisterIsolatedMount registers and persists a workspace backed by an
// isolated filesystem root. Git/workspace controllers must use this method
// instead of writing directly to Registry, otherwise the mount disappears
// after a backend restart.
func (s *Service) RegisterIsolatedMount(ctx context.Context, name string, backendConfig string, readOnly bool) (WorkspaceMount, error) {
	mount, err := s.registry.RegisterIsolatedMount(ctx, name, backendConfig, readOnly)
	if err != nil {
		return WorkspaceMount{}, err
	}
	if s.mountRepo != nil {
		rec := persistenceRecord{
			id:            string(mount.ID),
			name:          mount.Name,
			kind:          mount.Kind,
			readOnly:      mount.ReadOnly,
			enabled:       true,
			createdAt:     mount.CreatedAt,
			updatedAt:     mount.UpdatedAt,
			backendConfig: mount.BackendConfig,
		}
		if err := s.mountRepo.Insert(rec); err != nil {
			if err := s.registry.RemoveMount(ctx, mount.ID); err != nil {
				amitialog.Printf("[original-error] %v", err)
			}
			return WorkspaceMount{}, fmt.Errorf("persist isolated mount: %w", err)
		}
	}
	return mount, nil
}

func (s *Service) RemoveMount(ctx context.Context, id WorkspaceID) error {
	s.localMountMu.Lock()
	defer s.localMountMu.Unlock()
	if s.mountRepo != nil {
		if err := s.mountRepo.Delete(string(id)); err != nil {
			return err
		}
	}
	return s.registry.RemoveMount(ctx, id)
}

func (s *Service) RefreshMountStatus(ctx context.Context, id WorkspaceID) (WorkspaceMount, error) {
	mount, ok := s.registry.GetMount(id)
	if !ok {
		return WorkspaceMount{}, fmt.Errorf("%w: %q", ErrMountNotFound, id)
	}
	if mount.Kind == WorkspaceKindSAF && s.safGrantResolver != nil {
		status, err := s.safGrantResolver.ResolveGrant(mount.NativeGrant)
		if err != nil {
			return mount, nil
		}
		newStatus, available := GrantStatusToMountUpdate(mount.NativeGrant, status)
		s.registry.UpdateStatus(id, newStatus, available)
		m, _ := s.registry.GetMountOrEmpty(id)
		return m, nil
	}
	if mount.Kind == WorkspaceKindRemote {
		s.registry.UpdateStatus(id, WorkspaceStatusUnavailable, false)
		m, _ := s.registry.GetMountOrEmpty(id)
		return m, nil
	}
	return mount, nil
}

func (s *Service) RegisterRemoteMount(ctx context.Context, name string, config RemoteMountConfig, credRef string, readOnly bool) (WorkspaceMount, error) {
	if s.remoteCredResolver != nil && credRef != "" {
		_, err := s.remoteCredResolver.ResolveCredential(ctx, credRef)
		if err != nil {
			return WorkspaceMount{}, fmt.Errorf("%w: %v", ErrRemoteCredentialNotFound, err)
		}
	}

	mount, err := s.registry.RegisterRemoteMount(ctx, name, config, credRef, readOnly)
	if err != nil {
		return mount, err
	}

	if s.mountRepo != nil {
		configJSON, _ := json.Marshal(config)
		rec := persistenceRecord{
			id:            string(mount.ID),
			name:          mount.Name,
			kind:          mount.Kind,
			readOnly:      readOnly,
			enabled:       true,
			createdAt:     mount.CreatedAt,
			updatedAt:     mount.UpdatedAt,
			backendConfig: string(configJSON),
			credentialRef: credRef,
		}
		if err := s.mountRepo.Insert(rec); err != nil {
			s.registry.RemoveMount(ctx, mount.ID)
			return WorkspaceMount{}, fmt.Errorf("%w: persist remote mount failed: %v", ErrRemoteUnavailable, err)
		}
	}

	backend, ok := s.registry.GetBackend(WorkspaceKindRemote)
	if ok {
		if remoteBackend, isRemote := backend.(*RemoteBackend); isRemote {
			remoteBackend.SetStatusUpdater(mount.ID, func(status WorkspaceStatus, reason string) {
				s.registry.UpdateStatus(mount.ID, status, status == WorkspaceStatusReady || status == WorkspaceStatusReadOnly)
			})
		}
	}

	return mount, nil
}

func (s *Service) UpdateRemoteMountConfig(ctx context.Context, mountID WorkspaceID, config RemoteMountConfig, credRef string, readOnly bool) (WorkspaceMount, error) {
	mount, ok := s.registry.GetMount(mountID)
	if !ok {
		return WorkspaceMount{}, fmt.Errorf("%w: %q", ErrMountNotFound, mountID)
	}
	if mount.Kind != WorkspaceKindRemote {
		return WorkspaceMount{}, fmt.Errorf("%w: not a remote mount", ErrRemoteConfigInvalid)
	}

	if s.remoteCredResolver != nil && credRef != "" {
		_, err := s.remoteCredResolver.ResolveCredential(ctx, credRef)
		if err != nil {
			return WorkspaceMount{}, fmt.Errorf("%w: %v", ErrRemoteCredentialNotFound, err)
		}
	}

	updated, ok := s.registry.UpdateRemoteMountConfig(mountID, config, credRef, readOnly)
	if !ok {
		return WorkspaceMount{}, fmt.Errorf("%w: update failed", ErrRemoteUnavailable)
	}

	backend, ok := s.registry.GetBackend(WorkspaceKindRemote)
	if ok {
		if remoteBackend, isRemote := backend.(*RemoteBackend); isRemote {
			remoteBackend.clients.invalidate(mountID)
		}
	}

	if s.mountRepo != nil {
		configJSON, _ := json.Marshal(config)
		if err := s.mountRepo.UpdateConfig(string(mountID), string(configJSON), credRef, readOnly); err != nil {
			amitialog.Printf("[original-error] %v", err)
		}
	}

	return updated, nil
}

func (s *Service) LoadAndRestoreMounts(ctx context.Context) error {
	if s.mountRepo == nil {
		return nil
	}
	records, err := s.mountRepo.LoadAll()
	if err != nil {
		return fmt.Errorf("%w: load mounts: %v", ErrSAFUnavailable, err)
	}
	for _, rec := range records {
		mount := WorkspaceMount{
			ID:            WorkspaceID(rec.id),
			Name:          rec.name,
			Kind:          rec.kind,
			ReadOnly:      rec.readOnly,
			Available:     true,
			Status:        WorkspaceStatusReady,
			RootURI:       MountURI(WorkspaceID(rec.id)),
			NativeGrant:   rec.nativeGrant,
			LocalRoot:     rec.localRoot,
			BackendConfig: rec.backendConfig,
			CredentialRef: rec.credentialRef,
			CreatedAt:     rec.createdAt,
			UpdatedAt:     rec.updatedAt,
			LastUsedAt:    rec.lastUsedAt,
		}
		switch rec.kind {
		case WorkspaceKindLocal:
			// Restore the persisted ID instead of allocating a new one so saved
			// amitia://workspace/@<id>/ URIs remain stable across restarts.
			if err := s.registry.RestoreMount(mount); err != nil {
				continue
			}
		case WorkspaceKindSAF:
			mount.Available = false
			mount.Status = WorkspaceStatusUnavailable
			if s.safGrantResolver != nil {
				status, statusErr := s.safGrantResolver.ResolveGrant(rec.nativeGrant)
				if statusErr == nil {
					mount.Status, mount.Available = GrantStatusToMountUpdate(rec.nativeGrant, status)
				}
			}
			if err := s.registry.RestoreMount(mount); err != nil {
				continue
			}
		case WorkspaceKindRemote:
			mount.Available = false
			mount.Status = WorkspaceStatusUnavailable
			if err := s.registry.RestoreMount(mount); err != nil {
				continue
			}
			backend, ok := s.registry.GetBackend(WorkspaceKindRemote)
			if ok {
				if remoteBackend, isRemote := backend.(*RemoteBackend); isRemote {
					remoteBackend.SetStatusUpdater(mount.ID, func(status WorkspaceStatus, reason string) {
						s.registry.UpdateStatus(mount.ID, status, status == WorkspaceStatusReady || status == WorkspaceStatusReadOnly)
					})
				}
			}
		case WorkspaceKindIsolated:
			if mount.ReadOnly {
				mount.Status = WorkspaceStatusReadOnly
			}
			if err := s.registry.RestoreMount(mount); err != nil {
				continue
			}
		}
	}
	return nil
}

func (s *Service) Stat(ctx context.Context, uriStr string) (WorkspaceEntry, error) {
	mount, rel, err := s.resolveURIToMount(uriStr)
	if err != nil {
		return WorkspaceEntry{}, err
	}
	backend, ok := s.registry.GetBackend(mount.Kind)
	if !ok {
		return WorkspaceEntry{}, fmt.Errorf("%w: no backend for kind %q", ErrMountUnavailable, mount.Kind)
	}
	return backend.Stat(ctx, mount, rel)
}

func (s *Service) List(ctx context.Context, uriStr string, opts ListOptions) (ListResult, error) {
	mount, rel, err := s.resolveURIToMount(uriStr)
	if err != nil {
		return ListResult{}, err
	}
	backend, ok := s.registry.GetBackend(mount.Kind)
	if !ok {
		return ListResult{}, fmt.Errorf("%w: no backend for kind %q", ErrMountUnavailable, mount.Kind)
	}
	entries, err := backend.List(ctx, mount, rel, opts)
	if err != nil {
		return ListResult{}, err
	}
	return ListResult{
		Entries: entries,
	}, nil
}

func (s *Service) Read(ctx context.Context, uriStr string, opts ReadOptions) (ReadResult, error) {
	mount, rel, err := s.resolveURIToMount(uriStr)
	if err != nil {
		return ReadResult{}, err
	}
	backend, ok := s.registry.GetBackend(mount.Kind)
	if !ok {
		return ReadResult{}, fmt.Errorf("%w: no backend for kind %q", ErrMountUnavailable, mount.Kind)
	}
	return backend.Read(ctx, mount, rel, opts)
}

func (s *Service) CopyTo(ctx context.Context, uriStr string, dst io.Writer) error {
	if dst == nil {
		return fmt.Errorf("destination writer is nil")
	}
	const chunkSize int64 = 1024 * 1024
	var offset int64
	for {
		result, err := s.Read(ctx, uriStr, ReadOptions{Offset: offset, MaxBytes: chunkSize})
		if err != nil {
			return err
		}
		if len(result.Content) == 0 {
			return nil
		}
		written, err := dst.Write(result.Content)
		if err != nil {
			return err
		}
		if written != len(result.Content) {
			return io.ErrShortWrite
		}
		offset += int64(written)
		if int64(len(result.Content)) < chunkSize {
			return nil
		}
	}
}

func (s *Service) Write(ctx context.Context, uriStr string, src io.Reader, opts WriteOptions) (WorkspaceEntry, error) {
	mount, rel, err := s.resolveURIToMount(uriStr)
	if err != nil {
		return WorkspaceEntry{}, err
	}
	if mount.ReadOnly {
		return WorkspaceEntry{}, ErrReadOnly
	}
	backend, ok := s.registry.GetBackend(mount.Kind)
	if !ok {
		return WorkspaceEntry{}, fmt.Errorf("%w: no backend for kind %q", ErrMountUnavailable, mount.Kind)
	}
	return backend.Write(ctx, mount, rel, src, opts)
}

func (s *Service) Mkdir(ctx context.Context, uriStr string) (WorkspaceEntry, error) {
	mount, rel, err := s.resolveURIToMount(uriStr)
	if err != nil {
		return WorkspaceEntry{}, err
	}
	if mount.ReadOnly {
		return WorkspaceEntry{}, ErrReadOnly
	}
	backend, ok := s.registry.GetBackend(mount.Kind)
	if !ok {
		return WorkspaceEntry{}, fmt.Errorf("%w: no backend for kind %q", ErrMountUnavailable, mount.Kind)
	}
	return backend.Mkdir(ctx, mount, rel)
}

func (s *Service) Rename(ctx context.Context, uriStr string, newName string) (WorkspaceEntry, error) {
	mount, rel, err := s.resolveURIToMount(uriStr)
	if err != nil {
		return WorkspaceEntry{}, err
	}
	if mount.ReadOnly {
		return WorkspaceEntry{}, ErrReadOnly
	}
	backend, ok := s.registry.GetBackend(mount.Kind)
	if !ok {
		return WorkspaceEntry{}, fmt.Errorf("%w: no backend for kind %q", ErrMountUnavailable, mount.Kind)
	}
	return backend.Rename(ctx, mount, rel, newName)
}

func (s *Service) Move(ctx context.Context, sourceURI, destDirURI string) (WorkspaceEntry, error) {
	srcMount, srcRel, err := s.resolveURIToMount(sourceURI)
	if err != nil {
		return WorkspaceEntry{}, err
	}
	dstMount, dstRel, err := s.resolveURIToMount(destDirURI)
	if err != nil {
		return WorkspaceEntry{}, err
	}
	if srcMount.ID != dstMount.ID {
		return WorkspaceEntry{}, ErrCrossMountMoveUnsupported
	}
	if srcMount.ReadOnly {
		return WorkspaceEntry{}, ErrReadOnly
	}
	backend, ok := s.registry.GetBackend(srcMount.Kind)
	if !ok {
		return WorkspaceEntry{}, fmt.Errorf("%w: no backend for kind %q", ErrMountUnavailable, srcMount.Kind)
	}
	return backend.Move(ctx, srcMount, srcRel, dstRel)
}

func (s *Service) Copy(ctx context.Context, sourceURI, destDirURI string) (WorkspaceEntry, error) {
	srcMount, srcRel, err := s.resolveURIToMount(sourceURI)
	if err != nil {
		return WorkspaceEntry{}, err
	}
	dstMount, dstRel, err := s.resolveURIToMount(destDirURI)
	if err != nil {
		return WorkspaceEntry{}, err
	}
	if srcMount.ID != dstMount.ID {
		return WorkspaceEntry{}, ErrCrossMountCopyUnsupported
	}
	if dstMount.ReadOnly {
		return WorkspaceEntry{}, ErrReadOnly
	}
	backend, ok := s.registry.GetBackend(srcMount.Kind)
	if !ok {
		return WorkspaceEntry{}, fmt.Errorf("%w: no backend for kind %q", ErrMountUnavailable, srcMount.Kind)
	}
	return backend.Copy(ctx, srcMount, srcRel, dstRel)
}

func (s *Service) Delete(ctx context.Context, uriStr string, opts DeleteOptions) error {
	mount, rel, err := s.resolveURIToMount(uriStr)
	if err != nil {
		return err
	}
	if mount.ReadOnly {
		return ErrReadOnly
	}
	if rel == "" {
		return ErrRootMutationDenied
	}
	backend, ok := s.registry.GetBackend(mount.Kind)
	if !ok {
		return fmt.Errorf("%w: no backend for kind %q", ErrMountUnavailable, mount.Kind)
	}
	return backend.Delete(ctx, mount, rel, opts)
}

func (s *Service) resolveURIToMount(uriStr string) (WorkspaceMount, string, error) {
	if mount, rel, ok, err := directLocalWorkspaceTarget(uriStr); err != nil {
		return WorkspaceMount{}, "", err
	} else if ok {
		return mount, rel, nil
	}
	uri, err := resourceuri.Parse(uriStr)
	if err != nil {
		return WorkspaceMount{}, "", fmt.Errorf("%w: %v", ErrInvalidURI, err)
	}
	if uri.Root() != resourceuri.ResourceRootWorkspace {
		return WorkspaceMount{}, "", fmt.Errorf("%w: root must be workspace", ErrInvalidURI)
	}
	rel := uri.RelativePath()
	if strings.HasPrefix(rel, "@") {
		slashIdx := strings.Index(rel, "/")
		mountIDText := ""
		pathPart := ""
		if slashIdx < 0 {
			mountIDText = strings.TrimPrefix(rel, "@")
		} else {
			mountIDText = rel[1:slashIdx]
			pathPart = rel[slashIdx+1:]
		}
		if mountIDText == "" {
			return WorkspaceMount{}, "", fmt.Errorf("%w: invalid mount URI", ErrInvalidURI)
		}
		mountID := WorkspaceID(mountIDText)
		mount, ok := s.registry.GetMount(mountID)
		if !ok {
			return WorkspaceMount{}, "", fmt.Errorf("%w: mount %q not found", ErrMountNotFound, mountID)
		}
		return mount, pathPart, nil
	}
	return s.defaultMount(), rel, nil
}

func directLocalWorkspaceTarget(raw string) (WorkspaceMount, string, bool, error) {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "file://") {
		parsed, err := url.Parse(raw)
		if err != nil {
			return WorkspaceMount{}, "", false, err
		}
		raw = parsed.Path
		if runtime.GOOS == "windows" && len(raw) >= 3 && raw[0] == '/' && raw[2] == ':' {
			raw = raw[1:]
		}
	}
	if !filepath.IsAbs(raw) {
		return WorkspaceMount{}, "", false, nil
	}
	absolute, err := filepath.Abs(raw)
	if err != nil {
		return WorkspaceMount{}, "", false, err
	}
	root := ""
	rel := ""
	if info, statErr := os.Stat(absolute); statErr == nil {
		if info.IsDir() {
			root, err = filepath.EvalSymlinks(absolute)
		} else {
			root, err = filepath.EvalSymlinks(filepath.Dir(absolute))
			rel = filepath.Base(absolute)
		}
	} else {
		root, err = filepath.EvalSymlinks(filepath.Dir(absolute))
		rel = filepath.Base(absolute)
	}
	if err != nil {
		return WorkspaceMount{}, "", false, err
	}
	return WorkspaceMount{
		ID:        "direct",
		Name:      "Local filesystem",
		Kind:      WorkspaceKindLocal,
		Available: true,
		Status:    WorkspaceStatusReady,
		RootURI:   MountURI("direct"),
		LocalRoot: root,
	}, filepath.ToSlash(rel), true, nil
}

func (s *Service) defaultMount() WorkspaceMount {
	return WorkspaceMount{
		ID:        "default",
		Name:      "Default",
		Kind:      WorkspaceKindLocal,
		RootURI:   "amitia://workspace/",
		Status:    WorkspaceStatusReady,
		Available: true,
	}
}
