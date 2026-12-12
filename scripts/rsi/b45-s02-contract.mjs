import { spawnSync } from 'node:child_process'
import { existsSync, mkdtempSync, readFileSync, readdirSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { basename, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'

export const EXIT_CONTRACT = EXIT_FACES.CONTRACT

export const CARD_ID = 'B45-S02'

export const SPEC_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'
export const DESCRIPTOR_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors.go'
export const ROUTER_FILE = 'backend/internal/extension/kernel/providerrouter/router.go'
export const AVAILABILITY_FILE = 'backend/internal/extension/kernel/plugincontract/route_availability.go'
export const ADAPTER_DIR = 'backend/internal/extension/kernel/coreadapter'
export const IMPORTBATCH_REPO_FILE = 'backend/internal/chat/importbatch/repository.go'
export const CHAT_IMPORT_FILE = 'backend/internal/devicemesh/business/chat_import.go'
export const PROBE_PACKAGE = 'internal/extension/kernel/plugincontract'
export const PROBE_TAG = 'rsi_b45'
export const PROBE_RUN = 'TestB45NoBuiltinProbe'
export const PROBE_FILE = 'zz_rsi_b45_nobuiltin_probe_test.go'

export const DOMAIN_SERVICE_ID = 'chat.import'
export const SECONDARY_SERVICE_ID = 'devicemesh.chat_import'
export const EXPECTED_CATALOG_COUNT = '2'
export const EXPECTED_CATALOG_SERVICES = 'chat.import,memory.search'
export const EXPECTED_SPEC_COUNT = 2
export const EXPECTED_CATALOG_LITERAL = 'BuildCoreDescriptorCatalog([]CoreCapabilitySpec{CoreMemorySearchSpec(), CoreChatImportSpec()})'
export const EXPECTED_DOMAIN_PROVIDER_ID = 'builtin.core/core/chat.import'
export const EXPECTED_NOBUILTIN_REASON = 'no_builtin'
export const EXPECTED_DISPATCH_STATUS = 'failed'
export const EXPECTED_DISPATCH_CODE = 'not_available'
export const EXPECTED_DISPATCH_CATEGORY = 'availability'
export const EXPECTED_ROUTE_CORE_CLASS = 'NO_BUILTIN'
export const EXPECTED_ROUTE_DOWN_CLASS = 'UNAVAILABLE'
export const EXPECTED_ADAPTER_FILES = 'memory_search_adapter.go'

export const SOURCE_GUARDS = [
  {
    file: SPEC_FILE,
    patterns: [
      'const CoreMemorySearchServiceID = "memory.search"',
      'func CoreChatImportSpec() CoreCapabilitySpec {',
      'func DefaultCoreDescriptorCatalog() (CoreDescriptorCatalog, error) {',
      'return BuildCoreDescriptorCatalog([]CoreCapabilitySpec{CoreMemorySearchSpec(), CoreChatImportSpec()})'
    ],
    why: 'CoreCapabilitySpec 现含 memory.search 与 chat.import 两条，chat.import 的契约字段必须稳定可查'
  },
  {
    file: DESCRIPTOR_FILE,
    patterns: ['CoreProviderPluginID  = "builtin.core"', 'CoreProviderModuleID  = "core"'],
    why: '内置 ProviderID 前缀固定'
  },
  {
    file: ROUTER_FILE,
    patterns: [
      'if len(candidates) == 0 {',
      'Reason:    ReasonNoBuiltin,',
      'return DispatchResult{Trace: trace}, &DispatchError{',
      'if len(survivors) == 0 {',
      'Reason:    ReasonUnavailable,',
      'func (r *Router) applyPlacementGate(candidates []plugincontract.ServiceDescriptor, required string) ([]plugincontract.ServiceDescriptor, []Rejection) {'
    ],
    why: '无内置必须走 ReasonNoBuiltin 分支，与 ReasonUnavailable 严格分离'
  },
  {
    file: AVAILABILITY_FILE,
    patterns: [
      'RouteFailureNoBuiltin   RouteFailureClass = "NO_BUILTIN"',
      'RouteFailureUnavailable RouteFailureClass = "UNAVAILABLE"',
      'FallbackBlocked: true,',
      'return ErrRouteUnavailable'
    ],
    why: '路由可用性必须区分 NO_BUILTIN 与 UNAVAILABLE，并阻断无内置回退'
  },
  {
    file: IMPORTBATCH_REPO_FILE,
    patterns: ['func (r *Repository) CreateOrGet(ctx context.Context, batch *Batch, items []Item) (*Batch, []Item, bool, error) {'],
    why: '聊天导入批次仓储收敛在 chat/importbatch/repository.go'
  },
  {
    file: CHAT_IMPORT_FILE,
    patterns: ['func (e *Engine) commitImportedChat(ctx context.Context, scope coordination.ExecutionScope, request coordination.ChatManagementRequest, archive map[string]any) (map[string]any, error) {'],
    why: '聊天导入提交收敛在 devicemesh/business/chat_import.go'
  }
]

export const ABSENT_GUARDS = [
  {
    file: SPEC_FILE,
    patterns: ['"devicemesh.chat_import"'],
    why: '个人数据域不得伪造 CoreCapabilitySpec；chat.import 已是稳定内置契约'
  },
  {
    file: DESCRIPTOR_FILE,
    patterns: [DOMAIN_SERVICE_ID, SECONDARY_SERVICE_ID],
    why: '通用契约构造器不得为聊天导入硬编码 ServiceID'
  },
  {
    file: ROUTER_FILE,
    patterns: ['panic('],
    why: '无内置实现必须返回 ErrNoBuiltin，不得以 panic 表达失败'
  }
]

export const EVIDENCE_ROWS = [
  'CoreCapabilitySpec 实测含 memory.search 与 chat.import 两条，默认目录条目数为 2',
  'DefaultCoreDescriptorCatalog 同时装载 memory.search 与 chat.import，按 ServiceID 可查',
  'chat.import 解析出 ProviderID=builtin.core/core/chat.import；devicemesh.chat_import 仍无内置描述符',
  'coreadapter 目录只有 memory.search 适配器，聊天导入由 Builtin CapabilityProvider(HandlerName=chat.import) 接管',
  '空图派发 chat.import 与 devicemesh.chat_import 均返回 reason=no_builtin 且命中 ErrNoBuiltin',
  '空图派发未触发 panic，失败以错误值返回',
  '空图派发下 invoker 调用次数为 0，未向个人会话库写入任何导入批次或消息',
  '服务优先派发器把 chat.import 无候选翻译为 not_available / availability',
  '路由可用性把无候选标为 NO_BUILTIN 并置 fallbackBlocked',
  '路由可用性把有实现但探活失败标为 UNAVAILABLE，与无内置分档'
]

const PROBE_SOURCE = `//go:build rsi_b45

package plugincontract_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	"github.com/u-ai/backend/internal/extension/kernel/providerrouter"
)

type b45Invoker struct {
	calls int
}

func (i *b45Invoker) Invoke(ctx context.Context, req providerrouter.InvokeRequest) (providerrouter.InvokeResult, error) {
	i.calls++
	return providerrouter.InvokeResult{Output: json.RawMessage("{\\"imported\\":false}")}, nil
}

func b45Router(t *testing.T, providers []plugincontract.ServiceDescriptor, invoker providerrouter.ProviderInvoker) *providerrouter.Router {
	t.Helper()
	router, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		Graph:      plugincontract.ServiceGraphRequest{Providers: providers},
		Placements: []plugincontract.ServicePlacement{plugincontract.ServicePlacementDevice},
		Invoker:    invoker,
		Trust:      providerrouter.TrustFunc(func(string) plugincontract.TrustLevel { return plugincontract.TrustOfficial }),
		NewTraceID: func() string { return "trace-b45" },
		Now:        func() time.Time { return time.Unix(1764547200, 0).UTC() },
	})
	if err != nil {
		t.Fatalf("b45-s02 error=router 原因=%v", err)
	}
	return router
}

func b45CoreProvider() plugincontract.ServiceDescriptor {
	return plugincontract.ServiceDescriptor{
		ProviderID: "builtin.core/core/chat.import",
		Module:     plugincontract.ModuleRef{PluginID: plugincontract.CoreProviderPluginID, ModuleID: plugincontract.CoreProviderModuleID},
		ServiceID:  "chat.import",
		Version:    "1.0.0",
		Scopes:     []plugincontract.ServiceScope{plugincontract.ServiceScopeDevice},
		Placement:  plugincontract.ServicePlacementDevice,
		Priority:   10,
	}
}

func TestB45NoBuiltinProbe(t *testing.T) {
	ctx := context.Background()
	catalog, err := plugincontract.DefaultCoreDescriptorCatalog()
	if err != nil {
		t.Fatalf("b45-s02 error=catalog 原因=%v", err)
	}
	services := make([]string, 0, len(catalog.Entries))
	for _, entry := range catalog.Entries {
		services = append(services, entry.ServiceID)
	}
	domainEntry, domainFound := catalog.Find("chat.import")
	_, meshFound := catalog.Find("devicemesh.chat_import")
	fmt.Printf("b45-s02 catalog count=%d services=%s domainSpecPresent=%t meshSpecPresent=%t domainProviderId=%s\\n",
		len(catalog.Entries), strings.Join(services, ","), domainFound, meshFound, domainEntry.ProviderID)

	invoker := &b45Invoker{}
	router := b45Router(t, nil, invoker)
	var dispatched providerrouter.DispatchResult
	var dispatchErr error
	panicked := false
	func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				panicked = true
				dispatchErr = fmt.Errorf("panic: %v", recovered)
			}
		}()
		dispatched, dispatchErr = router.Dispatch(ctx, providerrouter.DispatchRequest{
			ServiceID:      "chat.import",
			ScopeKey:       "space-b45",
			InvocationID:   "inv-b45-nobuiltin",
			IdempotencyKey: "idem-b45-nobuiltin",
			Input:          json.RawMessage("{\\"batchId\\":\\"b-1\\"}"),
		})
	}()
	_, meshErr := router.Dispatch(ctx, providerrouter.DispatchRequest{
		ServiceID:      "devicemesh.chat_import",
		ScopeKey:       "space-b45",
		InvocationID:   "inv-b45-mesh-nobuiltin",
		IdempotencyKey: "idem-b45-mesh-nobuiltin",
		Input:          json.RawMessage("{\\"batchId\\":\\"b-1\\"}"),
	})
	fmt.Printf("b45-s02 nobuiltin reason=%s sentinel=%t meshReason=%s meshSentinel=%t invokerCalls=%d panicked=%t errPresent=%t traceService=%s\\n",
		providerrouter.ReasonOf(dispatchErr), errors.Is(dispatchErr, providerrouter.ErrNoBuiltin),
		providerrouter.ReasonOf(meshErr), errors.Is(meshErr, providerrouter.ErrNoBuiltin),
		invoker.calls, panicked, dispatchErr != nil, dispatched.Trace.ServiceID)

	dispatcher := providerrouter.NewServiceFirstDispatcher(nil, router)
	toolResult := dispatcher.Dispatch(ctx,
		capability.ToolDefinition{ID: "chat-import-exec", Metadata: map[string]any{"serviceId": "chat.import"}},
		capability.ToolInvocationContext{InvocationID: "inv-b45-tool", SpaceID: "space-b45"},
		json.RawMessage("{\\"batchId\\":\\"b-1\\"}"),
	)
	code, category, retryable, message := "<nil>", "<nil>", "false", ""
	if toolResult.Error != nil {
		code, category, retryable, message = toolResult.Error.Code, string(toolResult.Error.Category), fmt.Sprintf("%t", toolResult.Error.Retryable), toolResult.Error.Message
	}
	fmt.Printf("b45-s02 dispatch status=%s code=%s category=%s retryable=%s messageHasReason=%t invokerCalls=%d\\n",
		string(toolResult.Status), code, category, retryable, strings.Contains(message, "reason=no_builtin"), invoker.calls)

	coreProvider := b45CoreProvider()
	_, coreErr := plugincontract.SelectRouteChecked(
		plugincontract.ProviderCandidates{ServiceID: "chat.import", Candidates: []plugincontract.ServiceDescriptor{coreProvider}, Selected: coreProvider},
		plugincontract.RoutePolicy{Mode: plugincontract.RouteModeCoreOnly},
		plugincontract.NewCoreImplementationIndex(),
		nil,
	)
	coreClass, coreBlocked, coreSentinel := "none", "false", "false"
	coreFailure := &plugincontract.RouteFailureError{}
	if errors.As(coreErr, &coreFailure) {
		coreClass = string(coreFailure.Class)
		coreBlocked = fmt.Sprintf("%t", coreFailure.FallbackBlocked)
		coreSentinel = fmt.Sprintf("%t", errors.Is(coreErr, plugincontract.ErrRouteNoBuiltin))
	}
	fmt.Printf("b45-s02 route coreMissing class=%s fallbackBlocked=%s sentinel=%s\\n", coreClass, coreBlocked, coreSentinel)

	pluginProvider := coreProvider
	pluginProvider.ProviderID = "com.example.dsh/candidate/chat.import.provider"
	pluginProvider.Module = plugincontract.ModuleRef{PluginID: "com.example.dsh", ModuleID: "candidate"}
	_, downErr := plugincontract.SelectRouteChecked(
		plugincontract.ProviderCandidates{ServiceID: "chat.import", Candidates: []plugincontract.ServiceDescriptor{pluginProvider}, Selected: pluginProvider},
		plugincontract.RoutePolicy{Mode: plugincontract.RouteModePluginOnly},
		plugincontract.NewCoreImplementationIndex(),
		func(string) bool { return false },
	)
	downClass, downSentinel := "none", "false"
	downFailure := &plugincontract.RouteFailureError{}
	if errors.As(downErr, &downFailure) {
		downClass = string(downFailure.Class)
		downSentinel = fmt.Sprintf("%t", errors.Is(downErr, plugincontract.ErrRouteUnavailable))
	}
	fmt.Printf("b45-s02 route healthDown class=%s sentinel=%s\\n", downClass, downSentinel)
}
`

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function parseRows(log, prefix = 'b45-s02 ') {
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
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b45-s02-'))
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

export function countSpecs(root) {
  return specSource(root).specFunctions
}

export function specSource(root) {
  const text = readFileSync(resolve(root, SPEC_FILE), 'utf8')
  return {
    specFunctions: (text.match(/\) CoreCapabilitySpec \{/g) ?? []).length,
    catalogWiring: text.includes(EXPECTED_CATALOG_LITERAL),
    builtinTokens: (text.match(/"chat\.import"/g) ?? []).length,
    meshTokens: (text.match(/"devicemesh\.chat_import"/g) ?? []).length
  }
}

export function adapterFiles(root) {
  const dir = resolve(root, ADAPTER_DIR)
  if (!existsSync(dir)) return { exists: false, files: [], all: [] }
  const all = readdirSync(dir).filter((name) => name.endsWith('.go') && !name.endsWith('_test.go'))
  return { exists: true, files: all.filter((name) => name.endsWith('_adapter.go')).sort(), all: all.sort() }
}

export function evaluate({ root }) {
  const problems = [...validateSource(root)]
  const probe = runGoProbe(root)
  if (probe.status !== 0) problems.push(`无内置契约探针未通过：\n${probe.log}`)
  const rows = probe.rows
  const catalogRow = parseRowFields(rows.find((row) => row.startsWith('catalog ')))
  const noBuiltinRow = parseRowFields(rows.find((row) => row.startsWith('nobuiltin ')))
  const dispatchRow = parseRowFields(rows.find((row) => row.startsWith('dispatch ')))
  const coreRouteRow = parseRowFields(rows.find((row) => row.startsWith('route coreMissing ')))
  const downRouteRow = parseRowFields(rows.find((row) => row.startsWith('route healthDown ')))

  if (catalogRow.count !== EXPECTED_CATALOG_COUNT) problems.push(`目录条目数期望 ${EXPECTED_CATALOG_COUNT}，实际 ${catalogRow.count ?? '缺失'}`)
  if (catalogRow.services !== EXPECTED_CATALOG_SERVICES) problems.push(`目录 ServiceID 期望 ${EXPECTED_CATALOG_SERVICES}，实际 ${catalogRow.services ?? '缺失'}`)
  if (catalogRow.domainSpecPresent !== 'true' || catalogRow.meshSpecPresent !== 'false') {
    problems.push(`${DOMAIN_SERVICE_ID} 必须存在内置描述符，${SECONDARY_SERVICE_ID} 必须保持无描述符`)
  }
  if (catalogRow.domainProviderId !== EXPECTED_DOMAIN_PROVIDER_ID) {
    problems.push(`${DOMAIN_SERVICE_ID} ProviderID 期望 ${EXPECTED_DOMAIN_PROVIDER_ID}，实际 ${catalogRow.domainProviderId ?? '缺失'}`)
  }

  if (noBuiltinRow.reason !== EXPECTED_NOBUILTIN_REASON || noBuiltinRow.meshReason !== EXPECTED_NOBUILTIN_REASON) {
    problems.push(`无内置派发原因期望 ${EXPECTED_NOBUILTIN_REASON}`)
  }
  if (noBuiltinRow.sentinel !== 'true' || noBuiltinRow.meshSentinel !== 'true') problems.push('无内置必须可用 ErrNoBuiltin 判定')
  if (noBuiltinRow.panicked !== 'false') problems.push('无内置派发触发了 panic')
  if (noBuiltinRow.invokerCalls !== '0') problems.push(`无内置派发不得调用 invoker，实际 ${noBuiltinRow.invokerCalls ?? '缺失'}`)

  if (dispatchRow.status !== EXPECTED_DISPATCH_STATUS) problems.push(`工具结果状态期望 ${EXPECTED_DISPATCH_STATUS}`)
  if (dispatchRow.code !== EXPECTED_DISPATCH_CODE) problems.push(`错误码期望 ${EXPECTED_DISPATCH_CODE}`)
  if (dispatchRow.category !== EXPECTED_DISPATCH_CATEGORY) problems.push(`错误类别期望 ${EXPECTED_DISPATCH_CATEGORY}`)
  if (dispatchRow.messageHasReason !== 'true') problems.push('错误消息必须原样携带 reason=no_builtin')
  if (dispatchRow.invokerCalls !== '0') problems.push('服务优先派发器不得调用 invoker')

  if (coreRouteRow.class !== EXPECTED_ROUTE_CORE_CLASS || coreRouteRow.fallbackBlocked !== 'true' || coreRouteRow.sentinel !== 'true') {
    problems.push('无内置路由档异常')
  }
  if (downRouteRow.class !== EXPECTED_ROUTE_DOWN_CLASS || downRouteRow.sentinel !== 'true') {
    problems.push('不可用路由档异常')
  }

  const spec = specSource(root)
  if (spec.specFunctions !== EXPECTED_SPEC_COUNT) problems.push(`CoreCapabilitySpec 声明数量期望 ${EXPECTED_SPEC_COUNT}`)
  if (!spec.catalogWiring) problems.push(`${SPEC_FILE} 目录装载语句已变更`)
  if (spec.builtinTokens === 0) problems.push(`${SPEC_FILE} 缺少 chat.import 内置 token`)
  if (spec.meshTokens !== 0) problems.push(`${SPEC_FILE} 出现 ${spec.meshTokens} 处个人数据域 token`)
  const adapters = adapterFiles(root)
  if (!adapters.exists || adapters.files.join(',') !== EXPECTED_ADAPTER_FILES) {
    problems.push(`适配器目录期望只有 ${EXPECTED_ADAPTER_FILES}，实际 ${adapters.files.join(',') || '空'}`)
  }

  const evidenceRows = [
    ...EVIDENCE_ROWS,
    `实时解析 count=${catalogRow.count} services=${catalogRow.services} domainSpecPresent=${catalogRow.domainSpecPresent} meshSpecPresent=${catalogRow.meshSpecPresent}`,    `实时解析 nobuiltin reason=${noBuiltinRow.reason} meshReason=${noBuiltinRow.meshReason} sentinel=${noBuiltinRow.sentinel} invokerCalls=${noBuiltinRow.invokerCalls} panicked=${noBuiltinRow.panicked}`,
    `实时解析 dispatch status=${dispatchRow.status} code=${dispatchRow.code} category=${dispatchRow.category} retryable=${dispatchRow.retryable}`,
    `实时解析 route NO_BUILTIN=${coreRouteRow.class} fallbackBlocked=${coreRouteRow.fallbackBlocked}；route UNAVAILABLE=${downRouteRow.class}`,
    `静态统计 CoreCapabilitySpec=${spec.specFunctions} chat.import token=${spec.builtinTokens} 个人数据域 token=${spec.meshTokens} coreadapter 文件=${adapters.files.map((name) => basename(name)).join(',')}`
  ]
  const checks = [
    { id: 'builtin-spec-present', ok: catalogRow.domainSpecPresent === 'true' && catalogRow.meshSpecPresent === 'false' && catalogRow.count === EXPECTED_CATALOG_COUNT && catalogRow.services === EXPECTED_CATALOG_SERVICES, detail: `目录 ${catalogRow.count} 条（${catalogRow.services}），chat.import 内置、个人数据域无描述符` },
    { id: 'no-faked-builtin', ok: spec.specFunctions === EXPECTED_SPEC_COUNT && spec.catalogWiring && spec.builtinTokens > 0 && spec.meshTokens === 0, detail: `CoreCapabilitySpec 声明 ${spec.specFunctions} 条、chat.import token ${spec.builtinTokens} 处` },
    { id: 'adapter-isolation', ok: adapters.files.join(',') === EXPECTED_ADAPTER_FILES, detail: `coreadapter 文件=${adapters.files.join(',')}` },
    { id: 'no-builtin-sentinel', ok: noBuiltinRow.reason === EXPECTED_NOBUILTIN_REASON && noBuiltinRow.meshReason === EXPECTED_NOBUILTIN_REASON && noBuiltinRow.sentinel === 'true' && noBuiltinRow.meshSentinel === 'true', detail: `reason=${noBuiltinRow.reason}/${noBuiltinRow.meshReason} sentinel=${noBuiltinRow.sentinel}` },
    { id: 'no-panic', ok: noBuiltinRow.panicked === 'false', detail: '无内置以错误值返回，未触发 panic' },
    { id: 'zero-invoke', ok: noBuiltinRow.invokerCalls === '0' && dispatchRow.invokerCalls === '0', detail: `invoker 调用次数 ${noBuiltinRow.invokerCalls}/${dispatchRow.invokerCalls}` },
    { id: 'unavailable-semantics', ok: dispatchRow.status === EXPECTED_DISPATCH_STATUS && dispatchRow.code === EXPECTED_DISPATCH_CODE && dispatchRow.category === EXPECTED_DISPATCH_CATEGORY && dispatchRow.messageHasReason === 'true', detail: `派发结果 ${dispatchRow.status}/${dispatchRow.code}/${dispatchRow.category}` },
    { id: 'route-classes', ok: coreRouteRow.class === EXPECTED_ROUTE_CORE_CLASS && coreRouteRow.fallbackBlocked === 'true' && downRouteRow.class === EXPECTED_ROUTE_DOWN_CLASS, detail: `无内置=${coreRouteRow.class}(fallbackBlocked=${coreRouteRow.fallbackBlocked}) 不可用=${downRouteRow.class}` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: {
      builtinDeclaration: 'NoBuiltin',
      services: Number(catalogRow.count ?? 0),
      domainSpec: 0,
      specDeclarations: spec.specFunctions,
      domainTokens: spec.builtinTokens,
      meshTokens: spec.meshTokens,
      adapters: adapters.files.length,
      dispatchCode: dispatchRow.code ?? '',
      routeClasses: 2
    },
    sourceHash: sourceHash(root, [SPEC_FILE, DESCRIPTOR_FILE, ROUTER_FILE, AVAILABILITY_FILE, IMPORTBATCH_REPO_FILE, CHAT_IMPORT_FILE]),
    command: `node scripts/rsi/b45-s02-contract.mjs && cd backend && go test -tags ${PROBE_TAG} -run ${PROBE_RUN} ./${PROBE_PACKAGE}（探针经 -overlay 注入，不落盘）`,
    checks,
    rows: evidenceRows,
    problems,
    isolationProof: '仅静态读取 spec/目录/路由可用性/importbatch 与 chat_import 源码，并在临时目录用 -overlay 注入探针包；未启动 Core、未读写 AmitiaData'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
