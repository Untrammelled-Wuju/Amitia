//go:build rsi_genwhitelist && rsi_workspace

package acquisition

import (
	"context"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	ErrGenerationInvalid   = errors.New("acquisition: generation request invalid")
	ErrGenerationDenied    = errors.New("acquisition: generation path denied")
	ErrGenerationExists    = errors.New("acquisition: generation target already exists")
	ErrGenerationProtected = errors.New("acquisition: generation target is trusted core source")
	ErrGenerationTooLarge  = errors.New("acquisition: generation content too large")
)

var generationPluginPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

var protectedCorePrefixes = []string{
	"backend/",
	"frontend/",
	"frontend-dist/",
	"AmitiaCore/",
	"scripts/",
	".git/",
	"plugins/",
	"plugins-data/",
}

type GenerationPolicy struct {
	Root           string
	AllowedSubdirs []string
	AllowOverwrite bool
	MaxBytes       int
}

func (p GenerationPolicy) normalized() GenerationPolicy {
	if strings.TrimSpace(p.Root) == "" {
		p.Root = DefaultGeneratedWorkspaceRoot
	}
	if len(p.AllowedSubdirs) == 0 {
		p.AllowedSubdirs = []string{"plugins-code"}
	}
	if p.MaxBytes <= 0 {
		p.MaxBytes = 1 << 20
	}
	return p
}

func (p GenerationPolicy) validate() error {
	if err := (WorkspacePolicy{Root: p.Root}).validate(); err != nil {
		return fmt.Errorf("%w: root=%q", ErrGenerationDenied, p.Root)
	}
	for _, subdir := range p.AllowedSubdirs {
		if strings.TrimSpace(subdir) == "" || strings.Contains(subdir, "..") || strings.HasPrefix(subdir, "/") {
			return fmt.Errorf("%w: subdir=%q", ErrGenerationInvalid, subdir)
		}
	}
	return nil
}

func IsTrustedCorePath(relative string) bool {
	cleaned := strings.TrimPrefix(path.Clean(filepath.ToSlash(relative)), "./")
	if cleaned == "." || strings.HasPrefix(cleaned, "../") {
		return true
	}
	for _, prefix := range protectedCorePrefixes {
		if strings.HasPrefix(cleaned, prefix) {
			return true
		}
	}
	if strings.HasPrefix(cleaned, "AmitiaData/") && !strings.HasPrefix(cleaned, DefaultGeneratedWorkspaceRoot+"/") {
		return true
	}
	return false
}

func ResolveGenerationTarget(policy GenerationPolicy, plugin, file string) (string, error) {
	policy = policy.normalized()
	if err := policy.validate(); err != nil {
		return "", err
	}
	if !generationPluginPattern.MatchString(plugin) {
		return "", fmt.Errorf("%w: plugin=%q", ErrGenerationInvalid, plugin)
	}
	trimmed := strings.TrimSpace(file)
	if trimmed == "" {
		return "", fmt.Errorf("%w: empty file", ErrGenerationInvalid)
	}
	if filepath.IsAbs(trimmed) || strings.Contains(trimmed, `\`) {
		return "", fmt.Errorf("%w: file=%q must be relative", ErrGenerationDenied, file)
	}
	cleaned := path.Clean(filepath.ToSlash(trimmed))
	if cleaned == "." || strings.HasPrefix(cleaned, "../") || strings.Contains(cleaned, "/../") {
		return "", fmt.Errorf("%w: file=%q escapes target", ErrGenerationDenied, file)
	}
	allowed := false
	first := strings.SplitN(cleaned, "/", 2)[0]
	for _, subdir := range policy.AllowedSubdirs {
		if first == subdir {
			allowed = true
			break
		}
	}
	if !allowed {
		return "", fmt.Errorf("%w: file=%q outside %v", ErrGenerationDenied, file, policy.AllowedSubdirs)
	}
	rest := strings.TrimPrefix(cleaned, first+"/")
	relative := path.Join(policy.Root, first, plugin, rest)
	if IsTrustedCorePath(relative) {
		return "", fmt.Errorf("%w: path=%q", ErrGenerationProtected, relative)
	}
	return relative, nil
}

type GenerationFS interface {
	Exists(path string) (bool, error)
	WriteFile(path string, data []byte) error
}

func WriteGeneratedFile(ctx context.Context, policy GenerationPolicy, fs GenerationFS, plugin, file string, content []byte) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	policy = policy.normalized()
	if fs == nil {
		return "", fmt.Errorf("%w: filesystem is nil", ErrGenerationInvalid)
	}
	target, err := ResolveGenerationTarget(policy, plugin, file)
	if err != nil {
		return "", err
	}
	if len(content) > policy.MaxBytes {
		return "", fmt.Errorf("%w: bytes=%d limit=%d", ErrGenerationTooLarge, len(content), policy.MaxBytes)
	}
	exists, err := fs.Exists(target)
	if err != nil {
		return "", err
	}
	if exists && !policy.AllowOverwrite {
		return "", fmt.Errorf("%w: path=%s", ErrGenerationExists, target)
	}
	if err := fs.WriteFile(target, content); err != nil {
		return "", err
	}
	return target, nil
}
