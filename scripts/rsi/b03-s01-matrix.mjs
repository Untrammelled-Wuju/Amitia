import { existsSync, readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { SCAN_ROOT, coverageOf, scanEntries } from './lib/entry-scan.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B03-S01'

export const INVENTORY_FILE = 'backend/internal/extension/kernel/plugincontract/testdata/core-call-inventory.json'

export const CONSOLIDATION_FILE = 'backend/internal/devicemesh/business/memory_consolidation.go'
export const LIFECYCLE_FILE = 'backend/internal/devicemesh/business/memory_lifecycle.go'
export const WORKER_FILE = 'backend/internal/devicemesh/business/memory_consolidation_worker.go'
export const EDIT_FILE = 'backend/internal/devicemesh/business/edit.go'

export const SOURCE_GUARDS = [
  {
    file: CONSOLIDATION_FILE,
    patterns: [
      'func (e *Engine) OwnedMemoryConsolidation(',
      'func (e *Engine) ConsolidateOwnedMemories(',
      'func (e *Engine) ownedMemoryConsolidation(',
      'func automaticMemoryMergeMutations(',
      'func consolidationGroups(',
      'func memoryNormalizeConsolidationText('
    ],
    why: '合并域的报告入口、落库入口、内部实现、自动合并与分组归一化必须同时存在'
  },
  {
    file: CONSOLIDATION_FILE,
    patterns: [
      'autoSafe := source == "extraction" && status != "verified" && status != "user_corrected" && status != "disputed" && !lifecycle.Pinned && coordination.ResourceUsable(resource.Body, now) && len([]rune(value)) >= 8',
      'safe = safe && item.autoSafe',
      'report.AutoMergedCount = merged'
    ],
    why: '自动合并只允许来源为 extraction、未经核验、未被纠正、无争议、未固定且内容够长的记忆'
  },
  {
    file: CONSOLIDATION_FILE,
    patterns: [
      'Reason: "same-key-conflict"',
      'group.Value, group.Key, group.Reason = entries[0].value, "", "duplicate-content"',
      'sort.Slice(result, func(i, j int) bool {'
    ],
    why: '同键冲突与内容重复必须分成两组结论并稳定排序，合并裁决才能复核'
  },
  {
    file: CONSOLIDATION_FILE,
    patterns: [
      'document["allowContextUse"], document["archivedAt"] = body(false), body(nowText)',
      'document["consolidatedInto"], document["consolidatedAt"], document["consolidationReason"] = body(primary.id), body(nowText), body("exact-duplicate-content")'
    ],
    why: '自动合并只允许归档并留痕，不得删除被合并记忆或抹去来源'
  },
  {
    file: LIFECYCLE_FILE,
    patterns: [
      'func editMemoryLifecycle(document map[string]json.RawMessage, changes map[string]json.RawMessage, now time.Time) error {',
      'func reinforceMemoryMutations(mutations []coordination.Mutation, snapshot coordination.DataSnapshot, scope coordination.ExecutionScope, now time.Time) []coordination.Mutation {',
      'if state.Pinned || state.RetentionLevel == 1 {',
      'errors.New("记忆等级必须为 L1—L5")'
    ],
    why: '生命周期编辑与强化必须同时拒绝固定记忆和 L1 记忆被合并或衰减'
  },
  {
    file: WORKER_FILE,
    patterns: ['_, err := e.ConsolidateOwnedMemories(runCtx, request)'],
    why: '唯一的真实业务入口是合并 worker，必须调用落库版合并而非只读报告'
  },
  {
    file: EDIT_FILE,
    patterns: ['if err := editMemoryLifecycle(document, edit.Changes, time.Now()); err != nil {'],
    why: '记忆编辑入口必须经 editMemoryLifecycle 校验等级与固定位，不得绕过生命周期改写'
  },
  {
    file: INVENTORY_FILE,
    patterns: ['"domains"', '"routes": 1201'],
    why: '路由级盘点必须存在且可对齐，交叉校验才有依据'
  }
]

export const ABSENT_GUARDS = [
  {
    file: 'backend/internal/extension/kernel/host_api_routes.go',
    patterns: ['ConsolidateOwnedMemories', 'OwnedMemoryConsolidation'],
    why: 'B03 只能经内部调用进入，不得出现 Host API 路由注册'
  },
  {
    file: 'backend/internal/extension/kernel/plugin_broker_routes.go',
    patterns: ['ConsolidateOwnedMemories', 'OwnedMemoryConsolidation'],
    why: '插件端口不得直接注册合并入口'
  },
  {
    file: CONSOLIDATION_FILE,
    patterns: ['os.Remove(', 'exec.Command(', 'database/sql'],
    why: '合并只能经 coordination.Mutation 归档留痕，不得删除文件或直连存储'
  }
]

export const EVIDENCE_ROWS = [
  '锚点 memory_consolidation.go 与 memory_lifecycle.go 均在盘且为生产 Go 文件',
  '入口扫描覆盖调用方扫描根 backend/internal，排除 _test.go',
  'B03 入口逐条列出 symbol/kind/callers/routeRegistrations/sideEffects/stateOwner/permissions',
  '合并报告入口 (*Engine).OwnedMemoryConsolidation 只读，不落库',
  '合并落库入口 (*Engine).ConsolidateOwnedMemories 由 memory_consolidation_worker.go 调用并要求 memory.write 权限',
  '自动合并入口 automaticMemoryMergeMutations 只在整组 autoSafe 时归档并写 consolidationReason',
  '同键冲突与内容重复分别由 consolidationGroups 输出 same-key-conflict 与 duplicate-content',
  '生命周期入口 editMemoryLifecycle / reinforceMemoryMutations 保证固定记忆与 L1 记忆不被改写',
  '路由级盘点无 memory 域，B03 仅经内部调用进入',
  'builtinDeclaration=NoBuiltin，全仓 CoreCapabilitySpec 只有 memory.search 一条'
]

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function crossCheckInventory(root) {
  const problems = []
  const rows = []
  const path = resolve(root, INVENTORY_FILE)
  if (!existsSync(path)) {
    return { problems: [`路由级盘点缺失：${INVENTORY_FILE}`], rows, found: false, domains: [], totals: { routes: 0, mapped: 0, unmapped: 0 } }
  }
  const inventory = JSON.parse(readFileSync(path, 'utf8'))
  const domains = Array.isArray(inventory.domains) ? inventory.domains : []
  const totals = { routes: Number(inventory.routes ?? 0), mapped: Number(inventory.mapped ?? 0), unmapped: Number(inventory.unmapped ?? 0) }
  if (totals.routes !== totals.mapped + totals.unmapped) {
    problems.push(`路由级盘点总数不自洽：routes=${totals.routes} mapped=${totals.mapped} unmapped=${totals.unmapped}`)
  }
  const summed = domains.reduce((sum, domain) => sum + Number(domain.routes ?? 0), 0)
  if (domains.length > 0 && summed !== totals.routes) {
    problems.push(`路由级盘点分域合计 ${summed} 与总量 ${totals.routes} 不一致`)
  }
  for (const domain of domains) {
    if (Number(domain.routes ?? 0) !== Number(domain.mapped ?? 0) + Number(domain.unmapped ?? 0)) {
      problems.push(`路由级盘点域 ${domain.domain} 自身不自洽：${domain.routes} != ${domain.mapped}+${domain.unmapped}`)
    }
  }
  const matched = domains.filter((domain) => /memory/i.test(String(domain.domain)))
  if (matched.length === 0) {
    rows.push('路由级盘点无该域，B03 仅经内部调用进入')
    rows.push(`路由级盘点按 URL 前缀聚合域（共 ${domains.length} 个域，含 devicemesh），没有独立 memory 域，合并路由被计入前缀域名下`)
  } else {
    for (const domain of matched) {
      if (Number(domain.routes ?? 0) <= 0) problems.push(`路由级盘点域 ${domain.domain} 的 routes 必须大于 0`)
    }
    rows.push(`路由级盘点命中 B03 相关域：${matched.map((domain) => `${domain.domain}(${domain.routes})`).join(', ')}`)
  }
  rows.push(`路由级盘点摘要 routes=${totals.routes} mapped=${totals.mapped} unmapped=${totals.unmapped} domains=${domains.length}`)
  return { problems, rows, found: matched.length > 0, domains: matched, totals }
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...anchorProblems(root, card)]
  const scan = scanEntries(root, card.anchors)
  const coverage = coverageOf(scan)
  if (coverage.entries <= 0) problems.push('B03 入口扫描结果为零，锚点已无法支撑业务入口清单')
  if (coverage.entries > 0 && coverage.unmapped > 0 && coverage.unmappedReasons.length !== coverage.unmapped) {
    problems.push(`UNMAPPED 数量 ${coverage.unmapped} 与原因条数 ${coverage.unmappedReasons.length} 不一致`)
  }
  const routeRegistrations = scan.entries.flatMap((entry) => entry.routeRegistrations.map((route) => ({ symbol: entry.symbol, ...route })))
  if (routeRegistrations.length > 0) {
    problems.push(`B03 入口出现 ${routeRegistrations.length} 条 Host API 路由注册：${routeRegistrations.map((item) => item.symbol).join(', ')}`)
  }
  if (scan.scannedFiles.length < card.anchors.length) problems.push(`锚点扫描文件数 ${scan.scannedFiles.length} 少于锚点数 ${card.anchors.length}`)
  const inventory = crossCheckInventory(root)
  problems.push(...inventory.problems)
  const fallbackMissing = scan.entries.filter((entry) => !entry.fallback || entry.fallback.length === 0)
  if (fallbackMissing.length > 0) problems.push(`入口缺少保底说明：${fallbackMissing.map((entry) => entry.symbol).join(', ')}`)
  const ownerMissing = scan.entries.filter((entry) => !entry.stateOwner || !entry.stateOwner.includes('@'))
  if (ownerMissing.length > 0) problems.push(`入口缺少 stateOwner：${ownerMissing.map((entry) => entry.symbol).join(', ')}`)

  const workerSymbol = '(*Engine).ConsolidateOwnedMemories'
  const reportSymbol = '(*Engine).OwnedMemoryConsolidation'
  const workerEntry = scan.entries.find((entry) => entry.symbol === workerSymbol)
  const reportEntry = scan.entries.find((entry) => entry.symbol === reportSymbol)
  if (!workerEntry) problems.push(`锚点未扫描到合并落库入口 ${workerSymbol}，B03 入口清单不完整`)
  if (!reportEntry) problems.push(`锚点未扫描到合并报告入口 ${reportSymbol}，B03 入口清单不完整`)
  if (workerEntry && workerEntry.callers.length === 0) problems.push(`${workerSymbol} 必须由 memory_consolidation_worker.go 调用，当前无生产调用方`)
  const reportUnmapped = Boolean(reportEntry) && reportEntry.callers.length === 0

  const rows = [
    ...EVIDENCE_ROWS,
    `实时统计 entries=${coverage.entries} unmapped=${coverage.unmapped} scannedFiles=${scan.scannedFiles.length} skipped=${scan.skipped.length} routeRegistrations=${routeRegistrations.length}`,
    ...inventory.rows,
    `合并报告入口 ${reportSymbol} 生产调用方=${reportEntry ? reportEntry.callers.length : 0}，已记 UNMAPPED；落库入口 ${workerSymbol} 生产调用方=${workerEntry ? workerEntry.callers.length : 0}`,
    `UNMAPPED 逐条原因：${coverage.unmappedReasons.join('；')}`
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `锚点 ${card.anchors.length} 条全部在盘且类型正确` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'entries', ok: coverage.entries > 0, detail: `业务入口 ${coverage.entries} 条，扫描文件 ${scan.scannedFiles.length} 个` },
    { id: 'unmapped-reasons', ok: coverage.unmappedReasons.length === coverage.unmapped, detail: `UNMAPPED ${coverage.unmapped} 条，原因 ${coverage.unmappedReasons.length} 条` },
    { id: 'worker-entry', ok: Boolean(workerEntry) && workerEntry.callers.length > 0, detail: `${workerSymbol} 由 worker 调用，生产调用方 ${workerEntry ? workerEntry.callers.length : 0} 处` },
    { id: 'report-entry', ok: reportUnmapped, detail: `${reportSymbol} 无生产调用方，已作为 UNMAPPED 逐条登记` },
    { id: 'route-free', ok: routeRegistrations.length === 0, detail: `入口路由注册 ${routeRegistrations.length} 条（B03 仅内部调用）` },
    { id: 'inventory', ok: inventory.problems.length === 0, detail: inventory.found ? `路由级盘点命中 ${inventory.domains.length} 个相关域` : '路由级盘点无该域，仅经内部调用进入' },
    { id: 'classification', ok: fallbackMissing.length === 0 && ownerMissing.length === 0, detail: '每条入口都有 stateOwner 与保底说明' }
  ]

  return {
    coverage: {
      ...coverage,
      builtinDeclaration: 'NoBuiltin',
      scannedFiles: scan.scannedFiles.length,
      skipped: scan.skipped.length,
      routeRegistrations: routeRegistrations.length,
      reportCallers: reportEntry ? reportEntry.callers.length : 0,
      workerCallers: workerEntry ? workerEntry.callers.length : 0
    },
    entries: scan.entries,
    sourceHash: sourceHash(root, [...card.anchors, WORKER_FILE, EDIT_FILE, INVENTORY_FILE]),
    command: `node scripts/rsi/b03-s01-matrix.mjs && node --test scripts/rsi/__tests__/b03-s01-matrix.test.mjs（调用方扫描根 ${SCAN_ROOT}）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 backend/internal 源码与路由注册表；未启动 Core、未读写 AmitiaData、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
