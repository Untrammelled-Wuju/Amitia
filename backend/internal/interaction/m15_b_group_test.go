package interaction

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func m15bNow() time.Time {
	return time.Date(2026, 11, 30, 21, 0, 0, 0, time.UTC)
}

func m15bProposal(t *testing.T, kind, target string) EvolutionProposal {
	t.Helper()
	proposal, err := NewEvolutionProposal("evo-goal-1", kind, target, []string{"memory:m2", "memory:m1"}, m15bNow())
	if err != nil {
		t.Fatalf("提案构造失败: %v", err)
	}
	return proposal
}

func m15bSnapshot(target, revision, kind string) CandidateSnapshot {
	snapshot := CandidateSnapshot{
		Target:   target,
		Revision: revision,
		Payload:  map[string]string{"kind": kind, "spec": "spec-" + target},
	}
	if kind == EvolutionTargetKindPlugin {
		snapshot.Payload["manifestJson"] = evolutionTestPluginManifest
		snapshot.Payload["entryCode"] = `exports.activate = async (ctx) => { ctx.handlers.bindTool("count", async (input) => ({count: input.text.length})); };`
	}
	if kind == EvolutionTargetKindStrategy {
		snapshot.Payload["vectorWeight"] = "0.7"
		snapshot.Payload["keywordWeight"] = "0.2"
		snapshot.Payload["recencyWeight"] = "0.1"
		snapshot.Payload["topK"] = "8"
	}
	return snapshot
}

func m15bLineageChain(depth int) []*EvolutionCandidate {
	chain := make([]*EvolutionCandidate, 0, depth)
	for index := 0; index < depth; index++ {
		candidate, _ := NewEvolutionCandidate(fmt.Sprintf("evo-prop-%d", index), fmt.Sprintf("cand:%064d", index), "rev-1", m15bNow())
		if index > 0 {
			candidate.ParentIDs = []string{chain[index-1].ID}
		}
		chain = append(chain, &candidate)
	}
	return chain
}

func TestM15BS04SnapshotHashFieldOrderStable(t *testing.T) {
	first := CandidateSnapshot{
		Target:   "skill/复盘",
		Revision: "rev-1",
		Payload:  map[string]string{"kind": "skill", "spec": "spec-a", "notes": "n"},
	}
	second := CandidateSnapshot{
		Target:   "skill/复盘",
		Revision: "rev-1",
		Payload:  map[string]string{"notes": "n", "spec": "spec-a", "kind": "skill"},
	}
	if first.ComputeSnapshotHash() != second.ComputeSnapshotHash() {
		t.Fatalf("字段顺序不该改变快照哈希: %s != %s", first.ComputeSnapshotHash(), second.ComputeSnapshotHash())
	}
	second.Revision = "rev-2"
	if first.ComputeSnapshotHash() == second.ComputeSnapshotHash() {
		t.Fatalf("目标版本变化必须改变快照哈希")
	}
}

func TestM15BS04SnapshotHashIgnoresDependencyOrder(t *testing.T) {
	first := m15bSnapshot("strategy/沟通方式", "rev-1", "strategy")
	first.DependsOn = []string{"evo-cand-b", "evo-cand-a"}
	first.Conflicts = []string{"plugin:x", "plugin:y"}
	second := m15bSnapshot("strategy/沟通方式", "rev-1", "strategy")
	second.DependsOn = []string{"evo-cand-a", "evo-cand-b"}
	second.Conflicts = []string{"plugin:y", "plugin:x"}
	if first.ComputeSnapshotHash() != second.ComputeSnapshotHash() {
		t.Fatalf("依赖与冲突顺序不该改变快照哈希")
	}
	second.DependsOn = []string{"evo-cand-a"}
	if first.ComputeSnapshotHash() == second.ComputeSnapshotHash() {
		t.Fatalf("依赖集合变化必须改变快照哈希")
	}
}

func TestM15BS04SnapshotHashIgnoresUnknownPayload(t *testing.T) {
	base := m15bSnapshot("plugin/demo", "rev-1", "plugin")
	extended := m15bSnapshot("plugin/demo", "rev-1", "plugin")
	extended.Payload["unknownField"] = "whatever"
	extended.Payload["write"] = "true"
	if base.ComputeSnapshotHash() != extended.ComputeSnapshotHash() {
		t.Fatalf("白名单外字段不得进入快照哈希")
	}
	extended.Payload["spec"] = "spec-other"
	if base.ComputeSnapshotHash() == extended.ComputeSnapshotHash() {
		t.Fatalf("白名单内字段变化必须改变快照哈希")
	}
}

func TestM15BS04SnapshotHashPrefixDistinct(t *testing.T) {
	hash := m15bSnapshot("skill/复盘", "rev-1", "skill").ComputeSnapshotHash()
	if !strings.HasPrefix(hash, EvolutionSnapshotHashPrefix) {
		t.Fatalf("快照哈希前缀错误: %s", hash)
	}
	if strings.HasPrefix(hash, "fp:") {
		t.Fatalf("快照哈希不得复用指纹前缀: %s", hash)
	}
	if len(hash) != len(EvolutionSnapshotHashPrefix)+64 {
		t.Fatalf("快照哈希长度异常: %d", len(hash))
	}
}

func TestM15BS04LineageRejectsMissingParent(t *testing.T) {
	orphan, _ := NewEvolutionCandidate("evo-prop-x", "cand:orphan", "rev-1", m15bNow())
	orphan.ParentIDs = []string{"evo-cand-absent"}
	if err := ValidateLineage([]*EvolutionCandidate{&orphan}); !errors.Is(err, ErrEvolutionLineage) {
		t.Fatalf("缺失父候选必须被拒: %v", err)
	}
	if err := ValidateLineage([]*EvolutionCandidate{nil}); !errors.Is(err, ErrEvolutionLineage) {
		t.Fatalf("空父候选必须被拒: %v", err)
	}
	if err := ValidateLineage(m15bLineageChain(3)); err != nil {
		t.Fatalf("合法谱系被拒: %v", err)
	}
}

func TestM15BS04LineageRejectsCycle(t *testing.T) {
	first, _ := NewEvolutionCandidate("evo-prop-a", "cand:a", "rev-1", m15bNow())
	second, _ := NewEvolutionCandidate("evo-prop-b", "cand:b", "rev-1", m15bNow())
	first.ParentIDs = []string{second.ID}
	second.ParentIDs = []string{first.ID}
	err := ValidateLineage([]*EvolutionCandidate{&first, &second})
	if !errors.Is(err, ErrEvolutionLineage) {
		t.Fatalf("成环谱系必须被拒: %v", err)
	}
	if !strings.Contains(err.Error(), "成环") {
		t.Fatalf("成环错误必须点名原因: %v", err)
	}
}

func TestM15BS04LineageRejectsDepth(t *testing.T) {
	if err := ValidateLineage(m15bLineageChain(EvolutionCandidateMaxDepth)); err != nil {
		t.Fatalf("深度 %d 应放行: %v", EvolutionCandidateMaxDepth, err)
	}
	err := ValidateLineage(m15bLineageChain(EvolutionCandidateMaxDepth + 1))
	if !errors.Is(err, ErrEvolutionLineage) {
		t.Fatalf("深度超限必须被拒: %v", err)
	}
	if !strings.Contains(err.Error(), "深度") {
		t.Fatalf("深度错误必须点名原因: %v", err)
	}
}

func TestM15BS04DependenciesRejectCycleAndLateOrder(t *testing.T) {
	order := []string{"a", "b", "c"}
	if err := ValidateDependencies(order, map[string][]string{"b": {"a"}, "c": {"a", "b"}}); err != nil {
		t.Fatalf("合法依赖被拒: %v", err)
	}
	if err := ValidateDependencies(order, map[string][]string{"a": {"b"}}); !errors.Is(err, ErrEvolutionLineage) {
		t.Fatalf("依赖晚于自身必须被拒: %v", err)
	}
	if err := ValidateDependencies(order, map[string][]string{"a": {"a"}}); !errors.Is(err, ErrEvolutionLineage) {
		t.Fatalf("自依赖必须被拒: %v", err)
	}
	if err := ValidateDependencies(order, map[string][]string{"a": {"absent"}}); !errors.Is(err, ErrEvolutionLineage) {
		t.Fatalf("缺失依赖必须被拒: %v", err)
	}
	if err := ValidateDependencies([]string{"a", "a"}, nil); !errors.Is(err, ErrEvolutionLineage) {
		t.Fatalf("重复计划条目必须被拒: %v", err)
	}
	cycle := ValidateDependencies([]string{"a", "b"}, map[string][]string{"a": {"b"}, "b": {"a"}})
	if !errors.Is(cycle, ErrEvolutionLineage) || !strings.Contains(cycle.Error(), "成环") {
		t.Fatalf("依赖成环必须被拒: %v", cycle)
	}
}

func TestM15BS04ConflictsRejectDuplicateKey(t *testing.T) {
	first := m15bSnapshot("plugin/demo", "rev-1", "plugin")
	first.Conflicts = []string{"plugin:legacy"}
	second := m15bSnapshot("plugin/demo-next", "rev-1", "plugin")
	second.Conflicts = []string{" Plugin:Legacy "}
	if err := ValidateConflicts([]CandidateSnapshot{first, second}); !errors.Is(err, ErrEvolutionConflict) {
		t.Fatalf("同一冲突键不得共存: %v", err)
	}
	second.Conflicts = []string{"plugin:other"}
	if err := ValidateConflicts([]CandidateSnapshot{first, second}); err != nil {
		t.Fatalf("互斥冲突键应放行: %v", err)
	}
}

func TestM15BS05StrategyBuilderDeterministic(t *testing.T) {
	proposal := m15bProposal(t, "strategy", "memory.ranker")
	snapshot := m15bSnapshot("memory.ranker", "rev-3", "strategy")
	firstWorkspace := NewEvolutionBuildWorkspace()
	secondWorkspace := NewEvolutionBuildWorkspace()
	first, err := NewEvolutionStrategyBuilder(firstWorkspace).Build(proposal, snapshot)
	if err != nil {
		t.Fatalf("strategy builder 失败: %v", err)
	}
	second, err := NewEvolutionStrategyBuilder(secondWorkspace).Build(proposal, snapshot)
	if err != nil {
		t.Fatalf("strategy builder 二次失败: %v", err)
	}
	if first.ID != second.ID {
		t.Fatalf("同输入必须同候选 ID: %s != %s", first.ID, second.ID)
	}
	if first.SnapshotHash != second.SnapshotHash || !strings.HasPrefix(first.SnapshotHash, EvolutionSnapshotHashPrefix) {
		t.Fatalf("快照哈希异常: %s / %s", first.SnapshotHash, second.SnapshotHash)
	}
	if first.State != EvolutionSnapshot || first.Revision != 1 || first.TargetRevision != "rev-3" {
		t.Fatalf("候选初始状态异常: %s %d %s", first.State, first.Revision, first.TargetRevision)
	}
	firstFiles := firstWorkspace.Files()
	secondFiles := secondWorkspace.Files()
	if len(firstFiles) != 1 || len(secondFiles) != 1 {
		t.Fatalf("每个候选只应产出一个隔离产物: %v / %v", firstFiles, secondFiles)
	}
	firstBytes, _ := firstWorkspace.Read(firstFiles[0])
	secondBytes, _ := secondWorkspace.Read(secondFiles[0])
	if string(firstBytes) != string(secondBytes) {
		t.Fatalf("同输入产物字节必须一致")
	}
}

func TestM15BS05SkillBuilderDeterministic(t *testing.T) {
	proposal := m15bProposal(t, "skill", "skill/复盘")
	snapshot := m15bSnapshot("skill/复盘", "rev-1", "skill")
	workspace := m15bWorkspaceGuard(t)
	first, err := NewEvolutionSkillBuilder(workspace).Build(proposal, snapshot)
	if err != nil {
		t.Fatalf("skill builder 失败: %v", err)
	}
	second, err := NewEvolutionSkillBuilder(workspace).Build(proposal, snapshot)
	if err != nil {
		t.Fatalf("skill builder 二次失败: %v", err)
	}
	if first.ID != second.ID || first.ProposalID != proposal.ID {
		t.Fatalf("skill 候选不确定: %s / %s", first.ID, second.ID)
	}
	for _, file := range workspace.Files() {
		if !strings.HasPrefix(file, EvolutionBuildArtifactsPrefix) {
			t.Fatalf("产物越界: %s", file)
		}
	}
}

func TestM15BS05PluginBuilderDeterministic(t *testing.T) {
	proposal := m15bProposal(t, "plugin", "plugin/demo")
	changed := m15bSnapshot("plugin/demo", "rev-1", "plugin")
	baseline := m15bSnapshot("plugin/demo", "rev-1", "plugin")
	baseline.Payload["spec"] = "spec-base"
	changed.Payload["spec"] = "spec-changed"
	workspace := NewEvolutionBuildWorkspace()
	first, err := NewEvolutionPluginBuilder(workspace).Build(proposal, baseline)
	if err != nil {
		t.Fatalf("plugin builder 失败: %v", err)
	}
	again, err := NewEvolutionPluginBuilder(workspace).Build(proposal, baseline)
	if err != nil {
		t.Fatalf("plugin builder 二次失败: %v", err)
	}
	other, err := NewEvolutionPluginBuilder(workspace).Build(proposal, changed)
	if err != nil {
		t.Fatalf("plugin builder 变更失败: %v", err)
	}
	if first.ID != again.ID {
		t.Fatalf("plugin 候选不确定: %s != %s", first.ID, again.ID)
	}
	if first.ID == other.ID {
		t.Fatalf("规格变化必须产生不同候选")
	}
}

func TestM15BS05BuilderRejectsKindMismatch(t *testing.T) {
	workspace := NewEvolutionBuildWorkspace()
	skillProposal := m15bProposal(t, "skill", "skill/复盘")
	if _, err := NewEvolutionStrategyBuilder(workspace).Build(skillProposal, m15bSnapshot("skill/复盘", "rev-1", "skill")); !errors.Is(err, ErrEvolutionDomain) {
		t.Fatalf("类型不匹配必须被拒: %v", err)
	}
	strategyProposal := m15bProposal(t, "strategy", "strategy/复盘")
	if _, err := NewEvolutionSkillBuilder(workspace).Build(strategyProposal, m15bSnapshot("strategy/复盘", "rev-1", "strategy")); !errors.Is(err, ErrEvolutionDomain) {
		t.Fatalf("类型不匹配必须被拒: %v", err)
	}
	mismatch := m15bSnapshot("strategy/沟通方式", "rev-1", "plugin")
	if _, err := NewEvolutionStrategyBuilder(workspace).Build(m15bProposal(t, "strategy", "strategy/沟通方式"), mismatch); !errors.Is(err, ErrEvolutionDomain) {
		t.Fatalf("快照声明类型不一致必须被拒: %v", err)
	}
	if len(workspace.Files()) != 0 {
		t.Fatalf("被拒构建不得留下产物: %v", workspace.Files())
	}
}

func TestM15BS05WorkspaceRejectsOutsidePath(t *testing.T) {
	workspace := NewEvolutionBuildWorkspace()
	outside := []string{"backend/internal/interaction/x.json", "/tmp/x.json", "../x.json", "artifacts/rsi/m15-s05/../x.json", "artifacts/rsi/m15-s06/x.json", ""}
	for _, path := range outside {
		if err := workspace.Write(path, []byte("x")); !errors.Is(err, ErrEvolutionDomain) {
			t.Fatalf("越界写入必须被拒 %q: %v", path, err)
		}
	}
	if EvolutionBuildPathAllowed("artifacts/rsi/m15-s05/../escape.json") {
		t.Fatalf("路径归一后不得通过前缀校验")
	}
	if err := workspace.Write("artifacts/rsi/m15-s05/strategy/ok.json", []byte("ok")); err != nil {
		t.Fatalf("前缀内写入应放行: %v", err)
	}
	if len(workspace.Files()) != 1 {
		t.Fatalf("仅应记录一个产物: %v", workspace.Files())
	}
}

func TestM15BS05WorkspacePublishRejected(t *testing.T) {
	workspace := NewEvolutionBuildWorkspace()
	for _, path := range []string{"artifacts/rsi/m15-s05/strategy/ok.json", "plugins-builtin/demo", ""} {
		err := workspace.Publish(path)
		if !errors.Is(err, ErrEvolutionDomain) {
			t.Fatalf("发布必须被拒 %q: %v", path, err)
		}
		if !strings.Contains(err.Error(), "不得发布") {
			t.Fatalf("发布拒绝必须点名原因: %v", err)
		}
	}
}

func TestM15BS05BuilderRejectsWriteDeclaration(t *testing.T) {
	workspace := NewEvolutionBuildWorkspace()
	proposal := m15bProposal(t, "skill", "skill/复盘")
	snapshot := m15bSnapshot("skill/复盘", "rev-1", "skill")
	snapshot.Payload["write"] = "true"
	if _, err := NewEvolutionSkillBuilder(workspace).Build(proposal, snapshot); !errors.Is(err, ErrEvolutionDomain) {
		t.Fatalf("write 声明必须被拒: %v", err)
	}
	if !strings.Contains(ValidateBuildDeclaration(snapshot).Error(), "声明") {
		t.Fatalf("write 拒绝必须点名原因")
	}
	snapshot.Payload["write"] = "false"
	if _, err := NewEvolutionSkillBuilder(workspace).Build(proposal, snapshot); err != nil {
		t.Fatalf("显式声明不写入应放行: %v", err)
	}
	if len(workspace.Files()) != 1 {
		t.Fatalf("仅放行构建留下产物: %v", workspace.Files())
	}
}

func TestM15BS05WorkspaceArtifactsIsolated(t *testing.T) {
	workspace := NewEvolutionBuildWorkspace()
	targets := map[string]string{
		EvolutionTargetKindStrategy: "memory.ranker",
		EvolutionTargetKindSkill:    "skill/复盘",
		EvolutionTargetKindPlugin:   "plugin/demo",
	}
	for _, builder := range EvolutionBuilders(workspace) {
		target := targets[builder.Kind()]
		proposal := m15bProposal(t, builder.Kind(), target)
		candidate, err := builder.Build(proposal, m15bSnapshot(target, "rev-1", builder.Kind()))
		if err != nil {
			t.Fatalf("%s builder 失败: %v", builder.Kind(), err)
		}
		if !strings.HasPrefix(candidate.ID, EvolutionPrefixCandidate) {
			t.Fatalf("候选 ID 前缀异常: %s", candidate.ID)
		}
	}
	files := workspace.Files()
	if len(files) != 4 {
		t.Fatalf("策略、Skill 和插件清单及入口应各自生成文件: %v", files)
	}
	manifestFound, entryFound := false, false
	for _, file := range files {
		if !EvolutionBuildPathAllowed(file) {
			t.Fatalf("产物越界: %s", file)
		}
		if _, ok := workspace.Read(file); !ok {
			t.Fatalf("产物不可读: %s", file)
		}
		manifestFound = manifestFound || strings.HasSuffix(file, "/manifest.json")
		entryFound = entryFound || strings.HasSuffix(file, "/index.js")
	}
	if !manifestFound || !entryFound {
		t.Fatalf("插件清单或入口缺失: %v", files)
	}
}

func TestM15BS10StrategyTargetAccepted(t *testing.T) {
	target, err := ValidateEvolvableTarget(EvolvableTarget{Kind: " strategy ", ID: " memory/沟通方式 "})
	if err != nil {
		t.Fatalf("策略对象应放行: %v", err)
	}
	if target.Kind != EvolutionTargetKindStrategy || target.ID != "memory/沟通方式" {
		t.Fatalf("策略对象归一异常: %#v", target)
	}
	if !strings.HasSuffix(target.StrategyKey, " · 策略") {
		t.Fatalf("策略键必须带策略后缀: %q", target.StrategyKey)
	}
	if target.StrategyKey != "沟通方式 · 策略" {
		t.Fatalf("策略键推导异常: %q", target.StrategyKey)
	}
}

func TestM15BS10SkillPluginTargetAccepted(t *testing.T) {
	skill, err := ValidateEvolvableTarget(EvolvableTarget{Kind: "Skill", ID: "skill/复盘"})
	if err != nil || skill.Kind != EvolutionTargetKindSkill {
		t.Fatalf("skill 对象应放行: %v %#v", err, skill)
	}
	plugin, err := ValidateEvolvableTarget(EvolvableTarget{Kind: "PLUGIN", ID: "plugin/demo"})
	if err != nil || plugin.Kind != EvolutionTargetKindPlugin {
		t.Fatalf("plugin 对象应放行: %v %#v", err, plugin)
	}
	if _, err := ValidateEvolvableTarget(EvolvableTarget{Kind: EvolutionTargetKindSkill, ID: "skill/复盘", StrategyKey: "沟通方式"}); !errors.Is(err, ErrEvolutionTarget) {
		t.Fatalf("skill 携带策略键必须被拒: %v", err)
	}
}

func TestM15BS10PreferenceRejected(t *testing.T) {
	for _, kind := range []string{"preference", " Preference ", "PREFERENCE"} {
		_, err := ValidateEvolvableTarget(EvolvableTarget{Kind: kind, ID: "memory/pref-1"})
		if !errors.Is(err, ErrEvolutionTarget) {
			t.Fatalf("偏好不可进化 %q: %v", kind, err)
		}
	}
	if _, err := ValidateEvolvableTarget(EvolvableTarget{Kind: "strategy", ID: ""}); !errors.Is(err, ErrEvolutionTarget) {
		t.Fatalf("空 ID 必须被拒: %v", err)
	}
}

func TestM15BS10OrdinaryMemoryRejected(t *testing.T) {
	for _, kind := range []string{"fact", "memory", "persona", "goal", ""} {
		if _, err := ValidateEvolvableTarget(EvolvableTarget{Kind: kind, ID: "memory/m1"}); !errors.Is(err, ErrEvolutionTarget) {
			t.Fatalf("普通记忆不可进化 %q: %v", kind, err)
		}
	}
	if EvolvableTargetKindKnown("preference") || !EvolvableTargetKindKnown("strategy") {
		t.Fatalf("白名单判定异常")
	}
	if len(EvolutionEvolvableTargetKinds) != 3 {
		t.Fatalf("白名单必须恰好三类: %v", EvolutionEvolvableTargetKinds)
	}
}

func TestM15BS10TargetNormalized(t *testing.T) {
	target, err := ValidateEvolvableTarget(EvolvableTarget{Kind: "  StRaTeGy\t", ID: "  memory/作息  ", StrategyKey: " 作息 "})
	if err != nil {
		t.Fatalf("归一失败: %v", err)
	}
	if target.Kind != EvolutionTargetKindStrategy || target.ID != "memory/作息" || target.StrategyKey != "作息 · 策略" {
		t.Fatalf("大小写与空白归一异常: %#v", target)
	}
	again, err := ValidateEvolvableTarget(EvolvableTarget{Kind: "strategy", ID: "memory/作息"})
	if err != nil {
		t.Fatalf("二次归一失败: %v", err)
	}
	if again.StrategyKey != target.StrategyKey || again.String() != target.String() {
		t.Fatalf("归一结果必须稳定: %#v / %#v", target, again)
	}
}

func TestM15BS10ConversionBlocked(t *testing.T) {
	preference := EvolvableTarget{Kind: "preference", ID: "memory/pref-1"}
	strategy := EvolvableTarget{Kind: "strategy", ID: "memory/pref-1"}
	if !EvolutionTargetConversionBlocked(preference, strategy) {
		t.Fatalf("偏好转策略必须阻断")
	}
	err := ValidateTargetConversion(preference, strategy)
	if !errors.Is(err, ErrEvolutionTarget) {
		t.Fatalf("偏好转策略必须报错: %v", err)
	}
	if !strings.Contains(err.Error(), "偏好") || !strings.Contains(err.Error(), "策略") {
		t.Fatalf("转换阻断必须点名两端: %v", err)
	}
	if err := ValidateTargetConversion(EvolvableTarget{Kind: "strategy", ID: "memory/a"}, EvolvableTarget{Kind: "skill", ID: "skill/a"}); err != nil {
		t.Fatalf("策略转技能不该阻断: %v", err)
	}
	if err := ValidateTargetConversion(EvolvableTarget{Kind: "strategy", ID: "memory/a"}, EvolvableTarget{Kind: "strategy", ID: "memory/a"}); err != nil {
		t.Fatalf("同类型转换不该阻断: %v", err)
	}
}

func TestM15BS10TargetRevisionResolved(t *testing.T) {
	revision, err := ResolveTargetRevision(EvolvableTarget{Kind: " Strategy ", ID: "memory/沟通方式"}, " rev-9 ")
	if err != nil {
		t.Fatalf("目标版本解析失败: %v", err)
	}
	if revision != "strategy:memory/沟通方式@rev-9" {
		t.Fatalf("目标版本解析异常: %s", revision)
	}
	again, err := ResolveTargetRevision(EvolvableTarget{Kind: "strategy", ID: "memory/沟通方式"}, "rev-9")
	if err != nil || again != revision {
		t.Fatalf("目标版本解析必须确定: %v %s", err, again)
	}
}

func TestM15BS10TargetRevisionRejectsInvalid(t *testing.T) {
	target := EvolvableTarget{Kind: "skill", ID: "skill/复盘"}
	if _, err := ResolveTargetRevision(target, "   "); !errors.Is(err, ErrEvolutionTarget) {
		t.Fatalf("空版本必须被拒: %v", err)
	}
	if _, err := ResolveTargetRevision(target, "rev 1"); !errors.Is(err, ErrEvolutionTarget) {
		t.Fatalf("含空格版本必须被拒: %v", err)
	}
	if _, err := ResolveTargetRevision(EvolvableTarget{Kind: "preference", ID: "memory/p1"}, "rev-1"); !errors.Is(err, ErrEvolutionTarget) {
		t.Fatalf("偏好对象不得解析版本: %v", err)
	}
}

func m15bWorkspaceGuard(t *testing.T) *EvolutionBuildWorkspace {
	t.Helper()
	workspace := NewEvolutionBuildWorkspace()
	if workspace == nil || len(workspace.Files()) != 0 {
		t.Fatalf("隔离工作区初始化异常")
	}
	return workspace
}
