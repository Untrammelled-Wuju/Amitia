import { spawnSync } from 'node:child_process'
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'

export const EXIT_CONTRACT = EXIT_FACES.CONTRACT

export const CARD_ID = 'B01-S02'

export const SPEC_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'
export const DESCRIPTOR_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors.go'
export const HASH_FILE = 'backend/internal/extension/kernel/plugincontract/contract_hash.go'
export const ADAPTER_FILE = 'backend/internal/extension/kernel/coreadapter/memory_search_adapter.go'
export const ADAPTER_DIR = 'internal/extension/kernel/coreadapter'
export const PROBE_PACKAGE = 'internal/extension/kernel/plugincontract'
export const PROBE_TAG = 'rsi_b01'
export const PROBE_RUN = 'TestB01ContractProbe'
export const PROBE_FILE = 'zz_rsi_b01_contract_probe_test.go'

export const EXPECTED_SERVICE_ID = 'memory.search'
export const EXPECTED_PROVIDER_ID = 'builtin.core/core/memory.search'
export const EXPECTED_CONTRACT_HASH = '15a85f82de71eb57bafcef70bd45140becc9ca138b6f0f9e54717ba2799a9237'
export const EXPECTED_VERSION = '1.0.0'
export const EXPECTED_PLACEMENT = 'device'
export const EXPECTED_SCOPES = 'conversation+device'
export const EXPECTED_PROTOCOL = '1'
export const EXPECTED_PERMISSIONS = 'memory.read:low'

export const SOURCE_GUARDS = [
  {
    file: SPEC_FILE,
    patterns: [
      'const CoreMemorySearchServiceID = "memory.search"',
      'func CoreMemorySearchSpec() CoreCapabilitySpec',
      'Scopes:    []ServiceScope{ServiceScopeDevice, ServiceScopeConversation}',
      'Placement: ServicePlacementDevice',
      'Capability: "memory.read", Risk: "low"'
    ],
    why: '该域唯一 CoreCapabilitySpec 必须固定 ServiceID、Scope、Placement 与权限声明'
  },
  {
    file: ADAPTER_FILE,
    patterns: [
      '//go:build rsi_coreadapter',
      'MemorySearchProviderID = "builtin.core/core/memory.search"',
      'MemorySearchServiceID  = "memory.search"',
      'func (a *MemorySearchAdapter) Supports(',
      'func (a *MemorySearchAdapter) Execute(',
      'ErrMemorySearchAdapter = errors.New("coreadapter: memory search adapter unavailable")'
    ],
    why: '内置适配器必须与 spec 同 ServiceID，且整体被构建标签隔离在默认构建之外'
  },
  {
    file: HASH_FILE,
    patterns: [
      'const ContractProtocolVersion = 1',
      'func CanonicalContractHash(digest ContractDigest) (string, error)',
      'func canonicalScopes(scopes []ServiceScope) ([]ServiceScope, error)',
      'sort.Slice(out, func(left, right int) bool { return out[left] < out[right] })'
    ],
    why: '契约哈希必须由规范化解算得出，Scope 排序是哈希稳定的前提'
  },
  {
    file: DESCRIPTOR_FILE,
    patterns: ['contractHash, err := CanonicalContractHash(ContractDigest{', 'ProtocolVersion: ContractProtocolVersion,'],
    why: 'spec 到 ContractHash 的构造路径必须通用，不允许该域特判'
  }
]

export const ABSENT_GUARDS = [
  {
    file: SPEC_FILE,
    patterns: ['coreadapter'],
    why: 'spec 不得反向依赖带标签的适配器包，否则默认构建被拖入标签代码'
  },
  {
    file: ADAPTER_FILE,
    patterns: ['ContractHash', 'plugincontract'],
    why: '适配器不得自算契约哈希，ServiceID 与哈希的唯一来源在 spec 侧'
  },
  {
    file: DESCRIPTOR_FILE,
    patterns: ['memory.search'],
    why: '契约构造器不得为单个业务域硬编码特定 ServiceID'
  }
]

export const EVIDENCE_ROWS = [
  '唯一 CoreCapabilitySpec 声明 ServiceID=memory.search，覆盖 B01 记忆检索与排序',
  'ContractHash 由 CanonicalContractHash(ContractDigest) 通用构造，构造器无该域特判',
  'ServiceID 解析为 memory.search，ProviderID 解析为 builtin.core/core/memory.search',
  'Scope 解析为 conversation+device，Placement=device，版本 1.0.0，协议 1',
  '权限声明只有 memory.read:low 一条，风险等级 low',
  '现场重算哈希与 spec 落库哈希逐字一致，且 Scope 逆序后哈希不变',
  '适配器 memory_search_adapter.go 的 ServiceID 常量与 spec 保持一致',
  '适配器仍带 //go:build rsi_coreadapter 标签，默认构建不编译该文件',
  'go list 默认构建文件清单不含适配器，带标签构建文件清单含适配器',
  '契约哈希跨两次独立进程解析一致，可作回归基线'
]

const PROBE_SOURCE = `//go:build rsi_b01

package plugincontract_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
)

func b01ScopeLine(values []plugincontract.ServiceScope) string {
	parts := make([]string, 0, len(values))
	for _, value := range values {
		parts = append(parts, string(value))
	}
	return strings.Join(parts, "+")
}

func TestB01ContractProbe(t *testing.T) {
	catalog, err := plugincontract.DefaultCoreDescriptorCatalog()
	if err != nil {
		t.Fatalf("b01-s02 error=catalog 原因=%v", err)
	}
	entry, ok := catalog.Find("memory.search")
	if !ok {
		t.Fatalf("b01-s02 error=missing service=memory.search")
	}
	permissions := make([]string, 0, len(entry.Descriptor.Permissions))
	for _, permission := range entry.Descriptor.Permissions {
		permissions = append(permissions, permission.Capability+":"+permission.Risk)
	}
	digest := plugincontract.ContractDigest{
		ProtocolVersion: plugincontract.ContractProtocolVersion,
		ServiceID:       entry.ServiceID,
		Version:         entry.Version,
		Placement:       entry.Descriptor.Placement,
		Scopes:          entry.Descriptor.Scopes,
		InputSchema:     entry.InputSchema,
		OutputSchema:    entry.OutputSchema,
	}
	hash, err := plugincontract.CanonicalContractHash(digest)
	if err != nil {
		t.Fatalf("b01-s02 error=hash 原因=%v", err)
	}
	reversed := plugincontract.ContractDigest{
		ProtocolVersion: digest.ProtocolVersion,
		ServiceID:       digest.ServiceID,
		Version:         digest.Version,
		Placement:       digest.Placement,
		Scopes:          []plugincontract.ServiceScope{digest.Scopes[len(digest.Scopes)-1], digest.Scopes[0]},
		InputSchema:     digest.InputSchema,
		OutputSchema:    digest.OutputSchema,
	}
	shuffled, err := plugincontract.CanonicalContractHash(reversed)
	if err != nil {
		t.Fatalf("b01-s02 error=shuffled 原因=%v", err)
	}
	canonical, err := plugincontract.CanonicalContractBytes(digest)
	if err != nil {
		t.Fatalf("b01-s02 error=bytes 原因=%v", err)
	}
	fmt.Printf("b01-s02 service=%s provider=%s catalogHash=%s recomputed=%s version=%s placement=%s scopes=%s protocol=%d permissions=%s canonicalBytes=%d\\n",
		entry.ServiceID, entry.ProviderID, entry.ContractHash, hash, entry.Version, entry.Descriptor.Placement, b01ScopeLine(entry.Descriptor.Scopes),
		plugincontract.ContractProtocolVersion, strings.Join(permissions, ","), len(canonical))
	fmt.Printf("b01-s02 stable catalogHashEqualsRecomputed=%t scopeOrderIndependent=%t\\n", entry.ContractHash == hash, shuffled == hash)
}
`

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function parseRows(log, prefix = 'b01-s02 ') {
  const rows = []
  for (const line of String(log ?? '').split('\n')) {
    const index = line.indexOf(prefix)
    if (index < 0) continue
    rows.push(line.slice(index + prefix.length).trim())
  }
  return rows
}

export function parseRowFields(row) {
  const fields = {}
  for (const token of String(row ?? '').split(' ')) {
    const index = token.indexOf('=')
    if (index <= 0) continue
    fields[token.slice(0, index)] = token.slice(index + 1)
  }
  return fields
}

export function runGoProbe(root) {
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b01-s02-'))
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

export function listGoFiles(root, tags) {
  const args = ['list', '-f', '{{.GoFiles}}']
  if (tags) args.push('-tags', tags)
  args.push(`./${ADAPTER_DIR}`)
  const result = spawnSync('go', args, { cwd: resolve(root, 'backend'), encoding: 'utf8', env: cleanEnv() })
  const text = String(result.stdout ?? '').trim()
  const files = text.startsWith('[') && text.endsWith(']') ? text.slice(1, -1).trim().split(/\s+/).filter(Boolean) : []
  return { status: result.status, files, log: `${result.stdout ?? ''}${result.stderr ?? ''}` }
}

export function readConst(root, file, pattern) {
  const text = readFileSync(resolve(root, file), 'utf8')
  const match = pattern.exec(text)
  return match ? match[1] : ''
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root)]
  const probe = runGoProbe(root)
  if (probe.status !== 0) problems.push(`契约探针未通过：\n${probe.log}`)
  const rows = probe.rows
  const serviceRow = parseRowFields(rows.find((row) => row.startsWith('service=')))
  const stableRow = parseRowFields(rows.find((row) => row.startsWith('stable ')))
  if (!serviceRow.service) problems.push('契约探针未解析出 ServiceID')
  if (serviceRow.service && serviceRow.service !== EXPECTED_SERVICE_ID) {
    problems.push(`ServiceID 期望 ${EXPECTED_SERVICE_ID}，实际 ${serviceRow.service}`)
  }
  if (serviceRow.provider && serviceRow.provider !== EXPECTED_PROVIDER_ID) {
    problems.push(`ProviderID 期望 ${EXPECTED_PROVIDER_ID}，实际 ${serviceRow.provider}`)
  }
  if (serviceRow.catalogHash && serviceRow.catalogHash !== EXPECTED_CONTRACT_HASH) {
    problems.push(`ContractHash 已漂移：期望 ${EXPECTED_CONTRACT_HASH}，实际 ${serviceRow.catalogHash}`)
  }
  if (!/^[0-9a-f]{64}$/.test(serviceRow.catalogHash ?? '')) problems.push('ContractHash 不是 64 位十六进制')
  if (serviceRow.recomputed !== serviceRow.catalogHash) problems.push('现场重算哈希与 spec 落库哈希不一致')
  if (stableRow.scopeOrderIndependent !== 'true') problems.push('Scope 顺序变化后契约哈希发生变化，规范化失效')
  if (stableRow.catalogHashEqualsRecomputed !== 'true') problems.push('契约探针未确认哈希可重算')
  if (serviceRow.scopes !== EXPECTED_SCOPES) problems.push(`Scope 期望 ${EXPECTED_SCOPES}，实际 ${serviceRow.scopes}`)
  if (serviceRow.placement !== EXPECTED_PLACEMENT) problems.push(`Placement 期望 ${EXPECTED_PLACEMENT}，实际 ${serviceRow.placement}`)
  if (serviceRow.version !== EXPECTED_VERSION) problems.push(`版本期望 ${EXPECTED_VERSION}，实际 ${serviceRow.version}`)
  if (serviceRow.protocol !== EXPECTED_PROTOCOL) problems.push(`契约协议版本期望 ${EXPECTED_PROTOCOL}，实际 ${serviceRow.protocol}`)
  if (serviceRow.permissions !== EXPECTED_PERMISSIONS) problems.push(`权限声明期望 ${EXPECTED_PERMISSIONS}，实际 ${serviceRow.permissions}`)

  const second = runGoProbe(root)
  if (second.status !== 0) problems.push(`契约探针第二次执行失败：\n${second.log}`)
  if (JSON.stringify(second.rows) !== JSON.stringify(rows)) problems.push('契约解析跨进程不一致，ContractHash 不稳定')

  const specServiceID = readConst(root, SPEC_FILE, /CoreMemorySearchServiceID = "([^"]+)"/)
  const adapterServiceID = readConst(root, ADAPTER_FILE, /MemorySearchServiceID\s+= "([^"]+)"/)
  if (!specServiceID) problems.push(`${SPEC_FILE} 未解析出 CoreMemorySearchServiceID`)
  if (!adapterServiceID) problems.push(`${ADAPTER_FILE} 未解析出 MemorySearchServiceID`)
  if (specServiceID && adapterServiceID && specServiceID !== adapterServiceID) {
    problems.push(`适配器 ServiceID ${adapterServiceID} 与 spec ServiceID ${specServiceID} 不一致`)
  }

  const defaultBuild = listGoFiles(root, '')
  const taggedBuild = listGoFiles(root, 'rsi_coreadapter')
  if (defaultBuild.status !== 0) problems.push(`go list 默认构建失败：\n${defaultBuild.log}`)
  if (taggedBuild.status !== 0) problems.push(`go list 带标签构建失败：\n${taggedBuild.log}`)
  const adapterName = 'memory_search_adapter.go'
  if (defaultBuild.files.includes(adapterName)) problems.push('默认构建不应编译适配器，但 go list 已包含该文件')
  if (!taggedBuild.files.includes(adapterName)) problems.push('带 rsi_coreadapter 标签的构建必须包含适配器')
  const adapterHead = readFileSync(resolve(root, ADAPTER_FILE), 'utf8').split('\n')[0].trim()
  if (adapterHead !== '//go:build rsi_coreadapter') problems.push(`适配器首行构建标签已变更：${adapterHead}`)

  const evidenceRows = [
    ...EVIDENCE_ROWS,
    `实时解析 service=${serviceRow.service} provider=${serviceRow.provider} hash=${serviceRow.catalogHash}`,
    `实时解析 version=${serviceRow.version} placement=${serviceRow.placement} scopes=${serviceRow.scopes} protocol=${serviceRow.protocol} permissions=${serviceRow.permissions}`,
    `go list 默认构建=${defaultBuild.files.join(',')} 带标签构建=${taggedBuild.files.join(',')}`,
    `跨进程一致性=${JSON.stringify(second.rows) === JSON.stringify(rows)}`
  ]
  const checks = [
    { id: 'service-id', ok: serviceRow.service === EXPECTED_SERVICE_ID && specServiceID === adapterServiceID, detail: `ServiceID=${serviceRow.service}，spec 与适配器常量一致` },
    { id: 'contract-hash', ok: serviceRow.catalogHash === EXPECTED_CONTRACT_HASH && /^[0-9a-f]{64}$/.test(serviceRow.catalogHash ?? ''), detail: `ContractHash=${serviceRow.catalogHash}` },
    { id: 'hash-recompute', ok: stableRow.catalogHashEqualsRecomputed === 'true' && stableRow.scopeOrderIndependent === 'true', detail: '重算一致且 Scope 顺序无关' },
    { id: 'scope-placement', ok: serviceRow.scopes === EXPECTED_SCOPES && serviceRow.placement === EXPECTED_PLACEMENT, detail: `scopes=${serviceRow.scopes} placement=${serviceRow.placement}` },
    { id: 'permissions', ok: serviceRow.permissions === EXPECTED_PERMISSIONS, detail: `权限声明=${serviceRow.permissions}` },
    { id: 'adapter-tag', ok: adapterHead === '//go:build rsi_coreadapter', detail: `适配器首行=${adapterHead}` },
    { id: 'build-isolation', ok: !defaultBuild.files.includes(adapterName) && taggedBuild.files.includes(adapterName), detail: `默认构建=${defaultBuild.files.join(',')}` },
    { id: 'cross-process', ok: JSON.stringify(second.rows) === JSON.stringify(rows), detail: `两次独立进程行数 ${rows.length}/${second.rows.length}` }
  ]

  return {
    coverage: { services: 1, contractHashes: 1, scopes: 2, adapterTagged: 1, builtinDeclaration: 'Builtin' },
    sourceHash: sourceHash(root, [SPEC_FILE, ADAPTER_FILE, HASH_FILE, DESCRIPTOR_FILE]),
    command: `node scripts/rsi/b01-s02-contract.mjs && cd backend && go test -tags ${PROBE_TAG} -run ${PROBE_RUN} ./${PROBE_PACKAGE}（探针经 -overlay 注入，不落盘）`,
    checks,
    rows: evidenceRows,
    problems,
    isolationProof: '仅静态读取 spec/适配器/哈希实现源码，并在临时目录用 -overlay 注入探针包；未启动 Core、未读写 AmitiaData、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
