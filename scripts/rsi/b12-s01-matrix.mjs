import { existsSync, readFileSync, readdirSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { SCAN_ROOT, coverageOf, scanEntries } from './lib/entry-scan.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B12-S01'

export const INVENTORY_FILE = 'backend/internal/extension/kernel/plugincontract/testdata/core-call-inventory.json'

export const REPLAN_FILE = 'backend/internal/interaction/runtime_replan.go'
export const GOAL_FILE = 'backend/internal/interaction/runtime_goal.go'
export const DECISION_FILE = 'backend/internal/interaction/runtime_decision.go'
export const CONTINUATION_FILE = 'backend/internal/decision/continuation.go'
export const REGISTRY_FILE = 'backend/internal/decision/goal_registry.go'

export const INTERACTION_DIR = 'backend/internal/interaction'

export const DOMAIN_PATTERN = /replan|^planning$|planning/i

export const SOURCE_GUARDS = [
  {
    file: REPLAN_FILE,
    patterns: [
      'type RuntimeReplanResult struct',
      'type Replanner interface {',
      'func (p *RuntimePipeline) Replan(',
      'func (p *RuntimePipeline) hasAchievedGoalsOnly(ctx RuntimeGoalContext) bool'
    ],
    why: '重规划的唯一真实入口是 RuntimePipeline.Replan，接口与结果结构体必须同时存在'
  },
  {
    file: REPLAN_FILE,
    patterns: [
      'goalContext := p.buildGoalContext(scope, req, previous.Appraisal, now)',
      'if p.hasAchievedGoalsOnly(goalContext) && continuation.ReplanCount >= continuation.Iteration {',
      'return RuntimeReplanResult{Goals: goalContext}, fmt.Errorf("replan decision failed: %w", err)',
      'if newBehaviorPlan == nil {'
    ],
    why: '重规划必须先取目标上下文、以已完成判定做提前返回，且每条返回路径都带 Goals 并原样透传错误'
  },
  {
    file: REPLAN_FILE,
    patterns: [
      'if goal.Status != decision.GoalStatusAchieved && goal.Status != decision.GoalStatusAbandoned {',
      'if p.candidateRegistry != nil {',
      'bp, ep, err := p.runDecision(ctx, scope, previous.Context, previous.Appraisal, previous.Personality, goalContext, now, safetyDecision, previous.SafetyPolicy)'
    ],
    why: '已完成/已放弃目标之外才算仍有活跃目标；只有存在候选注册表时才真正重跑决策'
  },
  {
    file: GOAL_FILE,
    patterns: [
      'type RuntimeGoalContext struct',
      'func (p *RuntimePipeline) buildGoalContext(scope InteractionScope, req *ProcessRequest, appraisal *AppraisalResult, now time.Time) RuntimeGoalContext',
      'activeGoals = registry.ActiveForScope(scope.SpaceID, scope.CharacterID, scope.ConversationID)',
      'func buildCurrentInteractionGoal(scope InteractionScope, req *ProcessRequest, appraisal *AppraisalResult, now time.Time) *decision.Goal'
    ],
    why: '目标上下文由注册表活跃目标与当前交互目标合成，两处都必须存在'
  },
  {
    file: GOAL_FILE,
    patterns: [
      'goalID := "goal:interaction:" + req.InteractionID',
      'Status:         decision.GoalStatusActive,',
      'Revision:       1,',
      'func goalsForDecision(goalCtx RuntimeGoalContext) []decision.Goal'
    ],
    why: '当前交互目标是稳定 ID 的 active 目标，决策层取目标必须经 goalsForDecision 统一出口'
  },
  {
    file: DECISION_FILE,
    patterns: ['Goals:              goalsForDecision(goalContext),', 'Goals:      goalsForDecision(goalContext),'],
    why: '决策请求必须携带同一份目标上下文，重规划与首次规划不得取不同目标集'
  },
  {
    file: CONTINUATION_FILE,
    patterns: [
      'type ContinuationDecision struct {',
      'Iteration     int                     `json:"iteration"`',
      'ReplanCount   int                     `json:"replanCount"`',
      'MaxReplans            int'
    ],
    why: '重规划次数与迭代次数是重规划的输入契约，字段不得改名或消失'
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
    patterns: ['RuntimeReplanResult', 'Replan('],
    why: 'B12 只能经内部调用进入，不得出现 Host API 路由注册'
  },
  {
    file: 'backend/internal/extension/kernel/plugin_broker_routes.go',
    patterns: ['RuntimeReplanResult'],
    why: '插件端口不得直接注册重规划入口'
  },
  {
    file: REPLAN_FILE,
    patterns: ['os.WriteFile(', 'os.Create(', 'go func('],
    why: '重规划只做内存决策装配，不得落盘也不得异步分支绕开目标上下文'
  },
  {
    file: GOAL_FILE,
    patterns: ['os.WriteFile(', 'os.Create(', 'registry.Remove('],
    why: '目标上下文构建不得落盘，也不得在装配阶段删除目标（会静默丢弃已完成子目标）'
  }
]

export const EVIDENCE_ROWS = [
  '锚点 runtime_replan.go 与 runtime_goal.go 均在盘且为生产 Go 文件',
  '入口扫描覆盖调用方扫描根 backend/internal，且逐条断言 entry.file 不以 _test.go 结尾',
  'B12 入口逐条列出 symbol/kind/callers/routeRegistrations/sideEffects/stateOwner/permissions',
  '重规划入口 (*RuntimePipeline).Replan 只做决策装配，不直接落库、不写文件',
  '重规划在目标全部已完成或已放弃且已达迭代上限时提前返回，只回传目标上下文',
  '重规划的每条返回路径都携带 Goals，错误路径以 %w 原样透传决策失败',
  '重规划仅在存在候选注册表时重跑决策，否则不产出新行为计划',
  '目标上下文由 GoalRegistry.ActiveForScope 与当前交互目标合成，当前目标恒为 active/revision=1',
  '已完成与已放弃目标在 hasAchievedGoalsOnly 中被视为终态，不参与“仍有活跃目标”的判定',
  '路由级盘点无 planning 域，B12 仅经内部调用进入'
]

export function countInteractionDir(root) {
  const absolute = resolve(root, INTERACTION_DIR)
  if (!existsSync(absolute)) return { items: 0, tests: 0 }
  const items = readdirSync(absolute, { withFileTypes: true })
  return { items: items.length, tests: items.filter((item) => item.isFile() && item.name.endsWith('_test.go')).length }
}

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
  const matched = domains.filter((domain) => DOMAIN_PATTERN.test(String(domain.domain)))
  if (matched.length === 0) {
    rows.push('路由级盘点无该域，B12 仅经内部调用进入')
    rows.push(`路由级盘点按 URL 前缀聚合域（共 ${domains.length} 个域），没有独立 planning/replan 域，任务规划与重规划只经内部调用进入`)
  } else {
    for (const domain of matched) {
      if (Number(domain.routes ?? 0) <= 0) problems.push(`路由级盘点域 ${domain.domain} 的 routes 必须大于 0`)
    }
    rows.push(`路由级盘点命中 B12 相关域：${matched.map((domain) => `${domain.domain}(${domain.routes})`).join(', ')}`)
  }
  rows.push(`路由级盘点摘要 routes=${totals.routes} mapped=${totals.mapped} unmapped=${totals.unmapped} domains=${domains.length}`)
  return { problems, rows, found: matched.length > 0, domains: matched, totals }
}

export function replanReturnPaths(root) {
  const text = readFileSync(resolve(root, REPLAN_FILE), 'utf8')
  const body = text.slice(text.indexOf('func (p *RuntimePipeline) Replan('), text.indexOf('func (p *RuntimePipeline) hasAchievedGoalsOnly('))
  const returns = body.match(/return RuntimeReplanResult\{[^}]*\}/g) ?? []
  const withGoals = returns.filter((item) => item.includes('Goals:'))
  const withoutGoals = returns.filter((item) => !item.includes('Goals:'))
  const nilGuards = (body.match(/runtime pipeline is nil/g) ?? []).map(() => 'nil-guard')
  return { returns: returns.length, withGoals: withGoals.length, withoutGoals: withoutGoals.length, nilGuards: nilGuards.length }
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...anchorProblems(root, card)]
  const scan = scanEntries(root, card.anchors)
  const coverage = coverageOf(scan)
  if (coverage.entries <= 0) problems.push('B12 入口扫描结果为零，锚点已无法支撑业务入口清单')
  if (coverage.entries > 0 && coverage.unmapped > 0 && coverage.unmappedReasons.length !== coverage.unmapped) {
    problems.push(`UNMAPPED 数量 ${coverage.unmapped} 与原因条数 ${coverage.unmappedReasons.length} 不一致`)
  }
  const testEntries = scan.entries.filter((entry) => entry.file.endsWith('_test.go'))
  if (testEntries.length > 0) {
    problems.push(`入口清单混入测试文件：${testEntries.map((entry) => `${entry.file}:${entry.line}`).join(', ')}`)
  }
  const routeRegistrations = scan.entries.flatMap((entry) => entry.routeRegistrations.map((route) => ({ symbol: entry.symbol, ...route })))
  if (routeRegistrations.length > 0) {
    problems.push(`B12 入口出现 ${routeRegistrations.length} 条 Host API 路由注册：${routeRegistrations.map((item) => item.symbol).join(', ')}`)
  }
  if (scan.scannedFiles.length !== card.anchors.length) {
    problems.push(`锚点扫描文件数 ${scan.scannedFiles.length} 应等于锚点数 ${card.anchors.length}（两个生产文件，不含测试文件）`)
  }
  const inventory = crossCheckInventory(root)
  problems.push(...inventory.problems)
  const fallbackMissing = scan.entries.filter((entry) => !entry.fallback || entry.fallback.length === 0)
  if (fallbackMissing.length > 0) problems.push(`入口缺少保底说明：${fallbackMissing.map((entry) => entry.symbol).join(', ')}`)
  const ownerMissing = scan.entries.filter((entry) => !entry.stateOwner || !entry.stateOwner.includes('@'))
  if (ownerMissing.length > 0) problems.push(`入口缺少 stateOwner：${ownerMissing.map((entry) => entry.symbol).join(', ')}`)
  const dirStats = countInteractionDir(root)
  if (dirStats.tests <= 0) problems.push(`目录 ${INTERACTION_DIR} 未发现测试文件，排除测试文件的断言失去意义`)
  const replanSymbol = '(*RuntimePipeline).Replan'
  const replan = scan.entries.find((entry) => entry.symbol === replanSymbol)
  if (!replan) problems.push(`锚点未扫描到重规划入口 ${replanSymbol}，B12 入口清单不完整`)
  if (replan && replan.callers.length === 0 && !coverage.unmappedSymbols.includes(replanSymbol)) {
    problems.push(`${replanSymbol} 无生产调用方时必须逐条登记到 UNMAPPED`)
  }
  const goalsForDecisionEntry = scan.entries.find((entry) => entry.symbol === 'goalsForDecision')
  if (!goalsForDecisionEntry || goalsForDecisionEntry.callers.length === 0) problems.push('goalsForDecision 必须存在且被决策层调用')
  const paths = replanReturnPaths(root)
  if (paths.returns === 0) problems.push('未能解析 Replan 的返回路径')
  if (paths.withoutGoals !== paths.nilGuards) {
    problems.push(`Replan 有 ${paths.returns} 条返回路径，其中 ${paths.withGoals} 条携带 Goals，${paths.withoutGoals} 条不带 Goals（仅允许 nil 管道守卫 1 条）`)
  }

  const rows = [
    ...EVIDENCE_ROWS,
    `实时统计 entries=${coverage.entries} unmapped=${coverage.unmapped} scannedFiles=${scan.scannedFiles.length} skipped=${scan.skipped.length} routeRegistrations=${routeRegistrations.length}`,
    `目录 ${INTERACTION_DIR} 共 ${dirStats.items} 项，其中 _test.go ${dirStats.tests} 个，入口扫描 testFiles=${testEntries.length}`,
    ...inventory.rows,
    `重规划入口 ${replanSymbol} 生产调用方=${replan ? replan.callers.length : 0}（唯一命中为同文件 Replanner 接口声明），返回路径 ${paths.withGoals}/${paths.returns} 携带 Goals`,
    `目标装配入口 goalsForDecision 生产调用方=${goalsForDecisionEntry ? goalsForDecisionEntry.callers.length : 0}`,
    `UNMAPPED 逐条原因：${coverage.unmappedReasons.join('；')}`
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `锚点 ${card.anchors.length} 条全部在盘且类型正确` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'entries', ok: coverage.entries > 0, detail: `业务入口 ${coverage.entries} 条，扫描文件 ${scan.scannedFiles.length} 个` },
    { id: 'test-free', ok: testEntries.length === 0 && scan.scannedFiles.length === card.anchors.length, detail: `入口条目全部来自生产文件，_test.go 命中 ${testEntries.length} 条` },
    { id: 'unmapped-reasons', ok: coverage.unmappedReasons.length === coverage.unmapped, detail: `UNMAPPED ${coverage.unmapped} 条，原因 ${coverage.unmappedReasons.length} 条` },
    { id: 'replan-entry', ok: Boolean(replan) && replan.stateOwner.includes('@'), detail: `${replanSymbol} 已登记状态归属与保底说明` },
    {
      id: 'goals-on-every-path',
      ok: paths.returns > 0 && paths.withoutGoals === paths.nilGuards && paths.nilGuards === 1,
      detail: `${paths.withGoals}/${paths.returns} 条返回路径携带 Goals，唯一例外是 nil 管道守卫（重规划不静默丢弃目标上下文）`
    },
    { id: 'route-free', ok: routeRegistrations.length === 0, detail: `入口路由注册 ${routeRegistrations.length} 条（B12 仅内部调用）` },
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
      testEntries: testEntries.length,
      interactionItems: dirStats.items,
      interactionTests: dirStats.tests,
      replanCallers: replan ? replan.callers.length : 0,
      replanReturnPaths: paths.returns,
      replanReturnsWithGoals: paths.withGoals
    },
    entries: scan.entries,
    sourceHash: sourceHash(root, [...card.anchors, DECISION_FILE, CONTINUATION_FILE, REGISTRY_FILE, INVENTORY_FILE]),
    command: `node scripts/rsi/b12-s01-matrix.mjs && node --test scripts/rsi/__tests__/b12-s01-matrix.test.mjs（调用方扫描根 ${SCAN_ROOT}）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 backend/internal 源码与路由注册表；未启动 Core、未读写 AmitiaData、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
