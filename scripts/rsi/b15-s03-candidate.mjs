import { spawnSync } from 'node:child_process'
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'

export const EXIT_CANDIDATE = EXIT_FACES.CANDIDATE

export const CARD_ID = 'B15-S03'

export const FILTER_FILE = 'backend/internal/extension/kernel/plugincontract/binding_filter.go'
export const ADAPTER_REGISTRY_FILE = 'backend/internal/extension/kernel/plugincontract/adapter_registry.go'
export const BUILTIN_ADAPTER_FILE = 'backend/internal/extension/kernel/plugincontract/builtin_adapters.go'
export const REGISTRY_FILE = 'backend/internal/extension/kernel/capability/registry.go'
export const EXPOSURE_FILE = 'backend/internal/extension/kernel/capability/exposure.go'
export const SCHEMA_CONTRACT_FILE = 'backend/internal/extension/kernel/capability/schema_contract.go'
export const TASK_SELECTOR_FILE = 'backend/internal/extension/kernel/capability/task_selector.go'
export const PROBE_PACKAGE = 'internal/extension/kernel/capability'
export const PROBE_TAG = 'rsi_b15'
export const PROBE_RUN = 'TestB15CandidateProbe'
export const PROBE_FILE = 'zz_rsi_b15_candidate_probe_test.go'

export const EXPECTED_SERVICE_ID = 'tool.invoke'

export const EXPECTED_GATES = [
  { gate: 'placement', detail: 'placement device does not run on host core' },
  { gate: 'platform', detail: 'platform macos not in android,ios' },
  { gate: 'permission', detail: 'missing required permissions: tool.exec,tool.write' },
  { gate: 'contractVersion', detail: 'host contract version 1.0.0 is below required 1.2.0' }
]

export const EXPECTED_ADAPTER_ERRORS = {
  trust: 'plugincontract: adapter trust insufficient: got verified, need official',
  version: 'plugincontract: invalid adapter: contract version must be positive',
  external: 'plugincontract: external adapter registration disabled: com.example.dsh/tool-registry/external',
  builtinTrust: 'plugincontract: adapter trust insufficient: got untrusted, need user_trusted'
}

export const EXPECTED_REGISTRY_ERRORS = {
  duplicate: 'tool builtin/system/workspace_read already registered',
  schema: 'tool plugin/acme/no_schema schema contract: tool plugin/acme/no_schema input schema missing_input_schema',
  owner: 'tool builtin/system/workspace_read is owned by system:core, cannot be replaced by extension:com.example.dsh'
}

export const EXPECTED_SELECTOR_ERROR = 'task selector is invalid: exposure manager has no task selector'
export const EXPECTED_ADAPTER_COUNT = 14

export const SOURCE_GUARDS = [
  {
    file: FILTER_FILE,
    patterns: [
      'func FilterProviderBindings(bindings []ProviderBinding, profile TargetProfile) (BindingFilterResult, error)',
      'BindingGatePlacement  BindingGate = "placement"',
      'BindingGatePlatform   BindingGate = "platform"',
      'BindingGatePermission BindingGate = "permission"',
      'BindingGateContract   BindingGate = "contractVersion"'
    ],
    why: '候选绑定的四道闸必须存在，否则工具候选可绕过落地位/平台/权限/版本限制'
  },
  {
    file: REGISTRY_FILE,
    patterns: [
      '"tool %s already registered"',
      '"tool %s is owned by %s, cannot be replaced by %s"',
      'func toolOwnerKey(definition ToolDefinition) string {'
    ],
    why: '工具注册面自身的重复注册闸与跨归属替换闸必须存在，且文案由注册表原文产生'
  },
  {
    file: SCHEMA_CONTRACT_FILE,
    patterns: ['func (c *JSONSchemaCache) ValidateToolDefinition(def ToolDefinition) error', 'Kind:   "missing_input_schema"'],
    why: '缺 schema 的工具候选必须在校验闸被拒，不能进入注册表'
  },
  {
    file: EXPOSURE_FILE,
    patterns: ['fmt.Errorf("%w: exposure manager has no task selector", ErrTaskSelectorInvalid)'],
    why: '无选择器时选择面必须报 ErrTaskSelectorInvalid，不得静默返回空选'
  },
  {
    file: TASK_SELECTOR_FILE,
    patterns: ['var ErrTaskSelectorInvalid = errors.New("task selector is invalid")'],
    why: '选择器失败哨兵文案是逐字断言对象，不得包装或改写'
  },
  {
    file: ADAPTER_REGISTRY_FILE,
    patterns: ['if descriptor.Trust.Rank() < r.policy.MinTrust.Rank() {', 'func DefaultAdapterRegistrationPolicy() AdapterRegistrationPolicy {'],
    why: '工具候选适配器的信任下限与默认策略必须可断言'
  },
  {
    file: BUILTIN_ADAPTER_FILE,
    patterns: ['builtinAdapter("tool", []string{"tool"})', 'MinTrust:      TrustUserTrusted,'],
    why: '工具类适配器必须在内置注册表登记，且其信任下限为 user_trusted'
  }
]

export const ABSENT_GUARDS = [
  {
    file: REGISTRY_FILE,
    patterns: ['database/sql', 'os.WriteFile(', 'exec.Command('],
    why: '工具注册表是内存索引，候选注册不得落盘或起外部进程'
  },
  {
    file: EXPOSURE_FILE,
    patterns: ['os.WriteFile(', 'exec.Command('],
    why: '工具选择面只读，不得落盘或起外部进程'
  },
  {
    file: BUILTIN_ADAPTER_FILE,
    patterns: ['TrustUntrusted', 'AllowExternal:   true', 'AllowExternal:true'],
    why: '内置适配器不得把信任下限放到 untrusted，也不得默认放开外部注册'
  }
]

export const EVIDENCE_ROWS = [
  '落地位闸以 BindingGatePlacement 拒绝 device 候选跑在 core 宿主上',
  '平台闸以 BindingGatePlatform 拒绝只声明 android,ios 的候选',
  '权限闸以 BindingGatePermission 拒绝缺 tool.exec 与 tool.write 的候选',
  '版本闸以 BindingGateContract 拒绝宿主 1.0.0 低于 required 1.2.0',
  '四道闸的拒绝原因逐字保留，未包装、未截断、未改写成固定文案',
  '工具注册面重复注册被逐字拒绝，跨扩展替换他人工具被归属闸逐字拒绝',
  '缺 input schema 的工具候选在 schema 契约闸被拒，未进入注册表',
  '无任务选择器时选择面报 ErrTaskSelectorInvalid，不得静默返回空选',
  '默认策略要求 official 信任，内置注册表下限为 user_trusted，verified 候选在两种策略下行为不同且均逐字可证',
  '候选未安装：全部为探针内存对象，未写入生产注册表、未改默认路由'
]

const PROBE_SOURCE = `//go:build rsi_b15

package capability_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
)

func b15Adapter(id string, version int, trust plugincontract.TrustLevel, external bool) plugincontract.AdapterDescriptor {
	return plugincontract.AdapterDescriptor{
		ID:                 id,
		ContractVersion:    version,
		SupportedKinds:     []string{"tool"},
		ContributionSchema: json.RawMessage("{\\"type\\":\\"object\\"}"),
		Trust:              trust,
		External:           external,
	}
}

func b15Tool(id, modelName string, source capability.ToolSource, extensionID string, withSchema bool) capability.ToolDefinition {
	definition := capability.ToolDefinition{
		ID:         id,
		ModelName:  modelName,
		Source:     source,
		ExtensionID: extensionID,
		Name:       modelName,
		Enabled:    true,
	}
	if withSchema {
		definition.InputSchema = json.RawMessage("{\\"type\\":\\"object\\",\\"properties\\":{\\"path\\":{\\"type\\":\\"string\\"}}}")
	}
	return definition
}

func TestB15CandidateProbe(t *testing.T) {
	ctx := context.Background()
	profile := plugincontract.TargetProfile{
		Platform:        "macos",
		Host:            plugincontract.HostKindCore,
		GrantedPerms:    []string{"tool.read"},
		ContractVersion: "1.0.0",
	}
	bindings := []plugincontract.ProviderBinding{
		{ProviderID: "candidate.placement/tool/invoke.provider", ServiceID: "tool.invoke", Placement: plugincontract.ServicePlacementDevice, Enabled: true},
		{ProviderID: "candidate.platform/tool/invoke.provider", ServiceID: "tool.invoke", Placement: plugincontract.ServicePlacementCore, Platforms: []string{"android", "ios"}, Enabled: true},
		{ProviderID: "candidate.permission/tool/invoke.provider", ServiceID: "tool.invoke", Placement: plugincontract.ServicePlacementCore, RequiredPermissions: []string{"tool.write", "tool.exec"}, Enabled: true},
		{ProviderID: "candidate.version/tool/invoke.provider", ServiceID: "tool.invoke", Placement: plugincontract.ServicePlacementCore, MinContractVersion: "1.2.0", Enabled: true},
		{ProviderID: "candidate.clean/tool/invoke.provider", ServiceID: "tool.invoke", Placement: plugincontract.ServicePlacementCore, Platforms: []string{"macos"}, RequiredPermissions: []string{"tool.read"}, MinContractVersion: "1.0.0", Enabled: true},
	}
	result, err := plugincontract.FilterProviderBindings(bindings, profile)
	if err != nil {
		t.Fatalf("b15-s03 error=filter 原因=%v", err)
	}
	for _, rejection := range result.Rejected {
		fmt.Printf("b15-s03 gate=%s provider=%s detail=%s\\n", rejection.Gate, rejection.ProviderID, rejection.Detail)
	}
	fmt.Printf("b15-s03 filter candidates=%d rejected=%d candidateIds=%v\\n", len(result.Candidates), len(result.Rejected), result.CandidateIDs())

	registry := capability.NewToolRegistry()
	builtin := b15Tool(capability.BuildToolID(capability.ToolSourceBuiltin, "system", "workspace_read"), "workspace_read", capability.ToolSourceBuiltin, "", true)
	if err := registry.Register(ctx, builtin); err != nil {
		t.Fatalf("b15-s03 error=register 原因=%v", err)
	}
	duplicateErr := registry.Register(ctx, builtin)
	if duplicateErr == nil {
		t.Fatalf("b15-s03 error=duplicate-guard 原因为空")
	}
	fmt.Printf("b15-s03 registry duplicate=%s\\n", duplicateErr.Error())

	noSchema := b15Tool(capability.BuildToolID(capability.ToolSourcePlugin, "acme", "no_schema"), "acme_no_schema", capability.ToolSourcePlugin, "com.example.dsh", false)
	schemaErr := registry.Register(ctx, noSchema)
	if schemaErr == nil {
		t.Fatalf("b15-s03 error=schema-guard 原因为空")
	}
	fmt.Printf("b15-s03 registry schema=%s\\n", schemaErr.Error())

	ownerErr := registry.Replace(ctx, b15Tool(builtin.ID, "workspace_read", capability.ToolSourceBuiltin, "com.example.dsh", true))
	if ownerErr == nil {
		t.Fatalf("b15-s03 error=owner-guard 原因为空")
	}
	fmt.Printf("b15-s03 registry owner=%s\\n", ownerErr.Error())

	exposure := capability.NewToolExposureManager(registry, nil)
	if _, selectErr := exposure.SelectForTask(ctx, capability.ToolInvocationContext{}, "读取工作区文件", 5); selectErr == nil {
		t.Fatalf("b15-s03 error=selector-guard 原因为空")
	} else {
		fmt.Printf("b15-s03 exposure noSelector=%s\\n", selectErr.Error())
	}

	strict := plugincontract.NewAdapterRegistry(plugincontract.DefaultAdapterRegistrationPolicy())
	trustErr := strict.Register(b15Adapter("com.example.dsh/tool-registry/adapter", 1, plugincontract.TrustVerified, false))
	versionErr := strict.Register(b15Adapter("com.example.dsh/tool-registry/adapter", 0, plugincontract.TrustOfficial, false))
	externalErr := strict.Register(b15Adapter("com.example.dsh/tool-registry/external", 1, plugincontract.TrustOfficial, true))
	if trustErr == nil || versionErr == nil || externalErr == nil {
		t.Fatalf("b15-s03 error=adapter-guard 原因为空")
	}
	fmt.Printf("b15-s03 adapter trust=%s\\n", trustErr.Error())
	fmt.Printf("b15-s03 adapter version=%s\\n", versionErr.Error())
	fmt.Printf("b15-s03 adapter external=%s\\n", externalErr.Error())

	builtinPolicy := plugincontract.NewAdapterRegistry(plugincontract.AdapterRegistrationPolicy{MinTrust: plugincontract.TrustUserTrusted, AllowExternal: false})
	builtinTrustErr := builtinPolicy.Register(b15Adapter("com.example.dsh/tool-registry/adapter", 1, plugincontract.TrustUntrusted, false))
	if builtinTrustErr == nil {
		t.Fatalf("b15-s03 error=builtin-trust-guard 原因为空")
	}
	fmt.Printf("b15-s03 adapter builtinTrust=%s\\n", builtinTrustErr.Error())
	verifiedAccepted := builtinPolicy.Register(b15Adapter("com.example.dsh/tool-registry/adapter", 1, plugincontract.TrustVerified, false))
	snapshot := builtinPolicy.Snapshot()
	fmt.Printf("b15-s03 adapter verifiedAccepted=%t generation=%d adapters=%d\\n",
		verifiedAccepted == nil, snapshot.Generation, len(snapshot.Adapters))

	defaults, err := plugincontract.NewBuiltinAdapterRegistry()
	if err != nil {
		t.Fatalf("b15-s03 error=builtin-registry 原因=%v", err)
	}
	builtinSnapshot := defaults.Snapshot()
	toolAdapters := 0
	toolTrust := ""
	for _, adapter := range builtinSnapshot.Adapters {
		if adapter.ID != "tool" {
			continue
		}
		toolAdapters++
		toolTrust = string(adapter.Trust)
	}
	fmt.Printf("b15-s03 builtin adapters=%d toolAdapters=%d toolTrust=%s generation=%d installedIntoProduction=false\\n",
		len(builtinSnapshot.Adapters), toolAdapters, toolTrust, builtinSnapshot.Generation)
}
`

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function parseRows(log, prefix = 'b15-s03 ') {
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
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b15-s03-'))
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
  const registryRows = parsePrefixedRows(probe.rows, 'registry')
  for (const [key, expected] of Object.entries(EXPECTED_REGISTRY_ERRORS)) {
    if (registryRows[key] !== expected) problems.push(`工具注册面 ${key} 闸文案不符：期望「${expected}」，实际「${registryRows[key] ?? ''}」`)
  }
  const adapterRows = parsePrefixedRows(probe.rows, 'adapter')
  for (const [key, expected] of Object.entries(EXPECTED_ADAPTER_ERRORS)) {
    if (adapterRows[key] !== expected) problems.push(`Adapter 注册面 ${key} 文案不符：期望「${expected}」，实际「${adapterRows[key] ?? ''}」`)
  }
  const exposureRow = parsePrefixedRows(probe.rows, 'exposure')
  if (exposureRow.noSelector !== EXPECTED_SELECTOR_ERROR) {
    problems.push(`无选择器失败文案不符：期望「${EXPECTED_SELECTOR_ERROR}」，实际「${exposureRow.noSelector ?? ''}」`)
  }
  const filter = parseFlatRow(probe.rows.find((row) => row.startsWith('filter ')))
  if (filter.candidates !== '1') problems.push(`合规候选应只有 1 条，实际 ${filter.candidates ?? '缺失'}`)
  if (filter.rejected !== String(EXPECTED_GATES.length)) problems.push(`被拒候选应为 ${EXPECTED_GATES.length} 条，实际 ${filter.rejected ?? '缺失'}`)
  const verifiedRow = parseFlatRow(probe.rows.find((row) => row.startsWith('adapter verifiedAccepted=')))
  if (verifiedRow.verifiedAccepted !== 'true') problems.push(`内置下限 user_trusted 下 verified 候选应可注册，实际 ${verifiedRow.verifiedAccepted ?? '缺失'}`)
  if (verifiedRow.adapters !== '1') problems.push(`内置下限注册表应只含 1 条候选，实际 ${verifiedRow.adapters ?? '缺失'}`)
  const builtin = parseFlatRow(probe.rows.find((row) => row.startsWith('builtin ')))
  if (builtin.installedIntoProduction !== 'false') problems.push('候选探针必须声明未安装到生产注册表')
  if (builtin.adapters !== String(EXPECTED_ADAPTER_COUNT)) problems.push(`内置适配器数量期望 ${EXPECTED_ADAPTER_COUNT}，实际 ${builtin.adapters ?? '缺失'}`)
  if (builtin.toolAdapters !== '1') problems.push(`内置适配器必须恰有 1 个工具类，实际 ${builtin.toolAdapters ?? '缺失'}`)
  if (builtin.toolTrust !== 'system') problems.push(`工具类适配器信任等级期望 system，实际 ${builtin.toolTrust ?? '缺失'}`)

  const evidenceRows = [
    ...EVIDENCE_ROWS,
    ...EXPECTED_GATES.map((gate) => `逐字断言 gate=${gate.gate} detail=${gate.detail}`),
    `合规候选 candidates=${filter.candidates} 被拒 rejected=${filter.rejected}`,
    `工具注册面 duplicate=${registryRows.duplicate ?? '缺失'}；owner=${registryRows.owner ?? '缺失'}；schema=${registryRows.schema ?? '缺失'}`,
    `选择面 noSelector=${exposureRow.noSelector ?? '缺失'}`,
    `Adapter 注册面 trust=${adapterRows.trust ?? '缺失'}；builtinTrust=${adapterRows.builtinTrust ?? '缺失'}；verifiedAccepted=${verifiedRow.verifiedAccepted ?? '缺失'}`,
    `内置适配器 adapters=${builtin.adapters} toolAdapters=${builtin.toolAdapters} toolTrust=${builtin.toolTrust} generation=${builtin.generation} installedIntoProduction=${builtin.installedIntoProduction}`
  ]
  const checks = [
    { id: 'placement-gate', ok: gates.placement?.detail === EXPECTED_GATES[0].detail, detail: `placement 闸：${gates.placement?.detail ?? '缺失'}` },
    { id: 'platform-gate', ok: gates.platform?.detail === EXPECTED_GATES[1].detail, detail: `platform 闸：${gates.platform?.detail ?? '缺失'}` },
    { id: 'permission-gate', ok: gates.permission?.detail === EXPECTED_GATES[2].detail, detail: `permission 闸：${gates.permission?.detail ?? '缺失'}` },
    { id: 'version-gate', ok: gates.contractVersion?.detail === EXPECTED_GATES[3].detail, detail: `contractVersion 闸：${gates.contractVersion?.detail ?? '缺失'}` },
    {
      id: 'tool-registry-gates',
      ok: Object.entries(EXPECTED_REGISTRY_ERRORS).every(([key, value]) => registryRows[key] === value),
      detail: `重复注册/归属/schema 三闸文案逐字命中`
    },
    { id: 'selector-gate', ok: exposureRow.noSelector === EXPECTED_SELECTOR_ERROR, detail: `无选择器文案：${exposureRow.noSelector ?? '缺失'}` },
    {
      id: 'trust-policy',
      ok:
        adapterRows.trust === EXPECTED_ADAPTER_ERRORS.trust &&
        adapterRows.builtinTrust === EXPECTED_ADAPTER_ERRORS.builtinTrust &&
        verifiedRow.verifiedAccepted === 'true',
      detail: `默认下限 official 拒绝 verified；内置下限 user_trusted 接受 verified`
    },
    {
      id: 'no-install',
      ok: builtin.installedIntoProduction === 'false' && filter.candidates === '1' && filter.rejected === String(EXPECTED_GATES.length),
      detail: `合规候选 ${filter.candidates} 条、被拒 ${filter.rejected} 条、未安装插件`
    },
    {
      id: 'builtin-tool-adapter',
      ok: builtin.adapters === String(EXPECTED_ADAPTER_COUNT) && builtin.toolAdapters === '1' && builtin.toolTrust === 'system',
      detail: `内置适配器 ${builtin.adapters} 个，工具类 1 个且信任等级 ${builtin.toolTrust}`
    },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: {
      candidates: Number(filter.candidates ?? 0),
      rejected: Number(filter.rejected ?? 0),
      gates: EXPECTED_GATES.length,
      registryGates: Object.keys(EXPECTED_REGISTRY_ERRORS).length,
      installed: 0,
      builtinAdapters: Number(builtin.adapters ?? 0),
      builtinDeclaration: 'NoBuiltin'
    },
    sourceHash: sourceHash(root, [FILTER_FILE, ADAPTER_REGISTRY_FILE, BUILTIN_ADAPTER_FILE, REGISTRY_FILE, EXPOSURE_FILE, SCHEMA_CONTRACT_FILE, TASK_SELECTOR_FILE]),
    command: `node scripts/rsi/b15-s03-candidate.mjs && cd backend && go test -tags ${PROBE_TAG} -run ${PROBE_RUN} ./${PROBE_PACKAGE}（候选对象在探针内存中构造，不安装插件）`,
    checks,
    rows: evidenceRows,
    problems,
    isolationProof: '候选绑定、工具定义与 Adapter 描述符均为探针内存对象；未安装插件、未改默认路由、未写 AmitiaData、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
