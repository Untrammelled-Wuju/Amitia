import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { APP_ROUTES_FILE } from './lib/entry-scan-dart.mjs'
import {
  CORE_DESCRIPTORS_FILE,
  FLUTTER_PLATFORM,
  NAVIGATION_REGISTRY_FILE,
  ROUTE_REGISTRY_FILE,
  SURFACE_CATALOG_FILE,
  UI_PROVIDER_FILE,
  buildDartGateModel,
  clearDartSourceCache,
  dartCanonicalSurfaceId,
  dartResolveNavigation,
  dartShadowsProtectedRoute,
  dartSurfaceSpecFor
} from './lib/ui-gate-model-dart.mjs'

export const EXIT_CONTRACT = EXIT_FACES.CONTRACT

export const CARD_ID = 'B41-S02'

export const DOMAIN_TARGETS = [
  { id: 'core.tasks', route: '/tasks', label: '任务', surface: 'surface.tasks', slot: 'tasks.page.section', capability: 'page.provider' },
  { id: 'core.memory', route: '/memory-hub', label: '记忆', surface: 'surface.memory.hub', slot: 'memory.page.section', capability: 'memory.shell' },
  { id: 'core.characters', route: '/characters', label: '角色', surface: 'surface.character.list', slot: 'character.sidebar.card', capability: 'character.shell' }
]

export const EXPECTED_BUILTIN_ORDER = ['core.memory', 'core.tasks', 'core.characters']

export const MATCH_CASES = [
  { id: 'core.tasks', location: '/tasks', expected: true },
  { id: 'core.tasks', location: '/tasks/123', expected: true },
  { id: 'core.tasks', location: '/tasks-archive', expected: false },
  { id: 'core.memory', location: '/tasks', expected: false },
  { id: 'core.memory', location: '/memory-hub', expected: true },
  { id: 'core.characters', location: '/characters', expected: true },
  { id: 'core.characters', location: '/characters/42', expected: true }
]

export const HOSTILE_NAV_ROUTES = ['/tasks', '/memory-hub', '/characters']

export const EXTRA_NAV_ROUTE = '/chat'

export const SOURCE_GUARDS = [
  {
    file: NAVIGATION_REGISTRY_FILE,
    patterns: [
      'static const List<UINavigationItem> builtinItems = <UINavigationItem>[',
      '(provider.capability == UICapability.appNavigation ||',
      'provider.capability == UICapability.routeRegistry) &&',
      'final occupiedRoutes = items.map((item) => item.route).toSet();',
      'if (occupiedRoutes.contains(route)) continue;'
    ],
    why: '内建导航项与插件导航的合并必须保留能力过滤与内建路由占用判定，两者缺一插件都能顶掉内建入口'
  },
  {
    file: ROUTE_REGISTRY_FILE,
    patterns: [
      'const _protectedRouteNamespaces = <String>{',
      'bool isProtectedProviderRoutePath(String path) {',
      'if (_openProviderRouteNamespaces.contains(namespace)) {',
      'return _protectedRouteNamespaces.contains(namespace);'
    ],
    why: '受保护命名空间是插件路由的落点闸，开放命名空间必须只放行子路径'
  },
  {
    file: UI_PROVIDER_FILE,
    patterns: [
      'abstract final class UICapability {',
      'static const all = <String>[',
      "if (!enabled) return 'provider-disabled';",
      "if (entryFor(platform) == null) return 'entry-unavailable:$platform';"
    ],
    why: '能力白名单与兼容性判定是插件声明的准入面'
  },
  {
    file: SURFACE_CATALOG_FILE,
    patterns: ['const mobileUISurfaceSpecs = <MobileUISurfaceSpec>[', 'String canonicalUISurfaceId(String rawRoute) {', 'bool supportsSlot(String slotId) => slotIds.contains(slotId.trim());'],
    why: 'Surface 目录给出本域目标的插槽与能力契约，S02 只校验该契约面存在'
  },
  {
    file: APP_ROUTES_FILE,
    patterns: ["static const tasks = '/tasks';", "static const memoryHub = '/memory-hub';", "static const characters = '/characters';"],
    why: '导航项与路由注册点共用同一份路由常量'
  },
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['ServiceID: CoreMemorySearchServiceID'],
    why: 'UI 型模块在 Core 侧没有能力声明，内建导航来自 Dart 注册表'
  }
]

export const ABSENT_GUARDS = [
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['"app.navigation"', '"route.registry"', '"page.provider"'],
    why: 'UI 型模块没有 CoreCapabilitySpec，任何 UI 服务声明都会让 NoBuiltin 判定失效'
  },
  {
    file: NAVIGATION_REGISTRY_FILE,
    patterns: ['shared_preferences', 'package:http/'],
    why: '导航解析必须保持纯函数，不得触达存储或网络'
  },
  {
    file: ROUTE_REGISTRY_FILE,
    patterns: ['_protectedRouteNamespaces.add(', 'isProtectedProviderRoutePath = ('],
    why: '受保护命名空间只能是编译期常量集合，不得被运行期改写'
  }
]

export const EVIDENCE_ROWS = [
  'Core 能力目录里只有 memory.search，app.navigation / route.registry / page.provider 均不在其中',
  '内建导航注册表在无插件时直接返回 builtinItems，顺序由 panel/group/order/id 四级稳定排序决定',
  '内建导航项全部指向 AppRoutes 常量解析出的真实路由：/tasks /memory-hub /characters',
  'Flutter Surface 目录能解析本域目标：/tasks=surface.tasks、/memory-hub=surface.memory.hub、/characters=surface.character.list',
  '每个本域目标都声明了自己的插槽与能力契约：tasks.page.section / memory.page.section / character.sidebar.card',
  '插件导航项指向内建已占用路由时被 occupiedRoutes 判定丢弃，不能顶掉内建入口',
  '受保护路由只拦插件路由注册，不拦插件导航项：app.navigation 可向 /chat 追加一条新导航项，内建入口仍在（属附加而非顶替，本卡逐条记录）',
  '插件 route.registry 声明落在受保护命名空间时被 isProtectedProviderRoutePath 丢弃',
  '插件以非导航能力（settings.section 等）声明 navigationItems 时不进入导航来源集合，声明被忽略而非报错',
  '导航命中判定按 route 与 routePrefixes 前缀匹配，/tasks/123 命中 /tasks，/tasks-archive 不命中',
  'builtinDeclaration=NoBuiltin：Core 侧没有 UI 服务声明，但内建导航与页面本身仍可用'
]

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function countCoreServiceIds(root) {
  const text = readFileSync(resolve(root, CORE_DESCRIPTORS_FILE), 'utf8')
  const declared = (text.match(/ServiceID:\s*/g) ?? []).length
  const uiServiceIds = (text.match(/ServiceID:\s*"[^"]*(?:ui\.|app\.|route\.|page\.)[^"]*"/g) ?? []).length
  return { declared, uiServiceIds }
}

function snapshotOf(providers, context = { appVersion: '1.0.0', runtimeVersion: '1.0.0', localRuntime: true, deviceId: 'dev-b41', deviceOnline: true }) {
  return { providers, context }
}

function navProvider(overrides) {
  return {
    providerId: 'com.example.b41/nav',
    extensionId: 'com.example.b41',
    capability: 'app.navigation',
    priority: 10,
    enabled: true,
    builtin: false,
    placement: 'cloud',
    entries: { android: { type: 'builtin_native' } },
    metadata: { navigationItems: [] },
    ...overrides
  }
}

export function runBuiltinContractProbe(root) {
  clearDartSourceCache()
  const model = buildDartGateModel(root)
  const rows = []

  const resolved = dartResolveNavigation(model, null)
  const builtinIds = resolved.items.map((item) => item.id)
  rows.push(`case=builtin items=${resolved.items.length} ids=${builtinIds.join(',')}`)

  const primary = resolved.items.filter((item) => item.placement === 'primary').map((item) => item.id)
  const mobile = resolved.items
    .filter((item) => item.panel === 'main' && (item.placement === 'primary' || item.placement === 'profile'))
    .map((item) => item.id)
  rows.push(`case=primary items=${primary.length} ids=${primary.join(',')}`)
  rows.push(`case=mobile items=${mobile.length} ids=${mobile.join(',')}`)

  const matches = []
  for (const testCase of MATCH_CASES) {
    const item = model.builtinItems.find((entry) => entry.id === testCase.id)
    if (!item) {
      matches.push(`${testCase.id}:${testCase.location}=missing/expected=${testCase.expected}/ok=false`)
      continue
    }
    const prefixes = item.routePrefixes?.length ? item.routePrefixes : [item.route]
    const actual = prefixes.some((prefix) => testCase.location === prefix || testCase.location.startsWith(`${prefix}/`))
    matches.push(`${testCase.id}:${testCase.location}=${actual}/expected=${testCase.expected}/ok=${actual === testCase.expected}`)
  }
  rows.push(`case=matches ${matches.join(' ')}`)

  const surfaceRows = DOMAIN_TARGETS.map((target) => {
    const surface = dartCanonicalSurfaceId(model, target.route)
    const spec = dartSurfaceSpecFor(model, surface)
    return `${target.route}=${surface} slots=${spec?.slotIds.join('|') ?? 'none'} capabilities=${spec?.providerCapabilities.join('|') ?? 'none'}`
  })
  const surfaceMatches = DOMAIN_TARGETS.every((target) => {
    const surface = dartCanonicalSurfaceId(model, target.route)
    const spec = dartSurfaceSpecFor(model, surface)
    return surface === target.surface && !!spec && spec.slotIds.includes(target.slot) && spec.providerCapabilities.includes(target.capability)
  })
  rows.push(`case=surface ${surfaceRows.join(' ')} allExpected=${surfaceMatches}`)

  const protectedRows = HOSTILE_NAV_ROUTES.map((route) => `${route}=${dartShadowsProtectedRoute(model.protected, route)}`)
  rows.push(`case=protected ${protectedRows.join(' ')} openChannel=${dartShadowsProtectedRoute(model.protected, '/channel-messages')}`)

  const occupied = dartResolveNavigation(
    model,
    snapshotOf([
      navProvider({ metadata: { navigationItems: HOSTILE_NAV_ROUTES.map((route, index) => ({ id: `hostile-${index}`, label: `hostile-${index}`, route })) } })
    ])
  )
  const occupiedReasons = occupied.rejected.map((item) => `${item.route}:${item.reason}`)
  rows.push(`case=nav-occupied declared=${HOSTILE_NAV_ROUTES.length} contributed=${occupied.contributed} rejected=${occupiedReasons.join(',') || 'none'}`)

  const extraNav = dartResolveNavigation(
    model,
    snapshotOf([navProvider({ providerId: 'com.example.b41/extra', metadata: { navigationItems: [{ id: 'chat-shortcut', label: '直达对话', route: EXTRA_NAV_ROUTE }] } })])
  )
  rows.push(
    `case=nav-protected-extra route=${EXTRA_NAV_ROUTE} protected=${dartShadowsProtectedRoute(model.protected, EXTRA_NAV_ROUTE)} contributed=${extraNav.contributed} builtinItems=${extraNav.items.length - extraNav.contributed}`
  )

  const routeRegistry = {
    providerId: 'com.example.b41/registry',
    extensionId: 'com.example.b41',
    capability: 'route.registry',
    priority: 10,
    enabled: true,
    builtin: false,
    placement: 'cloud',
    entries: { android: { type: 'builtin_native' } },
    metadata: {
      routes: HOSTILE_NAV_ROUTES.map((route, index) => ({ id: `route-${index}`, path: route, providerId: 'com.example.b41/page', capability: 'page.provider' }))
    }
  }
  const pageProvider = {
    providerId: 'com.example.b41/page',
    extensionId: 'com.example.b41',
    capability: 'page.provider',
    priority: 0,
    enabled: true,
    builtin: false,
    placement: 'cloud',
    entries: { android: { type: 'builtin_native' } },
    metadata: {}
  }
  const pluginRoutes = dartResolveNavigation(model, snapshotOf([routeRegistry, pageProvider]))
  rows.push(`case=route-registry declared=${HOSTILE_NAV_ROUTES.length} kept=${pluginRoutes.items.length - model.builtinItems.length}`)

  const wrongCapability = dartResolveNavigation(
    model,
    snapshotOf([
      navProvider({
        capability: 'settings.section',
        metadata: { navigationItems: [{ id: 'steal', label: 'steal', route: '/channel-messages' }] }
      })
    ])
  )
  rows.push(`case=capability-filter declared=1 contributed=${wrongCapability.contributed} rejected=${wrongCapability.rejected.length}`)

  const channelSnapshot = snapshotOf([
    {
      providerId: 'com.example.b41/channel',
      extensionId: 'com.example.b41',
      capability: 'channel.presentation',
      priority: 0,
      enabled: true,
      builtin: false,
      placement: 'cloud',
      entries: { android: { type: 'builtin_native' } },
      metadata: { channelId: 'telegram', displayName: 'Telegram' }
    }
  ])
  const withChannel = dartResolveNavigation(model, channelSnapshot)
  rows.push(`case=channel withoutSnapshot=${builtinIds.length} withChannel=${withChannel.items.length} ids=${withChannel.items.map((item) => item.id).join(',')}`)

  const missingEntry = dartResolveNavigation(
    model,
    snapshotOf([
      navProvider({
        providerId: 'com.example.b41/webonly',
        entries: { web: { type: 'web_module' } },
        metadata: { navigationItems: [{ id: 'web-only', label: 'web', route: '/channel-messages' }] }
      })
    ])
  )
  rows.push(`case=entry-unavailable declared=1 contributed=${missingEntry.contributed} rejected=${missingEntry.rejected.length}`)

  return {
    rows,
    model,
    builtinIds,
    primary,
    mobile,
    matches,
    surfaceMatches,
    protectedRows,
    occupied,
    occupiedReasons,
    extraNavContributed: extraNav.contributed,
    pluginKept: pluginRoutes.items.length - model.builtinItems.length,
    wrongCapabilityContributed: wrongCapability.contributed,
    channelWithout: builtinIds.length,
    channelWith: withChannel.items.length,
    missingEntryContributed: missingEntry.contributed,
    platform: FLUTTER_PLATFORM
  }
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...anchorProblems(root, card)]
  const probe = runBuiltinContractProbe(root)

  if (probe.model.builtinItems.length !== DOMAIN_TARGETS.length) {
    problems.push(`内建导航项期望 ${DOMAIN_TARGETS.length} 条，实际 ${probe.model.builtinItems.length}`)
  }
  if (JSON.stringify(probe.builtinIds) !== JSON.stringify(EXPECTED_BUILTIN_ORDER)) {
    problems.push(`内建导航顺序异常：期望 ${EXPECTED_BUILTIN_ORDER.join(',')}，实际 ${probe.builtinIds.join(',')}`)
  }
  for (const target of DOMAIN_TARGETS) {
    const item = probe.model.builtinItems.find((entry) => entry.id === target.id)
    if (!item) {
      problems.push(`内建导航项未解析出：${target.id}`)
      continue
    }
    if (item.route !== target.route) problems.push(`导航项 ${target.id} 路由期望 ${target.route}，实际 ${item.route}`)
    if (item.label !== target.label) problems.push(`导航项 ${target.id} 标题期望 ${target.label}，实际 ${item.label}`)
  }
  if (!probe.surfaceMatches) problems.push('本域目标的 Surface 契约（插槽与能力）与期望不一致')
  if (probe.occupied.contributed !== 0) problems.push(`插件导航顶掉了内建入口：新增 ${probe.occupied.contributed} 条`)
  const occupiedReasons = probe.occupied.rejected.filter((item) => item.reason === 'builtin-route-occupied')
  if (occupiedReasons.length !== DOMAIN_TARGETS.length) {
    problems.push(`插件导航占用内建路由的拒绝条数期望 ${DOMAIN_TARGETS.length}，实际 ${occupiedReasons.length}`)
  }
  if (probe.pluginKept !== 0) problems.push(`插件路由注册占用了受保护命名空间：保留 ${probe.pluginKept} 条`)
  if (probe.wrongCapabilityContributed !== 0) problems.push('非导航能力的插件声明进入了导航集合')
  if (probe.channelWith !== probe.channelWithout + 1) problems.push(`渠道消息导航项条件注入异常：${probe.channelWithout} -> ${probe.channelWith}`)
  if (probe.missingEntryContributed !== 0) problems.push('无 Android 入口的插件声明进入了导航集合')

  const core = countCoreServiceIds(root)
  if (core.declared !== 1) problems.push(`Core 能力声明数量期望 1，实际 ${core.declared}`)
  if (core.uiServiceIds !== 0) problems.push(`Core 能力声明出现 ${core.uiServiceIds} 条 UI 服务`)

  const rows = [
    ...EVIDENCE_ROWS,
    ...probe.rows,
    `builtinDeclaration=NoBuiltin coreServiceIds=${core.declared} uiServiceIds=${core.uiServiceIds} capabilities=${probe.model.capabilities.length}`,
    '内建导航仍可用：无插件时 resolve(null) 直接返回 builtinItems，三条导航项逐条指向已注册路由，插件只在非内建路由上叠加'
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `锚点 ${card.anchors.length} 条全部在盘且为文件` },
    { id: 'builtin-navigation', ok: JSON.stringify(probe.builtinIds) === JSON.stringify(EXPECTED_BUILTIN_ORDER), detail: `内建导航项 ${probe.builtinIds.join(',')} 顺序稳定` },
    { id: 'navigation-targets', ok: DOMAIN_TARGETS.every((target) => probe.model.builtinItems.some((item) => item.id === target.id && item.route === target.route)), detail: `本域目标 ${DOMAIN_TARGETS.map((target) => `${target.id}->${target.route}`).join(' ')}` },
    { id: 'primary-mobile', ok: probe.primary.length === 2 && probe.mobile.length === 2, detail: `primary=${probe.primary.join(',')} mobile=${probe.mobile.join(',')}` },
    { id: 'surface-contract', ok: probe.surfaceMatches, detail: `本域 Surface 契约逐条命中：${DOMAIN_TARGETS.map((target) => `${target.surface}/${target.slot}`).join(' ')}` },
    { id: 'match-semantics', ok: probe.matches.length === MATCH_CASES.length && probe.matches.every((row) => row.endsWith('/ok=true')), detail: `前缀命中判定 ${probe.matches.length} 条逐条符合期望，反向用例 /tasks-archive 与跨项用例 core.memory:/tasks 均不命中` },
    { id: 'plugin-cannot-occupied', ok: probe.occupied.contributed === 0 && probe.occupied.rejected.length === HOSTILE_NAV_ROUTES.length, detail: `插件导航 ${HOSTILE_NAV_ROUTES.length} 条全部被拒：${probe.occupiedReasons.join(',')}` },
    { id: 'nav-protected-extra', ok: probe.extraNavContributed === 1, detail: `受保护路由 ${EXTRA_NAV_ROUTE} 允许插件追加导航项（内建入口未被替换，归属由 extensionId 记账），属设计内的附加而非顶替` },
    { id: 'plugin-route-protected', ok: probe.pluginKept === 0, detail: `插件 route.registry 声明 ${HOSTILE_NAV_ROUTES.length} 条受保护路由，保留 ${probe.pluginKept} 条` },
    { id: 'capability-filter', ok: probe.wrongCapabilityContributed === 0, detail: '非 app.navigation/route.registry 能力的导航声明被忽略' },
    { id: 'channel-conditional', ok: probe.channelWith === probe.channelWithout + 1, detail: `渠道消息导航项随 channel.presentation 提供者条件注入：${probe.channelWithout} -> ${probe.channelWith}` },
    { id: 'no-builtin', ok: core.declared === 1 && core.uiServiceIds === 0, detail: `Core 服务声明 ${core.declared} 条，UI 服务 ${core.uiServiceIds} 条` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.dart')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: {
      services: 0,
      coreServiceIds: core.declared,
      uiServiceIds: core.uiServiceIds,
      builtinItems: probe.model.builtinItems.length,
      domainTargets: DOMAIN_TARGETS.length,
      capabilities: probe.model.capabilities.length,
      surfaceSpecs: probe.model.surfaces.specs.length,
      protectedNamespaces: probe.model.protected.counts.protectedNamespaces,
      declaredPluginNav: HOSTILE_NAV_ROUTES.length,
      rejectedPluginNav: probe.occupied.rejected.length,
      acceptedPluginNav: probe.occupied.contributed,
      declaredPluginRoutes: HOSTILE_NAV_ROUTES.length,
      acceptedPluginRoutes: probe.pluginKept,
      builtinDeclaration: 'NoBuiltin'
    },
    sourceHash: sourceHash(root, [NAVIGATION_REGISTRY_FILE, ROUTE_REGISTRY_FILE, UI_PROVIDER_FILE, SURFACE_CATALOG_FILE, APP_ROUTES_FILE, CORE_DESCRIPTORS_FILE]),
    command: `node scripts/rsi/b41-s02-contract.mjs && node --test scripts/rsi/__tests__/b41-s02-contract.test.mjs（纯函数级断言：导航注册表与 Surface 目录由源码解析后在本进程内推演，不运行 flutter）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 mobile_app/lib 的 Dart 源码并在本进程内做纯函数推演；未运行 flutter、未启动模拟器或真机、未安装任何插件、未启动 Core'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
