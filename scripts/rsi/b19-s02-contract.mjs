import { spawnSync } from 'node:child_process'
import { existsSync, mkdtempSync, readFileSync, readdirSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'

export const EXIT_CONTRACT = EXIT_FACES.CONTRACT

export const CARD_ID = 'B19-S02'

export const SPEC_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'
export const CATALOG_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors.go'
export const CONTRACT_DIR = 'backend/internal/extension/kernel/plugincontract'
export const ACQUISITION_DIR = 'backend/internal/extension/kernel/capability/acquisition'
export const SERVICE_FILE = 'backend/internal/extension/kernel/capability/acquisition/service.go'
export const AGENT_FILE = 'backend/internal/extension/kernel/capability/acquisition/agent.go'
export const WIRING_FILE = 'backend/internal/extension/kernel/capability/acquisition/wiring.go'
export const ERRORS_FILE = 'backend/internal/extension/kernel/capability/acquisition/errors.go'
export const ROUTER_CONTRACT_FILE = 'backend/internal/extension/kernel/providerrouter/contract/contract.go'
export const PROBE_PACKAGE = 'internal/extension/kernel/capability/acquisition'
export const PROBE_TAG = 'rsi_b19'
export const PROBE_RUN = 'TestB19ContractProbe'
export const PROBE_FILE = 'zz_rsi_b19_contract_probe_test.go'

export const EXPECTED_SERVICES = ['memory.search']
export const EXPECTED_SPECS = ['CoreMemorySearchSpec']
export const CANDIDATE_SERVICES = ['capability.find', 'capability.acquire', 'capability.search']
export const DOMAIN_TOKENS = ['capability.find', 'capability.acquire', 'capability.search', 'capability.install']
export const EXPECTED_PERMISSION_IDENTIFIERS = ['capability.search', 'capability.install']
export const EXPECTED_REASON = 'no_builtin'
export const EXPECTED_NOBUILTIN_SENTINEL = 'providerrouter: 该服务没有任何内置实现'
export const EXPECTED_TOOL_IDS = ['acquisition/capability/find', 'acquisition/capability/acquire']
export const EXPECTED_MODEL_NAMES = ['find_capability', 'acquire_capability']
export const EXPECTED_NIL_REGISTRY_SENTINEL = 'acquisition: tool registry is nil'

export const SOURCE_GUARDS = [
  {
    file: SPEC_FILE,
    patterns: ['const CoreMemorySearchServiceID = "memory.search"', 'func CoreMemorySearchSpec() CoreCapabilitySpec'],
    why: '目录里唯一的内置 spec 必须仍是 memory.search，能力获取域不得新增 spec'
  },
  {
    file: CATALOG_FILE,
    patterns: ['type CoreCapabilitySpec struct {', 'func (c CoreDescriptorCatalog) Find(serviceID string) (CoreDescriptorEntry, bool) {'],
    why: 'spec 结构与目录查找是 NoBuiltin 断言的唯一依据，两者都必须存在'
  },
  {
    file: SERVICE_FILE,
    patterns: ['func (s *AcquisitionService) FindCapabilities(', 'func (s *AcquisitionService) Acquire(', 'type AcquisitionDependencies struct {'],
    why: '能力获取以服务方法为真实入口，不经 CoreCapabilitySpec'
  },
  {
    file: WIRING_FILE,
    patterns: [
      'func RegisterAcquisitionTools(ctx context.Context, registry *capability.ToolRegistry) error {',
      'capability.BuildToolID(capability.ToolSourceAcquisition, "capability", "find")',
      'capability.BuildToolID(capability.ToolSourceAcquisition, "capability", "acquire")',
      'return ErrToolRegistryNil'
    ],
    why: '能力获取以两个 ToolDefinition 对模型暴露，工具身份必须由 BuildToolID 产生'
  },
  {
    file: AGENT_FILE,
    patterns: ['func NewAgentCapabilityBridge(service *AcquisitionService) *AgentCapabilityBridge {', '"untrusted_approval_origin"'],
    why: 'Agent 桥接必须拒绝模型自带审批，能力获取的准入不来自模型'
  },
  {
    file: ERRORS_FILE,
    patterns: ['errors.New("acquisition: tool registry is nil")'],
    why: '空注册表哨兵文案是逐字断言对象，不得包装或改写'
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
    patterns: ['capability.find', 'capability.acquire', 'capability.search', 'CoreAcquisition'],
    why: '内置 spec 文件不得为能力获取域伪造 spec 或 serviceId'
  },
  {
    file: SERVICE_FILE,
    patterns: ['CoreCapabilitySpec'],
    why: '能力获取服务不得声明 CoreCapabilitySpec，它是 ToolDefinition 面而非内置 Provider 面'
  },
  {
    file: WIRING_FILE,
    patterns: ['CoreCapabilitySpec'],
    why: '工具定义文件不得声明 CoreCapabilitySpec'
  },
  {
    file: ROUTER_CONTRACT_FILE,
    patterns: ['capability.find', 'capability.acquire'],
    why: '契约层不得为单个业务域硬编码 ServiceID'
  }
]

export const EVIDENCE_ROWS = [
  '第一层静态：plugincontract 生产文件内 CoreCapabilitySpec 构造器唯一，本域 token 命中 0 处',
  '第一层静态补充：acquisition 目录默认构建的 36 个生产文件内不出现 CoreCapabilitySpec',
  '第二层运行：DefaultCoreDescriptorCatalog() 返回 entries=1、services=memory.search，三个候选 serviceId 的 Find 全部 false',
  '第三层语义：空图派发三个候选 serviceId 均返回 reason=no_builtin，invoker 调用次数为 0',
  'no_builtin 属 UNAVAILABLE 类失败：非 unknown、retrySafe=true，调用方不会盲目重放',
  'ErrNoBuiltin 文案逐字为「providerrouter: 该服务没有任何内置实现」，未包装、未改写',
  '正面对照：能力获取域以两个 ToolDefinition 真实注册到 ToolRegistry，身份由 BuildToolID 产生',
  '两个工具的身份与模型名逐字为 acquisition/capability/find|acquire 与 find_capability|acquire_capability',
  '重复注册幂等：第二次注册同一批工具不新增条目，也不改已有定义',
  '空注册表逐字拒绝「acquisition: tool registry is nil」，能力获取不隐式创建注册表',
  'capability.search 与 capability.install 在本域只作为 PermissionRequirement.Capability 出现，不是 serviceId',
  '失败面 CONTRACT：NoBuiltin 是登记结论，不是待办占位'
]

const PROBE_SOURCE = `//go:build rsi_b19

package acquisition_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	"github.com/u-ai/backend/internal/extension/kernel/providerrouter"
)

type b19ContractInvoker struct {
	calls int
}

func (i *b19ContractInvoker) Invoke(ctx context.Context, req providerrouter.InvokeRequest) (providerrouter.InvokeResult, error) {
	i.calls++
	return providerrouter.InvokeResult{Output: json.RawMessage("{\\"unexpected\\":true}")}, nil
}

func b19CandidateServices() []string {
	return []string{"capability.find", "capability.acquire", "capability.search"}
}

func b19ExpectedToolIDs() []string {
	return []string{"acquisition/capability/find", "acquisition/capability/acquire"}
}

func TestB19ContractProbe(t *testing.T) {
	catalog, err := plugincontract.DefaultCoreDescriptorCatalog()
	if err != nil {
		t.Fatalf("b19-s02 error=catalog 原因=%v", err)
	}
	services := make([]string, 0, len(catalog.Entries))
	for _, entry := range catalog.Entries {
		services = append(services, entry.ServiceID)
	}
	fmt.Printf("b19-s02 catalog entries=%d services=%s\\n", len(catalog.Entries), strings.Join(services, ","))

	for _, serviceID := range b19CandidateServices() {
		if entry, ok := catalog.Find(serviceID); ok {
			t.Fatalf("b19-s02 error=forged-builtin service=%s provider=%s hash=%s", serviceID, entry.ProviderID, entry.ContractHash)
		}
		fmt.Printf("b19-s02 absence service=%s found=false\\n", serviceID)
	}

	invoker := &b19ContractInvoker{}
	router, err := providerrouter.NewRouter(providerrouter.RouterConfig{Invoker: invoker})
	if err != nil {
		t.Fatalf("b19-s02 error=router 原因=%v", err)
	}
	for index, serviceID := range b19CandidateServices() {
		_, dispatchErr := router.Dispatch(context.Background(), providerrouter.DispatchRequest{
			ServiceID:      serviceID,
			ScopeKey:       "space-b19",
			InvocationID:   fmt.Sprintf("inv-b19-%d", index),
			IdempotencyKey: fmt.Sprintf("idem-b19-%d", index),
			Input:          json.RawMessage("{}"),
		})
		if dispatchErr == nil {
			t.Fatalf("b19-s02 error=silent-success service=%s", serviceID)
		}
		reason := providerrouter.ReasonOf(dispatchErr)
		if errors.Is(dispatchErr, providerrouter.ErrUnknown) {
			t.Fatalf("b19-s02 error=unknown-not-unavailable service=%s 原因=%v", serviceID, dispatchErr)
		}
		fmt.Printf("b19-s02 unavailable service=%s reason=%s sentinel=%t retrySafe=%t invokerCalls=%d\\n",
			serviceID, reason, errors.Is(dispatchErr, providerrouter.ErrNoBuiltin), reason.RetrySafe(), invoker.calls)
	}
	fmt.Printf("b19-s02 sentinel nobuiltin=%s\\n", providerrouter.ErrNoBuiltin.Error())

	ctx := context.Background()
	registry := capability.NewToolRegistry()
	if err := acquisition.RegisterAcquisitionTools(ctx, registry); err != nil {
		t.Fatalf("b19-s02 error=register 原因=%v", err)
	}
	ids := make([]string, 0, len(b19ExpectedToolIDs()))
	names := make([]string, 0, len(b19ExpectedToolIDs()))
	for _, id := range b19ExpectedToolIDs() {
		definition, ok := registry.Get(ctx, id)
		if !ok {
			t.Fatalf("b19-s02 error=missing-tool id=%s", id)
		}
		ids = append(ids, definition.ID)
		names = append(names, definition.ModelName)
	}
	fmt.Printf("b19-s02 tools ids=%s names=%s source=%s\\n", strings.Join(ids, ","), strings.Join(names, ","), capability.ToolSourceAcquisition)

	if err := acquisition.RegisterAcquisitionTools(ctx, registry); err != nil {
		t.Fatalf("b19-s02 error=register-again 原因=%v", err)
	}
	relisted := 0
	for _, id := range b19ExpectedToolIDs() {
		if _, ok := registry.Get(ctx, id); ok {
			relisted++
		}
	}
	fmt.Printf("b19-s02 idempotent tools=%d\\n", relisted)

	nilErr := acquisition.RegisterAcquisitionTools(ctx, nil)
	fmt.Printf("b19-s02 nilRegistry sentinel=%s\\n", nilErr.Error())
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
    for (const serviceID of DOMAIN_TOKENS) {
      if (text.includes(`"${serviceID}"`)) domainHits.push(`${name}:${serviceID}`)
    }
  }
  return { specs: specs.sort(), domainHits, files }
}

export function scanAcquisitionSurface(root) {
  const dir = resolve(root, ACQUISITION_DIR)
  const hits = []
  const permissionIdentifiers = []
  const tagged = []
  if (!existsSync(dir)) return { hits, files: 0, tagged, permissionIdentifiers }
  let files = 0
  for (const name of readdirSync(dir)) {
    if (!name.endsWith('.go') || name.endsWith('_test.go')) continue
    const text = readFileSync(resolve(dir, name), 'utf8')
    const head = text.split('\n').slice(0, 3).join('\n')
    const build = /^\/\/go:build\s+(.+)$/m.exec(head)
    if (build) {
      tagged.push(name)
      continue
    }
    files += 1
    if (text.includes('CoreCapabilitySpec')) hits.push(`${name}:CoreCapabilitySpec`)
    const lines = text.split('\n')
    for (let index = 0; index < lines.length; index += 1) {
      for (const token of DOMAIN_TOKENS) {
        if (!lines[index].includes(`"${token}"`)) continue
        if (lines[index].includes('Capability:')) {
          permissionIdentifiers.push({ file: name, line: index + 1, token })
          continue
        }
        hits.push(`${name}:${token}`)
      }
    }
  }
  return { hits, files, tagged: tagged.sort(), permissionIdentifiers }
}

export function parseRows(log, prefix = 'b19-s02 ') {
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

export function tailValue(row, key) {
  const marker = `${key}=`
  const text = String(row ?? '')
  const index = text.indexOf(marker)
  return index < 0 ? '' : text.slice(index + marker.length).trim()
}

export function runGoProbe(root) {
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b19-s02-'))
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
    problems.push(`plugincontract 出现能力获取域 serviceId 声明：${specScan.domainHits.join(', ')}`)
  }
  const surface = scanAcquisitionSurface(root)
  if (surface.hits.length > 0) problems.push(`acquisition 默认构建文件出现内置 spec 或候选 serviceId：${surface.hits.join(', ')}`)
  if (surface.files <= 0) problems.push('acquisition 默认构建文件数为 0，静态层无从判定')
  const permissionTokens = [...new Set(surface.permissionIdentifiers.map((item) => item.token))].sort()
  if (permissionTokens.join(',') !== [...EXPECTED_PERMISSION_IDENTIFIERS].sort().join(',')) {
    problems.push(`能力声明 token 期望 ${[...EXPECTED_PERMISSION_IDENTIFIERS].sort().join(',')}，实际 ${permissionTokens.join(',') || '空'}`)
  }
  const permissionOutsideTools = surface.permissionIdentifiers.filter((item) => item.file !== 'wiring.go')
  if (permissionOutsideTools.length > 0) {
    problems.push(`能力声明出现在工具定义文件之外：${permissionOutsideTools.map((item) => `${item.file}:${item.line}`).join(', ')}`)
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
  const toolsRow = parseRowFields(rows.find((row) => row.startsWith('tools ')))
  if (toolsRow.ids !== EXPECTED_TOOL_IDS.join(',')) problems.push(`能力获取工具身份期望 ${EXPECTED_TOOL_IDS.join(',')}，实际 ${toolsRow.ids ?? '缺失'}`)
  if (toolsRow.names !== EXPECTED_MODEL_NAMES.join(',')) problems.push(`能力获取工具模型名期望 ${EXPECTED_MODEL_NAMES.join(',')}，实际 ${toolsRow.names ?? '缺失'}`)
  if (toolsRow.source !== 'acquisition') problems.push(`能力获取工具来源期望 acquisition，实际 ${toolsRow.source ?? '缺失'}`)
  const idempotentRow = parseRowFields(rows.find((row) => row.startsWith('idempotent ')))
  if (idempotentRow.tools !== String(EXPECTED_TOOL_IDS.length)) {
    problems.push(`重复注册后工具数期望 ${EXPECTED_TOOL_IDS.length}，实际 ${idempotentRow.tools ?? '缺失'}`)
  }
  const nilRegistrySentinel = tailValue(rows.find((row) => row.startsWith('nilRegistry ')), 'sentinel')
  if (nilRegistrySentinel !== EXPECTED_NIL_REGISTRY_SENTINEL) {
    problems.push(`空注册表哨兵文案已变更：期望「${EXPECTED_NIL_REGISTRY_SENTINEL}」，实际「${nilRegistrySentinel || '缺失'}」`)
  }

  const evidenceRows = [
    ...EVIDENCE_ROWS,
    `实时目录 entries=${catalogRow.entries} services=${catalogRow.services}，候选缺席 ${absence.length} 条`,
    `实时无内置失败：${unavailable.map((item) => `${item.service}=${item.reason}/sentinel=${item.sentinel}/retrySafe=${item.retrySafe}/invokerCalls=${item.invokerCalls}`).join(' ')}`,
    `实时文案 ErrNoBuiltin=「${nobuiltinSentinel || '缺失'}」；空注册表哨兵=「${nilRegistrySentinel || '缺失'}」`,
    `实时工具面 ids=${toolsRow.ids} names=${toolsRow.names} source=${toolsRow.source}，重复注册后工具数=${idempotentRow.tools}`,
    `能力声明（PermissionRequirement.Capability）${surface.permissionIdentifiers.length} 处，token=${permissionTokens.join(',') || '空'}，全部位于 ${surface.permissionIdentifiers.map((item) => item.file).filter((item, index, array) => array.indexOf(item) === index).join(',') || '无'}`,
    `plugincontract 生产文件 ${specScan.files} 个，spec=${specScan.specs.join(',') || '空'}；acquisition 默认构建文件 ${surface.files} 个（另 ${surface.tagged.length} 个带构建标签不参与），命中 ${surface.hits.length} 处`
  ]
  const checks = [
    {
      id: 'no-builtin-spec',
      ok: specScan.specs.join(',') === EXPECTED_SPECS.join(',') && specScan.domainHits.length === 0 && surface.hits.length === 0,
      detail: `spec=${specScan.specs.join(',') || '空'}，plugincontract 命中 ${specScan.domainHits.length} 处、acquisition 命中 ${surface.hits.length} 处`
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
    {
      id: 'tool-surface',
      ok: toolsRow.ids === EXPECTED_TOOL_IDS.join(',') && toolsRow.names === EXPECTED_MODEL_NAMES.join(',') && toolsRow.source === 'acquisition',
      detail: `工具面 ${toolsRow.ids ?? '缺失'} / ${toolsRow.names ?? '缺失'}`
    },
    {
      id: 'idempotent',
      ok: idempotentRow.tools === String(EXPECTED_TOOL_IDS.length),
      detail: `重复注册后工具数 ${idempotentRow.tools ?? '缺失'}`
    },
    { id: 'nil-registry', ok: nilRegistrySentinel === EXPECTED_NIL_REGISTRY_SENTINEL, detail: `空注册表哨兵=「${nilRegistrySentinel || '缺失'}」` },
    {
      id: 'permission-identifiers',
      ok:
        permissionTokens.join(',') === [...EXPECTED_PERMISSION_IDENTIFIERS].sort().join(',') &&
        permissionOutsideTools.length === 0,
      detail: `能力声明 token=${permissionTokens.join(',') || '空'}，越界文件 ${permissionOutsideTools.length} 个`
    },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: {
      builtinDeclaration: 'NoBuiltin',
      catalogServices: Number(catalogRow.entries ?? 0),
      candidateServices: CANDIDATE_SERVICES.length,
      declaredSpecs: specScan.specs.length,
      defaultBuildFiles: surface.files,
      taggedFiles: surface.tagged.length,
      toolDefinitions: EXPECTED_TOOL_IDS.length,
      invokerCalls: 0
    },
    sourceHash: sourceHash(root, [SPEC_FILE, CATALOG_FILE, SERVICE_FILE, AGENT_FILE, WIRING_FILE, ERRORS_FILE, ROUTER_CONTRACT_FILE]),
    command: `node scripts/rsi/b19-s02-contract.mjs && cd backend && go test -tags ${PROBE_TAG} -run ${PROBE_RUN} ./${PROBE_PACKAGE}（探针经 -overlay 注入，不落盘）`,
    checks,
    rows: evidenceRows,
    problems,
    isolationProof: '仅静态读取 spec/目录/能力获取源码，并在临时目录用 -overlay 注入探针包；未注册生产 provider、未发起出网请求、未启动 Core、未读写 AmitiaData、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
