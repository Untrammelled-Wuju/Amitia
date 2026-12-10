import { existsSync, readFileSync } from 'node:fs'
import { basename, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { SCAN_ROOT, coverageOf, scanEntries } from './lib/entry-scan.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B22-S01'

export const INVENTORY_FILE = 'backend/internal/extension/kernel/plugincontract/testdata/core-call-inventory.json'
export const INVENTORY_DOMAIN = 'extension'
export const EXPECTED_DOMAIN_ROUTES = 468

export const ROUTE_FILE = 'backend/internal/extension/kernel/host_api_routes.go'
export const ROUTE_PATTERNS = [
  { pattern: 'host_api.MethodEventSubscribe', label: 'host.event.subscribe' },
  { pattern: 'host_api.MethodEventUnsubscribe', label: 'host.event.unsubscribe' }
]

export const DISPATCHER_FILE = 'backend/internal/extension/kernel/event/event_dispatcher.go'
export const SUBSCRIPTION_FILE = 'backend/internal/extension/kernel/event/event_subscription.go'
export const REGISTRY_FILE = 'backend/internal/extension/kernel/event/event_subscription_registry.go'

export const SOURCE_GUARDS = [
  {
    file: DISPATCHER_FILE,
    patterns: [
      'type DeliveryPlanner struct {',
      'func (p *DeliveryPlanner) PlanDeliveries(ctx context.Context, record OutboxRecord) error',
      'if len(subs) == 0 {'
    ],
    why: '事件派发第一段是 outbox→投递计划，无订阅者时必须显式收尾而不是静默丢事件'
  },
  {
    file: DISPATCHER_FILE,
    patterns: [
      'func (d *Dispatcher) executeDelivery(ctx context.Context, delivery Delivery)',
      'if !sub.Effective.IsActive() {',
      'if delivery.TargetGeneration != 0 && sub.Definition.Generation != delivery.TargetGeneration {'
    ],
    why: '投递执行必须自行复核有效态与代际，关闭态与过期代际都不得执行'
  },
  {
    file: DISPATCHER_FILE,
    patterns: ['delivery.Fail(code, err.Error(), sub.Definition.RetryPolicy)', 'dlRecord := NewDeadLetterRecord(delivery, envelope, sub.Definition, DeadLetterMaxAttempts)'],
    why: '失败必须经重试策略判定，耗尽后落死信，不得静默丢弃或无限重试'
  },
  {
    file: SUBSCRIPTION_FILE,
    patterns: [
      'func (d *EventSubscriptionDefinition) Validate() error',
      'return errors.New("event: contribution id required")',
      'return errors.New("event: extension id required")',
      'return errors.New("event: event type id required")',
      'return errors.New("event: entry required")'
    ],
    why: '订阅定义的必填项校验是订阅面第一道闸，缺一项就等于允许空订阅进入派发'
  },
  {
    file: SUBSCRIPTION_FILE,
    patterns: [
      'func (d EventSubscriptionDefinition) MatchesVersion(version int) bool',
      'func (s SubscriptionEffectiveState) IsActive() bool',
      'func (s SubscriptionEffectiveState) DenyReason() string',
      'return s.Enabled && s.PermissionGranted && s.ScopeValid && s.DependenciesReady && s.RuntimeAvailable && s.CircuitState != CircuitOpen'
    ],
    why: '版本匹配与有效态合取是订阅是否可投递的唯一判据，缺失任一项就退化成无条件投递'
  },
  {
    file: SUBSCRIPTION_FILE,
    patterns: ['d.DefinitionHash = d.Hash()', 'func (d EventSubscriptionDefinition) Hash() string {'],
    why: '订阅定义必须自带稳定哈希，否则代际与快照无法对齐'
  },
  {
    file: REGISTRY_FILE,
    patterns: ['func (r *EventSubscriptionRegistry) Register(ctx context.Context, def EventSubscriptionDefinition) error', 'return fmt.Errorf("%w: %s", ErrSubscriptionConflict, def.ContributionID)'],
    why: '订阅注册必须拒绝同 contributionId 重复注册'
  },
  {
    file: INVENTORY_FILE,
    patterns: ['"domains"', '"routes": 1199', '"domain": "extension"'],
    why: '路由级盘点必须存在且含 extension 域，交叉校验才有依据'
  }
]

export const ABSENT_GUARDS = [
  {
    file: DISPATCHER_FILE,
    patterns: ['os.WriteFile(', 'exec.Command('],
    why: '事件派发不得落盘或启动外部进程，副作用只允许经投递存储'
  },
  {
    file: SUBSCRIPTION_FILE,
    patterns: ['os.WriteFile(', 'os.Getenv('],
    why: '订阅定义是纯数据校验，不得读写文件或环境'
  },
  {
    file: REGISTRY_FILE,
    patterns: ['time.Sleep(', 'go func('],
    why: '订阅注册表不得靠睡眠或异步分支伪造注册结果'
  }
]

export const EVIDENCE_ROWS = [
  '锚点为两个单文件：event_dispatcher.go 与 event_subscription.go，均为生产 Go 文件',
  '派发入口 PlanDeliveries 负责 outbox→投递计划，无订阅者时把 outbox 标记为已派发',
  '投递入口 executeDelivery 复核订阅存在、代际一致、有效态、scope 快照后才调用处理器',
  '失败经 delivery.Fail 与 RetryPolicy 判定，耗尽后写死信记录而非静默丢弃',
  '订阅定义 Validate 对 contributionId/extensionId/eventTypeId/entry 四项必填逐一拒绝',
  '订阅版本匹配 MatchesVersion 支持通配、^major 与精确版本三种写法',
  '有效态 IsActive 由 enabled/permission/scope/dependency/runtime/circuit 六项合取得出',
  'DenyReason 按固定顺序给出拒绝原因，便于上游原样透传',
  '订阅注册面用 ErrSubscriptionConflict 拒绝同 contributionId 重复注册',
  'B22 无 CoreCapabilitySpec，本卡只做入口清点，不宣称已接管订阅注册路由'
]

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function hostApiSubscriptionRoutes(root) {
  const problems = []
  const found = []
  const absolute = resolve(root, ROUTE_FILE)
  if (!existsSync(absolute)) {
    problems.push(`Host API 路由文件缺失：${ROUTE_FILE}`)
    return { problems, found }
  }
  const lines = readFileSync(absolute, 'utf8').split('\n')
  for (const item of ROUTE_PATTERNS) {
    let line = 0
    for (let index = 0; index < lines.length; index += 1) {
      if (lines[index].includes(item.pattern)) {
        line = index + 1
        break
      }
    }
    if (line === 0) problems.push(`Host API 缺少订阅路由 ${item.label}（${item.pattern}）`)
    else found.push({ ...item, line })
  }
  return { problems, found }
}

export function crossCheckInventory(root, extraRegistrations = 0) {
  const problems = []
  const rows = []
  const path = resolve(root, INVENTORY_FILE)
  if (!existsSync(path)) {
    return { problems: [`路由级盘点缺失：${INVENTORY_FILE}`], rows, found: false, domains: [], totals: null }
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
  const matched = domains.filter((domain) => String(domain.domain) === INVENTORY_DOMAIN)
  if (matched.length === 0) {
    problems.push(`路由级盘点缺少 ${INVENTORY_DOMAIN} 域，B22 无法与路由面完成对账`)
  } else {
    const domain = matched[0]
    if (Number(domain.routes ?? 0) !== EXPECTED_DOMAIN_ROUTES) {
      problems.push(`路由级盘点 ${INVENTORY_DOMAIN} 域路由数漂移：期望 ${EXPECTED_DOMAIN_ROUTES}，实际 ${domain.routes}`)
    }
    if (Number(domain.unmapped ?? 0) !== 0) {
      problems.push(`路由级盘点 ${INVENTORY_DOMAIN} 域存在 ${domain.unmapped} 条未映射路由，B22 入口无法声明全覆盖`)
    }
    if (extraRegistrations > Number(domain.routes ?? 0)) {
      problems.push(`锚点内路由命中 ${extraRegistrations} 条，超过 ${INVENTORY_DOMAIN} 域总量 ${domain.routes}`)
    }
    rows.push(
      `对账：${INVENTORY_DOMAIN} 域 routes=${domain.routes} mapped=${domain.mapped} unmapped=${domain.unmapped}，锚点扫描命中 ${extraRegistrations} 条，订阅路由由 Host API 层单独注册`
    )
  }
  rows.push(`路由级盘点摘要 routes=${totals.routes} mapped=${totals.mapped} unmapped=${totals.unmapped} domains=${domains.length}`)
  return { problems, rows, found: matched.length > 0, domains: matched, totals }
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...anchorProblems(root, card)]
  const scan = scanEntries(root, card.anchors)
  const coverage = coverageOf(scan)
  if (coverage.entries <= 0) problems.push('B22 入口扫描结果为零，锚点已无法支撑事件与订阅入口清单')
  if (coverage.entries > 0 && coverage.unmapped > 0 && coverage.unmappedReasons.length !== coverage.unmapped) {
    problems.push(`UNMAPPED 数量 ${coverage.unmapped} 与原因条数 ${coverage.unmappedReasons.length} 不一致`)
  }
  if (scan.scannedFiles.length !== card.anchors.length) {
    problems.push(`单文件锚点扫描文件数应为 ${card.anchors.length}，实际 ${scan.scannedFiles.length}`)
  }
  for (const item of scan.skipped) problems.push(`单文件锚点不应跳过文件：${item.path}（${item.reason}）`)

  const routeRegistrations = scan.entries.flatMap((entry) => entry.routeRegistrations.map((route) => ({ symbol: entry.symbol, ...route })))
  if (routeRegistrations.length > 0) {
    problems.push(`B22 锚点入口直接出现 ${routeRegistrations.length} 条 Host API 路由注册：${routeRegistrations.map((item) => item.symbol).join(', ')}`)
  }
  const hostRoutes = hostApiSubscriptionRoutes(root)
  problems.push(...hostRoutes.problems)
  const inventory = crossCheckInventory(root, routeRegistrations.length)
  problems.push(...inventory.problems)

  const fallbackMissing = scan.entries.filter((entry) => !entry.fallback || entry.fallback.length === 0)
  if (fallbackMissing.length > 0) problems.push(`入口缺少保底说明：${fallbackMissing.map((entry) => entry.symbol).join(', ')}`)
  const ownerMissing = scan.entries.filter((entry) => !entry.stateOwner || !entry.stateOwner.includes('@'))
  if (ownerMissing.length > 0) problems.push(`入口缺少 stateOwner：${ownerMissing.map((entry) => entry.symbol).join(', ')}`)

  const rows = [
    ...EVIDENCE_ROWS,
    `实时统计 entries=${coverage.entries} unmapped=${coverage.unmapped} scannedFiles=${scan.scannedFiles.length} skipped=${scan.skipped.length} routeRegistrations=${routeRegistrations.length}`,
    `跳过文件：${scan.skipped.length === 0 ? '无（锚点均为单文件，未触发目录递归）' : scan.skipped.map((item) => `${basename(item.path)}：${item.reason}`).join('；')}`,
    ...inventory.rows,
    ...hostRoutes.found.map((item) => `Host API 订阅路由 ${item.label} 位于 ${ROUTE_FILE}:${item.line}（由路由层注册，不计入锚点 callers）`),
    `UNMAPPED 逐条原因：${coverage.unmappedReasons.join('；')}`
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `锚点 ${card.anchors.length} 条全部在盘且为生产文件` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'entries', ok: coverage.entries > 0, detail: `业务入口 ${coverage.entries} 条，扫描文件 ${scan.scannedFiles.length} 个` },
    { id: 'unmapped-reasons', ok: coverage.unmappedReasons.length === coverage.unmapped, detail: `UNMAPPED ${coverage.unmapped} 条，原因 ${coverage.unmappedReasons.length} 条` },
    { id: 'single-file-anchors', ok: scan.skipped.length === 0 && scan.scannedFiles.length === card.anchors.length, detail: `两个单文件锚点未产生跳过记录` },
    { id: 'route-free', ok: routeRegistrations.length === 0, detail: `锚点入口路由注册 ${routeRegistrations.length} 条（订阅路由在 Host API 层）` },
    { id: 'host-routes', ok: hostRoutes.problems.length === 0, detail: `Host API 订阅路由命中 ${hostRoutes.found.length} 条` },
    { id: 'inventory', ok: inventory.problems.length === 0, detail: inventory.found ? `对账 extension 域 ${EXPECTED_DOMAIN_ROUTES} 条路由` : '路由级盘点缺 extension 域' },
    { id: 'classification', ok: fallbackMissing.length === 0 && ownerMissing.length === 0, detail: '每条入口都有 stateOwner 与保底说明' }
  ]

  return {
    coverage: {
      ...coverage,
      builtinDeclaration: 'NoBuiltin',
      scannedFiles: scan.scannedFiles.length,
      skipped: scan.skipped.length,
      routeRegistrations: routeRegistrations.length,
      hostApiSubscriptionRoutes: hostRoutes.found.length,
      inventoryDomainRoutes: EXPECTED_DOMAIN_ROUTES
    },
    sourceHash: sourceHash(root, [DISPATCHER_FILE, SUBSCRIPTION_FILE, REGISTRY_FILE, INVENTORY_FILE]),
    command: `node scripts/rsi/b22-s01-matrix.mjs && node --test scripts/rsi/__tests__/b22-s01-matrix.test.mjs（调用方扫描根 ${SCAN_ROOT}）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 event 包源码、Host API 路由表与盘点 JSON；未启动 Core、未读写 AmitiaData、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
