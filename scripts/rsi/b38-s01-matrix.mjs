import { existsSync, readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { UI_SCAN_ROOT, UI_SURFACES, clearUITextCache, coverageOfUI, scanUIEntries } from './lib/entry-scan-ui.mjs'
import {
  BUILTIN_ROUTES_FILE,
  INVENTORY_FILE,
  NAVIGATION_FILE,
  PROVIDER_ROUTES_FILE,
  ROUTER_INDEX_FILE,
  clearSourceCache,
  parseBuiltinRouteTable,
  parseCoreRoutePaths,
  parseNavigationRegistry,
  shadowsProtectedRoute
} from './lib/ui-gate-model.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B38-S01'

export const CORE_DESCRIPTORS_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'

export const SOURCE_GUARDS = [
  {
    file: BUILTIN_ROUTES_FILE,
    patterns: [
      'export const builtinBusinessRoutes: RouteRecordRaw[] = [',
      '{ path: "/chat", name: "chat"',
      '{ path: "/extension/page/:pageId", name: "extensionPage"',
      'meta: { requiresAuth: true, allowsExtensionChildren: true }'
    ],
    why: '内建业务路由表是 B38 唯一的页面登记面，必须同时给出普通页、扩展页与开放命名空间'
  },
  {
    file: NAVIGATION_FILE,
    patterns: [
      'const coreNavigationItems: UINavigationItem[] = [',
      'export function resolveBuiltinNavigationItems(',
      'export function useUINavigationRegistry()',
      'export function resolvePageTitle('
    ],
    why: '导航注册表必须提供内建导航项、解析入口与标题解析，缺一段导航就不再可解析'
  },
  {
    file: ROUTER_INDEX_FILE,
    patterns: ['...builtinBusinessRoutes,'],
    why: '内建业务路由必须被应用路由装配，否则路由表只是死数据'
  },
  {
    file: PROVIDER_ROUTES_FILE,
    patterns: ['const BUILTIN_ROUTE_PATHS = new Set<string>(', 'export function shadowsProtectedRoute(path: string): boolean'],
    why: '内建路由命名空间必须由注册表自己算出受保护前缀，S01 只校验该保护面存在'
  },
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['ServiceID: CoreMemorySearchServiceID'],
    why: 'UI 域在 Core 侧没有能力声明，S01 需要指出内建页面来自前端路由表而不是 Core 能力'
  }
]

export const ABSENT_GUARDS = [
  {
    file: BUILTIN_ROUTES_FILE,
    patterns: ['definePage(', 'registerPageRoute(', 'registerUIProviderRoute('],
    why: '内建路由表不得为插件页面留登记入口，插件路由只能走 route.registry'
  },
  {
    file: NAVIGATION_FILE,
    patterns: ['fetch(', 'localStorage', 'document.write(', 'sessionStorage'],
    why: '导航解析必须保持纯函数，不得引入网络、存储或 DOM 写入副作用'
  },
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['"ui.navigation"', '"ui.route"', '"page.provider"', '"ui.tokens"'],
    why: 'B38/B39 是 UI 型模块，Core 能力声明里不得出现任何 UI 服务，否则 NoBuiltin 判定不成立'
  }
]

export const B38_DOMAIN_ROUTES = ['/chat', '/memory', '/tasks', '/characters', '/settings']

export const EVIDENCE_ROWS = [
  '锚点 builtinRoutes.ts 与 navigationRegistry.ts 均在盘，均为生产 TypeScript 源文件',
  '入口扫描覆盖 front/src 全部 .ts/.tsx/.vue 作为引用点来源，锚点只取 .ts',
  'B38 入口逐条列出 symbol/kind/surface/exported/callers/sideEffects/stateOwner/permissions/fallback',
  '内建业务路由表被逐条登记为 route 入口，条目数必须与独立路由解析器结果一致',
  '导航注册表的函数、常量与接口全部入表，接口按约定记为 UNMAPPED',
  'UNMAPPED 逐条给出中文原因，不宣称 100% 控制',
  'core-call-inventory 的 uiHosts 必须给出 web 侧调用数与 linked 数，并满足 linked+prefixes+unlinked=calls',
  'flutter 侧计数只作对照，不计入 Web 模块的覆盖结论',
  '内建路由命名空间受 shadowsProtectedRoute 保护，插件路由不能占用',
  'builtinDeclaration=NoBuiltin：Core 能力声明里没有 UI 服务，内建页面来自前端路由表'
]

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function crossCheckInventory(root) {
  const problems = []
  const rows = []
  const path = resolve(root, INVENTORY_FILE)
  if (!existsSync(path)) {
    return { problems: [`调用清单缺失：${INVENTORY_FILE}`], rows, web: null, flutter: null, hosts: 0 }
  }
  const inventory = JSON.parse(readFileSync(path, 'utf8'))
  const hosts = Array.isArray(inventory.uiHosts) ? inventory.uiHosts : []
  const web = hosts.find((host) => host.host === 'web') ?? null
  const flutter = hosts.find((host) => host.host === 'flutter') ?? null
  if (!web) problems.push('调用清单 uiHosts 缺少 web 宿主')
  if (!flutter) problems.push('调用清单 uiHosts 缺少 flutter 宿主')
  for (const host of [web, flutter]) {
    if (!host) continue
    for (const field of ['files', 'calls', 'linked', 'prefixes', 'unlinked']) {
      if (!Number.isInteger(host[field]) || host[field] < 0) problems.push(`uiHosts ${host.host}.${field} 不是非负整数：${host[field]}`)
    }
    if (host.linked + host.prefixes + host.unlinked !== host.calls) {
      problems.push(`uiHosts ${host.host} linked+prefixes+unlinked=${host.linked + host.prefixes + host.unlinked} 不等于 calls=${host.calls}`)
    }
    if (host.calls <= 0) problems.push(`uiHosts ${host.host} 调用数为零，无法支撑覆盖结论`)
    if (host.linked <= 0) problems.push(`uiHosts ${host.host} linked 数为零，UI 面没有对接任何后端路由`)
    if (host.unlinked > 0 && (!Array.isArray(host.unlinkedPaths) || host.unlinkedPaths.length === 0)) {
      problems.push(`uiHosts ${host.host} unlinked=${host.unlinked} 但未给出 unlinkedPaths`)
    }
  }
  if (web) {
    rows.push(`uiHosts web：files=${web.files} calls=${web.calls} linked=${web.linked} prefixes=${web.prefixes} unlinked=${web.unlinked}`)
  }
  if (flutter) {
    rows.push(`uiHosts flutter（对照，不计入 Web 结论）：files=${flutter.files} calls=${flutter.calls} linked=${flutter.linked} unlinked=${flutter.unlinked}`)
  }
  rows.push(`调用清单总量 routes=${inventory.routes} mapped=${inventory.mapped} unmapped=${inventory.unmapped} uiHosts=${hosts.length}`)
  return { problems, rows, web, flutter, hosts: hosts.length }
}

export function compareRouteParsers(scan, table) {
  const routeEntries = scan.entries.filter((entry) => entry.kind === 'route')
  const scanPaths = [...new Set(routeEntries.map((entry) => entry.name))].sort()
  const tablePaths = [...table.paths].sort()
  const problems = []
  if (scanPaths.length !== tablePaths.length) {
    problems.push(`路由入口数 ${scanPaths.length} 与独立解析器路由数 ${tablePaths.length} 不一致`)
  }
  if (JSON.stringify(scanPaths) !== JSON.stringify(tablePaths)) {
    problems.push('扫描器与独立路由解析器给出的路由集合不一致')
  }
  return { problems, routeEntries: routeEntries.length, scanPaths, tablePaths }
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...anchorProblems(root, card)]
  clearUITextCache()
  clearSourceCache()
  const scan = scanUIEntries(root, card.anchors)
  const coverage = coverageOfUI(scan)
  if (coverage.entries <= 0) problems.push('B38 入口扫描结果为零，锚点已无法支撑 Web 页面与导航的入口清单')
  if (coverage.unmappedReasons.length !== coverage.unmapped) {
    problems.push(`UNMAPPED 数量 ${coverage.unmapped} 与原因条数 ${coverage.unmappedReasons.length} 不一致`)
  }
  if (scan.scannedFiles.length !== card.anchors.length) {
    problems.push(`锚点扫描文件数 ${scan.scannedFiles.length} 与锚点数 ${card.anchors.length} 不一致`)
  }
  const badSurface = scan.entries.filter((entry) => !UI_SURFACES.includes(entry.surface))
  if (badSurface.length > 0) problems.push(`入口 surface 不在 route/page/style/component 内：${badSurface.map((entry) => entry.symbol).join(', ')}`)
  const ownerMissing = scan.entries.filter((entry) => !String(entry.stateOwner ?? '').includes('@'))
  if (ownerMissing.length > 0) problems.push(`入口缺少 stateOwner：${ownerMissing.map((entry) => entry.symbol).join(', ')}`)
  const effectsMissing = scan.entries.filter((entry) => !Array.isArray(entry.sideEffects) || entry.sideEffects.length === 0)
  if (effectsMissing.length > 0) problems.push(`入口缺少 sideEffects：${effectsMissing.map((entry) => entry.symbol).join(', ')}`)
  const fallbackMissing = scan.entries.filter((entry) => !entry.fallback)
  if (fallbackMissing.length > 0) problems.push(`入口缺少保底说明：${fallbackMissing.map((entry) => entry.symbol).join(', ')}`)

  const table = parseBuiltinRouteTable(root)
  const coreRoutes = parseCoreRoutePaths(root)
  const parsers = compareRouteParsers(scan, table)
  problems.push(...parsers.problems)
  if (parsers.routeEntries <= 0) problems.push('内建路由表未登记出任何 route 入口')

  const nav = parseNavigationRegistry(root)
  if (nav.items.length === 0) problems.push('导航注册表未解析出任何内建导航项')
  const navMissing = nav.items.filter((item) => !table.paths.has(item.route))
  if (navMissing.length > 0) problems.push(`导航项指向未登记路由：${navMissing.map((item) => `${item.id}->${item.route}`).join(', ')}`)

  const unprotected = B38_DOMAIN_ROUTES.filter((route) => !shadowsProtectedRoute(table, coreRoutes, route))
  if (unprotected.length > 0) problems.push(`B38 域路由未被保护命名空间覆盖：${unprotected.join(', ')}`)
  const openNamespaceBlocked = shadowsProtectedRoute(table, coreRoutes, '/extensions/plugin-page')
  if (openNamespaceBlocked) problems.push('扩展开放命名空间 /extensions 被误判为受保护，插件子路由无法挂载')

  const inventory = crossCheckInventory(root)
  problems.push(...inventory.problems)

  const again = scanUIEntries(root, [...card.anchors].reverse())
  const stable = JSON.stringify(again.entries) === JSON.stringify(scan.entries)
  if (!stable) problems.push('入口扫描两次结果不一致，输出不稳定')
  const sortedKeys = scan.entries.map((entry) => `${entry.file}:${String(entry.line).padStart(6, '0')}:${entry.symbol}`)
  const sortable = [...sortedKeys].sort()
  const ordered = JSON.stringify(sortedKeys) === JSON.stringify(sortable)
  if (!ordered) problems.push('入口清单未按 file/line/symbol 稳定排序')

  const surfaces = UI_SURFACES.map((surface) => `${surface}=${scan.entries.filter((entry) => entry.surface === surface).length}`).join(' ')
  const kinds = [...new Set(scan.entries.map((entry) => entry.kind))].sort().map((kind) => `${kind}=${scan.entries.filter((entry) => entry.kind === kind).length}`).join(' ')

  const rows = [
    ...EVIDENCE_ROWS,
    `实时统计 entries=${coverage.entries} unmapped=${coverage.unmapped} scannedFiles=${scan.scannedFiles.length} skipped=${scan.skipped.length}`,
    `入口种类 ${kinds}；surface ${surfaces}`,
    `内建路由表 routes=${table.routes.length} 受保护命名空间=${table.protectedRoots.size} 开放命名空间=${[...table.openRoots].join(',')}`,
    `导航注册表 items=${nav.items.length} pageTitles=${Object.keys(nav.pageTitles).length}`,
    'builtinDeclaration=NoBuiltin：Core 侧没有 UI 服务声明，内建页面由前端路由表与导航注册表提供，未完成模块不改变默认路由',
    ...inventory.rows,
    `UNMAPPED 逐条原因：${coverage.unmappedReasons.join('；')}`
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `锚点 ${card.anchors.length} 条全部在盘且为文件` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.ts')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'entries', ok: coverage.entries > 0, detail: `Web 入口 ${coverage.entries} 条，扫描文件 ${scan.scannedFiles.length} 个` },
    { id: 'unmapped-reasons', ok: coverage.unmappedReasons.length === coverage.unmapped, detail: `UNMAPPED ${coverage.unmapped} 条，原因 ${coverage.unmappedReasons.length} 条` },
    { id: 'classification', ok: badSurface.length === 0 && ownerMissing.length === 0 && effectsMissing.length === 0 && fallbackMissing.length === 0, detail: `每条入口都有 surface/stateOwner/sideEffects/fallback，种类 ${kinds}` },
    { id: 'route-parser-agreement', ok: parsers.problems.length === 0 && parsers.routeEntries > 0, detail: `route 入口 ${parsers.routeEntries} 条与独立解析器 ${table.paths.size} 条逐字一致` },
    { id: 'navigation', ok: nav.items.length > 0 && navMissing.length === 0, detail: `导航项 ${nav.items.length} 条全部指向已登记路由` },
    { id: 'protected-namespace', ok: unprotected.length === 0 && !openNamespaceBlocked, detail: `域路由 ${B38_DOMAIN_ROUTES.length} 条受保护，/extensions 保持开放` },
    { id: 'inventory', ok: inventory.problems.length === 0, detail: `web calls=${inventory.web?.calls ?? 0} linked=${inventory.web?.linked ?? 0}` },
    { id: 'determinism', ok: stable && ordered, detail: `两次扫描一致=${stable} 稳定排序=${ordered}` }
  ]

  return {
    coverage: {
      ...coverage,
      builtinDeclaration: 'NoBuiltin',
      scannedFiles: scan.scannedFiles.length,
      skipped: scan.skipped.length,
      routeEntries: parsers.routeEntries,
      navigationItems: nav.items.length,
      webCalls: inventory.web?.calls ?? 0,
      webLinked: inventory.web?.linked ?? 0,
      webUnlinked: inventory.web?.unlinked ?? 0,
      webPrefixes: inventory.web?.prefixes ?? 0
    },
    sourceHash: sourceHash(root, [...card.anchors, ROUTER_INDEX_FILE, PROVIDER_ROUTES_FILE, INVENTORY_FILE]),
    command: `node scripts/rsi/b38-s01-matrix.mjs && node --test scripts/rsi/__tests__/b38-s01-matrix.test.mjs（引用点扫描根 ${UI_SCAN_ROOT}）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 front/src 的 TypeScript/Vue 源码与调用清单；未启动前端构建、未打开浏览器、未启动 Core、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
