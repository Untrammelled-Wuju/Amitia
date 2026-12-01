import { spawnSync } from 'node:child_process'
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'

export const EXIT_CANDIDATE = EXIT_FACES.CANDIDATE

export const CARD_ID = 'B09-S03'

export const FILTER_FILE = 'backend/internal/extension/kernel/plugincontract/binding_filter.go'
export const REGISTRY_FILE = 'backend/internal/extension/kernel/plugincontract/adapter_registry.go'
export const HASH_FILE = 'backend/internal/extension/kernel/plugincontract/contract_hash.go'
export const VALIDATE_FILE = 'backend/internal/extension/kernel/plugincontract/validate.go'
export const BINDING_FILE = 'backend/internal/extension/kernel/plugincontract/provider_binding.go'
export const REFLECTION_FILE = 'backend/internal/interaction/reflection.go'
export const SUPERVISOR_FILE = 'backend/internal/mindruntime/reflection_supervisor.go'

export const PROBE_PACKAGE = 'internal/extension/kernel/plugincontract'
export const PROBE_TAG = 'rsi_b09'
export const PROBE_RUN = 'TestB09CandidateProbe'
export const PROBE_FILE = 'zz_rsi_b09_candidate_probe_test.go'

export const DOMAIN_SERVICE_ID = 'reflection.run'

export const EXPECTED_GATES = [
  { gate: 'placement', detail: 'placement device does not run on host core' },
  { gate: 'platform', detail: 'platform macos not in android' },
  { gate: 'permission', detail: 'missing required permissions: reflection.run.write' },
  { gate: 'contractVersion', detail: 'host contract version 1.0.0 is below required 2.0.0' }
]

export const EXPECTED_PROFILE_ERRORS = {
  platformEmpty: 'plugincontract: target profile platform is empty',
  unsupportedPlatform: 'plugincontract: unsupported target platform "solaris", want one of android, ios, linux, macos, windows',
  unsupportedHost: 'plugincontract: unsupported target host kind "edge"',
  badVersion: 'plugincontract: target contract version "1.x": non numeric version segment "x" in "1.x"'
}

export const EXPECTED_HASH_ERRORS = {
  empty: 'plugincontract: contract hash is empty',
  malformed: 'plugincontract: contract hash "abc" must be 64 hex characters'
}

export const EXPECTED_ADAPTER_ERRORS = {
  trust: 'plugincontract: adapter trust insufficient: got verified, need official',
  external: 'plugincontract: external adapter registration disabled: com.example.dsh/candidate/external',
  exists: 'plugincontract: adapter already registered: com.example.dsh/candidate/reflection.run.v1 v1'
}

export const EXPECTED_SUPERVISOR_REJECTION = '证据数 1 不足，至少需要 3；置信度 0.20 不足，至少需要 0.50'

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
    file: FILTER_FILE,
    patterns: ['Detail     string      `json:"detail"`', 'sort.SliceStable(result.Rejected, func(i, j int) bool {'],
    why: '拒绝结构必须原样携带 Detail，并按稳定顺序输出，逐字断言才有意义'
  },
  {
    file: REGISTRY_FILE,
    patterns: [
      'ErrAdapterTrust    = errors.New("plugincontract: adapter trust insufficient")',
      'ErrAdapterExternal = errors.New("plugincontract: external adapter registration disabled")',
      'ErrAdapterExists   = errors.New("plugincontract: adapter already registered")',
      'func DefaultAdapterRegistrationPolicy() AdapterRegistrationPolicy {',
      'if descriptor.Trust.Rank() < r.policy.MinTrust.Rank() {'
    ],
    why: '候选 Adapter 注册面必须按信任等级、外部开关与重复注册拒绝'
  },
  {
    file: SUPERVISOR_FILE,
    patterns: [
      'func (rs *ReflectionSupervisor) ApproveReflectionCandidateAt(candidate ReflectionCandidate, evidenceCount int, now time.Time) ReflectionApprovalResult',
      'reasons = append(reasons, fmt.Sprintf("证据数 %d 不足，至少需要 %d", evidenceCount, rs.Config.MinEvidenceForApproval))',
      'reasons = append(reasons, fmt.Sprintf("置信度 %.2f 不足，至少需要 %.2f", candidate.Confidence, rs.Config.MinConfidenceForApproval))'
    ],
    why: '反思候选必须经监督者审批，拒绝理由文案是逐字断言的对象'
  },
  {
    file: REFLECTION_FILE,
    patterns: ['if !approvalResult.Approved || approvalResult.Escalated {', 'outboxID, err := s.appendApprovedEvent(candidate, scopeKey, input, evidenceCount)'],
    why: '未获批候选必须在落 outbox 之前返回，候选不得自行改写发布裁决'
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
    file: REFLECTION_FILE,
    patterns: ['reflection.run.write'],
    why: 'B09 反思入口只读证据，任何写权限文案都意味着候选可借机提权'
  }
]

export const EVIDENCE_ROWS = [
  '落地位闸以 BindingGatePlacement 拒绝 device 候选跑在 core 宿主上',
  '平台闸以 BindingGatePlatform 拒绝 android-only 候选',
  '权限闸以 BindingGatePermission 拒绝缺 reflection.run.write 授权的候选',
  '版本闸以 BindingGateContract 拒绝宿主 1.0.0 低于 required 2.0.0',
  'Adapter 注册面三闸逐字拒绝：信任等级不足、外部适配器默认关闭、重复注册',
  '四道闸的拒绝原因逐字保留，未包装、未截断、未改写成固定文案',
  '非法目标画像四类输入逐条给出原文错误：空平台、未知平台、未知宿主、非法版本段',
  '反思候选证据不足且置信度不足时监督者驳回，两条拒绝理由逐字保留',
  '未获批候选不落 outbox：审批门在 appendApprovedEvent 之前返回',
  '候选未安装：仅内存注册表计入 1 条合法候选，generation=1，生产路由不变'
]

const PROBE_SOURCE = `//go:build rsi_b09

package plugincontract_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	"github.com/u-ai/backend/internal/mindruntime"
)

func b09Adapter(id string, version int, trust plugincontract.TrustLevel, external bool) plugincontract.AdapterDescriptor {
	return plugincontract.AdapterDescriptor{
		ID:                 id,
		ContractVersion:    version,
		SupportedKinds:     []string{"contribution"},
		ContributionSchema: json.RawMessage("{\\"type\\":\\"object\\"}"),
		Trust:              trust,
		External:           external,
	}
}

func orNone(reasons []string) string {
	if len(reasons) == 0 {
		return "none"
	}
	return strings.Join(reasons, "；")
}

func TestB09CandidateProbe(t *testing.T) {
	profile := plugincontract.TargetProfile{
		Platform:        "macos",
		Host:            plugincontract.HostKindCore,
		GrantedPerms:    []string{"reflection.run.read"},
		ContractVersion: "1.0.0",
	}
	bindings := []plugincontract.ProviderBinding{
		{ProviderID: "candidate.placement/reflection/run.provider", ServiceID: "reflection.run", Placement: plugincontract.ServicePlacementDevice, Enabled: true},
		{ProviderID: "candidate.platform/reflection/run.provider", ServiceID: "reflection.run", Placement: plugincontract.ServicePlacementCore, Platforms: []string{"android"}, Enabled: true},
		{ProviderID: "candidate.permission/reflection/run.provider", ServiceID: "reflection.run", Placement: plugincontract.ServicePlacementCore, RequiredPermissions: []string{"reflection.run.write"}, Enabled: true},
		{ProviderID: "candidate.version/reflection/run.provider", ServiceID: "reflection.run", Placement: plugincontract.ServicePlacementCore, MinContractVersion: "2.0.0", Enabled: true},
		{ProviderID: "candidate.clean", ServiceID: "reflection.run", Placement: plugincontract.ServicePlacementCore, Platforms: []string{"macos"}, RequiredPermissions: []string{"reflection.run.read"}, MinContractVersion: "1.0.0", Enabled: true},
	}
	result, err := plugincontract.FilterProviderBindings(bindings, profile)
	if err != nil {
		t.Fatalf("b09-s03 error=filter 原因=%v", err)
	}
	for _, rejection := range result.Rejected {
		fmt.Printf("b09-s03 gate=%s provider=%s detail=%s\\n", rejection.Gate, rejection.ProviderID, rejection.Detail)
	}
	fmt.Printf("b09-s03 filter candidates=%d rejected=%d candidateIds=%v\\n", len(result.Candidates), len(result.Rejected), result.CandidateIDs())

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
			t.Fatalf("b09-s03 error=profile name=%s 预期报错", item.name)
		}
		fmt.Printf("b09-s03 profile %s=%s\\n", item.name, invalidErr.Error())
	}

	emptyHash := plugincontract.ValidateContractHash("")
	malformed := plugincontract.ValidateContractHash("abc")
	if emptyHash == nil || malformed == nil {
		t.Fatalf("b09-s03 error=hash-guard 原因为空")
	}
	fmt.Printf("b09-s03 hash empty=%s\\n", emptyHash.Error())
	fmt.Printf("b09-s03 hash malformed=%s\\n", malformed.Error())

	registry := plugincontract.NewAdapterRegistry(plugincontract.DefaultAdapterRegistrationPolicy())
	trustErr := registry.Register(b09Adapter("com.example.dsh/candidate/adapter", 1, plugincontract.TrustVerified, false))
	externalErr := registry.Register(b09Adapter("com.example.dsh/candidate/external", 1, plugincontract.TrustOfficial, true))
	if trustErr == nil || externalErr == nil {
		t.Fatalf("b09-s03 error=registry-guard 原因为空")
	}
	fmt.Printf("b09-s03 adapter trust=%s\\n", trustErr.Error())
	fmt.Printf("b09-s03 adapter external=%s\\n", externalErr.Error())
	accepted := registry.Register(b09Adapter("com.example.dsh/candidate/reflection.run.v1", 1, plugincontract.TrustOfficial, false))
	if accepted != nil {
		t.Fatalf("b09-s03 error=accept 原因=%v", accepted)
	}
	duplicated := registry.Register(b09Adapter("com.example.dsh/candidate/reflection.run.v1", 1, plugincontract.TrustOfficial, false))
	if duplicated == nil {
		t.Fatalf("b09-s03 error=duplicate 原因为空")
	}
	fmt.Printf("b09-s03 adapter exists=%s\\n", duplicated.Error())
	snapshot := registry.Snapshot()
	fmt.Printf("b09-s03 registry generation=%d adapters=%d installedIntoProduction=false\\n", snapshot.Generation, len(snapshot.Adapters))

	now := time.Unix(1764547200, 0).UTC()
	supervisor := mindruntime.NewReflectionSupervisor("char-b09", mindruntime.ReflectionApprovalConfig{
		MinEvidenceForApproval:   3,
		MinConfidenceForApproval: 0.5,
		MaxBeliefAdjustPerCycle:  5,
		MaxAbstractionsPerCycle:  10,
	}, mindruntime.SupervisorConfig{
		MinEvidenceCount:  1,
		MaxCounterexample: 1,
		MinAuthority:      0,
		BudgetThreshold:   0.8,
		SensitiveEscalate: false,
	})
	rejected := supervisor.ApproveReflectionCandidateAt(mindruntime.ReflectionCandidate{
		ID:          "ref-candidate-weak",
		CharacterID: "char-b09",
		Confidence:  0.2,
	}, 1, now)
	approved := supervisor.ApproveReflectionCandidateAt(mindruntime.ReflectionCandidate{
		ID:                "ref-candidate-strong",
		CharacterID:       "char-b09",
		Confidence:        0.8,
		BeliefAdjustments: []mindruntime.BeliefAdjustment{{BeliefKey: "belief/tool_result", OldStrength: 0, NewStrength: 0.8, Reason: "事件 obs-1"}},
	}, 4, now)
	fmt.Printf("b09-s03 supervisor rejected rejectedApproved=%t escalated=%t reasons=%s\\n",
		rejected.Approved, rejected.Escalated, strings.Join(rejected.RejectedReasons, "；"))
	fmt.Printf("b09-s03 supervisor approved approvedApproved=%t escalated=%t reasons=%s\\n",
		approved.Approved, approved.Escalated, orNone(approved.RejectedReasons))
}
`

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function parseRows(log, prefix = 'b09-s03 ') {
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

export function parseSupervisorRow(row) {
  const match = /^supervisor (\S+) (?:rejected|approved)Approved=(\S+) escalated=(\S+) reasons=(.*)$/.exec(String(row ?? ''))
  if (!match) return null
  return { name: match[1], approved: match[2], escalated: match[3], reasons: match[4] }
}

export function approvalOrder(root) {
  const text = readFileSync(resolve(root, REFLECTION_FILE), 'utf8')
  const gate = text.indexOf('if !approvalResult.Approved || approvalResult.Escalated {')
  const append = text.indexOf('outboxID, err := s.appendApprovedEvent(')
  return { approvalBeforeOutbox: gate >= 0 && append >= 0 && gate < append, gate, append }
}

export function runGoProbe(root) {
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b09-s03-'))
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
  for (const [key, expected] of Object.entries(EXPECTED_HASH_ERRORS)) {
    if (hashRows[key] !== expected) problems.push(`契约哈希闸 ${key} 文案不符：期望「${expected}」，实际「${hashRows[key] ?? ''}」`)
  }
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
  const supervisorRows = probe.rows.map(parseSupervisorRow).filter(Boolean)
  const rejectedRow = supervisorRows.find((row) => row.name === 'rejected')
  const approvedRow = supervisorRows.find((row) => row.name === 'approved')
  if (!rejectedRow) problems.push('缺失监督者驳回记录')
  if (!approvedRow) problems.push('缺失监督者通过记录')
  if (rejectedRow) {
    if (rejectedRow.approved !== 'false') problems.push(`证据与置信度均不足时监督者必须驳回，实际 approved=${rejectedRow.approved}`)
    if (rejectedRow.escalated !== 'false') problems.push(`默认不要求人工复核，驳回不得升级，实际 escalated=${rejectedRow.escalated}`)
    if (rejectedRow.reasons !== EXPECTED_SUPERVISOR_REJECTION) {
      problems.push(`监督者驳回理由未逐字保留：期望「${EXPECTED_SUPERVISOR_REJECTION}」，实际「${rejectedRow.reasons}」`)
    }
  }
  if (approvedRow) {
    if (approvedRow.approved !== 'true') problems.push(`证据与置信度达标时监督者必须通过，实际 approved=${approvedRow.approved}`)
    if (approvedRow.reasons !== 'none') problems.push(`通过时不应有拒绝理由，实际「${approvedRow.reasons}」`)
  }
  const order = approvalOrder(root)
  if (!order.approvalBeforeOutbox) problems.push('审批门必须在 appendApprovedEvent 之前，否则未获批候选可能落 outbox')

  const evidenceRows = [
    ...EVIDENCE_ROWS,
    ...EXPECTED_GATES.map((gate) => `逐字断言 gate=${gate.gate} detail=${gate.detail}`),
    ...Object.entries(EXPECTED_ADAPTER_ERRORS).map(([key, value]) => `逐字断言 adapter ${key}=${value}`),
    `合规候选 candidates=${filter.candidates} 被拒 rejected=${filter.rejected} candidateIds=${filter.candidateIds}`,
    `监督者驳回 reasons=${rejectedRow ? rejectedRow.reasons : '缺失'}；通过 reasons=${approvedRow ? approvedRow.reasons : '缺失'}`,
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
      ok: Object.entries(EXPECTED_HASH_ERRORS).every(([key, value]) => hashRows[key] === value),
      detail: `哈希闸文案 ${hashRows.empty ?? '缺失'} / ${hashRows.malformed ?? '缺失'}`
    },
    {
      id: 'supervisor-gate',
      ok: rejectedRow?.approved === 'false' && rejectedRow?.reasons === EXPECTED_SUPERVISOR_REJECTION && approvedRow?.approved === 'true' && approvedRow?.reasons === 'none',
      detail: `驳回 approved=${rejectedRow?.approved ?? '缺失'}，通过 approved=${approvedRow?.approved ?? '缺失'}`
    },
    { id: 'approval-before-outbox', ok: order.approvalBeforeOutbox, detail: `审批门位置 ${order.gate} 早于 outbox 追加位置 ${order.append}` },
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
      supervisorRejections: 1
    },
    sourceHash: sourceHash(root, [FILTER_FILE, REGISTRY_FILE, HASH_FILE, VALIDATE_FILE, BINDING_FILE, REFLECTION_FILE, SUPERVISOR_FILE]),
    command: `node scripts/rsi/b09-s03-candidate.mjs && cd backend && go test -tags ${PROBE_TAG} -run ${PROBE_RUN} ./${PROBE_PACKAGE}（候选对象在探针内存中构造，不安装插件）`,
    checks,
    rows: evidenceRows,
    problems,
    isolationProof: '候选绑定、Adapter 描述符与反思候选均为探针内存对象；未安装插件、未写 AmitiaData、未启动 Core、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
