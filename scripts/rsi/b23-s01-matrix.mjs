import { existsSync, readFileSync } from 'node:fs'
import { basename, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { SCAN_ROOT, coverageOf, scanEntries } from './lib/entry-scan.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B23-S01'

export const INVENTORY_FILE = 'backend/internal/extension/kernel/plugincontract/testdata/core-call-inventory.json'
export const EXPECTED_DOMAINS = { extension: 468 }

export const ENTRY_FILE = 'backend/internal/extension/kernel/task_runtime/entry.go'
export const PROCESS_HOST_FILE = 'backend/internal/extension/kernel/task_runtime/process_host.go'
export const SERVICE_FILE = 'backend/internal/extension/kernel/task_runtime/service.go'
export const OWNED_HOST_FILE = 'backend/internal/extension/kernel/task_runtime/owned_host.go'
export const SCHEDULER_BACKPRESSURE_FILE = 'backend/internal/scheduler/backpressure.go'
export const SCHEDULER_IDEMPOTENT_FILE = 'backend/internal/scheduler/idempotent_commit.go'

export const SOURCE_GUARDS = [
  {
    file: ENTRY_FILE,
    patterns: [
      'func ResolveTaskEntry(ctx context.Context, bundleRoot string, definition *TaskDefinition) (string, error)',
      'errors.New("任务入口超出已安装插件目录")'
    ],
    why: '任务入口解析必须把入口钉在已安装插件目录内，越界一律拒绝'
  },
  {
    file: ENTRY_FILE,
    patterns: ['errors.New("任务入口源码已变化，请重新安装或确认插件版本")', 'info.Size() > 16<<20'],
    why: '入口源码完整性与体积上限是宿主加载任务前的唯一硬校验'
  },
  {
    file: PROCESS_HOST_FILE,
    patterns: ['func NewTaskProcessHost(cfg ProcessHostConfig) (*TaskProcessHost, error)', '任务进程插件文件树身份无效'],
    why: '宿主构造时必须先校验插件文件树与入口摘要身份，身份不全不得起进程'
  },
  {
    file: PROCESS_HOST_FILE,
    patterns: ['if h.state != "initialized" {', 'host not in initialized state: %s', '任务进程当前状态无法暂停'],
    why: '宿主状态机是单次启动与暂停确认的唯一依据，重复启动与非法暂停必须原文拒绝'
  },
  {
    file: SERVICE_FILE,
    patterns: [
      'func (s *TaskRuntimeService) Enqueue(ctx context.Context, req EnqueueTaskRequest, def *TaskDefinition) (*EnqueueTaskResult, error)',
      'func (s *TaskRuntimeService) Cancel(ctx context.Context, taskRunID, reason string) error'
    ],
    why: '任务运行时对外只有入队与取消两条真实入口，其余都必须经这两条派生'
  },
  {
    file: OWNED_HOST_FILE,
    patterns: [
      'func (p AcknowledgedTaskHostPort) Call(ctx context.Context, run *TaskRun, definition *TaskDefinition, requestID, method string, params json.RawMessage) (json.RawMessage, error)',
      'Native调用已经开始但结果尚未确认，禁止自动重复执行'
    ],
    why: '宿主 Native 调用必须先落 started 再执行，未确认结果不得自动重派'
  },
  {
    file: OWNED_HOST_FILE,
    patterns: ['禁止自动重放', 'Native调用记录状态无效'],
    why: '回执未确认或记录损坏时必须人工对账，不得盲目重放'
  },
  {
    file: SCHEDULER_BACKPRESSURE_FILE,
    patterns: [
      'func (bc *BackpressureController) RecordLoad(load float64) BackpressureState',
      'SheddingThreshold: 0.95',
      'return category == DeferredEmbedding || category == DeferredGraph'
    ],
    why: '调度背压的分级阈值与延后类别是准入语义，删一项就退化成无条件放行'
  },
  {
    file: SCHEDULER_IDEMPOTENT_FILE,
    patterns: [
      'func BuildIdempotencyKey(kind IdempotentOperationKind, spaceID, characterID, operationID string) string',
      'CommitDuplicate  CommitStatus = "duplicate"',
      'CommitConflict   CommitStatus = "conflict"',
      'func (ie *IdempotentExecutor) CommitWithLock(input IdempotentCommitInput, lock OptimisticLock) IdempotentCommitResult'
    ],
    why: '幂等键与重复/冲突两态是调度侧不重复执行的判定基础'
  },
  {
    file: INVENTORY_FILE,
    patterns: ['"domains"', '"routes": 1201', '"domain": "extension"'],
    why: '路由级盘点必须存在且含 extension 域，交叉校验才有依据'
  }
]

export const ABSENT_GUARDS = [
  {
    file: ENTRY_FILE,
    patterns: ['exec.Command(', 'os.WriteFile(', 'net/http'],
    why: '入口解析只做文件系统校验，不得启动进程、不得写文件、不得联网'
  },
  {
    file: SCHEDULER_BACKPRESSURE_FILE,
    patterns: ['go func(', 'os.WriteFile(', 'database/sql'],
    why: '背压判定必须是纯内存同步计算，不得异步逃逸或落盘'
  },
  {
    file: SCHEDULER_IDEMPOTENT_FILE,
    patterns: ['database/sql', 'gorm.io', 'net/http', 'os.WriteFile('],
    why: '幂等提交记录只允许内存态，持久化由上层仓储负责'
  }
]

export const EVIDENCE_ROWS = [
  '锚点 task_runtime/ 与 scheduler/ 均为目录型锚点，递归取 .go 并跳过 _test.go，跳过理由逐条入 rows',
  '任务入口 ResolveTaskEntry 把入口钉在 bundle 根内并复核 sha256，越界与改动分别给中文原文错误',
  '宿主构造 NewTaskProcessHost 先校验文件树身份与代次，缺一即拒绝；启动只允许 initialized 一次',
  '运行时对外入口为 TaskRuntimeService.Enqueue 与 Cancel，入队经队列与并发限流，取消经宿主句柄',
  '宿主 Native 调用走 started→confirmed 两段提交，未确认前拒绝自动重复执行，记录损坏拒绝重放',
  '调度背压 RecordLoad 按窗口均值分级 normal/warning/critical/shedding，并按类别决定延后',
  '幂等提交 BuildIdempotencyKey 由 kind/space/character/operation 四段哈希，重复与冲突两态显式区分',
  '锚点内入口解析不落盘、不启动进程、不联网；调度侧无 database/sql 与 gorm 引用',
  '路由级盘点 extension 域 468 条路由与锚点内启发式命中逐条列出，归属待人工复核',
  'B23 无 CoreCapabilitySpec，本卡只做入口清点，不宣称已接管任务运行时或调度路由'
]

function reasonChunks(reasons, size = 40) {
  const chunks = []
  for (let index = 0; index < reasons.length; index += size) {
    chunks.push(
      `UNMAPPED 逐条原因（${index + 1}-${Math.min(index + size, reasons.length)}/${reasons.length}）：${reasons.slice(index, index + size).join('；')}`
    )
  }
  return chunks.length === 0 ? ['UNMAPPED 逐条原因：无'] : chunks
}

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function crossCheckInventory(root, extraRegistrations = 0) {
  const problems = []
  const rows = []
  const path = resolve(root, INVENTORY_FILE)
  const expectedTotal = Object.values(EXPECTED_DOMAINS).reduce((sum, value) => sum + value, 0)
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
  const matched = []
  for (const [name, routes] of Object.entries(EXPECTED_DOMAINS)) {
    const found = domains.filter((domain) => String(domain.domain) === name)
    if (found.length === 0) {
      problems.push(`路由级盘点缺少 ${name} 域，B23 无法与该路由面完成对账`)
      continue
    }
    const domain = found[0]
    if (Number(domain.routes ?? 0) !== routes) {
      problems.push(`路由级盘点 ${name} 域路由数漂移：期望 ${routes}，实际 ${domain.routes}`)
    }
    if (Number(domain.unmapped ?? 0) !== 0) {
      problems.push(`路由级盘点 ${name} 域存在 ${domain.unmapped} 条未映射路由，B23 入口无法声明全覆盖`)
    }
    matched.push(domain)
    rows.push(`对账：${name} 域 routes=${domain.routes} mapped=${domain.mapped} unmapped=${domain.unmapped}`)
  }
  if (matched.length === Object.keys(EXPECTED_DOMAINS).length && extraRegistrations > expectedTotal) {
    problems.push(`锚点内路由命中 ${extraRegistrations} 条，超过登记域合计 ${expectedTotal}`)
  }
  rows.push(`对账：锚点内启发式命中 ${extraRegistrations} 条，为登记域合计 ${expectedTotal} 的子集，归属待人工复核`)
  rows.push(`路由级盘点摘要 routes=${totals.routes} mapped=${totals.mapped} unmapped=${totals.unmapped} domains=${domains.length}`)
  return { problems, rows, found: matched.length === Object.keys(EXPECTED_DOMAINS).length, domains: matched, totals }
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...anchorProblems(root, card)]
  const scan = scanEntries(root, card.anchors)
  const coverage = coverageOf(scan)
  if (coverage.entries <= 0) problems.push('B23 入口扫描结果为零，锚点已无法支撑任务运行时与调度入口清单')
  if (coverage.entries > 0 && coverage.unmapped > 0 && coverage.unmappedReasons.length !== coverage.unmapped) {
    problems.push(`UNMAPPED 数量 ${coverage.unmapped} 与原因条数 ${coverage.unmappedReasons.length} 不一致`)
  }
  if (scan.scannedFiles.length < card.anchors.length) {
    problems.push(`锚点扫描文件数 ${scan.scannedFiles.length} 少于锚点数 ${card.anchors.length}`)
  }
  const testSkips = scan.skipped.filter((item) => item.path.endsWith('_test.go'))
  const fixtureSkips = scan.skipped.filter((item) => !item.path.endsWith('_test.go') && item.path.includes('/testdata/'))
  const otherSkips = scan.skipped.filter((item) => !item.path.endsWith('_test.go') && !item.path.includes('/testdata/'))
  for (const item of otherSkips) problems.push(`目录型锚点出现非测试、非 testdata 跳过文件：${item.path}（${item.reason}）`)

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

  const skippedRows = scan.skipped.map((item) => {
    const kind = item.path.endsWith('_test.go') ? '测试文件' : item.path.includes('/testdata/') ? 'testdata 夹具' : '其他'
    return `跳过（${kind}）${basename(item.path)}：${item.reason}`
  })
  const rows = [
    ...EVIDENCE_ROWS,
    `实时统计 entries=${coverage.entries} unmapped=${coverage.unmapped} scannedFiles=${scan.scannedFiles.length} skipped=${scan.skipped.length} routeRegistrations=${routeRegistrations.length}`,
    ...skippedRows,
    ...inventory.rows,
    ...routeRegistrations.map((item) => `路由命中 ${item.symbol} -> ${item.method}（${item.file}:${item.line}，启发式匹配，需人工复核归属）`),
    ...reasonChunks(coverage.unmappedReasons)
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `锚点 ${card.anchors.length} 条全部在盘且类型正确` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'entries', ok: coverage.entries > 0, detail: `业务入口 ${coverage.entries} 条，扫描文件 ${scan.scannedFiles.length} 个` },
    { id: 'unmapped-reasons', ok: coverage.unmappedReasons.length === coverage.unmapped, detail: `UNMAPPED ${coverage.unmapped} 条，原因 ${coverage.unmappedReasons.length} 条` },
    {
      id: 'skipped-recorded',
      ok: otherSkips.length === 0,
      detail: `目录型锚点跳过 ${testSkips.length} 个测试文件与 ${fixtureSkips.length} 个 testdata 夹具，理由已逐条入 rows`
    },
    { id: 'routes-resolved', ok: routeRegistrations.every((item) => item.method && item.method !== 'unknown'), detail: `入口路由命中 ${routeRegistrations.length} 条，方法名全部可解析` },
    {
      id: 'inventory',
      ok: inventory.problems.length === 0,
      detail: inventory.found
        ? `对账 ${Object.keys(EXPECTED_DOMAINS).join('/')} 域共 ${Object.values(EXPECTED_DOMAINS).reduce((sum, value) => sum + value, 0)} 条路由`
        : '路由级盘点缺登记域'
    },
    { id: 'classification', ok: fallbackMissing.length === 0 && ownerMissing.length === 0, detail: '每条入口都有 stateOwner 与保底说明' }
  ]

  return {
    coverage: {
      ...coverage,
      builtinDeclaration: 'NoBuiltin',
      scannedFiles: scan.scannedFiles.length,
      skipped: scan.skipped.length,
      routeRegistrations: routeRegistrations.length,
      inventoryDomainRoutes: Object.values(EXPECTED_DOMAINS).reduce((sum, value) => sum + value, 0)
    },
    sourceHash: sourceHash(root, [
      ENTRY_FILE,
      PROCESS_HOST_FILE,
      SERVICE_FILE,
      OWNED_HOST_FILE,
      SCHEDULER_BACKPRESSURE_FILE,
      SCHEDULER_IDEMPOTENT_FILE,
      INVENTORY_FILE
    ]),
    command: `node scripts/rsi/b23-s01-matrix.mjs && node --test scripts/rsi/__tests__/b23-s01-matrix.test.mjs（调用方扫描根 ${SCAN_ROOT}）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 task_runtime/ 与 scheduler/ 源码及路由注册表、盘点 JSON；未启动 Core、未读写 AmitiaData、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
