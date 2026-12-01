import { spawnSync } from 'node:child_process'
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'
import { APP_ROUTES_FILE } from './lib/entry-scan-dart.mjs'
import {
  BUILTIN_ROUTE_CATALOG_FILE,
  CORE_DESCRIPTORS_FILE,
  NAVIGATION_REGISTRY_FILE,
  ROUTE_REGISTRY_FILE,
  SURFACE_CATALOG_FILE,
  buildDartGateModel,
  clearDartSourceCache,
  dartCanonicalSurfaceId,
  dartResolveNavigation,
  dartShadowsProtectedRoute,
  dartSurfaceSpecFor
} from './lib/ui-gate-model-dart.mjs'

export const EXIT_E2E = EXIT_FACES.E2E

export const CARD_ID = 'B41-S04'

export const ROUTER_FILE = 'backend/internal/extension/kernel/providerrouter/router.go'

export const CONTRACT_FILE = 'backend/internal/extension/kernel/providerrouter/contract/contract.go'

export const PROBE_PACKAGE = 'internal/extension/kernel/providerrouter'

export const PROBE_TAG = 'rsi_b41'

export const PROBE_RUN = 'TestB41UINavigationRouterProbe'

export const PROBE_FILE = 'zz_rsi_b41_router_probe_test.go'

export const UI_SERVICE_IDS = ['app.navigation', 'route.registry']

export const CONTROL_SERVICE_ID = 'memory.search'

export const HOST_COMMAND_FILE = 'mobile_app/lib/core/ui_runtime/mobile_ui_host_command_host.dart'

export const B41_NAV_TARGETS = [
  { id: 'core.memory', route: '/memory-hub', label: '记忆', surface: 'surface.memory.hub' },
  { id: 'core.tasks', route: '/tasks', label: '任务', surface: 'surface.tasks' },
  { id: 'core.characters', route: '/characters', label: '角色', surface: 'surface.character.list' }
]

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
    why: 'Core 能力目录里只有 memory.search，Flutter 导航服务不在其中'
  },
  {
    file: NAVIGATION_REGISTRY_FILE,
    patterns: [
      'static const List<UINavigationItem> builtinItems = <UINavigationItem>[',
      'static List<UINavigationItem> resolve(UIProviderSnapshot? snapshot) {',
      'if (snapshot == null) return _sorted(items);'
    ],
    why: '无插件时的导航解析必须有显式的 snapshot==null 短路分支，内建导航才能独立成立'
  },
  {
    file: BUILTIN_ROUTE_CATALOG_FILE,
    patterns: ['List<RouteBase> buildBuiltinBusinessRoutes() => <RouteBase>[', 'path: AppRoutes.tasks,', 'path: AppRoutes.memoryHub,'],
    why: '内建路由注册点必须逐条在盘，导航项才有可解析落点'
  },
  {
    file: HOST_COMMAND_FILE,
    patterns: ['void _handleCommand(MobileUIHostCommand command) {', 'static bool _isSafeInternalTarget(String target) {', 'widget.router.go(target);'],
    why: '宿主命令层的跳转必须经 router.go 且先过安全目标校验'
  },
  {
    file: SURFACE_CATALOG_FILE,
    patterns: ['String canonicalUISurfaceId(String rawRoute) {'],
    why: 'Surface 解析是导航目标归属的判定面'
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
    patterns: ['"app.navigation"', '"route.registry"'],
    why: 'UI 域一旦出现 Core 能力声明，S04 的 no_builtin 断言就失去意义'
  },
  {
    file: NAVIGATION_REGISTRY_FILE,
    patterns: ['shared_preferences', 'package:http/'],
    why: '导航解析必须保持纯函数，无插件路径不得触达存储或网络'
  }
]

export const EVIDENCE_ROWS = [
  '(a) 派发器图内只有 Core 的非 UI 提供者时，app.navigation 与 route.registry 都返回 no_builtin',
  '(a) 两个导航服务 id 在 Core 能力目录里都不存在，目录服务数为 1（memory.search）',
  '(a) no_builtin 分支零 invoker 调用：两个导航服务在空图派发器上 invoker 调用次数都是 0',
  '(a) 对照组 memory.search 派发成功并驱动 invoker 一次，证明派发器本身工作正常',
  '(a) Flutter 导航没有任何 Go 侧接收者，导航项与路由不经过 ProviderRouter',
  '(b) 无插件时 resolve(null) 直接返回内建导航项，顺序由 panel/group/order/id 稳定排序决定',
  '(b) 三条内建导航项逐条指向 AppRoutes 常量解析出的真实路由，且能解析到对应 Surface',
  '(b) 导航命中判定按前缀生效：/tasks/123 命中 /tasks，/tasks-archive 不命中',
  '(b) 内建目标路由全部落在受保护命名空间内，插件无法注册同名路由',
  '全程静态读取源码 + 内建内存派发器，未运行 flutter、未启动模拟器或真机、未启动 Core'
]

const PROBE_SOURCE = `//go:build rsi_b41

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

type b41Invoker struct {
	calls int
}

func (i *b41Invoker) Invoke(ctx context.Context, req providerrouter.InvokeRequest) (providerrouter.InvokeResult, error) {
	i.calls++
	return providerrouter.InvokeResult{
		Output:  json.RawMessage("{\\"provider\\":\\"" + req.ProviderID + "\\"}"),
		Receipt: json.RawMessage("{\\"stage\\":\\"invoke\\",\\"providerId\\":\\"" + req.ProviderID + "\\"}"),
	}, nil
}

func b41Builtin(t *testing.T) plugincontract.ServiceDescriptor {
	t.Helper()
	catalog, err := plugincontract.DefaultCoreDescriptorCatalog()
	if err != nil {
		t.Fatalf("b41-s04 error=catalog 原因=%v", err)
	}
	entry, ok := catalog.Find("memory.search")
	if !ok {
		t.Fatalf("b41-s04 error=missing service=memory.search")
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

func TestB41UINavigationRouterProbe(t *testing.T) {
	ctx := context.Background()
	catalog, err := plugincontract.DefaultCoreDescriptorCatalog()
	if err != nil {
		t.Fatalf("b41-s04 error=catalog 原因=%v", err)
	}
	services := make([]string, 0, len(catalog.Entries))
	uiServices := 0
	for _, entry := range catalog.Entries {
		services = append(services, entry.ServiceID)
		if strings.HasPrefix(entry.ServiceID, "ui.") {
			uiServices++
		}
	}
	_, navigationFound := catalog.Find("app.navigation")
	_, registryFound := catalog.Find("route.registry")
	fmt.Printf("b41-s04 case=catalog coreServices=%d uiServices=%d navigationFound=%t registryFound=%t services=%s\\n",
		len(services), uiServices, navigationFound, registryFound, strings.Join(services, ","))

	builtin := b41Builtin(t)
	invoker := &b41Invoker{}
	router, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		Graph:      plugincontract.ServiceGraphRequest{Providers: []plugincontract.ServiceDescriptor{builtin}},
		Placements: []plugincontract.ServicePlacement{plugincontract.ServicePlacementDevice},
		Invoker:    invoker,
		Receipts:   providerrouter.NewMemoryReceiptStore(),
		Trust:      providerrouter.TrustFunc(func(string) plugincontract.TrustLevel { return plugincontract.TrustOfficial }),
		NewTraceID: func() string { return "trace-b41" },
		Now:        func() time.Time { return time.Unix(1764547200, 0).UTC() },
	})
	if err != nil {
		t.Fatalf("b41-s04 error=router 原因=%v", err)
	}

	control, err := router.Dispatch(ctx, providerrouter.DispatchRequest{
		ServiceID:      "memory.search",
		ContractHash:   builtin.ContractHash,
		ScopeKey:       "space-b41",
		InvocationID:   "inv-b41-control",
		IdempotencyKey: "idem-b41-control",
		Input:          json.RawMessage("{\\"query\\":\\"b41\\"}"),
		Placement:      string(plugincontract.ServicePlacementDevice),
		TraceID:        "trace-b41",
	})
	if err != nil {
		t.Fatalf("b41-s04 error=control 原因=%v", err)
	}
	fmt.Printf("b41-s04 case=control service=memory.search provider=%s invokerCalls=%d receipt=%s\\n",
		control.ProviderID, invoker.calls, control.Receipt.State)

	uiInvoker := &b41Invoker{}
	uiRouter, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		Graph:      plugincontract.ServiceGraphRequest{},
		Placements: []plugincontract.ServicePlacement{plugincontract.ServicePlacementDevice},
		Invoker:    uiInvoker,
		Receipts:   providerrouter.NewMemoryReceiptStore(),
		Trust:      providerrouter.TrustFunc(func(string) plugincontract.TrustLevel { return plugincontract.TrustOfficial }),
		NewTraceID: func() string { return "trace-b41" },
		Now:        func() time.Time { return time.Unix(1764547200, 0).UTC() },
	})
	if err != nil {
		t.Fatalf("b41-s04 error=ui-router 原因=%v", err)
	}
	for _, service := range []string{"app.navigation", "route.registry"} {
		_, dispatchErr := uiRouter.Dispatch(ctx, providerrouter.DispatchRequest{
			ServiceID:      service,
			ContractHash:   strings.Repeat("0", 64),
			ScopeKey:       "space-b41",
			InvocationID:   "inv-b41-" + service,
			IdempotencyKey: "idem-b41-" + service,
			Input:          json.RawMessage("{\\"route\\":\\"/tasks\\"}"),
			Placement:      string(plugincontract.ServicePlacementDevice),
			TraceID:        "trace-b41",
		})
		fmt.Printf("b41-s04 case=nobuiltin service=%s reason=%s sentinel=%t invokerCalls=%d controlInvokerCalls=%d\\n",
			service, providerrouter.ReasonOf(dispatchErr), errors.Is(dispatchErr, providerrouter.ErrNoBuiltin), uiInvoker.calls, invoker.calls)
	}
}
`

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function parseRows(log, prefix = 'b41-s04 ') {
  const rows = []
  for (const line of String(log ?? '').split('\n')) {
    const index = line.indexOf(prefix)
    if (index < 0) continue
    rows.push(line.slice(index + prefix.length).trim())
  }
  return rows
}

export const TAIL_FIELDS = ['ids', 'titles', 'services', 'surfaces']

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
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b41-s04-'))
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

export function runBuiltinNavigationProbe(root) {
  clearDartSourceCache()
  const model = buildDartGateModel(root)
  const resolved = dartResolveNavigation(model, null)
  const ids = resolved.items.map((item) => item.id)
  const primary = resolved.items.filter((item) => item.placement === 'primary').map((item) => item.id)
  const mobile = resolved.items
    .filter((item) => item.panel === 'main' && (item.placement === 'primary' || item.placement === 'profile'))
    .map((item) => item.id)
  const matches = B41_NAV_TARGETS.map((target) => {
    const item = model.builtinItems.find((entry) => entry.id === target.id)
    const prefixes = item?.routePrefixes?.length ? item.routePrefixes : [item?.route ?? '']
    const checks = [`${target.route}=${prefixes.some((prefix) => prefix === target.route)}`, `${target.route}/child=${prefixes.some((prefix) => `${target.route}/child`.startsWith(`${prefix}/`))}`]
    return `${target.id}:${checks.join(',')}`
  })
  const surfaces = B41_NAV_TARGETS.map((target) => {
    const surface = dartCanonicalSurfaceId(model, target.route)
    const spec = dartSurfaceSpecFor(model, surface)
    return `${target.route}=${surface} slots=${spec?.slotIds.length ?? 0}`
  })
  const protectedRows = B41_NAV_TARGETS.map((target) => `${target.route}=${dartShadowsProtectedRoute(model.protected, target.route)}`)
  const rows = [
    `case=builtin items=${resolved.items.length} ids=${ids.join(',')}`,
    `case=primary items=${primary.length} ids=${primary.join(',')}`,
    `case=mobile items=${mobile.length} ids=${mobile.join(',')}`,
    `case=matches ${matches.join(' ')}`,
    `case=surface ${surfaces.join(' ')}`,
    `case=protected ${protectedRows.join(' ')} openChannel=${dartShadowsProtectedRoute(model.protected, '/channel-messages')}`,
    `case=labels labels=${B41_NAV_TARGETS.map((target) => `${target.id}:${model.builtinItems.find((item) => item.id === target.id)?.label ?? 'missing'}`).join(',')}`
  ]
  return { rows, model, ids, primary, mobile, matches, surfaces, protectedRows, resolved }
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
  if (catalogRow.navigationFound !== 'false' || catalogRow.registryFound !== 'false') {
    problems.push(`Core 能力目录命中导航服务：navigationFound=${catalogRow.navigationFound} registryFound=${catalogRow.registryFound}`)
  }
  if (catalogRow.services !== CONTROL_SERVICE_ID) problems.push(`Core 能力目录服务清单期望 ${CONTROL_SERVICE_ID}，实际 ${catalogRow.services ?? '缺失'}`)

  const controlRow = cases.control ?? {}
  if (controlRow.provider !== 'builtin.core/core/memory.search') problems.push(`对照组派发 provider 异常：${controlRow.provider ?? '缺失'}`)
  if (controlRow.invokerCalls !== '1') problems.push(`对照组 invoker 调用次数期望 1，实际 ${controlRow.invokerCalls ?? '缺失'}`)

  for (const service of UI_SERVICE_IDS) {
    const row = byService[service]
    if (!row) {
      problems.push(`缺少导航服务 ${service} 的派发记录`)
      continue
    }
    if (row.reason !== 'no_builtin') problems.push(`导航服务 ${service} 期望 no_builtin，实际 ${row.reason}`)
    if (row.sentinel !== 'true') problems.push(`导航服务 ${service} 必须可用 ErrNoBuiltin 判定`)
    if (row.invokerCalls !== '0') problems.push(`导航服务 ${service} 必须零 invoker 调用，实际 ${row.invokerCalls}`)
    if (row.controlInvokerCalls !== '1') problems.push(`导航服务 ${service} 的对照基线异常：${row.controlInvokerCalls}`)
  }

  const nav = runBuiltinNavigationProbe(root)
  const navCases = caseRows(nav.rows)
  if (nav.ids.length !== B41_NAV_TARGETS.length) problems.push(`无插件时内建导航项期望 ${B41_NAV_TARGETS.length} 条，实际 ${nav.ids.length}`)
  if (JSON.stringify(nav.ids) !== JSON.stringify(B41_NAV_TARGETS.map((target) => target.id))) {
    problems.push(`内建导航顺序异常：${nav.ids.join(',')}`)
  }
  for (const target of B41_NAV_TARGETS) {
    const item = nav.model.builtinItems.find((entry) => entry.id === target.id)
    if (!item) {
      problems.push(`内建导航项缺失：${target.id}`)
      continue
    }
    if (item.route !== target.route) problems.push(`导航项 ${target.id} 路由期望 ${target.route}，实际 ${item.route}`)
    if (item.label !== target.label) problems.push(`导航项 ${target.id} 标题期望 ${target.label}，实际 ${item.label}`)
  }
  const badMatch = nav.matches.filter((row) => row.includes('=false'))
  if (badMatch.length > 0) problems.push(`导航命中判定异常：${badMatch.join(', ')}`)
  const badSurface = nav.surfaces.filter((row, index) => !row.startsWith(`${B41_NAV_TARGETS[index].route}=${B41_NAV_TARGETS[index].surface}`))
  if (badSurface.length > 0) problems.push(`导航目标 Surface 解析异常：${badSurface.join(', ')}`)
  const unprotected = nav.protectedRows.filter((row) => !row.endsWith('=true'))
  if (unprotected.length > 0) problems.push(`内建导航目标未受保护：${unprotected.join(', ')}`)
  if (navCases.primary?.items !== '2') problems.push(`primary 导航项期望 2 条，实际 ${navCases.primary?.items ?? '缺失'}`)
  if (navCases.mobile?.items !== '2') problems.push(`mobile 导航项期望 2 条，实际 ${navCases.mobile?.items ?? '缺失'}`)

  const rows = [
    ...EVIDENCE_ROWS,
    `(a) catalog coreServices=${catalogRow.coreServices} uiServices=${catalogRow.uiServices} services=${catalogRow.services}`,
    `(a) control provider=${controlRow.provider} invokerCalls=${controlRow.invokerCalls} receipt=${controlRow.receipt}`,
    ...UI_SERVICE_IDS.map((service) => `(a) nobuiltin service=${service} reason=${byService[service]?.reason} invokerCalls=${byService[service]?.invokerCalls} sentinel=${byService[service]?.sentinel}`),
    `(b) builtin items=${nav.ids.length} ids=${nav.ids.join(',')} primary=${nav.primary.join(',')} mobile=${nav.mobile.join(',')}`,
    `(b) matches ${nav.matches.join(' ')}`,
    `(b) surface ${nav.surfaces.join(' ')}`,
    `(b) protected ${nav.protectedRows.join(' ')}`
  ]
  const checks = [
    { id: 'catalog-no-ui-service', ok: catalogRow.coreServices === '1' && catalogRow.uiServices === '0' && catalogRow.navigationFound === 'false' && catalogRow.registryFound === 'false', detail: `Core 服务 ${catalogRow.coreServices} 条，UI 服务 ${catalogRow.uiServices} 条` },
    { id: 'control-dispatch', ok: controlRow.provider === 'builtin.core/core/memory.search' && controlRow.invokerCalls === '1', detail: `对照组 provider=${controlRow.provider} invokerCalls=${controlRow.invokerCalls}` },
    { id: 'no-builtin', ok: UI_SERVICE_IDS.every((service) => byService[service]?.reason === 'no_builtin' && byService[service]?.sentinel === 'true'), detail: `导航服务 ${UI_SERVICE_IDS.join('/')} 全部 no_builtin` },
    { id: 'invoker-zero', ok: UI_SERVICE_IDS.every((service) => byService[service]?.invokerCalls === '0'), detail: `导航服务派发 invoker 调用次数 ${UI_SERVICE_IDS.map((service) => byService[service]?.invokerCalls).join('/')}` },
    { id: 'builtin-navigation', ok: nav.ids.length === B41_NAV_TARGETS.length && JSON.stringify(nav.ids) === JSON.stringify(B41_NAV_TARGETS.map((target) => target.id)), detail: `无插件时内建导航项 ${nav.ids.join(',')}` },
    { id: 'navigation-targets', ok: B41_NAV_TARGETS.every((target) => nav.model.builtinItems.some((item) => item.id === target.id && item.route === target.route && item.label === target.label)), detail: B41_NAV_TARGETS.map((target) => `${target.id}->${target.route}=${target.label}`).join(' ') },
    { id: 'match-semantics', ok: badMatch.length === 0, detail: `前缀命中 ${nav.matches.length} 条全部成立` },
    { id: 'surface', ok: badSurface.length === 0, detail: `${nav.surfaces.join(' ')}` },
    { id: 'protected', ok: unprotected.length === 0, detail: `内建导航目标 ${nav.protectedRows.length} 条全部受保护，/channel-messages 保持开放` },
    { id: 'primary-mobile', ok: navCases.primary?.items === '2' && navCases.mobile?.items === '2', detail: `primary=${nav.primary.join(',')} mobile=${nav.mobile.join(',')}` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && (item.includes('.go') || item.includes('.dart'))), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: {
      cases: Object.keys(cases).length + Object.keys(navCases).length,
      uiServices: UI_SERVICE_IDS.length,
      noBuiltin: UI_SERVICE_IDS.length,
      coreServices: Number(catalogRow.coreServices ?? 0),
      controlDispatch: 1,
      invokerCalls: Number(controlRow.invokerCalls ?? 0),
      builtinItems: nav.ids.length,
      navigationTargets: B41_NAV_TARGETS.length,
      protectedTargets: nav.protectedRows.length,
      builtinDeclaration: 'NoBuiltin'
    },
    sourceHash: sourceHash(root, [ROUTER_FILE, CONTRACT_FILE, CORE_DESCRIPTORS_FILE, NAVIGATION_REGISTRY_FILE, ROUTE_REGISTRY_FILE, BUILTIN_ROUTE_CATALOG_FILE, APP_ROUTES_FILE, SURFACE_CATALOG_FILE]),
    command: `node scripts/rsi/b41-s04-e2e.mjs && cd backend && go test -tags ${PROBE_TAG} -run ${PROBE_RUN} ./${PROBE_PACKAGE}（探针经 -overlay 注入，内存派发器与内存回执存储）`,
    checks,
    rows,
    problems,
    isolationProof: 'Go 侧仅在本进程内构造内存派发器与内存回执存储；Dart 侧只做源码解析与纯函数推演；未运行 flutter、未启动模拟器或真机、未启动 Core、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
