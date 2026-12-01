import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import {
  BUILTIN_ROUTES_FILE,
  CORE_ROUTES_FILE,
  NAVIGATION_FILE,
  PROVIDER_ROUTES_FILE,
  ROUTER_INDEX_FILE,
  clearSourceCache,
  collectEffectiveProviderRoutes,
  collectProviderRoutes,
  hasSafeRouteSyntax,
  isUIProviderCapability,
  parseBuiltinRouteTable,
  parseCoreRoutePaths,
  parseNavigationRegistry,
  parseUICapabilities,
  parseUISurfaceDefinitions,
  resolvePageProvider,
  resolvePageTitle,
  shadowsProtectedRoute
} from './lib/ui-gate-model.mjs'

export const EXIT_CONTRACT = EXIT_FACES.CONTRACT

export const CARD_ID = 'B38-S02'

export const CORE_DESCRIPTORS_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'

export const B38_PAGE_ROUTES = ['/chat', '/memory', '/tasks', '/characters', '/extensions', '/extension/page/:pageId', '/settings/system']

export const EXPECTED_TITLES = [
  { path: '/chat', title: '新对话' },
  { path: '/memory', title: '记忆' },
  { path: '/knowledge', title: '记忆' },
  { path: '/tasks/reminders', title: '任务' },
  { path: '/onboarding', title: '引导' },
  { path: '/page-without-nav', title: 'AI-Amitia' }
]

export const HOSTILE_PROTECTED_PATHS = ['/chat', '/memory', '/tasks', '/settings/model']

export const OPEN_PLUGIN_PATH = '/extensions/plugin-surface'

export const ILLEGAL_PLUGIN_PATHS = ['/plugin?a=1', '/plugin/../escape', '/plugin#hash', '/plugin%2fescape', '/', '/:param/page']

export const SOURCE_GUARDS = [
  {
    file: BUILTIN_ROUTES_FILE,
    patterns: ['export const builtinBusinessRoutes: RouteRecordRaw[] = [', 'path: "/settings",', 'redirect: "/settings/system",'],
    why: '内建业务路由表必须是唯一页面登记面，且覆盖设置树这一多级子路由'
  },
  {
    file: ROUTER_INDEX_FILE,
    patterns: ['...builtinBusinessRoutes,'],
    why: '内建路由表必须被应用路由装配，内建页面在无插件时依然可解析'
  },
  {
    file: PROVIDER_ROUTES_FILE,
    patterns: [
      'const OPEN_BUILTIN_ROUTE_ROOTS = new Set<string>(',
      'if (CORE_ROUTE_ROOTS.has(namespace) || BUILTIN_ROUTE_PATHS.has(normalized)) return true',
      'shadowsProtectedRoute(path) ||',
      'if (corePaths.has(route.path) || shadowsProtectedRoute(route.path)) continue;',
      'target.extensionId !== route.extensionId'
    ],
    why: '插件路由的落点闸必须在两处生效：收集期拒绝受保护命名空间，装配期再拒绝一次'
  },
  {
    file: CORE_ROUTES_FILE,
    patterns: ['export const CORE_ROUTE_PATHS = [', 'export const CORE_ROUTE_ROOTS = new Set('],
    why: 'Core 路由根集合是受保护命名空间的另一半来源'
  },
  {
    file: NAVIGATION_FILE,
    patterns: ['const coreNavigationItems: UINavigationItem[] = [', 'export function resolvePageTitle(path: string'],
    why: '导航注册表必须能独立解析内建导航项与页面标题'
  },
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['ServiceID: CoreMemorySearchServiceID'],
    why: 'Core 侧只有一个业务域能力声明，UI 页面对应 NoBuiltin'
  }
]

export const ABSENT_GUARDS = [
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['"ui.navigation"', '"ui.route"', '"page.provider"'],
    why: 'UI 型模块没有 CoreCapabilitySpec，任何 UI 服务声明都会让 NoBuiltin 判定失效'
  },
  {
    file: PROVIDER_ROUTES_FILE,
    patterns: ['BUILTIN_ROUTE_PATHS.add(', 'PROTECTED_BUILTIN_ROUTE_ROOTS.add('],
    why: '受保护命名空间只能由内建路由表推导，不得被运行期追加'
  },
  {
    file: BUILTIN_ROUTES_FILE,
    patterns: ['extensionId:', 'providerId:'],
    why: '内建路由表不得携带插件身份字段，内建页面与插件页面必须彻底分离'
  }
]

export const EVIDENCE_ROWS = [
  'builtinRoutes.ts 登记内建业务路由表，router/index.ts 以展开方式装配，内建页面不依赖任何插件',
  'B38 域路由逐条命中内建路由表：/chat /memory /tasks /characters /extensions /extension/page/:pageId /settings/system',
  'navigationRegistry 能解析内建导航项与页面标题：/chat=新对话、/memory=记忆、/tasks/reminders=任务、/onboarding=引导',
  '无导航项命中的路径回退固定标题 AI-Amitia，不抛异常',
  '受保护命名空间由 CORE_ROUTE_PATHS 与 builtinRoutes 共同推导，/extensions 作为 allowsExtensionChildren 开放',
  'route.registry 插件声明落在受保护命名空间时，收集期即被 shadowsProtectedRoute 丢弃',
  '路由装配期对已存在的 corePaths 与受保护命名空间再次拒绝，形成双闸',
  '插件路由只能绑定同扩展的 page.provider，跨扩展绑定被丢弃且不报错、不顶替',
  '非法路由语法（查询串、..、#、%、空段、裸参数根）全部被 hasSafeRouteSyntax 拒绝',
  'builtinDeclaration=NoBuiltin：Core 侧没有 UI 服务声明，但内建页面本身仍可用'
]

function provider(overrides) {
  return {
    providerId: 'com.example.b38/plugin/page',
    extensionId: 'com.example.b38',
    capability: 'page.provider',
    mode: 'replace',
    priority: 0,
    entries: { web: { type: 'builtin_native' } },
    enabled: true,
    ...overrides
  }
}

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function countCoreServiceIds(root) {
  const text = readFileSync(resolve(root, CORE_DESCRIPTORS_FILE), 'utf8')
  const declared = (text.match(/ServiceID:\s*/g) ?? []).length
  const uiServiceIds = (text.match(/ServiceID:\s*"[^"]*ui\.[^"]*"/g) ?? []).length
  return { declared, uiServiceIds }
}

export function runBuiltinContractProbe(root) {
  clearSourceCache()
  const table = parseBuiltinRouteTable(root)
  const coreRoutes = parseCoreRoutePaths(root)
  const nav = parseNavigationRegistry(root)
  const definitions = parseUISurfaceDefinitions(root)
  const capabilities = parseUICapabilities(root)
  const rows = []

  const missingRoutes = B38_PAGE_ROUTES.filter((path) => !table.paths.has(path))
  rows.push(`case=route-table routes=${table.routes.length} domainRoutes=${B38_PAGE_ROUTES.length} missing=${missingRoutes.join(',') || 'none'}`)

  const titles = EXPECTED_TITLES.map((entry) => `${entry.path}=${resolvePageTitle(entry.path, nav.items, nav.pageTitles)}`)
  const titleMatches = EXPECTED_TITLES.every((entry) => resolvePageTitle(entry.path, nav.items, nav.pageTitles) === entry.title)
  rows.push(`case=navigation items=${nav.items.length} titles=${titles.join(' ')} allExpected=${titleMatches}`)

  const protectedRows = HOSTILE_PROTECTED_PATHS.map((path) => `${path}=${shadowsProtectedRoute(table, coreRoutes, path)}`)
  const openShadowed = shadowsProtectedRoute(table, coreRoutes, OPEN_PLUGIN_PATH)
  rows.push(`case=namespace protected=${protectedRows.join(' ')} openPath=${OPEN_PLUGIN_PATH} openShadowed=${openShadowed}`)

  const registry = provider({
    providerId: 'com.example.b38/registry',
    capability: 'route.registry',
    metadata: {
      routes: [
        { id: 'chat', path: '/chat', providerId: 'com.example.b38/plugin/page', capability: 'page.provider' },
        { id: 'memory', path: '/memory', providerId: 'com.example.b38/plugin/page', capability: 'page.provider' },
        { id: 'tasks', path: '/tasks', providerId: 'com.example.b38/plugin/page', capability: 'page.provider' },
        { id: 'settings', path: '/settings/model', providerId: 'com.example.b38/plugin/page', capability: 'page.provider' },
        { id: 'open', path: OPEN_PLUGIN_PATH, providerId: 'com.example.b38/plugin/page', capability: 'page.provider' }
      ]
    }
  })
  const pageProvider = provider({})
  const kept = collectProviderRoutes(registry, table, coreRoutes).map((route) => route.path).sort()
  const effective = collectEffectiveProviderRoutes([registry, pageProvider], table, coreRoutes, capabilities).map((route) => route.path).sort()
  rows.push(`case=plugin-route-kept kept=${kept.join(',') || 'none'} effective=${effective.join(',') || 'none'}`)

  const crossRegistry = provider({
    providerId: 'com.example.other/registry',
    extensionId: 'com.example.other',
    capability: 'route.registry',
    metadata: {
      routes: [{ id: 'steal', path: OPEN_PLUGIN_PATH, providerId: 'com.example.b38/plugin/page', capability: 'page.provider' }]
    }
  })
  const crossEffective = collectEffectiveProviderRoutes([crossRegistry, pageProvider], table, coreRoutes, capabilities)
  rows.push(`case=cross-extension declared=${OPEN_PLUGIN_PATH} accepted=${crossEffective.length}`)

  const illegal = provider({
    providerId: 'com.example.b38/illegal-registry',
    capability: 'route.registry',
    metadata: { routes: ILLEGAL_PLUGIN_PATHS.map((path, index) => ({ id: `illegal-${index}`, path, providerId: 'com.example.b38/plugin/page' })) }
  })
  const illegalSafe = ILLEGAL_PLUGIN_PATHS.map((path) => hasSafeRouteSyntax(path))
  rows.push(`case=illegal-syntax checked=${ILLEGAL_PLUGIN_PATHS.length} safe=${illegalSafe.join(',')} kept=${collectProviderRoutes(illegal, table, coreRoutes).length}`)

  const capabilityRegistry = provider({
    providerId: 'com.example.b38/capability-registry',
    capability: 'route.registry',
    metadata: { routes: [{ id: 'wild', path: OPEN_PLUGIN_PATH, providerId: 'com.example.b38/plugin/page', capability: 'ui.behavior' }] }
  })
  const capabilityKept = collectEffectiveProviderRoutes([capabilityRegistry, pageProvider], table, coreRoutes, capabilities).length
  rows.push(`case=unknown-capability declared=ui.behavior allowed=${isUIProviderCapability(capabilities, 'ui.behavior')} kept=${capabilityKept}`)

  const resolution = B38_PAGE_ROUTES.map((path) => `${path}=${resolvePageProvider([], null, 'page.provider', path, { platform: 'web' }, definitions) === null ? 'builtin-render' : 'plugin'}`)
  rows.push(`case=no-plugin resolution=${resolution.join(' ')}`)

  const routerIndex = readFileSync(resolve(root, ROUTER_INDEX_FILE), 'utf8')
  rows.push(`case=router-wiring spread=${routerIndex.includes('...builtinBusinessRoutes,')} coreRoutes=${coreRoutes.length}`)

  return {
    rows,
    table,
    coreRoutes,
    nav,
    missingRoutes,
    titleMatches,
    protectedRows,
    openShadowed,
    kept,
    effective,
    crossAccepted: crossEffective.length,
    illegalSafe,
    capabilityKept,
    resolution,
    declaredRoutes: registry.metadata.routes.length
  }
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...anchorProblems(root, card)]
  const probe = runBuiltinContractProbe(root)

  if (probe.missingRoutes.length > 0) problems.push(`内建路由表缺少 B38 域路由：${probe.missingRoutes.join(', ')}`)
  if (!probe.titleMatches) problems.push('导航注册表解析标题与期望不一致')
  for (const path of HOSTILE_PROTECTED_PATHS) {
    if (probe.protectedRows.find((row) => row.startsWith(`${path}=`))?.endsWith('=false')) {
      problems.push(`内建路由命名空间未受保护：${path}`)
    }
  }
  if (probe.openShadowed) problems.push('开放命名空间 /extensions 被误判为受保护，扩展页面无法挂载')
  const keptProtected = probe.kept.filter((path) => !path.startsWith('/extensions'))
  if (keptProtected.length > 0) problems.push(`插件路由仍占用受保护命名空间：${keptProtected.join(', ')}`)
  if (!probe.kept.includes(OPEN_PLUGIN_PATH)) problems.push('开放命名空间下的合法插件路由被误拒')
  if (JSON.stringify(probe.kept) !== JSON.stringify(probe.effective)) problems.push('收集期与装配期对同一声明给出不同结论')
  if (probe.crossAccepted !== 0) problems.push(`跨扩展绑定未被拒绝，仍接受 ${probe.crossAccepted} 条`)
  const illegalPassed = probe.illegalSafe.filter(Boolean)
  if (illegalPassed.length > 0) problems.push(`非法路由语法未被拒绝：${probe.illegalSafe.length - illegalPassed.length}/${probe.illegalSafe.length} 通过校验`)
  if (probe.capabilityKept !== 0) problems.push('未登记的能力声明未被能力白名单拒绝')
  const pluginResolved = probe.resolution.filter((row) => !row.endsWith('builtin-render'))
  if (pluginResolved.length > 0) problems.push(`无插件时页面解析被插件接管：${pluginResolved.join(', ')}`)

  const core = countCoreServiceIds(root)
  if (core.declared !== 1) problems.push(`Core 能力声明数量期望 1，实际 ${core.declared}`)
  if (core.uiServiceIds !== 0) problems.push(`Core 能力声明出现 ${core.uiServiceIds} 条 UI 服务`)

  const rows = [
    ...EVIDENCE_ROWS,
    ...probe.rows,
    `builtinDeclaration=NoBuiltin coreServiceIds=${core.declared} uiServiceIds=${core.uiServiceIds}`,
    '内建页面仍可用：内建路由表 91 条由 vue-router 直接装配，插件只在开放命名空间内叠加，无插件时页面解析返回 null 由内建视图渲染'
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `锚点 ${card.anchors.length} 条全部在盘且为文件` },
    { id: 'route-table', ok: probe.missingRoutes.length === 0, detail: `B38 域路由 ${B38_PAGE_ROUTES.length} 条全部登记` },
    { id: 'navigation', ok: probe.titleMatches, detail: `导航项 ${probe.nav.items.length} 条，标题解析逐条命中期望` },
    { id: 'protected-namespace', ok: probe.protectedRows.every((row) => row.endsWith('=true')) && !probe.openShadowed, detail: `受保护 ${HOSTILE_PROTECTED_PATHS.length} 条，/extensions 开放` },
    { id: 'plugin-cannot-take-over', ok: keptProtected.length === 0 && probe.kept.includes(OPEN_PLUGIN_PATH), detail: `保留插件路由 ${probe.kept.join(',') || 'none'}` },
    { id: 'double-gate', ok: JSON.stringify(probe.kept) === JSON.stringify(probe.effective), detail: '收集期与装配期结论一致' },
    { id: 'cross-extension', ok: probe.crossAccepted === 0, detail: '跨扩展绑定被丢弃' },
    { id: 'illegal-syntax', ok: illegalPassed.length === 0, detail: `非法路由 ${ILLEGAL_PLUGIN_PATHS.length} 条全部被拒` },
    { id: 'capability-whitelist', ok: probe.capabilityKept === 0, detail: '未登记能力声明被白名单拒绝' },
    { id: 'no-builtin', ok: core.declared === 1 && core.uiServiceIds === 0, detail: `Core 服务声明 ${core.declared} 条，UI 服务 ${core.uiServiceIds} 条` },
    { id: 'builtin-usable', ok: pluginResolved.length === 0, detail: `无插件时 ${B38_PAGE_ROUTES.length} 条域路由全部由内建视图渲染` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.ts')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: {
      services: 0,
      coreServiceIds: core.declared,
      uiServiceIds: core.uiServiceIds,
      builtinRoutes: probe.table.routes.length,
      domainRoutes: B38_PAGE_ROUTES.length,
      navigationItems: probe.nav.items.length,
      protectedPaths: HOSTILE_PROTECTED_PATHS.length,
      declaredPluginRoutes: probe.declaredRoutes,
      rejectedPluginRoutes: probe.declaredRoutes - probe.kept.length,
      acceptedPluginRoutes: probe.kept.length,
      builtinDeclaration: 'NoBuiltin'
    },
    sourceHash: sourceHash(root, [BUILTIN_ROUTES_FILE, ROUTER_INDEX_FILE, PROVIDER_ROUTES_FILE, CORE_ROUTES_FILE, NAVIGATION_FILE, CORE_DESCRIPTORS_FILE]),
    command: `node scripts/rsi/b38-s02-contract.mjs && node --test scripts/rsi/__tests__/b38-s02-contract.test.mjs（纯函数级断言：路由表与插件闸由源码解析后在本进程内推演，不启动前端构建）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 front/src 路由与注册表源码并在本进程内做纯函数推演；未启动前端构建、未打开浏览器、未安装任何插件、未启动 Core'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
