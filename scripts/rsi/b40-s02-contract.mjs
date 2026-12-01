import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import {
  BUILTIN_ROUTES_FILE,
  CORE_ROUTES_FILE,
  NAVIGATION_FILE,
  PAGE_PROVIDER_FILE,
  PROVIDER_ROUTES_FILE,
  ROUTER_INDEX_FILE,
  UI_TYPES_FILE,
  canonicalUISurfaceId,
  clearSourceCache,
  collectProviderRoutes,
  parseBuiltinRouteTable,
  parseCoreRoutePaths,
  parseNavigationRegistry,
  parseUICapabilities,
  parseUISurfaceDefinitions,
  resolvePageProvider,
  resolvePageTitle,
  shadowsProtectedRoute
} from './lib/ui-gate-model.mjs'
import {
  CLIENT_RUNTIME_FILE,
  EXTENSION_PAGE_HOST_FILE,
  clearSlotCache,
  clientContributionIssue,
  parseHostSlotInventory,
  slotDeclarationIssue
} from './lib/ui-slot-model.mjs'

export const EXIT_CONTRACT = EXIT_FACES.CONTRACT

export const CARD_ID = 'B40-S02'

export const CORE_DESCRIPTORS_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'

export const DOMAIN_PAGE_ROUTE = '/extension/page/:pageId'

export const DOMAIN_PAGE_URL = '/extension/page/rsi-b40-page'

export const DOMAIN_CONTAINER_ROUTE = '/extensions'

export const DOMAIN_SURFACE = 'surface.extension'

export const OPEN_PLUGIN_PATH = '/extensions/plugin-surface'

export const HOSTILE_PLUGIN_PATHS = ['/extension/page/rsi-b40-page', '/extensions', '/chat', '/settings/model']

export const EXPECTED_TITLES = [
  { path: '/chat', title: '新对话' },
  { path: '/memory', title: '记忆' },
  { path: '/extensions', title: 'AI-Amitia' },
  { path: '/extension/page/rsi-b40-page', title: 'AI-Amitia' }
]

export const SOURCE_GUARDS = [
  {
    file: BUILTIN_ROUTES_FILE,
    patterns: [
      '{ path: "/extension/page/:pageId", name: "extensionPage", component: () => import("@/components/extension/ExtensionPageHost.vue")',
      '{ path: "/extensions", name: "extensionsHub", component: () => import("@/views/SectionLandingView.vue")',
      'meta: { requiresAuth: true, allowsExtensionChildren: true }'
    ],
    why: '插件页面宿主本身必须是内建路由表里的一条普通路由，否则无插件时页面无处渲染'
  },
  {
    file: ROUTER_INDEX_FILE,
    patterns: ['...builtinBusinessRoutes,'],
    why: '内建路由必须被应用路由装配，内建扩展页在无插件时依然可解析'
  },
  {
    file: PROVIDER_ROUTES_FILE,
    patterns: [
      'if (CORE_ROUTE_ROOTS.has(namespace) || BUILTIN_ROUTE_PATHS.has(normalized)) return true',
      'shadowsProtectedRoute(path) ||',
      'if (corePaths.has(route.path) || shadowsProtectedRoute(route.path)) continue;'
    ],
    why: '插件路由落点闸必须在收集期与装配期各生效一次，否则插件可顶掉内建扩展页路由'
  },
  {
    file: PAGE_PROVIDER_FILE,
    patterns: ['const builtin = providers.find(', 'if (routeCandidates.length > 0) return routeCandidates[0];', 'return builtin;'],
    why: '页面提供者解析必须保留内建优先与回落，未授权候选不得顶替'
  },
  {
    file: CLIENT_RUNTIME_FILE,
    patterns: [
      'if (!parentDefinition) throw new Error(`client slot ${normalizedSlotId} is not declared`);',
      'if (!clientScopeCanContain(parentDefinition.scope ?? "root", child.scope ?? parentDefinition.scope ?? "root", child.allowRootChild)) {'
    ],
    why: '插槽归属闸必须在贡献注册期生效，插件不得向未声明的宿主插槽注入'
  },
  {
    file: EXTENSION_PAGE_HOST_FILE,
    patterns: ['slot-id="extension.page.main"', 'data-amitia-surface="plugin.page.main"', ':contribution-id="pageContribution.contributionId"'],
    why: '内建扩展页宿主必须把插件内容限制在固定插槽与错误边界内'
  },
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['ServiceID: CoreMemorySearchServiceID'],
    why: 'Core 侧只有一个业务域能力声明，插件 UI 宿主对应 NoBuiltin'
  }
]

export const ABSENT_GUARDS = [
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['"extension.page"', '"page.provider"'],
    why: 'UI 型模块没有 CoreCapabilitySpec，任何 UI 服务声明都会让 NoBuiltin 判定失效'
  },
  {
    file: BUILTIN_ROUTES_FILE,
    patterns: ['extensionId:', 'providerId:', 'trustLevel:'],
    why: '内建路由表不得携带插件身份字段，内建页面与插件页面必须彻底分离'
  },
  {
    file: PROVIDER_ROUTES_FILE,
    patterns: ['BUILTIN_ROUTE_PATHS.add(', 'PROTECTED_BUILTIN_ROUTE_ROOTS.add('],
    why: '受保护命名空间只能由内建路由表推导，不得被运行期追加'
  }
]

export const EVIDENCE_ROWS = [
  'builtinRoutes.ts 把 /extension/page/:pageId 登记为普通内建路由，组件就是 ExtensionPageHost.vue',
  'router/index.ts 以展开方式装配内建业务路由，内建扩展页不依赖任何插件',
  '导航注册表能解析本域目标：/extensions 与 /extension/page/:pageId 都有标题（无导航项时回退 AI-Amitia），不抛异常',
  'Surface 目录把 /extension/page/* 归入 surface.extension，插件页面声明必须命中该 Surface 才能被选中',
  '/extension 根命名空间受保护，插件无法在其中注册同名路由；/extensions 保持开放，插件子路由可挂载',
  '插件 route.registry 声明落在受保护命名空间时，收集期即被 shadowsProtectedRoute 丢弃，装配期再拒绝一次',
  '插件 page.provider 未授权或未命中 Surface 时，resolvePageProvider 回落到内建提供者或 null，页面由内建视图渲染',
  '插件向未声明的宿主插槽注入时被 clientPluginRuntime 以 client slot ... is not declared 原样拒绝',
  '插件声明他人父插槽的子插槽时被以 child slot ... belongs to ..., not ... 原样拒绝，插槽归属不可跨贡献转移',
  'builtinDeclaration=NoBuiltin：Core 侧没有插件 UI 宿主服务声明，但内建扩展页与容器页本身仍可用'
]

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function countCoreServiceIds(root) {
  const text = readFileSync(resolve(root, CORE_DESCRIPTORS_FILE), 'utf8')
  const declared = (text.match(/ServiceID:\s*/g) ?? []).length
  const uiServiceIds = (text.match(/ServiceID:\s*"[^"]*ui\.[^"]*"/g) ?? []).length
  const hostServiceIds = (text.match(/ServiceID:\s*"(?:extension\.page|page\.provider)"/g) ?? []).length
  return { declared, uiServiceIds, hostServiceIds }
}

function provider(overrides) {
  return {
    providerId: 'com.example.b40/plugin/page',
    extensionId: 'com.example.b40',
    capability: 'page.provider',
    mode: 'replace',
    priority: 0,
    entries: { web: { type: 'builtin_native' } },
    enabled: true,
    ...overrides
  }
}

export function runBuiltinContractProbe(root) {
  clearSourceCache()
  clearSlotCache()
  const table = parseBuiltinRouteTable(root)
  const coreRoutes = parseCoreRoutePaths(root)
  const nav = parseNavigationRegistry(root)
  const definitions = parseUISurfaceDefinitions(root)
  const capabilities = parseUICapabilities(root)
  const inventory = parseHostSlotInventory(root)
  const rows = []

  const domainRoute = table.byPath.get(DOMAIN_PAGE_ROUTE) ?? null
  rows.push(
    `case=route-table routes=${table.routes.length} domainRoute=${domainRoute ? 'present' : 'missing'} component=${domainRoute?.component ?? 'none'} container=${table.paths.has(DOMAIN_CONTAINER_ROUTE)}`
  )

  const surface = canonicalUISurfaceId(definitions, DOMAIN_PAGE_URL)
  const containerSurface = canonicalUISurfaceId(definitions, DOMAIN_CONTAINER_ROUTE)
  rows.push(`case=surface domain=${surface} container=${containerSurface} surfaces=${definitions.length}`)

  const titles = EXPECTED_TITLES.map((entry) => `${entry.path}=${resolvePageTitle(entry.path, nav.items, nav.pageTitles)}`)
  const titleMatches = EXPECTED_TITLES.every((entry) => resolvePageTitle(entry.path, nav.items, nav.pageTitles) === entry.title)
  rows.push(`case=navigation items=${nav.items.length} titles=${titles.join(' ')} allExpected=${titleMatches}`)

  const protectedRows = HOSTILE_PLUGIN_PATHS.map((path) => `${path}=${shadowsProtectedRoute(table, coreRoutes, path)}`)
  const openShadowed = shadowsProtectedRoute(table, coreRoutes, OPEN_PLUGIN_PATH)
  rows.push(`case=namespace ${protectedRows.join(' ')} openPath=${OPEN_PLUGIN_PATH} openShadowed=${openShadowed}`)

  const hostileRegistry = provider({
    providerId: 'com.example.b40/registry',
    capability: 'route.registry',
    metadata: {
      routes: HOSTILE_PLUGIN_PATHS.map((path, index) => ({ id: `hostile-${index}`, path, providerId: 'com.example.b40/plugin/page', capability: 'page.provider' }))
    }
  })
  const keptHostile = collectProviderRoutes(hostileRegistry, table, coreRoutes).map((route) => route.path)
  rows.push(`case=hostile-route declared=${HOSTILE_PLUGIN_PATHS.length} kept=${keptHostile.join(',') || 'none'}`)

  const resolution = HOSTILE_PLUGIN_PATHS.map(
    (path) => `${path}=${resolvePageProvider([], null, 'page.provider', path, { platform: 'web' }, definitions) === null ? 'builtin-render' : 'plugin'}`
  )
  rows.push(`case=no-plugin resolution=${resolution.join(' ')}`)

  const disabledPage = provider({ enabled: false })
  const unauthorizedResolution = [DOMAIN_PAGE_URL, DOMAIN_CONTAINER_ROUTE].map(
    (path) => `${path}=${resolvePageProvider([disabledPage], null, 'page.provider', path, { platform: 'web' }, definitions) === null ? 'builtin-render' : 'plugin'}`
  )
  rows.push(`case=unauthorized-provider resolution=${unauthorizedResolution.join(' ')}`)

  const declaredSlots = new Map([
    [inventory.slots.find((slot) => slot === 'extension.page.main') ?? 'extension.page.main', { kind: 'single', scope: 'root' }],
    ['provider.page.provider', { kind: 'single', scope: 'root' }],
    ['chat.header.action', { kind: 'list', scope: 'session', parentSlotId: 'chat.sidebar.panel' }]
  ])
  const undeclared = clientContributionIssue(
    { pluginId: 'com.example.b40', slotId: 'character.detail.action', key: 'panel', component: {} },
    { declaredSlots }
  )
  const crossOwner = clientContributionIssue(
    {
      pluginId: 'com.example.b40',
      slotId: 'extension.page.main',
      key: 'panel',
      component: {},
      children: [{ slotId: 'chat.header.action', kind: 'list', scope: 'session' }]
    },
    { declaredSlots, prefixes: inventory.prefixes }
  )
  const escape = slotDeclarationIssue({ slotId: 'com.example.b40.child', parentSlotId: 'chat.header.action', scope: 'root' }, declaredSlots)
  rows.push(`case=slot-undeclared reason=${undeclared ?? 'none'}`)
  rows.push(`case=slot-cross-owner reason=${crossOwner ?? 'none'}`)
  rows.push(`case=slot-scope-escape reason=${escape ?? 'none'}`)

  const capabilityWhitelisted = capabilities.includes('page.provider') && capabilities.includes('extension.page')
  rows.push(`case=capability capabilities=${capabilities.length} pageProvider=${capabilities.includes('page.provider')} extensionPage=${capabilities.includes('extension.page')} whitelist=${capabilityWhitelisted}`)

  return {
    rows,
    table,
    nav,
    definitions,
    capabilities,
    inventory,
    domainRoute,
    surface,
    containerSurface,
    titleMatches,
    protectedRows,
    openShadowed,
    keptHostile,
    resolution,
    unauthorizedResolution,
    undeclared,
    crossOwner,
    escape
  }
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...anchorProblems(root, card)]
  const probe = runBuiltinContractProbe(root)

  if (!probe.domainRoute) problems.push(`内建路由表缺少本域页面路由：${DOMAIN_PAGE_ROUTE}`)
  if (probe.domainRoute && !String(probe.domainRoute.component ?? '').includes('ExtensionPageHost')) {
    problems.push(`本域页面路由的组件不是 ExtensionPageHost：${probe.domainRoute.component}`)
  }
  if (probe.surface !== DOMAIN_SURFACE) problems.push(`/extension/page/* 的 Surface 期望 ${DOMAIN_SURFACE}，实际 ${probe.surface}`)
  if (!probe.titleMatches) problems.push('导航注册表解析标题与期望不一致')
  for (const row of probe.protectedRows) {
    const [path, value] = row.split('=')
    if (!path.startsWith('/extension') && !path.startsWith('/chat') && !path.startsWith('/settings')) continue
    if (value !== 'true') problems.push(`内建入口未被保护命名空间覆盖：${path}`)
  }
  if (probe.openShadowed) problems.push('开放命名空间 /extensions 被误判为受保护，插件子路由无法挂载')
  if (probe.keptHostile.length > 0) problems.push(`插件路由仍占用内建命名空间：${probe.keptHostile.join(', ')}`)
  const pluginResolved = probe.resolution.filter((row) => !row.endsWith('builtin-render'))
  if (pluginResolved.length > 0) problems.push(`无插件时页面解析被插件接管：${pluginResolved.join(', ')}`)
  const unauthorizedTakeover = probe.unauthorizedResolution.filter((row) => !row.endsWith('builtin-render'))
  if (unauthorizedTakeover.length > 0) problems.push(`未授权插件接管了内建页面：${unauthorizedTakeover.join(', ')}`)
  if (probe.undeclared !== 'client slot character.detail.action is not declared') {
    problems.push(`未声明插槽的拒绝原因未逐字保留：${probe.undeclared}`)
  }
  if (probe.crossOwner !== 'child slot chat.header.action belongs to chat.sidebar.panel, not extension.page.main') {
    problems.push(`跨贡献插槽归属的拒绝原因未逐字保留：${probe.crossOwner}`)
  }
  if (probe.escape !== 'child slot com.example.b40.child cannot escape parent scope session') {
    problems.push(`插槽 scope 越界的拒绝原因未逐字保留：${probe.escape}`)
  }

  const core = countCoreServiceIds(root)
  if (core.declared !== 1) problems.push(`Core 能力声明数量期望 1，实际 ${core.declared}`)
  if (core.uiServiceIds !== 0) problems.push(`Core 能力声明出现 ${core.uiServiceIds} 条 UI 服务`)
  if (core.hostServiceIds !== 0) problems.push(`Core 能力声明出现 ${core.hostServiceIds} 条插件 UI 宿主服务`)

  const rows = [
    ...EVIDENCE_ROWS,
    ...probe.rows,
    `builtinDeclaration=NoBuiltin coreServiceIds=${core.declared} uiServiceIds=${core.uiServiceIds} hostServiceIds=${core.hostServiceIds}`,
    `内建页面仍可用：内建路由表 ${probe.table.routes.length} 条由 vue-router 直接装配，${DOMAIN_PAGE_ROUTE} 的组件就是 ExtensionPageHost.vue，无插件时页面解析返回 null 由内建视图渲染`
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `锚点 ${card.anchors.length} 条全部在盘且为文件` },
    { id: 'route-table', ok: !!probe.domainRoute && String(probe.domainRoute.component ?? '').includes('ExtensionPageHost'), detail: `本域路由 ${DOMAIN_PAGE_ROUTE} 由内建宿主组件承接` },
    { id: 'surface', ok: probe.surface === DOMAIN_SURFACE && probe.containerSurface === DOMAIN_SURFACE, detail: `页面与容器 Surface 均为 ${DOMAIN_SURFACE}` },
    { id: 'navigation', ok: probe.titleMatches, detail: `导航项 ${probe.nav.items.length} 条，本域路径标题逐条可解析` },
    { id: 'protected-namespace', ok: !probe.openShadowed && probe.protectedRows.every((row) => row.split('=')[1] === 'true' || row.startsWith(OPEN_PLUGIN_PATH)), detail: `受保护 ${HOSTILE_PLUGIN_PATHS.length} 条，/extensions 开放` },
    { id: 'plugin-cannot-take-over', ok: probe.keptHostile.length === 0, detail: `插件声明 ${HOSTILE_PLUGIN_PATHS.length} 条受保护路径，保留 ${probe.keptHostile.length} 条` },
    { id: 'slot-gates', ok: probe.undeclared === 'client slot character.detail.action is not declared' && probe.crossOwner.startsWith('child slot chat.header.action belongs to') && probe.escape.endsWith('cannot escape parent scope session'), detail: '未声明插槽、跨贡献子插槽、scope 越界三类拒绝原文一致' },
    { id: 'capability-whitelist', ok: probe.capabilities.includes('page.provider') && probe.capabilities.includes('extension.page'), detail: `UI 能力白名单 ${probe.capabilities.length} 条，含 page.provider 与 extension.page` },
    { id: 'no-builtin', ok: core.declared === 1 && core.uiServiceIds === 0 && core.hostServiceIds === 0, detail: `Core 服务声明 ${core.declared} 条，UI 服务 ${core.uiServiceIds} 条` },
    { id: 'builtin-usable', ok: pluginResolved.length === 0 && unauthorizedTakeover.length === 0, detail: `无插件与未授权两种情形下，${HOSTILE_PLUGIN_PATHS.length} 条本域路径全部由内建视图渲染` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && (item.includes('.ts') || item.includes('.vue'))), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: {
      services: 0,
      coreServiceIds: core.declared,
      uiServiceIds: core.uiServiceIds,
      hostServiceIds: core.hostServiceIds,
      builtinRoutes: probe.table.routes.length,
      domainRoute: 1,
      hostSlots: probe.inventory.slots.length,
      hostSurfaces: probe.inventory.surfaces.length,
      uiCapabilities: probe.capabilities.length,
      rejectedPluginRoutes: HOSTILE_PLUGIN_PATHS.length - probe.keptHostile.length,
      acceptedPluginRoutes: probe.keptHostile.length,
      builtinDeclaration: 'NoBuiltin'
    },
    sourceHash: sourceHash(root, [BUILTIN_ROUTES_FILE, ROUTER_INDEX_FILE, PROVIDER_ROUTES_FILE, CORE_ROUTES_FILE, NAVIGATION_FILE, PAGE_PROVIDER_FILE, UI_TYPES_FILE, CLIENT_RUNTIME_FILE, EXTENSION_PAGE_HOST_FILE, CORE_DESCRIPTORS_FILE]),
    command: `node scripts/rsi/b40-s02-contract.mjs && node --test scripts/rsi/__tests__/b40-s02-contract.test.mjs（纯函数级断言：路由表、Surface 目录与插槽闸由源码解析后在本进程内推演，不启动前端构建）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 front/src 路由、Surface 目录、插槽运行时源码并在本进程内做纯函数推演；未启动前端构建、未打开浏览器、未安装任何插件、未启动 Core'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
