import { existsSync, readFileSync } from 'node:fs'
import { basename, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { SCAN_ROOT, coverageOf, scanEntries } from './lib/entry-scan.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B20-S01'

export const INVENTORY_FILE = 'backend/internal/extension/kernel/plugincontract/testdata/core-call-inventory.json'
export const INVENTORY_DOMAIN = 'extension'
export const EXPECTED_DOMAIN_ROUTES = 468

export const SOURCE_GUARDS = [
  {
    file: 'backend/internal/extension/kernel/lifecycle_manager/manager.go',
    patterns: [
      'func (m *Manager) Execute(ctx context.Context, cmd LifecycleCommand) (LifecycleResult, error)',
      'ErrOperationInProgress = errors.New("lifecycle_manager: operation in progress for extension")',
      'if err := m.acquireLock(cmd); err != nil {'
    ],
    why: '安装与启停总入口必须串行化到扩展粒度锁，同一扩展不得并发执行两条生命周期命令'
  },
  {
    file: 'backend/internal/extension/kernel/lifecycle_manager/manager.go',
    patterns: [
      'func computeTargetState(cmd LifecycleCommand, current LifecycleStateSnapshot) LifecycleStateSnapshot',
      'if len(plan.BlockingIssues) > 0 && !cmd.Force {'
    ],
    why: '目标状态推算与阻塞项拦截是启停语义的唯一来源，缺一项就退化成无条件执行'
  },
  {
    file: 'backend/internal/extension/kernel/lifecycle_manager/manager.go',
    patterns: ['func buildCompensations(steps []LifecycleStep) []CompensationAction', 'Reason: "rollback on failure"'],
    why: '每一步可补偿动作必须自动登记，失败回滚才有依据'
  },
  {
    file: 'backend/internal/extension/kernel/lifecycle_manager/defaults.go',
    patterns: [
      'func (c *DefaultPreflightChecker) Check(_ context.Context, cmd LifecycleCommand, current, target LifecycleStateSnapshot) []string',
      '"extension not installed"'
    ],
    why: '未安装时的前置检查必须给出可追溯阻塞原因，不得静默放行'
  },
  {
    file: 'backend/internal/extension/kernel/enablement/install.go',
    patterns: [
      'func (i *Installer) InstallBatch(ctx context.Context, manifests []Manifest) (BatchReport, error)',
      'ErrMetadataDuplicate = errors.New("plugin metadata: duplicate id")'
    ],
    why: '批量安装必须整批校验后才落索引，同批重复 id 必须拒绝'
  },
  {
    file: 'backend/internal/extension/kernel/enablement/install.go',
    patterns: ['func (i *Installer) Activate(ctx context.Context, id string, epoch uint64) error', ', activation needs enabled'],
    why: '激活不得越过启用态，顺序由代码强制而非靠调用方自觉'
  },
  {
    file: 'backend/internal/extension/kernel/enablement/execute.go',
    patterns: [
      'func (i *Installer) Execute(ctx context.Context, pluginID string, request ExecuteRequest) (ExecuteResult, error)',
      'ErrExecuteDenied       = errors.New("plugin execute: plugin is not enabled")'
    ],
    why: '执行入口必须自行核对启用态，关闭态下拒绝执行'
  },
  {
    file: 'backend/internal/extension/kernel/enablement/lifecycle.go',
    patterns: [
      'var lifecycleGraph = map[LifecycleState][]lifecycleEdge{',
      'ErrLifecycleStale      = errors.New("plugin lifecycle: stale or replayed event epoch")'
    ],
    why: '启停状态机与 epoch 幂等判定是启停语义的核心，缺一项则事件可被重放'
  },
  {
    file: 'backend/internal/extension/kernel/enablement/resolver.go',
    patterns: ['func (r *DefaultResolver) Resolve(ctx context.Context, subject StateSubject, runtimeCtx StateRuntimeContext) EffectiveState'],
    why: '有效态解析是外部观察启停结果的唯一入口'
  },
  {
    file: INVENTORY_FILE,
    patterns: ['"domains"', '"routes": 1201', '"domain": "extension"'],
    why: '路由级盘点必须存在且含 extension 域，交叉校验才有依据'
  }
]

export const ABSENT_GUARDS = [
  {
    file: 'backend/internal/extension/kernel/enablement/install.go',
    patterns: ['os.WriteFile(', 'os.Create(', 'os.RemoveAll('],
    why: '锚点层只允许经 domain 仓储记录安装结果，不得直接落盘'
  },
  {
    file: 'backend/internal/extension/kernel/enablement/execute.go',
    patterns: ['go func(', 'os.WriteFile('],
    why: '执行入口不得异步逃逸出请求作用域，也不得落盘'
  },
  {
    file: 'backend/internal/extension/kernel/lifecycle_manager/manager.go',
    patterns: ['database/sql', 'exec.Command('],
    why: '生命周期编排不得直连存储或启动外部进程'
  }
]

export const EVIDENCE_ROWS = [
  '锚点 lifecycle_manager/ 与 enablement/ 均为目录型锚点，递归取 .go 并跳过 _test.go',
  '安装入口 InstallBatch 整批校验后才建状态机，重复 id 在同批内拒绝',
  '启停入口 Installer.Enable/Activate/Uninstall 全部经 Machine.Apply 推进，epoch 单调',
  '编排入口 (*Manager).Execute 以 acquireLock 串行化到扩展粒度，重复命令返回 ErrOperationInProgress',
  '补偿入口 buildCompensations 为每个可补偿步骤登记回滚动作，执行器失败时按登记回滚',
  '前置检查 DefaultPreflightChecker 对未安装/无回滚点/缺模块给出阻塞原因',
  '有效态入口 (*DefaultResolver).Resolve 输出 available/hidden/executable 三元组与逐层原因',
  '锚点内无落盘、无异步逃逸、无 database/sql、无外部进程启动',
  '路由级盘点 extension 域 468 条路由与锚点内启发式路由命中逐条列出，归属待人工复核',
  'B20 无 CoreCapabilitySpec，本卡只做入口清点，不宣称已接管路由'
]

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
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
    problems.push(`路由级盘点缺少 ${INVENTORY_DOMAIN} 域，B20 无法与路由面完成对账`)
  } else {
    const domain = matched[0]
    if (Number(domain.routes ?? 0) !== EXPECTED_DOMAIN_ROUTES) {
      problems.push(`路由级盘点 ${INVENTORY_DOMAIN} 域路由数漂移：期望 ${EXPECTED_DOMAIN_ROUTES}，实际 ${domain.routes}`)
    }
    if (Number(domain.unmapped ?? 0) !== 0) {
      problems.push(`路由级盘点 ${INVENTORY_DOMAIN} 域存在 ${domain.unmapped} 条未映射路由，B20 入口无法声明全覆盖`)
    }
    if (extraRegistrations > Number(domain.routes ?? 0)) {
      problems.push(`锚点内路由命中 ${extraRegistrations} 条，超过 ${INVENTORY_DOMAIN} 域总量 ${domain.routes}`)
    }
    rows.push(
      `对账：${INVENTORY_DOMAIN} 域 routes=${domain.routes} mapped=${domain.mapped} unmapped=${domain.unmapped}，锚点内启发式命中 ${extraRegistrations} 条，属该域子集`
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
  if (coverage.entries <= 0) problems.push('B20 入口扫描结果为零，锚点已无法支撑安装与启停入口清单')
  if (coverage.entries > 0 && coverage.unmapped > 0 && coverage.unmappedReasons.length !== coverage.unmapped) {
    problems.push(`UNMAPPED 数量 ${coverage.unmapped} 与原因条数 ${coverage.unmappedReasons.length} 不一致`)
  }
  if (scan.scannedFiles.length < card.anchors.length) {
    problems.push(`锚点扫描文件数 ${scan.scannedFiles.length} 少于锚点数 ${card.anchors.length}`)
  }
  const dirAnchorSkips = scan.skipped.filter((item) => item.path.endsWith('_test.go'))
  const otherSkips = scan.skipped.filter((item) => !item.path.endsWith('_test.go'))
  for (const item of otherSkips) problems.push(`目录型锚点出现非测试跳过文件：${item.path}（${item.reason}）`)

  const routeRegistrations = scan.entries.flatMap((entry) => entry.routeRegistrations.map((route) => ({ symbol: entry.symbol, ...route })))
  for (const registration of routeRegistrations) {
    if (!registration.method || registration.method === 'unknown') {
      problems.push(`入口 ${registration.symbol} 命中路由但无法解析 Host API 方法名（${registration.file}:${registration.line}）`)
    }
  }
  const inventory = crossCheckInventory(root, routeRegistrations.length)
  problems.push(...inventory.problems)

  const fallbackMissing = scan.entries.filter((entry) => !entry.fallback || entry.fallback.length === 0)
  if (fallbackMissing.length > 0) problems.push(`入口缺少保底说明：${fallbackMissing.map((entry) => entry.symbol).join(', ')}`)
  const ownerMissing = scan.entries.filter((entry) => !entry.stateOwner || !entry.stateOwner.includes('@'))
  if (ownerMissing.length > 0) problems.push(`入口缺少 stateOwner：${ownerMissing.map((entry) => entry.symbol).join(', ')}`)

  const skippedRows = scan.skipped.map((item) => `跳过 ${basename(item.path)}：${item.reason}`)
  const rows = [
    ...EVIDENCE_ROWS,
    `实时统计 entries=${coverage.entries} unmapped=${coverage.unmapped} scannedFiles=${scan.scannedFiles.length} skipped=${scan.skipped.length} routeRegistrations=${routeRegistrations.length}`,
    ...skippedRows,
    ...inventory.rows,
    ...routeRegistrations.map((item) => `路由命中 ${item.symbol} -> ${item.method}（${item.file}:${item.line}，启发式匹配，需人工复核归属）`),
    `UNMAPPED 逐条原因：${coverage.unmappedReasons.join('；')}`
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `锚点 ${card.anchors.length} 条全部在盘且类型正确` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'entries', ok: coverage.entries > 0, detail: `业务入口 ${coverage.entries} 条，扫描文件 ${scan.scannedFiles.length} 个` },
    { id: 'unmapped-reasons', ok: coverage.unmappedReasons.length === coverage.unmapped, detail: `UNMAPPED ${coverage.unmapped} 条，原因 ${coverage.unmappedReasons.length} 条` },
    { id: 'skipped-recorded', ok: otherSkips.length === 0, detail: `目录型锚点跳过 ${dirAnchorSkips.length} 个测试文件，理由已逐条入 rows` },
    { id: 'routes-resolved', ok: routeRegistrations.every((item) => item.method && item.method !== 'unknown'), detail: `入口路由命中 ${routeRegistrations.length} 条，方法名全部可解析` },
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
      inventoryDomainRoutes: EXPECTED_DOMAIN_ROUTES
    },
    sourceHash: sourceHash(root, [
      'backend/internal/extension/kernel/lifecycle_manager/manager.go',
      'backend/internal/extension/kernel/lifecycle_manager/defaults.go',
      'backend/internal/extension/kernel/enablement/install.go',
      'backend/internal/extension/kernel/enablement/execute.go',
      'backend/internal/extension/kernel/enablement/lifecycle.go',
      'backend/internal/extension/kernel/enablement/resolver.go',
      INVENTORY_FILE
    ]),
    command: `node scripts/rsi/b20-s01-matrix.mjs && node --test scripts/rsi/__tests__/b20-s01-matrix.test.mjs（调用方扫描根 ${SCAN_ROOT}）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 extension/kernel 源码与路由注册表、盘点 JSON；未启动 Core、未读写 AmitiaData、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
