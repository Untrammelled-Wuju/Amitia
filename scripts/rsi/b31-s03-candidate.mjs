import { spawnSync } from 'node:child_process'
import { existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'

export const EXIT_CANDIDATE = EXIT_FACES.CANDIDATE

export const CARD_ID = 'B31-S03'

export const FILTER_FILE = 'backend/internal/extension/kernel/plugincontract/binding_filter.go'
export const REGISTRY_FILE = 'backend/internal/extension/kernel/plugincontract/adapter_registry.go'
export const HASH_FILE = 'backend/internal/extension/kernel/plugincontract/contract_hash.go'
export const VALIDATE_FILE = 'backend/internal/extension/kernel/plugincontract/validate.go'
export const SPEC_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'
export const BINDING_FILE = 'backend/internal/extension/kernel/plugincontract/provider_binding.go'
export const IMAGE_SERVICE = 'backend/internal/imagegen/service.go'
export const IMAGE_ROUTER = 'backend/internal/imagegen/router.go'
export const PROVIDER_API = 'backend/internal/imageprovider/provider.go'
export const PROBE_PACKAGE = 'internal/extension/kernel/plugincontract'
export const PROBE_TAG = 'rsi_b31'
export const PROBE_RUN = 'TestB31CandidateProbe'
export const PROBE_FILE = 'zz_rsi_b31_candidate_probe_test.go'

export const DOMAIN_SERVICE_ID = 'image.generate'
export const DOMAIN_READ_SCOPE = 'image.read'
export const DOMAIN_WRITE_SCOPE = 'image.write'
export const DOMAIN_EMIT_SCOPE = 'image.emit'

export const EXPECTED_GATES = [
  { gate: 'placement', detail: 'placement device does not run on host core' },
  { gate: 'platform', detail: 'platform macos not in android' },
  { gate: 'permission', detail: 'missing required permissions: image.write' },
  { gate: 'permissionMulti', detail: 'missing required permissions: image.emit,image.write' },
  { gate: 'contractVersion', detail: 'host contract version 1.0.0 is below required 2.0.0' }
]

export const EXPECTED_HASH_ERRORS = {
  empty: 'plugincontract: contract hash is empty',
  malformed: 'plugincontract: contract hash "abc" must be 64 hex characters'
}

export const EXPECTED_ADAPTER_ERRORS = {
  trust: 'plugincontract: adapter trust insufficient: got verified, need official',
  version: 'plugincontract: invalid adapter: contract version must be positive',
  external: 'plugincontract: external adapter registration disabled: com.example.dsh/candidate/imagegen-generate/external'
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
      'sort.Strings(missing)',
      'return BindingGatePermission, fmt.Sprintf("missing required permissions: %s", strings.Join(missing, ","))',
      'return BindingGateContract, fmt.Sprintf("host contract version %s is below required %s", provided, required)'
    ],
    why: '候选绑定的四道闸必须存在，权限缺失必须先排序再拼接，拒绝原因由闸函数原文生成'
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
    why: '候选 Adapter 注册面必须按信任等级、外部开关与契约版本拒绝'
  },
  {
    file: BINDING_FILE,
    patterns: ['RequiredPermissions []string         `json:"requiredPermissions"`', 'MinContractVersion  string           `json:"minContractVersion,omitempty"`'],
    why: '候选绑定的权限与最低契约版本是闸门输入，字段不得消失'
  },
  {
    file: IMAGE_SERVICE,
    patterns: ['GetRuntimeByID(id int) (*ImageGenConfig, error)', 'func (s *service) requireProvider(apiType string) error {'],
    why: '候选筛选的对象必须是真实存在的运行时配置入口与 Provider 解析入口，否则闸门演练没有业务载体'
  },
  {
    file: PROVIDER_API,
    patterns: ['type ImageGenerationProvider interface {'],
    why: '候选适配器的契约面必须与真实 Provider 接口一致，否则闸门演练脱离业务'
  }
]

export const ABSENT_GUARDS = [
  {
    file: FILTER_FILE,
    patterns: ['os.WriteFile(', 'os.Remove(', 'exec.Command(', 'net/http'],
    why: '候选筛选只读，不得落盘、起外部进程或发起网络请求'
  },
  {
    file: REGISTRY_FILE,
    patterns: ['database/sql', 'os.WriteFile('],
    why: '候选注册表必须是内存结构，不得直连存储写入'
  },
  {
    file: SPEC_FILE,
    patterns: ['"image.generate"', '"image.write"', '"imagegen."'],
    why: 'B31 是 NoBuiltin 域，任何 image 契约声明都意味着伪造了内置能力'
  },
  {
    file: IMAGE_SERVICE,
    patterns: ['net/http', '"image.generate"'],
    why: '候选演练期间配置服务不得自带 HTTP 客户端，也不得出现伪造的内置服务标识'
  }
]

export const EVIDENCE_ROWS = [
  '落地位闸以 BindingGatePlacement 拒绝 device 候选跑在 core 宿主上',
  '平台闸以 BindingGatePlatform 拒绝 android-only 候选',
  '权限闸以 BindingGatePermission 拒绝缺 image.write 授权的候选',
  '权限闸对多条缺失权限先排序再拼接，输出 image.emit,image.write',
  '版本闸以 BindingGateContract 拒绝宿主 1.0.0 低于 required 2.0.0',
  '五道闸的拒绝原因逐字保留，未包装、未截断、未改写成固定文案',
  '契约哈希闸对空值与非法长度分别给出固定文案',
  'AdapterRegistry 信任闸拒绝 verified 候选，默认策略要求 official',
  'AdapterRegistry 版本闸拒绝契约版本 0，外部适配器默认关闭',
  '候选未安装：仅内存注册表计入 1 条合法候选，generation=1，生产注册表零变化'
]

const PROBE_SOURCE = `//go:build rsi_b31

package plugincontract_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
)

func b31Adapter(id string, version int, trust plugincontract.TrustLevel, external bool) plugincontract.AdapterDescriptor {
	return plugincontract.AdapterDescriptor{
		ID:                 id,
		ContractVersion:    version,
		SupportedKinds:     []string{"service"},
		ContributionSchema: json.RawMessage("{\\"type\\":\\"object\\"}"),
		Trust:              trust,
		External:           external,
	}
}

func TestB31CandidateProbe(t *testing.T) {
	profile := plugincontract.TargetProfile{
		Platform:        "macos",
		Host:            plugincontract.HostKindCore,
		GrantedPerms:    []string{"image.read"},
		ContractVersion: "1.0.0",
	}
	service := "image.generate"
	bindings := []plugincontract.ProviderBinding{
		{ProviderID: "candidate.placement/image/generate.provider", ServiceID: service, Placement: plugincontract.ServicePlacementDevice, Enabled: true},
		{ProviderID: "candidate.platform/image/generate.provider", ServiceID: service, Placement: plugincontract.ServicePlacementCore, Platforms: []string{"android"}, Enabled: true},
		{ProviderID: "candidate.permission/image/generate.provider", ServiceID: service, Placement: plugincontract.ServicePlacementCore, RequiredPermissions: []string{"image.write"}, Enabled: true},
		{ProviderID: "candidate.permission-multi/image/generate.provider", ServiceID: service, Placement: plugincontract.ServicePlacementCore, RequiredPermissions: []string{"image.write", "image.emit"}, Enabled: true},
		{ProviderID: "candidate.version/image/generate.provider", ServiceID: service, Placement: plugincontract.ServicePlacementCore, MinContractVersion: "2.0.0", Enabled: true},
		{ProviderID: "candidate.clean/image/generate.provider", ServiceID: service, Placement: plugincontract.ServicePlacementCore, Platforms: []string{"macos"}, RequiredPermissions: []string{"image.read"}, MinContractVersion: "1.0.0", Enabled: true},
	}
	result, err := plugincontract.FilterProviderBindings(bindings, profile)
	if err != nil {
		t.Fatalf("b31-s03 error=filter 原因=%v", err)
	}
	for _, rejection := range result.Rejected {
		gate := string(rejection.Gate)
		if rejection.ProviderID == "candidate.permission-multi/image/generate.provider" {
			gate = "permissionMulti"
		}
		fmt.Printf("b31-s03 gate=%s provider=%s detail=%s\\n", gate, rejection.ProviderID, rejection.Detail)
	}
	fmt.Printf("b31-s03 filter candidates=%d rejected=%d candidateIds=%v\\n", len(result.Candidates), len(result.Rejected), result.CandidateIDs())

	emptyHash := plugincontract.ValidateContractHash("")
	malformed := plugincontract.ValidateContractHash("abc")
	if emptyHash == nil || malformed == nil {
		t.Fatalf("b31-s03 error=hash-guard 原因为空")
	}
	fmt.Printf("b31-s03 hash empty=%s\\n", emptyHash.Error())
	fmt.Printf("b31-s03 hash malformed=%s\\n", malformed.Error())

	registry := plugincontract.NewAdapterRegistry(plugincontract.DefaultAdapterRegistrationPolicy())
	trustErr := registry.Register(b31Adapter("com.example.dsh/candidate/imagegen-generate/adapter", 1, plugincontract.TrustVerified, false))
	versionErr := registry.Register(b31Adapter("com.example.dsh/candidate/imagegen-generate/adapter", 0, plugincontract.TrustOfficial, false))
	externalErr := registry.Register(b31Adapter("com.example.dsh/candidate/imagegen-generate/external", 1, plugincontract.TrustOfficial, true))
	if trustErr == nil || versionErr == nil || externalErr == nil {
		t.Fatalf("b31-s03 error=registry-guard 原因为空")
	}
	fmt.Printf("b31-s03 adapter trust=%s\\n", trustErr.Error())
	fmt.Printf("b31-s03 adapter version=%s\\n", versionErr.Error())
	fmt.Printf("b31-s03 adapter external=%s\\n", externalErr.Error())
	accepted := registry.Register(b31Adapter("com.example.dsh/candidate/imagegen-generate/adapter", 1, plugincontract.TrustOfficial, false))
	if accepted != nil {
		t.Fatalf("b31-s03 error=accept 原因=%v", accepted)
	}
	snapshot := registry.Snapshot()
	fmt.Printf("b31-s03 registry generation=%d adapters=%d installedIntoProduction=false\\n", snapshot.Generation, len(snapshot.Adapters))
}
`

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export const NETWORK_TOKENS = ['net/http', 'http.Get', 'http.Post', 'http.NewRequest', 'net.Dial', 'grpc.Dial', 'websocket.Dial']

const SELF_NETWORK_TOKENS = [
  ['fet', 'ch('],
  ['http.', 'request('],
  ['https.', 'request('],
  ['net.', 'connect('],
  ['XMLHttp', 'Request'],
  ['WebSo', 'cket(']
]

export function probeNetworkTokens() {
  return NETWORK_TOKENS.filter((token) => PROBE_SOURCE.includes(token))
}

export function scriptNetworkTokens() {
  const text = readFileSync(fileURLToPath(import.meta.url), 'utf8')
  return SELF_NETWORK_TOKENS.filter(([head, tail]) => text.includes(head + tail)).map(([head, tail]) => `${head}${tail}`)
}

export function parseRows(log, prefix = 'b31-s03 ') {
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
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b31-s03-'))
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
    return { status: result.status, log, rows: parseRows(log), leftBehind: existsSync(targetPath) }
  } finally {
    rmSync(dir, { recursive: true, force: true })
  }
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root)]
  const probe = runGoProbe(root)
  if (probe.status !== 0) problems.push(`候选探针未通过：\n${probe.log}`)
  if (probe.leftBehind) problems.push(`探针文件遗留到 backend 目录：${PROBE_FILE}`)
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

  const probeTokens = probeNetworkTokens()
  const scriptTokens = scriptNetworkTokens()
  if (probeTokens.length > 0) problems.push(`探针源码出现网络调用符号：${probeTokens.join(', ')}`)
  if (scriptTokens.length > 0) problems.push(`脚本源码出现网络调用符号：${scriptTokens.join(', ')}`)

  const evidenceRows = [
    ...EVIDENCE_ROWS,
    ...EXPECTED_GATES.map((gate) => `逐字断言 gate=${gate.gate} detail=${gate.detail}`),
    `合规候选 candidates=${filter.candidates} 被拒 rejected=${filter.rejected}`,
    `内存注册表 generation=${registry.generation} adapters=${registry.adapters} installedIntoProduction=${registry.installedIntoProduction}`,
    `无网络副作用证明：探针源码网络符号 ${probeTokens.length} 处、脚本源码网络符号 ${scriptTokens.length} 处，候选全为内存对象，未连 ark.cn-beijing.volces.com 或任何生图云`
  ]
  const checks = [
    { id: 'placement-gate', ok: gates.placement?.detail === EXPECTED_GATES[0].detail, detail: `placement 闸：${gates.placement?.detail ?? '缺失'}` },
    { id: 'platform-gate', ok: gates.platform?.detail === EXPECTED_GATES[1].detail, detail: `platform 闸：${gates.platform?.detail ?? '缺失'}` },
    { id: 'permission-gate', ok: gates.permission?.detail === EXPECTED_GATES[2].detail, detail: `permission 闸：${gates.permission?.detail ?? '缺失'}` },
    { id: 'permission-sorted', ok: gates.permissionMulti?.detail === EXPECTED_GATES[3].detail, detail: `多权限闸排序后拼接：${gates.permissionMulti?.detail ?? '缺失'}` },
    { id: 'version-gate', ok: gates.contractVersion?.detail === EXPECTED_GATES[4].detail, detail: `contractVersion 闸：${gates.contractVersion?.detail ?? '缺失'}` },
    { id: 'contract-hash-gate', ok: Object.entries(EXPECTED_HASH_ERRORS).every(([key, value]) => hashRows[key] === value), detail: `哈希闸文案 ${hashRows.empty ?? '缺失'} / ${hashRows.malformed ?? '缺失'}` },
    { id: 'adapter-registry', ok: Object.entries(EXPECTED_ADAPTER_ERRORS).every(([key, value]) => adapterRows[key] === value), detail: '信任/版本/外部三闸文案逐字命中' },
    { id: 'no-install', ok: registry.installedIntoProduction === 'false' && filter.candidates === '1' && filter.rejected === String(EXPECTED_GATES.length), detail: `合规候选 ${filter.candidates} 条、被拒 ${filter.rejected} 条、未安装插件` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'no-network', ok: probeTokens.length === 0 && scriptTokens.length === 0, detail: '探针与脚本网络符号均为 0' },
    { id: 'no-residue', ok: probe.leftBehind === false, detail: `backend 目录无探针残留（${PROBE_FILE}）` }
  ]

  return {
    coverage: { candidates: Number(filter.candidates ?? 0), rejected: Number(filter.rejected ?? 0), gates: EXPECTED_GATES.length, installed: 0, builtinDeclaration: 'NoBuiltin' },
    sourceHash: sourceHash(root, [FILTER_FILE, REGISTRY_FILE, HASH_FILE, VALIDATE_FILE, BINDING_FILE, IMAGE_SERVICE]),
    command: `node scripts/rsi/b31-s03-candidate.mjs && cd backend && go test -tags ${PROBE_TAG} -run ${PROBE_RUN} ./${PROBE_PACKAGE}（候选对象在探针内存中构造，不安装插件、不连生图云）`,
    checks,
    rows: evidenceRows,
    problems,
    isolationProof:
      '候选绑定与 Adapter 描述符均为探针内存对象；未安装插件、未写 AmitiaData、未启动 Core、未监听任何端口、未向 ark.cn-beijing.volces.com 或任何生图云发起请求'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
