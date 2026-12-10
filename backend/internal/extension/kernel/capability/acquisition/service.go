package acquisition

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/u-ai/backend/internal/execution"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/runtimeidentity"
	amitialog "log"
)

// ProviderLifecyclePort is the minimal interface AcquisitionService needs to
// trigger provider enablement without fabricating ProviderInstance directly.
// The real implementation lives in capability.ProviderLifecycleService.
type ProviderLifecyclePort interface {
	Enable(providerID capability.ProviderID) error
	Disable(providerID capability.ProviderID) error
}

// AcquisitionDependencies holds all required dependencies for constructing
// an AcquisitionService. All fields must be non-nil for production use.
type AcquisitionDependencies struct {
	CapabilityService *capability.CapabilityService
	ProviderRegistry  *capability.ProviderRegistry
	SourceRegistry    *SourceRegistry
	InstallerRegistry *InstallerRegistry
	PolicyEngine      *PolicyEngine
	DeploymentPlanner *DeploymentPlanner
	ProviderLifecycle ProviderLifecyclePort
	Execution         ExecutionPort
	ResumeRepo        execution.ResumeRepository
}

// AcquisitionService orchestrates the full capability acquisition lifecycle:
// finding candidates, evaluating policy, executing installation/enablement,
// and verifying that the acquired capability becomes executable.
type AcquisitionService struct {
	planner           *Planner
	registry          *SourceRegistry
	installerRegistry *InstallerRegistry
	mu                sync.RWMutex
	resumeContexts    map[string]CapabilityResumeContext
	discovered        map[string]discoveredCandidate
	capabilityService *capability.CapabilityService
	providerRegistry  *capability.ProviderRegistry
	providerLifecycle ProviderLifecyclePort
	execution         ExecutionPort
	resumeRepo        execution.ResumeRepository
}

// NewAcquisitionService creates an AcquisitionService with explicitly provided
// dependencies. This is the canonical production constructor.
func NewAcquisitionService(deps AcquisitionDependencies) (*AcquisitionService, error) {
	if deps.CapabilityService == nil {
		return nil, errors.New("acquisition: CapabilityService is required")
	}
	if deps.ProviderRegistry == nil {
		return nil, errors.New("acquisition: ProviderRegistry is required")
	}
	if deps.SourceRegistry == nil {
		return nil, errors.New("acquisition: SourceRegistry is required")
	}
	if deps.InstallerRegistry == nil {
		return nil, errors.New("acquisition: InstallerRegistry is required")
	}
	if deps.PolicyEngine == nil {
		return nil, errors.New("acquisition: PolicyEngine is required")
	}
	if deps.DeploymentPlanner == nil {
		return nil, errors.New("acquisition: DeploymentPlanner is required")
	}

	search := NewSourceSearchService(deps.SourceRegistry)
	planner := NewPlanner(search, deps.PolicyEngine, deps.DeploymentPlanner)

	return &AcquisitionService{
		planner:           planner,
		registry:          deps.SourceRegistry,
		installerRegistry: deps.InstallerRegistry,
		resumeContexts:    make(map[string]CapabilityResumeContext),
		discovered:        make(map[string]discoveredCandidate),
		capabilityService: deps.CapabilityService,
		providerRegistry:  deps.ProviderRegistry,
		providerLifecycle: deps.ProviderLifecycle,
		execution:         deps.Execution,
		resumeRepo:        deps.ResumeRepo,
	}, nil
}

// NewAcquisitionServiceWithRegistry creates an AcquisitionService using a
// pre-configured SourceRegistry. This is retained for test/compat purposes;
// production code should use NewAcquisitionService with full AcquisitionDependencies.
func NewAcquisitionServiceWithRegistry(registry *SourceRegistry, providerRegistry *capability.ProviderRegistry) (*AcquisitionService, error) {
	installerReg, err := NewInstallerRegistry(nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create installer registry: %w", err)
	}
	deps := AcquisitionDependencies{
		CapabilityService: nil,
		ProviderRegistry:  providerRegistry,
		SourceRegistry:    registry,
		InstallerRegistry: installerReg,
		PolicyEngine:      NewPolicyEngine(),
		DeploymentPlanner: NewDeploymentPlanner(),
	}
	return NewAcquisitionService(deps)
}

// SetExecution sets the execution port used to create child executions and
// resume contexts during the acquisition lifecycle.
func (s *AcquisitionService) SetExecution(port ExecutionPort) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.execution = port
}

// SetResumeRepo sets the resume repository used to persist acquisition resume
// contexts for cross-session recovery.
func (s *AcquisitionService) SetResumeRepo(repo execution.ResumeRepository) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.resumeRepo = repo
}

// SetCapabilityService sets the capability service used to check whether a
// capability is already executable.
func (s *AcquisitionService) SetCapabilityService(svc *capability.CapabilityService) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.capabilityService = svc
}

// SetProviderRegistry sets the provider registry used to enable providers.
func (s *AcquisitionService) SetProviderRegistry(reg *capability.ProviderRegistry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.providerRegistry = reg
}

// SetInstallerRegistry sets the installer registry used to dispatch install methods.
func (s *AcquisitionService) SetInstallerRegistry(reg *InstallerRegistry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.installerRegistry = reg
}

// RegisterSource adds a Source to the service's SourceRegistry so it will be
// consulted during FindCapabilities.
func (s *AcquisitionService) RegisterSource(src Source) {
	if src == nil {
		return
	}
	s.registry.Register(src)
}

// FindCapabilities searches all registered Sources for candidates that can
// satisfy the requested capability. Results are deduplicated and ranked by the
// CandidateScorer. The returned SearchResultSet contains the ranked candidate
// list without policy filtering.
func (s *AcquisitionService) FindCapabilities(ctx context.Context, request AcquisitionRequest) (*SearchResultSet, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if request.CapabilityID == "" {
		return nil, NewAcquisitionError("invalid_request", "capabilityId is required", nil)
	}

	resultSet := s.registry.SearchAll(ctx, request)
	resultSet.Candidates = RankCandidates(resultSet.Candidates, request)
	s.mu.Lock()
	if s.discovered == nil {
		s.discovered = make(map[string]discoveredCandidate)
	}
	for key, entry := range s.discovered {
		if time.Now().After(entry.ExpiresAt) {
			delete(s.discovered, key)
		}
	}
	for _, candidate := range resultSet.Candidates {
		if len(s.discovered) >= 1000 {
			for key := range s.discovered {
				delete(s.discovered, key)
				break
			}
		}
		s.discovered[discoveryKey(request, candidate.ID)] = discoveredCandidate{Candidate: candidate, ExpiresAt: time.Now().Add(10 * time.Minute)}
	}
	s.mu.Unlock()

	return &resultSet, nil
}

// Acquire executes the full acquisition pipeline for the requested capability:
//
//  1. Check whether the capability is already executable (skip if so).
//     If ExecContext is present, create a child execution for this acquisition.
//  2. Search Sources for candidate providers.
//  3. Deduplicate and rank candidates.
//  4. Plan the deployment target and evaluate policy for the top candidate.
//  5. If policy = Deny → return error.
//  6. If policy = RequireApproval && !yes → create pending resume, return ApprovalRequired.
//  7. If policy = AllowAuto || yes:
//     a. Execute the plan (install → enable → reconcile).
//     b. Verify the capability is executable.
//     c. On success → State = StateReady.
//     d. On failure → rollback, State = StateFailed.
func (s *AcquisitionService) Acquire(ctx context.Context, request AcquisitionRequest, yes bool) (*AcquisitionResult, error) {
	return s.acquireWithApproval(ctx, request, yes, "")
}

func acquisitionCandidateFingerprint(candidate CapabilityCandidate) string {
	data, err := json.Marshal(struct {
		ID           string
		Kind         CandidateKind
		Version      string
		Source       CandidateSource
		Trust        CandidateTrust
		Install      CandidateInstallDescriptor
		Permissions  []string
		Capabilities []capability.CapabilityID
		Runtime      CandidateRuntimeSupport
		Dependencies []CandidateDependency
		Metadata     map[string]any
	}{candidate.ID, candidate.Kind, candidate.Version, candidate.Source, candidate.Trust, candidate.Install, candidate.Permissions, candidate.Capabilities, candidate.Runtime, candidate.Dependencies, candidate.Metadata})
	if err != nil {
		return ""
	}
	fingerprint := sha256.Sum256(data)
	return hex.EncodeToString(fingerprint[:])
}

func (s *AcquisitionService) acquireWithApproval(ctx context.Context, request AcquisitionRequest, yes bool, approvalFingerprint string) (*AcquisitionResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if request.CapabilityID == "" {
		return nil, NewAcquisitionError("invalid_request", "capabilityId is required", nil)
	}
	if request.RequestedCandidateID != "" && request.Install == nil && request.SourceURI == "" {
		s.mu.RLock()
		entry, found := s.discovered[discoveryKey(request, request.RequestedCandidateID)]
		s.mu.RUnlock()
		if found && time.Now().Before(entry.ExpiresAt) && entry.Candidate.Install.Method != InstallEnableExisting && entry.Candidate.Install.Method != InstallGeneratedSkill {
			request.Install = &entry.Candidate.Install
			request.SourceURI = entry.Candidate.Source.URI
			request.ExtensionID = entry.Candidate.ExtensionID
			request.Version = entry.Candidate.Version
		}
	}

	// Create child execution if ExecContext is present.
	var acqExecCtx execution.ExecutionContext
	if request.ExecContext != nil && s.execution != nil {
		acqExecCtx = s.execution.CreateChildExecution(*request.ExecContext, "acquisition")
	}

	// Step 1: Check if the capability is already executable.
	s.mu.RLock()
	capSvc := s.capabilityService
	s.mu.RUnlock()

	// An explicit candidate request means the caller wants that concrete provider
	// enabled even when another provider already satisfies the same capability.
	// This is required for package-name activation (for example use_package).
	if request.RequestedCandidateID == "" && capSvc != nil && capSvc.HasExecutableProvider(request.CapabilityID) {
		result := &AcquisitionResult{
			State:         StateReady,
			Installed:     true,
			Enabled:       true,
			CapabilityIDs: []capability.CapabilityID{request.CapabilityID},
			Error:         "",
			CreatedAt:     time.Now(),
			UpdatedAt:     time.Now(),
		}
		if request.ExecContext != nil {
			result.ExecutionID = request.ExecContext.ExecutionID
		}
		if s.execution != nil {
			s.execution.CompleteExecution(acqExecCtx, "capability_already_executable")
		}
		return result, nil
	}

	// Step 2-4: Plan the acquisition (search, deduplicate, rank, plan target, evaluate policy).
	plan, err := s.planner.Plan(ctx, request)
	if err != nil {
		return nil, err
	}
	if approvalFingerprint != "" && (acquisitionCandidateFingerprint(plan.Candidate) != approvalFingerprint) {
		return nil, NewAcquisitionError("approval_candidate_changed", "The approved candidate changed; a new review is required", nil)
	}

	result := &AcquisitionResult{
		State:       StatePlanned,
		CandidateID: plan.Candidate.ID,
		Target:      plan.Target,
		CreatedAt:   time.Now(),
		UpdatedAt:   time.Now(),
	}

	// An explicit candidate is candidate-scoped, not capability-scoped. If that
	// exact provider is already executable, return Ready idempotently. This keeps
	// package-name activation from reinstalling/re-enabling an already active
	// Extension or MCP server while still allowing a different provider for the
	// same capability to be explicitly selected.
	if request.RequestedCandidateID != "" {
		if providerIDs := s.executableProviderIDsForCandidate(plan.Candidate, request.CapabilityID); len(providerIDs) > 0 {
			result.State = StateReady
			result.Installed = true
			result.Enabled = true
			result.ProviderIDs = providerIDs
			result.CapabilityIDs = []capability.CapabilityID{request.CapabilityID}
			result.UpdatedAt = time.Now()
			if request.ExecContext != nil {
				result.ExecutionID = request.ExecContext.ExecutionID
			}
			if s.execution != nil {
				s.execution.CompleteExecution(acqExecCtx, "requested_candidate_already_executable")
			}
			return result, nil
		}
	}

	// Step 5: If policy = Deny → return error.
	if plan.IsDenied() {
		result.State = StateFailed
		result.Error = fmt.Sprintf("candidate denied by policy: %v", plan.PolicyDecision.Reasons)
		result.UpdatedAt = time.Now()
		return result, ErrCandidateBlocked
	}

	// Step 6: If policy = RequireApproval && !yes → create pending resume, return ApprovalRequired.
	if plan.NeedsApproval() && !yes {
		request.RequestedCandidateID = plan.Candidate.ID
		if plan.Candidate.Install.Method != InstallEnableExisting && plan.Candidate.Install.Method != InstallGeneratedSkill {
			request.Install = &plan.Candidate.Install
			request.SourceURI = plan.Candidate.Source.URI
			request.ExtensionID = plan.Candidate.ExtensionID
			request.Version = plan.Candidate.Version
		}
		result.State = StateAwaitingApproval
		result.UpdatedAt = time.Now()

		resumeToken := generateResumeToken()
		result.ResumeToken = resumeToken

		resumeContext := CapabilityResumeContext{
			Request:                  &request,
			State:                    ResumePending,
			CapabilityID:             plan.Request.CapabilityID,
			AcquisitionTransactionID: resumeToken,
			ApprovalFingerprint:      acquisitionCandidateFingerprint(plan.Candidate),
			ConversationID:           request.ConversationID(),
			SpaceID:                  string(request.SpaceID),
			ExecContext:              request.ExecContext,
		}
		if resumeContext.ApprovalFingerprint == "" {
			return result, NewAcquisitionError("approval_candidate_invalid", "Cannot reliably fingerprint the capability candidate for review", nil)
		}
		s.mu.Lock()
		s.resumeContexts[resumeToken] = resumeContext
		s.mu.Unlock()

		if s.execution != nil && request.ExecContext != nil {
			resume, err := s.execution.CreateResume(acqExecCtx, execution.ResumeTypeCapabilityAcquisition, string(request.CapabilityID))
			if err == nil && resume != nil {
				result.ResumeID = resume.ResumeID
				if s.resumeRepo != nil {
					resume.RequiredCapabilityID = string(request.CapabilityID)
					resume.AcquisitionTransactionID = resumeToken
					if resume.Metadata == nil {
						resume.Metadata = map[string]any{}
					}
					resume.Metadata["conversationId"] = resumeContext.ConversationID
					resume.Metadata["spaceId"] = resumeContext.SpaceID
					resume.Metadata["executionId"] = acqExecCtx.ExecutionID
					resume.Metadata["approvalCandidateFingerprint"] = resumeContext.ApprovalFingerprint
					if savedRequest, safe := approvalRequestMetadata(request); !safe {
						resume.Metadata["requiresConfigurationResubmission"] = true
					} else {
						resume.Metadata["acquisitionRequest"] = savedRequest
					}
					if err := s.resumeRepo.Save(ctx, *resume); err != nil {
						s.mu.Lock()
						delete(s.resumeContexts, resumeToken)
						s.mu.Unlock()
						return result, err
					}
				}
			}
		}

		return result, ErrApprovalRequired
	}

	// Step 7: Execute the plan (install → enable → reconcile).
	result.State = StateInstalling
	result.UpdatedAt = time.Now()

	execErr := s.executePlan(ctx, plan)
	if execErr != nil {
		result.State = StateFailed
		result.Error = execErr.Error()
		result.UpdatedAt = time.Now()
		// Persist the installed capability to the result for rollback
		result.InstalledCapability = plan.InstalledCapability
		result.Provisioning = plan.InstalledCapability.Provisioning

		// Attempt rollback.
		if rollbackErr := s.rollbackPlan(ctx, plan); rollbackErr != nil {
			result.Warnings = append(result.Warnings, "rollback also failed: "+rollbackErr.Error())
			result.State = StateRolledBack
		}
		if s.execution != nil {
			s.execution.CompleteExecution(acqExecCtx, "acquisition_failed: "+execErr.Error())
		}
		return result, execErr
	}

	// Persist the installed capability to the result
	result.InstalledCapability = plan.InstalledCapability
	result.Provisioning = plan.InstalledCapability.Provisioning

	// Step 7b: Verify executable state through the authoritative registry. For
	// an explicit candidate request, success is candidate-scoped: another
	// provider that happens to expose the same capability must not make this
	// acquisition look successful.
	verified := false
	if installOnly, _ := plan.Candidate.Metadata["installOnly"].(bool); installOnly && plan.Candidate.Install.Method == InstallExtension {
		result.State = StateInstalledOnly
		result.Installed = true
		result.Enabled = false
		result.CapabilityIDs = plan.Candidate.Capabilities
		result.Warnings = append(result.Warnings, "package installed and verified; configure and enable its runtime before using its capabilities")
		result.UpdatedAt = time.Now()
		if s.execution != nil {
			s.execution.CompleteExecution(acqExecCtx, "acquisition_completed: "+string(result.State))
		}
		return result, nil
	}
	if ready, verifyErr := s.verifyInstalled(ctx, plan); verifyErr != nil {
		result.State = StateFailed
		result.Error = verifyErr.Error()
		if rollbackErr := s.rollbackPlan(ctx, plan); rollbackErr != nil {
			result.Warnings = append(result.Warnings, "rollback also failed: "+rollbackErr.Error())
		}
		if s.execution != nil {
			s.execution.CompleteExecution(acqExecCtx, "acquisition_failed: "+verifyErr.Error())
		}
		return result, verifyErr
	} else if ready {
		verified = true
	} else if request.RequestedCandidateID != "" {
		providerIDs := s.executableProviderIDsForCandidate(plan.Candidate, request.CapabilityID)
		if len(providerIDs) > 0 {
			verified = true
			result.ProviderIDs = providerIDs
		}
	} else if capSvc != nil && capSvc.HasExecutableProvider(request.CapabilityID) {
		verified = true
	}

	if verified {
		result.State = StateReady
		result.Installed = true
		result.Enabled = true
		result.CapabilityIDs = []capability.CapabilityID{request.CapabilityID}
	} else {
		// Plan steps completed but authoritative state has not yet produced the
		// requested executable provider. Do NOT fabricate Ready here.
		result.State = StateReconciling
		result.Installed = true
		result.Enabled = false
		result.CapabilityIDs = []capability.CapabilityID{request.CapabilityID}
		result.Warnings = append(result.Warnings, "plan executed but requested executable provider not yet reconciled")
	}

	result.UpdatedAt = time.Now()
	if s.execution != nil {
		s.execution.CompleteExecution(acqExecCtx, "acquisition_completed: "+string(result.State))
	}
	return result, nil
}

func (s *AcquisitionService) executableProviderIDsForCandidate(candidate CapabilityCandidate, capabilityID capability.CapabilityID) []capability.ProviderID {
	if s == nil || s.providerRegistry == nil || capabilityID == "" {
		return nil
	}

	seen := make(map[capability.ProviderID]struct{})
	providerIDs := make([]capability.ProviderID, 0)
	appendIfExecutable := func(instance *capability.CapabilityProviderInstance) {
		if instance == nil || !instance.IsExecutable() {
			return
		}
		definition, ok := s.providerRegistry.GetByID(instance.ProviderID)
		if !ok || definition == nil || !candidateMatchesProvider(candidate, definition) {
			return
		}
		if _, exists := seen[instance.ProviderID]; exists {
			return
		}
		seen[instance.ProviderID] = struct{}{}
		providerIDs = append(providerIDs, instance.ProviderID)
	}

	if candidate.Kind == CandidateMCP {
		// MCP package discovery uses a server-level synthetic capability
		// (mcp.server.<name>), while executable provider definitions are emitted
		// per concrete MCP tool (mcp/<server>/<tool>). Verify server activation by
		// matching executable MCP providers to the requested server identity.
		for _, definition := range s.providerRegistry.ListAllProviders() {
			if definition == nil || !candidateMatchesProvider(candidate, definition) {
				continue
			}
			for _, instance := range s.providerRegistry.ListInstancesByProvider(definition.ID) {
				appendIfExecutable(instance)
			}
		}
		return providerIDs
	}

	for _, instance := range s.providerRegistry.ListExecutableInstances(capabilityID) {
		appendIfExecutable(instance)
	}
	return providerIDs
}

func candidateHasConcreteProviderIdentity(candidate CapabilityCandidate) bool {
	switch candidate.Kind {
	case CandidateInstalledExtension, CandidateExtensionPackage, CandidateMCP:
		return true
	default:
		return false
	}
}

func candidateMatchesProvider(candidate CapabilityCandidate, definition *capability.CapabilityProviderDefinition) bool {
	if definition == nil {
		return false
	}

	equal := func(a, b string) bool {
		return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b)) && strings.TrimSpace(a) != ""
	}

	switch candidate.Kind {
	case CandidateInstalledExtension:
		return equal(candidate.ID, string(definition.ID))
	case CandidateExtensionPackage:
		extensionID := candidate.ID
		if candidate.Metadata != nil {
			if value, ok := candidate.Metadata["extensionId"].(string); ok && strings.TrimSpace(value) != "" {
				extensionID = value
			}
		}
		return equal(extensionID, definition.ExtensionID)
	case CandidateMCP:
		if definition.Runtime.RuntimeType != capability.RuntimeTypeMCP {
			return false
		}
		identifiers := []string{candidate.ID, candidate.Name}
		if candidate.Install.MCP != nil {
			identifiers = append(identifiers, candidate.Install.MCP.ServerName)
		}
		providerIdentifiers := []string{definition.Runtime.RuntimeID}
		if definition.Runtime.Metadata != nil {
			for _, key := range []string{"mcpServerId", "mcpServerName", "bindingId", "bindingID"} {
				if value, ok := definition.Runtime.Metadata[key].(string); ok {
					providerIdentifiers = append(providerIdentifiers, value)
				}
			}
		}
		if definition.Metadata != nil {
			for _, key := range []string{"mcpServerId", "mcpServerName", "bindingId", "bindingID"} {
				if value, ok := definition.Metadata[key].(string); ok {
					providerIdentifiers = append(providerIdentifiers, value)
				}
			}
		}
		for _, left := range identifiers {
			for _, right := range providerIdentifiers {
				if equal(left, right) {
					return true
				}
			}
		}
	}
	return false
}

// ResumeAcquire continues a previously suspended acquisition using the resume
// token. This is used when a user has granted approval for a capability that
// was awaiting approval.
func approvalRequestMetadata(request AcquisitionRequest) (AcquisitionRequest, bool) {
	request.ExecContext = nil
	if request.Install != nil && request.Install.MCP != nil && len(request.Install.MCP.Env) > 0 {
		return AcquisitionRequest{}, false
	}
	return request, true
}

func (s *AcquisitionService) ResumeAcquire(ctx context.Context, resumeToken string, spaceIDs ...string) (*AcquisitionResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	s.mu.Lock()
	resumeCtx, ok := s.resumeContexts[resumeToken]
	if !ok {
		s.mu.Unlock()
		if s.resumeRepo != nil {
			persisted, err := s.resumeRepo.GetByAcquisitionTransactionID(ctx, resumeToken)
			if err == nil && persisted != nil {
				restoredExec := &execution.ExecutionContext{
					ExecutionID:       persisted.ParentExecutionID,
					RootExecutionID:   persisted.RootExecutionID,
					ParentExecutionID: persisted.ParentExecutionID,
					Source:            "capability_resume",
					CreatedAt:         time.Now().UTC(),
				}
				resumeCtx = CapabilityResumeContext{
					CapabilityID:             capability.CapabilityID(persisted.RequiredCapabilityID),
					AcquisitionTransactionID: persisted.AcquisitionTransactionID,
					State:                    ResumePending,
					ExecContext:              restoredExec,
				}
				if persisted.Metadata != nil {
					if fingerprint, ok := persisted.Metadata["approvalCandidateFingerprint"].(string); ok {
						resumeCtx.ApprovalFingerprint = fingerprint
					}
					if required, _ := persisted.Metadata["requiresConfigurationResubmission"].(bool); required {
						return nil, NewAcquisitionError("configuration_resubmission_required", "MCP configuration must be supplied again after restart; sensitive values are not stored in approval metadata", nil)
					}
					if value, exists := persisted.Metadata["acquisitionRequest"]; exists {
						raw, err := json.Marshal(value)
						if err != nil {
							return nil, err
						}
						var request AcquisitionRequest
						if err := json.Unmarshal(raw, &request); err != nil {
							return nil, err
						}
						request.ExecContext = restoredExec
						resumeCtx.Request = &request
					}
					if convID, ok := persisted.Metadata["conversationId"].(string); ok {
						resumeCtx.ConversationID = convID
						restoredExec.ConversationID = convID
					}
					if spaceID, ok := persisted.Metadata["spaceId"].(string); ok {
						resumeCtx.SpaceID = spaceID
						restoredExec.SpaceID = runtimeidentity.SpaceID(spaceID)
					}
				}
				ok = true
			}
		}
		if !ok {
			return nil, ErrResumeContextMissing
		}
	} else {
		if len(spaceIDs) > 0 && resumeCtx.SpaceID != spaceIDs[0] {
			s.mu.Unlock()
			return nil, NewAcquisitionError("resume_scope_forbidden", "Acquisition approval belongs to another space", nil)
		}
		delete(s.resumeContexts, resumeToken)
		s.mu.Unlock()
	}
	if len(spaceIDs) > 0 && resumeCtx.SpaceID != spaceIDs[0] {
		return nil, NewAcquisitionError("resume_scope_forbidden", "Acquisition approval belongs to another space", nil)
	}
	s.mu.Lock()
	delete(s.resumeContexts, resumeToken)
	s.mu.Unlock()

	if resumeCtx.State != ResumePending {
		return nil, NewAcquisitionError("invalid_resume_state",
			fmt.Sprintf("resume context is in state %s, expected pending", resumeCtx.State), nil)
	}

	request := AcquisitionRequest{
		CapabilityID: resumeCtx.CapabilityID,
		SpaceID:      runtimeidentity.SpaceID(resumeCtx.SpaceID),
		ExecContext:  resumeCtx.ExecContext,
	}
	if resumeCtx.Request == nil {
		return nil, NewAcquisitionError("approval_request_missing", "The original scoped acquisition request is unavailable; resubmit it for approval", nil)
	}
	request = *resumeCtx.Request
	if resumeCtx.SpaceID == "" || string(request.SpaceID) != resumeCtx.SpaceID || (resumeCtx.ConversationID != "" && request.ConversationID() != resumeCtx.ConversationID) {
		return nil, NewAcquisitionError("resume_scope_forbidden", "Acquisition approval no longer matches its original conversation or space", nil)
	}
	if request.CapabilityID != resumeCtx.CapabilityID {
		return nil, NewAcquisitionError("resume_scope_forbidden", "Acquisition approval capability changed", nil)
	}
	if resumeCtx.ApprovalFingerprint == "" {
		return nil, NewAcquisitionError("approval_candidate_missing", "The approved candidate evidence is missing; request approval again", nil)
	}

	persistedID := ""
	if s.resumeRepo != nil {
		persisted, err := s.resumeRepo.GetByAcquisitionTransactionID(ctx, resumeToken)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		if persisted != nil {
			if persisted.Type != execution.ResumeTypeCapabilityAcquisition || persisted.State != execution.ResumeStatePending || persisted.RequiredCapabilityID != string(request.CapabilityID) {
				return nil, NewAcquisitionError("approval_already_consumed", "Acquisition approval cannot be replayed", nil)
			}
			claimer, ok := s.resumeRepo.(interface {
				ClaimPending(context.Context, string) (bool, error)
			})
			if !ok {
				return nil, NewAcquisitionError("approval_claim_unavailable", "Durable approval requires an atomic claim", nil)
			}
			claimed, err := claimer.ClaimPending(ctx, persisted.ResumeID)
			if err != nil {
				return nil, err
			}
			if !claimed {
				return nil, NewAcquisitionError("approval_already_consumed", "Acquisition approval cannot be replayed", nil)
			}
			persistedID = persisted.ResumeID
		}
	}
	result, err := s.acquireWithApproval(ctx, request, true, resumeCtx.ApprovalFingerprint)
	if persistedID != "" {
		state, reason := execution.ResumeStateCompleted, ""
		if err != nil {
			state, reason = execution.ResumeStateFailed, err.Error()
		}
		persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if updateErr := s.resumeRepo.UpdateState(persistCtx, persistedID, state, reason); updateErr != nil {
			if err != nil {
				return result, errors.Join(err, updateErr)
			}
			return result, updateErr
		}
	}
	return result, err
}

// executePlan runs the ordered steps of an acquisition plan.
func (s *AcquisitionService) executePlan(ctx context.Context, plan *AcquisitionPlan) error {
	for i := range plan.Steps {
		step := &plan.Steps[i]
		if err := ctx.Err(); err != nil {
			return err
		}

		switch step.Action {
		case "install":
			result, err := s.executeInstall(ctx, plan.Candidate, plan.Target)
			if err != nil {
				return errors.Join(ErrInstallFailed, err)
			}
			plan.InstalledCapability = result
		case "enable":
			if installOnly, _ := plan.Candidate.Metadata["installOnly"].(bool); installOnly && plan.Candidate.Install.Method == InstallExtension {
				step.Completed = true
				continue
			}
			if ready, err := s.verifyInstalled(ctx, plan); err != nil {
				return err
			} else if ready {
				step.Completed = true
				continue
			}
			if err := s.executeEnable(ctx, plan.Candidate); err != nil {
				return errors.Join(ErrEnableFailed, err)
			}
		case "reconcile":
			if installOnly, _ := plan.Candidate.Metadata["installOnly"].(bool); installOnly && plan.Candidate.Install.Method == InstallExtension {
				installer, err := s.installerRegistry.Resolve(InstallExtension)
				if err != nil {
					return err
				}
				verifier, ok := installer.(interface {
					VerifyPackageInstalled(context.Context, InstalledCapability) (bool, error)
				})
				if !ok {
					return fmt.Errorf("package verification unavailable")
				}
				ready, err := verifier.VerifyPackageInstalled(ctx, plan.InstalledCapability)
				if err != nil {
					return err
				}
				if !ready {
					return fmt.Errorf("package installation did not complete")
				}
				step.Completed = true
				continue
			}
			if ready, err := s.verifyInstalled(ctx, plan); err != nil {
				return err
			} else if ready {
				step.Completed = true
				continue
			}
			if err := s.executeReconcile(ctx, plan.Candidate); err != nil {
				return errors.Join(ErrReconcileFailed, err)
			}
		case "await_approval":
		}

		step.Completed = true
	}

	return nil
}

type discoveredCandidate struct {
	Candidate CapabilityCandidate
	ExpiresAt time.Time
}

func discoveryKey(request AcquisitionRequest, id string) string {
	return string(request.SpaceID) + "\x00" + string(request.CapabilityID) + "\x00" + id
}

func (s *AcquisitionService) verifyInstalled(ctx context.Context, plan *AcquisitionPlan) (bool, error) {
	if plan.InstalledCapability.InstalledAt.IsZero() {
		return false, nil
	}
	installer, err := s.installerRegistry.Resolve(plan.Candidate.Install.Method)
	if err != nil {
		return false, err
	}
	if verifier, ok := installer.(InstalledCapabilityVerifier); ok {
		return verifier.VerifyInstalledCapability(ctx, plan.InstalledCapability)
	}
	return false, nil
}

// executeInstall performs the installation step for a candidate by dispatching
// to the registered Installer for the candidate's InstallMethod.
func (s *AcquisitionService) executeInstall(ctx context.Context, candidate CapabilityCandidate, target DeploymentTarget) (InstalledCapability, error) {
	s.mu.RLock()
	installerReg := s.installerRegistry
	s.mu.RUnlock()

	if installerReg == nil {
		return InstalledCapability{}, ErrInstallerRegistryUnavailable
	}

	installer, err := installerReg.Resolve(candidate.Install.Method)
	if err != nil {
		return InstalledCapability{}, errors.Join(ErrNoInstallerForMethod, err)
	}

	installed, err := installer.Install(ctx, candidate, target)
	if err != nil {
		return InstalledCapability{}, err
	}
	return installed, nil
}

// executeEnable triggers provider enablement via the authoritative lifecycle.
// It does NOT fabricate ProviderInstance directly; instead it delegates to the
// ProviderLifecyclePort so that the canonical lifecycle produces instances.
func (s *AcquisitionService) executeEnable(ctx context.Context, candidate CapabilityCandidate) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	s.mu.RLock()
	reg := s.providerRegistry
	capSvc := s.capabilityService
	lc := s.providerLifecycle
	s.mu.RUnlock()

	if reg == nil {
		return ErrProviderRegistryUnavailable
	}

	capID := capability.CapabilityID(candidate.ID)
	if len(candidate.Capabilities) > 0 {
		capID = candidate.Capabilities[0]
	}

	providerScoped := candidateHasConcreteProviderIdentity(candidate)
	if providerScoped {
		// A named package/server must be checked against its own provider identity.
		// An unrelated provider exposing the same capability must not suppress
		// enablement of the requested candidate.
		if len(s.executableProviderIDsForCandidate(candidate, capID)) > 0 {
			return nil
		}
	} else {
		if capSvc != nil && capSvc.HasExecutableProvider(capID) {
			return nil
		}
		if reg.CountExecutableInstances(capID) > 0 {
			return nil
		}
	}

	var defs []*capability.CapabilityProviderDefinition
	if providerScoped {
		for _, def := range reg.ListAllProviders() {
			if def != nil && candidateMatchesProvider(candidate, def) {
				defs = append(defs, def)
			}
		}
	} else {
		defs = reg.ListByCapability(capID)
	}
	if len(defs) == 0 {
		return ErrProviderDefinitionNotFound
	}

	for _, def := range defs {
		if err := s.enableProviderViaLifecycle(def, candidate, lc); err != nil {
			return err
		}
	}

	return nil
}

// enableProviderViaLifecycle enables a provider definition by delegating to the
// authoritative ProviderLifecyclePort. It does NOT fabricate ProviderInstance
// directly; Enable owns instance creation and state assignment.
func (s *AcquisitionService) enableProviderViaLifecycle(def *capability.CapabilityProviderDefinition, candidate CapabilityCandidate, lc ProviderLifecyclePort) error {
	if lc == nil {
		return fmt.Errorf("provider lifecycle not available for provider %s", def.ID)
	}

	return lc.Enable(def.ID)
}

// executeReconcile waits for the authoritative state to produce an executable
// provider instance with bounded waiting. It does NOT poll infinitely and does
// NOT fabricate success.
func (s *AcquisitionService) executeReconcile(ctx context.Context, candidate CapabilityCandidate) error {
	s.mu.RLock()
	reg := s.providerRegistry
	capSvc := s.capabilityService
	s.mu.RUnlock()

	if reg == nil {
		return ErrProviderRegistryUnavailable
	}

	capID := capability.CapabilityID(candidate.ID)
	if len(candidate.Capabilities) > 0 {
		capID = candidate.Capabilities[0]
	}
	providerScoped := candidateHasConcreteProviderIdentity(candidate)

	isReady := func() bool {
		if providerScoped {
			return len(s.executableProviderIDsForCandidate(candidate, capID)) > 0
		}
		if reg.CountExecutableInstances(capID) > 0 {
			return true
		}
		return capSvc != nil && capSvc.HasExecutableProvider(capID)
	}

	if isReady() {
		return nil
	}

	// Bounded waiting: poll with timeout for authoritative executable state.
	deadline := time.Now().Add(30 * time.Second)
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if isReady() {
				return nil
			}
			if time.Now().After(deadline) {
				return ErrReconcileTimeout
			}
		}
	}
}

// rollbackPlan attempts to undo the execution of a plan after a failure.
func (s *AcquisitionService) rollbackPlan(ctx context.Context, plan *AcquisitionPlan) error {
	s.mu.RLock()
	installerReg := s.installerRegistry
	s.mu.RUnlock()

	for i := len(plan.Steps) - 1; i >= 0; i-- {
		step := plan.Steps[i]
		if !step.Completed {
			continue
		}

		switch step.Action {
		case "install":
			if installerReg != nil {
				installer, err := installerReg.Resolve(plan.Candidate.Install.Method)
				if err == nil {
					if err := installer.Rollback(ctx, plan.InstalledCapability); err != nil {
						amitialog.Printf("[original-error] %v", err)
					}
				}
			}
		case "enable":
		}
	}
	return nil
}

// generateResumeToken produces a unique token used to resume a suspended
// acquisition after user approval.
func generateResumeToken() string {
	return fmt.Sprintf("resume_%d", time.Now().UnixNano())
}
