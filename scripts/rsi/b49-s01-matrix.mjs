import { existsSync, readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { DART_SURFACES, clearDartTextCache, coverageOfDart, scanDartEntries } from './lib/entry-scan-dart.mjs'
import { BUILTIN_ROUTE_CATALOG_FILE, CORE_DESCRIPTORS_FILE, clearDartSourceCache, parseDartBuiltinNavigation } from './lib/ui-gate-model-dart.mjs'
import { INVENTORY_FILE } from './lib/ui-gate-model.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B49-S01'

export const SETTINGS_NAV_FILE = 'mobile_app/lib/core/settings/settings_navigation.dart'
export const SETTINGS_PAGE_FILE = 'mobile_app/lib/features/settings/presentation/pages/settings_page.dart'
export const SYSTEM_SETTINGS_FILE = 'mobile_app/lib/features/settings/presentation/pages/system_settings_page.dart'
export const APP_ROUTES_FILE = 'mobile_app/lib/app/app_routes.dart'
export const APP_ROUTER_FILE = 'mobile_app/lib/app/router.dart'

export const SETTINGS_ROUTE_PREFIX = '/settings'

export const SOURCE_GUARDS = [
  {
    file: SETTINGS_NAV_FILE,
    patterns: ['class SettingsCategory {', 'List<SettingsCategory> buildSettingsCategories(', 'route: AppRoutes.settingsUIProviders'],
    why: 'Flutter 设置分类必须由设置导航单一构造器生成，并保留 UI Provider 恢复入口'
  },
  {
    file: SETTINGS_PAGE_FILE,
    patterns: ['class SettingsPage extends ConsumerWidget {', 'class SettingsCategoryPage extends ConsumerWidget {', 'fallbackRoute: AppRoutes.settings'],
    why: 'Flutter 设置主页与分类页必须保留内建页面和安全回退路由'
  },
  {
    file: SYSTEM_SETTINGS_FILE,
    patterns: ['class SystemSettingsPage extends ConsumerStatefulWidget {', 'fallbackRoute: AppRoutes.settings', 'MobileExtensionSlot('],
    why: '系统设置页必须保留内建页面、失败回退与受控扩展插槽'
  },
  {
    file: APP_ROUTES_FILE,
    patterns: ["static const settings = '/settings';", "static const settingsUIProviders = '/settings/ui-providers';", "static String modelConfig(String type)"],
    why: 'Flutter 设置路由常量与模型子路由必须保持稳定'
  },
  {
    file: BUILTIN_ROUTE_CATALOG_FILE,
    patterns: ['path: \'/settings\'', 'child: const SettingsPage()', 'path: AppRoutes.settingsNotifications'],
    why: 'Flutter 设置页面必须由唯一内建路由目录装配'
  },
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['ServiceID: CoreMemorySearchServiceID'],
    why: 'Core 当前只有 memory.search，Flutter 设置域声明为 NoBuiltin'
  }
]

export const ABSENT_GUARDS = [
  {
    file: SETTINGS_NAV_FILE,
    patterns: ['shared_preferences', 'package:http/'],
    why: '设置分类构造必须保持纯数据，不直接读写存储或网络'
  },
  {
    file: SETTINGS_PAGE_FILE,
    patterns: ['runApp(', 'return const SizedBox.shrink(); // hide settings'],
    why: '设置主页不得绕过应用路由或丢弃内建页面'
  },
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['"settings.read"', '"settings.write"', '"settings.shell"', '"settings.section"'],
    why: 'Core 能力目录不得声明未原子接入的 Flutter 设置服务'
  }
]

export const EVIDENCE_ROWS = [
  '锚点 features/settings 与 core/settings 均在盘，Dart 提取器扫描全部生产文件并跳过 _test.dart',
  'Flutter 设置分类由 settings_navigation.dart 单一构造，页面通过 AppRoutes 常量跳转',
  '内建路由目录与 app/router.dart 共同包含 /settings、模型子路由、设备设置、工具箱与恢复页等完整入口',
  '入口逐条列出 symbol/kind/surface/exported/container/callers/sideEffects/stateOwner/permissions/fallback',
  '所有 /settings 路由注册解析为绝对路径，未解析注册单独报错',
  'core-call-inventory 的 uiHosts flutter 给出调用数、linked 数与记账缺口，web 只作对照',
  'UNMAPPED 逐条给出中文原因，不宣称所有状态写入和原生动作已可接管',
  'builtinDeclaration=NoBuiltin：Core 能力声明里没有 Flutter 设置界面服务'
]

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function scanDomainEntries(root, card) {
  clearDartTextCache()
  clearDartSourceCache()
  const scan = scanDartEntries(root, card.anchors, { extraRegistrationFiles: [BUILTIN_ROUTE_CATALOG_FILE, APP_ROUTER_FILE] })
  const coverage = coverageOfDart(scan)
  const routes = scan.entries.filter((entry) => entry.kind === 'route')
  const settingsRoutes = routes.filter((entry) => String(entry.name).startsWith(SETTINGS_ROUTE_PREFIX))
  const unresolved = routes.filter((entry) => entry.symbol.startsWith('unresolved:'))
  return {
    entries: scan.entries,
    coverage,
    skipped: scan.skipped,
    scannedFiles: scan.scannedFiles,
    regCount: routes.length,
    settingsRegCount: settingsRoutes.length,
    settingsRoutes,
    unresolved,
    anchorCount: card.anchors.length,
    navigation: parseDartBuiltinNavigation(root)
  }
}

export function crossCheckInventory(root) {
  const problems = []
  const rows = []
  const notes = []
  const path = resolve(root, INVENTORY_FILE)
  if (!existsSync(path)) {
    return { problems: [`调用清单缺失：${INVENTORY_FILE}`], rows, notes, flutter: null, web: null, hosts: 0 }
  }
  const inventory = JSON.parse(readFileSync(path, 'utf8'))
  const hosts = Array.isArray(inventory.uiHosts) ? inventory.uiHosts : []
  const flutter = hosts.find((host) => host.host === 'flutter') ?? null
  const web = hosts.find((host) => host.host === 'web') ?? null
  if (!flutter) problems.push('调用清单 uiHosts 缺少 flutter 宿主')
  if (!web) problems.push('调用清单 uiHosts 缺少 web 宿主')
  for (const host of [flutter, web]) {
    if (!host) continue
    for (const field of ['files', 'calls', 'linked', 'prefixes', 'unlinked']) {
      if (!Number.isInteger(host[field]) || host[field] < 0) problems.push(`uiHosts ${host.host}.${field} 不是非负整数：${host[field]}`)
    }
    if (host.linked + host.prefixes + host.unlinked !== host.calls) {
      problems.push(`uiHosts ${host.host} linked+prefixes+unlinked=${host.linked + host.prefixes + host.unlinked} 不等于 calls=${host.calls}`)
    }
    if (host.calls <= 0) problems.push(`uiHosts ${host.host} 调用数为零`)
    const listed = Array.isArray(host.unlinkedPaths) ? host.unlinkedPaths.length : 0
    if (listed !== host.unlinked) notes.push(`uiHosts ${host.host} 记账缺口：unlinked=${host.unlinked}，unlinkedPaths 只列出 ${listed} 条`)
  }
  if (flutter) rows.push(`uiHosts flutter：files=${flutter.files} calls=${flutter.calls} linked=${flutter.linked} prefixes=${flutter.prefixes} unlinked=${flutter.unlinked}`)
  if (web) rows.push(`uiHosts web（对照）：files=${web.files} calls=${web.calls} linked=${web.linked} prefixes=${web.prefixes} unlinked=${web.unlinked}`)
  rows.push(`调用清单总量 routes=${inventory.routes} mapped=${inventory.mapped} unmapped=${inventory.unmapped} uiHosts=${hosts.length}`)
  rows.push(...notes)
  return { problems, rows, notes, flutter, web, hosts: hosts.length }
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...anchorProblems(root, card)]
  const scan = scanDomainEntries(root, card)
  const { coverage } = scan
  if (coverage.entries <= 0) problems.push('B49 入口扫描结果为零')
  if (coverage.unmapped !== coverage.unmappedReasons.length) problems.push('UNMAPPED 数量与原因条数不一致')
  const allowedRoots = [...card.anchors, BUILTIN_ROUTE_CATALOG_FILE, APP_ROUTER_FILE]
  const rootPrefix = `${resolve(root)}/`
  const relativeScanned = scan.scannedFiles.map((file) => file.startsWith(rootPrefix) ? file.slice(rootPrefix.length) : file)
  const unexpectedScanned = relativeScanned.filter((file) => !allowedRoots.some((allowed) => file === allowed || file.startsWith(`${allowed.endsWith('/') ? allowed : `${allowed}/`}`)))
  if (scan.scannedFiles.length <= scan.anchorCount || unexpectedScanned.length > 0) {
    problems.push(`扫描文件集合异常：${scan.scannedFiles.length} 个，越界 ${unexpectedScanned.join(',')}`)
  }
  if (scan.settingsRegCount === 0) problems.push('Flutter 设置路由注册点为零')
  if (scan.unresolved.length > 0) problems.push(`存在未解析设置路由：${scan.unresolved.map((entry) => entry.symbol).join(',')}`)
  const unexpectedSkips = scan.skipped.filter((item) => !item.reason.includes('_test.dart'))
  if (unexpectedSkips.length > 0) problems.push(`扫描跳过非测试文件：${unexpectedSkips.map((item) => item.path).join(',')}`)
  const counts = crossCheckInventory(root)
  problems.push(...counts.problems)
  const missingNavTargets = scan.navigation.items
    .map((item) => item.route)
    .filter((route) => route && route.startsWith(SETTINGS_ROUTE_PREFIX))
    .filter((route) => !scan.settingsRoutes.some((entry) => entry.name === route))
  if (missingNavTargets.length > 0) problems.push(`Flutter 导航项指向未注册设置路由：${missingNavTargets.join(',')}`)
  const again = scanDomainEntries(root, card)
  if (JSON.stringify(again.entries) !== JSON.stringify(scan.entries)) problems.push('入口扫描两次结果不一致')
  const surfaces = DART_SURFACES.map((surface) => `${surface}=${scan.entries.filter((entry) => entry.surface === surface).length}`).join(' ')
  return {
    status: problems.length === 0 ? 'PASSED' : 'FAILED',
    problems,
    command: `./AmitiaData/node/bin/node ${card.script} && ./AmitiaData/node/bin/node --test scripts/rsi/__tests__/b49-s01-matrix.test.mjs`,
    sourceHash: sourceHash(root, [
      SETTINGS_NAV_FILE,
      SETTINGS_PAGE_FILE,
      SYSTEM_SETTINGS_FILE,
      APP_ROUTES_FILE,
      APP_ROUTER_FILE,
      BUILTIN_ROUTE_CATALOG_FILE,
      CORE_DESCRIPTORS_FILE
    ]),
    isolationProof: '纯只读扫描 Flutter 设置页面、设置状态、内建路由目录与调用清单，未运行 Flutter',
    coverage: {
      ...coverage,
      builtinDeclaration: 'NoBuiltin',
      scannedFiles: scan.scannedFiles.length,
      skipped: scan.skipped.length,
      routeRegistrations: scan.regCount,
      settingsRouteRegistrations: scan.settingsRegCount,
      unresolvedRegistrations: scan.unresolved.length,
      uiHosts: counts.hosts,
      flutterCalls: counts.flutter?.calls ?? 0,
      flutterLinked: counts.flutter?.linked ?? 0,
      webCallsControl: counts.web?.calls ?? 0
    },
    checks: [
      { id: 'anchors-present', ok: anchorProblems(root, card).length === 0 },
      { id: 'source-guards', ok: validateSource(root).length === 0 },
      { id: 'entries-populated', ok: coverage.entries > 0 },
      { id: 'scanned-files-scoped', ok: scan.scannedFiles.length > scan.anchorCount && unexpectedScanned.length === 0 },
      { id: 'settings-routes', ok: scan.settingsRegCount > 0 && scan.unresolved.length === 0 },
      { id: 'navigation-targets', ok: missingNavTargets.length === 0 },
      { id: 'unmapped-explained', ok: coverage.unmapped === coverage.unmappedReasons.length },
      { id: 'inventory-reconciled', ok: counts.problems.length === 0 },
      { id: 'deterministic-scan', ok: JSON.stringify(again.entries) === JSON.stringify(scan.entries) }
    ],
    rows: [
      ...EVIDENCE_ROWS,
      `扫描文件数=${scan.scannedFiles.length} 入口=${coverage.entries} 已映射=${coverage.entries - coverage.unmapped} UNMAPPED=${coverage.unmapped} 路由注册=${scan.regCount} 设置路由=${scan.settingsRegCount} 跳过=${scan.skipped.length}`,
      `入口 surface ${surfaces}`,
      ...counts.rows,
      `UNMAPPED 逐条原因共 ${coverage.unmappedReasons.length} 条：${coverage.unmappedReasons.slice(0, 10).join('；')}`,
      ...problems.map((problem) => `问题：${problem}`)
    ]
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
