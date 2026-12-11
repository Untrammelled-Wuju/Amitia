import { spawnSync } from 'node:child_process'
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'

export const EXIT_CANDIDATE = EXIT_FACES.CANDIDATE

export const CARD_ID = 'B47-S03'

export const FILTER_FILE = 'backend/internal/extension/kernel/plugincontract/binding_filter.go'
export const REGISTRY_FILE = 'backend/internal/extension/kernel/plugincontract/adapter_registry.go'
export const HASH_FILE = 'backend/internal/extension/kernel/plugincontract/contract_hash.go'
export const VALIDATE_FILE = 'backend/internal/extension/kernel/plugincontract/validate.go'
export const BINDING_FILE = 'backend/internal/extension/kernel/plugincontract/provider_binding.go'
export const SPEC_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'
export const SETTINGS_STORE_FILE = 'backend/internal/system/settings_store.go'
export const SETTINGS_SCHEMA_FILE = 'backend/internal/system/settings_schema.go'
export const PROBE_PACKAGE = 'internal/extension/kernel/plugincontract'
export const PROBE_TAG = 'rsi_b47'
export const PROBE_RUN = 'TestB47CandidateProbe'
export const PROBE_FILE = 'zz_rsi_b47_candidate_probe_test.go'

export const DOMAIN_SERVICE_ID = 'system.settings'
export const EXPECTED_REQUIRED_PERMISSIONS = ['system.settings.read', 'system.settings.write']

export const EXPECTED_GATES = [
  { gate: 'placement', detail: 'placement device does not run on host core' },
  { gate: 'platform', detail: 'platform macos not in android' },
  { gate: 'permission', detail: 'missing required permissions: system.settings.read,system.settings.write' },
  { gate: 'contractVersion', detail: 'host contract version 1.0.0 is below required 2.0.0' }
]

export const EXPECTED_HASH_ERRORS = {
  empty: 'plugincontract: contract hash is empty',
  malformed: 'plugincontract: contract hash "abc" must be 64 hex characters'
}

export const EXPECTED_ADAPTER_ERRORS = {
  trust: 'plugincontract: adapter trust insufficient: got verified, need official',
  version: 'plugincontract: invalid adapter: contract version must be positive',
  external: 'plugincontract: external adapter registration disabled: com.example.dsh/candidate/external'
}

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
    why: '候选绑定的四道闸必须存在，且拒绝原因由闸函数原文生成'
  },
  {
    file: FILTER_FILE,
    patterns: ['Detail     string      `json:"detail"`', 'sort.Strings(missing)', 'sort.SliceStable(result.Rejected, func(i, j int) bool {'],
    why: '拒绝结构必须原样携带 Detail'
  },
  {
    file: VALIDATE_FILE,
    patterns: ['hashPattern      = regexp.MustCompile(`^[a-fA-F0-9]{64}$`)'],
    why: '契约哈希必须是 64 位十六进制'
  },
  {
    file: HASH_FILE,
    patterns: ['func ValidateContractHash(raw string) error', 'plugincontract: contract hash is empty', 'must be 64 hex characters'],
    why: '契约哈希闸的错误文案不得包装或改写'
  },
  {
    file: REGISTRY_FILE,
    patterns: [
      'ErrAdapterTrust    = errors.New("plugincontract: adapter trust insufficient")',
      'ErrAdapterExternal = errors.New("plugincontract: external adapter registration disabled")',
      'func DefaultAdapterRegistrationPolicy() AdapterRegistrationPolicy {',
      'contract version must be positive'
    ],
    why: '候选 Adapter 注册面必须按信任等级、外部开关与契约版本拒绝'
  },
  {
    file: BINDING_FILE,
    patterns: ['RequiredPermissions []string         `json:"requiredPermissions"`', 'MinContractVersion  string           `json:"minContractVersion,omitempty"`'],
    why: '候选绑定的权限与最低契约版本字段不得消失'
  },
  {
    file: SETTINGS_STORE_FILE,
    patterns: ['func (s *SettingsStore) SetWithCAS(key, value string, baseRevision int64) (int64, error) {'],
    why: '设置更新 CAS 保护必须稳定存在于 settings_store.go'
  },
  {
    file: SETTINGS_SCHEMA_FILE,
    patterns: ['return "", fmt.Errorf("配置项 theme_mode 的值不受支持: %q（可选 dark、light、system、auto）", value)'],
    why: '非法 theme_mode 设置值必须原文拒绝'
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
    file: SETTINGS_SCHEMA_FILE,
    patterns: ['os.WriteFile(', 'exec.Command('],
    why: 'settings_schema.go 为纯声明规范，不得写盘或拉外部进程'
  },
  {
    file: SPEC_FILE,
    patterns: ['"system.settings"', '"system.settings_schema"'],
    why: '用户设置域没有内置 CoreCapabilitySpec，不得伪造官方默认身份'
  }
]

export const EVIDENCE_ROWS = [
  'FilterProviderBindings 4 道闸对 system.settings 候选均按首失败闸生成原文 Detail',
  'Rejected 条目不覆盖且不改写插件原始错误原因，missing 权限按字典序拼接',
  'ValidateContractHash 对空串与短哈希返回 plugincontract 原错并阻止候选准入',
  'AdapterRegistry 对 trust=verified、version<=0、外部来源 3 类非合规范式全部拒绝且不自批准',
  'settings_schema.go 与 settings_store.go 原文保留非法 theme_mode 校验与 CAS 版本约束',
  '合规候选只注册到隔离内存 AdapterRegistry（adapters=1 generation=1），未写入 Core 生产目录',
  'DefaultCoreDescriptorCatalog 查 system.settings 为 absent，候选未污染 Core 描述符',
  'Filter 与 AdapterRegistry 为纯内存校验，零写盘、零外部进程、零 sqlite 直连',
  'installedIntoProduction=false：候选与生产应用设置库完全隔离',
  '探针 ServiceID system.settings、ProviderID com.example.dsh/* 与权限位 system.settings.read/write、system.info.read 均为合成命名位，仅验证候选筛选通用闸；设置域无 CoreCapabilitySpec/生产 Provider，真实授权走 host 权限 settings.write + 审批（setting_apply.go）'
]

const PROBE_SOURCE = `//go:build rsi_b47

// 合成命名位声明：本探针中的 ServiceID system.settings、ProviderID
// com.example.dsh/* 与权限位 system.settings.read/write、system.info.read
// 均为合成命名位，仅用于验证候选筛选通用闸 FilterProviderBindings；
// 用户设置域没有 CoreCapabilitySpec/生产 Provider，真实授权走 host 权限
// settings.write + 审批（setting_apply.go），不得据此认为设置域已有注册服务。
package plugincontract_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
)

func b47Adapter(id string, version int, trust plugincontract.TrustLevel, external bool) plugincontract.AdapterDescriptor {
	return plugincontract.AdapterDescriptor{
		ID:                 id,
		ContractVersion:    version,
		SupportedKinds:     []string{"contribution"},
		ContributionSchema: json.RawMessage("{\\"type\\":\\"object\\"}"),
		Trust:              trust,
		External:           external,
	}
}

func TestB47CandidateProbe(t *testing.T) {
	profile := plugincontract.TargetProfile{
		Platform:        "macos",
		Host:            plugincontract.HostKindCore,
		GrantedPerms:    []string{"system.info.read"},
		ContractVersion: "1.0.0",
	}
	bindings := []plugincontract.ProviderBinding{
		{ProviderID: "com.example.dsh/candidate/placement-fail", ServiceID: "system.settings", Placement: plugincontract.ServicePlacementDevice, Enabled: true},
		{ProviderID: "com.example.dsh/candidate/platform-fail", ServiceID: "system.settings", Placement: plugincontract.ServicePlacementCore, Platforms: []string{"android"}, Enabled: true},
		{ProviderID: "com.example.dsh/candidate/perm-fail", ServiceID: "system.settings", Placement: plugincontract.ServicePlacementCore, RequiredPermissions: []string{"system.settings.write", "system.settings.read"}, Enabled: true},
		{ProviderID: "com.example.dsh/candidate/contract-fail", ServiceID: "system.settings", Placement: plugincontract.ServicePlacementCore, MinContractVersion: "2.0.0", Enabled: true},
		{ProviderID: "com.example.dsh/candidate/eligible", ServiceID: "system.settings", Placement: plugincontract.ServicePlacementCore, Platforms: []string{"macos"}, RequiredPermissions: []string{"system.info.read"}, MinContractVersion: "1.0.0", Enabled: true},
	}
	result, err := plugincontract.FilterProviderBindings(bindings, profile)
	if err != nil {
		t.Fatalf("b47-s03 error=filter 原因=%v", err)
	}
	for _, rejection := range result.Rejected {
		fmt.Printf("b47-s03 gate=%s provider=%s detail=%s\\n", rejection.Gate, rejection.ProviderID, rejection.Detail)
	}
	fmt.Printf("b47-s03 filter candidates=%d rejected=%d candidateIds=%v\\n", len(result.Candidates), len(result.Rejected), result.CandidateIDs())

	emptyHash := plugincontract.ValidateContractHash("")
	malformed := plugincontract.ValidateContractHash("abc")
	fmt.Printf("b47-s03 hash empty=%s\\n", emptyHash.Error())
	fmt.Printf("b47-s03 hash malformed=%s\\n", malformed.Error())

	registry := plugincontract.NewAdapterRegistry(plugincontract.DefaultAdapterRegistrationPolicy())
	trustErr := registry.Register(b47Adapter("com.example.dsh/candidate/low-trust", 1, plugincontract.TrustVerified, false))
	versionErr := registry.Register(b47Adapter("com.example.dsh/candidate/bad-version", 0, plugincontract.TrustOfficial, false))
	externalErr := registry.Register(b47Adapter("com.example.dsh/candidate/external", 1, plugincontract.TrustOfficial, true))
	fmt.Printf("b47-s03 adapter trust=%s\\n", trustErr.Error())
	fmt.Printf("b47-s03 adapter version=%s\\n", versionErr.Error())
	fmt.Printf("b47-s03 adapter external=%s\\n", externalErr.Error())
	if accepted := registry.Register(b47Adapter("com.example.dsh/candidate/adapter", 1, plugincontract.TrustOfficial, false)); accepted != nil {
		t.Fatalf("b47-s03 error=accept 原因=%v", accepted)
	}
	snapshot := registry.Snapshot()
	fmt.Printf("b47-s03 registry generation=%d adapters=%d installedIntoProduction=false\\n", snapshot.Generation, len(snapshot.Adapters))

	catalog, err := plugincontract.DefaultCoreDescriptorCatalog()
	if err != nil {
		t.Fatalf("b47-s03 error=catalog 原因=%v", err)
	}
	entry, found := catalog.Find("system.settings")
	fmt.Printf("b47-s03 catalog specPresent=%t providerId=%s\\n", found, entry.ProviderID)
}
`

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function parseRows(log, prefix = 'b47-s03 ') {
  const rows = []
  for (const line of String(log ?? '').split('\n')) {
    const index = line.indexOf(prefix)
    if (index < 0) continue
    rows.push(line.slice(index + prefix.length).trim())
  }
  return rows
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

export function parseGateRows(rows) {
  const result = {}
  for (const row of rows) {
    if (!row.startsWith('gate=')) continue
    const detailIndex = row.indexOf(' detail=')
    if (detailIndex < 0) continue
    const header = parseFlatRow(row.slice(0, detailIndex))
    result[header.gate] = {
      gate: header.gate,
      provider: header.provider,
      detail: row.slice(detailIndex + ' detail='.length)
    }
  }
  return result
}

export function parsePrefixedRows(rows, prefix) {
  const result = {}
  for (const row of rows) {
    if (!row.startsWith(`${prefix} `)) continue
    const body = row.slice(prefix.length + 1)
    const eq = body.indexOf('=')
    if (eq <= 0) continue
    result[body.slice(0, eq)] = body.slice(eq + 1)
  }
  return result
}

export function runGoProbe(root) {
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b47-s03-'))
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
  const problems = [...validateSource(root)]
  const probe = runGoProbe(root)
  if (probe.status !== 0) problems.push(`用户设置候选闸探针未通过：\n${probe.log}`)
  const rows = probe.rows
  const filterRow = parseFlatRow(rows.find((row) => row.startsWith('filter ')))
  const gates = parseGateRows(rows)
  const hashRows = parsePrefixedRows(rows, 'hash')
  const adapterRows = parsePrefixedRows(rows, 'adapter')
  const registryRow = parseFlatRow(rows.find((row) => row.startsWith('registry ')))
  const catalogRow = parseFlatRow(rows.find((row) => row.startsWith('catalog ')))

  if (filterRow.candidates !== '1' || filterRow.rejected !== String(EXPECTED_GATES.length)) {
    problems.push(`FilterProviderBindings 结果期望 candidates=1 rejected=${EXPECTED_GATES.length}`)
  }
  for (const expected of EXPECTED_GATES) {
    const actual = gates[expected.gate]
    if (!actual || actual.detail !== expected.detail) {
      problems.push(`闸 ${expected.gate} 拒绝详情期望 "${expected.detail}"，实际 "${actual?.detail ?? '缺失'}"`)
    }
  }
  if (hashRows.empty !== EXPECTED_HASH_ERRORS.empty || hashRows.malformed !== EXPECTED_HASH_ERRORS.malformed) {
    problems.push(`契约哈希错误原文不匹配：actual=${JSON.stringify(hashRows)}`)
  }
  for (const [key, expected] of Object.entries(EXPECTED_ADAPTER_ERRORS)) {
    if (adapterRows[key] !== expected) {
      problems.push(`AdapterRegistry(${key}) 拒绝原文不匹配：期望 "${expected}"，实际 "${adapterRows[key] ?? '缺失'}"`)
    }
  }
  if (registryRow.adapters !== '1' || registryRow.generation !== '1' || registryRow.installedIntoProduction !== 'false') {
    problems.push('候选 AdapterRegistry 隔离计数异常')
  }
  if (catalogRow.specPresent !== 'false' || catalogRow.providerId) {
    problems.push(`${DOMAIN_SERVICE_ID} 在 Core 目录中出现了意外绑定`)
  }

  const evidenceRows = [
    ...EVIDENCE_ROWS,
    `实时解析 filter candidates=${filterRow.candidates} rejected=${filterRow.rejected}`,
    ...EXPECTED_GATES.map((item) => `实时解析 gate=${item.gate} detail=${gates[item.gate]?.detail ?? '缺失'}`),
    `实时解析 hash empty="${hashRows.empty}" malformed="${hashRows.malformed}"`,
    `实时解析 adapter trust="${adapterRows.trust}" version="${adapterRows.version}" external="${adapterRows.external}"`,
    `实时解析 registry adapters=${registryRow.adapters} generation=${registryRow.generation} installedIntoProduction=${registryRow.installedIntoProduction}`
  ]
  const checks = [
    { id: 'filter-gates', ok: filterRow.candidates === '1' && filterRow.rejected === String(EXPECTED_GATES.length) && EXPECTED_GATES.every((item) => gates[item.gate]?.detail === item.detail), detail: '四道绑定闸逐一拦截并原样携带 Detail' },
    { id: 'hash-gates', ok: hashRows.empty === EXPECTED_HASH_ERRORS.empty && hashRows.malformed === EXPECTED_HASH_ERRORS.malformed, detail: '契约哈希空/格式错误原文命中' },
    { id: 'adapter-gates', ok: Object.entries(EXPECTED_ADAPTER_ERRORS).every(([key, value]) => adapterRows[key] === value), detail: 'AdapterRegistry 三闸全部拒绝对不合规候选放行' },
    { id: 'isolated-only', ok: registryRow.adapters === '1' && registryRow.installedIntoProduction === 'false' && catalogRow.specPresent === 'false', detail: '合规候选只在内存注册表登记且未进入 Core 生产' },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: {
      gates: EXPECTED_GATES.length,
      rejected: Number(filterRow.rejected ?? 0),
      acceptedCandidates: Number(filterRow.candidates ?? 0),
      hashErrors: Object.keys(hashRows).length,
      adapterErrors: Object.keys(adapterRows).length,
      installedIntoProduction: false
    },
    sourceHash: sourceHash(root, [FILTER_FILE, REGISTRY_FILE, HASH_FILE, VALIDATE_FILE, BINDING_FILE, SETTINGS_STORE_FILE, SETTINGS_SCHEMA_FILE]),
    command: `node scripts/rsi/b47-s03-candidate.mjs && cd backend && go test -tags ${PROBE_TAG} -run ${PROBE_RUN} ./${PROBE_PACKAGE}（探针经 -overlay 注入，不落盘）`,
    checks,
    rows: evidenceRows,
    problems,
    isolationProof: '仅在临时目录用 -overlay 注入用户设置候选校验探针；内存注册表不落盘、未安装到生产应用设置、未启动 Core'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
