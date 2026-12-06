package dev_mode

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/script_host"
)

type RevisionID string

type Revision struct {
	RevisionID      RevisionID
	WorkspaceID     WorkspaceID
	ManifestHash    string
	SourceHash      string
	ArtifactHash    string
	BuiltAt         time.Time
	BuildDurationMs int64
	ArtifactPath    string
	Errors          []BuildError
	Warnings        []string
	Status          RevisionStatus
}

type RevisionStatus string

const (
	RevisionStatusBuilding  RevisionStatus = "building"
	RevisionStatusSucceeded RevisionStatus = "succeeded"
	RevisionStatusFailed    RevisionStatus = "failed"
	RevisionStatusStale     RevisionStatus = "stale"
)

type BuildError struct {
	File    string
	Line    int
	Column  int
	Message string
	Code    string
}

type BuildOptions struct {
	Watch            bool
	SourceMap        bool
	Deterministic    bool
	IncludeResources bool
	OutDir           string
}

type RebuildPipeline struct {
	mu                      sync.Mutex
	registry                *WorkspaceRegistry
	revisions               map[WorkspaceID]RevisionID
	building                map[WorkspaceID]bool
	history                 map[WorkspaceID][]Revision
	maxHistory              int
	nodeEnvironmentResolver script_host.NodeEnvironmentResolver
	tscPath                 string
}

func NewRebuildPipeline(nodeResolver script_host.NodeEnvironmentResolver) *RebuildPipeline {
	if nodeResolver == nil {
		nodeResolver = script_host.UnavailableNodeResolver()
	}
	return &RebuildPipeline{
		revisions:               make(map[WorkspaceID]RevisionID),
		building:                make(map[WorkspaceID]bool),
		history:                 make(map[WorkspaceID][]Revision),
		maxHistory:              10,
		nodeEnvironmentResolver: nodeResolver,
	}
}

func (p *RebuildPipeline) WithRegistry(r *WorkspaceRegistry) *RebuildPipeline {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.registry = r
	return p
}

func (p *RebuildPipeline) SetTscPath(path string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.tscPath = path
}

var (
	ErrBuildInProgress       = errors.New("dev_mode: build already in progress")
	ErrBuildFailed           = errors.New("dev_mode: build failed")
	ErrNoSourceFiles         = errors.New("dev_mode: no source files found")
	ErrRegistryNotConfigured = errors.New("dev_mode: registry not configured")
)

func (p *RebuildPipeline) Build(ctx context.Context, id WorkspaceID, opts BuildOptions) (*Revision, error) {
	p.mu.Lock()
	if p.building[id] {
		p.mu.Unlock()
		return nil, fmt.Errorf("%w: %s", ErrBuildInProgress, id)
	}
	p.building[id] = true
	registry := p.registry
	p.mu.Unlock()

	defer func() {
		p.mu.Lock()
		delete(p.building, id)
		p.mu.Unlock()
	}()

	if registry == nil {
		return nil, ErrRegistryNotConfigured
	}

	ws, err := registry.Get(id)
	if err != nil {
		return nil, err
	}

	start := time.Now()
	revID := newRevisionID(ws, start)
	rev := Revision{
		RevisionID:  revID,
		WorkspaceID: id,
		Status:      RevisionStatusBuilding,
		BuiltAt:     start,
	}
	failBuild := func(code, file string, err error) (*Revision, error) {
		rev.Status = RevisionStatusFailed
		rev.Errors = append(rev.Errors, BuildError{File: file, Message: err.Error(), Code: code})
		rev.BuildDurationMs = time.Since(start).Milliseconds()
		p.commitRevision(id, rev)
		return &rev, fmt.Errorf("%w: %w", ErrBuildFailed, err)
	}

	manifestHash, err := hashFile(ws.ManifestPath)
	if err != nil {
		rev.Status = RevisionStatusFailed
		rev.Errors = append(rev.Errors, BuildError{
			File:    ws.ManifestPath,
			Message: err.Error(),
			Code:    "manifest_hash_failed",
		})
		p.commitRevision(id, rev)
		return &rev, fmt.Errorf("%w: manifest hash: %w", ErrBuildFailed, err)
	}
	rev.ManifestHash = manifestHash

	if opts.OutDir == "" {
		opts.OutDir = filepath.Join(ws.PathReference, "dist")
	}
	rootAbs, err := resolveBuildPath(ws.PathReference)
	if err != nil {
		return failBuild("workspace_path_invalid", ws.PathReference, fmt.Errorf("resolve workspace path: %w", err))
	}
	outAbs, err := resolveBuildPath(opts.OutDir)
	if err != nil {
		return failBuild("output_path_invalid", opts.OutDir, fmt.Errorf("resolve output path: %w", err))
	}
	if rel, err := filepath.Rel(outAbs, rootAbs); err != nil {
		return failBuild("output_path_invalid", outAbs, fmt.Errorf("compare output path: %w", err))
	} else if rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))) {
		return failBuild("output_path_invalid", outAbs, fmt.Errorf("output path %q contains workspace %q", outAbs, rootAbs))
	}
	if rel, err := filepath.Rel(rootAbs, outAbs); err != nil {
		return failBuild("output_path_invalid", outAbs, fmt.Errorf("compare output path: %w", err))
	} else if rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		first := strings.Split(rel, string(filepath.Separator))[0]
		if first != "dist" && !strings.HasPrefix(first, "dist-candidate-") {
			return failBuild("output_path_invalid", outAbs, fmt.Errorf("output path %q overlaps workspace source", outAbs))
		}
	}
	sourceHash, sourceFiles, err := hashSourceTree(rootAbs, outAbs)
	if err != nil {
		rev.Status = RevisionStatusFailed
		rev.Errors = append(rev.Errors, BuildError{
			Message: err.Error(),
			Code:    "source_hash_failed",
		})
		p.commitRevision(id, rev)
		return &rev, fmt.Errorf("%w: hash source tree: %w", ErrBuildFailed, err)
	}
	if len(sourceFiles) == 0 {
		rev.Status = RevisionStatusFailed
		rev.Errors = append(rev.Errors, BuildError{
			Message: "no source files found in workspace",
			Code:    "no_source_files",
		})
		p.commitRevision(id, rev)
		return &rev, ErrNoSourceFiles
	}
	rev.SourceHash = sourceHash

	opts.OutDir = outAbs
	if err := os.MkdirAll(opts.OutDir, 0o755); err != nil {
		rev.Status = RevisionStatusFailed
		rev.Errors = append(rev.Errors, BuildError{
			File:    opts.OutDir,
			Message: err.Error(),
			Code:    "out_dir_create_failed",
		})
		p.commitRevision(id, rev)
		return &rev, fmt.Errorf("%w: create output directory: %w", ErrBuildFailed, err)
	}

	for _, src := range sourceFiles {
		if err := ctx.Err(); err != nil {
			rev.ArtifactPath = opts.OutDir
			return failBuild("source_copy_canceled", src, err)
		}
		if err := copySourceToDist(rootAbs, src, opts.OutDir); err != nil {
			rev.Status = RevisionStatusFailed
			rev.Errors = append(rev.Errors, BuildError{File: src, Message: err.Error(), Code: "source_copy_failed"})
			rev.BuildDurationMs = time.Since(start).Milliseconds()
			rev.ArtifactPath = opts.OutDir
			p.commitRevision(id, rev)
			return &rev, fmt.Errorf("%w: copy source %s: %w", ErrBuildFailed, src, err)
		}
	}
	artifactHash, _, err := hashSourceTree(opts.OutDir, "")
	if err != nil {
		rev.ArtifactPath = opts.OutDir
		return failBuild("artifact_hash_failed", opts.OutDir, fmt.Errorf("hash candidate artifact: %w", err))
	}
	if artifactHash != sourceHash {
		rev.ArtifactPath = opts.OutDir
		return failBuild("artifact_hash_mismatch", opts.OutDir, fmt.Errorf("candidate artifact hash mismatch: source=%s artifact=%s", sourceHash, artifactHash))
	}

	tsErrors, compileErr := p.compileTypeScript(ctx, ws.PathReference, opts.OutDir)
	if compileErr != nil {
		rev.Errors = append(rev.Errors, tsErrors...)
		rev.Status = RevisionStatusFailed
		rev.BuildDurationMs = time.Since(start).Milliseconds()
		rev.ArtifactPath = opts.OutDir
		p.commitRevision(id, rev)
		return &rev, fmt.Errorf("%w: typescript compilation: %w", ErrBuildFailed, compileErr)
	}
	finalHash, err := HashBuildArtifact(ctx, opts.OutDir)
	if err != nil {
		rev.ArtifactPath = opts.OutDir
		return failBuild("final_artifact_hash_failed", opts.OutDir, err)
	}

	rev.ArtifactPath = opts.OutDir
	rev.ArtifactHash = finalHash
	rev.BuildDurationMs = time.Since(start).Milliseconds()
	rev.Status = RevisionStatusSucceeded

	p.commitRevision(id, rev)
	return &rev, nil
}

func (p *RebuildPipeline) BuildCandidate(ctx context.Context, id WorkspaceID, opts BuildOptions) (*Revision, error) {
	p.mu.Lock()
	registry := p.registry
	p.mu.Unlock()
	if registry == nil {
		return nil, ErrRegistryNotConfigured
	}
	ws, err := registry.Get(id)
	if err != nil {
		return nil, err
	}
	if opts.OutDir == "" {
		opts.OutDir = filepath.Join(ws.PathReference, fmt.Sprintf("dist-candidate-%d", time.Now().UnixNano()))
	}
	return p.Build(ctx, id, opts)
}

func (p *RebuildPipeline) compileTypeScript(ctx context.Context, workspacePath, outputPath string) ([]BuildError, error) {
	tsconfig := filepath.Join(workspacePath, "tsconfig.json")
	if _, err := os.Stat(tsconfig); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return []BuildError{{File: tsconfig, Message: err.Error(), Code: "typescript_config_stat_failed"}}, fmt.Errorf("stat typescript config: %w", err)
	}

	p.mu.Lock()
	tsc := p.tscPath
	resolver := p.nodeEnvironmentResolver
	p.mu.Unlock()

	if tsc == "" {
		candidates := []string{
			filepath.Join(workspacePath, "node_modules", "typescript", "bin", "tsc"),
			filepath.Join(workspacePath, "node_modules", "typescript", "bin", "tsc.js"),
		}
		tsc = ""
		for _, cand := range candidates {
			info, err := os.Stat(cand)
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return []BuildError{{File: cand, Message: err.Error(), Code: "typescript_compiler_stat_failed"}}, fmt.Errorf("stat typescript compiler: %w", err)
			}
			if err == nil && !info.IsDir() && isTSCJSFile(cand) {
				tsc = cand
				break
			}
		}
		if tsc == "" {
			err := errors.New("TypeScript compiler not found in workspace")
			return []BuildError{{
				Message: "TypeScript compiler not found in workspace",
				Code:    "typescript_compiler_not_found",
			}}, err
		}
	} else {
		if err := validateTSCPath(tsc); err != nil {
			return []BuildError{{
				Message: err.Error(),
				Code:    "typescript_compiler_invalid",
			}}, err
		}
	}

	nodeEnv, err := resolver.Resolve(ctx)
	if err != nil {
		return []BuildError{{
			Message: fmt.Sprintf("node environment unavailable: %v", err),
			Code:    "node_environment_unavailable",
		}}, fmt.Errorf("node environment unavailable: %w", err)
	}

	args := []string{tsc, "--project", workspacePath, "--outDir", outputPath, "--sourceMap"}
	cmd := exec.CommandContext(ctx, nodeEnv.NodeBinary, args...)
	cmd.Dir = workspacePath
	var combined bytes.Buffer
	cmd.Stdout = &combined
	cmd.Stderr = &combined
	runErr := cmd.Run()
	out := combined.String()
	if runErr != nil {
		errs := parseTSCErrors(out)
		if len(errs) == 0 {
			errs = []BuildError{{Message: fmt.Sprintf("tsc invocation failed: %v; output: %s", runErr, out), Code: "tsc_invoke_failed"}}
		}
		return errs, fmt.Errorf("tsc invocation failed: %w; output: %s", runErr, out)
	}
	if errs := parseTSCErrors(out); len(errs) > 0 {
		return errs, fmt.Errorf("tsc reported diagnostics: %s", out)
	}
	return nil, nil
}

func isTSCJSFile(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".js", ".mjs", ".cjs":
		return true
	}
	return false
}

func validateTSCPath(tsc string) error {
	tsc = strings.TrimSpace(tsc)
	if tsc == "" {
		return errors.New("tsc path is empty")
	}
	if !filepath.IsAbs(tsc) {
		return errors.New("tsc path must be absolute: " + tsc)
	}
	info, err := os.Stat(tsc)
	if err != nil {
		return fmt.Errorf("tsc path not found: %s: %w", tsc, err)
	}
	if info.IsDir() {
		return fmt.Errorf("tsc path is a directory: %s", tsc)
	}
	if !isTSCJSFile(tsc) {
		return fmt.Errorf("tsc path has unsupported extension: %s", filepath.Ext(tsc))
	}
	return nil
}

var tscErrorRe = regexp.MustCompile(`^(.+?)\((\d+),(\d+)\):\s+(error|warning)\s+(TS\d+):\s+(.+)$`)

func parseTSCErrors(out string) []BuildError {
	var errs []BuildError
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		m := tscErrorRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		if m[4] != "error" {
			continue
		}
		lineNo, _ := strconv.Atoi(m[2])
		colNo, _ := strconv.Atoi(m[3])
		errs = append(errs, BuildError{
			File:    m[1],
			Line:    lineNo,
			Column:  colNo,
			Code:    m[5],
			Message: m[6],
		})
	}
	return errs
}

func (p *RebuildPipeline) commitRevision(id WorkspaceID, rev Revision) {
	p.mu.Lock()
	defer p.mu.Unlock()
	history := p.history[id]
	history = append(history, rev)
	if len(history) > p.maxHistory {
		history = history[len(history)-p.maxHistory:]
	}
	p.history[id] = history
}

func (p *RebuildPipeline) PromoteRevision(id WorkspaceID, revID RevisionID) error {
	if p == nil {
		return fmt.Errorf("%w: pipeline is nil", ErrBuildFailed)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, rev := range p.history[id] {
		if rev.RevisionID == revID {
			if rev.Status == RevisionStatusFailed {
				return fmt.Errorf("%w: cannot promote failed revision %s", ErrBuildFailed, revID)
			}
			p.revisions[id] = revID
			return nil
		}
	}
	return fmt.Errorf("%w: revision %s not found for workspace %s", ErrBuildFailed, revID, id)
}

func (p *RebuildPipeline) CurrentRevision(id WorkspaceID) (Revision, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	revID, ok := p.revisions[id]
	if !ok {
		return Revision{}, false
	}
	for _, rev := range p.history[id] {
		if rev.RevisionID == revID {
			return rev, true
		}
	}
	return Revision{}, false
}

func (p *RebuildPipeline) History(id WorkspaceID) []Revision {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]Revision, len(p.history[id]))
	copy(out, p.history[id])
	return out
}

func (p *RebuildPipeline) MarkStale(id WorkspaceID) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	revID, ok := p.revisions[id]
	if !ok {
		return nil
	}
	history := p.history[id]
	for i := range history {
		if history[i].RevisionID == revID {
			history[i].Status = RevisionStatusStale
			break
		}
	}
	return nil
}

func newRevisionID(ws *DevelopmentWorkspace, t time.Time) RevisionID {
	seed := fmt.Sprintf("%s|%s|%d", ws.WorkspaceID, ws.ExtensionID, t.UnixNano())
	sum := sha256.Sum256([]byte(seed))
	return RevisionID(hex.EncodeToString(sum[:8]))
}

func hashFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func resolveBuildPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	current := abs
	var missing []string
	for {
		resolved, err := filepath.EvalSymlinks(current)
		if err == nil {
			for i := len(missing) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, missing[i])
			}
			return resolved, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", err
		}
		missing = append(missing, filepath.Base(current))
		current = parent
	}
}

func hashSourceTree(root, output string) (string, []string, error) {
	var files []string
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			rel, relErr := filepath.Rel(root, path)
			if relErr != nil {
				return relErr
			}
			if path == output || rel == "node_modules" || rel == "dist" || rel == "package" || rel == ".git" || (filepath.Dir(rel) == "." && strings.HasPrefix(rel, "dist-candidate-")) {
				return filepath.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(path))
		if ext == ".ts" || ext == ".tsx" || ext == ".js" || ext == ".mjs" || ext == ".cjs" || ext == ".json" {
			if !info.Mode().IsRegular() {
				return fmt.Errorf("dev_mode: source is not a regular file: %s", path)
			}
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return "", nil, err
	}
	if len(files) == 0 {
		return "", nil, nil
	}
	sort.Strings(files)
	h := sha256.New()
	for _, f := range files {
		rel, err := filepath.Rel(root, f)
		if err != nil {
			return "", nil, err
		}
		h.Write([]byte(filepath.ToSlash(rel)))
		h.Write([]byte{0})
		data, err := os.ReadFile(f)
		if err != nil {
			return "", nil, err
		}
		h.Write(data)
		h.Write([]byte{0})
	}
	sum := h.Sum(nil)
	return hex.EncodeToString(sum), files, nil
}

func copySourceToDist(root, src, outDir string) error {
	rel, err := filepath.Rel(root, src)
	if err != nil {
		return err
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return fmt.Errorf("dev_mode: source %q is outside workspace %q", src, root)
	}
	dst := filepath.Join(outDir, rel)
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0o644)
}
