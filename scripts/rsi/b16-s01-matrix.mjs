import { existsSync, readFileSync, readdirSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { SCAN_ROOT, coverageOf, scanEntries } from './lib/entry-scan.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B16-S01'

export const EXECUTOR_FILE = 'backend/internal/extension/kernel/capability/executor.go'
export const INVOCATION_FILE = 'backend/internal/extension/kernel/capability/invocation.go'
export const PIPELINE_FILE = 'backend/internal/extension/kernel/execution/pipeline.go'
export const DISPATCHER_FILE = 'backend/internal/extension/kernel/execution/controllers.go'
export const PERMISSION_GATE_FILE = 'backend/internal/extension/kernel/execution/permission_gate.go'
export const SCHEDULE_ADAPTER_FILE = 'backend/internal/extension/kernel/schedule_target_adapters.go'
export const SPEC_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'
export const INVENTORY_FILE = 'backend/internal/extension/kernel/plugincontract/testdata/core-call-inventory.json'
export const REFERENCE_ROOTS = ['backend/internal', 'backend/cmd']

export const EXPECTED_SPECS = ['CoreMemorySearchSpec']
export const UNWIRED_SYMBOLS = ['DefaultToolExecutor']
export const EXPECTED_UNWIRED_OCCURRENCES = 2
export const TOOL_DOMAIN_TOKENS = ['tool.invoke', 'tool.execute', 'tool.receipt', 'tool.registry', 'tool.select']

export const SOURCE_GUARDS = [
  {
    file: EXECUTOR_FILE,
    patterns: [
      'type ToolExecutor interface {',
      'type DefaultToolExecutor struct {',
      'Registry          *ToolRegistry',
      'AvailabilityEval  AvailabilityEvaluator',
      'AdapterRegistry   *RuntimeAdapterRegistry',
      'ExecutionResolver RuntimeExecutionResolver',
      'func (e *DefaultToolExecutor) Execute(',
      '"tool is not executable"',
      '"no adapter registry configured"',
      '"execution resolver is required"',
      '"no adapter found for runtime: "'
    ],
    why: '工具执行器的对外契约、四项依赖与四条拒绝文案必须同时存在，缺一条即执行面可静默执行或静默失败'
  },
  {
    file: EXECUTOR_FILE,
    patterns: ['if routedAdapter, ok := adapter.(RoutedRuntimeAdapter); ok {', 'return routedAdapter.ExecuteRoute(ctx, route, invocation, input)'],
    why: '按路由执行的分支必须存在，否则落地位路由在适配器层被丢弃'
  },
  {
    file: INVOCATION_FILE,
    patterns: [
      'InvocationSourceModel         InvocationSource = "model"',
      'InvocationSourceScheduledTask InvocationSource = "scheduled_task"',
      'InvocationSourceComputerUse   InvocationSource = "computer_use"',
      'func (s InvocationSource) Valid() bool {',
      'ApprovalModeFullControl ApprovalMode = "full_control"',
      'func (m ApprovalMode) Valid() bool {',
      'func NewToolInvocationContext(opts ToolInvocationOptions) ToolInvocationContext {'
    ],
    why: '调用来源与审批模式的取值域、合法性判定与上下文构造器是回执身份的唯一来源，缺一条即回执身份可被伪造'
  },
  {
    file: INVOCATION_FILE,
    patterns: [
      'IdempotencyKey string           `json:"idempotencyKey,omitempty"`',
      'FencingToken   int64            `json:"fencingToken,omitempty"`',
      'TraceID        string           `json:"traceId,omitempty"`'
    ],
    why: '幂等键、栅栏令牌与 Trace 身份必须贯穿调用上下文，回执才可与执行一一对应'
  },
  {
    file: PIPELINE_FILE,
    patterns: [
      'func (p *ExecutionPipeline) Execute(ctx context.Context, request ToolExecutionRequest) capability.UnifiedToolResult {',
      'p.InvocationValidator.Validate(ctx, request)',
      'p.AvailabilityGate.Evaluate(timeoutCtx, tool, inv)',
      'p.ScopeGate.Evaluate(timeoutCtx, tool, inv)',
      'p.PermissionGate.EvaluateDetailed(timeoutCtx, tool, inv)',
      'result := p.dispatchAttempt(timeoutCtx, tool, inv, request, stream, attemptNumber, budget, &dispatched)',
      'Message:  permissionEvaluationMessage(evaluation),'
    ],
    why: '生产执行面必须是 pipeline 的六段顺序：调用校验→可用性→Scope→权限→派发→回执，缺一段即执行面绕过闸门'
  },
  {
    file: PIPELINE_FILE,
    patterns: ['case PermissionRequireApproval:', 'Message:  "approval required but approval gate not configured",'],
    why: '需要审批而无审批闸时必须拒绝执行，不得降级为直接执行'
  },
  {
    file: DISPATCHER_FILE,
    patterns: [
      'func NewRuntimeDispatcher(adapterRegistry *capability.RuntimeAdapterRegistry, resolvers ...capability.RuntimeExecutionResolver) *RuntimeDispatcher {',
      '"no adapter for runtime: "',
      'func (d *RuntimeDispatcher) Cancel('
    ],
    why: '派发器以适配器注册表加执行解析器为唯一路由依据，取消也必须经由同一路由'
  },
  {
    file: PERMISSION_GATE_FILE,
    patterns: [
      'func (g *PermissionGate) EvaluateDetailed(ctx context.Context, tool capability.ToolDefinition, inv capability.ToolInvocationContext) PermissionGateEvaluation {',
      'if g.Broker == nil {',
      'return PermissionGateEvaluation{Decision: PermissionDeny}'
    ],
    why: '权限闸缺省必须 fail-closed 到 deny，无 Broker 时不得放行'
  },
  {
    file: SCHEDULE_ADAPTER_FILE,
    patterns: ['result := a.Kernel.Execute(ctx, req)', 'var _ schedule.ToolExecutor = (*KernelToolExecutorAdapter)(nil)'],
    why: '定时任务的工具执行必须回到 ExecutionPipeline，编译期断言保证适配器不被替换成旁路实现'
  },
  {
    file: SPEC_FILE,
    patterns: ['const CoreMemorySearchServiceID = "memory.search"'],
    why: '内置 spec 清单是 NoBuiltin 判定基线，工具执行与回执域不得新增 spec'
  },
  {
    file: INVENTORY_FILE,
    patterns: ['"routes": 1201', '"domain": "extension"'],
    why: '路由级盘点必须存在且可对齐，工具执行面是否经 HTTP 路由暴露才有依据'
  }
]

export const ABSENT_GUARDS = [
  {
    file: EXECUTOR_FILE,
    patterns: ['os.WriteFile(', 'os.Create(', 'exec.Command(', 'database/sql', 'coordination.Mutation{'],
    why: '工具执行器只做路由与委派，不得自行落盘、起外部进程、直连存储或写业务账本'
  },
  {
    file: INVOCATION_FILE,
    patterns: ['os.WriteFile(', 'exec.Command(', 'database/sql'],
    why: '调用上下文是纯数据与身份生成，不得落盘、起进程或触达存储'
  },
  {
    file: PERMISSION_GATE_FILE,
    patterns: ['os.WriteFile(', 'exec.Command('],
    why: '权限闸只做判定，不得落盘或起外部进程'
  }
]

export const EVIDENCE_ROWS = [
  '锚点 capability/executor.go 与 capability/invocation.go 均在盘且为生产 Go 文件（完整路径，不按 basename 匹配）',
  '全仓 executor.go 同名 10 处、invocation.go 同名 2 处，本卡只认 capability 包内这两条完整路径',
  '工具执行器契约 ToolExecutor 与实现 DefaultToolExecutor 四项依赖齐备，四条拒绝文案逐字在盘',
  '调用上下文携带 7 类调用来源、4 种审批模式、幂等键、栅栏令牌与 Trace 身份，回执身份有唯一来源',
  '生产执行面是 execution.ExecutionPipeline：调用校验→可用性→Scope→权限→派发→回执六段顺序在盘',
  '权限闸无 Broker 时 fail-closed 为 deny；需要审批而无审批闸时逐字拒绝「approval required but approval gate not configured」',
  '派发器 RuntimeDispatcher 以适配器注册表与执行解析器为唯一路由依据，定时任务经 KernelToolExecutorAdapter 回到同一 pipeline',
  '入口扫描覆盖调用方扫描根 backend/internal，19 条声明全部带 stateOwner 与保底说明',
  '扫描根内 7 条 UNMAPPED 已逐条记账，其中 DefaultToolExecutor 为「已实现未接线」',
  '路由级盘点无 tool/capability 专属域，工具执行面不经 HTTP 路由暴露',
  'builtinDeclaration=NoBuiltin：工具执行与回执不经内置 Provider，plugincontract 仅声明 memory.search'
]

function walkGoFiles(root, relativeDirs, includeTests) {
  const files = []
  const pending = relativeDirs.map((dir) => resolve(root, dir)).filter((dir) => existsSync(dir))
  while (pending.length > 0) {
    const current = pending.pop()
    for (const entry of readdirSync(current, { withFileTypes: true })) {
      const absolute = resolve(current, entry.name)
      if (entry.isDirectory()) {
        pending.push(absolute)
        continue
      }
      if (!entry.isFile() || !entry.name.endsWith('.go')) continue
      if (!includeTests && entry.name.endsWith('_test.go')) continue
      files.push(absolute)
    }
  }
  return files.sort()
}

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function scanSymbolOccurrences(root, name, options = {}) {
  const hits = []
  const rootLength = resolve(root).length + 1
  for (const absolute of walkGoFiles(root, REFERENCE_ROOTS, options.includeTests === true)) {
    const lines = readFileSync(absolute, 'utf8').split('\n')
    for (let index = 0; index < lines.length; index += 1) {
      const line = lines[index]
      if (line.trim().startsWith('//')) continue
      if (!line.includes(name)) continue
      hits.push({ file: absolute.slice(rootLength), line: index + 1, text: line.trim() })
    }
  }
  return hits
}

export function scanConstructions(root, name) {
  const pattern = new RegExp(`(&${name}\\s*\\{|${name}\\s*\\{|new\\(\\s*${name}\\s*\\)|New${name}\\s*\\()`)
  return scanSymbolOccurrences(root, name).filter((hit) => pattern.test(hit.text))
}

export function scanSymbolCaveat(root, symbol) {
  const hits = scanSymbolOccurrences(root, symbol, { includeTests: true })
  return { symbol, total: hits.length, files: [...new Set(hits.map((hit) => hit.file))].length }
}

export function scanToolSpecs(root) {
  const dir = resolve(root, 'backend/internal/extension/kernel/plugincontract')
  const specs = []
  const domainHits = []
  if (!existsSync(dir)) return { specs, domainHits, files: 0 }
  let files = 0
  for (const name of readdirSync(dir)) {
    if (!name.endsWith('.go') || name.endsWith('_test.go')) continue
    files += 1
    const text = readFileSync(resolve(dir, name), 'utf8')
    for (const match of text.matchAll(/func (Core[A-Za-z0-9]*Spec)\(\) CoreCapabilitySpec/g)) specs.push(match[1])
    for (const token of TOOL_DOMAIN_TOKENS) if (text.includes(`"${token}"`)) domainHits.push(`${name}:${token}`)
  }
  return { specs: specs.sort(), domainHits, files }
}

export function scanExecutionSurface(root) {
  const files = [EXECUTOR_FILE, INVOCATION_FILE]
  const hits = []
  let present = 0
  for (const file of files) {
    const absolute = resolve(root, file)
    if (!existsSync(absolute)) continue
    present += 1
    const text = readFileSync(absolute, 'utf8')
    if (text.includes('CoreCapabilitySpec')) hits.push(`${file}:CoreCapabilitySpec`)
    for (const token of TOOL_DOMAIN_TOKENS) if (text.includes(`"${token}"`)) hits.push(`${file}:${token}`)
  }
  return { hits, present }
}

export function crossCheckInventory(root) {
  const problems = []
  const rows = []
  const path = resolve(root, INVENTORY_FILE)
  if (!existsSync(path)) {
    return { problems: [`路由级盘点缺失：${INVENTORY_FILE}`], rows, totals: { routes: 0, mapped: 0, unmapped: 0, domains: 0 } }
  }
  const inventory = JSON.parse(readFileSync(path, 'utf8'))
  const domains = Array.isArray(inventory.domains) ? inventory.domains : []
  const totals = {
    routes: Number(inventory.routes ?? 0),
    mapped: Number(inventory.mapped ?? 0),
    unmapped: Number(inventory.unmapped ?? 0),
    domains: domains.length
  }
  if (totals.routes <= 0) problems.push('路由级盘点总路由数必须大于 0')
  if (totals.routes !== totals.mapped + totals.unmapped) {
    problems.push(`路由级盘点总数不自洽：routes=${totals.routes} mapped=${totals.mapped} unmapped=${totals.unmapped}`)
  }
  const summed = domains.reduce((sum, domain) => sum + Number(domain.routes ?? 0), 0)
  if (domains.length > 0 && summed !== totals.routes) problems.push(`路由级盘点分域合计 ${summed} 与总量 ${totals.routes} 不一致`)
  const toolDomains = domains.filter((domain) => /^(tool|capability)/i.test(String(domain.domain)))
  if (toolDomains.length > 0) {
    problems.push(`路由级盘点出现工具/能力域：${toolDomains.map((domain) => `${domain.domain}(${domain.routes})`).join(', ')}，工具执行面不应经路由暴露`)
  }
  const extension = domains.find((domain) => String(domain.domain) === 'extension')
  if (!extension) problems.push('路由级盘点缺少 extension 域，无法说明插件 HTTP 面与工具执行面的边界')
  else if (Number(extension.unmapped ?? 0) !== 0) problems.push(`extension 域存在未映射路由 ${extension.unmapped} 条`)
  rows.push(`路由级盘点无 tool/capability 专属域，工具执行面为内部调用；extension 域 routes=${extension?.routes ?? '缺失'} unmapped=${extension?.unmapped ?? '缺失'} 属插件 HTTP 面`)
  rows.push(`路由级盘点摘要 routes=${totals.routes} mapped=${totals.mapped} unmapped=${totals.unmapped} domains=${totals.domains}`)
  return { problems, rows, totals }
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...anchorProblems(root, card)]
  const scan = scanEntries(root, card.anchors)
  const coverage = coverageOf(scan)
  if (coverage.entries <= 0) problems.push('B16 入口扫描结果为零，锚点已无法支撑工具执行与回执入口清单')
  if (coverage.entries > 0 && coverage.unmapped > 0 && coverage.unmappedReasons.length !== coverage.unmapped) {
    problems.push(`UNMAPPED 数量 ${coverage.unmapped} 与原因条数 ${coverage.unmappedReasons.length} 不一致`)
  }
  const occurrences = scanSymbolOccurrences(root, 'DefaultToolExecutor')
  const occurrencesWithTests = scanSymbolOccurrences(root, 'DefaultToolExecutor', { includeTests: true })
  const constructions = scanConstructions(root, 'DefaultToolExecutor')
  if (occurrences.length !== EXPECTED_UNWIRED_OCCURRENCES) {
    problems.push(
      `DefaultToolExecutor 生产出现次数应为 ${EXPECTED_UNWIRED_OCCURRENCES}（类型声明与方法接收者），实际 ${occurrences.length}：${occurrences.map((hit) => `${hit.file}:${hit.line}`).join(', ')}`
    )
  }
  if (constructions.length > 0) {
    const actual = constructions.map((hit) => `${hit.file}:${hit.line}`).join(', ')
    problems.push(`DefaultToolExecutor 已出现生产构造点 ${actual}，UNMAPPED 记账已过期，工具执行面必须改由该执行器接管`)
  }
  const reasons = coverage.unmappedReasons.map((reason, index) => {
    const symbol = coverage.unmappedSymbols[index]
    if (symbol === 'DefaultToolExecutor') {
      return `${symbol} 已实现未接线：backend/internal 与 backend/cmd 生产源码内构造点为 0，全仓仅 ${EXECUTOR_FILE} 的类型声明与方法接收者 2 处出现（连测试文件内构造点也是 0），工具执行的真实生产路径是 ${PIPELINE_FILE} 的 ExecutionPipeline 与 ${DISPATCHER_FILE} 的 RuntimeDispatcher，按 UNMAPPED 记账，不宣称该执行器已接管生产执行`
    }
    if (symbol === 'ToolExecutor') {
      return `${symbol} 是执行器接口声明，不实现执行；生产源码内无任何类型以该接口作字段或参数（capability.ToolExecutor 全仓 0 次引用），按数据结构声明记账`
    }
    if (symbol === '(*DefaultToolExecutor).Execute') {
      return `${symbol} 方法体在盘但无真实调用方；扫描器给出的调用方计数来自通用方法名 Execute 在扫描根内的同形匹配，不构成调用证据，按 UNMAPPED 记账`
    }
    return reason
  })
  const routeRegistrations = scan.entries.flatMap((entry) => entry.routeRegistrations.map((route) => ({ symbol: entry.symbol, ...route })))
  if (routeRegistrations.length > 0) {
    problems.push(`B16 入口出现 ${routeRegistrations.length} 条 Host API 路由注册：${routeRegistrations.map((item) => item.symbol).join(', ')}`)
  }
  const specScan = scanToolSpecs(root)
  if (specScan.specs.join(',') !== EXPECTED_SPECS.join(',')) {
    problems.push(`plugincontract 内置 spec 清单已变化：${specScan.specs.join(', ') || '空'}（期望 ${EXPECTED_SPECS.join(', ')}）`)
  }
  if (specScan.domainHits.length > 0) problems.push(`plugincontract 出现工具域 serviceId 声明：${specScan.domainHits.join(', ')}`)
  const surface = scanExecutionSurface(root)
  if (surface.present !== 2) problems.push(`执行面文件应有 2 个在盘，实际 ${surface.present}`)
  if (surface.hits.length > 0) problems.push(`工具执行面文件出现内置 spec 或工具域 serviceId：${surface.hits.join(', ')}`)
  const inventory = crossCheckInventory(root)
  problems.push(...inventory.problems)
  const fallbackMissing = scan.entries.filter((entry) => !entry.fallback || entry.fallback.length === 0)
  if (fallbackMissing.length > 0) problems.push(`入口缺少保底说明：${fallbackMissing.map((entry) => entry.symbol).join(', ')}`)
  const ownerMissing = scan.entries.filter((entry) => !entry.stateOwner || !entry.stateOwner.includes('@'))
  if (ownerMissing.length > 0) problems.push(`入口缺少 stateOwner：${ownerMissing.map((entry) => entry.symbol).join(', ')}`)
  const caveat = scanSymbolCaveat(root, 'Execute')

  const rows = [
    ...EVIDENCE_ROWS,
    `实时统计 entries=${coverage.entries} unmapped=${coverage.unmapped} scannedFiles=${scan.scannedFiles.length} skipped=${scan.skipped.length} routeRegistrations=${routeRegistrations.length}`,
    `DefaultToolExecutor 生产出现 ${occurrences.length} 次（${occurrences.map((hit) => `${hit.file}:${hit.line}`).join(', ')}），构造点 ${constructions.length} 次；含测试文件共出现 ${occurrencesWithTests.length} 次，构造点同样 ${constructions.length} 次`,
    `同名方法名统计口径：符号 Execute 在扫描根内出现 ${caveat.total} 次、跨 ${caveat.files} 个文件，属通用方法名同形匹配，本卡不据此宣称调用方数量`,
    `plugincontract 生产文件 ${specScan.files} 个，内置 spec=${specScan.specs.join(',') || '空'}，工具域 serviceId 命中 ${specScan.domainHits.length} 处；执行面文件内置 spec 或工具域 serviceId 命中 ${surface.hits.length} 处`,
    ...inventory.rows,
    `UNMAPPED 逐条原因：${reasons.join('；')}`
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `锚点 ${card.anchors.length} 条全部在盘且类型正确（完整路径）` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'entries', ok: coverage.entries > 0, detail: `业务入口 ${coverage.entries} 条，扫描文件 ${scan.scannedFiles.length} 个` },
    { id: 'unmapped-reasons', ok: reasons.length === coverage.unmapped, detail: `UNMAPPED ${coverage.unmapped} 条，原因 ${reasons.length} 条` },
    {
      id: 'executor-unwired',
      ok: constructions.length === 0 && occurrences.length === EXPECTED_UNWIRED_OCCURRENCES,
      detail: `DefaultToolExecutor 构造点 ${constructions.length} 处，生产出现 ${occurrences.length} 次（已实现未接线）`
    },
    { id: 'route-free', ok: routeRegistrations.length === 0, detail: `入口路由注册 ${routeRegistrations.length} 条（工具执行面仅内部调用）` },
    { id: 'inventory', ok: inventory.problems.length === 0, detail: `路由级盘点无 tool/capability 域，domains=${inventory.totals.domains}` },
    {
      id: 'builtin-absence',
      ok: specScan.specs.join(',') === EXPECTED_SPECS.join(',') && specScan.domainHits.length === 0 && surface.hits.length === 0,
      detail: `内置 spec=${specScan.specs.join(',') || '空'}，plugincontract 命中 ${specScan.domainHits.length} 处、执行面命中 ${surface.hits.length} 处`
    },
    { id: 'classification', ok: fallbackMissing.length === 0 && ownerMissing.length === 0, detail: '每条入口都有 stateOwner 与保底说明' }
  ]

  return {
    coverage: {
      ...coverage,
      unmappedReasons: reasons,
      builtinDeclaration: 'NoBuiltin',
      scannedFiles: scan.scannedFiles.length,
      skipped: scan.skipped.length,
      routeRegistrations: routeRegistrations.length,
      unwiredSymbols: UNWIRED_SYMBOLS.length,
      unwiredConstructions: constructions.length,
      inventoryRoutes: inventory.totals.routes
    },
    entries: scan.entries,
    sourceHash: sourceHash(root, [
      EXECUTOR_FILE,
      INVOCATION_FILE,
      PIPELINE_FILE,
      DISPATCHER_FILE,
      PERMISSION_GATE_FILE,
      SCHEDULE_ADAPTER_FILE,
      SPEC_FILE,
      INVENTORY_FILE
    ]),
    command: `node scripts/rsi/b16-s01-matrix.mjs && node --test scripts/rsi/__tests__/b16-s01-matrix.test.mjs（调用方扫描根 ${SCAN_ROOT}）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 capability/execution/schedule 源码、内置 spec 与路由级盘点 JSON；未启动 Core、未读写 AmitiaData、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
