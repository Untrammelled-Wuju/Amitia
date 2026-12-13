package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/u-ai/backend/internal/auth"
	extensionkernel "github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/builtin"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/extension_page_host"
	"github.com/u-ai/backend/internal/extension/kernel/featuregate"
	"github.com/u-ai/backend/internal/interaction"
	"github.com/u-ai/backend/internal/runtimeidentity"
)

// RSICapabilityRequirementContract 标识 R03-01 结构化能力需求计划的口径版本。
const RSICapabilityRequirementContract = "capability-requirement-v1"

// RSICampaignMaxAttemptsDefault 与 campaign 入队默认 MaxAttempts 保持一致。
const RSICampaignMaxAttemptsDefault = 5

// RSICapabilityBudget 描述受控能力研究目标的预算口径。
type RSICapabilityBudget struct {
	MaxAttempts int    `json:"maxAttempts"`
	CostPolicy  string `json:"costPolicy"`
}

// RSICapabilityRequirement 是自然语言能力请求在未命中现成能力时形成的结构化计划，
// 覆盖输入、输出、权限、示例、目标端与预算六要素。字段推导为阶段 1 占位口径，
// 后续由 planner 基于该结构细化。
type RSICapabilityRequirement struct {
	Objective      string              `json:"objective"`
	Inputs         []string            `json:"inputs"`
	Outputs        []string            `json:"outputs"`
	Permissions    []string            `json:"permissions"`
	Examples       []string            `json:"examples"`
	TargetEndpoint string              `json:"targetEndpoint"`
	Budget         RSICapabilityBudget `json:"budget"`
}

// RSICapabilityReuseEvidence 记录“已安装且可用”的断言结果，作为命中现成能力时的使用/启用证据。
type RSICapabilityReuseEvidence struct {
	CapabilityID string `json:"capabilityId"`
	Kind         string `json:"kind"`
	Source       string `json:"source"`
	Available    bool   `json:"available"`
	Enabled      bool   `json:"enabled"`
	Receipt      string `json:"receipt,omitempty"`
}

// rsiCapabilityDiscoveryPlan 是 submitResolvedGoal 内检索先行 hook 的决策结果。
type rsiCapabilityDiscoveryPlan struct {
	resolution   RSIGoalTargetResolution
	reuse        *RSICapabilityReuseEvidence
	requirements *RSICapabilityRequirement
	err          error
}

// capabilityCatalogEntries 从 ToolRegistry / ProviderRegistry / AgentSkillRuntime.Available
// 汇总当前已安装且启用的能力目录，作为 goal 解析层与检索先行 hook 的真实目录源。
func (o *rsiOrchestrator) capabilityCatalogEntries(ctx context.Context, scope interaction.InteractionScope) []RSIGoalCapabilityCatalogEntry {
	entries := make([]RSIGoalCapabilityCatalogEntry, 0)
	if o == nil || o.kernelContainer == nil {
		return entries
	}
	seen := map[string]bool{}
	add := func(entry RSIGoalCapabilityCatalogEntry) {
		key := strings.ToLower(strings.TrimSpace(entry.Kind)) + "\x00" + strings.TrimSpace(entry.ID)
		if seen[key] {
			return
		}
		seen[key] = true
		entries = append(entries, entry)
	}
	if registry := o.kernelContainer.ToolRegistry; registry != nil {
		for _, def := range registry.List(ctx, capability.ToolFilter{}) {
			if !def.Enabled || def.Internal {
				continue
			}
			switch def.Source {
			case capability.ToolSourceBuiltin, capability.ToolSourceAcquisition, capability.ToolSourceInternal:
				continue
			}
			add(RSIGoalCapabilityCatalogEntry{
				Kind:     interaction.EvolutionTargetKindPlugin,
				ID:       def.ID,
				Keywords: rsiCatalogKeywords(append([]string{def.Name, def.ModelName, string(def.CapabilityID), def.Description}, metadataKeywordStrings(def.Metadata)...)...),
				Contract: RSIGoalTargetContractPlugin,
				Existing: true,
			})
		}
	}
	if providers := o.kernelContainer.CapabilityProviders; providers != nil {
		for _, def := range providers.ListAllProviders() {
			if def == nil || def.CapabilityID.IsEmpty() {
				continue
			}
			add(RSIGoalCapabilityCatalogEntry{
				Kind:     interaction.EvolutionTargetKindPlugin,
				ID:       string(def.CapabilityID),
				Keywords: rsiCatalogKeywords(append([]string{string(def.CapabilityID), string(def.ID)}, metadataKeywordStrings(def.Metadata)...)...),
				Contract: RSIGoalTargetContractPlugin,
				Existing: true,
			})
		}
	}
	if skills := o.kernelContainer.AgentSkillRuntime; skills != nil {
		for _, def := range skills.Available(ctx, extensionkernel.InvocationScope{
			SpaceID:        scope.SpaceID,
			CharacterID:    scope.CharacterID,
			ConversationID: scope.ConversationID,
		}) {
			if !def.Enabled {
				continue
			}
			add(RSIGoalCapabilityCatalogEntry{
				Kind:     interaction.EvolutionTargetKindSkill,
				ID:       def.ID,
				Keywords: rsiCatalogKeywords(def.Name, def.DisplayName, def.ShortDescription, def.Description),
				Contract: RSIGoalTargetContractSkill,
				Existing: true,
			})
		}
	}
	return entries
}

// liveGoalCapabilityCatalog 把 resolver 的 scope 文本转换成 InteractionScope 后汇总实时目录。
func (o *rsiOrchestrator) liveGoalCapabilityCatalog(ctx context.Context, scope string) []RSIGoalCapabilityCatalogEntry {
	spaceID := strings.TrimSpace(scope)
	spaceID = strings.TrimPrefix(spaceID, "space:")
	return o.capabilityCatalogEntries(ctx, interaction.InteractionScope{SpaceID: spaceID})
}

// matchExistingCapability 用与 resolver 相同的包含式关键词匹配挑选最佳命中，
// 优先最长命中词以降低短词噪声。
func matchExistingCapability(entries []RSIGoalCapabilityCatalogEntry, objective string) (RSIGoalCapabilityCatalogEntry, bool) {
	lowered := strings.ToLower(strings.TrimSpace(objective))
	if lowered == "" {
		return RSIGoalCapabilityCatalogEntry{}, false
	}
	best := RSIGoalCapabilityCatalogEntry{}
	bestScore := 0
	for _, entry := range entries {
		score := 0
		for _, keyword := range entry.Keywords {
			keyword = strings.ToLower(strings.TrimSpace(keyword))
			if keyword == "" || !strings.Contains(lowered, keyword) {
				continue
			}
			if len(keyword) > score {
				score = len(keyword)
			}
		}
		if score > bestScore {
			bestScore = score
			best = entry
		}
	}
	if bestScore >= 2 {
		return best, true
	}
	return RSIGoalCapabilityCatalogEntry{}, false
}

// assertReusableCapability 对命中的目录条目做“已安装且可用”断言：
// skill 走 AgentSkillRuntime.Available，其余走既有 AcquireCapability 复用链
// （ToolRegistry.Get / CapabilityProviders.ListByCapability）。错误原样透传。
func (o *rsiOrchestrator) assertReusableCapability(ctx context.Context, scope interaction.InteractionScope, entry RSIGoalCapabilityCatalogEntry) (RSICapabilityReuseEvidence, error) {
	evidence := RSICapabilityReuseEvidence{CapabilityID: entry.ID, Kind: entry.Kind}
	if o.kernelContainer == nil {
		return evidence, errors.New("rsi: kernel container unavailable for capability reuse assertion")
	}
	if strings.EqualFold(strings.TrimSpace(entry.Kind), interaction.EvolutionTargetKindSkill) {
		runtime := o.kernelContainer.AgentSkillRuntime
		if runtime == nil {
			return evidence, errors.New("rsi: agent skill runtime unavailable for capability reuse assertion")
		}
		for _, def := range runtime.Available(ctx, extensionkernel.InvocationScope{
			SpaceID:        scope.SpaceID,
			CharacterID:    scope.CharacterID,
			ConversationID: scope.ConversationID,
		}) {
			if def.ID != entry.ID && def.ExtensionID != entry.ID {
				continue
			}
			evidence.Available = true
			evidence.Enabled = def.Enabled
			evidence.Source = "agent_skill_runtime"
			return evidence, nil
		}
		return evidence, errors.New("rsi: matched skill capability is no longer available: " + entry.ID)
	}
	res, err := o.AcquireCapability(ctx, RSIAcquireCapabilityRequest{Capability: entry.ID})
	if err != nil {
		return evidence, err
	}
	if !res.ReusedExisting {
		return evidence, errors.New("rsi: capability reuse assertion did not confirm existing registration: " + entry.ID)
	}
	evidence.Available = true
	evidence.Enabled = true
	evidence.Source = "tool_registry/provider_registry"
	evidence.Receipt = res.ReleaseStatus
	return evidence, nil
}

// planCapabilityDiscoveryFirst 实施 R03-01 检索先行：
// 命中已安装能力 -> 复用断言，不创建研究目标；
// 未命中且属于开放能力请求 -> 解析为 plugin:new-capability 受控研究目标并生成结构化需求计划。
func (o *rsiOrchestrator) planCapabilityDiscoveryFirst(ctx context.Context, in rsiGoalSubmission, scope string, resolution RSIGoalTargetResolution) rsiCapabilityDiscoveryPlan {
	if !rsiOpenCapabilityRequest(in.Objective) {
		return rsiCapabilityDiscoveryPlan{resolution: resolution}
	}
	if resolution.Resolved && resolution.Existing {
		evidence, err := o.assertReusableCapability(ctx, interaction.InteractionScope{
			SpaceID:        in.SpaceID,
			CharacterID:    in.CharacterID,
			ConversationID: in.ConversationID,
		}, RSIGoalCapabilityCatalogEntry{Kind: resolution.TargetKind, ID: resolution.TargetID})
		if err != nil {
			return rsiCapabilityDiscoveryPlan{err: err}
		}
		return rsiCapabilityDiscoveryPlan{reuse: &evidence}
	}
	if resolution.Resolved {
		return rsiCapabilityDiscoveryPlan{resolution: resolution}
	}
	resolved := RSIGoalTargetResolution{
		Resolved:   true,
		TargetKind: interaction.EvolutionTargetKindPlugin,
		TargetID:   RSIEvolutionTargetNewAbility,
		Scope:      scope,
		Contract:   RSIGoalTargetContractPlugin,
		Reason:     RSIResolutionReasonCapabilityMiss,
	}
	requirements := buildCapabilityRequirement(in.Objective)
	return rsiCapabilityDiscoveryPlan{resolution: resolved, requirements: &requirements}
}

// buildCapabilityRequirement 把自然语言目标整理成六要素结构化计划。
// 阶段 1 的字段推导为占位口径，planner 接线后由下一阶段细化。
func buildCapabilityRequirement(objective string) RSICapabilityRequirement {
	lowered := strings.ToLower(strings.TrimSpace(objective))
	permissions := []string{"fs.read"}
	if strings.Contains(lowered, "写") || strings.Contains(lowered, "创建") || strings.Contains(lowered, "修改") || strings.Contains(lowered, "删除") {
		permissions = []string{"fs.write"}
	}
	return RSICapabilityRequirement{
		Objective:      objective,
		Inputs:         []string{"objective 中描述的任务对象与上下文"},
		Outputs:        []string{"可安装、可启用的能力产物（插件或技能）"},
		Permissions:    permissions,
		Examples:       []string{objective},
		TargetEndpoint: "local",
		Budget: RSICapabilityBudget{
			MaxAttempts: RSICampaignMaxAttemptsDefault,
			CostPolicy:  "rsi.auto_evolve",
		},
	}
}

// stampCampaignCapabilityRequirement 把结构化需求计划写入 campaign 的 CheckpointJSON，
// 不新增表；checkpoint 内未知键会被 campaign runner 原样保留。
func (o *rsiOrchestrator) stampCampaignCapabilityRequirement(ctx context.Context, campaignID, spaceID string, req RSICapabilityRequirement) (string, error) {
	runner := o.CampaignRunner()
	if runner == nil || runner.db == nil {
		return "", errors.New("rsi: campaign runner unavailable for capability requirement payload")
	}
	raw, err := json.Marshal(map[string]any{"capabilityRequirements": req})
	if err != nil {
		return "", fmt.Errorf("rsi: encode capability requirement payload: %w", err)
	}
	res := runner.db.WithContext(ctx).Model(&RSICampaignRecord{}).
		Where("id = ? AND space_id = ?", campaignID, spaceID).
		Update("checkpoint_json", string(raw))
	if res.Error != nil {
		return "", fmt.Errorf("rsi: persist capability requirement payload: %w", res.Error)
	}
	if res.RowsAffected != 1 {
		return "", errors.New("rsi: capability requirement payload cas mismatch")
	}
	return string(raw), nil
}

// rsiRequirementRef 生成需求计划的稳定溯源引用，写入目标 EvidenceRefs。
func rsiRequirementRef(req RSICapabilityRequirement) string {
	raw, err := json.Marshal(req)
	if err != nil {
		return "capreq:invalid"
	}
	sum := sha256.Sum256(raw)
	return "capreq:" + hex.EncodeToString(sum[:])[:16]
}

// rsiOpenCapabilityRequest 判断目标是否为开放式能力请求。
func rsiOpenCapabilityRequest(objective string) bool {
	lowered := strings.ToLower(strings.TrimSpace(objective))
	if lowered == "" {
		return false
	}
	return rsiContainsAny(lowered, "能力", "工具", "技能", "capability", "skill", "tool")
}

// rsiCatalogKeywords 从名称、标识符、描述与元数据提取目录关键词：
// 完整词、点分/下划线标识符片段、CJK 长串的 2-gram。
func rsiCatalogKeywords(parts ...string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, 8)
	add := func(value string) {
		value = strings.ToLower(strings.TrimSpace(value))
		if value == "" || seen[value] {
			return
		}
		seen[value] = true
		out = append(out, value)
	}
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		add(part)
		for _, segment := range strings.FieldsFunc(part, func(r rune) bool {
			return r == '.' || r == '_' || r == '-' || r == '/' || r == ':' || unicode.IsSpace(r)
		}) {
			add(segment)
		}
		for _, run := range rsiTextRuns(part) {
			if utf8.RuneCountInString(run) > 8 && rsiMostlyCJK(run) {
				runes := []rune(run)
				for i := 0; i+1 < len(runes); i++ {
					add(string(runes[i : i+2]))
				}
				continue
			}
			add(run)
		}
	}
	return out
}

// rsiTextRuns 把文本切成字母数字连续片段，过滤过短或纯数字片段。
func rsiTextRuns(text string) []string {
	runs := make([]string, 0, 4)
	current := make([]rune, 0, 16)
	flush := func() {
		if len(current) == 0 {
			return
		}
		run := string(current)
		current = current[:0]
		if utf8.RuneCountInString(run) < 2 {
			return
		}
		allDigits := true
		for _, r := range run {
			if !unicode.IsDigit(r) {
				allDigits = false
				break
			}
		}
		if allDigits {
			return
		}
		runs = append(runs, run)
	}
	for _, r := range text {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			current = append(current, r)
			continue
		}
		flush()
	}
	flush()
	return runs
}

// rsiMostlyCJK 判断片段是否以 CJK 字符为主。
func rsiMostlyCJK(text string) bool {
	cjk, total := 0, 0
	for _, r := range text {
		if unicode.Is(unicode.Han, r) {
			cjk++
		}
		total++
	}
	return total > 0 && cjk*2 >= total
}

// metadataKeywordStrings 提取元数据中的 keywords/tags 字符串项。
func metadataKeywordStrings(metadata map[string]any, extra ...string) []string {
	out := make([]string, 0, 4)
	for _, key := range append([]string{"keywords", "tags"}, extra...) {
		raw, ok := metadata[key]
		if !ok {
			continue
		}
		switch value := raw.(type) {
		case string:
			out = append(out, value)
		case []string:
			out = append(out, value...)
		case []any:
			for _, item := range value {
				if s, ok := item.(string); ok {
					out = append(out, s)
				}
			}
		}
	}
	return out
}

// RSIControlCapabilitiesToolName 是普通聊天发现控制能力的合成工具名（R09-01）。
const RSIControlCapabilitiesToolName = "rsi.capabilities"

// RSIControlCapabilityKind* 是发现目录的五类权威来源分类。
const (
	RSIControlCapabilityKindSetting = "setting"
	RSIControlCapabilityKindPage    = "page"
	RSIControlCapabilityKindPlugin  = "plugin"
	RSIControlCapabilityKindDevice  = "device"
	RSIControlCapabilityKindFeature = "feature"
)

// RSIControlCapabilityOwner* 标识每类能力的唯一权威来源，重复项按该 owner 去重。
const (
	RSIControlCapabilityOwnerSetting = "system.settings.catalog"
	RSIControlCapabilityOwnerPage    = "extension.page_host"
	RSIControlCapabilityOwnerPlugin  = "extension.installation_repository"
	RSIControlCapabilityOwnerDevice  = "devicemesh.host_registry"
	RSIControlCapabilityOwnerFeature = "featuregate.registry"
)

// RSIIntroducePageKind 是页面契约的可发现分类，映射 extension_page_host.PageKind。
type RSIIntroducePageKind string

const (
	RSIIntroducePageKindSchema RSIIntroducePageKind = "schema_page"
	RSIIntroducePageKindWeb    RSIIntroducePageKind = "web_page"
)

func rsiIntroducePageKind(kind extension_page_host.PageKind) RSIIntroducePageKind {
	switch kind {
	case extension_page_host.PageKindSchema:
		return RSIIntroducePageKindSchema
	default:
		return RSIIntroducePageKindWeb
	}
}

// RSIControlCapabilityActionSideEffect* 区分浏览与副作用动作。
const (
	RSIControlActionSideEffectNone   = "none"
	RSIControlActionSideEffectWrite  = "write"
	RSIControlActionSideEffectSystem = "system"
)

// RSIControlCapabilityAction 描述一个真实存在的控制动作及其可执行性。
type RSIControlCapabilityAction struct {
	Name             string `json:"name"`
	Tool             string `json:"tool,omitempty"`
	SideEffect       string `json:"sideEffect"`
	ReadOnly         bool   `json:"readOnly"`
	Executable       bool   `json:"executable"`
	RequiresApproval bool   `json:"requiresApproval,omitempty"`
	Reason           string `json:"reason,omitempty"`
}

// RSIControlCapability 是从真实目录生成的可发现能力描述。
type RSIControlCapability struct {
	Kind        string                       `json:"kind"`
	ID          string                       `json:"id"`
	Name        string                       `json:"name"`
	Description string                       `json:"description,omitempty"`
	Owner       string                       `json:"owner"`
	State       string                       `json:"state,omitempty"`
	PageKind    string                       `json:"pageKind,omitempty"`
	RouteKey    string                       `json:"routeKey,omitempty"`
	Route       string                       `json:"route,omitempty"`
	ReadOnly    bool                         `json:"readOnly"`
	Actions     []RSIControlCapabilityAction `json:"actions"`
	Keywords    []string                     `json:"-"`
}

// RSIControlCapabilitySummary 汇总浏览/副作用/可执行数量。
type RSIControlCapabilitySummary struct {
	Total            int `json:"total"`
	ReadOnly         int `json:"readOnly"`
	SideEffect       int `json:"sideEffect"`
	Executable       int `json:"executable"`
	ApprovalRequired int `json:"approvalRequired"`
}

// RSIControlCapabilityDiscovery 是一次发现的完整结果；Suggestions 恒为空，零结果不虚构建议。
type RSIControlCapabilityDiscovery struct {
	Query              string                      `json:"query"`
	DryRun             bool                        `json:"dryRun"`
	Count              int                         `json:"count"`
	Capabilities       []RSIControlCapability      `json:"capabilities"`
	Summary            RSIControlCapabilitySummary `json:"summary"`
	Suggestions        []string                    `json:"suggestions"`
	UnavailableSources []string                    `json:"unavailableSources,omitempty"`
}

func rsiControlCapabilityKinds() []string {
	return []string{
		RSIControlCapabilityKindSetting,
		RSIControlCapabilityKindPage,
		RSIControlCapabilityKindPlugin,
		RSIControlCapabilityKindDevice,
		RSIControlCapabilityKindFeature,
	}
}

func rsiControlCapabilityKindRank(kind string) int {
	for index, item := range rsiControlCapabilityKinds() {
		if item == kind {
			return index
		}
	}
	return len(rsiControlCapabilityKinds())
}

func normalizeRSIControlCapabilityKinds(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return rsiControlCapabilityKinds(), nil
	}
	known := map[string]bool{}
	for _, item := range rsiControlCapabilityKinds() {
		known[item] = true
	}
	out := make([]string, 0, len(raw))
	seen := map[string]bool{}
	for _, item := range raw {
		item = strings.ToLower(strings.TrimSpace(item))
		if item == "" || seen[item] {
			continue
		}
		if !known[item] {
			return nil, fmt.Errorf("unsupported control capability kind: %s", item)
		}
		seen[item] = true
		out = append(out, item)
	}
	if len(out) == 0 {
		return rsiControlCapabilityKinds(), nil
	}
	return out, nil
}

func rsiControlCapabilityReadOnly(actions []RSIControlCapabilityAction) bool {
	for _, action := range actions {
		if !action.ReadOnly {
			return false
		}
	}
	return true
}

func summarizeRSIControlCapabilities(entries []RSIControlCapability) RSIControlCapabilitySummary {
	summary := RSIControlCapabilitySummary{Total: len(entries)}
	for _, entry := range entries {
		if entry.ReadOnly {
			summary.ReadOnly++
		} else {
			summary.SideEffect++
		}
		for _, action := range entry.Actions {
			if action.Executable {
				summary.Executable++
			}
			if action.RequiresApproval {
				summary.ApprovalRequired++
			}
		}
	}
	return summary
}

// matchRSIControlCapabilities 复用包含式关键词匹配（与 goal resolver 同口径），
// 无 query 时返回全部；零结果保持空集，不生成替代建议。
func matchRSIControlCapabilities(entries []RSIControlCapability, query string) []RSIControlCapability {
	trimmed := strings.ToLower(strings.TrimSpace(query))
	if trimmed == "" {
		return entries
	}
	matched := make([]RSIControlCapability, 0, len(entries))
	for _, entry := range entries {
		if rsiControlCapabilityMatches(entry, trimmed) {
			matched = append(matched, entry)
		}
	}
	return matched
}

func rsiControlCapabilityMatches(entry RSIControlCapability, loweredQuery string) bool {
	keywords := append([]string{entry.ID, entry.Name, entry.Description, entry.State, entry.PageKind}, entry.Keywords...)
	for _, keyword := range keywords {
		keyword = strings.ToLower(strings.TrimSpace(keyword))
		if len(keyword) < 2 {
			continue
		}
		// 两个拉丁字母的片段（如 us、cn）容易跨词误命中，要求 3 字节以上；
		// CJK 二元组虽然只有 2 个 rune 但字节数充足，保留。
		if len(keyword) < 3 && !rsiMostlyCJK(keyword) {
			continue
		}
		if strings.Contains(loweredQuery, keyword) {
			return true
		}
	}
	return false
}

// DiscoverRSIControlCapabilities 从真实设置、页面、插件、设备、功能契约生成可发现描述。
// dry-run（默认）只输出只读浏览面，不产生任何写入、审批或动作建议。
func (r *serverRSIControlToolRunner) DiscoverRSIControlCapabilities(ctx context.Context, actor *auth.ActorContext, args map[string]interface{}) (RSIControlCapabilityDiscovery, error) {
	result := RSIControlCapabilityDiscovery{
		DryRun:       true,
		Capabilities: make([]RSIControlCapability, 0),
		Suggestions:  []string{},
	}
	if r == nil || r.services == nil {
		return result, errors.New("rsi control services unavailable")
	}
	if actor == nil || actor.SpaceID.String() == "" {
		return result, errors.New("authenticated owner actor context is required")
	}
	query := argString(args, "query")
	result.Query = query
	if raw, ok := args["dryRun"]; ok {
		switch value := raw.(type) {
		case bool:
			result.DryRun = value
		case string:
			result.DryRun = strings.EqualFold(strings.TrimSpace(value), "true")
		}
	}
	limit := 50
	if parsed, ok := argInt64(args, "limit"); ok && parsed > 0 {
		limit = int(parsed)
		if limit > 200 {
			limit = 200
		}
	}
	rawKinds := argStringSlice(args, "kinds")
	kinds, err := normalizeRSIControlCapabilityKinds(rawKinds)
	if err != nil {
		return result, err
	}
	entries, unavailable, err := r.buildRSIControlCapabilities(ctx, actor, kinds)
	if err != nil {
		return result, err
	}
	matched := matchRSIControlCapabilities(entries, query)
	if len(matched) > limit {
		matched = matched[:limit]
	}
	if !result.DryRun {
		result.Capabilities = matched
	} else {
		result.Capabilities = make([]RSIControlCapability, 0, len(matched))
		for _, entry := range matched {
			entry.Actions = rsiReadOnlyActions(entry.Actions)
			entry.ReadOnly = rsiControlCapabilityReadOnly(entry.Actions)
			result.Capabilities = append(result.Capabilities, entry)
		}
	}
	result.Count = len(result.Capabilities)
	result.Summary = summarizeRSIControlCapabilities(result.Capabilities)
	result.UnavailableSources = unavailable
	return result, nil
}

func rsiReadOnlyActions(actions []RSIControlCapabilityAction) []RSIControlCapabilityAction {
	out := make([]RSIControlCapabilityAction, 0, len(actions))
	for _, action := range actions {
		if action.ReadOnly {
			out = append(out, action)
		}
	}
	return out
}

func argStringSlice(args map[string]interface{}, key string) []string {
	if args == nil {
		return nil
	}
	raw, ok := args[key]
	if !ok || raw == nil {
		return nil
	}
	switch value := raw.(type) {
	case []string:
		return value
	case []any:
		out := make([]string, 0, len(value))
		for _, item := range value {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	case string:
		parts := strings.Split(value, ",")
		out := make([]string, 0, len(parts))
		for _, part := range parts {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				out = append(out, trimmed)
			}
		}
		return out
	default:
		return nil
	}
}

// buildRSIControlCapabilities 逐类从权威来源构建目录；来源缺失只记录不可用原因，不伪造条目。
func (r *serverRSIControlToolRunner) buildRSIControlCapabilities(ctx context.Context, actor *auth.ActorContext, kinds []string) ([]RSIControlCapability, []string, error) {
	wanted := map[string]bool{}
	for _, kind := range kinds {
		wanted[kind] = true
	}
	entries := make([]RSIControlCapability, 0)
	unavailable := make([]string, 0)
	seen := map[string]bool{}
	add := func(entry RSIControlCapability) {
		key := entry.Kind + "\x00" + strings.ToLower(strings.TrimSpace(entry.ID))
		if seen[key] {
			return
		}
		seen[key] = true
		entry.Keywords = rsiCatalogKeywords(entry.ID, entry.Name, entry.Description, entry.State, entry.PageKind)
		entry.ReadOnly = rsiControlCapabilityReadOnly(entry.Actions)
		entries = append(entries, entry)
	}

	featureOwnedSettings := map[string]bool{}
	if wanted[RSIControlCapabilityKindFeature] {
		featureEntries, featureUnavailable, err := r.rsiFeatureControlCapabilities(ctx)
		if err != nil {
			return nil, nil, err
		}
		if featureUnavailable != "" {
			unavailable = append(unavailable, featureUnavailable)
		}
		for _, entry := range featureEntries {
			featureOwnedSettings[strings.ToLower(entry.ID)] = true
			add(entry)
		}
	}

	if wanted[RSIControlCapabilityKindSetting] {
		settingsEntries, settingsUnavailable, err := r.rsiSettingControlCapabilities(ctx, actor, featureOwnedSettings)
		if err != nil {
			return nil, nil, err
		}
		if settingsUnavailable != "" {
			unavailable = append(unavailable, settingsUnavailable)
		}
		for _, entry := range settingsEntries {
			add(entry)
		}
	}

	if wanted[RSIControlCapabilityKindPage] {
		pageEntries, pageUnavailable, err := r.rsiPageControlCapabilities(ctx)
		if err != nil {
			return nil, nil, err
		}
		if pageUnavailable != "" {
			unavailable = append(unavailable, pageUnavailable)
		}
		for _, entry := range pageEntries {
			add(entry)
		}
	}

	if wanted[RSIControlCapabilityKindPlugin] {
		pluginEntries, pluginUnavailable, err := r.rsiPluginControlCapabilities(ctx, actor)
		if err != nil {
			return nil, nil, err
		}
		if pluginUnavailable != "" {
			unavailable = append(unavailable, pluginUnavailable)
		}
		for _, entry := range pluginEntries {
			add(entry)
		}
	}

	if wanted[RSIControlCapabilityKindDevice] {
		deviceEntries, deviceUnavailable, err := r.rsiDeviceControlCapabilities(ctx, actor)
		if err != nil {
			return nil, nil, err
		}
		if deviceUnavailable != "" {
			unavailable = append(unavailable, deviceUnavailable)
		}
		for _, entry := range deviceEntries {
			add(entry)
		}
	}

	sort.SliceStable(entries, func(i, j int) bool {
		leftRank, rightRank := rsiControlCapabilityKindRank(entries[i].Kind), rsiControlCapabilityKindRank(entries[j].Kind)
		if leftRank != rightRank {
			return leftRank < rightRank
		}
		if entries[i].ID != entries[j].ID {
			return entries[i].ID < entries[j].ID
		}
		return entries[i].Name < entries[j].Name
	})
	return entries, unavailable, nil
}

func (r *serverRSIControlToolRunner) rsiSettingControlCapabilities(ctx context.Context, actor *auth.ActorContext, featureOwned map[string]bool) ([]RSIControlCapability, string, error) {
	if r.services.RSIRuntime == nil {
		return nil, "setting: rsi runtime unavailable", nil
	}
	views, err := r.services.RSIRuntime.InspectSelfControl(ctx, "")
	if err != nil {
		return nil, "", err
	}
	entries := make([]RSIControlCapability, 0, len(views))
	for _, view := range views {
		if featureOwned[strings.ToLower(view.Key)] {
			continue
		}
		inspect := RSIControlCapabilityAction{Name: "inspect", Tool: builtin.SettingsInspectToolName, SideEffect: RSIControlActionSideEffectNone, ReadOnly: true}
		if actor.HasPermission(auth.PermSystemAdmin) {
			inspect.Executable = true
		} else {
			inspect.Reason = "缺少 system.settings.inspect 所需的 system.admin 权限"
		}
		update := RSIControlCapabilityAction{Name: "update", Tool: builtin.SettingsUpdateToolName, SideEffect: RSIControlActionSideEffectWrite, ReadOnly: false, RequiresApproval: view.Risk == "high"}
		switch {
		case !actor.HasPermission(auth.PermSystemAdmin):
			update.Executable = false
			update.Reason = "缺少 system.admin 权限"
		case !view.Writable && view.RequiresRestart:
			update.Executable = false
			update.Reason = "设置需重启后生效，不能作为即时开关"
		case !view.HasConsumer:
			update.Executable = false
			update.Reason = "无已验证运行时消费者，修改不会报告成功"
		case !view.Writable:
			update.Executable = false
			update.Reason = "设置目录标记为不可写"
		default:
			update.Executable = true
		}
		undo := RSIControlCapabilityAction{Name: "undo", Tool: builtin.SettingsUndoToolName, SideEffect: RSIControlActionSideEffectWrite, ReadOnly: false, RequiresApproval: true}
		if actor.HasPermission(auth.PermSystemAdmin) {
			undo.Executable = true
		} else {
			undo.Executable = false
			undo.Reason = "缺少 system.admin 权限"
		}
		description := view.Description
		if description == "" {
			description = "应用设置 " + view.Key
		}
		state := view.Value
		if view.ConsumerState != "" {
			state = state + " / consumer=" + view.ConsumerState
		}
		entries = append(entries, RSIControlCapability{
			Kind:        RSIControlCapabilityKindSetting,
			ID:          view.Key,
			Name:        view.Key,
			Description: description,
			Owner:       RSIControlCapabilityOwnerSetting,
			State:       state,
			Actions:     []RSIControlCapabilityAction{inspect, update, undo},
		})
	}
	return entries, "", nil
}

func (r *serverRSIControlToolRunner) rsiFeatureControlCapabilities(ctx context.Context) ([]RSIControlCapability, string, error) {
	report := featuregate.Snapshot()
	entries := make([]RSIControlCapability, 0, len(report.Features))
	for _, feature := range report.Features {
		key := "features." + feature.Name
		state := map[bool]string{true: "enabled", false: "disabled"}[feature.Enabled]
		if feature.Applied {
			state += " / applied"
		}
		inspect := RSIControlCapabilityAction{Name: "inspect", Tool: RSIControlCapabilitiesToolName, SideEffect: RSIControlActionSideEffectNone, ReadOnly: true, Executable: true}
		actions := []RSIControlCapabilityAction{inspect}
		view, err := r.featureSettingView(ctx, key)
		if err != nil {
			return nil, "", err
		}
		if view != nil {
			toggle := RSIControlCapabilityAction{Name: "toggle", Tool: builtin.SettingsUpdateToolName, SideEffect: RSIControlActionSideEffectWrite, ReadOnly: false, RequiresApproval: true}
			switch {
			case !view.Writable && view.RequiresRestart:
				toggle.Reason = "功能契约需重启后生效，不能作为即时开关"
			case !view.HasConsumer:
				toggle.Reason = "功能契约无已验证运行时消费者，切换不会报告成功"
			case !view.Writable:
				toggle.Reason = "功能契约标记为不可写"
			default:
				toggle.Executable = true
			}
			actions = append(actions, toggle)
		}
		entries = append(entries, RSIControlCapability{
			Kind:        RSIControlCapabilityKindFeature,
			ID:          key,
			Name:        feature.Name,
			Description: "功能开关 " + feature.Name + "（运行时装订状态由 featuregate 权威发布）",
			Owner:       RSIControlCapabilityOwnerFeature,
			State:       state,
			Actions:     actions,
		})
	}
	return entries, "", nil
}

func (r *serverRSIControlToolRunner) featureSettingView(ctx context.Context, key string) (*RSISelfSettingView, error) {
	if r.services.RSIRuntime == nil {
		return nil, nil
	}
	views, err := r.services.RSIRuntime.InspectSelfControl(ctx, key)
	if err != nil {
		if errors.Is(err, ErrRSISettingUnknown) {
			return nil, nil
		}
		return nil, err
	}
	if len(views) != 1 {
		return nil, nil
	}
	return &views[0], nil
}

func (r *serverRSIControlToolRunner) rsiPageControlCapabilities(ctx context.Context) ([]RSIControlCapability, string, error) {
	container := r.services.KernelContainer
	if container == nil || container.PageHost == nil {
		return nil, "page: extension page host unavailable", nil
	}
	items, err := container.PageHost.ListNavigation(ctx, extension_page_host.PageNavigationQuery{})
	if err != nil {
		return nil, "", err
	}
	entries := make([]RSIControlCapability, 0, len(items))
	for _, item := range items {
		id := string(item.ExtensionID) + "/" + string(item.PageID)
		state := "enabled"
		if item.Disabled || !item.Effective {
			state = "disabled"
		}
		entries = append(entries, RSIControlCapability{
			Kind:        RSIControlCapabilityKindPage,
			ID:          id,
			Name:        item.Title,
			Description: item.Description,
			Owner:       RSIControlCapabilityOwnerPage,
			State:       state,
			PageKind:    string(rsiIntroducePageKind(item.Kind)),
			RouteKey:    item.RouteKey,
			Route:       rsiPageRoute(item),
			Actions:     []RSIControlCapabilityAction{rsiPageOpenAction(item)},
		})
	}
	return entries, "", nil
}

func rsiPageRoute(item extension_page_host.PageNavigationItem) string {
	route := "/extension/page/" + string(item.PageID)
	if extensionID := strings.TrimSpace(string(item.ExtensionID)); extensionID != "" {
		route += "?extensionId=" + url.QueryEscape(extensionID)
	}
	return route
}

func rsiPageOpenAction(item extension_page_host.PageNavigationItem) RSIControlCapabilityAction {
	action := RSIControlCapabilityAction{
		Name:       "open",
		Tool:       builtin.UIAgentNavigationToolName,
		SideEffect: RSIControlActionSideEffectWrite,
		ReadOnly:   false,
	}
	if !item.Effective || item.Disabled {
		action.Reason = "页面未生效或已禁用，打开由客户端导航执行且不会报成功"
		return action
	}
	action.Executable = true
	return action
}

func (r *serverRSIControlToolRunner) rsiPluginControlCapabilities(ctx context.Context, actor *auth.ActorContext) ([]RSIControlCapability, string, error) {
	container := r.services.KernelContainer
	if container == nil || container.InstallationRepository == nil {
		return nil, "plugin: kernel installation repository unavailable", nil
	}
	items, err := listKernelPackages(ctx, container)
	if err != nil {
		return nil, "", err
	}
	entries := make([]RSIControlCapability, 0, len(items))
	for _, item := range items {
		packageName, _ := item["packageName"].(string)
		if packageName == "" {
			continue
		}
		name, _ := item["name"].(string)
		state := ""
		if stateValue, ok := item["enablementState"].(string); ok {
			state = stateValue
		}
		inspect := RSIControlCapabilityAction{Name: "inspect", Tool: builtin.ExtensionManageToolName, SideEffect: RSIControlActionSideEffectNone, ReadOnly: true}
		if actor.HasPermission(auth.PermSystemAdmin) {
			inspect.Executable = true
		} else {
			inspect.Reason = "缺少 extension.manage 所需的 system.admin 权限"
		}
		enable := RSIControlCapabilityAction{Name: "enable", Tool: builtin.ExtensionManageToolName, SideEffect: RSIControlActionSideEffectWrite, ReadOnly: false, RequiresApproval: true}
		disable := RSIControlCapabilityAction{Name: "disable", Tool: builtin.ExtensionManageToolName, SideEffect: RSIControlActionSideEffectWrite, ReadOnly: false, RequiresApproval: true}
		if actor.HasPermission(auth.PermSystemAdmin) {
			enable.Executable = true
			disable.Executable = true
		} else {
			enable.Reason = "缺少 extensions.manage 所需的 system.admin 权限"
			disable.Reason = "缺少 extensions.manage 所需的 system.admin 权限"
		}
		entries = append(entries, RSIControlCapability{
			Kind:        RSIControlCapabilityKindPlugin,
			ID:          packageName,
			Name:        name,
			Description: "已安装插件 " + packageName,
			Owner:       RSIControlCapabilityOwnerPlugin,
			State:       state,
			Actions:     []RSIControlCapabilityAction{inspect, enable, disable},
		})
	}
	return entries, "", nil
}

func (r *serverRSIControlToolRunner) rsiDeviceControlCapabilities(ctx context.Context, actor *auth.ActorContext) ([]RSIControlCapability, string, error) {
	container := r.services.KernelContainer
	if container == nil || container.DeviceRegistry == nil {
		return nil, "device: host registry unavailable", nil
	}
	records, err := container.DeviceRegistry.ListDevicesBySpace(ctx, runtimeidentity.SpaceID(actor.SpaceID.String()))
	if err != nil {
		return nil, "", err
	}
	entries := make([]RSIControlCapability, 0, len(records))
	for _, record := range records {
		name := record.ReportedName
		if name == "" {
			name = record.Label
		}
		if name == "" {
			name = record.DeviceID.String()
		}
		entries = append(entries, RSIControlCapability{
			Kind:        RSIControlCapabilityKindDevice,
			ID:          record.DeviceID.String(),
			Name:        name,
			Description: "设备 " + record.DeviceID.String() + "（" + string(record.Platform) + "）",
			Owner:       RSIControlCapabilityOwnerDevice,
			State:       string(record.TrustState),
			Actions: []RSIControlCapabilityAction{{
				Name:       "view",
				Tool:       RSIControlCapabilitiesToolName,
				SideEffect: RSIControlActionSideEffectNone,
				ReadOnly:   true,
				Executable: true,
			}},
		})
	}
	return entries, "", nil
}
