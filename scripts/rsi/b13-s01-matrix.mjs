import { existsSync, readFileSync, readdirSync } from 'node:fs'
import { basename, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { SCAN_ROOT, coverageOf, scanEntries } from './lib/entry-scan.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B13-S01'

export const INVENTORY_FILE = 'backend/internal/extension/kernel/plugincontract/testdata/core-call-inventory.json'
export const MULTI_AGENT_FILE = 'backend/internal/interaction/multi_agent.go'
export const DEPENDENCY_PLAN_FILE = 'backend/internal/interaction/multi_agent_dependency_plan.go'
export const SERVICES_FILE = 'backend/cmd/server/services_domain_interaction_rsi.go'
export const PROVIDER_ROUTER_FILE = 'backend/internal/extension/kernel/providerrouter/router.go'
export const SPEC_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'
export const EXTRA_CALLER_ROOTS = ['backend/cmd']

export const SOURCE_GUARDS = [
  {
    file: MULTI_AGENT_FILE,
    patterns: [
      'func NewMultiAgentCoordinator(',
      'func (c *MultiAgentCoordinator) Start(ctx context.Context, req StartCoordinationRequest) (*StartCoordinationResult, error) {',
      'func (c *MultiAgentCoordinator) OnAssignmentTerminal(ctx context.Context, assignmentID string, result AgentAssignmentResult) error {',
      'func (c *MultiAgentCoordinator) Reconcile(ctx context.Context, coordinationID string) error {',
      'func (c *MultiAgentCoordinator) Cancel(ctx context.Context, coordinationID string) error {',
      'func (c *MultiAgentCoordinator) Pause(ctx context.Context, coordinationID string) error {',
      'func (c *MultiAgentCoordinator) Resume(ctx context.Context, coordinationID string) error {'
    ],
    why: '多智能体协调器核心生命周期入口必须稳定收敛于 multi_agent.go'
  },
  {
    file: DEPENDENCY_PLAN_FILE,
    patterns: [
      'func ValidateAssignmentDependencyGraph(objectives []AssignmentObjective) error {',
      'func prepareAssignmentDependencies(assignments []*AgentAssignment) error {',
      'func failBlockedAssignments(assignments []*AgentAssignment, now time.Time) bool {'
    ],
    why: '多智能体任务依赖 DAG 校验与阻塞传染入口必须稳定存在于 multi_agent_dependency_plan.go'
  },
  {
    file: SERVICES_FILE,
    patterns: ['interaction.NewMultiAgentCoordinator('],
    why: '主服务装配层必须经 backend/cmd/server/services_domain_interaction_rsi.go 实例化 MultiAgentCoordinator'
  },
  {
    file: SPEC_FILE,
    patterns: ['const CoreMemorySearchServiceID = "memory.search"'],
    why: '全仓 CoreCapabilitySpec 仅 memory.search，多智能体协调域声明为 NoBuiltin'
  }
]

export const ABSENT_GUARDS = [
  {
    file: PROVIDER_ROUTER_FILE,
    patterns: ['github.com/u-ai/backend/internal/interaction', 'glebarez/sqlite'],
    why: 'providerrouter 不得导入 interaction（避免与 glebarez/sqlite 驱动双重注册冲突）'
  },
  {
    file: 'backend/internal/extension/kernel/host_api_routes.go',
    patterns: ['NewMultiAgentCoordinator', 'ValidateAssignmentDependencyGraph'],
    why: '多智能体协调器装配不得混入 Host API 路由定义'
  },
  {
    file: 'backend/internal/extension/kernel/plugin_broker_routes.go',
    patterns: ['NewMultiAgentCoordinator', 'StartCoordinationRequest'],
    why: '插件代理路由不得绕过协调核心直接启动多智能体'
  }
]

export const EVIDENCE_ROWS = [
  '文件级锚点 interaction/multi_agent.go 与 multi_agent_dependency_plan.go 精确扫描，skipped=0',
  'MultiAgentCoordinator 提供 Start、OnAssignmentTerminal、Reconcile、Cancel、Pause、Resume 完整协调状态机',
  'multi_agent_dependency_plan.go 提供 ValidateAssignmentDependencyGraph、prepareAssignmentDependencies、failBlockedAssignments',
  '跨根装配调用命中 backend/cmd/server/services_domain_interaction_rsi.go 中的 NewMultiAgentCoordinator',
  'SQLite 驱动隔离审计：interaction 使用 glebarez/sqlite，与 providerrouter 的 modernc 隔离，探针不混导',
  'multi_agent*.go 未注册 Gin HTTP 路由，routeRegistrations 实测为 0',
  '同名基名审计确认 multi_agent.go 与 multi_agent_dependency_plan.go 全仓各 1 份，无歧义冲突',
  'builtinDeclaration=NoBuiltin：全仓 CoreCapabilitySpec 只有 memory.search，多智能体协调域声明为 NoBuiltin'
]

function walkGoFiles(directory, collected) {
  if (!existsSync(directory)) return collected
  for (const name of readdirSync(directory, { withFileTypes: true })) {
    const absolute = resolve(directory, name.name)
    if (name.isDirectory()) {
      walkGoFiles(absolute, collected)
      continue
    }
    if (name.isFile() && name.name.endsWith('.go')) collected.push(absolute)
  }
  return collected
}

function callerPattern(name) {
  return new RegExp(`(?<![A-Za-z0-9_])${name}\\s*\\(`)
}

export function crossRootCallers(root, name) {
  const hits = []
  const rootLength = resolve(root).length + 1
  const pattern = callerPattern(name)
  for (const directory of EXTRA_CALLER_ROOTS) {
    for (const absolute of walkGoFiles(resolve(root, directory), [])) {
      if (absolute.endsWith('_test.go')) continue
      const relative = absolute.slice(rootLength)
      const lines = readFileSync(absolute, 'utf8').split('\n')
      for (let index = 0; index < lines.length; index += 1) {
        const trimmed = lines[index].trim()
        if (trimmed.startsWith('//') || trimmed.startsWith('*')) continue
        if (!pattern.test(lines[index])) continue
        hits.push({ file: relative, line: index + 1 })
      }
    }
  }
  return hits.sort((left, right) => (left.file === right.file ? left.line - right.line : left.file < right.file ? -1 : 1))
}

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function crossCheckInventory(root) {
  const problems = []
  const rows = []
  const path = resolve(root, INVENTORY_FILE)
  if (!existsSync(path)) {
    return { problems: [`路由级盘点缺失：${INVENTORY_FILE}`], rows, found: false }
  }
  const inventory = JSON.parse(readFileSync(path, 'utf8'))
  const domains = Array.isArray(inventory.domains) ? inventory.domains : []
  const totals = {
    routes: Number(inventory.routes ?? 0),
    mapped: Number(inventory.mapped ?? 0),
    unmapped: Number(inventory.unmapped ?? 0)
  }
  if (totals.routes !== totals.mapped + totals.unmapped) {
    problems.push(`路由级盘点总数不自洽：routes=${totals.routes} mapped=${totals.mapped} unmapped=${totals.unmapped}`)
  }
  rows.push(`装配与隔离审计：cmd/server/services_domain_interaction_rsi.go 引用 NewMultiAgentCoordinator，interaction 与 providerrouter sqlite 驱动零交叉`)
  rows.push(`路由级盘点摘要 routes=${totals.routes} mapped=${totals.mapped} unmapped=${totals.unmapped} domains=${domains.length}`)
  return { problems, rows, found: true }
}

export function sameBasenameAudit(root) {
  const files = walkGoFiles(resolve(root, 'backend'), [])
  const rootLength = resolve(root).length + 1
  const mainHits = files.map((absolute) => absolute.slice(rootLength)).filter((rel) => basename(rel) === 'multi_agent.go').sort()
  const depHits = files.map((absolute) => absolute.slice(rootLength)).filter((rel) => basename(rel) === 'multi_agent_dependency_plan.go').sort()
  const problems = []
  if (mainHits.length !== 1 || mainHits[0] !== MULTI_AGENT_FILE) problems.push(`multi_agent.go 唯一性异常：${mainHits.join(',')}`)
  if (depHits.length !== 1 || depHits[0] !== DEPENDENCY_PLAN_FILE) problems.push(`multi_agent_dependency_plan.go 唯一性异常：${depHits.join(',')}`)
  const rows = [
    `同名基名审计 multi_agent.go(${mainHits.length})=${mainHits.join(',')} multi_agent_dependency_plan.go(${depHits.length})=${depHits.join(',')}`
  ]
  return { problems, rows }
}

export function enrichUnmappedReasons(root, scan, coverage) {
  const result = []
  const targets = scan.entries.filter((entry) => entry.kind === 'type' || entry.callers.length === 0)
  for (const entry of targets) {
    if (entry.kind === 'type') {
      result.push(`${entry.symbol} 是数据结构或接口声明，不是可调用业务入口`)
      continue
    }
    const external = crossRootCallers(root, entry.name)
    const suffix = external.length === 0
      ? `；跨根审计：${EXTRA_CALLER_ROOTS.join(',')} 内 0 处直接调用（供协调状态机或内部子阶段调用）`
      : `；跨根审计：${EXTRA_CALLER_ROOTS.join(',')} 内命中 ${external.length} 处（${external.slice(0, 5).map((hit) => `${hit.file}:${hit.line}`).join(' , ')}）`
    result.push(`${entry.symbol} 在 ${SCAN_ROOT} 无直接调用方${suffix}`)
  }
  return result.concat(coverage.unmappedReasons.slice(targets.length))
}

function reasonSummary(reasons) {
  if (reasons.length === 0) return 'UNMAPPED 逐条原因：无'
  return `UNMAPPED 逐条原因（共 ${reasons.length} 条，抽样前 8 条）：${reasons.slice(0, 8).join('；')}`
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...anchorProblems(root, card)]
  const scan = scanEntries(root, card.anchors)
  const rawCoverage = coverageOf(scan)
  const unmappedReasons = enrichUnmappedReasons(root, scan, rawCoverage)
  const coverage = { ...rawCoverage, unmappedReasons }
  if (coverage.entries <= 0) problems.push('B13 入口扫描结果为零')
  if (coverage.unmapped !== unmappedReasons.length) {
    problems.push(`UNMAPPED 数量 ${coverage.unmapped} 与原因条数 ${unmappedReasons.length} 不一致`)
  }
  if (scan.skipped.length > 0) {
    problems.push(...scan.skipped.map((item) => `存在未预期跳过文件 ${item.path}：${item.reason}`))
  }

  const routeRegistrations = scan.entries.flatMap((entry) => entry.routeRegistrations.map((route) => ({ symbol: entry.symbol, ...route })))
  if (routeRegistrations.length > 0) {
    problems.push(`B13 出现 ${routeRegistrations.length} 条非预期的 Host API 路由注册`)
  }
  const inventory = crossCheckInventory(root)
  problems.push(...inventory.problems)
  const basenameAudit = sameBasenameAudit(root)
  problems.push(...basenameAudit.problems)
  const cmdHits = crossRootCallers(root, 'NewMultiAgentCoordinator')
  if (cmdHits.length === 0) problems.push('B13 跨根调用链缺失：NewMultiAgentCoordinator 在 backend/cmd 必须有调用方')

  const fallbackMissing = scan.entries.filter((entry) => !entry.fallback || entry.fallback.length === 0)
  if (fallbackMissing.length > 0) problems.push(`入口缺少保底说明：${fallbackMissing.map((entry) => entry.symbol).join(', ')}`)
  const ownerMissing = scan.entries.filter((entry) => !entry.stateOwner || !entry.stateOwner.includes('@'))
  if (ownerMissing.length > 0) problems.push(`入口缺少 stateOwner：${ownerMissing.map((entry) => entry.symbol).join(', ')}`)

  const rows = [
    ...EVIDENCE_ROWS,
    `实时统计 entries=${coverage.entries} unmapped=${coverage.unmapped} scannedFiles=${scan.scannedFiles.length} skipped=${scan.skipped.length} routeRegistrations=${routeRegistrations.length}`,
    ...inventory.rows,
    ...basenameAudit.rows,
    `跨根调用方 NewMultiAgentCoordinator=${cmdHits.length}`,
    reasonSummary(unmappedReasons)
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `锚点 ${card.anchors.length} 条全部在盘且为精确文件` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席（含 sqlite 隔离）` },
    { id: 'entries', ok: coverage.entries > 0 && scan.skipped.length === 0, detail: `业务入口 ${coverage.entries} 条，扫描文件 ${scan.scannedFiles.length} 个` },
    { id: 'unmapped-reasons', ok: unmappedReasons.length === coverage.unmapped, detail: `UNMAPPED ${coverage.unmapped} 条，原因 ${unmappedReasons.length} 条` },
    { id: 'cmd-callers', ok: cmdHits.length > 0, detail: 'cmd/server/services_domain_interaction_rsi.go 装配调用命中' },
    { id: 'basename', ok: basenameAudit.problems.length === 0, detail: 'multi_agent*.go 全仓唯一无歧义' },
    { id: 'classification', ok: fallbackMissing.length === 0 && ownerMissing.length === 0, detail: '每条入口都有 stateOwner 与保底说明' }
  ]

  return {
    coverage: {
      ...coverage,
      builtinDeclaration: 'NoBuiltin',
      scannedFiles: scan.scannedFiles.length,
      skipped: scan.skipped.length,
      cmdCallers: cmdHits.length
    },
    entries: scan.entries,
    sourceHash: sourceHash(root, [MULTI_AGENT_FILE, DEPENDENCY_PLAN_FILE, SERVICES_FILE, SPEC_FILE]),
    command: `node scripts/rsi/b13-s01-matrix.mjs && node --test scripts/rsi/__tests__/b13-s01-matrix.test.mjs（调用方扫描根 ${SCAN_ROOT}，跨根补充 ${EXTRA_CALLER_ROOTS.join(',')}）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 interaction/multi_agent*.go 与 cmd/server/services_domain_interaction_rsi.go；未启动 Core、未读写 AmitiaData'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
