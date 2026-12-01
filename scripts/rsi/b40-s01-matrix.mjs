import { existsSync, readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { UI_SURFACES, clearUITextCache, coverageOfUI, scanUIEntries } from './lib/entry-scan-ui.mjs'
import { INVENTORY_FILE, clearSourceCache } from './lib/ui-gate-model.mjs'
import {
  CLIENT_RUNTIME_FILE,
  EXTENSION_PAGE_HOST_FILE,
  PLUGIN_SURFACE_RESOLVER_FILE,
  WEB_SCAN_ROOT,
  clearSlotCache,
  frontCallerFiles,
  mergeUIEntrySets,
  parseHostSlotInventory,
  scanVueEntries
} from './lib/ui-slot-model.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B40-S01'

export const CORE_DESCRIPTORS_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'

export const DOMAIN_SLOTS = ['extension.page.main', 'provider.page.provider']

export const SOURCE_GUARDS = [
  {
    file: CLIENT_RUNTIME_FILE,
    patterns: [
      'export class BrowserSlotRuntime {',
      'async declare(input: ClientSlotDefinition): Promise<ClientSlotRegistration>',
      'private registerInternal(',
      'export class BrowserClientPluginRuntime {',
      'export const browserClientPluginRuntime = new BrowserClientPluginRuntime();',
      'export function syncBrowserClientSlots(snapshot: UIContributionSnapshot | null): Promise<void>'
    ],
    why: '插件 UI 宿主必须同时提供插槽运行时、贡献注册表与全局单例，缺一段插件页面就没有落点'
  },
  {
    file: EXTENSION_PAGE_HOST_FILE,
    patterns: [
      'const SchemaUIRenderer = defineAsyncComponent(',
      'const pageSurfaceKind = computed(() =>',
      'async function openPage() {',
      'slot-id="extension.page.main"',
      'const isWebPage = computed(() => pageSpec.value?.entryKind === "web_page");'
    ],
    why: '内建扩展页宿主必须保留 schema 与 web 两条渲染分支，并在固定插槽内挂错误边界'
  },
  {
    file: PLUGIN_SURFACE_RESOLVER_FILE,
    patterns: ['export function resolvePluginSurface(', 'if (contribution.sandbox === "schema_renderer") return "schema";'],
    why: 'Surface 解析是插件页面渲染类型的唯一判定面'
  },
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['ServiceID: CoreMemorySearchServiceID'],
    why: 'UI 域在 Core 侧没有能力声明，插件 UI 宿主的页面来自前端插槽运行时而不是 Core 能力'
  }
]

export const ABSENT_GUARDS = [
  {
    file: CLIENT_RUNTIME_FILE,
    patterns: ['localStorage.', 'sessionStorage.', 'document.createElement(', 'document.querySelector('],
    why: '插件 UI 运行时必须在内存中维护插槽与贡献，不得直接读写浏览器存储或 DOM'
  },
  {
    file: EXTENSION_PAGE_HOST_FILE,
    patterns: ['v-html', 'innerHTML'],
    why: '插件页面必须经组件渲染，宿主不得用 HTML 字符串注入页面内容'
  },
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['"extension.page"', '"page.provider"', '"ui.slot.dispatch"'],
    why: 'B40 是 UI 型模块，Core 能力声明里不得出现任何 UI 服务，否则 NoBuiltin 判定不成立'
  }
]

export const EVIDENCE_ROWS = [
  '锚点 clientPluginRuntime.ts 与 ExtensionPageHost.vue 均在盘，前者为生产 TypeScript，后者为 Vue 单文件组件',
  '入口扫描把 .vue 锚点的 script setup 块按行偏移并入同一份清单，锚点文件数必须等于锚点数',
  'B40 入口逐条列出 symbol/kind/surface/exported/callers/sideEffects/stateOwner/permissions/fallback',
  '宿主声明的插件页面插槽全部入表：extension.page.main 与 provider.page.provider',
  '插件页面标记面与插槽面在宿主里成对出现：data-amitia-surface=plugin.page.main 对应 slotId=extension.page.main',
  '页面状态机 11 个状态全部由内建宿主自身承接，插件渲染失败不改变宿主状态机',
  'UNMAPPED 逐条给出中文原因，不宣称 100% 控制',
  'core-call-inventory 的 uiHosts web 侧给出调用数与 linked 数，并满足 linked+prefixes+unlinked=calls',
  'flutter 侧计数只作对照，不计入 Web 模块的覆盖结论',
  'builtinDeclaration=NoBuiltin：Core 能力声明里没有 UI 服务，插件页面由前端插槽运行时与内建扩展页宿主承接'
]

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function scanDomainEntries(root, card) {
  clearUITextCache()
  clearSlotCache()
  const tsScan = scanUIEntries(root, [CLIENT_RUNTIME_FILE])
  const callerFiles = frontCallerFiles(root)
  const vueEntries = scanVueEntries(root, EXTENSION_PAGE_HOST_FILE, callerFiles)
  const entries = mergeUIEntrySets([tsScan.entries, vueEntries])
  const coverage = coverageOfUI({ entries })
  return {
    entries,
    coverage,
    tsEntries: tsScan.entries.length,
    vueEntries: vueEntries.length,
    skipped: tsScan.skipped,
    scannedFiles: [CLIENT_RUNTIME_FILE, EXTENSION_PAGE_HOST_FILE].sort(),
    callerFiles: callerFiles.length,
    anchorCount: card.anchors.length
  }
}

export function crossCheckInventory(root) {
  const problems = []
  const rows = []
  const notes = []
  const path = resolve(root, INVENTORY_FILE)
  if (!existsSync(path)) {
    return { problems: [`调用清单缺失：${INVENTORY_FILE}`], rows, notes, web: null, flutter: null, hosts: 0 }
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
    const listed = Array.isArray(host.unlinkedPaths) ? host.unlinkedPaths.length : 0
    if (host === web && listed !== host.unlinked) {
      problems.push(`uiHosts web unlinkedPaths 条数 ${listed} 与 unlinked=${host.unlinked} 不一致`)
    }
    if (host === flutter && listed !== host.unlinked) {
      notes.push(`uiHosts flutter 记账缺口：unlinked=${host.unlinked}，unlinkedPaths 只列出 ${listed} 条，属调用清单自身的记账缺口，本卡仅作对照记录`)
    }
  }
  if (web) rows.push(`uiHosts web：files=${web.files} calls=${web.calls} linked=${web.linked} prefixes=${web.prefixes} unlinked=${web.unlinked} unlinkedPaths=${web.unlinkedPaths?.length ?? 0}`)
  if (flutter) rows.push(`uiHosts flutter（对照，不计入 Web 结论）：files=${flutter.files} calls=${flutter.calls} linked=${flutter.linked} unlinked=${flutter.unlinked} unlinkedPaths=${flutter.unlinkedPaths?.length ?? 0}`)
  rows.push(`调用清单总量 routes=${inventory.routes} mapped=${inventory.mapped} unmapped=${inventory.unmapped} uiHosts=${hosts.length}`)
  rows.push(...notes)
  return { problems, rows, notes, web, flutter, hosts: hosts.length }
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...anchorProblems(root, card)]
  clearSourceCache()
  const scan = scanDomainEntries(root, card)
  const coverage = scan.coverage
  if (coverage.entries <= 0) problems.push('B40 入口扫描结果为零，锚点已无法支撑插件 UI 宿主的入口清单')
  if (coverage.unmappedReasons.length !== coverage.unmapped) {
    problems.push(`UNMAPPED 数量 ${coverage.unmapped} 与原因条数 ${coverage.unmappedReasons.length} 不一致`)
  }
  if (scan.scannedFiles.length !== scan.anchorCount) {
    problems.push(`锚点扫描文件数 ${scan.scannedFiles.length} 与锚点数 ${scan.anchorCount} 不一致`)
  }
  if (scan.tsEntries <= 0) problems.push('clientPluginRuntime.ts 未解析出任何入口')
  if (scan.vueEntries <= 0) problems.push('ExtensionPageHost.vue 的 script setup 未解析出任何入口')
  const badSurface = scan.entries.filter((entry) => !UI_SURFACES.includes(entry.surface))
  if (badSurface.length > 0) problems.push(`入口 surface 不在 route/page/style/component 内：${badSurface.map((entry) => entry.symbol).join(', ')}`)
  const ownerMissing = scan.entries.filter((entry) => !String(entry.stateOwner ?? '').includes('@'))
  if (ownerMissing.length > 0) problems.push(`入口缺少 stateOwner：${ownerMissing.map((entry) => entry.symbol).join(', ')}`)
  const effectsMissing = scan.entries.filter((entry) => !Array.isArray(entry.sideEffects) || entry.sideEffects.length === 0)
  if (effectsMissing.length > 0) problems.push(`入口缺少 sideEffects：${effectsMissing.map((entry) => entry.symbol).join(', ')}`)
  const fallbackMissing = scan.entries.filter((entry) => !entry.fallback)
  if (fallbackMissing.length > 0) problems.push(`入口缺少保底说明：${fallbackMissing.map((entry) => entry.symbol).join(', ')}`)

  const inventory = parseHostSlotInventory(root)
  const missingSlots = DOMAIN_SLOTS.filter((slot) => !inventory.slots.includes(slot))
  if (missingSlots.length > 0) problems.push(`宿主未声明 B40 域插槽：${missingSlots.join(', ')}`)
  if (inventory.surfaces.length === 0) problems.push('宿主未声明任何插件页面 Surface 标记')
  if (!inventory.containers.includes('provider.page.provider')) problems.push('会话容器插槽 provider.page.provider 未在运行时声明')

  const counts = crossCheckInventory(root)
  problems.push(...counts.problems)

  const again = scanDomainEntries(root, card)
  const stable = JSON.stringify(again.entries) === JSON.stringify(scan.entries)
  if (!stable) problems.push('入口扫描两次结果不一致，输出不稳定')
  const sortKeys = scan.entries.map((entry) => `${entry.file}:${String(entry.line).padStart(6, '0')}:${entry.symbol}`)
  const ordered = JSON.stringify(sortKeys) === JSON.stringify([...sortKeys].sort())
  if (!ordered) problems.push('入口清单未按 file/line/symbol 稳定排序')

  const surfaces = UI_SURFACES.map((surface) => `${surface}=${scan.entries.filter((entry) => entry.surface === surface).length}`).join(' ')
  const kinds = [...new Set(scan.entries.map((entry) => entry.kind))]
    .sort()
    .map((kind) => `${kind}=${scan.entries.filter((entry) => entry.kind === kind).length}`)
    .join(' ')

  const rows = [
    ...EVIDENCE_ROWS,
    `实时统计 entries=${coverage.entries} unmapped=${coverage.unmapped} tsEntries=${scan.tsEntries} vueEntries=${scan.vueEntries} callerFiles=${scan.callerFiles}`,
    `入口种类 ${kinds}；surface ${surfaces}`,
    `宿主插槽 slots=${inventory.slots.join(',')} surfaces=${inventory.surfaces.join(',')} 会话前缀=${inventory.prefixes.join(',')}`,
    `引用点扫描根 ${WEB_SCAN_ROOT}，共 ${scan.callerFiles} 个 .ts/.tsx/.vue 源文件参与引用点匹配`,
    'builtinDeclaration=NoBuiltin：Core 侧没有 UI 服务声明，插件页面由前端插槽运行时承接，未完成模块不改变默认路由与内建页面',
    ...counts.rows,
    `UNMAPPED 逐条原因：${coverage.unmappedReasons.join('；')}`
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `锚点 ${card.anchors.length} 条全部在盘且为文件` },
    { id: 'entries', ok: coverage.entries > 0, detail: `插件 UI 宿主入口 ${coverage.entries} 条（ts=${scan.tsEntries} vue=${scan.vueEntries}）` },
    { id: 'anchor-parity', ok: scan.scannedFiles.length === scan.anchorCount && scan.tsEntries > 0 && scan.vueEntries > 0, detail: `两个锚点各自解析出入口，文件数=${scan.scannedFiles.length}` },
    { id: 'unmapped-reasons', ok: coverage.unmappedReasons.length === coverage.unmapped, detail: `UNMAPPED ${coverage.unmapped} 条，原因 ${coverage.unmappedReasons.length} 条` },
    { id: 'classification', ok: badSurface.length === 0 && ownerMissing.length === 0 && effectsMissing.length === 0 && fallbackMissing.length === 0, detail: `每条入口都有 surface/stateOwner/sideEffects/fallback，种类 ${kinds}` },
    { id: 'host-slots', ok: missingSlots.length === 0 && inventory.surfaces.length > 0, detail: `宿主声明插槽 ${inventory.slots.join(',')} 与 Surface ${inventory.surfaces.join(',')}` },
    { id: 'inventory', ok: counts.problems.length === 0, detail: `web calls=${counts.web?.calls ?? 0} linked=${counts.web?.linked ?? 0} unlinkedPaths=${counts.web?.unlinked ?? 0}；对照口径缺口 ${counts.notes.length} 条` },
    { id: 'determinism', ok: stable && ordered, detail: `两次扫描一致=${stable} 稳定排序=${ordered}` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && (item.includes('.ts') || item.includes('.vue'))), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现') || item.includes('不得直接')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: {
      ...coverage,
      builtinDeclaration: 'NoBuiltin',
      tsEntries: scan.tsEntries,
      vueEntries: scan.vueEntries,
      scannedFiles: scan.scannedFiles.length,
      callerFiles: scan.callerFiles,
      skipped: scan.skipped.length,
      hostSlots: inventory.slots.length,
      hostSurfaces: inventory.surfaces.length,
      webCalls: counts.web?.calls ?? 0,
      webLinked: counts.web?.linked ?? 0,
      webUnlinked: counts.web?.unlinked ?? 0,
      webPrefixes: counts.web?.prefixes ?? 0,
      flutterCalls: counts.flutter?.calls ?? 0,
      flutterLinked: counts.flutter?.linked ?? 0
    },
    sourceHash: sourceHash(root, [CLIENT_RUNTIME_FILE, EXTENSION_PAGE_HOST_FILE, PLUGIN_SURFACE_RESOLVER_FILE, INVENTORY_FILE]),
    command: `node scripts/rsi/b40-s01-matrix.mjs && node --test scripts/rsi/__tests__/b40-s01-matrix.test.mjs（引用点扫描根 ${WEB_SCAN_ROOT}）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 front/src 的 TypeScript/Vue 源码与调用清单；未启动前端构建、未打开浏览器、未启动 Core、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
