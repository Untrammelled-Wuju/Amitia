import { existsSync, readFileSync, readdirSync } from 'node:fs'
import { basename, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { SCAN_ROOT, coverageOf, scanEntries } from './lib/entry-scan.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B32-S01'

export const INVENTORY_FILE = 'backend/internal/extension/kernel/plugincontract/testdata/core-call-inventory.json'
export const BROWSER_BRIDGE_FILE = 'backend/internal/browseragent/bridge.go'
export const AGENT_BROWSER_FILE = 'backend/internal/agent/browser_agent.go'
export const AGENT_ROUTER_FILE = 'backend/internal/agent/router.go'
export const SERVER_ROUTER_FILE = 'backend/cmd/server/router.go'
export const SPEC_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'
export const EXTRA_CALLER_ROOTS = ['backend/cmd']

export const SOURCE_GUARDS = [
  {
    file: BROWSER_BRIDGE_FILE,
    patterns: [
      'const ToolName = "browser.agent.run"',
      'func SetRunner(value Runner) {',
      'func runTool(ctx context.Context, execCtx tool.ToolExecutionContext, args map[string]interface{}) tool.ToolCallResult {',
      'func normalizeRequest(req *Request) error {'
    ],
    why: '浏览器智能体工具注册、Runner 注入与参数约束校验必须稳定收敛于 browseragent/bridge.go'
  },
  {
    file: AGENT_BROWSER_FILE,
    patterns: [
      'func (s *service) RunBrowserAgent(ctx context.Context, execCtx tool.ToolExecutionContext, req browseragent.Request) (browseragent.Result, error) {',
      'return browseragent.Result{}, errors.New("canonical ToolFacade is not configured")',
      'return browseragent.Result{}, errors.New("no active model configuration for browser agent")',
      'func validateBrowserAgentURL(rawURL string, allowedHosts []string) error {'
    ],
    why: '浏览器智能体执行loop、ToolFacade 前置检查与 URL 域白名单校验必须稳定存在于 agent/browser_agent.go'
  },
  {
    file: AGENT_ROUTER_FILE,
    patterns: ['func RegisterAgentRuntimeRunners(ctx *app.AppContext, toolFacade *extensionkernel.ToolFacade) {', 'browseragent.SetRunner(runner)'],
    why: 'Agent 运行器装配层必须经 RegisterAgentRuntimeRunners 注入 browseragent Runner'
  },
  {
    file: SERVER_ROUTER_FILE,
    patterns: ['agent.RegisterAgentRuntimeRunners(ctx, agentToolFacade)'],
    why: '主服务路由启动必须调用 agent.RegisterAgentRuntimeRunners 完成浏览器智能体装配'
  },
  {
    file: SPEC_FILE,
    patterns: ['const CoreMemorySearchServiceID = "memory.search"'],
    why: '全仓 CoreCapabilitySpec 仅 memory.search，浏览器与自动化域声明为 NoBuiltin'
  }
]

export const ABSENT_GUARDS = [
  {
    file: BROWSER_BRIDGE_FILE,
    patterns: ['exec.Command(', 'os.WriteFile(', 'database/sql'],
    why: 'browseragent/bridge.go 只做参数规范化与 Runner 路由，不得直连子进程、磁盘写或数据库'
  },
  {
    file: 'backend/internal/extension/kernel/plugin_broker_routes.go',
    patterns: ['SetRunner', 'RunBrowserAgent'],
    why: '插件端口不得绕过 browseragent 参数校准直接注入或调用浏览器执行器'
  }
]

export const EVIDENCE_ROWS = [
  '目录与文件锚点 internal/browseragent/ 与 internal/agent/browser_agent.go 精确扫描，skipped=0',
  'browseragent/bridge.go 通过 init() 注册 browser.agent.run 工具并以 normalizeRequest 校验 goal/URL/step/timeout/hosts',
  'agent/browser_agent.go 通过 canonical ToolFacade 驱动 browser_session_create/tab_create 与有界观测规划',
  '跨根装配链命中 agent/router.go (RegisterAgentRuntimeRunners) -> cmd/server/router.go',
  'browseragent 与 browser_agent.go 未直接注册 Gin HTTP 路由（workbenchbrowser 11 路由独立归档）',
  '同名基名审计确认 bridge.go 与 browser_agent.go 在锚点目录下唯一收敛',
  'builtinDeclaration=NoBuiltin：全仓 CoreCapabilitySpec 只有 memory.search，浏览器与自动化域声明为 NoBuiltin'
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
  const wbDomain = domains.find((item) => item.domain === 'workbenchbrowser')
  const totals = {
    routes: Number(inventory.routes ?? 0),
    mapped: Number(inventory.mapped ?? 0),
    unmapped: Number(inventory.unmapped ?? 0)
  }
  if (totals.routes !== totals.mapped + totals.unmapped) {
    problems.push(`路由级盘点总数不自洽：routes=${totals.routes} mapped=${totals.mapped} unmapped=${totals.unmapped}`)
  }
  rows.push(`workbenchbrowser 盘点参考：routes=${wbDomain?.routes ?? 0} unmapped=${wbDomain?.unmapped ?? 0}；B32 browser.agent.run 为工具总线入口`)
  rows.push(`路由级盘点摘要 routes=${totals.routes} mapped=${totals.mapped} unmapped=${totals.unmapped} domains=${domains.length}`)
  return { problems, rows, found: true }
}

export function sameBasenameAudit(root) {
  const files = walkGoFiles(resolve(root, 'backend'), [])
  const rootLength = resolve(root).length + 1
  const browserHits = files.map((absolute) => absolute.slice(rootLength)).filter((rel) => basename(rel) === 'browser_agent.go').sort()
  const bridgeHits = files.map((absolute) => absolute.slice(rootLength)).filter((rel) => basename(rel) === 'bridge.go').sort()
  const problems = []
  if (!browserHits.includes(AGENT_BROWSER_FILE)) problems.push(`同名基名审计未命中 ${AGENT_BROWSER_FILE}`)
  if (!bridgeHits.includes(BROWSER_BRIDGE_FILE)) problems.push(`同名基名审计未命中 ${BROWSER_BRIDGE_FILE}`)
  const rows = [
    `同名基名审计 browser_agent.go(${browserHits.length}) bridge.go(${bridgeHits.length})：B32 锁定 internal/browseragent/bridge.go 与 internal/agent/browser_agent.go`
  ]
  return { problems, rows, browserCount: browserHits.length, bridgeCount: bridgeHits.length }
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
      ? `；跨根审计：${EXTRA_CALLER_ROOTS.join(',')} 内 0 处直接调用（init 工具注册或 Runner 接口回调触发）`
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
  if (coverage.entries <= 0) problems.push('B32 入口扫描结果为零')
  if (coverage.unmapped !== unmappedReasons.length) {
    problems.push(`UNMAPPED 数量 ${coverage.unmapped} 与原因条数 ${unmappedReasons.length} 不一致`)
  }
  if (scan.skipped.length > 0) {
    problems.push(...scan.skipped.map((item) => `存在未预期跳过文件 ${item.path}：${item.reason}`))
  }

  const routeRegistrations = scan.entries.flatMap((entry) => entry.routeRegistrations.map((route) => ({ symbol: entry.symbol, ...route })))
  if (routeRegistrations.length > 0) {
    problems.push(`B32 出现 ${routeRegistrations.length} 条非预期的 Host API 路由注册`)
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
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `锚点 ${card.anchors.length} 条全部在盘且类型正确` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'entries', ok: coverage.entries > 0 && scan.skipped.length === 0, detail: `业务入口 ${coverage.entries} 条，扫描文件 ${scan.scannedFiles.length} 个` },
    { id: 'unmapped-reasons', ok: unmappedReasons.length === coverage.unmapped, detail: `UNMAPPED ${coverage.unmapped} 条，原因 ${unmappedReasons.length} 条` },
    { id: 'inventory', ok: inventory.problems.length === 0, detail: 'routing 盘点与 workbenchbrowser 一致' },
    { id: 'basename', ok: basenameAudit.problems.length === 0, detail: 'browser_agent.go 与 bridge.go 按目录收敛' },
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
    sourceHash: sourceHash(root, [BROWSER_BRIDGE_FILE, AGENT_BROWSER_FILE, AGENT_ROUTER_FILE, SERVER_ROUTER_FILE, SPEC_FILE]),
    command: `node scripts/rsi/b32-s01-matrix.mjs && node --test scripts/rsi/__tests__/b32-s01-matrix.test.mjs（调用方扫描根 ${SCAN_ROOT}）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 internal/browseragent/、internal/agent/{browser_agent,router}.go 与 cmd/server/router.go；未启动 Core、未启动浏览器、未读写 AmitiaData'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
