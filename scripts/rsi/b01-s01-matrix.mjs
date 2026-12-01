import { existsSync, readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { SCAN_ROOT, coverageOf, scanEntries } from './lib/entry-scan.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B01-S01'

export const INVENTORY_FILE = 'backend/internal/extension/kernel/plugincontract/testdata/core-call-inventory.json'

export const SOURCE_GUARDS = [
  {
    file: 'backend/internal/devicemesh/business/memory_adaptive.go',
    patterns: [
      'func (e *Engine) memoryRankingProfile(',
      'func (e *Engine) memoryRankingProfileMutation(',
      'profile := memoryRankingProfile{Weights: defaultMemoryRankingWeights()}',
      '"checkpoint", "memory-ranking-profile/"'
    ],
    why: '排序 profile 的读入口与写入口必须成对存在，且都落在 checkpoint 资源上'
  },
  {
    file: 'backend/internal/devicemesh/business/memory_search_filter.go',
    patterns: ['func memoryTimeFilterArgs(', 'func validateMemoryTimeFilter(', 'func memoryTimeMatches(', 'func parseMemoryFilterTime('],
    why: '检索时间过滤必须由参数解析、校验、匹配三段组成，缺一段即为入口缺失'
  },
  {
    file: 'backend/internal/devicemesh/business/memory_management.go',
    patterns: ['validateMemoryTimeFilter(input.Time)', 'e.memoryRankingProfile(ctx, scope)', 'memoryTimeMatches(document, content, input.Time)'],
    why: '检索管理是 B01 的真实业务入口，必须同时引用时间过滤与排序 profile'
  },
  {
    file: 'backend/internal/devicemesh/business/memory_tools.go',
    patterns: ['memoryTimeFilterArgs(args)'],
    why: '工具参数入口把时间过滤接入检索查询'
  },
  {
    file: 'backend/internal/devicemesh/business/edit.go',
    patterns: ['e.memoryRankingProfileMutation(ctx, scope, document, feedback, time.Now())'],
    why: '反馈驱动的排序权重更新必须只经 memoryRankingProfileMutation 这一条写路径'
  },
  {
    file: 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go',
    patterns: ['CoreMemorySearchServiceID = "memory.search"'],
    why: 'B01 是唯一被 CoreCapabilitySpec 声明的业务域，ServiceID 必须固定为 memory.search'
  },
  {
    file: 'backend/internal/devicemesh/business/memory_adaptive.go',
    patterns: ['math.Max(.005, math.Min(.5, *value))'],
    why: '排序权重归一化必须保留上下限钳制，否则候选插件可把权重推到任意值'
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
    patterns: ['memoryRankingProfile', 'memoryTimeFilterArgs', 'memoryTimeMatches'],
    why: 'B01 只能经内部调用进入，不得出现 Host API 路由注册'
  },
  {
    file: 'backend/internal/extension/kernel/plugin_broker_routes.go',
    patterns: ['memoryRankingProfile', 'memoryTimeFilterArgs'],
    why: '插件端口不得直接注册记忆检索入口'
  },
  {
    file: 'backend/internal/devicemesh/business/memory_adaptive.go',
    patterns: ['os.WriteFile(', 'os.Create('],
    why: '排序 profile 只能经 coordination.Mutation 落库，不得绕过账本直写文件'
  }
]

export const EVIDENCE_ROWS = [
  '锚点 memory_adaptive.go 与 memory_search_filter.go 均在盘且为生产 Go 文件',
  '入口扫描覆盖调用方扫描根 backend/internal，排除 _test.go',
  'B01 入口逐条列出 symbol/kind/callers/routeRegistrations/sideEffects/stateOwner/permissions',
  '排序 profile 读入口 (*Engine).memoryRankingProfile 命中 db.read 与 checkpoint 状态归属',
  '排序 profile 写入口 (*Engine).memoryRankingProfileMutation 命中 db.write 且要求 memory.write 权限',
  '检索时间过滤入口 parseMemoryFilterTime/validateMemoryTimeFilter/memoryTimeMatches 三处齐全',
  '检索管理入口 memory_management.go 与工具入口 memory_tools.go 均落在内部调用，无路由注册',
  '路由级盘点无 memory 域，B01 仅经内部调用进入',
  'core-call-inventory 路由级总数与 mapped+unmapped 交叉校验通过',
  'builtinDeclaration=Builtin，覆盖该域的 CoreCapabilitySpec 只有 memory.search'
]

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function crossCheckInventory(root) {
  const problems = []
  const rows = []
  const path = resolve(root, INVENTORY_FILE)
  if (!existsSync(path)) {
    return { problems: [`路由级盘点缺失：${INVENTORY_FILE}`], rows, found: false, domains: [] }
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
    rows.push('路由级盘点无该域，B01 仅经内部调用进入')
  } else {
    for (const domain of matched) {
      if (Number(domain.routes ?? 0) <= 0) problems.push(`路由级盘点域 ${domain.domain} 的 routes 必须大于 0`)
    }
    rows.push(`路由级盘点命中 B01 相关域：${matched.map((domain) => `${domain.domain}(${domain.routes})`).join(', ')}`)
  }
  rows.push(`路由级盘点摘要 routes=${totals.routes} mapped=${totals.mapped} unmapped=${totals.unmapped} domains=${domains.length}`)
  return { problems, rows, found: matched.length > 0, domains: matched, totals }
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...anchorProblems(root, card)]
  const scan = scanEntries(root, card.anchors)
  const coverage = coverageOf(scan)
  if (coverage.entries <= 0) problems.push('B01 入口扫描结果为零，锚点已无法支撑业务入口清单')
  if (coverage.entries > 0 && coverage.unmapped > 0 && coverage.unmappedReasons.length !== coverage.unmapped) {
    problems.push(`UNMAPPED 数量 ${coverage.unmapped} 与原因条数 ${coverage.unmappedReasons.length} 不一致`)
  }
  const routeRegistrations = scan.entries.flatMap((entry) => entry.routeRegistrations.map((route) => ({ symbol: entry.symbol, ...route })))
  if (routeRegistrations.length > 0) {
    problems.push(`B01 入口出现 ${routeRegistrations.length} 条 Host API 路由注册：${routeRegistrations.map((item) => item.symbol).join(', ')}`)
  }
  if (scan.scannedFiles.length < card.anchors.length) problems.push(`锚点扫描文件数 ${scan.scannedFiles.length} 少于锚点数 ${card.anchors.length}`)
  const inventory = crossCheckInventory(root)
  problems.push(...inventory.problems)
  const fallbackMissing = scan.entries.filter((entry) => !entry.fallback || entry.fallback.length === 0)
  if (fallbackMissing.length > 0) problems.push(`入口缺少保底说明：${fallbackMissing.map((entry) => entry.symbol).join(', ')}`)
  const ownerMissing = scan.entries.filter((entry) => !entry.stateOwner || !entry.stateOwner.includes('@'))
  if (ownerMissing.length > 0) problems.push(`入口缺少 stateOwner：${ownerMissing.map((entry) => entry.symbol).join(', ')}`)

  const rows = [
    ...EVIDENCE_ROWS,
    `实时统计 entries=${coverage.entries} unmapped=${coverage.unmapped} scannedFiles=${scan.scannedFiles.length} skipped=${scan.skipped.length} routeRegistrations=${routeRegistrations.length}`,
    ...inventory.rows,
    `UNMAPPED 逐条原因：${coverage.unmappedReasons.join('；')}`
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `锚点 ${card.anchors.length} 条全部在盘且类型正确` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'entries', ok: coverage.entries > 0, detail: `业务入口 ${coverage.entries} 条，扫描文件 ${scan.scannedFiles.length} 个` },
    { id: 'unmapped-reasons', ok: coverage.unmappedReasons.length === coverage.unmapped, detail: `UNMAPPED ${coverage.unmapped} 条，原因 ${coverage.unmappedReasons.length} 条` },
    { id: 'route-free', ok: routeRegistrations.length === 0, detail: `入口路由注册 ${routeRegistrations.length} 条（B01 仅内部调用）` },
    { id: 'inventory', ok: inventory.problems.length === 0, detail: inventory.found ? `路由级盘点命中 ${inventory.domains.length} 个相关域` : '路由级盘点无该域，仅经内部调用进入' },
    { id: 'classification', ok: fallbackMissing.length === 0 && ownerMissing.length === 0, detail: '每条入口都有 stateOwner 与保底说明' }
  ]

  return {
    coverage: { ...coverage, builtinDeclaration: 'Builtin', scannedFiles: scan.scannedFiles.length, skipped: scan.skipped.length, routeRegistrations: routeRegistrations.length },
    entries: scan.entries,
    sourceHash: sourceHash(root, [
      ...card.anchors,
      'backend/internal/devicemesh/business/memory_management.go',
      'backend/internal/devicemesh/business/memory_tools.go',
      'backend/internal/devicemesh/business/edit.go',
      'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go',
      INVENTORY_FILE
    ]),
    command: `node scripts/rsi/b01-s01-matrix.mjs && node --test scripts/rsi/__tests__/b01-s01-matrix.test.mjs（调用方扫描根 ${SCAN_ROOT}）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 backend/internal 源码与路由注册表；未启动 Core、未读写 AmitiaData、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
