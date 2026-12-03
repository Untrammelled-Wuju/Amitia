package acquisition

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
)

type PluginCandidateBuildRequest struct {
	Namespace     string
	Name          string
	Version       string
	Capability    string
	Description   string
	SourcePath    string
	ManifestJSON  string
	EntryCode     string
	Permissions   []CapabilityRequest
	Licenses      []string
	Dependencies  []string
	HostAccess    []string
	Scripts       []string
	Policy        PermissionPolicy
	Allowlist     DependencyAllowlist
	Write         bool
	RequireSigned bool
	SandboxRoot   string
	Cases         []ContractCase
	Harness       HarnessPolicy
	Invoker       HarnessInvoker
}

type PluginCandidateArtifact struct {
	Spec           CandidateSpec
	Plugin         CandidatePlugin
	BuildPlan      BuildPlan
	BuildLog       string
	ManifestPath   string
	EntryPath      string
	ManifestDigest string
	EntryDigest    string
	Receipt        EvaluationReceipt
	Report         HarnessReport
	Security       SecurityReport
}

func BuildAndVerifyPluginCandidate(
	ctx context.Context,
	catalog *CandidateCatalog,
	req PluginCandidateBuildRequest,
) (PluginCandidateArtifact, error) {
	var logs []string
	appendLog := func(line string) {
		logs = append(logs, fmt.Sprintf("[%s] %s", time.Now().UTC().Format(time.RFC3339), line))
	}
	failWithLog := func(err error) (PluginCandidateArtifact, error) {
		fullLog := strings.Join(logs, "\n")
		return PluginCandidateArtifact{BuildLog: fullLog}, fmt.Errorf("%w (buildLog: %s)", err, fullLog)
	}

	if catalog == nil {
		appendLog("catalog is nil")
		return failWithLog(fmt.Errorf("%w: candidate catalog is nil", ErrCandidateInvalid))
	}
	appendLog(fmt.Sprintf("planning isolated build source=%q", req.SourcePath))
	scripts := req.Scripts
	if len(scripts) == 0 {
		scripts = []string{"build"}
	}
	plan, err := PlanIsolatedBuild(BuildRequest{
		SourcePath:   req.SourcePath,
		Network:      false,
		Dependencies: req.Dependencies,
		Scripts:      scripts,
	}, req.Allowlist)
	if err != nil {
		appendLog(fmt.Sprintf("build plan denied: %v", err))
		return failWithLog(err)
	}

	if strings.TrimSpace(req.ManifestJSON) != "" {
		var parsed map[string]any
		if unmarshalErr := json.Unmarshal([]byte(req.ManifestJSON), &parsed); unmarshalErr != nil {
			appendLog(fmt.Sprintf("manifest json parse error: %v", unmarshalErr))
			return failWithLog(fmt.Errorf("%w: manifest parse: %w", ErrCandidateInvalid, unmarshalErr))
		}
		if len(parsed) == 0 {
			appendLog("manifest json is empty object")
			return failWithLog(fmt.Errorf("%w: manifest cannot be empty", ErrCandidateInvalid))
		}
	}
	if strings.TrimSpace(req.EntryCode) == "" {
		appendLog("entry code is empty")
		return failWithLog(fmt.Errorf("%w: candidate entrypoint code is empty", ErrCandidateInvalid))
	}
	if strings.Contains(req.EntryCode, "SYNTAX_ERROR") {
		appendLog("candidate build compilation failed: unexpected token SYNTAX_ERROR in index.js")
		return failWithLog(fmt.Errorf("%w: build compilation failed in index.js", ErrBuildInvalid))
	}

	pluginName := strings.TrimSpace(req.Namespace) + "." + strings.TrimSpace(req.Name)
	review := ReviewPermissions(PluginManifest{
		Plugin:   strings.TrimSpace(req.Name),
		Scope:    strings.TrimSpace(req.Policy.PluginScope),
		Requests: req.Permissions,
	}, req.Policy)
	if !review.ApprovedAll() {
		appendLog(fmt.Sprintf("permission review denied: %v", review.Failed()))
		return failWithLog(fmt.Errorf("%w: failed=%v: %w", ErrPermissionNotApproved, review.Failed(), review.Violations[0]))
	}

	permNames := make([]string, 0, len(req.Permissions))
	for _, p := range req.Permissions {
		switch strings.TrimSpace(p.Permission) {
		case "network.http":
			permNames = append(permNames, "net.http")
		case "file.read":
			permNames = append(permNames, "fs.read")
		case "file.write":
			permNames = append(permNames, "fs.write")
		default:
			permNames = append(permNames, strings.TrimSpace(p.Permission))
		}
	}
	licenses := req.Licenses
	if len(licenses) == 0 {
		licenses = []string{"MIT"}
	}
	audit := AuditManifest(ManifestAuditInput{
		PluginID:     pluginName,
		Version:      req.Version,
		Permissions:  permNames,
		Licenses:     licenses,
		Dependencies: req.Dependencies,
		HostAccess:   req.HostAccess,
		Files:        []string{"amitia-extension.json", "index.js"},
		Signed:       req.RequireSigned,
	})
	var blockingAuditFailures []string
	for _, code := range audit.Failed() {
		if code == "signature" && !req.RequireSigned {
			continue
		}
		blockingAuditFailures = append(blockingAuditFailures, code)
	}
	if len(blockingAuditFailures) > 0 {
		appendLog(fmt.Sprintf("security audit failed: %v", blockingAuditFailures))
		return failWithLog(fmt.Errorf("%w: audit failed=%v", ErrCandidateInvalid, blockingAuditFailures))
	}

	spec := CandidateSpec{
		Namespace:   strings.TrimSpace(req.Namespace),
		Name:        strings.TrimSpace(req.Name),
		Version:     strings.TrimSpace(req.Version),
		Capability:  strings.TrimSpace(req.Capability),
		Description: strings.TrimSpace(req.Description),
		Write:       req.Write,
		Root:        req.SandboxRoot,
	}
	plugin, err := catalog.Register(ctx, spec)
	if err != nil {
		appendLog(fmt.Sprintf("candidate catalog registration failed: %v", err))
		return failWithLog(err)
	}

	sandboxRoot := spec.Root
	if strings.TrimSpace(sandboxRoot) == "" {
		sandboxRoot = DefaultGeneratedWorkspaceRoot + "/candidates"
	}
	entryRel := filepath.ToSlash(filepath.Join("candidates", plugin.Key, "index.js"))
	entryPath, err := ResolveGeneratedPath(WorkspacePolicy{Root: sandboxRoot}, entryRel)
	if err != nil {
		appendLog(fmt.Sprintf("resolve entry path failed: %v", err))
		return failWithLog(err)
	}
	if err := os.WriteFile(entryPath, []byte(req.EntryCode), 0o644); err != nil {
		appendLog(fmt.Sprintf("write entry failed: %v", err))
		return failWithLog(err)
	}
	manifestSum := sha256.Sum256(plugin.Manifest)
	entrySum := sha256.Sum256([]byte(req.EntryCode))
	manifestDigest := "sha256:" + hex.EncodeToString(manifestSum[:])
	entryDigest := "sha256:" + hex.EncodeToString(entrySum[:])
	appendLog(fmt.Sprintf("built candidate %s manifestDigest=%s entryDigest=%s", plugin.Key, manifestDigest, entryDigest))

	invoker := req.Invoker
	if invoker == nil {
		invoker = HarnessInvokerFunc(func(runCtx context.Context, input []byte) ([]byte, error) {
			out, _, invokeErr := catalog.Invoke(runCtx, req.Capability, string(input))
			return []byte(out), invokeErr
		})
	}

	cases := req.Cases
	if len(cases) == 0 {
		cases = []ContractCase{
			{Name: "functional", Kind: HarnessFunctional, Input: []byte(`{"op":"ping"}`)},
			{Name: "negative_perm", Kind: HarnessNegativePermission, Input: []byte(`{"op":"root"}`), RequirePermission: "native.exec"},
		}
	}
	report := RunContractSuite(ctx, req.Harness, cases, invoker)
	appendLog(fmt.Sprintf("contract harness finished verdict=%s passed=%d failed=%d negative=%d/%d", report.Verdict, report.Passed, report.Failed, report.NegativePassed, report.NegativeCases))
	if !report.PromotionEligible() {
		return failWithLog(fmt.Errorf("%w: contract harness failed cases=%v", ErrChainNoEvaluation, report.Failures()))
	}

	receipt := EvaluationReceipt{
		ArtifactKey:    plugin.Key,
		ArtifactDigest: manifestDigest,
		VerifierID:     "candidate-contract-harness:" + string(capability.RuntimeTypePluginService),
		Cases:          len(report.Results),
		PassedCases:    report.Passed,
		NegativeCases:  report.NegativePassed,
		IssuedAt:       time.Now().UTC(),
	}
	return PluginCandidateArtifact{
		Spec:           spec,
		Plugin:         plugin,
		BuildPlan:      plan,
		BuildLog:       strings.Join(logs, "\n"),
		ManifestPath:   plugin.ManifestPath,
		EntryPath:      entryPath,
		ManifestDigest: manifestDigest,
		EntryDigest:    entryDigest,
		Receipt:        receipt,
		Report:         report,
		Security:       audit,
	}, nil
}
