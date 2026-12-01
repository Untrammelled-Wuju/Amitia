//go:build rsi_workspace

package acquisition

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

const DefaultGeneratedWorkspaceRoot = "AmitiaData/workspaces/generated"

var (
	ErrWorkspaceInvalid = errors.New("acquisition: workspace path invalid")
	ErrWorkspaceDenied  = errors.New("acquisition: workspace path denied")
	ErrWorkspaceSealed  = errors.New("acquisition: generated artifact sealed")
)

type WorkspacePolicy struct {
	Root              string
	AllowSigning      bool
	AllowRegistration bool
	AllowPublishing   bool
}

func (p WorkspacePolicy) normalized() WorkspacePolicy {
	if strings.TrimSpace(p.Root) == "" {
		p.Root = DefaultGeneratedWorkspaceRoot
	}
	return p
}

func (p WorkspacePolicy) validate() error {
	root := filepath.ToSlash(filepath.Clean(p.Root))
	if filepath.IsAbs(p.Root) || strings.Contains(p.Root, `\`) || strings.HasPrefix(root, "..") {
		return fmt.Errorf("%w: root=%q", ErrWorkspaceInvalid, p.Root)
	}
	if root != DefaultGeneratedWorkspaceRoot && !strings.HasPrefix(root, DefaultGeneratedWorkspaceRoot+"/") {
		return fmt.Errorf("%w: root=%q outside generated workspace", ErrWorkspaceDenied, p.Root)
	}
	return nil
}

type GeneratedArtifact struct {
	Path       string
	Signed     bool
	Registered bool
	Published  bool
}

func ResolveGeneratedPath(policy WorkspacePolicy, relative string) (string, error) {
	policy = policy.normalized()
	if err := policy.validate(); err != nil {
		return "", err
	}
	trimmed := strings.TrimSpace(relative)
	if trimmed == "" {
		return "", fmt.Errorf("%w: empty relative path", ErrWorkspaceInvalid)
	}
	if filepath.IsAbs(trimmed) || strings.Contains(trimmed, `\`) {
		return "", fmt.Errorf("%w: relative=%q must be relative", ErrWorkspaceInvalid, relative)
	}
	parts := strings.Split(filepath.ToSlash(trimmed), "/")
	for _, part := range parts {
		if part == ".." {
			return "", fmt.Errorf("%w: relative=%q escapes workspace", ErrWorkspaceDenied, relative)
		}
	}
	root := filepath.ToSlash(filepath.Clean(policy.Root))
	joined := filepath.ToSlash(filepath.Clean(root + "/" + trimmed))
	if !strings.HasPrefix(joined, root+"/") {
		return "", fmt.Errorf("%w: relative=%q outside root", ErrWorkspaceDenied, relative)
	}
	return joined, nil
}

func SealGeneratedArtifact(policy WorkspacePolicy, relative string, requested GeneratedArtifact) (GeneratedArtifact, error) {
	path, err := ResolveGeneratedPath(policy, relative)
	if err != nil {
		return GeneratedArtifact{}, err
	}
	policy = policy.normalized()
	if requested.Signed && !policy.AllowSigning {
		return GeneratedArtifact{}, fmt.Errorf("%w: signing is disabled by default", ErrWorkspaceSealed)
	}
	if requested.Registered && !policy.AllowRegistration {
		return GeneratedArtifact{}, fmt.Errorf("%w: registration is disabled by default", ErrWorkspaceSealed)
	}
	if requested.Published && !policy.AllowPublishing {
		return GeneratedArtifact{}, fmt.Errorf("%w: publishing is disabled by default", ErrWorkspaceSealed)
	}
	return GeneratedArtifact{
		Path:       path,
		Signed:     requested.Signed && policy.AllowSigning,
		Registered: requested.Registered && policy.AllowRegistration,
		Published:  requested.Published && policy.AllowPublishing,
	}, nil
}

func VerifyGeneratedArtifactUnsigned(artifact GeneratedArtifact) error {
	if artifact.Signed || artifact.Registered || artifact.Published {
		return fmt.Errorf("%w: signed=%v registered=%v published=%v", ErrWorkspaceSealed, artifact.Signed, artifact.Registered, artifact.Published)
	}
	return nil
}
