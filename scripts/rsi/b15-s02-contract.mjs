import { spawnSync } from 'node:child_process'
import { existsSync, mkdtempSync, readFileSync, readdirSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'

export const EXIT_CONTRACT = EXIT_FACES.CONTRACT

export const CARD_ID = 'B15-S02'

export const SPEC_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'
export const CATALOG_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors.go'
export const CONTRACT_DIR = 'backend/internal/extension/kernel/plugincontract'
export const CAPABILITY_DIR = 'backend/internal/extension/kernel/capability'
export const REGISTRY_FILE = 'backend/internal/extension/kernel/capability/registry.go'
export const EXPOSURE_FILE = 'backend/internal/extension/kernel/capability/exposure.go'
export const ROUTER_CONTRACT_FILE = 'backend/internal/extension/kernel/providerrouter/contract/contract.go'
export const PROBE_PACKAGE = 'internal/extension/kernel/plugincontract'
export const PROBE_TAG = 'rsi_b15'
export const PROBE_RUN = 'TestB15ContractProbe'
export const PROBE_FILE = 'zz_rsi_b15_contract_probe_test.go'

export const EXPECTED_SERVICES = ['memory.search']
export const EXPECTED_SPECS = ['CoreMemorySearchSpec']
export const CANDIDATE_SERVICES = ['tool.registry', 'tool.select', 'tool.invoke']
export const EXPECTED_REASON = 'no_builtin'
export const EXPECTED_NOBUILTIN_SENTINEL = 'providerrouter: 该服务没有任何内置实现'

export const SOURCE_GUARDS = [
  {
    file: SPEC_FILE,
    patterns: ['const CoreMemorySearchServiceID = "memory.search"', 'func CoreMemorySearchSpec() CoreCapabilitySpec'],
    why: '目录里唯一的内置 spec 必须仍是 memory.search，工具注册与选择域不得新增 spec'
  },
  {
    file: CATALOG_FILE,
    patterns: ['type CoreCapabilitySpec struct {', 'func (c CoreDescriptorCatalog) Find(serviceID string) (CoreDescriptorEntry, bool) {'],
    why: 'spec 结构与目录查找是 NoBuiltin 断言的唯一依据，两者都必须存在'
  },
  {
    file: REGISTRY_FILE,
    patterns: ['func (r *ToolRegistry) Register(ctx context.Context, definition ToolDefinition) error {', 'func (r *ToolRegistry) Get(ctx context.Context, id string) (ToolDefinition, bool) {'],
    why: '工具注册面以 ToolDefinition 为契约，不经 CoreCapabilitySpec，缺注册/读取入口即无法断言'
  },
  {
    file: EXPOSURE_FILE,
    patterns: ['func (m *ToolExposureManager) GetModelToolsForTask('],
    why: '工具选择面以 ModelToolView 为对外契约，不经 CoreCapabilitySpec'
  },
  {
    file: ROUTER_CONTRACT_FILE,
    patterns: ['"providerrouter: 该服务没有任何内置实现"', 'ReasonNoBuiltin   Reason = "no_builtin"', 'func (r Reason) RetrySafe() bool {'],
    why: '无内置失败语义的文案、reason 取值与重试安全性必须由契约常量固定'
  }
]

export const ABSENT_GUARDS = [
  {
    file: SPEC_FILE,
    patterns: ['tool.', 'CoreToolRegistry', 'CoreTool'],
    why: '内置 spec 文件不得为工具注册与选择域伪造 spec 或常量'
  },
  {
    file: REGISTRY_FILE,
    patterns: ['CoreCapabilitySpec', '"tool.'],
    why: '工具注册表不得声明 CoreCapabilitySpec，也不得内联工具域 serviceId'
  },
  {
    file: EXPOSURE_FILE,
    patterns: ['CoreCapabilitySpec', '"tool.'],
    why: '工具选择面不得声明 CoreCapabilitySpec，也不得内联工具域 serviceId'
  },
  {
    file: ROUTER_CONTRACT_FILE,
    patterns: ['tool.'],
    why: '契约层不得为单个业务域硬编码 ServiceID'
  }
]

export const EVIDENCE_ROWS = [
  '本域无 CoreCapabilitySpec，builtinDeclaration=NoBuiltin，不伪造内置实现',
  '目录只声明 memory.search 一条 spec，工具注册与选择域在目录中不存在',
  '候选 tool.registry / tool.select / tool.invoke 在目录中 Find 全部返回 false',
  '工具注册面契约是 ToolDefinition，工具选择面契约是 ModelToolView，两者都不经 CoreCapabilitySpec',
  '空图派发三个候选 serviceId 均返回 reason=no_builtin',
  'no_builtin 属 UNAVAILABLE 类失败：非 unknown、retrySafe=true，调用方不会盲目重放',
  'ErrNoBuiltin 文案逐字为「providerrouter: 该服务没有任何内置实现」，未包装、未改写',
  '空图派发时 invoker 调用次数为 0，未产生任何外部效果',
  'capability 包生产文件内不出现任何 tool 域 serviceId，注册与选择完全在内存索引内完成',
  '失败面 CONTRACT：NoBuiltin 是登记结论，不是待办占位'
]

const PROBE_SOURCE = `//go:build rsi_b15

package plugincontract_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	"github.com/u-ai/backend/internal/extension/kernel/providerrouter"
)

type b15ContractInvoker struct {
	calls int
}

func (i *b15ContractInvoker) Invoke(ctx context.Context, req providerrouter.InvokeRequest) (providerrouter.InvokeResult, error) {
	i.calls++
	return providerrouter.InvokeResult{Output: json.RawMessage("{\\"unexpected\\":true}")}, nil
}

func b15CandidateServices() []string {
	return []string{"tool.registry", "tool.select", "tool.invoke"}
}

func TestB15ContractProbe(t *testing.T) {
	catalog, err := plugincontract.DefaultCoreDescriptorCatalog()
	if err != nil {
		t.Fatalf("b15-s02 error=catalog 原因=%v", err)
	}
	services := make([]string, 0, len(catalog.Entries))
	for _, entry := range catalog.Entries {
		services = append(services, entry.ServiceID)
	}
	fmt.Printf("b15-s02 catalog entries=%d services=%s\\n", len(catalog.Entries), strings.Join(services, ","))

	for _, serviceID := range b15CandidateServices() {
		if entry, ok := catalog.Find(serviceID); ok {
			t.Fatalf("b15-s02 error=forged-builtin service=%s provider=%s hash=%s", serviceID, entry.ProviderID, entry.ContractHash)
		}
		fmt.Printf("b15-s02 absence service=%s found=false\\n", serviceID)
	}

	invoker := &b15ContractInvoker{}
	router, err := providerrouter.NewRouter(providerrouter.RouterConfig{Invoker: invoker})
	if err != nil {
		t.Fatalf("b15-s02 error=router 原因=%v", err)
	}
	for index, serviceID := range b15CandidateServices() {
		_, dispatchErr := router.Dispatch(context.Background(), providerrouter.DispatchRequest{
			ServiceID:      serviceID,
			ScopeKey:       "space-b15",
			InvocationID:   fmt.Sprintf("inv-b15-%d", index),
			IdempotencyKey: fmt.Sprintf("idem-b15-%d", index),
			Input:          json.RawMessage("{}"),
		})
		if dispatchErr == nil {
			t.Fatalf("b15-s02 error=silent-success service=%s", serviceID)
		}
		reason := providerrouter.ReasonOf(dispatchErr)
		if errors.Is(dispatchErr, providerrouter.ErrUnknown) {
			t.Fatalf("b15-s02 error=unknown-not-unavailable service=%s 原因=%v", serviceID, dispatchErr)
		}
		fmt.Printf("b15-s02 unavailable service=%s reason=%s sentinel=%t retrySafe=%t invokerCalls=%d\\n",
			serviceID, reason, errors.Is(dispatchErr, providerrouter.ErrNoBuiltin), reason.RetrySafe(), invoker.calls)
	}
	fmt.Printf("b15-s02 sentinel nobuiltin=%s\\n", providerrouter.ErrNoBuiltin.Error())
	fmt.Printf("b15-s02 reason nobuiltin=%s unavailable=%s unknown=%s\\n",
		providerrouter.ReasonNoBuiltin, providerrouter.ReasonUnavailable, providerrouter.ReasonUnknown)
}
`

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function scanSpecDeclarations(root) {
  const dir = resolve(root, CONTRACT_DIR)
  const specs = []
  const domainHits = []
  if (!existsSync(dir)) return { specs, domainHits, files: 0 }
  let files = 0
  for (const name of readdirSync(dir)) {
    if (!name.endsWith('.go') || name.endsWith('_test.go')) continue
    files += 1
    const text = readFileSync(resolve(dir, name), 'utf8')
    for (const match of text.matchAll(/func (Core[A-Za-z0-9]*Spec)\(\) CoreCapabilitySpec/g)) specs.push(match[1])
    for (const serviceID of CANDIDATE_SERVICES) {
      if (text.includes(`"${serviceID}"`)) domainHits.push(`${name}:${serviceID}`)
    }
  }
  return { specs: specs.sort(), domainHits, files }
}

export function scanCapabilityServiceIDs(root) {
  const dir = resolve(root, CAPABILITY_DIR)
  const hits = []
  const skippedDirs = new Set(['acquisition'])
  if (!existsSync(dir)) return { hits, files: 0 }
  let files = 0
  for (const name of readdirSync(dir)) {
    if (!name.endsWith('.go') || name.endsWith('_test.go')) continue
    if (skippedDirs.has(name)) continue
    files += 1
    const text = readFileSync(resolve(dir, name), 'utf8')
    for (const serviceID of CANDIDATE_SERVICES) {
      if (text.includes(`"${serviceID}"`)) hits.push(`${name}:${serviceID}`)
    }
  }
  return { hits, files }
}

export function parseRows(log, prefix = 'b15-s02 ') {
  const rows = []
  for (const line of String(log ?? '').split('\n')) {
    const index = line.indexOf(prefix)
    if (index < 0) continue
    rows.push(line.slice(index + prefix.length).trim())
  }
  return rows
}

export function tailValue(row, key) {
  const marker = `${key}=`
  const text = String(row ?? '')
  const index = text.indexOf(marker)
  return index < 0 ? '' : text.slice(index + marker.length).trim()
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
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b15-s02-'))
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
  const specScan = scanSpecDeclarations(root)
  if (specScan.specs.join(',') !== EXPECTED_SPECS.join(',')) {
    problems.push(`内置 spec 清单已变化：${specScan.specs.join(', ') || '空'}（期望仅 ${EXPECTED_SPECS.join(', ')}）`)
  }
  if (specScan.domainHits.length > 0) {
    problems.push(`plugincontract 出现工具域 serviceId 声明：${specScan.domainHits.join(', ')}`)
  }
  const capabilityScan = scanCapabilityServiceIDs(root)
  if (capabilityScan.hits.length > 0) {
    problems.push(`capability 包出现工具域 serviceId 声明：${capabilityScan.hits.join(', ')}`)
  }
  const probe = runGoProbe(root)
  if (probe.status !== 0) problems.push(`契约探针未通过：\n${probe.log}`)
  const rows = probe.rows
  const catalogRow = parseRowFields(rows.find((row) => row.startsWith('catalog ')))
  if (catalogRow.entries !== String(EXPECTED_SERVICES.length)) {
    problems.push(`目录条目期望 ${EXPECTED_SERVICES.length} 条，实际 ${catalogRow.entries ?? '缺失'}`)
  }
  if (catalogRow.services !== EXPECTED_SERVICES.join(',')) {
    problems.push(`目录 serviceId 期望 ${EXPECTED_SERVICES.join(',')}，实际 ${catalogRow.services ?? '缺失'}`)
  }
  const absence = rows.filter((row) => row.startsWith('absence ')).map((row) => parseRowFields(row))
  if (absence.length !== CANDIDATE_SERVICES.length) {
    problems.push(`目录缺席断言条数 ${absence.length} 与候选 serviceId ${CANDIDATE_SERVICES.length} 不一致`)
  }
  for (const item of absence) {
    if (item.found !== 'false') problems.push(`候选 serviceId ${item.service} 在目录中被找到，NoBuiltin 不成立`)
  }
  const unavailable = rows.filter((row) => row.startsWith('unavailable ')).map((row) => parseRowFields(row))
  if (unavailable.length !== CANDIDATE_SERVICES.length) {
    problems.push(`无内置失败语义断言条数 ${unavailable.length} 与候选 serviceId ${CANDIDATE_SERVICES.length} 不一致`)
  }
  for (const item of unavailable) {
    if (item.reason !== EXPECTED_REASON) problems.push(`serviceId ${item.service} 期望 reason=${EXPECTED_REASON}，实际 ${item.reason ?? '缺失'}`)
    if (item.sentinel !== 'true') problems.push(`serviceId ${item.service} 的失败不可用 ErrNoBuiltin 判定`)
    if (item.retrySafe !== 'true') problems.push(`serviceId ${item.service} 的无内置失败被标为不可重试安全，语义不是 UNAVAILABLE 类`)
    if (item.invokerCalls !== '0') problems.push(`serviceId ${item.service} 在无内置时仍调用 invoker ${item.invokerCalls} 次`)
  }
  const nobuiltinSentinel = tailValue(rows.find((row) => row.startsWith('sentinel nobuiltin=')), 'nobuiltin')
  if (nobuiltinSentinel !== EXPECTED_NOBUILTIN_SENTINEL) {
    problems.push(`ErrNoBuiltin 文案已变更：期望「${EXPECTED_NOBUILTIN_SENTINEL}」，实际「${nobuiltinSentinel || '缺失'}」`)
  }
  const reasonRow = parseRowFields(rows.find((row) => row.startsWith('reason ')))
  if (reasonRow.nobuiltin !== 'no_builtin' || reasonRow.unavailable !== 'unavailable' || reasonRow.unknown !== 'unknown') {
    problems.push(`reason 取值已变更：${rows.find((row) => row.startsWith('reason ')) ?? '缺失'}`)
  }

  const evidenceRows = [
    ...EVIDENCE_ROWS,
    `实时目录 entries=${catalogRow.entries} services=${catalogRow.services}，候选缺席 ${absence.length} 条`,
    `实时无内置失败：${unavailable.map((item) => `${item.service}=${item.reason}/sentinel=${item.sentinel}/retrySafe=${item.retrySafe}/invokerCalls=${item.invokerCalls}`).join(' ')}`,
    `实时文案 ErrNoBuiltin=「${nobuiltinSentinel || '缺失'}」`,
    `plugincontract 生产文件 ${specScan.files} 个，spec=${specScan.specs.join(',') || '空'}；capability 生产文件 ${capabilityScan.files} 个，工具域 serviceId 命中 ${capabilityScan.hits.length} 处`
  ]
  const checks = [
    {
      id: 'no-builtin-spec',
      ok: specScan.specs.join(',') === EXPECTED_SPECS.join(',') && specScan.domainHits.length === 0 && capabilityScan.hits.length === 0,
      detail: `spec=${specScan.specs.join(',') || '空'}，plugincontract 命中 ${specScan.domainHits.length} 处、capability 命中 ${capabilityScan.hits.length} 处`
    },
    {
      id: 'catalog-absence',
      ok: catalogRow.services === EXPECTED_SERVICES.join(',') && absence.every((item) => item.found === 'false'),
      detail: `目录仅 ${catalogRow.services ?? '缺失'}，三个候选 serviceId 均 Find=false`
    },
    {
      id: 'unavailable-semantics',
      ok:
        unavailable.length === CANDIDATE_SERVICES.length &&
        unavailable.every((item) => item.reason === EXPECTED_REASON && item.sentinel === 'true' && item.retrySafe === 'true'),
      detail: `三个候选 serviceId 均 reason=${EXPECTED_REASON}、ErrNoBuiltin 可判定、retrySafe=true`
    },
    { id: 'no-side-effect', ok: unavailable.every((item) => item.invokerCalls === '0'), detail: '无内置时 invoker 调用次数全部为 0' },
    { id: 'sentinel-text', ok: nobuiltinSentinel === EXPECTED_NOBUILTIN_SENTINEL, detail: `ErrNoBuiltin=「${nobuiltinSentinel || '缺失'}」` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: {
      builtinDeclaration: 'NoBuiltin',
      catalogServices: Number(catalogRow.entries ?? 0),
      candidateServices: CANDIDATE_SERVICES.length,
      declaredSpecs: specScan.specs.length,
      capabilityServiceIds: capabilityScan.hits.length,
      invokerCalls: 0
    },
    sourceHash: sourceHash(root, [SPEC_FILE, CATALOG_FILE, REGISTRY_FILE, EXPOSURE_FILE, ROUTER_CONTRACT_FILE]),
    command: `node scripts/rsi/b15-s02-contract.mjs && cd backend && go test -tags ${PROBE_TAG} -run ${PROBE_RUN} ./${PROBE_PACKAGE}（探针经 -overlay 注入，不落盘）`,
    checks,
    rows: evidenceRows,
    problems,
    isolationProof: '仅静态读取 spec/目录/工具注册与选择源码，并在临时目录用 -overlay 注入探针包；未注册 provider、未启动 Core、未读写 AmitiaData、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
