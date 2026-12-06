package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	coreeval "github.com/u-ai/backend/internal/evaluation"
	"github.com/u-ai/backend/internal/extension/kernel/agent_skill"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	schemaui "github.com/u-ai/backend/internal/extension/kernel/schema_ui"
	"github.com/u-ai/backend/internal/extension/kernel/workflow"
	"github.com/u-ai/backend/internal/interaction"
	"github.com/u-ai/backend/internal/knowledge"
	uischema "github.com/u-ai/backend/internal/uiagent/schema"
)

func mustRSICapabilityChecker(contract coreeval.CapabilityContract, check coreeval.CapabilityCheckerFunc) coreeval.CapabilityChecker {
	checker, err := coreeval.NewFunctionCapabilityChecker(contract, check)
	if err != nil {
		panic(fmt.Sprintf("rsi: invalid capability checker %s: %v", contract.Key(), err))
	}
	return checker
}

func BuildRSICapabilityCheckerSet() (*coreeval.CapabilityRegistry, error) {
	return BuildRSICapabilityCheckerSetWithDeps(nil, nil)
}

func BuildRSICapabilityCheckerSetWithDeps(knowledgeSvc knowledge.Service, skillExec SkillExecutionVerificationFunc) (*coreeval.CapabilityRegistry, error) {
	checkers := []coreeval.CapabilityChecker{
		mustRSICapabilityChecker(coreeval.CapabilityContract{Kind: coreeval.CapabilityKindStrategy, Name: coreeval.CapabilityContractStrategyRanking}, rsiCheckStrategyRanking),
		mustRSICapabilityChecker(coreeval.CapabilityContract{Kind: coreeval.CapabilityKindSkill, Name: coreeval.CapabilityContractSkillDraft}, rsiCheckSkillDraft),
		mustRSICapabilityChecker(coreeval.CapabilityContract{Kind: coreeval.CapabilityKindPlugin, Name: coreeval.CapabilityContractPluginHarness}, rsiCheckPluginHarness),
		mustRSICapabilityChecker(coreeval.CapabilityContract{Kind: coreeval.CapabilityKindUI, Name: coreeval.CapabilityContractUIDefinition}, rsiCheckUIDefinition),
		mustRSICapabilityChecker(coreeval.CapabilityContract{Kind: coreeval.CapabilityKindWorkflow, Name: coreeval.CapabilityContractWorkflowPreflight}, rsiCheckWorkflowPreflight),
	}
	if knowledgeSvc != nil {
		retrievalChecker, err := knowledge.NewServiceBenchmarkCapabilityChecker(knowledgeSvc)
		if err != nil {
			return nil, fmt.Errorf("build retrieval capability checker: %w", err)
		}
		checkers = append(checkers, retrievalChecker)
	}
	if skillExec != nil {
		checkers = append(checkers, mustRSICapabilityChecker(
			coreeval.CapabilityContract{Kind: coreeval.CapabilityKindSkill, Name: coreeval.CapabilityContractSkillExecution},
			rsiCheckSkillExecution(skillExec),
		))
	}
	return coreeval.NewCapabilityRegistry(checkers...)
}

func rsiCheckSkillExecution(execFn SkillExecutionVerificationFunc) coreeval.CapabilityCheckerFunc {
	return func(ctx context.Context, request coreeval.CapabilityRequest) (coreeval.CapabilityObservation, error) {
		observation := coreeval.CapabilityObservation{Metrics: coreeval.CapabilityMetrics{}}
		raw, err := rsiRequireCapabilityPayload(request)
		if err != nil {
			observation.Errored = true
			observation.Error = err.Error()
			return observation, err
		}
		var payload struct {
			TargetID string            `json:"targetId"`
			Files    map[string]string `json:"files"`
		}
		if err := json.Unmarshal(raw, &payload); err != nil {
			observation.Errored = true
			observation.Error = err.Error()
			return observation, err
		}
		targetID := strings.TrimSpace(payload.TargetID)
		if targetID == "" {
			err := fmt.Errorf("skill execution targetId is required")
			observation.Errored = true
			observation.Error = err.Error()
			return observation, err
		}
		skillMD, ok := payload.Files["SKILL.md"]
		if !ok || strings.TrimSpace(skillMD) == "" {
			err := fmt.Errorf("skill execution requires SKILL.md")
			observation.Errored = true
			observation.Error = err.Error()
			return observation, err
		}
		ws := interaction.NewEvolutionBuildWorkspace()
		dir := "artifacts/rsi/m15-s05/skill-check/" + targetID
		filesToWrite := make(map[string][]byte, len(payload.Files))
		for rel, content := range payload.Files {
			filesToWrite[dir+"/"+rel] = []byte(content)
		}
		if err := ws.WriteBatch(filesToWrite); err != nil {
			observation.Errored = true
			observation.Error = err.Error()
			return observation, err
		}
		parsed, err := agent_skill.NewSkillParser().Parse([]byte(skillMD))
		if err != nil {
			observation.Errored = true
			observation.Error = err.Error()
			return observation, err
		}
		digest, err := ws.SkillArtifactDigest(dir + "/SKILL.md")
		if err != nil {
			observation.Errored = true
			observation.Error = err.Error()
			return observation, err
		}
		cand := interaction.EvolutionCandidate{
			ID:             "skill-cap-check-" + targetID,
			TargetKind:     interaction.EvolutionTargetKindSkill,
			TargetID:       targetID,
			ArtifactRef:    dir + "/SKILL.md",
			ArtifactDigest: digest,
		}
		out, err := execFn(ctx, ws, cand, parsed)
		if err != nil {
			observation.Errored = true
			observation.Error = err.Error()
			return observation, err
		}
		observation.Metrics["recall"] = out.Verdict.Vector.Recall
		observation.Metrics["mrr"] = out.Verdict.Vector.MRR
		observation.Metrics["ndcg"] = out.Verdict.Vector.NDCG
		observation.Metrics["latency_ms"] = float64(out.Receipt.ElapsedMs)
		if !out.Verdict.Passed {
			observation.Violations = append(observation.Violations, out.Verdict.Failures...)
		}
		return observation, nil
	}
}

func rsiRequireCapabilityPayload(request coreeval.CapabilityRequest) ([]byte, error) {
	if len(request.Payload) == 0 {
		return nil, fmt.Errorf("%w: capability payload is empty", coreeval.ErrCapabilityUnavailable)
	}
	return request.Payload, nil
}

func rsiCheckStrategyRanking(ctx context.Context, request coreeval.CapabilityRequest) (coreeval.CapabilityObservation, error) {
	observation := coreeval.CapabilityObservation{Metrics: coreeval.CapabilityMetrics{}}
	raw, err := rsiRequireCapabilityPayload(request)
	if err != nil {
		observation.Errored = true
		observation.Error = err.Error()
		return observation, err
	}
	var payload struct {
		Config *interaction.StrategyCandidateConfig `json:"config"`
		Items  []interaction.StrategyScoreItem      `json:"items"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		observation.Errored = true
		observation.Error = err.Error()
		return observation, err
	}
	if payload.Config == nil {
		err := fmt.Errorf("strategy ranking config is required")
		observation.Errored = true
		observation.Error = err.Error()
		return observation, err
	}
	ranked, err := interaction.RankWithStrategyConfig(*payload.Config, payload.Items)
	if err != nil {
		observation.Errored = true
		observation.Error = err.Error()
		return observation, err
	}
	again, err := interaction.RankWithStrategyConfig(*payload.Config, payload.Items)
	if err != nil {
		observation.Errored = true
		observation.Error = err.Error()
		return observation, err
	}
	observation.Metrics["item_count"] = float64(len(payload.Items))
	observation.Metrics["ranked_count"] = float64(len(ranked))
	observation.Metrics["truncated_count"] = float64(max(0, len(payload.Items)-len(ranked)))
	if len(ranked) > 0 {
		observation.Metrics["top_score"] = ranked[0].Score
	}
	for i := 0; i < len(ranked) && i < len(again); i++ {
		if ranked[i].ID != again[i].ID {
			observation.Violations = append(observation.Violations, "non_deterministic_ranking")
			break
		}
	}
	if topK := payload.Config.TopK; topK > 0 && len(ranked) > topK {
		observation.Violations = append(observation.Violations, "topk_exceeded")
	}
	return observation, nil
}

func rsiCheckSkillDraft(ctx context.Context, request coreeval.CapabilityRequest) (coreeval.CapabilityObservation, error) {
	observation := coreeval.CapabilityObservation{Metrics: coreeval.CapabilityMetrics{}}
	raw, err := rsiRequireCapabilityPayload(request)
	if err != nil {
		observation.Errored = true
		observation.Error = err.Error()
		return observation, err
	}
	var envelope struct {
		Raw string `json:"raw"`
	}
	if json.Unmarshal(raw, &envelope) == nil && strings.TrimSpace(envelope.Raw) != "" {
		raw = []byte(envelope.Raw)
	}
	parsed, err := agent_skill.NewSkillParser().Parse(raw)
	if err != nil {
		observation.Errored = true
		observation.Error = err.Error()
		return observation, err
	}
	observation.Metrics["frontmatter_bytes"] = float64(len(parsed.FrontmatterRaw))
	observation.Metrics["instruction_bytes"] = float64(len(parsed.InstructionsRaw))
	observation.Metrics["field_count"] = float64(len(parsed.Fields))
	if _, ok := parsed.Fields["name"]; !ok {
		observation.Violations = append(observation.Violations, "skill_name_missing")
	}
	return observation, nil
}

func rsiCheckPluginHarness(ctx context.Context, request coreeval.CapabilityRequest) (coreeval.CapabilityObservation, error) {
	observation := coreeval.CapabilityObservation{Metrics: coreeval.CapabilityMetrics{}}
	raw, err := rsiRequireCapabilityPayload(request)
	if err != nil {
		observation.Errored = true
		observation.Error = err.Error()
		return observation, err
	}
	manifest, err := plugincontract.Parse(raw)
	if err != nil {
		observation.Errored = true
		observation.Error = err.Error()
		return observation, err
	}
	report := manifest.Validate()
	observation.Metrics["module_count"] = float64(len(manifest.Modules))
	observation.Metrics["contribution_count"] = rsiManifestContributionCount(manifest)
	observation.Metrics["issue_count"] = float64(len(report.Issues))
	for _, issue := range report.Issues {
		observation.Violations = append(observation.Violations, issue.Path+":"+issue.Code+":"+issue.Message)
	}
	return observation, nil
}

func rsiManifestContributionCount(manifest *plugincontract.Manifest) float64 {
	count := 0
	for _, module := range manifest.Modules {
		count += len(module.Contributions)
	}
	return float64(count)
}

func rsiCheckUIDefinition(ctx context.Context, request coreeval.CapabilityRequest) (coreeval.CapabilityObservation, error) {
	observation := coreeval.CapabilityObservation{Metrics: coreeval.CapabilityMetrics{}}
	raw, err := rsiRequireCapabilityPayload(request)
	if err != nil {
		observation.Errored = true
		observation.Error = err.Error()
		return observation, err
	}
	var document schemaui.SchemaUIDocument
	if err := json.Unmarshal(raw, &document); err != nil {
		observation.Errored = true
		observation.Error = err.Error()
		return observation, err
	}
	result := uischema.NewSchemaValidator(uischema.DefaultCatalog).Validate(&document)
	observation.Metrics["component_count"] = float64(len(document.Children))
	observation.Metrics["error_count"] = float64(len(result.Errors))
	observation.Violations = append(observation.Violations, result.Errors...)
	return observation, nil
}

func rsiCheckWorkflowPreflight(ctx context.Context, request coreeval.CapabilityRequest) (coreeval.CapabilityObservation, error) {
	observation := coreeval.CapabilityObservation{Metrics: coreeval.CapabilityMetrics{}}
	raw, err := rsiRequireCapabilityPayload(request)
	if err != nil {
		observation.Errored = true
		observation.Error = err.Error()
		return observation, err
	}
	var definition workflow.WorkflowDefinition
	if err := json.Unmarshal(raw, &definition); err != nil {
		observation.Errored = true
		observation.Error = err.Error()
		return observation, err
	}
	if err := workflow.ValidateDAG(definition.Nodes); err != nil {
		observation.Errored = true
		observation.Error = err.Error()
		observation.Violations = append(observation.Violations, err.Error())
		return observation, err
	}
	observation.Metrics["node_count"] = float64(len(definition.Nodes))
	observation.Metrics["edge_count"] = float64(len(definition.Edges))
	return observation, nil
}
