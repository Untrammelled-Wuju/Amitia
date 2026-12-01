import { existsSync, readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { UI_SCAN_ROOT, UI_SURFACES, clearUITextCache, coverageOfUI, scanUIEntries } from './lib/entry-scan-ui.mjs'
import {
  INVENTORY_FILE,
  PAGE_PROVIDER_FILE,
  PROVIDER_RUNTIME_FILE,
  STYLE_ENGINE_FILE,
  STYLE_RUNTIME_FILE,
  SURFACE_CATALOG_FILE,
  UI_TYPES_FILE,
  clearSourceCache,
  parseStyleCommandFields,
  parseUICapabilities,
  parseUISurfaceDefinitions
} from './lib/ui-gate-model.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B39-S01'

export const CORE_DESCRIPTORS_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'

export const EXPECTED_CAPABILITIES = ['ui.components', 'ui.icons', 'ui.theme', 'ui.tokens']

export const SOURCE_GUARDS = [
  {
    file: STYLE_RUNTIME_FILE,
    patterns: [
      'export function applyStylePatchToDocument(patch: StylePatch)',
      'export function applyStyleRules(rules: StyleRule[])',
      'export function applyStyleRuntime(patch: StylePatch, rules: StyleRule[])',
      'applyStyleTokens(tokens, mapValue(patch, "componentVariants"));',
      'applyStyleRulesToDocument(rules);'
    ],
    why: '样式运行时必须由「token 映射 + 规则注入」两段组成，任一段缺失都会让样式面失控'
  },
  {
    file: PAGE_PROVIDER_FILE,
    patterns: [
      'export function resolvePageProvider(',
      'providerHasRouteSelectors(provider) &&',
      'if (routeCandidates.length > 0) return routeCandidates[0];',
      'if (resolved.builtin) return resolved;',
      'return builtin;'
    ],
    why: '组件/页面提供者解析必须保留内建优先与选择器约束，S01 只校验该解析面存在'
  },
  {
    file: UI_TYPES_FILE,
    patterns: ['"ui.theme", "ui.tokens", "ui.icons", "ui.components",', 'export function isUIProviderCapability(value: string): value is UIProviderCapability'],
    why: '样式与组件面必须以 UI 能力声明，能力白名单是拒绝非法 Surface 的依据'
  },
  {
    file: STYLE_ENGINE_FILE,
    patterns: ['export function isSafeStyleProperty(property: string): boolean {', 'export function isSafeStyleValue(value: unknown, property: string): boolean {'],
    why: '样式属性与取值的安全校验是动态 Schema 闸的实现面'
  },
  {
    file: SURFACE_CATALOG_FILE,
    patterns: ['export const UI_SURFACE_DEFINITIONS: readonly UISurfaceDefinition[] = [', 'export function canonicalUISurfaceId(rawRoute: string): string'],
    why: 'Surface 目录决定了插件声明的 Surface 选择器能否命中任何路由'
  },
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['ServiceID: CoreMemorySearchServiceID'],
    why: 'Core 侧没有样式/组件能力声明，B39 对应 NoBuiltin'
  }
]

export const ABSENT_GUARDS = [
  {
    file: STYLE_RUNTIME_FILE,
    patterns: ['fetch(', 'localStorage', 'sessionStorage', 'apiClient'],
    why: '样式运行时只把 token 与规则落到文档，不得联网或写存储'
  },
  {
    file: PAGE_PROVIDER_FILE,
    patterns: ['document.', 'fetch(', 'localStorage'],
    why: '组件提供者解析必须是纯函数，不得在解析期触碰 DOM、网络或存储'
  },
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['"ui.tokens"', '"ui.components"', '"ui.theme"', '"ui.icons"'],
    why: 'B39 是 UI 型模块，Core 能力声明里不得出现样式/组件服务'
  }
]

export const EVIDENCE_ROWS = [
  '锚点 styleRuntime.ts 与 pageProviderRegistry.ts 均在盘，均为生产 TypeScript 源文件',
  '入口扫描把样式运行时三个导出函数与组件解析链全部入表，并列出 callers 与消费方文件',
  '样式面入口分成 style 与 page 两类 surface，逐条给出 sideEffects/stateOwner/permissions/fallback',
  '样式运行时的 DOM 写入发生在 styleEngine/document 层，本文件只做 token 映射与规则转交',
  'Surface 目录 UI_SURFACE_DEFINITIONS 登记 10 个 Surface，决定插件选择器能否命中',
  'UI 能力白名单包含 ui.theme/ui.tokens/ui.icons/ui.components 四条样式与组件能力',
  'core-call-inventory 的 uiHosts 给出 web 侧调用数与 linked 数，并满足 linked+prefixes+unlinked=calls',
  'flutter 侧计数只作对照，不计入 Web 模块的覆盖结论',
  'UNMAPPED 逐条给出中文原因，无 UNMAPPED 时也必须给出空原因表',
  'builtinDeclaration=NoBuiltin：样式与组件由前端运行时与内建主题提供，Core 侧没有对应能力实现'
]

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function crossCheckInventory(root) {
  const problems = []
  const rows = []
  const path = resolve(root, INVENTORY_FILE)
  if (!existsSync(path)) return { problems: [`调用清单缺失：${INVENTORY_FILE}`], rows, web: null, flutter: null }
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
  if (web) rows.push(`uiHosts web：files=${web.files} calls=${web.calls} linked=${web.linked} prefixes=${web.prefixes} unlinked=${web.unlinked}`)
  if (flutter) rows.push(`uiHosts flutter（对照，不计入 Web 结论）：files=${flutter.files} calls=${flutter.calls} linked=${flutter.linked} unlinked=${flutter.unlinked}`)
  return { problems, rows, web, flutter }
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...anchorProblems(root, card)]
  clearUITextCache()
  clearSourceCache()
  const scan = scanUIEntries(root, card.anchors)
  const coverage = coverageOfUI(scan)
  if (coverage.entries <= 0) problems.push('B39 入口扫描结果为零，锚点已无法支撑 Web 组件与样式的入口清单')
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

  const surfaces = parseUISurfaceDefinitions(root)
  if (surfaces.length < 10) problems.push(`Surface 目录条目数期望至少 10，实际 ${surfaces.length}`)
  const capabilities = parseUICapabilities(root)
  const missingCapabilities = EXPECTED_CAPABILITIES.filter((capability) => !capabilities.includes(capability))
  if (missingCapabilities.length > 0) problems.push(`UI 能力白名单缺少样式/组件能力：${missingCapabilities.join(', ')}`)
  const styleFields = parseStyleCommandFields(root)
  if (!styleFields.actions.apply || styleFields.ruleFields.length === 0) problems.push('样式命令字段表未解析出来，动态 Schema 闸无法判定')

  const inventory = crossCheckInventory(root)
  problems.push(...inventory.problems)

  const again = scanUIEntries(root, [...card.anchors].reverse())
  const stable = JSON.stringify(again.entries) === JSON.stringify(scan.entries)
  if (!stable) problems.push('入口扫描两次结果不一致，输出不稳定')
  const keys = scan.entries.map((entry) => `${entry.file}:${String(entry.line).padStart(6, '0')}:${entry.symbol}`)
  const ordered = JSON.stringify(keys) === JSON.stringify([...keys].sort())
  if (!ordered) problems.push('入口清单未按 file/line/symbol 稳定排序')

  const consumerFiles = [...new Set(scan.entries.flatMap((entry) => entry.callers.map((caller) => caller.file)))].sort()
  const vueConsumers = consumerFiles.filter((file) => file.endsWith('.vue'))
  const surfacesOfEntries = UI_SURFACES.map((surface) => `${surface}=${scan.entries.filter((entry) => entry.surface === surface).length}`).join(' ')

  const rows = [
    ...EVIDENCE_ROWS,
    `实时统计 entries=${coverage.entries} unmapped=${coverage.unmapped} scannedFiles=${scan.scannedFiles.length} skipped=${scan.skipped.length}`,
    `入口 surface ${surfacesOfEntries}；消费方文件 ${consumerFiles.length} 个，其中 .vue 组件 ${vueConsumers.length} 个`,
    `Surface 目录 ids=${surfaces.map((surface) => surface.id).join(',')}`,
    `UI 能力白名单 capabilities=${capabilities.length} 条，样式与组件能力 ${EXPECTED_CAPABILITIES.join('/')} 全部在列`,
    `样式命令字段表 apply=${styleFields.actions.apply?.length ?? 0} 项 ruleFields=${styleFields.ruleFields.length} 项`,
    'builtinDeclaration=NoBuiltin：Core 侧没有样式/组件能力声明，内建主题与组件解析链由前端运行时提供',
    ...inventory.rows,
    `UNMAPPED 逐条原因：${coverage.unmappedReasons.length === 0 ? '无（全部入口均有生产引用）' : coverage.unmappedReasons.join('；')}`
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `锚点 ${card.anchors.length} 条全部在盘且为文件` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.ts')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'entries', ok: coverage.entries > 0, detail: `Web 样式/组件入口 ${coverage.entries} 条，扫描文件 ${scan.scannedFiles.length} 个` },
    { id: 'unmapped-reasons', ok: coverage.unmappedReasons.length === coverage.unmapped, detail: `UNMAPPED ${coverage.unmapped} 条，原因 ${coverage.unmappedReasons.length} 条` },
    { id: 'classification', ok: badSurface.length === 0 && ownerMissing.length === 0 && effectsMissing.length === 0 && fallbackMissing.length === 0, detail: `每条入口都有 surface/stateOwner/sideEffects/fallback，surface ${surfacesOfEntries}` },
    { id: 'surface-catalog', ok: surfaces.length >= 10, detail: `Surface 目录 ${surfaces.length} 条` },
    { id: 'capability-whitelist', ok: missingCapabilities.length === 0, detail: `UI 能力 ${capabilities.length} 条，样式/组件能力齐全` },
    { id: 'style-schema', ok: Boolean(styleFields.actions.apply) && styleFields.ruleFields.length > 0, detail: `样式命令字段 apply=${styleFields.actions.apply?.length ?? 0}` },
    { id: 'inventory', ok: inventory.problems.length === 0, detail: `web calls=${inventory.web?.calls ?? 0} linked=${inventory.web?.linked ?? 0}` },
    { id: 'determinism', ok: stable && ordered, detail: `两次扫描一致=${stable} 稳定排序=${ordered}` }
  ]

  return {
    coverage: {
      ...coverage,
      builtinDeclaration: 'NoBuiltin',
      scannedFiles: scan.scannedFiles.length,
      skipped: scan.skipped.length,
      surfaces: surfaces.length,
      capabilities: capabilities.length,
      consumerFiles: consumerFiles.length,
      vueConsumers: vueConsumers.length,
      webCalls: inventory.web?.calls ?? 0,
      webLinked: inventory.web?.linked ?? 0,
      webUnlinked: inventory.web?.unlinked ?? 0,
      webPrefixes: inventory.web?.prefixes ?? 0
    },
    sourceHash: sourceHash(root, [...card.anchors, UI_TYPES_FILE, STYLE_ENGINE_FILE, SURFACE_CATALOG_FILE, PROVIDER_RUNTIME_FILE, INVENTORY_FILE]),
    command: `node scripts/rsi/b39-s01-matrix.mjs && node --test scripts/rsi/__tests__/b39-s01-matrix.test.mjs（引用点扫描根 ${UI_SCAN_ROOT}）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 front/src 的 TypeScript/Vue 源码与调用清单；未启动前端构建、未打开浏览器、未启动 Core、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
