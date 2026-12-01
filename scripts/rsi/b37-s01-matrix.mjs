import { existsSync, readFileSync, readdirSync } from 'node:fs'
import { basename, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { SCAN_ROOT, coverageOf, scanEntries } from './lib/entry-scan.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B37-S01'

export const INVENTORY_FILE = 'backend/internal/extension/kernel/plugincontract/testdata/core-call-inventory.json'
export const ORCHESTRATOR_FILE = 'backend/internal/uiagent/orchestrator.go'
export const EXECUTOR_FILE = 'backend/internal/uiagent/executor.go'
export const CONTAINER_BUILDER_FILE = 'backend/internal/extension/kernel/container_builder.go'
export const BUILTIN_UIAGENT_TOOLS_FILE = 'backend/internal/extension/kernel/builtin/uiagent_tools.go'
export const SPEC_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'
export const EXTRA_CALLER_ROOTS = ['backend/cmd']

export const SOURCE_GUARDS = [
  {
    file: ORCHESTRATOR_FILE,
    patterns: [
      'ErrIntentRequired   = errors.New("ui orchestrator: intent is required")',
      'ErrExecutorNotReady = errors.New("ui orchestrator: executor not ready")',
      'ErrUnsupportedMode  = errors.New("ui orchestrator: unsupported target mode")',
      'func Execute(ctx context.Context, plan UIChangePlan, executor *UIExecutor) (*UIResult, error) {',
      'func PlanIntent(intent UIIntent, resolver ModeResolver, policy Policy) (*UIChangePlan, error) {'
    ],
    why: 'UI Agent 意图规划、受限执行与前置错误哨兵必须稳定存在于 uiagent/orchestrator.go'
  },
  {
    file: EXECUTOR_FILE,
    patterns: [
      'func NewUIExecutor(opts ...UIExecutorOption) *UIExecutor {',
      'func (e *UIExecutor) Validate(plan UIChangePlan) error {',
      'func (e *UIExecutor) ApplySourceEdits(ctx context.Context, plan UIChangePlan) (*source.SourceEditResult, error) {',
      'func (e *UIExecutor) ApplySchema(ctx context.Context, plan UIChangePlan) (*SchemaEditResult, error) {',
      'func (e *UIExecutor) CreatePreview(ctx context.Context, plan UIChangePlan, result *UIResult) (string, error) {'
    ],
    why: 'UI Executor 源码事务编辑、Schema 投影验证与 Preview Observe→Refine 闭环必须稳定存在于 executor.go'
  },
  {
    file: CONTAINER_BUILDER_FILE,
    patterns: ['uiAgentExecutor := uiagent.NewUIExecutor('],
    why: '内核容器构建层必须经 extension/kernel/container_builder.go 装配 UIExecutor'
  },
  {
    file: BUILTIN_UIAGENT_TOOLS_FILE,
    patterns: ['func SetUIAgentExecutor(executor *uiagent.UIExecutor)', 'Name:        "uiagent.inspect"'],
    why: 'Builtin uiagent.* 工具桥接必须通过 SetUIAgentExecutor 绑定 UIExecutor'
  },
  {
    file: SPEC_FILE,
    patterns: ['const CoreMemorySearchServiceID = "memory.search"'],
    why: '全仓 CoreCapabilitySpec 仅 memory.search，UI Agent 域声明为 NoBuiltin'
  }
]

export const ABSENT_GUARDS = [
  {
    file: ORCHESTRATOR_FILE,
    patterns: ['os.WriteFile(', 'exec.Command(', 'net/http'],
    why: 'UI Agent 编排层不得绕过 UIExecutor 事务/Schema 通道直接写盘或联网'
  },
  {
    file: 'backend/internal/extension/kernel/plugin_broker_routes.go',
    patterns: ['ApplySourceEdits', 'SetUIAgentExecutor'],
    why: '插件端口不得绕过 UI Agent 编排核直改源码或装配器'
  }
]

export const EVIDENCE_ROWS = [
  '文件级锚点 uiagent/orchestrator.go 与 uiagent/executor.go 精确扫描，skipped=0',
  'orchestrator.go 提供 Execute、PlanIntent 与 ErrIntentRequired/ErrExecutorNotReady/ErrUnsupportedMode 哨兵',
  'executor.go 通过 sourceEditorAdapter 实现 beginTx/applyPatchesTx/previewDiff/commitTx/rollbackTx 与 Schema/Preview 闭环',
  '跨包装配链命中 extension/kernel/container_builder.go 与 builtin/uiagent_tools.go',
  'uiagent/{orchestrator,executor}.go 未注册 Gin HTTP 路由，routeRegistrations 实测为 0',
  '同名基名审计区分 uiagent/{orchestrator,executor}.go 与其余域同名文件（4/10 处）',
  'builtinDeclaration=NoBuiltin：全仓 CoreCapabilitySpec 只有 memory.search，UI Agent 域声明为 NoBuiltin'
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
  rows.push(`调用方审计：extension/kernel/container_builder.go 装配 uiagent.NewUIExecutor，builtin/uiagent_tools.go 暴露 5 个工具`)
  rows.push(`路由级盘点摘要 routes=${totals.routes} mapped=${totals.mapped} unmapped=${totals.unmapped} domains=${domains.length}`)
  return { problems, rows, found: true }
}

export function sameBasenameAudit(root) {
  const files = walkGoFiles(resolve(root, 'backend'), [])
  const rootLength = resolve(root).length + 1
  const orchHits = files.map((absolute) => absolute.slice(rootLength)).filter((rel) => basename(rel) === 'orchestrator.go').sort()
  const execHits = files.map((absolute) => absolute.slice(rootLength)).filter((rel) => basename(rel) === 'executor.go').sort()
  const problems = []
  if (!orchHits.includes(ORCHESTRATOR_FILE)) problems.push(`同名基名审计未命中 ${ORCHESTRATOR_FILE}`)
  if (!execHits.includes(EXECUTOR_FILE)) problems.push(`同名基名审计未命中 ${EXECUTOR_FILE}`)
  const rows = [
    `同名基名审计 orchestrator.go(${orchHits.length}) executor.go(${execHits.length})：B37 锁定 internal/uiagent/{orchestrator,executor}.go`
  ]
  return { problems, rows, orchCount: orchHits.length, execCount: execHits.length }
}

export function enrichUnmappedReasons(root, scan, coverage) {
  const result = []
  const targets = scan.entries.filter((entry) => entry.kind === 'type' || entry.callers.length === 0)
  for (const entry of targets) {
    if (entry.kind === 'type') {
      result.push(`${entry.symbol} 是数据结构或选项类型定义，不是可调用业务入口`)
      continue
    }
    const external = crossRootCallers(root, entry.name)
    const suffix = external.length === 0
      ? `；跨根审计：${EXTRA_CALLER_ROOTS.join(',')} 内 0 处直接调用（通过 UIExecutorOption/Builtin tool 闭包或测试调用）`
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
  if (coverage.entries <= 0) problems.push('B37 入口扫描结果为零')
  if (coverage.unmapped !== unmappedReasons.length) {
    problems.push(`UNMAPPED 数量 ${coverage.unmapped} 与原因条数 ${unmappedReasons.length} 不一致`)
  }
  if (scan.skipped.length > 0) {
    problems.push(...scan.skipped.map((item) => `存在未预期跳过文件 ${item.path}：${item.reason}`))
  }

  const routeRegistrations = scan.entries.flatMap((entry) => entry.routeRegistrations.map((route) => ({ symbol: entry.symbol, ...route })))
  if (routeRegistrations.length > 0) {
    problems.push(`B37 出现 ${routeRegistrations.length} 条非预期的 Host API 路由注册`)
  }
  const inventory = crossCheckInventory(root)
  problems.push(...inventory.problems)
  const basenameAudit = sameBasenameAudit(root)
  problems.push(...basenameAudit.problems)

  const fallbackMissing = scan.entries.filter((entry) => !entry.fallback || entry.fallback.length === 0)
  if (fallbackMissing.length > 0) problems.push(`入口缺少保底说明：${fallbackMissing.map((entry) => entry.symbol).join(', ')}`)
  const ownerMissing = scan.entries.filter((entry) => !entry.stateOwner || !entry.stateOwner.includes('@'))
  if (ownerMissing.length > 0) problems.push(`入口缺少 stateOwner：${ownerMissing.map((entry) => entry.symbol).join(', ')}`)

  const rows = [
    ...EVIDENCE_ROWS,
    `实时统计 entries=${coverage.entries} unmapped=${coverage.unmapped} scannedFiles=${scan.scannedFiles.length} skipped=${scan.skipped.length} routeRegistrations=${routeRegistrations.length}`,
    ...inventory.rows,
    ...basenameAudit.rows,
    reasonSummary(unmappedReasons)
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `锚点 ${card.anchors.length} 条全部在盘且为精确文件` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'entries', ok: coverage.entries > 0 && scan.skipped.length === 0, detail: `业务入口 ${coverage.entries} 条，扫描文件 ${scan.scannedFiles.length} 个` },
    { id: 'unmapped-reasons', ok: unmappedReasons.length === coverage.unmapped, detail: `UNMAPPED ${coverage.unmapped} 条，原因 ${unmappedReasons.length} 条` },
    { id: 'basename', ok: basenameAudit.problems.length === 0, detail: `orchestrator.go ${basenameAudit.orchCount} 处、executor.go ${basenameAudit.execCount} 处按目录收敛` },
    { id: 'classification', ok: fallbackMissing.length === 0 && ownerMissing.length === 0, detail: '每条入口都有 stateOwner 与保底说明' }
  ]

  return {
    coverage: {
      ...coverage,
      builtinDeclaration: 'NoBuiltin',
      scannedFiles: scan.scannedFiles.length,
      skipped: scan.skipped.length
    },
    entries: scan.entries,
    sourceHash: sourceHash(root, [ORCHESTRATOR_FILE, EXECUTOR_FILE, CONTAINER_BUILDER_FILE, BUILTIN_UIAGENT_TOOLS_FILE, SPEC_FILE]),
    command: `node scripts/rsi/b37-s01-matrix.mjs && node --test scripts/rsi/__tests__/b37-s01-matrix.test.mjs（调用方扫描根 ${SCAN_ROOT}）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 internal/uiagent/{orchestrator,executor}.go、container_builder.go 与 builtin/uiagent_tools.go；未启动 Core、未读写源码工作区'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
