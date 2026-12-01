import { spawnSync } from 'node:child_process'
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'

export const EXIT_CANDIDATE = EXIT_FACES.CANDIDATE

export const CARD_ID = 'B12-S03'

export const FILTER_FILE = 'backend/internal/extension/kernel/plugincontract/binding_filter.go'
export const REGISTRY_FILE = 'backend/internal/extension/kernel/plugincontract/adapter_registry.go'
export const HASH_FILE = 'backend/internal/extension/kernel/plugincontract/contract_hash.go'
export const VALIDATE_FILE = 'backend/internal/extension/kernel/plugincontract/validate.go'
export const BINDING_FILE = 'backend/internal/extension/kernel/plugincontract/provider_binding.go'
export const REPLAN_FILE = 'backend/internal/interaction/runtime_replan.go'
export const GOAL_REGISTRY_FILE = 'backend/internal/decision/goal_registry.go'

export const PROBE_PACKAGE = 'internal/extension/kernel/plugincontract'
export const PROBE_TAG = 'rsi_b12'
export const PROBE_RUN = 'TestB12PlanningCandidateProbe'
export const PROBE_FILE = 'zz_rsi_b12_candidate_probe_test.go'

export const DOMAIN_SERVICE_ID = 'interaction.replan'

export const EXPECTED_GATES = [
  { gate: 'placement', detail: 'placement device does not run on host core' },
  { gate: 'platform', detail: 'platform macos not in android' },
  { gate: 'permission', detail: 'missing required permissions: interaction.replan.write' },
  { gate: 'contractVersion', detail: 'host contract version 1.0.0 is below required 2.0.0' }
]

export const EXPECTED_PROFILE_ERRORS = {
  platformEmpty: 'plugincontract: target profile platform is empty',
  unsupportedPlatform: 'plugincontract: unsupported target platform "solaris", want one of android, ios, linux, macos, windows',
  unsupportedHost: 'plugincontract: unsupported target host kind "edge"',
  badVersion: 'plugincontract: target contract version "1.x": non numeric version segment "x" in "1.x"'
}

export const EXPECTED_ADAPTER_ERRORS = {
  trust: 'plugincontract: adapter trust insufficient: got verified, need official',
  external: 'plugincontract: external adapter registration disabled: com.example.dsh/candidate/external',
  exists: 'plugincontract: adapter already registered: com.example.dsh/candidate/interaction.replan.v1 v1'
}

export const EXPECTED_TERMINAL = { status: 'achieved', revision: '2', revertAllowed: 'false' }

export const EXPECTED_BATCH = { disposition: 'terminal_ignored', statusAfter: 'achieved', revisionAfter: '2' }

export const EXPECTED_REPLAN = { planNil: 'true', goals: '1', achievedPreserved: 'true' }

export const EXPECTED_IDLE = { planNil: 'true', goals: '0', errNil: 'true' }

export const SOURCE_GUARDS = [
  {
    file: FILTER_FILE,
    patterns: [
      'func FilterProviderBindings(bindings []ProviderBinding, profile TargetProfile) (BindingFilterResult, error)',
      'BindingGatePlacement  BindingGate = "placement"',
      'BindingGatePermission BindingGate = "permission"',
      'BindingGateContract   BindingGate = "contractVersion"',
      'return BindingGatePlacement, fmt.Sprintf("placement %s does not run on host %s", binding.Placement, host)',
      'return BindingGatePermission, fmt.Sprintf("missing required permissions: %s", strings.Join(missing, ","))',
      'return BindingGateContract, fmt.Sprintf("host contract version %s is below required %s", provided, required)'
    ],
    why: '候选绑定的四道闸必须存在，且拒绝原因由闸函数原文生成'
  },
  {
    file: REGISTRY_FILE,
    patterns: [
      'ErrAdapterTrust    = errors.New("plugincontract: adapter trust insufficient")',
      'ErrAdapterExternal = errors.New("plugincontract: external adapter registration disabled")',
      'ErrAdapterExists   = errors.New("plugincontract: adapter already registered")',
      'func DefaultAdapterRegistrationPolicy() AdapterRegistrationPolicy {'
    ],
    why: '候选 Adapter 注册面必须按信任等级、外部开关与重复注册拒绝'
  },
  {
    file: GOAL_REGISTRY_FILE,
    patterns: [
      'func (r *GoalRegistry) UpdateStatusAt(id string, status GoalStatus, progress float64, now time.Time) bool',
      'if !canTransitionGoalStatus(goal.Status, status) {',
      'if isTerminalGoalStatus(goal.Status) {',
      'result.Disposition = GoalProgressTerminalIgnore',
      'if from == GoalStatusAchieved {'
    ],
    why: '已完成目标的状态判定必须由注册表负责：终态不可迁移、进度批只做 terminal 忽略'
  },
  {
    file: REPLAN_FILE,
    patterns: [
      'if p.hasAchievedGoalsOnly(goalContext) && continuation.ReplanCount >= continuation.Iteration {',
      'func (p *RuntimePipeline) hasAchievedGoalsOnly(ctx RuntimeGoalContext) bool {',
      'if goal.Status != decision.GoalStatusAchieved && goal.Status != decision.GoalStatusAbandoned {'
    ],
    why: '重规划必须显式判定已完成目标，并只在仍有活跃目标时才继续'
  }
]

export const ABSENT_GUARDS = [
  {
    file: FILTER_FILE,
    patterns: ['os.WriteFile(', 'os.Remove(', 'exec.Command('],
    why: '候选筛选只读，不得落盘或启动外部进程'
  },
  {
    file: REGISTRY_FILE,
    patterns: ['database/sql', 'os.WriteFile('],
    why: '候选注册表必须是内存结构，不得直连存储写入'
  },
  {
    file: REPLAN_FILE,
    patterns: ['registry.Remove(', 'os.WriteFile(', 'os.Create('],
    why: '重规划不得删除目标或落盘，已完成子目标不得被静默丢弃'
  }
]

export const EVIDENCE_ROWS = [
  '落地位闸以 BindingGatePlacement 拒绝 device 候选跑在 core 宿主上',
  '平台闸以 BindingGatePlatform 拒绝 android-only 候选',
  '权限闸以 BindingGatePermission 拒绝缺 interaction.replan.write 授权的候选',
  '版本闸以 BindingGateContract 拒绝宿主 1.0.0 低于 required 2.0.0',
  'Adapter 注册面三闸逐字拒绝：信任等级不足、外部适配器默认关闭、重复注册',
  '已完成目标不可回退：GoalRegistry.UpdateStatusAt 从 achieved 迁回 active 返回 false',
  '已完成目标的进度批被 terminal 忽略：disposition=terminal_ignored 且状态与 revision 不变',
  '重规划在存在已完成目标时仍回传目标上下文，且不产出新行为计划（不伪造计划）',
  '无当前交互目标时重规划提前返回，只回传空目标上下文且不报错',
  '候选未安装：仅内存注册表计入 1 条合法候选，generation=1，生产路由不变'
]

const PROBE_SOURCE = `//go:build rsi_b12

package plugincontract_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/decision"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	"github.com/u-ai/backend/internal/interaction"
)

func b12Adapter(id string, version int, trust plugincontract.TrustLevel, external bool) plugincontract.AdapterDescriptor {
	return plugincontract.AdapterDescriptor{
		ID:                 id,
		ContractVersion:    version,
		SupportedKinds:     []string{"contribution"},
		ContributionSchema: json.RawMessage("{\\"type\\":\\"object\\"}"),
		Trust:              trust,
		External:           external,
	}
}

func TestB12PlanningCandidateProbe(t *testing.T) {
	ctx := context.Background()
	now := time.Unix(1764547200, 0).UTC()

	profile := plugincontract.TargetProfile{
		Platform:        "macos",
		Host:            plugincontract.HostKindCore,
		GrantedPerms:    []string{"interaction.replan.read"},
		ContractVersion: "1.0.0",
	}
	bindings := []plugincontract.ProviderBinding{
		{ProviderID: "candidate.placement/interaction/replan.provider", ServiceID: "interaction.replan", Placement: plugincontract.ServicePlacementDevice, Enabled: true},
		{ProviderID: "candidate.platform/interaction/replan.provider", ServiceID: "interaction.replan", Placement: plugincontract.ServicePlacementCore, Platforms: []string{"android"}, Enabled: true},
		{ProviderID: "candidate.permission/interaction/replan.provider", ServiceID: "interaction.replan", Placement: plugincontract.ServicePlacementCore, RequiredPermissions: []string{"interaction.replan.write"}, Enabled: true},
		{ProviderID: "candidate.version/interaction/replan.provider", ServiceID: "interaction.replan", Placement: plugincontract.ServicePlacementCore, MinContractVersion: "2.0.0", Enabled: true},
		{ProviderID: "candidate.clean", ServiceID: "interaction.replan", Placement: plugincontract.ServicePlacementCore, Platforms: []string{"macos"}, RequiredPermissions: []string{"interaction.replan.read"}, MinContractVersion: "1.0.0", Enabled: true},
	}
	result, err := plugincontract.FilterProviderBindings(bindings, profile)
	if err != nil {
		t.Fatalf("b12-s03 error=filter 原因=%v", err)
	}
	for _, rejection := range result.Rejected {
		fmt.Printf("b12-s03 gate=%s provider=%s detail=%s\\n", rejection.Gate, rejection.ProviderID, rejection.Detail)
	}
	fmt.Printf("b12-s03 filter candidates=%d rejected=%d candidateIds=%v\\n", len(result.Candidates), len(result.Rejected), result.CandidateIDs())

	invalid := []struct {
		name    string
		profile plugincontract.TargetProfile
	}{
		{"platformEmpty", plugincontract.TargetProfile{Host: plugincontract.HostKindCore}},
		{"unsupportedPlatform", plugincontract.TargetProfile{Platform: "solaris", Host: plugincontract.HostKindCore}},
		{"unsupportedHost", plugincontract.TargetProfile{Platform: "macos", Host: "edge"}},
		{"badVersion", plugincontract.TargetProfile{Platform: "macos", Host: plugincontract.HostKindCore, ContractVersion: "1.x"}},
	}
	for _, item := range invalid {
		invalidErr := item.profile.Validate()
		if invalidErr == nil {
			t.Fatalf("b12-s03 error=profile name=%s 预期报错", item.name)
		}
		fmt.Printf("b12-s03 profile %s=%s\\n", item.name, invalidErr.Error())
	}

	emptyHash := plugincontract.ValidateContractHash("")
	malformed := plugincontract.ValidateContractHash("abc")
	if emptyHash == nil || malformed == nil {
		t.Fatalf("b12-s03 error=hash-guard 原因为空")
	}
	fmt.Printf("b12-s03 hash empty=%s\\n", emptyHash.Error())
	fmt.Printf("b12-s03 hash malformed=%s\\n", malformed.Error())

	registry := plugincontract.NewAdapterRegistry(plugincontract.DefaultAdapterRegistrationPolicy())
	trustErr := registry.Register(b12Adapter("com.example.dsh/candidate/adapter", 1, plugincontract.TrustVerified, false))
	externalErr := registry.Register(b12Adapter("com.example.dsh/candidate/external", 1, plugincontract.TrustOfficial, true))
	if trustErr == nil || externalErr == nil {
		t.Fatalf("b12-s03 error=registry-guard 原因为空")
	}
	fmt.Printf("b12-s03 adapter trust=%s\\n", trustErr.Error())
	fmt.Printf("b12-s03 adapter external=%s\\n", externalErr.Error())
	accepted := registry.Register(b12Adapter("com.example.dsh/candidate/interaction.replan.v1", 1, plugincontract.TrustOfficial, false))
	if accepted != nil {
		t.Fatalf("b12-s03 error=accept 原因=%v", accepted)
	}
	duplicated := registry.Register(b12Adapter("com.example.dsh/candidate/interaction.replan.v1", 1, plugincontract.TrustOfficial, false))
	if duplicated == nil {
		t.Fatalf("b12-s03 error=duplicate 原因为空")
	}
	fmt.Printf("b12-s03 adapter exists=%s\\n", duplicated.Error())
	snapshot := registry.Snapshot()
	fmt.Printf("b12-s03 registry generation=%d adapters=%d installedIntoProduction=false\\n", snapshot.Generation, len(snapshot.Adapters))

	goals := decision.NewGoalRegistry()
	goal := decision.NewGoal(decision.GoalCreateRequest{
		SpaceID:        "space-b12",
		CharacterID:    "char-b12",
		ConversationID: "conv-b12",
		Type:           decision.GoalTypeSupport,
		Priority:       decision.GoalPriorityNormal,
		Description:    "support_current_interaction",
		Trigger:        decision.GoalTrigger{Kind: decision.GoalTriggerUserMessage, RequestID: "req-b12"},
	}, now.Add(-time.Hour))
	if err := goals.Register(goal); err != nil {
		t.Fatalf("b12-s03 error=goal-register 原因=%v", err)
	}
	if !goals.UpdateStatusAt(goal.ID, decision.GoalStatusAchieved, 1, now) {
		t.Fatalf("b12-s03 error=goal-achieve 原因=无法标记已完成")
	}
	achieved, found := goals.Get(goal.ID)
	if !found {
		t.Fatalf("b12-s03 error=goal-get 原因=已完成目标丢失")
	}
	revertAllowed := goals.UpdateStatusAt(goal.ID, decision.GoalStatusActive, 0.5, now)
	fmt.Printf("b12-s03 terminal status=%s revision=%d revertAllowed=%t\\n", achieved.Status, achieved.Revision, revertAllowed)

	results, batchErr := goals.ApplyProgressBatch([]decision.GoalProgressUpdate{
		{
			GoalRef:          decision.GoalRef{ID: goal.ID, Revision: achieved.Revision},
			ObservationID:    "obs-b12-1",
			ExpectedRevision: achieved.Revision,
			Disposition:      decision.GoalProgressAdvanced,
			NextStatus:       decision.GoalStatusActive,
			CurrentProgress:  achieved.Progress,
			NextProgress:     0.5,
			Apply:            true,
		},
	}, now)
	if batchErr != nil {
		t.Fatalf("b12-s03 error=progress-batch 原因=%v", batchErr)
	}
	disposition := ""
	if len(results) > 0 {
		disposition = string(results[0].Disposition)
	}
	afterBatch, _ := goals.Get(goal.ID)
	fmt.Printf("b12-s03 batch disposition=%s statusAfter=%s revisionAfter=%d\\n", disposition, afterBatch.Status, afterBatch.Revision)

	pipeline := interaction.NewRuntimePipeline(nil, nil, nil)
	pipeline.SetGoalRegistry(goals)
	scope := interaction.InteractionScope{SpaceID: "space-b12", CharacterID: "char-b12", ConversationID: "conv-b12", RequestID: "req-b12"}
	replanned, replanErr := pipeline.Replan(ctx, scope, interaction.RuntimeAssembly{}, &interaction.ProcessRequest{
		SpaceID:        "space-b12",
		CharacterID:    "char-b12",
		ConversationID: "conv-b12",
		InteractionID:  "interaction-1",
	}, decision.ContinuationDecision{Disposition: decision.ContinuationReplan, Iteration: 1, ReplanCount: 0})
	if replanErr != nil {
		t.Fatalf("b12-s03 error=replan 原因=%v", replanErr)
	}
	preserved := false
	if current, ok := goals.Get(goal.ID); ok {
		preserved = current.Status == decision.GoalStatusAchieved && current.Revision == achieved.Revision
	}
	currentID := ""
	if replanned.Goals.Current != nil {
		currentID = replanned.Goals.Current.ID
	}
	fmt.Printf("b12-s03 replan planNil=%t goals=%d current=%s achievedPreserved=%t\\n", replanned.BehaviorPlan == nil, len(replanned.Goals.Active), currentID, preserved)

	idle, idleErr := pipeline.Replan(ctx, scope, interaction.RuntimeAssembly{}, &interaction.ProcessRequest{}, decision.ContinuationDecision{Disposition: decision.ContinuationReplan, Iteration: 0, ReplanCount: 0})
	fmt.Printf("b12-s03 idle planNil=%t goals=%d errNil=%t\\n", idle.BehaviorPlan == nil, len(idle.Goals.Active), idleErr == nil)
}
`

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function parseRows(log, prefix = 'b12-s03 ') {
  const rows = []
  for (const line of String(log ?? '').split('\n')) {
    const index = line.indexOf(prefix)
    if (index < 0) continue
    rows.push(line.slice(index + prefix.length).trim())
  }
  return rows
}

export function parseGateRows(rows) {
  const gates = {}
  for (const row of rows) {
    const match = /^gate=(\S+) provider=(\S+) detail=(.*)$/.exec(row)
    if (!match) continue
    gates[match[1]] = { provider: match[2], detail: match[3] }
  }
  return gates
}

export function parsePrefixedRows(rows, prefix) {
  const parsed = {}
  for (const row of rows) {
    if (!row.startsWith(`${prefix} `)) continue
    const index = row.indexOf('=', prefix.length + 1)
    if (index < 0) continue
    parsed[row.slice(prefix.length + 1, index)] = row.slice(index + 1)
  }
  return parsed
}

export function parseFlatRow(row) {
  const fields = {}
  for (const token of String(row ?? '').split(' ')) {
    const index = token.indexOf('=')
    if (index <= 0) continue
    fields[token.slice(0, index)] = token.slice(index + 1)
  }
  return fields
}

export function planningRows(rows) {
  const terminal = parseFlatRow(rows.find((row) => row.startsWith('terminal ')))
  const batch = parseFlatRow(rows.find((row) => row.startsWith('batch ')))
  const replan = parseFlatRow(rows.find((row) => row.startsWith('replan ')))
  const idle = parseFlatRow(rows.find((row) => row.startsWith('idle ')))
  return { terminal, batch, replan, idle }
}

export function runGoProbe(root) {
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b12-s03-'))
  try {
    const sourcePath = resolve(dir, PROBE_FILE)
    writeFileSync(sourcePath, PROBE_SOURCE, 'utf8')
    const targetPath = resolve(root, 'backend', PROBE_PACKAGE, PROBE_FILE)
    const overlayPath = resolve(dir, 'overlay.json')
    writeFileSync(overlayPath, `${JSON.stringify({ Replace: { [targetPath]: sourcePath } })}\n`, 'utf8')
    const result = spawnSync(
      'go',
      ['test', `-overlay=${overlayPath}`, '-tags', PROBE_TAG, '-count=1', '-run', PROBE_RUN, '-v', `./${PROBE_PACKAGE}`],
      { cwd: resolve(root, 'backend'), encoding: 'utf8', env: cleanEnv() }
    )
    const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
    return { status: result.status, log, rows: parseRows(log) }
  } finally {
    rmSync(dir, { recursive: true, force: true })
  }
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root)]
  const probe = runGoProbe(root)
  if (probe.status !== 0) problems.push(`候选探针未通过：\n${probe.log}`)
  const gates = parseGateRows(probe.rows)
  for (const expected of EXPECTED_GATES) {
    const actual = gates[expected.gate]
    if (!actual) {
      problems.push(`缺失 ${expected.gate} 闸的拒绝记录`)
      continue
    }
    if (actual.detail !== expected.detail) {
      problems.push(`${expected.gate} 闸拒绝原因未逐字保留：期望「${expected.detail}」，实际「${actual.detail}」`)
    }
  }
  const profileRows = parsePrefixedRows(probe.rows, 'profile')
  for (const [key, expected] of Object.entries(EXPECTED_PROFILE_ERRORS)) {
    if (profileRows[key] !== expected) problems.push(`非法目标画像 ${key} 文案不符：期望「${expected}」，实际「${profileRows[key] ?? ''}」`)
  }
  const hashRows = parsePrefixedRows(probe.rows, 'hash')
  const adapterRows = parsePrefixedRows(probe.rows, 'adapter')
  for (const [key, expected] of Object.entries(EXPECTED_ADAPTER_ERRORS)) {
    if (adapterRows[key] !== expected) problems.push(`Adapter 注册面 ${key} 文案不符：期望「${expected}」，实际「${adapterRows[key] ?? ''}」`)
  }
  const filter = parseFlatRow(probe.rows.find((row) => row.startsWith('filter ')))
  if (filter.candidates !== '1') problems.push(`合规候选应只有 1 条，实际 ${filter.candidates ?? '缺失'}`)
  if (filter.rejected !== String(EXPECTED_GATES.length)) problems.push(`被拒候选应为 ${EXPECTED_GATES.length} 条，实际 ${filter.rejected ?? '缺失'}`)
  if (filter.candidateIds !== '[candidate.clean]') problems.push(`合规候选项应为 candidate.clean，实际 ${filter.candidateIds ?? '缺失'}`)
  const registry = parseFlatRow(probe.rows.find((row) => row.startsWith('registry ')))
  if (registry.installedIntoProduction !== 'false') problems.push('候选探针必须声明未安装到生产注册表')
  if (registry.generation !== '1' || registry.adapters !== '1') problems.push(`内存注册表状态异常：generation=${registry.generation} adapters=${registry.adapters}`)

  const planning = planningRows(probe.rows)
  for (const [key, expected] of Object.entries(EXPECTED_TERMINAL)) {
    if (planning.terminal[key] !== expected) problems.push(`已完成目标终态 ${key} 期望 ${expected}，实际 ${planning.terminal[key] ?? '缺失'}`)
  }
  for (const [key, expected] of Object.entries(EXPECTED_BATCH)) {
    if (planning.batch[key] !== expected) problems.push(`已完成目标进度批 ${key} 期望 ${expected}，实际 ${planning.batch[key] ?? '缺失'}`)
  }
  for (const [key, expected] of Object.entries(EXPECTED_REPLAN)) {
    if (planning.replan[key] !== expected) problems.push(`重规划 ${key} 期望 ${expected}，实际 ${planning.replan[key] ?? '缺失'}`)
  }
  for (const [key, expected] of Object.entries(EXPECTED_IDLE)) {
    if (planning.idle[key] !== expected) problems.push(`无活跃目标重规划 ${key} 期望 ${expected}，实际 ${planning.idle[key] ?? '缺失'}`)
  }

  const evidenceRows = [
    ...EVIDENCE_ROWS,
    ...EXPECTED_GATES.map((gate) => `逐字断言 gate=${gate.gate} detail=${gate.detail}`),
    ...Object.entries(EXPECTED_ADAPTER_ERRORS).map(([key, value]) => `逐字断言 adapter ${key}=${value}`),
    `合规候选 candidates=${filter.candidates} 被拒 rejected=${filter.rejected} candidateIds=${filter.candidateIds}`,
    `终态保护 status=${planning.terminal.status} revision=${planning.terminal.revision} revertAllowed=${planning.terminal.revertAllowed}`,
    `进度批 disposition=${planning.batch.disposition} statusAfter=${planning.batch.statusAfter} revisionAfter=${planning.batch.revisionAfter}`,
    `重规划 planNil=${planning.replan.planNil} goals=${planning.replan.goals} current=${planning.replan.current} achievedPreserved=${planning.replan.achievedPreserved}；空闲路径 planNil=${planning.idle.planNil} goals=${planning.idle.goals} errNil=${planning.idle.errNil}`,
    `内存注册表 generation=${registry.generation} adapters=${registry.adapters} installedIntoProduction=${registry.installedIntoProduction}`
  ]
  const checks = [
    { id: 'placement-gate', ok: gates.placement?.detail === EXPECTED_GATES[0].detail, detail: `placement 闸：${gates.placement?.detail ?? '缺失'}` },
    { id: 'platform-gate', ok: gates.platform?.detail === EXPECTED_GATES[1].detail, detail: `platform 闸：${gates.platform?.detail ?? '缺失'}` },
    { id: 'permission-gate', ok: gates.permission?.detail === EXPECTED_GATES[2].detail, detail: `permission 闸：${gates.permission?.detail ?? '缺失'}` },
    { id: 'version-gate', ok: gates.contractVersion?.detail === EXPECTED_GATES[3].detail, detail: `contractVersion 闸：${gates.contractVersion?.detail ?? '缺失'}` },
    {
      id: 'adapter-registry',
      ok: Object.entries(EXPECTED_ADAPTER_ERRORS).every(([key, value]) => adapterRows[key] === value),
      detail: '信任/外部/重复三闸文案逐字命中'
    },
    {
      id: 'profile-input',
      ok: Object.entries(EXPECTED_PROFILE_ERRORS).every(([key, value]) => profileRows[key] === value),
      detail: `非法画像四类文案逐字命中，例：${profileRows.unsupportedPlatform ?? '缺失'}`
    },
    {
      id: 'contract-hash-gate',
      ok: Object.entries({
        empty: 'plugincontract: contract hash is empty',
        malformed: 'plugincontract: contract hash "abc" must be 64 hex characters'
      }).every(([key, value]) => hashRows[key] === value),
      detail: `哈希闸文案 ${hashRows.empty ?? '缺失'} / ${hashRows.malformed ?? '缺失'}`
    },
    {
      id: 'terminal-goal-protected',
      ok: Object.entries(EXPECTED_TERMINAL).every(([key, value]) => planning.terminal[key] === value),
      detail: `已完成目标 status=${planning.terminal.status ?? '缺失'} revertAllowed=${planning.terminal.revertAllowed ?? '缺失'}`
    },
    {
      id: 'terminal-batch-ignored',
      ok: Object.entries(EXPECTED_BATCH).every(([key, value]) => planning.batch[key] === value),
      detail: `进度批 disposition=${planning.batch.disposition ?? '缺失'} revisionAfter=${planning.batch.revisionAfter ?? '缺失'}`
    },
    {
      id: 'replan-keeps-goals',
      ok: Object.entries(EXPECTED_REPLAN).every(([key, value]) => planning.replan[key] === value) && Object.entries(EXPECTED_IDLE).every(([key, value]) => planning.idle[key] === value),
      detail: `重规划保留已完成目标 planNil=${planning.replan.planNil ?? '缺失'} goals=${planning.replan.goals ?? '缺失'} achievedPreserved=${planning.replan.achievedPreserved ?? '缺失'}`
    },
    {
      id: 'no-install',
      ok: registry.installedIntoProduction === 'false' && filter.candidates === '1' && filter.rejected === String(EXPECTED_GATES.length),
      detail: `合规候选 ${filter.candidates} 条、被拒 ${filter.rejected} 条、未安装插件`
    },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: {
      candidates: Number(filter.candidates ?? 0),
      rejected: Number(filter.rejected ?? 0),
      gates: EXPECTED_GATES.length,
      adapterGates: Object.keys(EXPECTED_ADAPTER_ERRORS).length,
      installed: 0,
      terminalGoalsProtected: 1,
      replanPaths: 2
    },
    sourceHash: sourceHash(root, [FILTER_FILE, REGISTRY_FILE, HASH_FILE, VALIDATE_FILE, BINDING_FILE, REPLAN_FILE, GOAL_REGISTRY_FILE]),
    command: `node scripts/rsi/b12-s03-candidate.mjs && cd backend && go test -tags ${PROBE_TAG} -run ${PROBE_RUN} ./${PROBE_PACKAGE}（候选与规划对象在探针内存中构造，不安装插件）`,
    checks,
    rows: evidenceRows,
    problems,
    isolationProof: '候选绑定、Adapter 描述符、目标注册表与 RuntimePipeline 均为探针内存对象；未安装插件、未写 AmitiaData、未启动 Core、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
