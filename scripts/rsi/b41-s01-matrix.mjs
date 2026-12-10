import { existsSync, readFileSync, readdirSync, statSync } from 'node:fs'
import { extname, join, relative, resolve, sep } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { DART_SCAN_ROOT, DART_SURFACES, clearDartTextCache, coverageOfDart, scanDartEntries } from './lib/entry-scan-dart.mjs'
import {
  BUILTIN_ROUTE_CATALOG_FILE,
  clearDartSourceCache,
  parseDartBuiltinNavigation
} from './lib/ui-gate-model-dart.mjs'
import { INVENTORY_FILE } from './lib/ui-gate-model.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B41-S01'

export const CORE_DESCRIPTORS_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'

export const EXPECTED_REGISTRATIONS = 106

export const ROUTE_SNAPSHOT_FILE = 'artifacts/rsi/baseline/final-1.json'

export const FLUTTER_HOST_ROOT = 'mobile_app/lib'

export const UI_HOST_SKIP_DIRS = new Set(['node_modules', 'dist', 'build', 'testdata', '.git', 'third_party', 'ephemeral'])

const UI_ENDPOINT_PATTERN = /["'`](\/(?:api|internal)\/[^"'` \n\\]*)/g

function normalizeUIHostEndpoint(raw) {
  let value = raw.trim()
  const query = value.search(/[?#]/)
  if (query >= 0) value = value.slice(0, query)
  const open = value.indexOf('${')
  if (open >= 0 && !value.slice(open).includes('}')) value = value.slice(0, open)
  for (let pass = 0; pass < 16; pass += 1) {
    const start = value.indexOf('${')
    if (start < 0) break
    const end = value.indexOf('}', start)
    if (end < 0) break
    value = `${value.slice(0, start)}:param${value.slice(end + 1)}`
  }
  for (let pass = 0; pass < 16; pass += 1) {
    const position = value.indexOf('$')
    if (position < 0 || position === value.length - 1) break
    let end = position + 1
    while (end < value.length && /[A-Za-z0-9_]/.test(value[end])) end += 1
    if (end === position + 1) break
    value = `${value.slice(0, position)}:param${value.slice(end)}`
  }
  value = value.trim().replace(/\.+$/, '')
  while (value.includes('//')) value = value.replace(/\/\//g, '/')
  if (value.length > 1) value = value.replace(/\/$/, '')
  if (value === '/api' || value === '/internal') return ''
  if (/[\[\]()<>|\\]/.test(value)) return ''
  for (const segment of value.split('/')) {
    if (segment.startsWith('^') || segment.includes('+')) return ''
  }
  return value
}

function splitPathSegments(path) {
  const trimmed = path.trim().replace(/^\/+|\/+$/g, '')
  return trimmed ? trimmed.split('/') : []
}

function isWildcardSegment(segment) {
  return segment !== '' && (segment.startsWith(':') || segment.startsWith('*') || segment.includes(':param'))
}

function routeMatchesEndpoint(routePath, endpoint) {
  const routeSegments = splitPathSegments(routePath)
  const endpointSegments = splitPathSegments(endpoint)
  if (routeSegments.length === 0 || endpointSegments.length === 0) return false
  for (let index = 0; index < routeSegments.length; index += 1) {
    if (index >= endpointSegments.length) return false
    const segment = routeSegments[index]
    if (segment.startsWith('*')) return true
    if (isWildcardSegment(segment) || isWildcardSegment(endpointSegments[index])) continue
    if (segment !== endpointSegments[index]) return false
  }
  return routeSegments.length === endpointSegments.length
}

function prefixesAnyRoute(endpoint, routes) {
  const trimmed = endpoint.replace(/^\/+|\/+$/g, '')
  return routes.some((route) => route.replace(/^\/+|\/+$/g, '').startsWith(`${trimmed}/`))
}

function walkDartFiles(directory, output) {
  for (const name of readdirSync(directory)) {
    if (name.startsWith('.')) continue
    const path = join(directory, name)
    const stat = statSync(path)
    if (stat.isDirectory()) {
      if (!UI_HOST_SKIP_DIRS.has(name)) walkDartFiles(path, output)
      continue
    }
    if (extname(name).toLowerCase() === '.dart') output.push(path)
  }
  return output
}

export function reconcileFlutterUnlinked(root) {
  const snapshotPath = resolve(root, ROUTE_SNAPSHOT_FILE)
  const hostRoot = resolve(root, FLUTTER_HOST_ROOT)
  if (!existsSync(snapshotPath) || !existsSync(hostRoot)) {
    return { unavailable: `路由快照或 Flutter 宿主目录缺失：${ROUTE_SNAPSHOT_FILE} / ${FLUTTER_HOST_ROOT}`, duplicates: [] }
  }
  const routes = JSON.parse(readFileSync(snapshotPath, 'utf8')).routes.entries.map((entry) => entry.path)
  const calls = []
  for (const file of walkDartFiles(hostRoot, [])) {
    const relativePath = relative(root, file).split(sep).join('/')
    const lines = readFileSync(file, 'utf8').split('\n')
    lines.forEach((line, index) => {
      for (const match of line.matchAll(UI_ENDPOINT_PATTERN)) {
        const endpoint = normalizeUIHostEndpoint(match[1])
        if (endpoint) calls.push({ file: relativePath, line: index + 1, endpoint })
      }
    })
  }
  const unlinked = []
  let linked = 0
  let prefixes = 0
  for (const call of calls) {
    if (routes.some((route) => routeMatchesEndpoint(route, call.endpoint))) linked += 1
    else if (prefixesAnyRoute(call.endpoint, routes)) prefixes += 1
    else unlinked.push(call)
  }
  const byEndpoint = new Map()
  for (const call of unlinked) {
    const locations = byEndpoint.get(call.endpoint) ?? []
    locations.push(`${call.file}:${call.line}`)
    byEndpoint.set(call.endpoint, locations)
  }
  const duplicates = [...byEndpoint.entries()]
    .filter(([, locations]) => locations.length > 1)
    .map(([endpoint, locations]) => ({ endpoint, count: locations.length, locations }))
    .sort((a, b) => a.endpoint.localeCompare(b.endpoint))
  return {
    unavailable: null,
    calls: calls.length,
    linked,
    prefixes,
    unlinked: unlinked.length,
    distinct: byEndpoint.size,
    duplicates,
    extra: unlinked.length - byEndpoint.size
  }
}

export const SOURCE_GUARDS = [
  {
    file: 'mobile_app/lib/core/ui_runtime/ui_navigation_registry.dart',
    patterns: [
      'abstract final class UINavigationRegistry {',
      'static const List<UINavigationItem> builtinItems = <UINavigationItem>[',
      'static List<UINavigationItem> resolve(UIProviderSnapshot? snapshot) {',
      'bool matches(String location) {'
    ],
    why: '内建导航注册表必须给出内建项、快照解析与命中判定三段，缺一段 Flutter 导航就不再可解析'
  },
  {
    file: 'mobile_app/lib/core/ui_runtime/mobile_ui_host_command_host.dart',
    patterns: [
      'class MobileUIHostCommandHost extends StatefulWidget {',
      'void _handleCommand(MobileUIHostCommand command) {',
      "case 'ui_navigate':",
      'static bool _isSafeInternalTarget(String target) {'
    ],
    why: '宿主命令层必须把 notify/navigate/dialog 三类命令与安全目标校验显式分开'
  },
  {
    file: BUILTIN_ROUTE_CATALOG_FILE,
    patterns: ['List<RouteBase> buildBuiltinBusinessRoutes() => <RouteBase>[', 'GoRoute('],
    why: '内建路由注册点必须集中在唯一的路由目录里，导航项才有可解析的落点'
  },
  {
    file: 'mobile_app/lib/app/app_routes.dart',
    patterns: ["abstract final class AppRoutes {", "static const tasks = '/tasks';", "static const memoryHub = '/memory-hub';"],
    why: '路由常量是导航项与注册点之间的唯一契约面，两侧都引用同一份常量'
  },
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['ServiceID: CoreMemorySearchServiceID'],
    why: 'UI 域在 Core 侧没有能力声明，Flutter 导航来自 Dart 侧注册表而不是 Core 能力'
  }
]

export const ABSENT_GUARDS = [
  {
    file: 'mobile_app/lib/core/ui_runtime/ui_navigation_registry.dart',
    patterns: ['shared_preferences', 'package:http/', "GoRoute("],
    why: '导航注册表必须是纯解析函数，不得触达存储、网络，也不得自己注册路由'
  },
  {
    file: 'mobile_app/lib/core/ui_runtime/mobile_ui_host_command_host.dart',
    patterns: ['Navigator.push(', 'context.push('],
    why: '宿主命令的跳转必须经 router.go 单一出口，不得用 push 绕过受保护路由判定'
  },
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['"app.navigation"', '"route.registry"', '"page.provider"'],
    why: 'B41 是 UI 型模块，Core 能力声明里不得出现任何 UI 服务，否则 NoBuiltin 判定不成立'
  }
]

export const EVIDENCE_ROWS = [
  '锚点 ui_navigation_registry.dart 与 mobile_ui_host_command_host.dart 均在盘，均为生产 Dart 源文件',
  'Dart 提取器把导出函数、顶层 static const、class/enum/mixin/extension/typedef 全部入表，_test.dart 一律跳过',
  '路由注册点单独清点：builtin_route_catalog.dart 的每条 GoRoute 都解析成绝对路径，解析不出的路径必须显式登记为 unresolved',
  'B41 入口逐条列出 symbol/kind/surface/exported/container/callers/sideEffects/stateOwner/permissions/fallback',
  '导航项 routes 必须全部落在已注册路由集合内，否则导航目标不可解析',
  '引用点按文本命中统计，泛型名（build/dispose/initState）按 60 条上限截断，属扫描器口径而非真实调用图',
  'UNMAPPED 逐条给出中文原因，不宣称 100% 控制',
  'core-call-inventory 的 uiHosts flutter 给出调用数、linked 数与 unlinkedPaths，并满足 linked+prefixes+unlinked=calls；unlinked 按调用点计、unlinkedPaths 按端点去重，差额由本卡按同一口径重算并对账为重复调用点',
  'web 侧计数只作对照，不计入 Flutter 模块的覆盖结论',
  'builtinDeclaration=NoBuiltin：Core 能力声明里没有 UI 服务，Flutter 导航由 Dart 注册表与路由目录承接'
]

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function scanDomainEntries(root, card) {
  clearDartTextCache()
  clearDartSourceCache()
  const scan = scanDartEntries(root, card.anchors, { extraRegistrationFiles: [BUILTIN_ROUTE_CATALOG_FILE] })
  const coverage = coverageOfDart(scan)
  const routes = scan.entries.filter((entry) => entry.kind === 'route')
  const unresolved = routes.filter((entry) => entry.symbol.startsWith('unresolved:'))
  const navigation = parseDartBuiltinNavigation(root)
  const navRoutes = navigation.items.map((item) => item.route).filter(Boolean)
  const routePaths = new Set(routes.map((entry) => entry.name))
  const missingNavTargets = navRoutes.filter((route) => !routePaths.has(route))
  return {
    entries: scan.entries,
    coverage,
    skipped: scan.skipped,
    scannedFiles: scan.scannedFiles,
    callerFiles: null,
    regCount: routes.length,
    unresolved,
    navigation,
    navRoutes,
    missingNavTargets,
    anchorCount: card.anchors.length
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
  const flutterReconcile = flutter ? reconcileFlutterUnlinked(root) : null
  for (const host of [flutter, web]) {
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
    const listed = Array.isArray(host.unlinkedPaths) ? host.unlinkedPaths.length : 0
    if (listed !== host.unlinked) {
      if (host.host === 'flutter' && flutterReconcile && !flutterReconcile.unavailable) {
        notes.push(
          `uiHosts flutter 记账缺口已对账：unlinked=${host.unlinked} 按调用点计数，unlinkedPaths 去重后 ${listed} 条端点，差额 ${host.unlinked - listed} 条为同端点重复调用点`,
        )
        if (
          flutterReconcile.calls !== host.calls ||
          flutterReconcile.linked !== host.linked ||
          flutterReconcile.prefixes !== host.prefixes ||
          flutterReconcile.unlinked !== host.unlinked ||
          flutterReconcile.distinct !== listed
        ) {
          problems.push(
            `uiHosts flutter 源码复核与清单不一致：重算 calls=${flutterReconcile.calls} linked=${flutterReconcile.linked} prefixes=${flutterReconcile.prefixes} unlinked=${flutterReconcile.unlinked} distinct=${flutterReconcile.distinct}，清单 calls=${host.calls} linked=${host.linked} prefixes=${host.prefixes} unlinked=${host.unlinked} unlinkedPaths=${listed}`,
          )
        }
      } else {
        notes.push(`uiHosts ${host.host} 记账缺口：unlinked=${host.unlinked}，unlinkedPaths 只列出 ${listed} 条，差额 ${host.unlinked - listed} 条未列明`)
      }
    }
  }
  if (flutterReconcile && !flutterReconcile.unavailable && flutterReconcile.duplicates.length > 0) {
    rows.push(
      `uiHosts flutter 重复调用点 ${flutterReconcile.extra} 条：${flutterReconcile.duplicates
        .map((item) => `${item.endpoint} x${item.count}（${item.locations.join('、')}）`)
        .join('；')}`,
    )
  }
  if (flutter) rows.push(`uiHosts flutter：files=${flutter.files} calls=${flutter.calls} linked=${flutter.linked} prefixes=${flutter.prefixes} unlinked=${flutter.unlinked} unlinkedPaths=${flutter.unlinkedPaths?.length ?? 0}`)
  if (web) rows.push(`uiHosts web（对照，不计入 Flutter 结论）：files=${web.files} calls=${web.calls} linked=${web.linked} unlinked=${web.unlinked}`)
  rows.push(`调用清单总量 routes=${inventory.routes} mapped=${inventory.mapped} unmapped=${inventory.unmapped} uiHosts=${hosts.length}`)
  rows.push(...notes)
  return { problems, rows, notes, flutter, web, hosts: hosts.length, flutterReconcile }
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...anchorProblems(root, card)]
  const scan = scanDomainEntries(root, card)
  const coverage = scan.coverage
  if (coverage.entries <= 0) problems.push('B41 入口扫描结果为零，锚点已无法支撑 Flutter 导航与宿主命令的入口清单')
  if (coverage.unmappedReasons.length !== coverage.unmapped) {
    problems.push(`UNMAPPED 数量 ${coverage.unmapped} 与原因条数 ${coverage.unmappedReasons.length} 不一致`)
  }
  if (scan.scannedFiles.length !== scan.anchorCount + 1) {
    problems.push(`扫描文件数 ${scan.scannedFiles.length} 与锚点+路由目录 ${scan.anchorCount + 1} 不一致`)
  }
  if (scan.skipped.length > 0) {
    const unexpected = scan.skipped.filter((item) => !item.reason.includes('_test.dart'))
    if (unexpected.length > 0) problems.push(`扫描跳过 ${unexpected.length} 个非测试文件：${unexpected.map((item) => item.path).join(', ')}`)
  }
  const badSurface = scan.entries.filter((entry) => !DART_SURFACES.includes(entry.surface))
  if (badSurface.length > 0) problems.push(`入口 surface 不在 route/page/style/component 内：${badSurface.map((entry) => entry.symbol).join(', ')}`)
  const ownerMissing = scan.entries.filter((entry) => !String(entry.stateOwner ?? '').includes('@'))
  if (ownerMissing.length > 0) problems.push(`入口缺少 stateOwner：${ownerMissing.map((entry) => entry.symbol).join(', ')}`)
  const effectsMissing = scan.entries.filter((entry) => !Array.isArray(entry.sideEffects) || entry.sideEffects.length === 0)
  if (effectsMissing.length > 0) problems.push(`入口缺少 sideEffects：${effectsMissing.map((entry) => entry.symbol).join(', ')}`)
  const fallbackMissing = scan.entries.filter((entry) => !entry.fallback)
  if (fallbackMissing.length > 0) problems.push(`入口缺少保底说明：${fallbackMissing.map((entry) => entry.symbol).join(', ')}`)
  if (scan.regCount === 0) problems.push('内建路由目录未清点出任何 GoRoute 注册点')
  if (scan.regCount !== EXPECTED_REGISTRATIONS) problems.push(`内建路由注册点期望 ${EXPECTED_REGISTRATIONS} 条，实际 ${scan.regCount}`)
  if (scan.unresolved.length > 0) problems.push(`存在无法解析路径的路由注册点 ${scan.unresolved.length} 条：${scan.unresolved.map((entry) => entry.symbol).join(', ')}`)
  if (scan.missingNavTargets.length > 0) problems.push(`导航项指向未注册路由：${scan.missingNavTargets.join(', ')}`)

  const counts = crossCheckInventory(root)
  problems.push(...counts.problems)

  const again = scanDomainEntries(root, card)
  const stable = JSON.stringify(again.entries) === JSON.stringify(scan.entries)
  if (!stable) problems.push('入口扫描两次结果不一致，输出不稳定')
  const sortKeys = scan.entries.map((entry) => `${entry.file}:${String(entry.line).padStart(6, '0')}:${entry.symbol}`)
  const ordered = JSON.stringify(sortKeys) === JSON.stringify([...sortKeys].sort())
  if (!ordered) problems.push('入口清单未按 file/line/symbol 稳定排序')

  const surfaces = DART_SURFACES.map((surface) => `${surface}=${scan.entries.filter((entry) => entry.surface === surface).length}`).join(' ')
  const kinds = [...new Set(scan.entries.map((entry) => entry.kind))]
    .sort()
    .map((kind) => `${kind}=${scan.entries.filter((entry) => entry.kind === kind).length}`)
    .join(' ')
  const truncated = scan.entries.filter((entry) => entry.callersTruncated).length

  const rows = [
    ...EVIDENCE_ROWS,
    `实时统计 entries=${coverage.entries} unmapped=${coverage.unmapped} routeRegistrations=${scan.regCount} unresolved=${scan.unresolved.length} truncated=${truncated}`,
    `入口种类 ${kinds}；surface ${surfaces}`,
    `扫描文件 files=${scan.scannedFiles.length}（锚点 ${scan.anchorCount} + 路由目录 1）跳过 ${scan.skipped.length}`,
    `导航项 routes=${scan.navRoutes.join(',')} 全部命中注册点=${scan.missingNavTargets.length === 0}`,
    `引用点扫描根 ${DART_SCAN_ROOT}，Dart 文本命中口径，_test.dart 一律跳过`,
    'builtinDeclaration=NoBuiltin：Core 侧没有 UI 服务声明，Flutter 导航由 Dart 注册表与路由目录承接，未完成模块不改变默认路由',
    ...counts.rows,
    `UNMAPPED 逐条原因：${coverage.unmappedReasons.join('；')}`
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `锚点 ${card.anchors.length} 条全部在盘且为文件` },
    { id: 'entries', ok: coverage.entries > 0, detail: `Flutter 导航入口 ${coverage.entries} 条，扫描文件 ${scan.scannedFiles.length} 个` },
    { id: 'unmapped-reasons', ok: coverage.unmappedReasons.length === coverage.unmapped, detail: `UNMAPPED ${coverage.unmapped} 条，原因 ${coverage.unmappedReasons.length} 条` },
    { id: 'classification', ok: badSurface.length === 0 && ownerMissing.length === 0 && effectsMissing.length === 0 && fallbackMissing.length === 0, detail: `每条入口都有 surface/stateOwner/sideEffects/fallback，种类 ${kinds}` },
    { id: 'route-registrations', ok: scan.regCount === EXPECTED_REGISTRATIONS && scan.unresolved.length === 0, detail: `GoRoute 注册点 ${scan.regCount} 条全部解析为绝对路径` },
    { id: 'navigation-targets', ok: scan.missingNavTargets.length === 0 && scan.navRoutes.length >= 3, detail: `导航项 ${scan.navRoutes.length} 条全部落在注册点集合内` },
    { id: 'inventory', ok: counts.problems.length === 0, detail: `flutter calls=${counts.flutter?.calls ?? 0} linked=${counts.flutter?.linked ?? 0} 记账缺口 ${counts.notes.length} 条` },
    { id: 'determinism', ok: stable && ordered, detail: `两次扫描一致=${stable} 稳定排序=${ordered}` },
    { id: 'test-skip', ok: scan.entries.every((entry) => !entry.file.endsWith('_test.dart')), detail: `清单内不含 _test.dart 文件，跳过 ${scan.skipped.length} 个测试文件` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.dart')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: {
      ...coverage,
      builtinDeclaration: 'NoBuiltin',
      routeRegistrations: scan.regCount,
      unresolvedRegistrations: scan.unresolved.length,
      scannedFiles: scan.scannedFiles.length,
      skipped: scan.skipped.length,
      navigationItems: scan.navRoutes.length,
      callerFiles: scan.entries.reduce((total, entry) => total + entry.callers.length, 0),
      flutterCalls: counts.flutter?.calls ?? 0,
      flutterLinked: counts.flutter?.linked ?? 0,
      flutterUnlinked: counts.flutter?.unlinked ?? 0,
      flutterPrefixes: counts.flutter?.prefixes ?? 0,
      flutterUnlinkedListed: counts.flutter?.unlinkedPaths?.length ?? 0,
      flutterUnlinkedDuplicates: counts.flutterReconcile && !counts.flutterReconcile.unavailable ? counts.flutterReconcile.extra : 0,
      webCalls: counts.web?.calls ?? 0,
      webLinked: counts.web?.linked ?? 0
    },
    sourceHash: sourceHash(root, [...card.anchors, BUILTIN_ROUTE_CATALOG_FILE, 'mobile_app/lib/app/app_routes.dart', INVENTORY_FILE]),
    command: `node scripts/rsi/b41-s01-matrix.mjs && node --test scripts/rsi/__tests__/b41-s01-matrix.test.mjs（引用点扫描根 ${DART_SCAN_ROOT}，Dart 文本命中口径）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 mobile_app/lib 的 Dart 源码与调用清单；未运行 flutter、未启动模拟器或真机、未启动 Core、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
