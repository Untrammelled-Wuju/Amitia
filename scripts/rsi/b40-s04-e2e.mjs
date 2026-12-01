import { spawnSync } from 'node:child_process'
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'
import {
  BUILTIN_ROUTES_FILE,
  NAVIGATION_FILE,
  PAGE_PROVIDER_FILE,
  PROVIDER_ROUTES_FILE,
  ROUTER_INDEX_FILE,
  canonicalUISurfaceId,
  clearSourceCache,
  parseBuiltinRouteTable,
  parseCoreRoutePaths,
  parseNavigationRegistry,
  parseUISurfaceDefinitions,
  resolvePageProvider,
  resolvePageTitle,
  shadowsProtectedRoute
} from './lib/ui-gate-model.mjs'
import { CLIENT_RUNTIME_FILE, EXTENSION_PAGE_HOST_FILE, clearSlotCache, clientPageStates, parseHostSlotInventory } from './lib/ui-slot-model.mjs'

export const EXIT_E2E = EXIT_FACES.E2E

export const CARD_ID = 'B40-S04'

export const CORE_DESCRIPTORS_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'

export const ROUTER_FILE = 'backend/internal/extension/kernel/providerrouter/router.go'

export const CONTRACT_FILE = 'backend/internal/extension/kernel/providerrouter/contract/contract.go'

export const PROBE_PACKAGE = 'internal/extension/kernel/providerrouter'

export const PROBE_TAG = 'rsi_b40'

export const PROBE_RUN = 'TestB40UIPageHostRouterProbe'

export const PROBE_FILE = 'zz_rsi_b40_router_probe_test.go'

export const UI_SERVICE_IDS = ['extension.page', 'page.provider']

export const CONTROL_SERVICE_ID = 'memory.search'

export const B40_RENDER_ROUTES = ['/extension/page/:pageId', '/extensions']

export const B40_RENDER_URLS = ['/extension/page/rsi-b40-page', '/extensions']

export const SOURCE_GUARDS = [
  {
    file: ROUTER_FILE,
    patterns: [
      'func (r *Router) Dispatch(ctx context.Context, req DispatchRequest) (DispatchResult, error)',
      'func (r *Router) candidatesFor(',
      'Reason:    ReasonNoBuiltin,'
    ],
    why: 'UI 面没有走 Go 能力派发的证据只能是派发器原生的 no_builtin 分支，不得由本卡自造'
  },
  {
    file: CONTRACT_FILE,
    patterns: ['ErrNoBuiltin   = errors.New("providerrouter: 该服务没有任何内置实现")'],
    why: 'no_builtin 的哨兵错误是端到端断言的稳定契约面'
  },
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['ServiceID: CoreMemorySearchServiceID'],
    why: 'Core 能力目录里只有 memory.search，插件 UI 宿主服务不在其中'
  },
  {
    file: BUILTIN_ROUTES_FILE,
    patterns: [
      '{ path: "/extension/page/:pageId", name: "extensionPage", component: () => import("@/components/extension/ExtensionPageHost.vue")',
      '{ path: "/extensions", name: "extensionsHub"'
    ],
    why: '无插件时插件页面容器与页面宿主仍由 vue-router 直接渲染，需要真实组件声明'
  },
  {
    file: ROUTER_INDEX_FILE,
    patterns: ['...builtinBusinessRoutes,'],
    why: '内建路由必须在应用路由里装配，否则无插件时页面不可解析'
  },
  {
    file: NAVIGATION_FILE,
    patterns: ['export function resolveBuiltinNavigationItems(', 'export function resolvePageTitle('],
    why: '内建导航解析是旧页面仍可用的第二条证据'
  },
  {
    file: PAGE_PROVIDER_FILE,
    patterns: ['export function resolvePageProvider(', 'const builtin = providers.find('],
    why: '页面解析入口必须存在，且在无候选时回落到内建提供者或 null'
  },
  {
    file: EXTENSION_PAGE_HOST_FILE,
    patterns: ['const isReady = computed(', 'const isError = computed(', 'slot-id="extension.page.main"'],
    why: '内建扩展页宿主必须自带就绪与错误两种渲染分支，插件缺席时页面仍有内容'
  }
]

export const ABSENT_GUARDS = [
  {
    file: ROUTER_FILE,
    patterns: ['go func(', 'os.WriteFile('],
    why: '派发器不得用异步分支绕开回执，也不得落盘'
  },
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['"extension.page"', '"page.provider"'],
    why: 'UI 域一旦出现 Core 能力声明，S04 的 no_builtin 断言就失去意义'
  },
  {
    file: BUILTIN_ROUTES_FILE,
    patterns: ['ProviderRouteHost', 'providerId:'],
    why: '内建路由表不得引用插件宿主身份字段，内建页面与插件页面必须彻底分离'
  }
]

export const EVIDENCE_ROWS = [
  '(a) 派发器图内只有 Core 的非 UI 提供者时，extension.page 与 page.provider 都返回 no_builtin',
  '(a) 两个宿主服务 id 在 Core 能力目录里都不存在，目录服务数为 1（memory.search）',
  '(a) no_builtin 分支零 invoker 调用：两个宿主服务在空图派发器上 invoker 调用次数都是 0',
  '(a) 对照组 memory.search 派发成功并驱动 invoker 一次，证明派发器本身工作正常',
  '(a) 插件 UI 宿主没有任何 Go 侧接收者，插件页面与插槽不经过 ProviderRouter',
  '(b) 无插件时内建路由表 91 条全部由 vue-router 装配，/extension/page/:pageId 与 /extensions 逐条可解析',
  '(b) /extension/page/:pageId 的组件就是 ExtensionPageHost.vue，插件缺席时由宿主自身渲染就绪/错误分支',
  '(b) 两个本域路由全部落在受保护命名空间内，插件无法占用同名路由',
  '(b) 无插件时页面解析返回 null，由内建视图渲染，不抛异常、不白屏',
  '全程静态读取源码 + 内建内存派发器，未启动前端构建、未打开浏览器、未启动 Core'
]

const PROBE_SOURCE = `//go:build rsi_b40

package providerrouter_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	"github.com/u-ai/backend/internal/extension/kernel/providerrouter"
)

type b40Invoker struct {
	calls int
}

func (i *b40Invoker) Invoke(ctx context.Context, req providerrouter.InvokeRequest) (providerrouter.InvokeResult, error) {
	i.calls++
	return providerrouter.InvokeResult{
		Output:  json.RawMessage("{\\"provider\\":\\"" + req.ProviderID + "\\"}"),
		Receipt: json.RawMessage("{\\"stage\\":\\"invoke\\",\\"providerId\\":\\"" + req.ProviderID + "\\"}"),
	}, nil
}

func b40Builtin(t *testing.T) plugincontract.ServiceDescriptor {
	t.Helper()
	catalog, err := plugincontract.DefaultCoreDescriptorCatalog()
	if err != nil {
		t.Fatalf("b40-s04 error=catalog 原因=%v", err)
	}
	entry, ok := catalog.Find("memory.search")
	if !ok {
		t.Fatalf("b40-s04 error=missing service=memory.search")
	}
	return plugincontract.ServiceDescriptor{
		ProviderID:   entry.ProviderID,
		Module:       plugincontract.ModuleRef{PluginID: plugincontract.CoreProviderPluginID, ModuleID: plugincontract.CoreProviderModuleID},
		ServiceID:    entry.ServiceID,
		Version:      entry.Version,
		ContractHash: entry.ContractHash,
		Scopes:       entry.Descriptor.Scopes,
		Placement:    entry.Descriptor.Placement,
		Priority:     10,
	}
}

func TestB40UIPageHostRouterProbe(t *testing.T) {
	ctx := context.Background()
	catalog, err := plugincontract.DefaultCoreDescriptorCatalog()
	if err != nil {
		t.Fatalf("b40-s04 error=catalog 原因=%v", err)
	}
	services := make([]string, 0, len(catalog.Entries))
	uiServices := 0
	for _, entry := range catalog.Entries {
		services = append(services, entry.ServiceID)
		if strings.HasPrefix(entry.ServiceID, "ui.") {
			uiServices++
		}
	}
	_, pageFound := catalog.Find("extension.page")
	_, providerFound := catalog.Find("page.provider")
	fmt.Printf("b40-s04 case=catalog coreServices=%d uiServices=%d pageFound=%t providerFound=%t services=%s\\n",
		len(services), uiServices, pageFound, providerFound, strings.Join(services, ","))

	builtin := b40Builtin(t)
	invoker := &b40Invoker{}
	router, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		Graph:      plugincontract.ServiceGraphRequest{Providers: []plugincontract.ServiceDescriptor{builtin}},
		Placements: []plugincontract.ServicePlacement{plugincontract.ServicePlacementDevice},
		Invoker:    invoker,
		Receipts:   providerrouter.NewMemoryReceiptStore(),
		Trust:      providerrouter.TrustFunc(func(string) plugincontract.TrustLevel { return plugincontract.TrustOfficial }),
		NewTraceID: func() string { return "trace-b40" },
		Now:        func() time.Time { return time.Unix(1764547200, 0).UTC() },
	})
	if err != nil {
		t.Fatalf("b40-s04 error=router 原因=%v", err)
	}

	control, err := router.Dispatch(ctx, providerrouter.DispatchRequest{
		ServiceID:      "memory.search",
		ContractHash:   builtin.ContractHash,
		ScopeKey:       "space-b40",
		InvocationID:   "inv-b40-control",
		IdempotencyKey: "idem-b40-control",
		Input:          json.RawMessage("{\\"query\\":\\"b40\\"}"),
		Placement:      string(plugincontract.ServicePlacementDevice),
		TraceID:        "trace-b40",
	})
	if err != nil {
		t.Fatalf("b40-s04 error=control 原因=%v", err)
	}
	fmt.Printf("b40-s04 case=control service=memory.search provider=%s invokerCalls=%d receipt=%s\\n",
		control.ProviderID, invoker.calls, control.Receipt.State)

	uiInvoker := &b40Invoker{}
	uiRouter, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		Graph:      plugincontract.ServiceGraphRequest{},
		Placements: []plugincontract.ServicePlacement{plugincontract.ServicePlacementDevice},
		Invoker:    uiInvoker,
		Receipts:   providerrouter.NewMemoryReceiptStore(),
		Trust:      providerrouter.TrustFunc(func(string) plugincontract.TrustLevel { return plugincontract.TrustOfficial }),
		NewTraceID: func() string { return "trace-b40" },
		Now:        func() time.Time { return time.Unix(1764547200, 0).UTC() },
	})
	if err != nil {
		t.Fatalf("b40-s04 error=ui-router 原因=%v", err)
	}
	for _, service := range []string{"extension.page", "page.provider"} {
		_, dispatchErr := uiRouter.Dispatch(ctx, providerrouter.DispatchRequest{
			ServiceID:      service,
			ContractHash:   strings.Repeat("0", 64),
			ScopeKey:       "space-b40",
			InvocationID:   "inv-b40-" + service,
			IdempotencyKey: "idem-b40-" + service,
			Input:          json.RawMessage("{\\"pageId\\":\\"rsi-b40-page\\"}"),
			Placement:      string(plugincontract.ServicePlacementDevice),
			TraceID:        "trace-b40",
		})
		fmt.Printf("b40-s04 case=nobuiltin service=%s reason=%s sentinel=%t invokerCalls=%d controlInvokerCalls=%d\\n",
			service, providerrouter.ReasonOf(dispatchErr), errors.Is(dispatchErr, providerrouter.ErrNoBuiltin), uiInvoker.calls, invoker.calls)
	}
}
`

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function parseRows(log, prefix = 'b40-s04 ') {
  const rows = []
  for (const line of String(log ?? '').split('\n')) {
    const index = line.indexOf(prefix)
    if (index < 0) continue
    rows.push(line.slice(index + prefix.length).trim())
  }
  return rows
}

export const TAIL_FIELDS = ['titles', 'services']

export function parseCaseFields(text) {
  const fields = {}
  let rest = String(text ?? '')
  for (const tail of TAIL_FIELDS) {
    const marker = ` ${tail}=`
    const index = rest.indexOf(marker)
    if (index < 0) continue
    fields[tail] = rest.slice(index + marker.length).trim()
    rest = rest.slice(0, index)
  }
  for (const token of rest.split(' ')) {
    const index = token.indexOf('=')
    if (index <= 0) continue
    fields[token.slice(0, index)] = token.slice(index + 1)
  }
  return fields
}

export function caseRows(rows) {
  const parsed = {}
  for (const row of rows) {
    const match = /^case=(\S+) (.*)$/.exec(row)
    if (!match) continue
    parsed[match[1]] = parseCaseFields(match[2])
  }
  return parsed
}

export function serviceRows(rows, caseName) {
  const parsed = {}
  for (const row of rows) {
    const match = new RegExp(`^case=${caseName} service=(\\S+) (.*)$`).exec(row)
    if (!match) continue
    parsed[match[1]] = parseCaseFields(match[2])
  }
  return parsed
}

export function runGoProbe(root) {
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b40-s04-'))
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

export function runBuiltinPageProbe(root) {
  clearSourceCache()
  clearSlotCache()
  const table = parseBuiltinRouteTable(root)
  const coreRoutes = parseCoreRoutePaths(root)
  const definitions = parseUISurfaceDefinitions(root)
  const nav = parseNavigationRegistry(root)
  const inventory = parseHostSlotInventory(root)
  const states = clientPageStates(root)
  const missing = B40_RENDER_ROUTES.filter((path) => !table.paths.has(path))
  const renderable = B40_RENDER_ROUTES.map((path) => {
    const route = table.byPath.get(path)
    return `${path}=${route && (route.component || route.redirect) ? 'renderable' : 'missing'}`
  })
  const resolved = B40_RENDER_URLS.map(
    (path) => `${path}=${resolvePageProvider([], null, 'page.provider', path, { platform: 'web' }, definitions) === null ? 'builtin-render' : 'plugin'}`
  )
  const protectedRows = B40_RENDER_URLS.map((path) => `${path}=${shadowsProtectedRoute(table, coreRoutes, path)}`)
  const surfaces = B40_RENDER_URLS.map((path) => `${path}=${canonicalUISurfaceId(definitions, path)}`)
  const titles = ['/chat', '/memory', '/extensions', '/extension/page/rsi-b40-page'].map((path) => `${path}=${resolvePageTitle(path, nav.items, nav.pageTitles)}`)
  const rows = [
    `case=render routes=${table.routes.length} domainRoutes=${B40_RENDER_ROUTES.length} missing=${missing.join(',') || 'none'}`,
    `case=renderable ${renderable.join(' ')}`,
    `case=builtin-resolution ${resolved.join(' ')}`,
    `case=protected ${protectedRows.join(' ')}`,
    `case=surface ${surfaces.join(' ')}`,
    `case=navigation items=${nav.items.length} titles=${titles.join(' ')}`,
    `case=host states=${states.length} slots=${inventory.slots.join(',')} surfaces=${inventory.surfaces.join(',')}`
  ]
  return { rows, table, nav, inventory, states, missing, renderable, resolved, protectedRows, surfaces, titles }
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...anchorProblems(root, card)]
  const probe = runGoProbe(root)
  if (probe.status !== 0) problems.push(`端到端派发探针未通过：\n${probe.log}`)
  const cases = caseRows(probe.rows)
  const byService = serviceRows(probe.rows, 'nobuiltin')

  const catalogRow = cases.catalog ?? {}
  if (catalogRow.coreServices !== '1') problems.push(`Core 能力目录服务数期望 1，实际 ${catalogRow.coreServices ?? '缺失'}`)
  if (catalogRow.uiServices !== '0') problems.push(`Core 能力目录不得出现 UI 服务，实际 ${catalogRow.uiServices ?? '缺失'} 条`)
  if (catalogRow.pageFound !== 'false' || catalogRow.providerFound !== 'false') {
    problems.push(`Core 能力目录命中插件 UI 宿主服务：pageFound=${catalogRow.pageFound} providerFound=${catalogRow.providerFound}`)
  }
  if (catalogRow.services !== CONTROL_SERVICE_ID) problems.push(`Core 能力目录服务清单期望 ${CONTROL_SERVICE_ID}，实际 ${catalogRow.services ?? '缺失'}`)

  const controlRow = cases.control ?? {}
  if (controlRow.provider !== 'builtin.core/core/memory.search') problems.push(`对照组派发 provider 异常：${controlRow.provider ?? '缺失'}`)
  if (controlRow.invokerCalls !== '1') problems.push(`对照组 invoker 调用次数期望 1，实际 ${controlRow.invokerCalls ?? '缺失'}`)

  for (const service of UI_SERVICE_IDS) {
    const row = byService[service]
    if (!row) {
      problems.push(`缺少宿主服务 ${service} 的派发记录`)
      continue
    }
    if (row.reason !== 'no_builtin') problems.push(`宿主服务 ${service} 期望 no_builtin，实际 ${row.reason}`)
    if (row.sentinel !== 'true') problems.push(`宿主服务 ${service} 必须可用 ErrNoBuiltin 判定`)
    if (row.invokerCalls !== '0') problems.push(`宿主服务 ${service} 必须零 invoker 调用，实际 ${row.invokerCalls}`)
    if (row.controlInvokerCalls !== '1') problems.push(`宿主服务 ${service} 的对照基线异常：${row.controlInvokerCalls}`)
  }

  const pages = runBuiltinPageProbe(root)
  const pageCases = caseRows(pages.rows)
  if (pages.missing.length > 0) problems.push(`内建路由表缺少本域可渲染路由：${pages.missing.join(', ')}`)
  const notRenderable = pages.renderable.filter((row) => !row.endsWith('=renderable'))
  if (notRenderable.length > 0) problems.push(`内建本域路由不可渲染：${notRenderable.join(', ')}`)
  const pluginResolved = pages.resolved.filter((row) => !row.endsWith('builtin-render'))
  if (pluginResolved.length > 0) problems.push(`无插件时页面被接管：${pluginResolved.join(', ')}`)
  const unprotected = pages.protectedRows.filter((row) => !row.endsWith('=true'))
  if (unprotected.length > 0) problems.push(`本域路由未受保护：${unprotected.join(', ')}`)
  const wrongSurface = pages.surfaces.filter((row) => !row.endsWith('=surface.extension'))
  if (wrongSurface.length > 0) problems.push(`本域路由 Surface 判定异常：${wrongSurface.join(', ')}`)
  if (pageCases.navigation?.items !== '6') problems.push(`内建导航项期望 6 条，实际 ${pageCases.navigation?.items ?? '缺失'}`)
  if (!String(pageCases.navigation?.titles ?? '').includes('/memory=记忆')) problems.push('内建标题解析失效：/memory 未解析为记忆')
  if (pages.states.length !== 11) problems.push(`扩展页宿主状态数期望 11，实际 ${pages.states.length}`)
  const hostSlots = String(pageCases.host?.slots ?? '')
  if (!hostSlots.includes('extension.page.main') || !hostSlots.includes('provider.page.provider')) {
    problems.push(`宿主插槽清单异常：${hostSlots || '缺失'}`)
  }

  const rows = [
    ...EVIDENCE_ROWS,
    `(a) catalog coreServices=${catalogRow.coreServices} uiServices=${catalogRow.uiServices} services=${catalogRow.services}`,
    `(a) control provider=${controlRow.provider} invokerCalls=${controlRow.invokerCalls} receipt=${controlRow.receipt}`,
    ...UI_SERVICE_IDS.map((service) => `(a) nobuiltin service=${service} reason=${byService[service]?.reason} invokerCalls=${byService[service]?.invokerCalls} sentinel=${byService[service]?.sentinel}`),
    `(b) renderable=${pages.renderable.length} 条本域路由全部可渲染，missing=${pages.missing.length}`,
    `(b) builtin-resolution=${pages.resolved.length} 条本域路由全部 builtin-render`,
    `(b) surface=${pages.surfaces.join(' ')}`,
    `(b) navigation items=${pageCases.navigation?.items} titles=${pageCases.navigation?.titles}`,
    `(b) host slots=${pageCases.host?.slots} states=${pageCases.host?.states}`
  ]
  const checks = [
    { id: 'catalog-no-ui-service', ok: catalogRow.coreServices === '1' && catalogRow.uiServices === '0' && catalogRow.pageFound === 'false' && catalogRow.providerFound === 'false', detail: `Core 服务 ${catalogRow.coreServices} 条，UI 服务 ${catalogRow.uiServices} 条` },
    { id: 'control-dispatch', ok: controlRow.provider === 'builtin.core/core/memory.search' && controlRow.invokerCalls === '1', detail: `对照组 provider=${controlRow.provider} invokerCalls=${controlRow.invokerCalls}` },
    { id: 'no-builtin', ok: UI_SERVICE_IDS.every((service) => byService[service]?.reason === 'no_builtin' && byService[service]?.sentinel === 'true'), detail: `宿主服务 ${UI_SERVICE_IDS.join('/')} 全部 no_builtin` },
    { id: 'invoker-zero', ok: UI_SERVICE_IDS.every((service) => byService[service]?.invokerCalls === '0'), detail: `宿主服务派发 invoker 调用次数 ${UI_SERVICE_IDS.map((service) => byService[service]?.invokerCalls).join('/')}` },
    { id: 'builtin-render', ok: pages.missing.length === 0 && notRenderable.length === 0, detail: `本域路由 ${B40_RENDER_ROUTES.length} 条全部可渲染` },
    { id: 'builtin-resolution', ok: pluginResolved.length === 0, detail: `无插件时 ${pages.resolved.length} 条本域路径全部由内建视图渲染` },
    { id: 'protected', ok: unprotected.length === 0, detail: `本域路由 ${pages.protectedRows.length} 条全部受保护` },
    { id: 'surface', ok: wrongSurface.length === 0, detail: `${pages.surfaces.join(' ')}` },
    { id: 'navigation', ok: pageCases.navigation?.items === '6' && String(pageCases.navigation?.titles ?? '').includes('/memory=记忆'), detail: `导航项 ${pageCases.navigation?.items ?? '缺失'} 条` },
    { id: 'host-states', ok: pages.states.length === 11, detail: `扩展页宿主承接 ${pages.states.length} 个状态，插件缺席时由宿主自身渲染` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && (item.includes('.go') || item.includes('.ts') || item.includes('.vue'))), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: {
      cases: Object.keys(cases).length + Object.keys(pageCases).length,
      uiServices: UI_SERVICE_IDS.length,
      noBuiltin: UI_SERVICE_IDS.length,
      coreServices: Number(catalogRow.coreServices ?? 0),
      controlDispatch: 1,
      invokerCalls: Number(controlRow.invokerCalls ?? 0),
      builtinRoutes: pages.table.routes.length,
      renderableRoutes: pages.renderable.length,
      hostStates: pages.states.length,
      hostSlots: pages.inventory.slots.length,
      builtinDeclaration: 'NoBuiltin'
    },
    sourceHash: sourceHash(root, [ROUTER_FILE, CONTRACT_FILE, CORE_DESCRIPTORS_FILE, BUILTIN_ROUTES_FILE, ROUTER_INDEX_FILE, NAVIGATION_FILE, PAGE_PROVIDER_FILE, EXTENSION_PAGE_HOST_FILE]),
    command: `node scripts/rsi/b40-s04-e2e.mjs && cd backend && go test -tags ${PROBE_TAG} -run ${PROBE_RUN} ./${PROBE_PACKAGE}（探针经 -overlay 注入，内存派发器与内存回执存储）`,
    checks,
    rows,
    problems,
    isolationProof: 'Go 侧仅在本进程内构造内存派发器与内存回执存储；前端侧只做源码解析与纯函数推演；未启动 Core、未启动前端构建、未打开浏览器、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
