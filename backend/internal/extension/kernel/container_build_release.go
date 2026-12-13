package kernel

import (
	"context"
	"errors"
	"fmt"
	"github.com/u-ai/backend/internal/agent/tool"
	"github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
	"github.com/u-ai/backend/internal/extension/kernel/script_host"
	"strings"
)

func (b *ContainerBuilder) restoreReleaseRecords(ctx context.Context, registry *acquisition.ReleaseRegistry) error {
	if strings.TrimSpace(b.releaseStorePath) == "" {
		return nil
	}
	store := NewReleaseFileStore(b.releaseStorePath)
	snapshot, err := store.Load(ctx)
	if err != nil {
		if errors.Is(err, acquisition.ErrNoReleaseSnapshot) {
			return nil
		}
		return fmt.Errorf("kernel: load release records: %w", err)
	}
	if registry == nil {
		return fmt.Errorf("kernel: release records exist but no trusted signing keys are configured: %s", b.releaseStorePath)
	}
	registry.SetPersistence(store)
	if err := registry.Restore(snapshot); err != nil {
		return fmt.Errorf("kernel: restore release records: %w", err)
	}
	return nil
}

func (b *ContainerBuilder) buildReleaseRegistry() *acquisition.ReleaseRegistry {
	if len(b.releaseSigningKeys) == 0 {
		return nil
	}
	registry, err := acquisition.NewReleaseRegistry(b.releaseSigningKeys)
	if err != nil {
		b.releaseRegistryErr = err
		return nil
	}
	return registry
}

func (s *kernelBuildState) buildReleaseAndResolvers() error {
	b := s.builder
	releaseRegistry := b.buildReleaseRegistry()
	if b.releaseRegistryErr != nil {
		return fmt.Errorf("kernel: configure release signing keys: %w", b.releaseRegistryErr)
	}
	if err := b.restoreReleaseRecords(s.ctx, releaseRegistry); err != nil {
		return err
	}
	nodeResolver := b.nodeEnvironmentResolver
	if nodeResolver == nil {
		nodeResolver = script_host.UnavailableNodeResolver()
	}
	tool.SetSandboxNodePathResolver(func(resolveCtx context.Context) (string, error) {
		environment, err := nodeResolver.Resolve(resolveCtx)
		if err != nil {
			return "", err
		}
		if environment.NodeBinary == "" {
			return "", fmt.Errorf("managed Node.js runtime is unavailable")
		}
		return environment.NodeBinary, nil
	})
	artifactResolver := b.hostArtifactResolver
	if artifactResolver == nil {
		artifactResolver = script_host.UnavailableArtifactResolver()
	}
	s.releaseRegistry = releaseRegistry
	s.nodeResolver = nodeResolver
	s.artifactResolver = artifactResolver
	return nil
}
