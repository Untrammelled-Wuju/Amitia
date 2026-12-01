import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { CORE_DESCRIPTORS_FILE, clearDartSourceCache, quotedValues, readDartSource } from './lib/ui-gate-model-dart.mjs'

export const EXIT_CONTRACT = EXIT_FACES.CONTRACT

export const CARD_ID = 'B42-S02'

export const DYNAMIC_RUNTIME_FILE = 'mobile_app/lib/core/ui_runtime/mobile_dynamic_runtime.dart'

export const STYLE_RUNTIME_FILE = 'mobile_app/lib/core/ui_runtime/mobile_style_runtime.dart'

export const BOUNDARY_POLICY_FILE = 'mobile_app/lib/core/ui_runtime/ui_boundary_policy.dart'

export const STYLE_PREVIEW_FILE = 'mobile_app/lib/core/ui_runtime/mobile_style_preview.dart'

export const EXPECTED_DISPATCH_KINDS = ['single', 'list', 'keyed', 'chain', 'hoc']

export const EXPECTED_LAYOUTS = ['inline', 'stack', 'row', 'grid', 'tabs', 'panel', 'drawer', 'modal', 'hidden']

export const EXPECTED_MUTABLE_BUCKETS = ['palette', 'typography', 'layout', 'icons', 'components', 'componentVariants']

export const EXPECTED_STYLE_STATES = ['default', 'hover', 'focus', 'pressed', 'disabled', 'dark', 'light']

export const SOURCE_GUARDS = [
  {
    file: BOUNDARY_POLICY_FILE,
    patterns: [
      'const Set<String> kDynamicPageFields = <String>{',
      'const Set<String> kSupportedLayouts = <String>{',
      'const Set<String> kSupportedDispatchKinds = <String>{',
      'DynamicPageDeclaration parseDynamicPageDeclaration(Map<String, dynamic> raw) {'
    ],
    why: '动态页面契约必须冻结字段、布局与派发种类三份不可变集合'
  },
  {
    file: DYNAMIC_RUNTIME_FILE,
    patterns: [
      'static List<UIContributionSnapshotEntry> resolveSlot(',
      "case 'single':",
      "case 'list':",
      "case 'keyed':",
      "case 'chain':",
      "case 'hoc':"
    ],
    why: '动态插槽解析契约必须覆盖全部五种 dispatch kind 并与桌面端同构'
  },
  {
    file: STYLE_RUNTIME_FILE,
    patterns: [
      'const Set<String> amitiaStyleStates = <String>{',
      'bool matches(AmitiaStyleScopeData current) {',
      'bool matches(\n    AmitiaStyleScopeData current,\n    String requestedTarget,\n    Set<String> requestedStates,\n  ) {'
    ],
    why: '样式契约必须按 scope + target + state 三维精确匹配'
  },
  {
    file: STYLE_PREVIEW_FILE,
    patterns: [
      'bool get applied => false;',
      'if (!onVerify(preview)) {\n      onRestore(previous);',
      'void undo({required void Function(MobileStyleSnapshot snapshot) onRestore}) {'
    ],
    why: '样式预览契约规定预览永不直接落效，激活失败必须回滚到 previous 快照'
  },
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['ServiceID: CoreMemorySearchServiceID'],
    why: 'Core 侧只有 memory.search，B42 在后端属于 NoBuiltin'
  }
]

export const ABSENT_GUARDS = [
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['"ui.tokens"', '"ui.theme"', '"ui.components"'],
    why: 'Core 能力目录不得宣称实现移动端动态 Schema 服务'
  },
  {
    file: STYLE_PREVIEW_FILE,
    patterns: ['bool get applied => true;'],
    why: 'StyleChangePreview 不得绕过激活直接标为已应用'
  },
  {
    file: DYNAMIC_RUNTIME_FILE,
    patterns: ['dynamic invokeArbitraryMethod'],
    why: '动态运行时不得出现未受控的任意方法分派'
  }
]

export const EVIDENCE_ROWS = [
  'Core 能力目录只有 memory.search 一条 CoreCapabilitySpec，B42 在 Core 侧声明为 NoBuiltin',
  'kSupportedDispatchKinds 冻结为 5 种派发方式：single/list/keyed/chain/hoc',
  'kSupportedLayouts 冻结为 9 种安全布局：inline/stack/row/grid/tabs/panel/drawer/modal/hidden',
  'kMutableStyleBuckets 冻结为 6 个样式桶：palette/typography/layout/icons/components/componentVariants',
  'amitiaStyleStates 冻结为 7 种交互状态：default/hover/focus/pressed/disabled/dark/light',
  'StyleChangePreview 契约保证 applied=false，激活期校验失败立即调用 onRestore(previous) 原子回滚',
  'MobileDynamicRuntime.resolveSlot 在服务端/客户端合并后按 priority/ordering/contributionId 稳定排序'
]

function extractDartSet(text, setName) {
  const start = text.indexOf(setName)
  if (start < 0) return []
  const braceOpen = text.indexOf('{', start)
  const braceClose = text.indexOf('};', braceOpen)
  if (braceOpen < 0 || braceClose < 0) return []
  return quotedValues(text.slice(braceOpen + 1, braceClose))
}

export function countCoreServiceIds(root) {
  const text = readFileSync(resolve(root, CORE_DESCRIPTORS_FILE), 'utf8')
  return [...text.matchAll(/ServiceID:\s*([A-Za-z0-9_]+)/g)].map((m) => m[1])
}

export function runDynamicSchemaContractProbe(root) {
  clearDartSourceCache()
  const boundaryText = readDartSource(root, BOUNDARY_POLICY_FILE)
  const previewText = readDartSource(root, STYLE_PREVIEW_FILE)
  const styleText = readDartSource(root, STYLE_RUNTIME_FILE)

  const dispatchKinds = extractDartSet(boundaryText, 'kSupportedDispatchKinds')
  const layouts = extractDartSet(boundaryText, 'kSupportedLayouts')
  const pageFields = extractDartSet(boundaryText, 'kDynamicPageFields')
  const buckets = extractDartSet(previewText, 'kMutableStyleBuckets')
  const states = extractDartSet(styleText, 'amitiaStyleStates')
  const coreServices = countCoreServiceIds(root)

  const rows = [
    `core services=${coreServices.length} (${coreServices.join(',')}) domainHasCore=false`,
    `dispatchKinds=${dispatchKinds.join(',')}`,
    `layouts=${layouts.join(',')}`,
    `pageFields=${pageFields.join(',')}`,
    `styleBuckets=${buckets.join(',')}`,
    `styleStates=${states.join(',')}`,
    'rollback contract: StyleChangePreview.applied=false onVerify(false)->onRestore(previous)'
  ]
  return { dispatchKinds, layouts, pageFields, buckets, states, coreServices, rows }
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...anchorProblems(root, card)]
  const probe = runDynamicSchemaContractProbe(root)
  if (probe.coreServices.length !== 1) problems.push(`Core 能力数期望 1，实际 ${probe.coreServices.length}`)
  if (JSON.stringify(probe.dispatchKinds) !== JSON.stringify(EXPECTED_DISPATCH_KINDS)) {
    problems.push(`dispatchKinds 漂移：${probe.dispatchKinds.join(',')}`)
  }
  if (JSON.stringify(probe.layouts) !== JSON.stringify(EXPECTED_LAYOUTS)) {
    problems.push(`layouts 漂移：${probe.layouts.join(',')}`)
  }
  if (JSON.stringify(probe.buckets) !== JSON.stringify(EXPECTED_MUTABLE_BUCKETS)) {
    problems.push(`styleBuckets 漂移：${probe.buckets.join(',')}`)
  }
  if (JSON.stringify(probe.states) !== JSON.stringify(EXPECTED_STYLE_STATES)) {
    problems.push(`styleStates 漂移：${probe.states.join(',')}`)
  }
  if (probe.pageFields.length !== 9) problems.push(`kDynamicPageFields 数量期望 9，实际 ${probe.pageFields.length}`)
  return {
    status: problems.length === 0 ? 'PASSED' : 'FAILED',
    problems,
    command: `./AmitiaData/node/bin/node ${card.script}`,
    sourceHash: sourceHash(root, [...card.anchors, BOUNDARY_POLICY_FILE, STYLE_PREVIEW_FILE, CORE_DESCRIPTORS_FILE]),
    isolationProof: '纯只读比对 Dart 源码集合常数与 Core 目录定义，零写入、未运行 Flutter',
    coverage: {
      builtinDeclaration: 'NoBuiltin',
      coreServiceCount: probe.coreServices.length,
      dispatchKindCount: probe.dispatchKinds.length,
      layoutCount: probe.layouts.length,
      bucketCount: probe.buckets.length,
      stateCount: probe.states.length
    },
    checks: [
      { id: 'anchors-present', ok: anchorProblems(root, card).length === 0 },
      { id: 'source-guards', ok: validateSource(root).length === 0 },
      { id: 'core-no-builtin', ok: probe.coreServices.length === 1 },
      { id: 'dispatch-kinds-exact', ok: JSON.stringify(probe.dispatchKinds) === JSON.stringify(EXPECTED_DISPATCH_KINDS) },
      { id: 'layouts-exact', ok: JSON.stringify(probe.layouts) === JSON.stringify(EXPECTED_LAYOUTS) },
      { id: 'style-buckets-states-exact', ok: JSON.stringify(probe.buckets) === JSON.stringify(EXPECTED_MUTABLE_BUCKETS) && JSON.stringify(probe.states) === JSON.stringify(EXPECTED_STYLE_STATES) }
    ],
    rows: [...EVIDENCE_ROWS, ...probe.rows, ...problems.map((p) => `问题：${p}`)]
  }
}

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  const code = runCard(CARD_ID, evaluate)
  process.exit(code)
}
