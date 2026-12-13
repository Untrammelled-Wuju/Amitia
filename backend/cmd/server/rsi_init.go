package main

import (
	"context"
	"errors"
	"fmt"
	extensionkernel "github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
	"github.com/u-ai/backend/internal/interaction"
	coreknowledge "github.com/u-ai/backend/internal/knowledge"
	promotioncore "github.com/u-ai/backend/internal/promotion/core"
	coresystem "github.com/u-ai/backend/internal/system"
	"strings"
)

func (o *rsiOrchestrator) syncRuntimeSettingFlagsLocked() {
	if o.settingsStore == nil {
		return
	}
	if val, rev, err := o.settingsStore.Get("rsi.auto_reflect"); err == nil && rev > 0 && val != "" {
		o.autoReflectEnabled.Store(val == "true")
	}
	if val, rev, err := o.settingsStore.Get("rsi.auto_evolve"); err == nil && rev > 0 && val != "" {
		o.autoEvolveEnabled.Store(val == "true")
	}
}

func (o *rsiOrchestrator) IsAutoReflectEnabled() bool {
	if o == nil {
		return false
	}
	return o.autoReflectEnabled.Load()
}

func (o *rsiOrchestrator) IsAutoEvolveEnabled() bool {
	if o == nil {
		return false
	}
	return o.autoEvolveEnabled.Load()
}

func (o *rsiOrchestrator) WireRuntimeConsumers() error {
	if o == nil || o.settingsCatalog == nil {
		return errors.New("rsi: settings catalog unavailable")
	}
	if err := o.settingsCatalog.RegisterConsumer("rsi.auto_reflect", coresystem.SettingConsumerFuncs{
		ApplyFn: func(_ context.Context, _, value string) error {
			o.autoReflectEnabled.Store(value == "true")
			return nil
		},
		ReadFn: func(_ context.Context, _ string) (string, bool, error) {
			if o.autoReflectEnabled.Load() {
				return "true", true, nil
			}
			return "false", true, nil
		},
	}); err != nil {
		return err
	}
	if err := o.settingsCatalog.RegisterConsumer("rsi.auto_evolve", coresystem.SettingConsumerFuncs{
		ApplyFn: func(_ context.Context, _, value string) error {
			o.autoEvolveEnabled.Store(value == "true")
			return nil
		},
		ReadFn: func(_ context.Context, _ string) (string, bool, error) {
			if o.autoEvolveEnabled.Load() {
				return "true", true, nil
			}
			return "false", true, nil
		},
	}); err != nil {
		return err
	}
	if err := o.registerBudgetSettingConsumer(); err != nil {
		return err
	}
	o.mu.Lock()
	if err := o.syncBudgetSettingFlagLocked(); err != nil {
		o.mu.Unlock()
		return err
	}
	o.syncRuntimeSettingFlagsLocked()
	o.mu.Unlock()
	return nil
}

func (o *rsiOrchestrator) syncBudgetSettingFlagLocked() error {
	if o.settingsStore == nil || o.budgetLedger == nil {
		return nil
	}
	value, rev, err := o.settingsStore.Get(rsiBudgetGlobalLimitSettingKey)
	if err != nil {
		return fmt.Errorf("read rsi global budget limit: %w", err)
	}
	if rev <= 0 || strings.TrimSpace(value) == "" {
		return nil
	}
	limit, err := parseRSIBudgetLimit(value)
	if err != nil {
		return err
	}
	if _, err := o.budgetLedger.SetLimit(rsiGlobalBudgetScope(), limit); err != nil {
		return fmt.Errorf("restore rsi global budget limit: %w", err)
	}
	return nil
}

func (o *rsiOrchestrator) EnableSimulationFixtures() {
	if o == nil {
		return
	}
	o.mu.Lock()
	o.simulationFixtures = true
	container := o.kernelContainer
	o.mu.Unlock()
	if container != nil {
		container.SetAcquisitionProvisioner(simulationCapabilityProvisioner{})
	}
}

func wireRSIPluginContractRunner(evaluator *RSIProductionEvaluator, container *extensionkernel.Container) {
	if evaluator == nil || container == nil || container.RuntimeSupervisor == nil || container.CandidateMgr == nil {
		return
	}
	runner := PluginContractRunnerFromVerifier(
		extensionkernel.NewCandidateContractVerificationRunner(container.RuntimeSupervisor, container.CandidateMgr),
	)
	evaluator.pluginContractRunner = func(ctx context.Context, cand interaction.EvolutionCandidate, req acquisition.CandidateContractRequest) (acquisition.CandidateExecutionReceipt, error) {
		expectedCandidateID := ""
		if evaluator.pluginRuntimeResolver != nil {
			candidateID, definitionHash, extensionID, ok := evaluator.pluginRuntimeResolver(cand)
			if ok && strings.TrimSpace(candidateID) != "" && strings.TrimSpace(definitionHash) != "" {
				req.CandidateID = candidateID
				req.DefinitionHash = definitionHash
				if strings.TrimSpace(extensionID) != "" {
					req.Namespace = extensionID
				}
				expectedCandidateID = candidateID
			}
		}
		return runPluginContractWithTrustedCasesFor(ctx, cand, req, runner, evaluator.pluginTrustedCases, expectedCandidateID)
	}
}

func (o *rsiOrchestrator) WireProductionEvaluator() error {
	return o.WireProductionEvaluatorWithDeps(nil, "")
}

func (o *rsiOrchestrator) WireProductionEvaluatorWithDeps(knowledgeSvc coreknowledge.Service, nodeBin string) error {
	if o == nil {
		return errors.New("rsi: orchestrator is nil")
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.strategyLoader == nil {
		o.strategyLoader = interaction.NewStrategyCandidateLoader()
	}
	if o.trustedCases == nil {
		trustedStore, err := NewRSITrustedCaseStore(o.settingsStore)
		if err != nil {
			return fmt.Errorf("initialize rsi trusted case store: %w", err)
		}
		o.trustedCases = trustedStore
	}
	if cleanedNode := strings.TrimSpace(nodeBin); cleanedNode != "" {
		o.nodeBin = cleanedNode
	}
	if knowledgeSvc != nil {
		o.knowledgeSvc = knowledgeSvc
	}
	o.productionEvaluator = NewRSIProductionEvaluator(o.evolutionWorkspace, o.strategyLoader, o.kernelContainer)
	o.productionEvaluator.candidateStore = o.evolutionStore
	o.productionEvaluator.trustedCases = o.trustedCases
	o.productionEvaluator.pluginTrustedCases = RSITrustedPluginCaseSource(o.trustedCases)
	o.productionEvaluator.pluginRuntimeResolver = o.resolvePluginRuntimeBinding
	o.productionEvaluator.skillExecution = NewProductionSkillExecutionVerifier(o.nodeBin, o.trustedCases)
	wireRSIPluginContractRunner(o.productionEvaluator, o.kernelContainer)
	capabilityRegistry, err := BuildRSICapabilityCheckerSetWithDeps(knowledgeSvc, o.productionEvaluator.skillExecution)
	if err != nil {
		return fmt.Errorf("initialize rsi capability registry: %w", err)
	}
	o.productionEvaluator.capabilityRegistry = capabilityRegistry
	if o.metaController == nil {
		mc, err := NewRSIMetaController(o.db)
		if err != nil {
			return fmt.Errorf("initialize rsi meta controller: %w", err)
		}
		o.metaController = mc
	}
	if o.campaignRunner == nil {
		cr, err := NewRSICampaignRunner(o.db, o)
		if err != nil {
			return fmt.Errorf("initialize rsi campaign runner: %w", err)
		}
		o.campaignRunner = cr
	}
	if o.campaignRunner != nil && o.campaignRunner.research == nil {
		o.campaignRunner.research = NewRSICampaignResearchExecutor(o.evolutionStore, nil)
	}
	if o.campaignRunner != nil && o.campaignRunner.verifyBusiness == nil && (knowledgeSvc != nil || (o.kernelContainer != nil && (o.kernelContainer.ToolFacade != nil || o.kernelContainer.RuntimeSupervisor != nil))) {
		o.campaignRunner.verifyBusiness = o.verifyCampaignBusiness
	}
	return nil
}

func (o *rsiOrchestrator) TrustedCases() *RSITrustedCaseStore {
	if o == nil {
		return nil
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.trustedCases
}

// productionPluginCases returns the verification cases for a plugin capability: operator-registered
// cases first, otherwise contract-derived generated cases. Candidate-authored cases are never used.
func (o *rsiOrchestrator) productionPluginCases(ctx context.Context, cand interaction.EvolutionCandidate, capability string) ([]acquisition.CandidateContractCase, string, error) {
	if o == nil || o.trustedCases == nil {
		return nil, "", fmt.Errorf("%w: trusted case store unavailable", ErrProductionEvaluatorUnavailable)
	}
	registered, err := o.trustedCases.PluginCases(ctx, cand, capability)
	if err != nil {
		return nil, "", err
	}
	if len(registered) > 0 {
		return registered, RSITrustedCaseSourceRegistered, nil
	}
	generated, err := GeneratePluginContractCases(capability, o.trustedCases.declaredCapabilityPermissions(capability))
	if err != nil {
		return nil, "", err
	}
	return generated, RSITrustedCaseSourceGenerated, nil
}

func (o *rsiOrchestrator) verifyCampaignBusiness(ctx context.Context, rec RSICampaignRecord, verification RSIApplicationVerification) (string, error) {
	if o == nil {
		return "", errors.New("rsi: orchestrator unavailable")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if !verification.Verified {
		return "", errors.New("rsi: application verification is not verified")
	}
	switch strings.ToLower(strings.TrimSpace(rec.TargetKind)) {
	case interaction.EvolutionTargetKindStrategy:
		expectedVersion := verification.ChampionVersion
		if strings.TrimSpace(rec.TargetID) == interaction.ToolRankingStrategyTarget {
			if o.evolutionStore == nil {
				return "", errors.New("rsi: evolution store unavailable for business verification")
			}
			cand, err := o.evolutionStore.Get(verification.CandidateID)
			if err != nil {
				return "", fmt.Errorf("rsi: load tool ranking candidate: %w", err)
			}
			expectedVersion = cand.ID + "@" + cand.TargetRevision
		}
		evidence, err := o.verifyStrategyConsumption(ctx, rec.TargetID, rec.SpaceID, expectedVersion)
		if err != nil {
			return "", err
		}
		return evidence.Receipt, nil
	case interaction.EvolutionTargetKindSkill:
		if o.evolutionStore == nil {
			return "", errors.New("rsi: evolution store unavailable for skill verification")
		}
		cand, err := o.evolutionStore.Get(rec.LastCandidateID)
		if err != nil {
			return "", fmt.Errorf("rsi: load promoted skill candidate: %w", err)
		}
		state, err := o.promotedSkillBusinessEvidence(ctx, rec.TargetID, cand)
		if err != nil {
			return "", err
		}
		if strings.TrimSpace(state.ExecutionID) == "" || state.ExecutionStatus != "succeeded" {
			return "", fmt.Errorf("rsi: promoted skill %s has no successful execution evidence", state.ExtensionID)
		}
		return fmt.Sprintf("verified:business:skill:%s:pkg:%s:exec:%s:resource:%s", cand.ID, state.PackageVersion, state.ExecutionID, state.ResourceVersion), nil
	case interaction.EvolutionTargetKindPlugin:
		if o.kernelContainer == nil || o.kernelContainer.CapabilityProviders == nil {
			return "", errors.New("rsi: capability provider registry unavailable for business verification")
		}
		expectedRuntimeID := rec.LastCandidateID
		o.mu.Lock()
		if binding, ok := o.pluginActiveBindings[rec.TargetID]; ok && strings.TrimSpace(binding.RuntimeInstanceID) != "" {
			expectedRuntimeID = binding.RuntimeInstanceID
		}
		o.mu.Unlock()
		instances := o.kernelContainer.CapabilityProviders.ListInstancesByCapability(capability.ParseCapabilityID(rec.TargetID))
		for _, inst := range instances {
			if string(inst.RuntimeInstanceID) != expectedRuntimeID {
				continue
			}
			if inst.Health != capability.HealthReady && inst.Health != capability.HealthDegraded && inst.Health != capability.HealthUnhealthy && inst.Health != capability.HealthUnknown {
				continue
			}
			if _, ok := o.kernelContainer.CapabilityProviders.GetByID(inst.ProviderID); !ok {
				return "", fmt.Errorf("rsi: promoted provider definition %s missing", inst.ProviderID)
			}
			return "verified:business:plugin:" + string(inst.ProviderID), nil
		}
		return "", fmt.Errorf("rsi: live provider instance not found for capability %s candidate %s", rec.TargetID, rec.LastCandidateID)
	default:
		return "", fmt.Errorf("rsi: unsupported business verification target kind %q", rec.TargetKind)
	}
}

func (o *rsiOrchestrator) SetResearchGateway(gateway extensionkernel.ModelGatewayPort) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.campaignRunner != nil {
		var opts []RSICampaignResearchOption
		if o.kernelContainer != nil && o.kernelContainer.ToolFacade != nil {
			opts = append(opts, WithRSIResearchAvailableTools(o.kernelContainer.ToolFacade))
		}
		o.campaignRunner.research = NewRSICampaignResearchExecutor(o.evolutionStore, gateway, opts...)
	}
}

func (o *rsiOrchestrator) SetGoalTargetResolver(resolver *RSIGoalTargetResolver) {
	if o == nil {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if resolver == nil {
		resolver = NewRSIGoalTargetResolver(nil)
	}
	o.goalTargetResolver = resolver
}

func (o *rsiOrchestrator) resolveChatGoalTarget(objective, scope string) RSIGoalTargetResolution {
	o.mu.Lock()
	resolver := o.goalTargetResolver
	o.mu.Unlock()
	if resolver == nil {
		resolver = NewRSIGoalTargetResolver(nil)
	}
	return resolver.Resolve(objective, scope)
}

func (o *rsiOrchestrator) SetReflectionSubmitter(fn func(interaction.ReflectionCandidateSubmitRequest) error) {
	if o == nil {
		return
	}
	o.mu.Lock()
	o.reflectionSubmitter = fn
	o.mu.Unlock()
}

// SetStrategyBusinessConsumer 注入或清除某个策略目标的真实业务消费探针。
// 传入 nil 表示断开该目标的消费者；此后 verifyCampaignBusiness 必须失败，
// 不得再把「配置已保存」当成生效证明。
func (o *rsiOrchestrator) SetStrategyBusinessConsumer(target string, consumer RSIStrategyBusinessConsumer) {
	if o == nil {
		return
	}
	target = strings.TrimSpace(target)
	o.mu.Lock()
	defer o.mu.Unlock()
	if consumer == nil {
		delete(o.strategyConsumers, target)
	} else {
		if o.strategyConsumers == nil {
			o.strategyConsumers = make(map[string]RSIStrategyBusinessConsumer)
		}
		o.strategyConsumers[target] = consumer
	}
	snapshot := make(map[string]struct{}, len(o.strategyConsumers))
	for registered := range o.strategyConsumers {
		snapshot[registered] = struct{}{}
	}
	o.verifiedStrategyConsumers.Store(snapshot)
}

// SetStrategyCheckpointWriter 注入或清除 memory.ranker 的 Owner checkpoint 写侧。
// 生产在 services.go 装配真实业务引擎后调用；未注入时该目标绑定必须失败。
func (o *rsiOrchestrator) SetStrategyCheckpointWriter(writer RSIMemoryRankerStrategyWriter) {
	if o == nil {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.strategyCheckpointWriter = writer
}

func (o *rsiOrchestrator) MetaController() *RSIMetaController {
	if o == nil {
		return nil
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.metaController
}

func (o *rsiOrchestrator) CampaignRunner() *RSICampaignRunner {
	if o == nil {
		return nil
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.campaignRunner
}

func (o *rsiOrchestrator) HasProductionEvaluator() bool {
	if o == nil {
		return false
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.productionEvaluator != nil
}

func (o *rsiOrchestrator) StrategyLoader() *interaction.StrategyCandidateLoader {
	if o == nil {
		return nil
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.strategyLoader
}

func (o *rsiOrchestrator) RecordProductionSample(ctx context.Context, req RSIObserveRequest) (RSIObserveResponse, error) {
	return o.ObserveRuntime(ctx, req)
}

func (o *rsiOrchestrator) ensureBaselineChampionLocked() {
	if o.championTable.Size() > 0 {
		return
	}
	rev := o.championTable.CurrentRevision()
	seed := promotioncore.Champion{
		ID:         rsiProviderDefault,
		Version:    "1.0.0",
		Digest:     promotioncore.PromotionDigest("champ:", rsiProviderDefault, "1.0.0", "gen-0"),
		Generation: "gen-0",
	}
	_ = o.championTable.CommitChampion(rev, seed)
}
