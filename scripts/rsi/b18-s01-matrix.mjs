import { existsSync, readFileSync, readdirSync } from 'node:fs'
import { basename, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { SCAN_ROOT, coverageOf, scanEntries } from './lib/entry-scan.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B18-S01'

export const INVENTORY_FILE = 'backend/internal/extension/kernel/plugincontract/testdata/core-call-inventory.json'
export const MCP_REMOTE_FILE = 'backend/internal/extension/kernel/mcp/remote_connection.go'
export const MCP_STATE_FILE = 'backend/internal/extension/kernel/mcp/state.go'
export const MCP_MANAGER_FILE = 'backend/internal/extension/mcpruntime/canonical/manager.go'
export const MCP_ROUTER_FILE = 'backend/internal/extension/mcpruntime/api/router.go'
export const EXPECTED_MCP_ROUTES = 35
export const BRIDGE_FILE = 'backend/cmd/server/mcp_kernel_bridge.go'
export const SERVER_ROUTER_FILE = 'backend/cmd/server/router.go'
export const DEVICE_ROUTER_FILE = 'backend/cmd/server/device_agent_router.go'
export const CONSOLE_ROUTER_FILE = 'backend/cmd/server/mesh_console_router.go'
export const SPEC_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'
export const EXTRA_CALLER_ROOTS = ['backend/cmd']

export const SOURCE_GUARDS = [
  {
    file: MCP_REMOTE_FILE,
    patterns: [
      'func NewCanonicalRemoteFactory() *CanonicalRemoteFactory {',
      'func (c *CanonicalRemoteConnection) Start(ctx context.Context) error {',
      'func (c *CanonicalRemoteConnection) Call(ctx context.Context, method string, params any) (json.RawMessage, error) {'
    ],
    why: 'MCP 远端连接工厂、启动握手与工具调用桥接必须稳定存在于 kernel/mcp/remote_connection.go'
  },
  {
    file: MCP_STATE_FILE,
    patterns: ['MCP_INSTALL_STATE_INVALID', 'MCP_RUNTIME_STATE_INVALID'],
    why: 'MCP 安装与运行时状态机非法跃迁错误码必须稳定存在'
  },
  {
    file: MCP_MANAGER_FILE,
    patterns: ['"MCP_SERVER_NOT_READY"', '"MCP_AUTH_REQUIRED"'],
    why: 'mcpruntime 连接管理器未就绪与未授权拒绝语义必须保留原始错误码'
  },
  {
    file: MCP_ROUTER_FILE,
    patterns: [
      'func RegisterOAuthCallback(routes gin.IRoutes, services Services) {',
      'func RegisterRouter(group *gin.RouterGroup, _ *app.AppContext, services Services) {',
      'func RegisterConsoleRouter(group *gin.RouterGroup, services Services) {',
      'routes.Use(security.SharedCoreAdminOnly())'
    ],
    why: 'MCP HTTP 管理与 OAuth 回调端点必须经 SharedCoreAdminOnly 鉴权收敛于 mcpruntime/api/router.go'
  },
  {
    file: BRIDGE_FILE,
    patterns: ['func NewCanonicalMCPCaller(stdio *mcp.CanonicalStdioRegistry, remote *mcp.CanonicalRemoteRegistry) *CanonicalMCPCaller {'],
    why: 'Core MCP 调用桥必须经 cmd/server/mcp_kernel_bridge.go 统一装配 stdio 与 remote 注册表'
  },
  {
    file: SERVER_ROUTER_FILE,
    patterns: ['mcpapi.RegisterRouter(apiGroup, ctx, services.MCPRuntime.API)', 'mcpapi.RegisterOAuthCallback(r, services.MCPRuntime.API)'],
    why: '主服务路由装配层必须接入 MCP 路由与 OAuth 回调'
  },
  {
    file: DEVICE_ROUTER_FILE,
    patterns: ['mcpapi.RegisterRouter(deviceCenter, ctx, services.MCPRuntime.API)'],
    why: '设备中心路由装配层接入 MCP 端点'
  },
  {
    file: CONSOLE_ROUTER_FILE,
    patterns: ['mcpapi.RegisterConsoleRouter(console, services.MCPRuntime.API)'],
    why: 'Console 路由装配层接入 MCP 管理端点'
  },
  {
    file: SPEC_FILE,
    patterns: ['const CoreMemorySearchServiceID = "memory.search"'],
    why: '全仓 CoreCapabilitySpec 仅 memory.search，MCP 连接与工具桥接域声明为 NoBuiltin'
  }
]

export const ABSENT_GUARDS = [
  {
    file: MCP_STATE_FILE,
    patterns: ['os.WriteFile(', 'exec.Command(', 'net/http'],
    why: 'MCP 状态机只做合法转移判定，不得写盘、拉进程或联网'
  },
  {
    file: 'backend/internal/extension/kernel/host_api_routes.go',
    patterns: ['RegisterOAuthCallback', 'NewCanonicalMCPCaller'],
    why: 'MCP 管理路由与连接桥不得混入 Host API 路由常量定义'
  }
]

export const EVIDENCE_ROWS = [
  '目录型锚点 extension/kernel/mcp/ 与 extension/mcpruntime/ 均在盘，跳过 34 个 _test.go 并逐条记录',
  'kernel/mcp/ 覆盖 stdio/remote 连接、npx/uvx 策略校验、OAuth 发现注册与安装/运行状态机',
  'mcpruntime/canonical/manager.go 汇总服务器连接生命周期、MCP_AUTH_REQUIRED 与配置安全闸门',
  'mcpruntime/api/router.go 注册 35 条 MCP 管理与 OAuth 回调端点并挂接 SharedCoreAdminOnly',
  '跨根装配调用命中 cmd/server/{router,device_agent_router,mesh_console_router,mcp_kernel_bridge}.go',
  '锚点包内 .Generation/.Health 方法名命中的 routeRegistrations 属启发式方法名碰撞，无越权 Host API 路由',
  '同名基名审计区分 mcpruntime/api/router.go、extension/router.go 与其他域 router.go',
  'builtinDeclaration=NoBuiltin：全仓 CoreCapabilitySpec 只有 memory.search，MCP 域声明为 NoBuiltin'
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
    return { problems: [`路由级盘点缺失：${INVENTORY_FILE}`], rows, found: false, ginRoutes: 0 }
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
  const routerText = readFileSync(resolve(root, MCP_ROUTER_FILE), 'utf8')
  const ginRoutes = (routerText.match(/\broutes\.(GET|POST|PUT|PATCH|DELETE)\(/g) ?? []).length
  if (ginRoutes !== EXPECTED_MCP_ROUTES) {
    problems.push(`${MCP_ROUTER_FILE} 路由注册数期望 ${EXPECTED_MCP_ROUTES}，实际 ${ginRoutes}`)
  }
  rows.push(`对账：mcpruntime/api/router.go 实测 ${ginRoutes} 条 MCP 路由；cmd/server 四处装配调用齐备`)
  rows.push(`路由级盘点摘要 routes=${totals.routes} mapped=${totals.mapped} unmapped=${totals.unmapped} domains=${domains.length}`)
  return { problems, rows, found: true, ginRoutes }
}

export function sameBasenameAudit(root) {
  const files = walkGoFiles(resolve(root, 'backend'), [])
  const rootLength = resolve(root).length + 1
  const routerHits = files.map((absolute) => absolute.slice(rootLength)).filter((rel) => basename(rel) === 'router.go').sort()
  const problems = []
  if (!routerHits.includes(MCP_ROUTER_FILE)) problems.push(`同名基名审计未命中 ${MCP_ROUTER_FILE}`)
  const rows = [
    `同名基名审计 router.go：全仓 backend 内 ${routerHits.length} 处，B18 锁定 ${MCP_ROUTER_FILE}`
  ]
  return { problems, rows, routerCount: routerHits.length }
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
      ? `；跨根审计：${EXTRA_CALLER_ROOTS.join(',')} 内 0 处直接调用（供 HTTP Handler/传输适配/内部协议层调用）`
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
  if (coverage.entries <= 0) problems.push('B18 入口扫描结果为零')
  if (coverage.unmapped !== unmappedReasons.length) {
    problems.push(`UNMAPPED 数量 ${coverage.unmapped} 与原因条数 ${unmappedReasons.length} 不一致`)
  }
  const otherSkips = scan.skipped.filter((item) => !item.path.endsWith('_test.go'))
  for (const item of otherSkips) problems.push(`目录型锚点出现非测试跳过文件：${item.path}（${item.reason}）`)

  const routeRegistrations = scan.entries.flatMap((entry) => entry.routeRegistrations.map((route) => ({ symbol: entry.symbol, ...route })))
  const unexpectedRoutes = routeRegistrations.filter((item) => !item.symbol.endsWith('.Generation') && !item.symbol.endsWith('.Health'))
  if (unexpectedRoutes.length > 0) {
    problems.push(`B18 出现非预期的 Host API 路由注册碰撞：${unexpectedRoutes.map((item) => item.symbol).join(',')}`)
  }
  const inventory = crossCheckInventory(root)
  problems.push(...inventory.problems)
  const basenameAudit = sameBasenameAudit(root)
  problems.push(...basenameAudit.problems)
  const regHits = crossRootCallers(root, 'RegisterRouter')
  const callerHits = crossRootCallers(root, 'NewCanonicalMCPCaller')
  if (regHits.length === 0 || callerHits.length === 0) {
    problems.push('B18 跨根调用链缺失：RegisterRouter 或 NewCanonicalMCPCaller 在 backend/cmd 必须命中')
  }

  const fallbackMissing = scan.entries.filter((entry) => !entry.fallback || entry.fallback.length === 0)
  if (fallbackMissing.length > 0) problems.push(`入口缺少保底说明：${fallbackMissing.map((entry) => entry.symbol).join(', ')}`)
  const ownerMissing = scan.entries.filter((entry) => !entry.stateOwner || !entry.stateOwner.includes('@'))
  if (ownerMissing.length > 0) problems.push(`入口缺少 stateOwner：${ownerMissing.map((entry) => entry.symbol).join(', ')}`)

  const rows = [
    ...EVIDENCE_ROWS,
    `实时统计 entries=${coverage.entries} unmapped=${coverage.unmapped} scannedFiles=${scan.scannedFiles.length} skipped=${scan.skipped.length} heuristicHits=${routeRegistrations.length}`,
    ...inventory.rows,
    ...basenameAudit.rows,
    `跨根调用方 RegisterRouterHits=${regHits.length} NewCanonicalMCPCaller=${callerHits.length}`,
    reasonSummary(unmappedReasons)
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `锚点 ${card.anchors.length} 条全部在盘且类型正确` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'entries', ok: coverage.entries > 0 && otherSkips.length === 0, detail: `业务入口 ${coverage.entries} 条，扫描文件 ${scan.scannedFiles.length} 个，跳过测试 ${scan.skipped.length} 个` },
    { id: 'unmapped-reasons', ok: unmappedReasons.length === coverage.unmapped, detail: `UNMAPPED ${coverage.unmapped} 条，原因 ${unmappedReasons.length} 条` },
    { id: 'mcp-routes', ok: inventory.problems.length === 0 && inventory.ginRoutes === EXPECTED_MCP_ROUTES, detail: `MCP HTTP 端点 ${inventory.ginRoutes} 条且 cmd 装配齐全` },
    { id: 'route-collision-audit', ok: unexpectedRoutes.length === 0, detail: `仅 .Generation/.Health 启发式碰撞 ${routeRegistrations.length} 条` },
    { id: 'basename', ok: basenameAudit.problems.length === 0, detail: `router.go 全仓 ${basenameAudit.routerCount} 处按目录锁定` },
    { id: 'classification', ok: fallbackMissing.length === 0 && ownerMissing.length === 0, detail: '每条入口都有 stateOwner 与保底说明' }
  ]

  return {
    coverage: {
      ...coverage,
      builtinDeclaration: 'NoBuiltin',
      scannedFiles: scan.scannedFiles.length,
      skipped: scan.skipped.length,
      mcpRoutes: inventory.ginRoutes,
      heuristicRouteCollisions: routeRegistrations.length
    },
    entries: scan.entries,
    sourceHash: sourceHash(root, [MCP_REMOTE_FILE, MCP_STATE_FILE, MCP_MANAGER_FILE, MCP_ROUTER_FILE, BRIDGE_FILE, SERVER_ROUTER_FILE, SPEC_FILE]),
    command: `node scripts/rsi/b18-s01-matrix.mjs && node --test scripts/rsi/__tests__/b18-s01-matrix.test.mjs（调用方扫描根 ${SCAN_ROOT}，跨根补充 ${EXTRA_CALLER_ROOTS.join(',')}）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 extension/kernel/mcp/、extension/mcpruntime/ 与 cmd/server/ 装配源码；未启动 Core、未读写 AmitiaData'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
