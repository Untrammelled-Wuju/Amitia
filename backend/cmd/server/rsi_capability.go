package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
	"github.com/u-ai/backend/internal/interaction"
	coresystem "github.com/u-ai/backend/internal/system"
	"strings"
	"time"
)

// SetSettingsCatalog replaces the process-local catalog with the shared one so
// RSI writes and batch config writes notify the same real consumers.
func (o *rsiOrchestrator) SetSettingsCatalog(catalog *coresystem.SettingsCatalog) {
	if o == nil || catalog == nil {
		return
	}
	o.mu.Lock()
	o.settingsCatalog = catalog
	o.mu.Unlock()
}

func (o *rsiOrchestrator) AcquireCapability(ctx context.Context, req RSIAcquireCapabilityRequest) (RSIAcquireCapabilityResponse, error) {
	if o == nil {
		return RSIAcquireCapabilityResponse{}, errors.New("rsi: orchestrator unavailable")
	}
	spec := acquisition.CandidateSpec{
		Namespace:   strings.TrimSpace(req.Namespace),
		Name:        strings.TrimSpace(req.Name),
		Version:     strings.TrimSpace(req.Version),
		Capability:  strings.TrimSpace(req.Capability),
		Description: strings.TrimSpace(req.Description),
		Write:       req.Write,
	}
	if spec.Namespace == "" {
		spec.Namespace = "rsi.local"
	}
	if spec.Version == "" {
		spec.Version = "1.0.0"
	}

	o.mu.Lock()
	simFixtures := o.simulationFixtures
	o.mu.Unlock()

	if !simFixtures && !req.ForceRebuild && o.kernelContainer != nil {
		capID := capability.ParseCapabilityID(spec.Capability)
		if o.kernelContainer.ToolRegistry != nil {
			if _, exists := o.kernelContainer.ToolRegistry.Get(ctx, spec.Capability); exists {
				return RSIAcquireCapabilityResponse{
					PluginKey:          "existing:" + spec.Capability,
					ReadOnly:           !spec.Write,
					ReusedExisting:     true,
					RegisteredInKernel: true,
					ReleaseStatus:      "existing",
				}, nil
			}
		}
		if o.kernelContainer.CapabilityProviders != nil {
			existingDefs := o.kernelContainer.CapabilityProviders.ListByCapability(capID)
			if len(existingDefs) > 0 {
				return RSIAcquireCapabilityResponse{
					PluginKey:          string(existingDefs[0].ID),
					ReadOnly:           !spec.Write,
					ReusedExisting:     true,
					RegisteredInKernel: true,
					ReleaseStatus:      "existing",
				}, nil
			}
		}
	}
	return o.acquireCapabilityProduction(ctx, req, spec)
}

func (o *rsiOrchestrator) acquireCapabilityProduction(ctx context.Context, req RSIAcquireCapabilityRequest, spec acquisition.CandidateSpec) (RSIAcquireCapabilityResponse, error) {
	if err := ctx.Err(); err != nil {
		return RSIAcquireCapabilityResponse{}, err
	}
	if req.HarnessInvoker != nil {
		return RSIAcquireCapabilityResponse{}, fmt.Errorf("%w: caller-provided harness invoker is not permitted in production capability acquisition", ErrProductionEvaluatorUnavailable)
	}
	simulated := o.simulationFixtures
	if simulated {
		if o.kernelContainer == nil || o.kernelContainer.AcquisitionService == nil {
			return RSIAcquireCapabilityResponse{}, fmt.Errorf("%w: plugin candidate execution, permission verification and installation are not connected", ErrProductionEvaluatorUnavailable)
		}
	} else if o.kernelContainer == nil || o.kernelContainer.AcquisitionService == nil ||
		o.kernelContainer.RuntimeSupervisor == nil ||
		o.kernelContainer.CandidateMgr == nil ||
		o.kernelContainer.ContributionInstaller == nil ||
		o.kernelContainer.UpdateGenerationMgr == nil ||
		o.kernelContainer.DevModeRegistry == nil ||
		o.kernelContainer.DevModePipeline == nil {
		return RSIAcquireCapabilityResponse{}, fmt.Errorf("%w: plugin candidate execution, permission verification and installation are not connected", ErrProductionEvaluatorUnavailable)
	}
	if !simulated && (strings.TrimSpace(req.ManifestJSON) == "" || strings.TrimSpace(req.EntryCode) == "") {
		return RSIAcquireCapabilityResponse{}, fmt.Errorf("%w: plugin candidate execution, permission verification and installation are not connected", ErrProductionEvaluatorUnavailable)
	}
	trustedCaseSource := ""
	if !simulated {
		if o.trustedCases == nil {
			return RSIAcquireCapabilityResponse{}, fmt.Errorf("%w: plugin candidate execution, permission verification and installation are not connected", ErrProductionEvaluatorUnavailable)
		}
		probeCases, source, probeErr := o.productionPluginCases(ctx, interaction.EvolutionCandidate{TargetKind: interaction.EvolutionTargetKindPlugin, TargetID: spec.Capability}, spec.Capability)
		trustedCaseSource = source
		if probeErr != nil || len(probeCases) == 0 {
			return RSIAcquireCapabilityResponse{}, fmt.Errorf("%w: plugin candidate execution, permission verification and installation are not connected", ErrProductionEvaluatorUnavailable)
		}
	}
	for _, perm := range req.Permissions {
		if !spec.Write && strings.Contains(strings.ToLower(strings.TrimSpace(perm.Permission)), "write") {
			return RSIAcquireCapabilityResponse{}, fmt.Errorf("rsi: read-only capability %s cannot request write permission %s", spec.Capability, perm.Permission)
		}
	}
	authorID := strings.TrimSpace(req.AuthorID)
	if authorID == "" {
		authorID = "candidate-builder"
	}
	verifierID := strings.TrimSpace(req.VerifierID)
	if verifierID == "" {
		verifierID = "independent-verifier"
	}
	approverID := strings.TrimSpace(req.ApproverID)
	if approverID == "" {
		approverID = "local-operator"
	}
	publisherID := strings.TrimSpace(req.PublisherID)
	if publisherID == "" {
		publisherID = "local-operator"
	}

	provisionSpec := acquisition.CandidateProvisioningSpec{
		Namespace:    spec.Namespace,
		Name:         spec.Name,
		Version:      spec.Version,
		CapabilityID: capability.ParseCapabilityID(spec.Capability),
		Manifest:     json.RawMessage(req.ManifestJSON),
		EntryCode:    req.EntryCode,
		Permissions:  requestedPermissionStrings(req.Permissions),
		ReadWrite:    spec.Write,
		AuthorID:     authorID,
		Approval:     acquisition.ApprovalRef{ApproverID: approverID, PublisherID: publisherID},
		Verifier:     acquisition.VerifierRef{VerifierID: verifierID},
	}
	result, err := o.kernelContainer.AcquisitionService.Acquire(ctx, acquisition.AcquisitionRequest{
		CapabilityID: capability.ParseCapabilityID(spec.Capability),
		Provisioning: &provisionSpec,
	}, true)
	if err != nil {
		return RSIAcquireCapabilityResponse{}, err
	}
	outcome := result.Provisioning
	if outcome == nil {
		return RSIAcquireCapabilityResponse{}, errors.New("rsi: unified acquisition returned no provisioning receipt")
	}
	published := acquisition.PublishRequest{}
	if outcome.PublishRequest != nil {
		published = *outcome.PublishRequest
	}
	response := RSIAcquireCapabilityResponse{
		PluginKey:          outcome.PluginKey,
		ReadOnly:           outcome.ReadOnly,
		RegisteredInKernel: outcome.Published,
		PublishRequest:     published,
		ReplaySteps:        outcome.ReplaySteps,
		ReleaseStatus:      outcome.ReleaseStatus,
		VersionCount:       outcome.VersionCount,
		BuildLog:           outcome.BuildLog,
		WorkflowOutputs:    outcome.WorkflowOutputs,
		TrustedCaseSource:  trustedCaseSource,

		PackageDigest:       outcome.PackageDigest,
		PackageState:        outcome.PackageState,
		PackageSnapshotKey:  outcome.PackageSnapshotKey,
		PackageSignatureKey: outcome.PackageSignatureKey,
		RollbackDigest:      outcome.RollbackDigest,
	}

	capRecord := RSICapabilityRecord{
		PluginKey:   outcome.PluginKey,
		Capability:  spec.Capability,
		RequestID:   published.ID,
		Version:     spec.Version,
		PublisherID: published.PublisherID,
		RecordedAt:  time.Now().UTC().Format(time.RFC3339),
	}
	o.mu.Lock()
	o.capabilities = append(o.capabilities, capRecord)
	persistErr := o.persistStateLocked()
	o.mu.Unlock()
	if persistErr != nil {
		return RSIAcquireCapabilityResponse{BuildLog: outcome.BuildLog}, persistErr
	}
	return response, nil
}

func requestedPermissionStrings(requests []acquisition.CapabilityRequest) []string {
	permissions := make([]string, 0, len(requests))
	for _, request := range requests {
		if permission := strings.TrimSpace(request.Permission); permission != "" {
			permissions = append(permissions, permission)
		}
	}
	return permissions
}

func (o *rsiOrchestrator) recordChampionVersion(targetID string, version string, digest string) error {
	if o == nil || o.kernelContainer == nil || o.kernelContainer.CreationChain == nil {
		return errors.New("rsi: authoritative creation chain is not available")
	}
	return o.kernelContainer.CreationChain.RecordVersion("evolution."+targetID, version, digest)
}
