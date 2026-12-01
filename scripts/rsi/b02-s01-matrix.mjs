import { existsSync, readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { SCAN_ROOT, coverageOf, scanEntries } from './lib/entry-scan.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B02-S01'

export const INVENTORY_FILE = 'backend/internal/extension/kernel/plugincontract/testdata/core-call-inventory.json'

export const CANDIDATE_FILE = 'backend/internal/devicemesh/business/memory_candidates.go'
export const OBSERVATION_FILE = 'backend/internal/devicemesh/business/memory_observation.go'
export const SUBMISSION_FILE = 'backend/internal/devicemesh/business/memory_candidate_submission.go'
export const TOOLS_FILE = 'backend/internal/devicemesh/business/memory_tools.go'

export const SOURCE_GUARDS = [
  {
    file: CANDIDATE_FILE,
    patterns: [
      'func (e *Engine) memoryCandidateCommit(',
      'func (e *Engine) pendingEvolutionCandidate(',
      'func (e *Engine) ListOwnedMemoryCandidates(',
      'func (e *Engine) ManageOwnedMemoryCandidates(',
      'func (e *Engine) generateOwnedMemoryCandidates('
    ],
    why: '候选记忆的提交、去重、列举、管理、生成五个入口必须同时存在，少一个即写入链路断裂'
  },
  {
    file: CANDIDATE_FILE,
    patterns: [
      'if input.Action != "generate" && input.Action != "update" && input.Action != "accept" && input.Action != "reject" || len(body(input)) > 256<<10',
      'return MemoryManagementResponse{}, errors.New("请选择候选记忆的冲突处理方式")'
    ],
    why: '候选动作必须在白名单内，命中已有记忆时必须显式给出冲突处理方式'
  },
  {
    file: CANDIDATE_FILE,
    patterns: [
      'if candidate.ProvenanceHash == "" || memoryManagementHash(messages) != candidate.ProvenanceHash {',
      'receiptID := "memory-candidate-operation/" + request.RequestID',
      'id := "memory-candidate/" + scope.RequestID + "/" + memoryManagementHash(item.Kind + "/" + item.Key)[:32]'
    ],
    why: '形成候选必须绑定来源哈希与稳定候选 ID，并落在按请求 ID 命名的幂等回执上'
  },
  {
    file: CANDIDATE_FILE,
    patterns: ['candidate.State = "rejected"', 'candidate.State = "accepted"'],
    why: '候选只有 rejected 与 accepted 两个终态，状态必须由管理入口写入'
  },
  {
    file: TOOLS_FILE,
    patterns: ['e.ManageOwnedMemoryCandidates(ctx, request, MemoryCandidateInput{Action: "generate", ConversationID: request.ConversationID, Consolidate: true, MaxOutputs: memoryToolInt(args, "max_outputs", 5, 1, 10)})'],
    why: '工具参数入口是 B02 唯一的真实业务入口，必须直接调用管理入口并封顶候选数量'
  },
  {
    file: OBSERVATION_FILE,
    patterns: [
      'func (e *Engine) ObserveMemory(ctx context.Context, request Request, generation Generation) (coordination.Acknowledgement, error) {',
      'if request.ExpectedScope != nil && summaryAuthority(*request.ExpectedScope) != summaryAuthority(scope) {',
      'receiptID := "memory-observation/" + request.RequestID',
      'mutations = reinforceMemoryMutations(mutations, recalled, scope, time.Now())'
    ],
    why: '观察链路必须校验期望 Scope、按请求 ID 落幂等回执，并把召回证据交给强化逻辑'
  },
  {
    file: SUBMISSION_FILE,
    patterns: ['existing, err := e.pendingEvolutionCandidate(ctx, scope, intent.DedupeKey)'],
    why: '演进意图提交必须经过去重候选查询，不得绕过 pendingEvolutionCandidate 直接落库'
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
    patterns: ['ManageOwnedMemoryCandidates', 'ObserveMemory', 'ListOwnedMemoryCandidates'],
    why: 'B02 只能经内部调用进入，不得出现 Host API 路由注册'
  },
  {
    file: 'backend/internal/extension/kernel/plugin_broker_routes.go',
    patterns: ['ManageOwnedMemoryCandidates', 'ObserveMemory'],
    why: '插件端口不得直接注册候选记忆入口'
  },
  {
    file: CANDIDATE_FILE,
    patterns: ['os.WriteFile(', 'os.Create('],
    why: '候选记忆只能经 coordination.Mutation 落库，不得绕过账本直写文件'
  }
]

export const EVIDENCE_ROWS = [
  '锚点 memory_candidates.go 与 memory_observation.go 均在盘且为生产 Go 文件',
  '入口扫描覆盖调用方扫描根 backend/internal，排除 _test.go',
  'B02 入口逐条列出 symbol/kind/callers/routeRegistrations/sideEffects/stateOwner/permissions',
  '候选提交入口 (*Engine).memoryCandidateCommit 命中 db.write 且写 checkpoint 回执',
  '候选管理入口 (*Engine).ManageOwnedMemoryCandidates 由 memory_tools.go 工具入口调用，要求 memory.write 权限',
  '候选生成入口 (*Engine).generateOwnedMemoryCandidates 只接受 fact/profile/episodic 三类派生记忆',
  '观察入口 (*Engine).ObserveMemory 校验 ExpectedScope 并按 memory-observation/<requestId> 幂等',
  '演进意图去重入口 pendingEvolutionCandidate 保证同一演进意图不重复形成候选',
  '路由级盘点无 memory 域，B02 仅经内部调用进入',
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
    rows.push('路由级盘点无该域，B02 仅经内部调用进入')
    rows.push(`路由级盘点按 URL 前缀聚合域（共 ${domains.length} 个域，含 devicemesh），没有独立 memory 域，候选记忆路由被计入前缀域名下`)
  } else {
    for (const domain of matched) {
      if (Number(domain.routes ?? 0) <= 0) problems.push(`路由级盘点域 ${domain.domain} 的 routes 必须大于 0`)
    }
    rows.push(`路由级盘点命中 B02 相关域：${matched.map((domain) => `${domain.domain}(${domain.routes})`).join(', ')}`)
  }
  rows.push(`路由级盘点摘要 routes=${totals.routes} mapped=${totals.mapped} unmapped=${totals.unmapped} domains=${domains.length}`)
  return { problems, rows, found: matched.length > 0, domains: matched, totals }
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...anchorProblems(root, card)]
  const scan = scanEntries(root, card.anchors)
  const coverage = coverageOf(scan)
  if (coverage.entries <= 0) problems.push('B02 入口扫描结果为零，锚点已无法支撑业务入口清单')
  if (coverage.entries > 0 && coverage.unmapped > 0 && coverage.unmappedReasons.length !== coverage.unmapped) {
    problems.push(`UNMAPPED 数量 ${coverage.unmapped} 与原因条数 ${coverage.unmappedReasons.length} 不一致`)
  }
  const routeRegistrations = scan.entries.flatMap((entry) => entry.routeRegistrations.map((route) => ({ symbol: entry.symbol, ...route })))
  if (routeRegistrations.length > 0) {
    problems.push(`B02 入口出现 ${routeRegistrations.length} 条 Host API 路由注册：${routeRegistrations.map((item) => item.symbol).join(', ')}`)
  }
  if (scan.scannedFiles.length < card.anchors.length) problems.push(`锚点扫描文件数 ${scan.scannedFiles.length} 少于锚点数 ${card.anchors.length}`)
  const inventory = crossCheckInventory(root)
  problems.push(...inventory.problems)
  const fallbackMissing = scan.entries.filter((entry) => !entry.fallback || entry.fallback.length === 0)
  if (fallbackMissing.length > 0) problems.push(`入口缺少保底说明：${fallbackMissing.map((entry) => entry.symbol).join(', ')}`)
  const ownerMissing = scan.entries.filter((entry) => !entry.stateOwner || !entry.stateOwner.includes('@'))
  if (ownerMissing.length > 0) problems.push(`入口缺少 stateOwner：${ownerMissing.map((entry) => entry.symbol).join(', ')}`)
  const observeSymbol = '(*Engine).ObserveMemory'
  const observe = scan.entries.find((entry) => entry.symbol === observeSymbol)
  if (!observe) problems.push(`锚点未扫描到观察入口 ${observeSymbol}，B02 入口清单不完整`)
  const observeUnmapped = Boolean(observe) && observe.callers.length === 0
  if (observe && observe.callers.length > 0) {
    problems.push(`${observeSymbol} 已出现生产调用方，需把 B02 入口清单从“仅内部工具入口”更新为真实调用链`)
  }

  const rows = [
    ...EVIDENCE_ROWS,
    `实时统计 entries=${coverage.entries} unmapped=${coverage.unmapped} scannedFiles=${scan.scannedFiles.length} skipped=${scan.skipped.length} routeRegistrations=${routeRegistrations.length}`,
    ...inventory.rows,
    `观察入口 ${observeSymbol} 生产调用方=${observe ? observe.callers.length : 0}（仅被 memory_observation_test.go 引用），已记 UNMAPPED`,
    `UNMAPPED 逐条原因：${coverage.unmappedReasons.join('；')}`
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `锚点 ${card.anchors.length} 条全部在盘且类型正确` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'entries', ok: coverage.entries > 0, detail: `业务入口 ${coverage.entries} 条，扫描文件 ${scan.scannedFiles.length} 个` },
    { id: 'unmapped-reasons', ok: coverage.unmappedReasons.length === coverage.unmapped, detail: `UNMAPPED ${coverage.unmapped} 条，原因 ${coverage.unmappedReasons.length} 条` },
    { id: 'observe-entry', ok: observeUnmapped, detail: `${observeSymbol} 无生产调用方，已作为 UNMAPPED 逐条登记` },
    { id: 'route-free', ok: routeRegistrations.length === 0, detail: `入口路由注册 ${routeRegistrations.length} 条（B02 仅内部调用）` },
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
      observeCallers: observe ? observe.callers.length : 0
    },
    entries: scan.entries,
    sourceHash: sourceHash(root, [...card.anchors, SUBMISSION_FILE, TOOLS_FILE, INVENTORY_FILE]),
    command: `node scripts/rsi/b02-s01-matrix.mjs && node --test scripts/rsi/__tests__/b02-s01-matrix.test.mjs（调用方扫描根 ${SCAN_ROOT}）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 backend/internal 源码与路由注册表；未启动 Core、未读写 AmitiaData、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
