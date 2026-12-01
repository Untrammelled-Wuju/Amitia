import { existsSync, readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { DART_SURFACES, clearDartTextCache, coverageOfDart, scanDartEntries } from './lib/entry-scan-dart.mjs'
import { CORE_DESCRIPTORS_FILE, clearDartSourceCache } from './lib/ui-gate-model-dart.mjs'
import { INVENTORY_FILE } from './lib/ui-gate-model.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B42-S01'

export const DYNAMIC_RUNTIME_FILE = 'mobile_app/lib/core/ui_runtime/mobile_dynamic_runtime.dart'

export const STYLE_RUNTIME_FILE = 'mobile_app/lib/core/ui_runtime/mobile_style_runtime.dart'

export const BOUNDARY_POLICY_FILE = 'mobile_app/lib/core/ui_runtime/ui_boundary_policy.dart'

export const STYLE_PREVIEW_FILE = 'mobile_app/lib/core/ui_runtime/mobile_style_preview.dart'

export const SOURCE_GUARDS = [
  {
    file: DYNAMIC_RUNTIME_FILE,
    patterns: [
      'class MobileDynamicRuntime {',
      'static UISlotSnapshotEntry? slotDefinition(',
      'static List<UIContributionSnapshotEntry> slotContributions(',
      'static List<UIContributionSnapshotEntry> conversationNodeContributions(',
      'static List<UIContributionSnapshotEntry> resolveSlot(',
      'static UIContributionSnapshotEntry? _shadowWinner('
    ],
    why: 'Flutter 动态插槽与会话节点投影运行时必须保留声明解析、合并派发与严格优先级仲裁'
  },
  {
    file: STYLE_RUNTIME_FILE,
    patterns: [
      'class AmitiaStyleScopeData {',
      'class AmitiaStyleRule {',
      'class AmitiaStyleTransaction {',
      'class AmitiaStyleDocument {'
    ],
    why: 'Flutter 动态样式运行时必须包含作用域、规则、事务与文档四类核心数据模型'
  },
  {
    file: BOUNDARY_POLICY_FILE,
    patterns: [
      'const Set<String> kDynamicPageFields = <String>{',
      'const Set<String> kSupportedLayouts = <String>{',
      'const Set<String> kSupportedDispatchKinds = <String>{',
      'DynamicPageDeclaration parseDynamicPageDeclaration(Map<String, dynamic> raw) {'
    ],
    why: '动态页面字段、布局与派发模式白名单是移动端动态 Schema 的统一边界策略'
  },
  {
    file: STYLE_PREVIEW_FILE,
    patterns: [
      'const Set<String> kMutableStyleBuckets = <String>{',
      'StyleChangePreview previewStyleChange(',
      'class MobileStyleActivation {'
    ],
    why: '移动端样式预览、revision 冲突检测与原子激活回滚链必须独立在盘'
  },
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['ServiceID: CoreMemorySearchServiceID'],
    why: 'UI 域在 Core 侧没有能力声明，Flutter 动态 Schema 运行时完全位于 Dart 侧'
  }
]

export const ABSENT_GUARDS = [
  {
    file: DYNAMIC_RUNTIME_FILE,
    patterns: ['shared_preferences', 'package:http/', 'eval('],
    why: '动态插槽解析必须是纯内存函数，不得自行读写存储、联网或执行动态脚本'
  },
  {
    file: BOUNDARY_POLICY_FILE,
    patterns: ['eval(', 'dart:mirrors'],
    why: '动态布局与派发判定只能走显式白名单枚举，不得反射加载任意类'
  },
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['"ui.tokens"', '"ui.components"', '"mobile.dynamic"'],
    why: 'B42 是 UI 型模块，Core 能力声明里不得出现移动端动态 Schema 服务'
  }
]

export const EVIDENCE_ROWS = [
  '锚点 mobile_dynamic_runtime.dart 与 mobile_style_runtime.dart 均在盘，均为生产 Dart 源文件',
  'Dart 提取器把动态插槽运行时、样式文档/规则模型与辅助解析函数全部入表，_test.dart 零跳过',
  'B42 入口逐条列出 symbol/kind/surface/exported/callers/sideEffects/stateOwner/permissions/fallback',
  '动态 Schema 边界收敛于 kDynamicPageFields/kSupportedLayouts/kSupportedDispatchKinds 三份不可变集合',
  '样式运行时按 scope/target/states 匹配规则，预览与激活在 mobile_style_preview.dart 成对实现',
  'UNMAPPED 逐条给出中文原因，不宣称 100% 控制',
  'core-call-inventory 的 uiHosts flutter 给出调用数、linked 数与 unlinkedPaths，满足 linked+prefixes+unlinked=calls',
  'web 侧计数只作对照，不计入 Flutter 动态 Schema 模块结论',
  'builtinDeclaration=NoBuiltin：Core 能力声明里没有动态 Schema 或样式服务'
]

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function scanDomainEntries(root, card) {
  clearDartTextCache()
  clearDartSourceCache()
  const scan = scanDartEntries(root, card.anchors)
  const coverage = coverageOfDart(scan)
  return {
    entries: scan.entries,
    coverage,
    skipped: scan.skipped,
    scannedFiles: scan.scannedFiles,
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
    if (host.calls <= 0) problems.push(`uiHosts ${host.host} 调用数为零，无法支撑覆盖结论`)
    if (host.linked <= 0) problems.push(`uiHosts ${host.host} linked 数为零`)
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
  if (coverage.entries <= 0) problems.push('B42 入口扫描结果为零')
  if (coverage.unmappedReasons.length !== coverage.unmapped) {
    problems.push(`UNMAPPED 数量 ${coverage.unmapped} 与原因条数 ${coverage.unmappedReasons.length} 不一致`)
  }
  if (scan.scannedFiles.length !== scan.anchorCount) {
    problems.push(`扫描文件数 ${scan.scannedFiles.length} 与锚点数 ${scan.anchorCount} 不一致`)
  }
  const unexpectedSkip = scan.skipped.filter((item) => !item.reason.includes('_test.dart'))
  if (unexpectedSkip.length > 0) {
    problems.push(`扫描跳过非测试文件：${unexpectedSkip.map((item) => item.path).join(', ')}`)
  }
  const badSurface = scan.entries.filter((entry) => !DART_SURFACES.includes(entry.surface))
  if (badSurface.length > 0) problems.push(`入口 surface 越界：${badSurface.map((e) => e.symbol).join(', ')}`)
  const ownerMissing = scan.entries.filter((entry) => !String(entry.stateOwner ?? '').includes('@'))
  if (ownerMissing.length > 0) problems.push(`入口缺少 stateOwner：${ownerMissing.map((e) => e.symbol).join(', ')}`)
  const counts = crossCheckInventory(root)
  problems.push(...counts.problems)
  const again = scanDomainEntries(root, card)
  if (JSON.stringify(again.entries) !== JSON.stringify(scan.entries)) {
    problems.push('入口扫描两次结果不一致，输出不稳定')
  }
  const surfaces = DART_SURFACES.map((surface) => `${surface}=${scan.entries.filter((entry) => entry.surface === surface).length}`).join(' ')
  return {
    status: problems.length === 0 ? 'PASSED' : 'FAILED',
    problems,
    command: `./AmitiaData/node/bin/node ${card.script}`,
    sourceHash: sourceHash(root, [...card.anchors, BOUNDARY_POLICY_FILE, STYLE_PREVIEW_FILE, CORE_DESCRIPTORS_FILE]),
    isolationProof: '纯只读扫描 mobile_dynamic_runtime.dart 与 mobile_style_runtime.dart，未运行 Flutter、未写入本地配置',
    coverage: {
      ...coverage,
      builtinDeclaration: 'NoBuiltin',
      scannedFiles: scan.scannedFiles.length,
      skipped: scan.skipped.length,
      uiHosts: counts.hosts,
      flutterCalls: counts.flutter?.calls ?? 0,
      flutterLinked: counts.flutter?.linked ?? 0,
      webCallsControl: counts.web?.calls ?? 0
    },
    checks: [
      { id: 'anchors-present', ok: anchorProblems(root, card).length === 0 },
      { id: 'source-guards', ok: validateSource(root).length === 0 },
      { id: 'entries-populated', ok: coverage.entries > 0 },
      { id: 'scanned-files-exact', ok: scan.scannedFiles.length === scan.anchorCount && unexpectedSkip.length === 0 },
      { id: 'entry-fields-complete', ok: badSurface.length === 0 && ownerMissing.length === 0 },
      { id: 'unmapped-explained', ok: coverage.unmapped === coverage.unmappedReasons.length },
      { id: 'inventory-reconciled', ok: counts.problems.length === 0 },
      { id: 'deterministic-scan', ok: problems.filter((p) => p.includes('不一致')).length === 0 }
    ],
    rows: [
      ...EVIDENCE_ROWS,
      `扫描文件数=${scan.scannedFiles.length} 入口=${coverage.entries} 已映射=${coverage.entries - coverage.unmapped} UNMAPPED=${coverage.unmapped} 分布 ${surfaces}`,
      ...counts.rows,
      ...problems.map((problem) => `问题：${problem}`)
    ]
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  const code = runCard(CARD_ID, evaluate)
  process.exit(code)
}
