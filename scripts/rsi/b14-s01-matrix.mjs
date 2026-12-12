import { existsSync, readFileSync, readdirSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { SCAN_ROOT, coverageOf, scanEntries } from './lib/entry-scan.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B14-S01'

export const ROUTER_FILE = 'backend/internal/agent/router.go'
export const SERVICE_FILE = 'backend/internal/agent/service.go'
export const ANDROID_RUNNER_FILE = 'backend/internal/agent/android_ui_agent.go'
export const BROWSER_RUNNER_FILE = 'backend/internal/agent/browser_agent.go'
export const CMD_ROUTER_FILE = 'backend/cmd/server/router.go'
export const CONTRACT_DIR = 'backend/internal/extension/kernel/plugincontract'
export const SPEC_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'
export const INVENTORY_FILE = 'backend/internal/extension/kernel/plugincontract/testdata/core-call-inventory.json'

export const EXPECTED_DOMAINS = ['agent-access', 'agentplatform', 'agentrun']
export const EXPECTED_DOMAIN_ROUTES = 23
export const EXTERNAL_ENTRY = 'RegisterAgentRuntimeRunners'
export const EXPECTED_SPECS = ['CoreMemorySearchSpec']
export const EXPECTED_EXTERNAL_CALLER_LINES = [722]

export const SOURCE_GUARDS = [
  {
    file: ROUTER_FILE,
    patterns: [
      'func RegisterAgentRuntimeRunners(ctx *app.AppContext, toolFacade *extensionkernel.ToolFacade) {',
      'svc := NewService(ctx, toolFacade)',
      'if runner, ok := svc.(androiduiagent.Runner); ok {',
      'androiduiagent.SetRunner(runner)',
      'if runner, ok := svc.(browseragent.Runner); ok {',
      'browseragent.SetRunner(runner)'
    ],
    why: 'Agent 运行时的唯一装配入口必须把同一个 Service 注入 Android UI 与浏览器两条运行时'
  },
  {
    file: SERVICE_FILE,
    patterns: [
      'type Service interface {',
      'androiduiagent.Runner',
      'browseragent.Runner',
      'func NewService(ctx *app.AppContext, facade *extensionkernel.ToolFacade) Service {',
      'func (s *service) getActiveModel() map[string]string {',
      'func (s *service) callLLM(ctx context.Context, cfg map[string]string, messages []map[string]interface{}) (string, int, error) {',
      'func (s *service) callOllamaLLM(ctx context.Context, cfg map[string]string, messages []map[string]interface{}) (string, int, error) {'
    ],
    why: '路由的落点是 Service 接口与模型调用入口，接口收窄或调用入口消失都意味着路由改道'
  },
  {
    file: ANDROID_RUNNER_FILE,
    patterns: ['func (s *service) RunAndroidUIAgent(ctx context.Context, execCtx tool.ToolExecutionContext, req androiduiagent.Request) (androiduiagent.Result, error) {'],
    why: 'Android UI 运行时的真实执行入口必须落在同一 receiver 上，否则注入的 runner 是空壳'
  },
  {
    file: BROWSER_RUNNER_FILE,
    patterns: ['func (s *service) RunBrowserAgent(ctx context.Context, execCtx tool.ToolExecutionContext, req browseragent.Request) (browseragent.Result, error) {'],
    why: '浏览器运行时的真实执行入口必须落在同一 receiver 上，否则注入的 runner 是空壳'
  },
  {
    file: CMD_ROUTER_FILE,
    patterns: [
      'agent.RegisterAgentRuntimeRunners(ctx, agentToolFacade)',
      'agentplatform.RegisterRoutes(apiGroup, services.AgentPlatform, spaceID, agentPlatformOwnerID)',
      'agentrun.RegisterRoutes(apiGroup, services.AgentRuns, spaceID)'
    ],
    why: '装配入口与两个 Agent 域路由装配必须同时存在于服务端装配处，缺一即无法由外部触达'
  },
  {
    file: SPEC_FILE,
    patterns: ['const CoreMemorySearchServiceID = "memory.search"'],
    why: '内置 spec 清单是 NoBuiltin 判定的基线，必须仍只有 memory.search 一条'
  },
  {
    file: INVENTORY_FILE,
    patterns: ['"domains"', '"routes": 1199'],
    why: '路由级盘点必须存在且可对齐，agent 三域对账才有依据'
  }
]

export const ABSENT_GUARDS = [
  {
    file: ROUTER_FILE,
    patterns: ['host_api', 'gin.', 'http.HandleFunc', 'c.JSON'],
    why: 'Agent 运行时装配不得自行注册 HTTP 路由，路由暴露统一由服务端装配负责'
  },
  {
    file: SERVICE_FILE,
    patterns: ['os.WriteFile(', 'os.Create(', 'database/sql'],
    why: 'Agent 服务只做运行时装配与模型调用，不得落盘或直连存储驱动'
  },
  {
    file: 'backend/internal/extension/kernel/host_api_routes.go',
    patterns: ['RegisterAgentRuntimeRunners', 'RunAndroidUIAgent', 'RunBrowserAgent'],
    why: 'Agent 运行时入口不得出现在 Host API 路由表里'
  },
  {
    file: 'backend/internal/extension/kernel/plugin_broker_routes.go',
    patterns: ['RegisterAgentRuntimeRunners', 'RunAndroidUIAgent', 'RunBrowserAgent'],
    why: '插件端口不得直接注册 Agent 运行时入口'
  }
]

export const EVIDENCE_ROWS = [
  '锚点 agent/router.go 与 agent/service.go 均在盘且为生产 Go 文件（全程使用完整路径，不按 basename 匹配）',
  '装配入口 agent.RegisterAgentRuntimeRunners 是唯一把 Service 注入 Android UI 与浏览器运行时的位置',
  'Service 接口同时嵌入 androiduiagent.Runner 与 browseragent.Runner，两条运行时共用同一实现',
  '两条运行时的真实执行方法 RunAndroidUIAgent / RunBrowserAgent 均在 (*service) 上实现',
  '模型调用入口 getActiveModel / callLLM / callOllamaLLM 是路由落点，均按 HTTP 直连且不落盘',
  '入口扫描覆盖调用方扫描根 backend/internal，8 条声明全部带 stateOwner 与保底说明',
  '扫描根不含 backend/cmd，装配入口在册内无调用方，已按 UNMAPPED 记账并点名真实调用点',
  'agent 三域在路由级盘点中共 23 条路由，mapped=23、unmapped=0，与内部调用面互补',
  'plugincontract 内置 spec 仍只有 memory.search 一条，agent 域无任何 CoreCapabilitySpec',
  'builtinDeclaration=NoBuiltin：Agent 路由不经内置 Provider，装配失败原样透传不回退'
]

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function crossCheckInventory(root) {
  const problems = []
  const rows = []
  const path = resolve(root, INVENTORY_FILE)
  if (!existsSync(path)) {
    return { problems: [`路由级盘点缺失：${INVENTORY_FILE}`], rows, domains: [], totals: { routes: 0, mapped: 0, unmapped: 0 } }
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
  const summed = domains.reduce((sum, domain) => sum + Number(domain.routes ?? 0), 0)
  if (domains.length > 0 && summed !== totals.routes) {
    problems.push(`路由级盘点分域合计 ${summed} 与总量 ${totals.routes} 不一致`)
  }
  for (const domain of domains) {
    if (Number(domain.routes ?? 0) !== Number(domain.mapped ?? 0) + Number(domain.unmapped ?? 0)) {
      problems.push(`路由级盘点域 ${domain.domain} 自身不自洽：${domain.routes} != ${domain.mapped}+${domain.unmapped}`)
    }
  }
  const matched = domains.filter((domain) => EXPECTED_DOMAINS.includes(String(domain.domain)))
  const missing = EXPECTED_DOMAINS.filter((id) => !matched.some((domain) => String(domain.domain) === id))
  if (missing.length > 0) problems.push(`路由级盘点缺少 agent 域：${missing.join(', ')}`)
  for (const domain of matched) {
    if (Number(domain.routes ?? 0) <= 0) problems.push(`路由级盘点域 ${domain.domain} 的 routes 必须大于 0`)
    if (Number(domain.unmapped ?? 0) !== 0) problems.push(`路由级盘点域 ${domain.domain} 存在未映射路由 ${domain.unmapped} 条`)
  }
  const matchedSum = matched.reduce((sum, domain) => sum + Number(domain.routes ?? 0), 0)
  if (missing.length === 0 && matchedSum !== EXPECTED_DOMAIN_ROUTES) {
    problems.push(`agent 三域路由合计 ${matchedSum} 与登记值 ${EXPECTED_DOMAIN_ROUTES} 不一致`)
  }
  const stray = domains.filter((domain) => /^agent/i.test(String(domain.domain)) && !EXPECTED_DOMAINS.includes(String(domain.domain)))
  if (stray.length > 0) problems.push(`路由级盘点出现未登记的 agent 域：${stray.map((domain) => domain.domain).join(', ')}`)
  rows.push(
    `路由级盘点 agent 三域：${matched
      .map((domain) => `${domain.domain}=routes:${domain.routes}/mapped:${domain.mapped}/unmapped:${domain.unmapped}`)
      .join(' ')}`
  )
  rows.push(`路由级盘点摘要 routes=${totals.routes} mapped=${totals.mapped} unmapped=${totals.unmapped} domains=${domains.length}`)
  return { problems, rows, domains: matched, totals }
}

export function scanCoreSpecs(root) {
  const dir = resolve(root, CONTRACT_DIR)
  const specs = []
  const domainHits = []
  if (!existsSync(dir)) return { specs, domainHits, files: 0 }
  let files = 0
  for (const name of readdirSync(dir)) {
    if (!name.endsWith('.go') || name.endsWith('_test.go')) continue
    files += 1
    const text = readFileSync(resolve(dir, name), 'utf8')
    for (const match of text.matchAll(/func (Core[A-Za-z0-9]*Spec)\(\) CoreCapabilitySpec/g)) specs.push(match[1])
    for (const match of text.matchAll(/"(agent\.[a-z0-9._-]+)"/g)) domainHits.push(`${name}:${match[1]}`)
  }
  return { specs: specs.sort(), domainHits, files }
}

export function externalCallers(root) {
  const path = resolve(root, CMD_ROUTER_FILE)
  if (!existsSync(path)) return []
  const hits = []
  const lines = readFileSync(path, 'utf8').split('\n')
  for (let index = 0; index < lines.length; index += 1) {
    if (lines[index].trim().startsWith('//')) continue
    if (/\bagent\.RegisterAgentRuntimeRunners\s*\(/.test(lines[index])) hits.push(index + 1)
  }
  return hits
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...anchorProblems(root, card)]
  const scan = scanEntries(root, card.anchors)
  const coverage = coverageOf(scan)
  if (coverage.entries <= 0) problems.push('B14 入口扫描结果为零，锚点已无法支撑 Agent 路由入口清单')
  if (coverage.entries > 0 && coverage.unmapped > 0 && coverage.unmappedReasons.length !== coverage.unmapped) {
    problems.push(`UNMAPPED 数量 ${coverage.unmapped} 与原因条数 ${coverage.unmappedReasons.length} 不一致`)
  }
  const callers = externalCallers(root)
  if (callers.length === 0) problems.push(`装配入口在 ${CMD_ROUTER_FILE} 中找不到真实调用点，Agent 路由不可达`)
  if (callers.length > 1) problems.push(`装配入口在 ${CMD_ROUTER_FILE} 中出现 ${callers.length} 次调用，路由装配应唯一`)
  if (callers.length === 1 && callers[0] !== EXPECTED_EXTERNAL_CALLER_LINES[0]) {
    problems.push(`装配入口真实调用点已漂移：期望 ${EXPECTED_EXTERNAL_CALLER_LINES[0]}，实际 ${callers[0]}`)
  }
  const reasons = coverage.unmappedReasons.map((reason, index) => {
    const symbol = coverage.unmappedSymbols[index]
    if (symbol === EXTERNAL_ENTRY && callers.length > 0) {
      return `${symbol} 在 ${SCAN_ROOT} 内无调用方；唯一生产调用点在 ${CMD_ROUTER_FILE}:${callers[0]}（扫描根之外），按 UNMAPPED 记账，不宣称已覆盖`
    }
    return reason
  })
  const routeRegistrations = scan.entries.flatMap((entry) => entry.routeRegistrations.map((route) => ({ symbol: entry.symbol, ...route })))
  if (routeRegistrations.length > 0) {
    problems.push(`B14 入口出现 ${routeRegistrations.length} 条 Host API 路由注册：${routeRegistrations.map((item) => item.symbol).join(', ')}`)
  }
  if (scan.scannedFiles.length < card.anchors.length) problems.push(`锚点扫描文件数 ${scan.scannedFiles.length} 少于锚点数 ${card.anchors.length}`)
  const inventory = crossCheckInventory(root)
  problems.push(...inventory.problems)
  const specScan = scanCoreSpecs(root)
  if (specScan.specs.join(',') !== EXPECTED_SPECS.join(',')) {
    problems.push(`plugincontract 内置 spec 清单已变化：${specScan.specs.join(', ') || '空'}（期望 ${EXPECTED_SPECS.join(', ')}）`)
  }
  if (specScan.domainHits.length > 0) problems.push(`plugincontract 出现 agent 域 serviceId 声明：${specScan.domainHits.join(', ')}`)
  const fallbackMissing = scan.entries.filter((entry) => !entry.fallback || entry.fallback.length === 0)
  if (fallbackMissing.length > 0) problems.push(`入口缺少保底说明：${fallbackMissing.map((entry) => entry.symbol).join(', ')}`)
  const ownerMissing = scan.entries.filter((entry) => !entry.stateOwner || !entry.stateOwner.includes('@'))
  if (ownerMissing.length > 0) problems.push(`入口缺少 stateOwner：${ownerMissing.map((entry) => entry.symbol).join(', ')}`)

  const rows = [
    ...EVIDENCE_ROWS,
    `实时统计 entries=${coverage.entries} unmapped=${coverage.unmapped} scannedFiles=${scan.scannedFiles.length} skipped=${scan.skipped.length} routeRegistrations=${routeRegistrations.length}`,
    `装配入口外部调用点 ${CMD_ROUTER_FILE}:${callers.join(',') || '缺失'} 共 ${callers.length} 处`,
    ...inventory.rows,
    `plugincontract 生产文件 ${specScan.files} 个，内置 spec=${specScan.specs.join(',') || '空'}，agent 域 serviceId 命中 ${specScan.domainHits.length} 处`,
    `UNMAPPED 逐条原因：${reasons.join('；')}`
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `锚点 ${card.anchors.length} 条全部在盘且类型正确` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'entries', ok: coverage.entries > 0, detail: `业务入口 ${coverage.entries} 条，扫描文件 ${scan.scannedFiles.length} 个` },
    { id: 'unmapped-reasons', ok: reasons.length === coverage.unmapped, detail: `UNMAPPED ${coverage.unmapped} 条，原因 ${reasons.length} 条` },
    { id: 'route-free', ok: routeRegistrations.length === 0, detail: `入口路由注册 ${routeRegistrations.length} 条（Agent 路由经服务端装配暴露）` },
    { id: 'external-caller', ok: callers.length === 1, detail: `装配入口真实调用点 ${CMD_ROUTER_FILE}:${callers[0] ?? '缺失'}` },
    { id: 'inventory', ok: inventory.problems.length === 0, detail: `agent 三域路由合计 ${EXPECTED_DOMAIN_ROUTES}，unmapped=0` },
    {
      id: 'builtin-absence',
      ok: specScan.specs.join(',') === EXPECTED_SPECS.join(',') && specScan.domainHits.length === 0,
      detail: `内置 spec=${specScan.specs.join(',') || '空'}，agent 域 serviceId 命中 ${specScan.domainHits.length} 处`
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
      externalCallers: callers.length,
      inventoryRoutes: inventory.totals.routes
    },
    entries: scan.entries,
    sourceHash: sourceHash(root, [ROUTER_FILE, SERVICE_FILE, ANDROID_RUNNER_FILE, BROWSER_RUNNER_FILE, CMD_ROUTER_FILE, SPEC_FILE, INVENTORY_FILE]),
    command: `node scripts/rsi/b14-s01-matrix.mjs && node --test scripts/rsi/__tests__/b14-s01-matrix.test.mjs（调用方扫描根 ${SCAN_ROOT}）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 backend/internal 与 backend/cmd 源码、内置 spec 与路由级盘点 JSON；未启动 Core、未读写 AmitiaData、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
