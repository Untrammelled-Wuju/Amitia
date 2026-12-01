import { spawnSync } from 'node:child_process'
import { existsSync, mkdtempSync, readFileSync, readdirSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'

export const EXIT_CONTRACT = EXIT_FACES.CONTRACT

export const CARD_ID = 'B31-S02'

export const CONTRACT_DIR = 'backend/internal/extension/kernel/plugincontract'
export const SPEC_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'
export const DESCRIPTOR_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors.go'
export const ROUTER_FILE = 'backend/internal/extension/kernel/providerrouter/router.go'
export const DISPATCHER_FILE = 'backend/internal/extension/kernel/providerrouter/dispatcher.go'
export const IMAGE_SERVICE = 'backend/internal/imagegen/service.go'
export const IMAGE_ROUTER = 'backend/internal/imagegen/router.go'
export const PROVIDER_API = 'backend/internal/imageprovider/provider.go'
export const PROBE_PACKAGE = 'internal/extension/kernel/plugincontract'
export const PROBE_TAG = 'rsi_b31'
export const PROBE_RUN = 'TestB31ContractProbe'
export const PROBE_FILE = 'zz_rsi_b31_contract_probe_test.go'

export const DOMAIN_SERVICE_ID = 'image.generate'
export const DOMAIN_OUTPUT_MARKER = 'image-frame-ready'
export const EXISTING_SERVICE_IDS = ['memory.search']
export const EXPECTED_SPEC_FUNCTIONS = 1
export const EXPECTED_SPEC_LITERALS = 2

export const EXPECTED_FAILURE = {
  reason: 'no_builtin',
  code: 'not_available',
  category: 'availability',
  family: 'unavailable',
  retryable: 'true'
}

export const EXPECTED_DISTINCT = {
  noBuiltinFamily: 'unavailable',
  unavailableFamily: 'unavailable',
  sameReason: 'false',
  unknownFamily: 'unknown'
}

export const EXPECTED_GRAPH_ISSUE = 'required_service_unavailable'

export const SOURCE_GUARDS = [
  {
    file: SPEC_FILE,
    patterns: [
      'func CoreMemorySearchSpec() CoreCapabilitySpec {',
      'func DefaultCoreDescriptorCatalog() (CoreDescriptorCatalog, error) {',
      'return BuildCoreDescriptorCatalog([]CoreCapabilitySpec{CoreMemorySearchSpec()})'
    ],
    why: '内置契约目录只有一条 CoreCapabilitySpec，B31 不在其中，这正是 NoBuiltin 的事实依据'
  },
  {
    file: IMAGE_SERVICE,
    patterns: [
      'type Service interface {',
      'func NewService(repo Repository, registry *imageprovider.Registry) Service {',
      'func redactConfigForResponse(cfg *ImageGenConfig) {'
    ],
    why: 'B31 的真实业务入口与凭据抹除点必须存在，否则 NoBuiltin 声明对应的域不存在'
  },
  {
    file: IMAGE_ROUTER,
    patterns: ['func RegisterImageGenRouter(r *gin.RouterGroup, svc Service) {'],
    why: '生图的对外面必须存在真实 gin 路由，NoBuiltin 只针对 Core 内置契约而非对外路由'
  },
  {
    file: PROVIDER_API,
    patterns: ['type ImageGenerationProvider interface {', 'func (r *Registry) Select(apiType, apiKey string) (string, ImageGenerationProvider, bool) {'],
    why: '无内置时唯一的候选来源是 imageprovider 注册表，其解析入口必须存在'
  },
  {
    file: ROUTER_FILE,
    patterns: ['Reason:    ReasonNoBuiltin,', 'func (r *Router) Dispatch(ctx context.Context, req DispatchRequest) (DispatchResult, error)'],
    why: '无内置必须在派发面显式返回 no_builtin，而不是静默回落到旧实现'
  },
  {
    file: DISPATCHER_FILE,
    patterns: ['case ReasonNoBuiltin:\n\t\treturn capability.ErrorCodeNotAvailable'],
    why: '无内置必须映射为 not_available 错误码，这是 UNAVAILABLE 语义的唯一出处'
  }
]

export const ABSENT_GUARDS = [
  {
    file: SPEC_FILE,
    patterns: ['"image.generate"', '"imagegen.generate"', '"imagegen."', 'CoreImage'],
    why: '不得为 B31 伪造内置 spec，NoBuiltin 声明必须保持真实'
  },
  {
    file: DESCRIPTOR_FILE,
    patterns: ['"image.generate"', '"imagegen."'],
    why: '通用契约构造器不得为 B31 特判硬编码 ServiceID'
  },
  {
    file: IMAGE_SERVICE,
    patterns: ['net/http', '"image.generate"'],
    why: '配置服务不得自带 HTTP 客户端，也不得出现伪造的内置服务标识'
  },
  {
    file: PROVIDER_API,
    patterns: ['net/http', '"image.generate"'],
    why: 'Provider 抽象层不得自带 HTTP 客户端，也不得出现伪造的内置服务标识'
  }
]

export const EVIDENCE_ROWS = [
  'B31 在契约目录中的声明为 NoBuiltin，不伪造内置实现',
  'DefaultCoreDescriptorCatalog 只有 memory.search 一条 CoreCapabilitySpec',
  '契约目录中不存在任何 image.generate 前缀的 ServiceID 或 descriptor',
  'contract 目录全量扫描：无 image 命名文件、无 image ServiceID 字面量',
  'core_descriptors_builtin.go 中 spec 构造器恰好 1 个、CoreCapabilitySpec 字面量恰好 2 处（构造器返回体 + 目录切片）',
  '无内置时 providerrouter 返回 no_builtin，不属于 UNAVAILABLE 之外的语义',
  '无内置的失败在派发面上映射为 not_available / availability，即 UNAVAILABLE',
  '无内置时 invoker 调用次数为 0，下层派发器回落次数为 0，不会误发任何生图云请求',
  '服务图层面缺提供者时给出 required_service_unavailable，与派发面语义一致',
  'no_builtin 与 unavailable 可区分但同属不可用家族，unknown 单独成族'
]

const PROBE_SOURCE = `//go:build rsi_b31

package plugincontract_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	"github.com/u-ai/backend/internal/extension/kernel/providerrouter"
)

type b31Invoker struct{ calls int }

func (i *b31Invoker) Invoke(ctx context.Context, req providerrouter.InvokeRequest) (providerrouter.InvokeResult, error) {
	i.calls++
	return providerrouter.InvokeResult{Output: json.RawMessage("{\\"images\\":[]}")}, nil
}

type b31Next struct{ calls int }

func (n *b31Next) Dispatch(ctx context.Context, tool capability.ToolDefinition, inv capability.ToolInvocationContext, input json.RawMessage) capability.UnifiedToolResult {
	n.calls++
	return capability.UnifiedToolResult{InvocationID: inv.InvocationID, ToolID: tool.ID, Status: capability.ToolResultStatusSuccess}
}

func (n *b31Next) DispatchStream(ctx context.Context, tool capability.ToolDefinition, inv capability.ToolInvocationContext, input json.RawMessage, emitter capability.ToolStreamEmitter) (capability.UnifiedToolResult, bool) {
	n.calls++
	return capability.UnifiedToolResult{InvocationID: inv.InvocationID, ToolID: tool.ID, Status: capability.ToolResultStatusSuccess}, false
}

func b31Family(reason providerrouter.Reason) string {
	switch reason {
	case providerrouter.ReasonNoBuiltin, providerrouter.ReasonUnavailable:
		return "unavailable"
	case providerrouter.ReasonUnknown:
		return "unknown"
	case providerrouter.ReasonRejected:
		return "rejected"
	}
	return "none"
}

func TestB31ContractProbe(t *testing.T) {
	ctx := context.Background()
	catalog, err := plugincontract.DefaultCoreDescriptorCatalog()
	if err != nil {
		t.Fatalf("b31-s02 error=catalog 原因=%v", err)
	}
	services := make([]string, 0, len(catalog.Entries))
	domainSpec := false
	for _, entry := range catalog.Entries {
		services = append(services, entry.ServiceID)
		if strings.HasPrefix(entry.ServiceID, "image.") || entry.ServiceID == "imagegen" {
			domainSpec = true
		}
	}
	_, descriptorFound := catalog.Find("image.generate")
	fmt.Printf("b31-s02 catalog count=%d services=%s hasDomainSpec=%t hasDomainDescriptor=%t\\n",
		len(catalog.Entries), strings.Join(services, ","), domainSpec, descriptorFound)

	invoker := &b31Invoker{}
	router, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		Invoker:    invoker,
		NewTraceID: func() string { return "trace-b31-s02" },
		Now:        func() time.Time { return time.Unix(1764547200, 0).UTC() },
	})
	if err != nil {
		t.Fatalf("b31-s02 error=router 原因=%v", err)
	}
	tool := capability.ToolDefinition{ID: "image.generate.test", Metadata: map[string]any{"serviceId": "image.generate"}}
	inv := capability.ToolInvocationContext{InvocationID: "inv-b31-s02", SpaceID: "space-b31", SessionID: "sess-b31", IdempotencyKey: "idem-b31-s02"}
	next := &b31Next{}
	result := providerrouter.NewServiceFirstDispatcher(next, router).Dispatch(ctx, tool, inv, json.RawMessage("{\\"prompt\\":\\"林间小屋\\",\\"width\\":1024,\\"height\\":1024}"))
	code := ""
	category := ""
	retryable := false
	if result.Error != nil {
		code = result.Error.Code
		category = string(result.Error.Category)
		retryable = result.Error.Retryable
	}
	fmt.Printf("b31-s02 failure reason=%s code=%s category=%s family=%s retryable=%t invokerCalls=%d nextCalls=%d status=%s\\n",
		string(providerrouter.ReasonOf(result.Error)), code, category, b31Family(providerrouter.ReasonOf(result.Error)), retryable, invoker.calls, next.calls, string(result.Status))

	fmt.Printf("b31-s02 distinct noBuiltinFamily=%s unavailableFamily=%s sameReason=%t unknownFamily=%s\\n",
		b31Family(providerrouter.ReasonNoBuiltin), b31Family(providerrouter.ReasonUnavailable), providerrouter.ReasonNoBuiltin == providerrouter.ReasonUnavailable, b31Family(providerrouter.ReasonUnknown))

	resolution := plugincontract.ServiceGraphResolver{}.Resolve(plugincontract.ServiceGraphRequest{
		Consumers: []plugincontract.ServiceConsumer{{
			Module:       plugincontract.ModuleRef{PluginID: "com.example.dsh", ModuleID: "imagegen"},
			Requirements: []plugincontract.ServiceRequirement{{ServiceID: "image.generate", VersionRange: "^1.0.0"}},
		}},
	})
	issueCode := ""
	if len(resolution.Issues) > 0 {
		issueCode = resolution.Issues[0].Code
	}
	fmt.Printf("b31-s02 graph issue=%s issues=%d valid=%t\\n", issueCode, len(resolution.Issues), resolution.Valid())

	fmt.Printf("b31-s02 codeMap code=%s category=%s\\n", capability.ErrorCodeNotAvailable, string(capability.ErrorCategoryForCode(capability.ErrorCodeNotAvailable)))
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

export function listContractFiles(root) {
  const absolute = resolve(root, CONTRACT_DIR)
  if (!existsSync(absolute)) return []
  return readdirSync(absolute, { withFileTypes: true })
    .filter((item) => item.isFile() && item.name.endsWith('.go') && !item.name.endsWith('_test.go'))
    .map((item) => item.name)
    .sort()
}

export function scanDomainSpec(root) {
  const files = listContractFiles(root)
  const hits = []
  for (const name of files) {
    const text = readFileSync(resolve(root, CONTRACT_DIR, name), 'utf8')
    if (text.includes('"image.') || text.includes('CoreImage')) hits.push(name)
  }
  const specText = existsSync(resolve(root, SPEC_FILE)) ? readFileSync(resolve(root, SPEC_FILE), 'utf8') : ''
  const specFunctions = (specText.match(/func Core[A-Za-z]*Spec\(\) CoreCapabilitySpec \{/g) ?? []).length
  const specLiterals = (specText.match(/CoreCapabilitySpec\{/g) ?? []).length
  return { files, hits, specFunctions, specLiterals }
}

export function parseRows(log, prefix = 'b31-s02 ') {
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
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b31-s02-'))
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

  const scan = scanDomainSpec(root)
  if (scan.hits.length > 0) problems.push(`契约目录出现 B31 相关 spec 痕迹：${scan.hits.join(', ')}`)
  if (scan.specFunctions !== EXPECTED_SPEC_FUNCTIONS) {
    problems.push(`core_descriptors_builtin.go 的 spec 构造器期望 ${EXPECTED_SPEC_FUNCTIONS} 个，实际 ${scan.specFunctions}`)
  }
  if (scan.specLiterals !== EXPECTED_SPEC_LITERALS) {
    problems.push(`core_descriptors_builtin.go 的 CoreCapabilitySpec 字面量期望 ${EXPECTED_SPEC_LITERALS} 处，实际 ${scan.specLiterals}`)
  }

  const probe = runGoProbe(root)
  if (probe.status !== 0) problems.push(`契约探针未通过：\n${probe.log}`)
  if (probe.leftBehind) problems.push(`探针文件遗留到 backend 目录：${PROBE_FILE}`)
  const catalog = parseRowFields(probe.rows.find((row) => row.startsWith('catalog ')))
  const failure = parseRowFields(probe.rows.find((row) => row.startsWith('failure ')))
  const distinct = parseRowFields(probe.rows.find((row) => row.startsWith('distinct ')))
  const graph = parseRowFields(probe.rows.find((row) => row.startsWith('graph ')))
  const codeMap = parseRowFields(probe.rows.find((row) => row.startsWith('codeMap ')))

  const catalogServices = String(catalog.services ?? '').split(',').filter(Boolean)
  if (catalog.count !== String(EXISTING_SERVICE_IDS.length)) {
    problems.push(`契约目录条目数期望 ${EXISTING_SERVICE_IDS.length}，实际 ${catalog.count ?? '缺失'}`)
  }
  for (const service of EXISTING_SERVICE_IDS) {
    if (!catalogServices.includes(service)) problems.push(`契约目录缺少既有服务 ${service}`)
  }
  if (catalog.hasDomainSpec !== 'false') problems.push('契约目录仍存在 image 前缀 ServiceID，NoBuiltin 声明不成立')
  if (catalog.hasDomainDescriptor !== 'false') problems.push(`契约目录 Find(${DOMAIN_SERVICE_ID}) 有命中，NoBuiltin 声明不成立`)

  if (failure.reason !== EXPECTED_FAILURE.reason) problems.push(`无内置失败语义期望 reason=${EXPECTED_FAILURE.reason}，实际 ${failure.reason ?? '缺失'}`)
  if (failure.code !== EXPECTED_FAILURE.code) problems.push(`无内置失败错误码期望 ${EXPECTED_FAILURE.code}，实际 ${failure.code ?? '缺失'}`)
  if (failure.category !== EXPECTED_FAILURE.category) problems.push(`无内置失败分类期望 ${EXPECTED_FAILURE.category}（即 UNAVAILABLE），实际 ${failure.category ?? '缺失'}`)
  if (failure.family !== EXPECTED_FAILURE.family) problems.push(`无内置失败家族期望 ${EXPECTED_FAILURE.family}，实际 ${failure.family ?? '缺失'}`)
  if (failure.retryable !== EXPECTED_FAILURE.retryable) problems.push(`无内置失败可重试标记期望 ${EXPECTED_FAILURE.retryable}，实际 ${failure.retryable ?? '缺失'}`)
  if (failure.invokerCalls !== '0') problems.push(`无内置时 invoker 调用次数必须为 0，实际 ${failure.invokerCalls ?? '缺失'}`)
  if (failure.nextCalls !== '0') problems.push(`无内置时不得回落到旧直连派发器，实际 nextCalls=${failure.nextCalls ?? '缺失'}`)
  if (failure.status !== 'failed') problems.push(`无内置时派发结果状态必须为 failed，实际 ${failure.status ?? '缺失'}`)

  for (const [key, expected] of Object.entries(EXPECTED_DISTINCT)) {
    if (distinct[key] !== expected) problems.push(`失败语义分族 ${key} 期望 ${expected}，实际 ${distinct[key] ?? '缺失'}`)
  }
  if (graph.issue !== EXPECTED_GRAPH_ISSUE) problems.push(`服务图缺提供者时期望 ${EXPECTED_GRAPH_ISSUE}，实际 ${graph.issue ?? '缺失'}`)
  if (graph.valid !== 'false') problems.push('服务图缺提供者时不应判为有效')
  if (codeMap.code !== EXPECTED_FAILURE.code || codeMap.category !== EXPECTED_FAILURE.category) {
    problems.push(`错误码 ${codeMap.code ?? '缺失'} 到分类 ${codeMap.category ?? '缺失'} 的映射不符 not_available→availability`)
  }

  const probeTokens = probeNetworkTokens()
  const scriptTokens = scriptNetworkTokens()
  if (probeTokens.length > 0) problems.push(`探针源码出现网络调用符号：${probeTokens.join(', ')}`)
  if (scriptTokens.length > 0) problems.push(`脚本源码出现网络调用符号：${scriptTokens.join(', ')}`)

  const evidenceRows = [
    ...EVIDENCE_ROWS,
    `实时解析 catalog count=${catalog.count} services=${catalog.services} hasDomainSpec=${catalog.hasDomainSpec} hasDomainDescriptor=${catalog.hasDomainDescriptor}`,
    `实时解析 failure reason=${failure.reason} code=${failure.code} category=${failure.category} retryable=${failure.retryable} invokerCalls=${failure.invokerCalls} nextCalls=${failure.nextCalls}`,
    `contract 目录扫描：文件 ${scan.files.length} 个，image 域痕迹 ${scan.hits.length} 处，spec 构造器 ${scan.specFunctions} 个，CoreCapabilitySpec 字面量 ${scan.specLiterals} 处（构造器返回体 1 处 + 目录切片 1 处）`,
    `服务图缺提供者 issue=${graph.issue} valid=${graph.valid}`,
    `无网络副作用证明：探针源码网络符号 ${probeTokens.length} 处、脚本源码网络符号 ${scriptTokens.length} 处，invoker 与下层派发器均为内存 fake，无内置时 invokerCalls=${failure.invokerCalls} 即 UNAVAILABLE 而非误发请求`
  ]
  const checks = [
    { id: 'no-domain-spec', ok: catalog.hasDomainSpec === 'false' && scan.hits.length === 0, detail: `契约目录无 image 前缀 ServiceID，扫描 ${scan.files.length} 个文件 0 处痕迹` },
    { id: 'no-domain-descriptor', ok: catalog.hasDomainDescriptor === 'false', detail: `Find(${DOMAIN_SERVICE_ID}) 无命中` },
    {
      id: 'builtin-count',
      ok: catalog.count === String(EXISTING_SERVICE_IDS.length) && scan.specFunctions === EXPECTED_SPEC_FUNCTIONS && scan.specLiterals === EXPECTED_SPEC_LITERALS,
      detail: `目录条目 ${catalog.count} 条、spec 构造器 ${scan.specFunctions} 个、字面量 ${scan.specLiterals} 处，未伪造内置`
    },
    {
      id: 'failure-semantics',
      ok: failure.reason === EXPECTED_FAILURE.reason && failure.code === EXPECTED_FAILURE.code && failure.category === EXPECTED_FAILURE.category,
      detail: `无内置 → reason=${failure.reason} code=${failure.code} category=${failure.category}（UNAVAILABLE）`
    },
    { id: 'no-side-effect', ok: failure.invokerCalls === '0' && failure.nextCalls === '0', detail: `invoker=${failure.invokerCalls} next=${failure.nextCalls}，无内置不误发请求` },
    { id: 'family-distinct', ok: Object.entries(EXPECTED_DISTINCT).every(([key, value]) => distinct[key] === value), detail: `no_builtin/unavailable 同族 ${distinct.noBuiltinFamily}，unknown 独立 ${distinct.unknownFamily}` },
    { id: 'graph-unavailable', ok: graph.issue === EXPECTED_GRAPH_ISSUE && graph.valid === 'false', detail: `服务图缺提供者 issue=${graph.issue}` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'no-network', ok: probeTokens.length === 0 && scriptTokens.length === 0, detail: '探针与脚本网络符号均为 0' },
    { id: 'no-residue', ok: probe.leftBehind === false, detail: `backend 目录无探针残留（${PROBE_FILE}）` }
  ]

  return {
    coverage: {
      services: Number(catalog.count ?? 0),
      contractHashes: 0,
      scopes: 0,
      adapterTagged: 0,
      builtinDeclaration: 'NoBuiltin',
      probes: probe.rows.length,
      invokerCalls: Number(failure.invokerCalls ?? 0)
    },
    sourceHash: sourceHash(root, [SPEC_FILE, DESCRIPTOR_FILE, ROUTER_FILE, DISPATCHER_FILE, IMAGE_SERVICE, IMAGE_ROUTER, PROVIDER_API]),
    command: `node scripts/rsi/b31-s02-contract.mjs && cd backend && go test -tags ${PROBE_TAG} -run ${PROBE_RUN} ./${PROBE_PACKAGE}（探针经 -overlay 注入，不落盘）`,
    checks,
    rows: evidenceRows,
    problems,
    isolationProof:
      '仅静态读取契约目录与派发面源码，并用 -overlay 在临时目录注入探针；探针只构造内存 Router 与内存 fake invoker，未启动 Core、未读写 AmitiaData、未监听任何端口、未向 ark.cn-beijing.volces.com 或任何生图云发起请求'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
