import { existsSync, readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { DART_SURFACES, clearDartTextCache, coverageOfDart, scanDartEntries } from './lib/entry-scan-dart.mjs'
import { BUILTIN_ROUTE_CATALOG_FILE, CORE_DESCRIPTORS_FILE, clearDartSourceCache } from './lib/ui-gate-model-dart.mjs'
import { INVENTORY_FILE } from './lib/ui-gate-model.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B43-S01'

export const TAB_HOST_FILE = 'mobile_app/lib/core/ui_runtime/provider_tab_host.dart'

export const ROUTE_SURFACE_HOST_FILE = 'mobile_app/lib/core/ui_runtime/route_surface_provider_host.dart'

export const PROVIDER_HOST_FILE = 'mobile_app/lib/core/ui_runtime/ui_provider_host.dart'

export const PAGE_REGISTRY_FILE = 'mobile_app/lib/core/ui_runtime/ui_page_provider_registry.dart'

export const EXPECTED_REGISTRATIONS = 107

export const SOURCE_GUARDS = [
  {
    file: TAB_HOST_FILE,
    patterns: [
      'class ProviderTabHost extends ConsumerStatefulWidget {',
      'UIPageProviderRegistry.resolve(',
      'if (metadata == null) return widget.fallback;',
      'MobilePageFailureBoundary(',
      'UIProviderHost('
    ],
    why: 'Tab 插件页宿主经 UIPageProviderRegistry 解析、无 provider 落原生 fallback、异常由 MobilePageFailureBoundary 隔离（R09-07 后结构）'
  },
  {
    file: ROUTE_SURFACE_HOST_FILE,
    patterns: [
      'String? capabilityForBuiltinRoute(String route) {',
      'class RouteSurfaceProviderHost extends ConsumerStatefulWidget {',
      "if (route == '/chat') return null;",
      "if (route == '/settings/ui-providers') return null;",
      'if (capability == null) return widget.child;',
      'UIProviderHost('
    ],
    why: '业务路由 Surface 宿主保留会话壳/设置恢复页的不可替换跳过名单，并挂载 UIProviderHost（R09-07 后结构）'
  },
  {
    file: PROVIDER_HOST_FILE,
    patterns: [
      'class UIProviderHost extends ConsumerStatefulWidget {',
      'void _advanceFallback(Object error) {',
      'MobilePageFailureJournal.record(',
      'case UIProviderEntryType.schemaRenderer:',
      'case UIProviderEntryType.webRestricted:'
    ],
    why: 'UIProviderHost 是 Flutter 外部渲染分发与失败推进 fallbackChain 的唯一总控组件'
  },
  {
    file: PAGE_REGISTRY_FILE,
    patterns: [
      'static UIProviderDefinition? resolve(',
      'static String? extensionIdForPageId('
    ],
    why: '页面提供者解析与 pageId 归属反查必须成对存在'
  },
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['ServiceID: CoreMemorySearchServiceID'],
    why: 'UI 域在 Core 侧没有能力声明，Flutter 插件页由 Dart Host 承接'
  }
]

export const ABSENT_GUARDS = [
  {
    file: ROUTE_SURFACE_HOST_FILE,
    patterns: ['GoRoute(', 'shared_preferences'],
    why: 'Surface 宿主不得擅自注入路由或读写本地存储'
  },
  {
    file: TAB_HOST_FILE,
    patterns: ['shared_preferences', 'package:http/'],
    why: 'Tab 插件页宿主必须保持声明式消费 snapshot 与 fallback'
  },
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['"extension.page"', '"page.provider"', '"extension.center"'],
    why: 'B43 属 UI 型模块，Core 目录禁止出现插件页服务声明'
  }
]

export const EVIDENCE_ROWS = [
  '锚点 provider_tab_host.dart 与 route_surface_provider_host.dart 均在盘，均为生产 Dart 源文件',
  'Dart 提取器联动 builtin_route_catalog.dart 一并扫描，纳入 7 个宿主入口与 107 条 GoRoute 注册点',
  'B43 入口逐条列出 symbol/kind/surface/exported/callers/sideEffects/stateOwner/permissions/fallback',
  '/chat 与 /settings/ui-providers 在 capabilityForBuiltinRoute 返回 null，从源头保留安全恢复壳',
  'UIProviderHost 通过 fallbackChain + _advanceFallback + MobilePageFailureJournal 记录故障并逐步降级至 builtin fallback',
  'UNMAPPED 逐条给出中文原因，不宣称 100% 控制',
  'core-call-inventory 的 uiHosts flutter 给出调用数、linked 数与 unlinkedPaths，web 侧只作对照',
  'builtinDeclaration=NoBuiltin：Core 能力声明里无插件页服务'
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
  return {
    entries: scan.entries,
    coverage,
    skipped: scan.skipped,
    scannedFiles: scan.scannedFiles,
    regCount: routes.length,
    unresolved,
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
    if (listed !== host.unlinked) {
      notes.push(`uiHosts ${host.host} 记账缺口：unlinked=${host.unlinked}，unlinkedPaths 只列出 ${listed} 条，差额 ${host.unlinked - listed} 条未列明`)
    }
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
  const coverage = scan.coverage
  if (coverage.entries <= 0) problems.push('B43 入口扫描结果为零')
  if (coverage.unmappedReasons.length !== coverage.unmapped) {
    problems.push(`UNMAPPED 数量 ${coverage.unmapped} 与原因条数 ${coverage.unmappedReasons.length} 不一致`)
  }
  if (scan.scannedFiles.length !== scan.anchorCount + 1) {
    problems.push(`扫描文件数 ${scan.scannedFiles.length} 与锚点+路由目录 ${scan.anchorCount + 1} 不一致`)
  }
  if (scan.regCount !== EXPECTED_REGISTRATIONS) {
    problems.push(`内建路由注册点期望 ${EXPECTED_REGISTRATIONS} 条，实际 ${scan.regCount}`)
  }
  if (scan.unresolved.length > 0) {
    problems.push(`存在未解析路径路由：${scan.unresolved.map((e) => e.symbol).join(', ')}`)
  }
  const counts = crossCheckInventory(root)
  problems.push(...counts.problems)
  const again = scanDomainEntries(root, card)
  if (JSON.stringify(again.entries) !== JSON.stringify(scan.entries)) {
    problems.push('入口扫描两次结果不一致')
  }
  const surfaces = DART_SURFACES.map((surface) => `${surface}=${scan.entries.filter((entry) => entry.surface === surface).length}`).join(' ')
  return {
    status: problems.length === 0 ? 'PASSED' : 'FAILED',
    problems,
    command: `./AmitiaData/node/bin/node ${card.script}`,
    sourceHash: sourceHash(root, [...card.anchors, PROVIDER_HOST_FILE, PAGE_REGISTRY_FILE, BUILTIN_ROUTE_CATALOG_FILE, CORE_DESCRIPTORS_FILE]),
    isolationProof: '纯只读扫描 provider_tab_host.dart、route_surface_provider_host.dart 与内建路由目录，未启动 Flutter',
    coverage: {
      ...coverage,
      builtinDeclaration: 'NoBuiltin',
      scannedFiles: scan.scannedFiles.length,
      skipped: scan.skipped.length,
      routeRegistrations: scan.regCount,
      uiHosts: counts.hosts,
      flutterCalls: counts.flutter?.calls ?? 0,
      flutterLinked: counts.flutter?.linked ?? 0,
      webCallsControl: counts.web?.calls ?? 0
    },
    checks: [
      { id: 'anchors-present', ok: anchorProblems(root, card).length === 0 },
      { id: 'source-guards', ok: validateSource(root).length === 0 },
      { id: 'entries-populated', ok: coverage.entries > 0 },
      { id: 'scanned-files-exact', ok: scan.scannedFiles.length === scan.anchorCount + 1 },
      { id: 'routes-exact', ok: scan.regCount === EXPECTED_REGISTRATIONS && scan.unresolved.length === 0 },
      { id: 'unmapped-explained', ok: coverage.unmapped === coverage.unmappedReasons.length },
      { id: 'inventory-reconciled', ok: counts.problems.length === 0 },
      { id: 'deterministic-scan', ok: problems.filter((p) => p.includes('不一致')).length === 0 }
    ],
    rows: [
      ...EVIDENCE_ROWS,
      `扫描文件数=${scan.scannedFiles.length} 入口=${coverage.entries} 已映射=${coverage.entries - coverage.unmapped} UNMAPPED=${coverage.unmapped} 路由注册=${scan.regCount} 分布 ${surfaces}`,
      ...counts.rows,
      ...problems.map((p) => `问题：${p}`)
    ]
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  const code = runCard(CARD_ID, evaluate)
  process.exit(code)
}
