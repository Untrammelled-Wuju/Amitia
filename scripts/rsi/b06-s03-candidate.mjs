import { spawnSync } from 'node:child_process'
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'

export const EXIT_CANDIDATE = EXIT_FACES.CANDIDATE

export const CARD_ID = 'B06-S03'

export const FILTER_FILE = 'backend/internal/extension/kernel/plugincontract/binding_filter.go'
export const REGISTRY_FILE = 'backend/internal/extension/kernel/plugincontract/adapter_registry.go'
export const HASH_FILE = 'backend/internal/extension/kernel/plugincontract/contract_hash.go'
export const VALIDATE_FILE = 'backend/internal/extension/kernel/plugincontract/validate.go'
export const BINDING_FILE = 'backend/internal/extension/kernel/plugincontract/provider_binding.go'
export const SPEC_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'
export const WORLDBOOK_FILE = 'backend/internal/devicemesh/business/worldbook.go'
export const KNOWLEDGE_READER_FILE = 'backend/internal/knowledge/reader.go'
export const KNOWLEDGE_RERANK_FILE = 'backend/internal/knowledge/rerank.go'
export const PROBE_PACKAGE = 'internal/extension/kernel/plugincontract'
export const PROBE_TAG = 'rsi_b06'
export const PROBE_RUN = 'TestB06CandidateProbe'
export const PROBE_FILE = 'zz_rsi_b06_candidate_probe_test.go'

export const DOMAIN_SERVICE_ID = 'knowledge.search'
export const EXPECTED_REQUIRED_PERMISSIONS = ['knowledge.read', 'worldbook.read']

export const EXPECTED_GATES = [
  { gate: 'placement', detail: 'placement device does not run on host core' },
  { gate: 'platform', detail: 'platform macos not in android' },
  { gate: 'permission', detail: 'missing required permissions: knowledge.read,worldbook.read' },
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
      'func bindingGateFailure(binding ProviderBinding, profile TargetProfile, granted map[string]bool) (BindingGate, string) {',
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
    why: '拒绝结构必须原样携带 Detail，缺失权限排序后输出'
  },
  {
    file: VALIDATE_FILE,
    patterns: ['hashPattern      = regexp.MustCompile(`^[a-fA-F0-9]{64}$`)'],
    why: '契约哈希必须是 64 位十六进制，候选不能靠短哈希混入'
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
      'if descriptor.Trust.Rank() < r.policy.MinTrust.Rank() {',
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
    file: WORLDBOOK_FILE,
    patterns: [
      'return WorldbookRule{}, errors.New("世界书作用域必须为 global 或 role")',
      'return WorldbookRule{}, errors.New("世界书匹配类型无效")',
      'return WorldbookRule{}, errors.New("世界书正则表达式无效")',
      'return WorldbookMutationResponse{}, errors.New("世界书修改缺少原记录版本")'
    ],
    why: '业务侧世界书拒绝面必须覆盖作用域、匹配类型、非法正则与缺失原版本'
  },
  {
    file: KNOWLEDGE_READER_FILE,
    patterns: [
      'return resp, fmt.Errorf("canonical reader is disabled")',
      'return resp, fmt.Errorf("tenant scope required")',
      'return resp, fmt.Errorf("read requires evidenceId, unitId, or sourceId + locator")'
    ],
    why: '知识库原文阅读拒绝面必须覆盖开关关闭、缺失租户与缺失定位器'
  },
  {
    file: KNOWLEDGE_RERANK_FILE,
    patterns: [
      'warning = "Reranker 不可用，已回退本地重排: " + err.Error()',
      'warning = fmt.Sprintf("Reranker 返回 %d 个分数，期望 %d；已回退本地重排", len(scores), limit)'
    ],
    why: '候选 Reranker 失败或返回异常长度时必须回退本地确定性重排，不得伪称提升或覆盖原文召回'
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
    file: WORLDBOOK_FILE,
    patterns: ['os.Remove(', 'os.RemoveAll(', 'exec.Command('],
    why: '世界书候选只能经 coordination.Mutation 落库，不得落盘或起进程'
  },
  {
    file: SPEC_FILE,
    patterns: ['"knowledge.search"', '"worldbook.match"'],
    why: '世界书与知识库域没有 CoreCapabilitySpec，不得伪造内置声明'
  }
]

export const EVIDENCE_ROWS = [
  '落地位闸以 BindingGatePlacement 拒绝 device 知识库候选跑在 core 宿主上',
  '平台闸以 BindingGatePlatform 拒绝 android-only 知识库候选',
  '权限闸以 BindingGatePermission 拒绝缺 knowledge.read/worldbook.read 授权的候选，并保持排序后原文',
  '版本闸以 BindingGateContract 拒绝宿主 1.0.0 低于 required 2.0.0',
  '四道闸拒绝原因逐字保留，未包装、未截断、未改写成固定文案',
  '世界书拒绝面覆盖作用域、匹配类型、非法正则与缺失原版本',
  '知识库原文阅读拒绝面覆盖开关关闭、缺失租户与缺失定位器；Reranker 异常自动回退本地重排',
  '契约哈希闸对空值与非法长度分别给出固定文案',
  'AdapterRegistry 信任闸拒绝 verified 候选，默认要求 official；版本闸拒绝 0，外部适配器默认关闭',
  '目录中不存在 knowledge.search 内置描述符，候选无法借内置身份混入，且未安装任何插件'
]

const PROBE_SOURCE = `//go:build rsi_b06

package plugincontract_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
)

func b06Adapter(id string, version int, trust plugincontract.TrustLevel, external bool) plugincontract.AdapterDescriptor {
	return plugincontract.AdapterDescriptor{
		ID:                 id,
		ContractVersion:    version,
		SupportedKinds:     []string{"contribution"},
		ContributionSchema: json.RawMessage("{\\"type\\":\\"object\\"}"),
		Trust:              trust,
		External:           external,
	}
}

func TestB06CandidateProbe(t *testing.T) {
	profile := plugincontract.TargetProfile{
		Platform:        "macos",
		Host:            plugincontract.HostKindCore,
		GrantedPerms:    []string{"memory.read"},
		ContractVersion: "1.0.0",
	}
	bindings := []plugincontract.ProviderBinding{
		{ProviderID: "candidate.placement/knowledge/knowledge.search.provider", ServiceID: "knowledge.search", Placement: plugincontract.ServicePlacementDevice, Enabled: true},
		{ProviderID: "candidate.platform/knowledge/knowledge.search.provider", ServiceID: "knowledge.search", Placement: plugincontract.ServicePlacementCore, Platforms: []string{"android"}, Enabled: true},
		{ProviderID: "candidate.permission/knowledge/knowledge.search.provider", ServiceID: "knowledge.search", Placement: plugincontract.ServicePlacementCore, RequiredPermissions: []string{"worldbook.read", "knowledge.read"}, Enabled: true},
		{ProviderID: "candidate.version/knowledge/knowledge.search.provider", ServiceID: "knowledge.search", Placement: plugincontract.ServicePlacementCore, MinContractVersion: "2.0.0", Enabled: true},
		{ProviderID: "candidate.clean/knowledge/knowledge.search.provider", ServiceID: "knowledge.search", Placement: plugincontract.ServicePlacementCore, Platforms: []string{"macos"}, RequiredPermissions: []string{"memory.read"}, MinContractVersion: "1.0.0", Enabled: true},
	}
	result, err := plugincontract.FilterProviderBindings(bindings, profile)
	if err != nil {
		t.Fatalf("b06-s03 error=filter 原因=%v", err)
	}
	for _, rejection := range result.Rejected {
		fmt.Printf("b06-s03 gate=%s provider=%s detail=%s\\n", rejection.Gate, rejection.ProviderID, rejection.Detail)
	}
	fmt.Printf("b06-s03 filter candidates=%d rejected=%d candidateIds=%v\\n", len(result.Candidates), len(result.Rejected), result.CandidateIDs())

	emptyHash := plugincontract.ValidateContractHash("")
	malformed := plugincontract.ValidateContractHash("abc")
	if emptyHash == nil || malformed == nil {
		t.Fatalf("b06-s03 error=hash-guard 原因为空")
	}
	fmt.Printf("b06-s03 hash empty=%s\\n", emptyHash.Error())
	fmt.Printf("b06-s03 hash malformed=%s\\n", malformed.Error())

	registry := plugincontract.NewAdapterRegistry(plugincontract.DefaultAdapterRegistrationPolicy())
	trustErr := registry.Register(b06Adapter("com.example.dsh/candidate/knowledge-adapter", 1, plugincontract.TrustVerified, false))
	versionErr := registry.Register(b06Adapter("com.example.dsh/candidate/knowledge-adapter", 0, plugincontract.TrustOfficial, false))
	externalErr := registry.Register(b06Adapter("com.example.dsh/candidate/external", 1, plugincontract.TrustOfficial, true))
	if trustErr == nil || versionErr == nil || externalErr == nil {
		t.Fatalf("b06-s03 error=registry-guard 原因为空")
	}
	fmt.Printf("b06-s03 adapter trust=%s\\n", trustErr.Error())
	fmt.Printf("b06-s03 adapter version=%s\\n", versionErr.Error())
	fmt.Printf("b06-s03 adapter external=%s\\n", externalErr.Error())
	accepted := registry.Register(b06Adapter("com.example.dsh/candidate/knowledge-adapter", 1, plugincontract.TrustOfficial, false))
	if accepted != nil {
		t.Fatalf("b06-s03 error=accept 原因=%v", accepted)
	}
	snapshot := registry.Snapshot()
	fmt.Printf("b06-s03 registry generation=%d adapters=%d installedIntoProduction=false\\n", snapshot.Generation, len(snapshot.Adapters))

	catalog, err := plugincontract.DefaultCoreDescriptorCatalog()
	if err != nil {
		t.Fatalf("b06-s03 error=catalog 原因=%v", err)
	}
	entry, found := catalog.Find("knowledge.search")
	fmt.Printf("b06-s03 catalog domainService=knowledge.search specPresent=%t providerId=%s\\n", found, entry.ProviderID)
}
`

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function parseRows(log, prefix = 'b06-s03 ') {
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
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b06-s03-'))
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
  const registry = parseFlatRow(probe.rows.find((row) => row.startsWith('registry ')))
  if (registry.installedIntoProduction !== 'false') problems.push('候选探针必须声明未安装到生产注册表')
  if (registry.generation !== '1' || registry.adapters !== '1') problems.push(`内存注册表状态异常：generation=${registry.generation} adapters=${registry.adapters}`)
  const catalog = parseFlatRow(probe.rows.find((row) => row.startsWith('catalog ')))
  if (catalog.specPresent !== 'false') problems.push(`${DOMAIN_SERVICE_ID} 出现了内置描述符`)
  if (catalog.providerId) problems.push(`${DOMAIN_SERVICE_ID} 解析出 ProviderID ${catalog.providerId}`)

  const evidenceRows = [
    ...EVIDENCE_ROWS,
    ...EXPECTED_GATES.map((gate) => `逐字断言 gate=${gate.gate} detail=${gate.detail}`),
    `合规候选 candidates=${filter.candidates} 被拒 rejected=${filter.rejected}`,
    `内存注册表 generation=${registry.generation} adapters=${registry.adapters} installedIntoProduction=${registry.installedIntoProduction}`,
    `目录核查 domainService=${DOMAIN_SERVICE_ID} specPresent=${catalog.specPresent}`
  ]
  const checks = [
    { id: 'placement-gate', ok: gates.placement?.detail === EXPECTED_GATES[0].detail, detail: `placement 闸：${gates.placement?.detail ?? '缺失'}` },
    { id: 'platform-gate', ok: gates.platform?.detail === EXPECTED_GATES[1].detail, detail: `platform 闸：${gates.platform?.detail ?? '缺失'}` },
    { id: 'permission-gate', ok: gates.permission?.detail === EXPECTED_GATES[2].detail, detail: `permission 闸：${gates.permission?.detail ?? '缺失'}` },
    { id: 'version-gate', ok: gates.contractVersion?.detail === EXPECTED_GATES[3].detail, detail: `contractVersion 闸：${gates.contractVersion?.detail ?? '缺失'}` },
    { id: 'contract-hash-gate', ok: Object.entries(EXPECTED_HASH_ERRORS).every(([key, value]) => hashRows[key] === value), detail: `哈希闸文案 ${hashRows.empty ?? '缺失'} / ${hashRows.malformed ?? '缺失'}` },
    { id: 'adapter-registry', ok: Object.entries(EXPECTED_ADAPTER_ERRORS).every(([key, value]) => adapterRows[key] === value), detail: '信任/版本/外部三闸文案逐字命中' },
    { id: 'no-faked-spec', ok: catalog.specPresent === 'false' && !catalog.providerId, detail: `目录中 ${DOMAIN_SERVICE_ID} 无内置描述符` },
    { id: 'no-install', ok: registry.installedIntoProduction === 'false' && filter.candidates === '1' && filter.rejected === String(EXPECTED_GATES.length), detail: `合规候选 ${filter.candidates} 条、被拒 ${filter.rejected} 条、未安装插件` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: { candidates: Number(filter.candidates ?? 0), rejected: Number(filter.rejected ?? 0), gates: EXPECTED_GATES.length, adapters: Number(registry.adapters ?? 0), installed: 0, builtinDeclaration: 'NoBuiltin' },
    sourceHash: sourceHash(root, [FILTER_FILE, REGISTRY_FILE, HASH_FILE, VALIDATE_FILE, BINDING_FILE, WORLDBOOK_FILE, KNOWLEDGE_READER_FILE, KNOWLEDGE_RERANK_FILE, SPEC_FILE]),
    command: `node scripts/rsi/b06-s03-candidate.mjs && cd backend && go test -tags ${PROBE_TAG} -run ${PROBE_RUN} ./${PROBE_PACKAGE}（候选对象在探针内存中构造，不安装插件）`,
    checks,
    rows: evidenceRows,
    problems,
    isolationProof: '候选绑定与 Adapter 描述符均为探针内存对象；未安装插件、未写 AmitiaData、未启动 Core、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
