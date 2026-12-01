import { spawnSync } from 'node:child_process'
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'

export const EXIT_CANDIDATE = EXIT_FACES.CANDIDATE

export const CARD_ID = 'B14-S03'

export const FILTER_FILE = 'backend/internal/extension/kernel/plugincontract/binding_filter.go'
export const REGISTRY_FILE = 'backend/internal/extension/kernel/plugincontract/adapter_registry.go'
export const BUILTIN_ADAPTER_FILE = 'backend/internal/extension/kernel/plugincontract/builtin_adapters.go'
export const BINDING_FILE = 'backend/internal/extension/kernel/plugincontract/provider_binding.go'
export const VALIDATE_FILE = 'backend/internal/extension/kernel/plugincontract/validate.go'
export const PROBE_PACKAGE = 'internal/extension/kernel/plugincontract'
export const PROBE_TAG = 'rsi_b14'
export const PROBE_RUN = 'TestB14CandidateProbe'
export const PROBE_FILE = 'zz_rsi_b14_candidate_probe_test.go'

export const EXPECTED_SERVICE_ID = 'agent.route'

export const EXPECTED_GATES = [
  { gate: 'placement', detail: 'placement device does not run on host core' },
  { gate: 'platform', detail: 'platform macos not in android,ios' },
  { gate: 'permission', detail: 'missing required permissions: agent.execute,agent.write' },
  { gate: 'contractVersion', detail: 'host contract version 1.0.0 is below required 1.4.0' }
]

export const EXPECTED_ADAPTER_ERRORS = {
  trust: 'plugincontract: adapter trust insufficient: got verified, need official',
  version: 'plugincontract: invalid adapter: contract version must be positive',
  external: 'plugincontract: external adapter registration disabled: com.example.dsh/agent-route/external'
}

export const EXPECTED_BUILTIN_POLICY_ERROR = 'plugincontract: adapter trust insufficient: got untrusted, need user_trusted'
export const EXPECTED_ADAPTER_COUNT = 14

export const SOURCE_GUARDS = [
  {
    file: FILTER_FILE,
    patterns: [
      'func FilterProviderBindings(bindings []ProviderBinding, profile TargetProfile) (BindingFilterResult, error)',
      'BindingGatePlacement  BindingGate = "placement"',
      'BindingGatePlatform   BindingGate = "platform"',
      'BindingGatePermission BindingGate = "permission"',
      'BindingGateContract   BindingGate = "contractVersion"',
      'return BindingGatePlacement, fmt.Sprintf("placement %s does not run on host %s", binding.Placement, host)',
      'return BindingGatePlatform, fmt.Sprintf("platform %s not in %s", wanted, strings.Join(binding.Platforms, ","))',
      'return BindingGatePermission, fmt.Sprintf("missing required permissions: %s", strings.Join(missing, ","))',
      'return BindingGateContract, fmt.Sprintf("host contract version %s is below required %s", provided, required)'
    ],
    why: '候选绑定的四道闸必须存在，且拒绝原因由闸函数原文生成，不得改写'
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
      'func DefaultAdapterRegistrationPolicy() AdapterRegistrationPolicy {',
      'if descriptor.Trust.Rank() < r.policy.MinTrust.Rank() {',
      'contract version must be positive'
    ],
    why: 'Agent 路由候选的 Adapter 注册面必须按信任等级、外部开关与契约版本拒绝'
  },
  {
    file: BUILTIN_ADAPTER_FILE,
    patterns: ['builtinAdapter("provider", []string{"provider"})', 'MinTrust:      TrustUserTrusted,'],
    why: 'Agent 路由候选走 provider 类适配器，内置注册表的信任下限必须登记可查'
  },
  {
    file: BINDING_FILE,
    patterns: ['RequiredPermissions []string         `json:"requiredPermissions"`', 'MinContractVersion  string           `json:"minContractVersion,omitempty"`'],
    why: '候选绑定的权限与最低契约版本是闸门输入，字段不得消失'
  },
  {
    file: VALIDATE_FILE,
    patterns: ['serviceIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._/-]*$`)'],
    why: '候选 serviceId 必须按固定模式校验，否则 Agent 路由可被任意命名劫持'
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
    file: BUILTIN_ADAPTER_FILE,
    patterns: ['AllowExternal:   true', 'AllowExternal:true'],
    why: '内置适配器注册不得默认放开外部适配器，外部注册须由显式策略决定'
  }
]

export const EVIDENCE_ROWS = [
  '落地位闸以 BindingGatePlacement 拒绝 device 候选跑在 core 宿主上',
  '平台闸以 BindingGatePlatform 拒绝只声明 android,ios 的候选',
  '权限闸以 BindingGatePermission 拒绝缺 agent.execute 与 agent.write 的候选',
  '版本闸以 BindingGateContract 拒绝宿主 1.0.0 低于 required 1.4.0',
  '四道闸的拒绝原因逐字保留，未包装、未截断、未改写成固定文案',
  '合规候选只有 1 条，其余 4 条按 providerId 稳定排序输出',
  'AdapterRegistry 默认信任下限为 official，verified 候选被逐字拒绝',
  'AdapterRegistry 版本闸拒绝契约版本 0，外部适配器在默认策略下被拒绝',
  '内置注册表信任下限为 user_trusted，untrusted 候选被逐字拒绝，provider 类适配器在册',
  '候选未安装：全部为探针内存对象，未写入生产注册表、未改默认路由'
]

const PROBE_SOURCE = `//go:build rsi_b14

package plugincontract_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
)

func b14Adapter(id string, version int, trust plugincontract.TrustLevel, external bool) plugincontract.AdapterDescriptor {
	return plugincontract.AdapterDescriptor{
		ID:                 id,
		ContractVersion:    version,
		SupportedKinds:     []string{"provider"},
		ContributionSchema: json.RawMessage("{\\"type\\":\\"object\\"}"),
		Trust:              trust,
		External:           external,
	}
}

func TestB14CandidateProbe(t *testing.T) {
	profile := plugincontract.TargetProfile{
		Platform:        "macos",
		Host:            plugincontract.HostKindCore,
		GrantedPerms:    []string{"agent.read"},
		ContractVersion: "1.0.0",
	}
	bindings := []plugincontract.ProviderBinding{
		{ProviderID: "candidate.placement/agent/route.provider", ServiceID: "agent.route", Placement: plugincontract.ServicePlacementDevice, Enabled: true},
		{ProviderID: "candidate.platform/agent/route.provider", ServiceID: "agent.route", Placement: plugincontract.ServicePlacementCore, Platforms: []string{"android", "ios"}, Enabled: true},
		{ProviderID: "candidate.permission/agent/route.provider", ServiceID: "agent.route", Placement: plugincontract.ServicePlacementCore, RequiredPermissions: []string{"agent.write", "agent.execute"}, Enabled: true},
		{ProviderID: "candidate.version/agent/route.provider", ServiceID: "agent.route", Placement: plugincontract.ServicePlacementCore, MinContractVersion: "1.4.0", Enabled: true},
		{ProviderID: "candidate.clean/agent/route.provider", ServiceID: "agent.route", Placement: plugincontract.ServicePlacementCore, Platforms: []string{"macos"}, RequiredPermissions: []string{"agent.read"}, MinContractVersion: "1.0.0", Enabled: true},
	}
	result, err := plugincontract.FilterProviderBindings(bindings, profile)
	if err != nil {
		t.Fatalf("b14-s03 error=filter 原因=%v", err)
	}
	for _, rejection := range result.Rejected {
		fmt.Printf("b14-s03 gate=%s provider=%s detail=%s\\n", rejection.Gate, rejection.ProviderID, rejection.Detail)
	}
	fmt.Printf("b14-s03 filter candidates=%d rejected=%d candidateIds=%v\\n", len(result.Candidates), len(result.Rejected), result.CandidateIDs())

	registry := plugincontract.NewAdapterRegistry(plugincontract.DefaultAdapterRegistrationPolicy())
	trustErr := registry.Register(b14Adapter("com.example.dsh/agent-route/adapter", 1, plugincontract.TrustVerified, false))
	versionErr := registry.Register(b14Adapter("com.example.dsh/agent-route/adapter", 0, plugincontract.TrustOfficial, false))
	externalErr := registry.Register(b14Adapter("com.example.dsh/agent-route/external", 1, plugincontract.TrustOfficial, true))
	if trustErr == nil || versionErr == nil || externalErr == nil {
		t.Fatalf("b14-s03 error=registry-guard 原因为空")
	}
	fmt.Printf("b14-s03 adapter trust=%s\\n", trustErr.Error())
	fmt.Printf("b14-s03 adapter version=%s\\n", versionErr.Error())
	fmt.Printf("b14-s03 adapter external=%s\\n", externalErr.Error())
	if accepted := registry.Register(b14Adapter("com.example.dsh/agent-route/adapter", 1, plugincontract.TrustOfficial, false)); accepted != nil {
		t.Fatalf("b14-s03 error=accept 原因=%v", accepted)
	}

	builtin := plugincontract.NewAdapterRegistry(plugincontract.AdapterRegistrationPolicy{MinTrust: plugincontract.TrustUserTrusted, AllowExternal: false})
	userTrustErr := builtin.Register(b14Adapter("com.example.dsh/agent-route/adapter", 1, plugincontract.TrustUntrusted, false))
	if userTrustErr == nil {
		t.Fatalf("b14-s03 error=builtin-trust-guard 原因为空")
	}
	fmt.Printf("b14-s03 adapter builtinTrust=%s\\n", userTrustErr.Error())
	if accepted := builtin.Register(b14Adapter("com.example.dsh/agent-route/adapter", 1, plugincontract.TrustUserTrusted, false)); accepted != nil {
		t.Fatalf("b14-s03 error=builtin-accept 原因=%v", accepted)
	}

	defaults, err := plugincontract.NewBuiltinAdapterRegistry()
	if err != nil {
		t.Fatalf("b14-s03 error=builtin-registry 原因=%v", err)
	}
	snapshot := defaults.Snapshot()
	providerKinds := 0
	for _, adapter := range snapshot.Adapters {
		for _, kind := range adapter.SupportedKinds {
			if kind == "provider" {
				providerKinds++
			}
		}
	}
	fmt.Printf("b14-s03 builtin adapters=%d providerKind=%d generation=%d installedIntoProduction=false\\n",
		len(snapshot.Adapters), providerKinds, snapshot.Generation)
}
`

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function parseRows(log, prefix = 'b14-s03 ') {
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

export function runGoProbe(root) {
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b14-s03-'))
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
    if (!actual.provider.includes(EXPECTED_SERVICE_ID) && !actual.provider.startsWith('candidate.')) {
      problems.push(`${expected.gate} 闸拒绝记录的候选不属于 Agent 路由域：${actual.provider}`)
    }
  }
  const adapterRows = parsePrefixedRows(probe.rows, 'adapter')
  for (const [key, expected] of Object.entries(EXPECTED_ADAPTER_ERRORS)) {
    if (adapterRows[key] !== expected) problems.push(`Adapter 注册面 ${key} 文案不符：期望「${expected}」，实际「${adapterRows[key] ?? ''}」`)
  }
  if (adapterRows.builtinTrust !== EXPECTED_BUILTIN_POLICY_ERROR) {
    problems.push(`内置信任下限文案不符：期望「${EXPECTED_BUILTIN_POLICY_ERROR}」，实际「${adapterRows.builtinTrust ?? ''}」`)
  }
  const filter = parseFlatRow(probe.rows.find((row) => row.startsWith('filter ')))
  if (filter.candidates !== '1') problems.push(`合规候选应只有 1 条，实际 ${filter.candidates ?? '缺失'}`)
  if (filter.rejected !== String(EXPECTED_GATES.length)) problems.push(`被拒候选应为 ${EXPECTED_GATES.length} 条，实际 ${filter.rejected ?? '缺失'}`)
  const builtin = parseFlatRow(probe.rows.find((row) => row.startsWith('builtin ')))
  if (builtin.installedIntoProduction !== 'false') problems.push('候选探针必须声明未安装到生产注册表')
  if (builtin.adapters !== String(EXPECTED_ADAPTER_COUNT)) problems.push(`内置适配器数量期望 ${EXPECTED_ADAPTER_COUNT}，实际 ${builtin.adapters ?? '缺失'}`)
  if (builtin.providerKind !== '1') problems.push(`内置适配器必须恰有 1 个支持 provider 类，实际 ${builtin.providerKind ?? '缺失'}`)

  const evidenceRows = [
    ...EVIDENCE_ROWS,
    ...EXPECTED_GATES.map((gate) => `逐字断言 gate=${gate.gate} detail=${gate.detail}`),
    `合规候选 candidates=${filter.candidates} 被拒 rejected=${filter.rejected}`,
    `Adapter 注册面 trust=${adapterRows.trust ?? '缺失'}；builtinTrust=${adapterRows.builtinTrust ?? '缺失'}`,
    `内置适配器 adapters=${builtin.adapters} providerKind=${builtin.providerKind} generation=${builtin.generation} installedIntoProduction=${builtin.installedIntoProduction}`
  ]
  const checks = [
    { id: 'placement-gate', ok: gates.placement?.detail === EXPECTED_GATES[0].detail, detail: `placement 闸：${gates.placement?.detail ?? '缺失'}` },
    { id: 'platform-gate', ok: gates.platform?.detail === EXPECTED_GATES[1].detail, detail: `platform 闸：${gates.platform?.detail ?? '缺失'}` },
    { id: 'permission-gate', ok: gates.permission?.detail === EXPECTED_GATES[2].detail, detail: `permission 闸：${gates.permission?.detail ?? '缺失'}` },
    { id: 'version-gate', ok: gates.contractVersion?.detail === EXPECTED_GATES[3].detail, detail: `contractVersion 闸：${gates.contractVersion?.detail ?? '缺失'}` },
    {
      id: 'adapter-registry',
      ok: Object.entries(EXPECTED_ADAPTER_ERRORS).every(([key, value]) => adapterRows[key] === value),
      detail: `信任/版本/外部三闸文案逐字命中`
    },
    { id: 'builtin-trust-policy', ok: adapterRows.builtinTrust === EXPECTED_BUILTIN_POLICY_ERROR, detail: `内置 MinTrust=user_trusted 拒绝 untrusted` },
    {
      id: 'no-install',
      ok: builtin.installedIntoProduction === 'false' && filter.candidates === '1' && filter.rejected === String(EXPECTED_GATES.length),
      detail: `合规候选 ${filter.candidates} 条、被拒 ${filter.rejected} 条、未安装插件`
    },
    {
      id: 'builtin-provider-kind',
      ok: builtin.adapters === String(EXPECTED_ADAPTER_COUNT) && builtin.providerKind === '1',
      detail: `内置适配器 ${builtin.adapters} 个，其中 provider 类 1 个`
    },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: {
      candidates: Number(filter.candidates ?? 0),
      rejected: Number(filter.rejected ?? 0),
      gates: EXPECTED_GATES.length,
      installed: 0,
      builtinAdapters: Number(builtin.adapters ?? 0),
      builtinDeclaration: 'NoBuiltin'
    },
    sourceHash: sourceHash(root, [FILTER_FILE, REGISTRY_FILE, BUILTIN_ADAPTER_FILE, BINDING_FILE, VALIDATE_FILE]),
    command: `node scripts/rsi/b14-s03-candidate.mjs && cd backend && go test -tags ${PROBE_TAG} -run ${PROBE_RUN} ./${PROBE_PACKAGE}（候选对象在探针内存中构造，不安装插件）`,
    checks,
    rows: evidenceRows,
    problems,
    isolationProof: '候选绑定与 Adapter 描述符均为探针内存对象；未安装插件、未改默认路由、未写 AmitiaData、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
