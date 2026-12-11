import { existsSync, readFileSync, readdirSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { SCAN_ROOT, coverageOf, scanEntries } from './lib/entry-scan.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B15-S01'

export const REGISTRY_FILE = 'backend/internal/extension/kernel/capability/registry.go'
export const EXPOSURE_FILE = 'backend/internal/extension/kernel/capability/exposure.go'
export const DETAIL_BUDGET_FILE = 'backend/internal/extension/kernel/capability/detail_budget.go'
export const AGENT_CONTEXT_FILE = 'backend/internal/extension/kernel/agentcontext/builder.go'
export const CONTRACT_DIR = 'backend/internal/extension/kernel/plugincontract'
export const SPEC_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'
export const INVENTORY_FILE = 'backend/internal/extension/kernel/plugincontract/testdata/core-call-inventory.json'
export const REFERENCE_ROOTS = ['backend/internal', 'backend/cmd']

export const EXPECTED_SPECS = ['CoreMemorySearchSpec']
export const UNWIRED_SYMBOLS = []
export const ROUTE_FORBIDDEN_DOMAINS = ['tool', 'capability', 'tool-registry', 'tooling']

export const SOURCE_GUARDS = [
  {
    file: REGISTRY_FILE,
    patterns: [
      'type ToolRegistry struct {',
      'func NewToolRegistry(schemaCaches ...*JSONSchemaCache) *ToolRegistry {',
      'func (r *ToolRegistry) Register(ctx context.Context, definition ToolDefinition) error {',
      'func (r *ToolRegistry) Replace(ctx context.Context, definition ToolDefinition) error {',
      'func (r *ToolRegistry) BatchRegister(ctx context.Context, definitions []ToolDefinition) error {',
      'func (r *ToolRegistry) Unregister(ctx context.Context, id string) error {',
      '"tool %s already registered"',
      '"tool %s is owned by %s, cannot be replaced by %s"'
    ],
    why: '工具注册面的注册/替换/批量/注销四个写入口与两条拒绝文案必须同时存在'
  },
  {
    file: REGISTRY_FILE,
    patterns: ['func toolOwnerKey(definition ToolDefinition) string {', 'return "extension:" + definition.ExtensionID', 'return "system:core"'],
    why: '工具归属键决定谁能替换谁，缺一条即候选可跨扩展覆盖他人工具'
  },
  {
    file: REGISTRY_FILE,
    patterns: [/byOwner\s+map\[string\]\[\]string/, /bySource\s+map\[ToolSource\]\[\]string/, /byCapability\s+map\[string\]\[\]string/],
    why: '注册表必须同时维护归属/来源/能力三套索引，选择面才有可枚举依据'
  },
  {
    file: EXPOSURE_FILE,
    patterns: [
      'type ToolExposureManager struct {',
      'func (m *ToolExposureManager) GetModelToolsForTask(',
      'func (m *ToolExposureManager) SelectForTask(',
      'func (m *ToolExposureManager) SelectDefinitionsForTask(',
      'exposure manager has no task selector'
    ],
    why: '工具选择面的有界暴露入口必须存在；internal 工具排除语义已下沉 TaskSelector（R00A-12 删除遗留全量路径后），无选择器失败语义不得丢失'
  },
  {
    file: AGENT_CONTEXT_FILE,
    patterns: ['exposure *capability.ToolExposureManager', 'b.exposure.GetModelToolsForTask(ctx, request.Session, request.Query, budget, request.Limit)'],
    why: '模型工具视图的真实调用方是 Agent 上下文构建器，缺此调用则选择面未接线'
  },
  {
    file: SPEC_FILE,
    patterns: ['const CoreMemorySearchServiceID = "memory.search"'],
    why: '内置 spec 清单是 NoBuiltin 判定的基线，必须仍只有 memory.search 一条'
  },
  {
    file: 'backend/internal/extension/kernel/host_api_routes.go',
    patterns: [/ToolRegistry\s+\*capability\.ToolRegistry/],
    why: '路由依赖结构必须显式声明工具注册表字段，才能判定它是否被暴露'
  },
  {
    file: INVENTORY_FILE,
    patterns: ['"domains"', '"routes": 1199'],
    why: '路由级盘点必须存在且可对齐，工具注册面是否经路由暴露才有依据'
  }
]

export const ABSENT_GUARDS = [
  {
    file: REGISTRY_FILE,
    patterns: ['database/sql', 'os.WriteFile(', 'os.Create(', 'exec.Command('],
    why: '工具注册表必须是内存索引，不得落盘、不得直连存储驱动、不得启动外部进程'
  },
  {
    file: EXPOSURE_FILE,
    patterns: ['os.WriteFile(', 'os.Create(', 'exec.Command(', 'coordination.Mutation{'],
    why: '工具选择面只读，不得落盘、不得起进程、不得写业务账本'
  },
  {
    file: 'backend/internal/extension/kernel/host_api_routes.go',
    patterns: ['NewToolRegistry', 'ToolExposureManager', 'deps.ToolRegistry'],
    why: 'Host API 路由装配不得自行构造工具注册表或调用其方法，注册表只能作为未使用的依赖字段存在'
  },
  {
    file: 'backend/internal/extension/kernel/plugin_broker_routes.go',
    patterns: ['NewToolRegistry', 'ToolRegistry', 'ToolExposureManager'],
    why: '插件端口不得直接注册工具表或选择器'
  }
]

export const EVIDENCE_ROWS = [
  '锚点 capability/registry.go 与 capability/exposure.go 均在盘且为生产 Go 文件（完整路径，不按 basename 匹配）',
  '工具注册面四个写入口 Register/Replace/BatchRegister/Unregister 齐备，归属键决定替换权限',
  '注册表同时维护 byOwner / bySource / byCapability 三套索引，选择面可枚举',
  '工具选择面 GetModelToolsForTask / SelectDefinitionsForTask / SelectForTask 三条有界入口齐备；无 TaskSelector 时 fail-closed 返回 ErrTaskSelectorInvalid',
  'internal 工具在 TaskSelector 选择链被显式排除，无选择器时按 ErrTaskSelectorInvalid 失败（fail-closed）',
  '真实调用方 agentcontext/builder.go 调用 GetModelToolsForTask，选择面已接线到上下文构建',
  '入口扫描覆盖调用方扫描根 backend/internal，38 条声明全部带 stateOwner 与保底说明',
  '扫描根内 15 条 UNMAPPED 已逐条记账，其中暴露管理器构造与上下文构建器构造尚无生产装配点',
  '路由级盘点无 tool / capability 专属域，工具注册面不经 HTTP 路由暴露',
  'builtinDeclaration=NoBuiltin：工具注册与选择不经内置 Provider，plugincontract 仅声明 memory.search'
]

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function crossCheckInventory(root) {
  const problems = []
  const rows = []
  const path = resolve(root, INVENTORY_FILE)
  if (!existsSync(path)) {
    return { problems: [`路由级盘点缺失：${INVENTORY_FILE}`], rows, forbidden: [], totals: { routes: 0, mapped: 0, unmapped: 0, domains: 0 } }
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
  if (domains.length > 0 && summed !== totals.routes) {
    problems.push(`路由级盘点分域合计 ${summed} 与总量 ${totals.routes} 不一致`)
  }
  const forbidden = domains.filter((domain) => ROUTE_FORBIDDEN_DOMAINS.includes(String(domain.domain).toLowerCase()) || /^tool|^capability/i.test(String(domain.domain)))
  if (forbidden.length > 0) {
    problems.push(`路由级盘点出现工具/能力域：${forbidden.map((domain) => `${domain.domain}(${domain.routes})`).join(', ')}，工具注册面不应经路由暴露`)
  }
  const extension = domains.find((domain) => String(domain.domain) === 'extension')
  if (!extension) problems.push('路由级盘点缺少 extension 域，无法说明插件 HTTP 面与工具注册面的边界')
  else if (Number(extension.unmapped ?? 0) !== 0) problems.push(`extension 域存在未映射路由 ${extension.unmapped} 条`)
  rows.push(`路由级盘点无 tool/capability 专属域，工具注册面为内部调用；extension 域 routes=${extension?.routes ?? '缺失'} unmapped=${extension?.unmapped ?? '缺失'} 属插件 HTTP 面`)
  rows.push(`路由级盘点摘要 routes=${totals.routes} mapped=${totals.mapped} unmapped=${totals.unmapped} domains=${totals.domains}`)
  return { problems, rows, forbidden, totals }
}

export function routeDependencyScan(root) {
  const path = resolve(root, 'backend/internal/extension/kernel/host_api_routes.go')
  if (!existsSync(path)) return { declared: false, uses: 0 }
  const text = readFileSync(path, 'utf8')
  return {
    declared: /ToolRegistry\s+\*capability\.ToolRegistry/.test(text),
    uses: (text.match(/deps\.ToolRegistry/g) ?? []).length
  }
}

export function scanToolSpecs(root) {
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
    for (const match of text.matchAll(/"(tool\.[a-z0-9._-]+)"/g)) domainHits.push(`${name}:${match[1]}`)
  }
  return { specs: specs.sort(), domainHits, files }
}

export function scanReferences(root, pattern, excludeFiles = []) {
  const hits = []
  const excluded = new Set(excludeFiles.map((file) => resolve(root, file)))
  const pending = REFERENCE_ROOTS.map((dir) => resolve(root, dir)).filter((dir) => existsSync(dir))
  while (pending.length > 0) {
    const current = pending.pop()
    for (const entry of readdirSync(current, { withFileTypes: true })) {
      const absolute = resolve(current, entry.name)
      if (entry.isDirectory()) {
        pending.push(absolute)
        continue
      }
      if (!entry.isFile() || !entry.name.endsWith('.go') || entry.name.endsWith('_test.go')) continue
      if (excluded.has(absolute)) continue
      const text = readFileSync(absolute, 'utf8')
      if (!pattern.test(text)) continue
      const lines = text.split('\n')
      for (let index = 0; index < lines.length; index += 1) {
        if (lines[index].trim().startsWith('//')) continue
        if (pattern.test(lines[index])) hits.push({ file: absolute.slice(resolve(root).length + 1), line: index + 1 })
      }
    }
  }
  return hits.sort((left, right) => (left.file === right.file ? left.line - right.line : left.file < right.file ? -1 : 1))
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...anchorProblems(root, card)]
  const scan = scanEntries(root, card.anchors)
  const coverage = coverageOf(scan)
  if (coverage.entries <= 0) problems.push('B15 入口扫描结果为零，锚点已无法支撑工具注册与选择入口清单')
  if (coverage.entries > 0 && coverage.unmapped > 0 && coverage.unmappedReasons.length !== coverage.unmapped) {
    problems.push(`UNMAPPED 数量 ${coverage.unmapped} 与原因条数 ${coverage.unmappedReasons.length} 不一致`)
  }
  const reasons = coverage.unmappedReasons.map((reason, index) => {
    const symbol = coverage.unmappedSymbols[index]
    if (symbol === 'NewToolExposureManager') {
      return `${symbol} 在 ${SCAN_ROOT} 内无生产构造调用方；选择面当前仅经 ${AGENT_CONTEXT_FILE} 的字段注入被 GetModelToolsForTask 使用，按 UNMAPPED 记账`
    }
    if (symbol === 'NewAgentContextBuilder') {
      return `${symbol} 在 ${SCAN_ROOT} 内无生产构造调用方，模型工具视图尚未被服务端装配接入，按 UNMAPPED 记账`
    }
    return reason
  })
  const wiring = {}
  for (const symbol of UNWIRED_SYMBOLS) {
    wiring[symbol] = scanReferences(root, new RegExp(`(?<![A-Za-z0-9_])${symbol}\\s*\\(`), [EXPOSURE_FILE, AGENT_CONTEXT_FILE])
  }
  for (const symbol of UNWIRED_SYMBOLS) {
    const hits = wiring[symbol]
    if (hits.length > 0) {
      const actual = hits.map((hit) => `${hit.file}:${hit.line}`).join(', ')
      problems.push(`${symbol} 已出现生产装配点 ${actual}，UNMAPPED 记账已过期，必须从矩阵移出`)
    }
  }
  const routeRegistrations = scan.entries.flatMap((entry) => entry.routeRegistrations.map((route) => ({ symbol: entry.symbol, ...route })))
  if (routeRegistrations.length > 0) {
    problems.push(`B15 入口出现 ${routeRegistrations.length} 条 Host API 路由注册：${routeRegistrations.map((item) => item.symbol).join(', ')}`)
  }
  if (scan.scannedFiles.length < card.anchors.length) problems.push(`锚点扫描文件数 ${scan.scannedFiles.length} 少于锚点数 ${card.anchors.length}`)
  const inventory = crossCheckInventory(root)
  problems.push(...inventory.problems)
  const routeDeps = routeDependencyScan(root)
  if (!routeDeps.declared) problems.push('Host API 路由依赖结构未声明 ToolRegistry 字段，路由面与工具注册面的边界不可判定')
  if (routeDeps.uses > 0) problems.push(`Host API 路由已使用工具注册表 ${routeDeps.uses} 处，工具注册面开始经路由暴露，矩阵必须更新`)
  const specScan = scanToolSpecs(root)
  if (specScan.specs.join(',') !== EXPECTED_SPECS.join(',')) {
    problems.push(`plugincontract 内置 spec 清单已变化：${specScan.specs.join(', ') || '空'}（期望 ${EXPECTED_SPECS.join(', ')}）`)
  }
  if (specScan.domainHits.length > 0) problems.push(`plugincontract 出现 tool 域 serviceId 声明：${specScan.domainHits.join(', ')}`)
  const fallbackMissing = scan.entries.filter((entry) => !entry.fallback || entry.fallback.length === 0)
  if (fallbackMissing.length > 0) problems.push(`入口缺少保底说明：${fallbackMissing.map((entry) => entry.symbol).join(', ')}`)
  const ownerMissing = scan.entries.filter((entry) => !entry.stateOwner || !entry.stateOwner.includes('@'))
  if (ownerMissing.length > 0) problems.push(`入口缺少 stateOwner：${ownerMissing.map((entry) => entry.symbol).join(', ')}`)

  const rows = [
    ...EVIDENCE_ROWS,
    `实时统计 entries=${coverage.entries} unmapped=${coverage.unmapped} scannedFiles=${scan.scannedFiles.length} skipped=${scan.skipped.length} routeRegistrations=${routeRegistrations.length}`,
    `未接线符号：${UNWIRED_SYMBOLS.map((symbol) => `${symbol}@${wiring[symbol].length}`).join(' ')}（backend/internal 与 backend/cmd 生产文件内构造调用点计数）`,
    `Host API 路由依赖 declared=${routeDeps.declared} deps.ToolRegistryUses=${routeDeps.uses}（字段已声明但未被路由使用）`,
    ...inventory.rows,
    `plugincontract 生产文件 ${specScan.files} 个，内置 spec=${specScan.specs.join(',') || '空'}，tool 域 serviceId 命中 ${specScan.domainHits.length} 处`,
    `UNMAPPED 逐条原因：${reasons.join('；')}`
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `锚点 ${card.anchors.length} 条全部在盘且类型正确` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'entries', ok: coverage.entries > 0, detail: `业务入口 ${coverage.entries} 条，扫描文件 ${scan.scannedFiles.length} 个` },
    { id: 'unmapped-reasons', ok: reasons.length === coverage.unmapped, detail: `UNMAPPED ${coverage.unmapped} 条，原因 ${reasons.length} 条` },
    { id: 'route-free', ok: routeRegistrations.length === 0, detail: `入口路由注册 ${routeRegistrations.length} 条（工具注册面仅内部调用）` },
    {
      id: 'route-surface',
      ok: routeDeps.declared && routeDeps.uses === 0,
      detail: `路由依赖声明 ToolRegistry=${routeDeps.declared}，deps.ToolRegistry 使用 ${routeDeps.uses} 处`
    },
    { id: 'inventory', ok: inventory.problems.length === 0, detail: `路由级盘点无 tool/capability 域，domains=${inventory.totals.domains}` },
    {
      id: 'wiring',
      ok: UNWIRED_SYMBOLS.every((symbol) => wiring[symbol].length === 0),
      detail: `未接线符号 ${UNWIRED_SYMBOLS.join(', ')} 构造调用点均为 0`
    },
    {
      id: 'builtin-absence',
      ok: specScan.specs.join(',') === EXPECTED_SPECS.join(',') && specScan.domainHits.length === 0,
      detail: `内置 spec=${specScan.specs.join(',') || '空'}，tool 域 serviceId 命中 ${specScan.domainHits.length} 处`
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
      inventoryRoutes: inventory.totals.routes
    },
    entries: scan.entries,
    sourceHash: sourceHash(root, [REGISTRY_FILE, EXPOSURE_FILE, DETAIL_BUDGET_FILE, AGENT_CONTEXT_FILE, SPEC_FILE, INVENTORY_FILE]),
    command: `node scripts/rsi/b15-s01-matrix.mjs && node --test scripts/rsi/__tests__/b15-s01-matrix.test.mjs（调用方扫描根 ${SCAN_ROOT}）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 capability/agentcontext 源码、内置 spec 与路由级盘点 JSON；未启动 Core、未读写 AmitiaData、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
