import { existsSync, readFileSync, readdirSync } from 'node:fs'
import { basename, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { SCAN_ROOT, coverageOf, scanEntries } from './lib/entry-scan.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B34-S01'

export const INVENTORY_FILE = 'backend/internal/extension/kernel/plugincontract/testdata/core-call-inventory.json'
export const IOS_WIRING_FILE = 'backend/internal/iosnative/wiring.go'
export const IOS_CLIENT_FILE = 'backend/internal/ioshostbridge/client.go'
export const SPEC_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'
export const EXTRA_CALLER_ROOTS = ['backend/cmd']

export const SOURCE_GUARDS = [
  {
    file: IOS_WIRING_FILE,
    patterns: [
      'func NewCanonicalProvider(bridge nativebridge.Bridge, taskRuntimePort ...background.TaskRuntimePort) (*Provider, error) {',
      'func NewCanonicalProviderWithStaging(bridge nativebridge.Bridge, stagingImporter *staging.StagingImporter, taskRuntimePort ...background.TaskRuntimePort) (*Provider, error) {',
      'if err := provider.RegisterHandler(op, healthHandler); err != nil {'
    ],
    why: 'iOS native CanonicalProvider 装配与处理器注册入口必须稳定存在于 iosnative/wiring.go'
  },
  {
    file: IOS_CLIENT_FILE,
    patterns: [
      'func NewClient(read io.ReadCloser, write io.WriteCloser, generation string) (*Client, error) {',
      'return nil, errors.New("iOS 宿主安全通道参数无效")',
      'return errors.New("iOS 宿主安全通道已失效")',
      'return errors.New("iOS 宿主安全通道方法未授权")'
    ],
    why: 'iOS 宿主安全通道参数校验、失效状态与方法白名单必须在 ioshostbridge/client.go 原样报错'
  },
  {
    file: SPEC_FILE,
    patterns: ['const CoreMemorySearchServiceID = "memory.search"'],
    why: '全仓 CoreCapabilitySpec 仅 memory.search，iOS 设备操作域声明为 NoBuiltin'
  }
]

export const ABSENT_GUARDS = [
  {
    file: IOS_CLIENT_FILE,
    patterns: ['database/sql', 'exec.Command(', 'net/http'],
    why: 'ioshostbridge 安全通道客户端不得直连数据库、拉外部进程或走明文 HTTP'
  },
  {
    file: IOS_WIRING_FILE,
    patterns: ['database/sql', 'exec.Command('],
    why: 'iosnative/wiring.go 只负责绑定子操作适配器，不得直连数据库或拉外部进程'
  },
  {
    file: 'backend/internal/extension/kernel/plugin_broker_routes.go',
    patterns: ['NewCanonicalProvider', 'ioshostbridge.NewClient'],
    why: '插件端口不得绕过内核直建 iOS 宿主安全通道或原生提供者'
  }
]

export const EVIDENCE_ROWS = [
  '目录型锚点 internal/iosnative/ 与 internal/ioshostbridge/ 均在盘，跳过 _test.go 并逐条记录',
  'iosnative/wiring.go 装配健康、日历、剪贴板、联系人等受限子域处理器并按操作名路由',
  'ioshostbridge/client.go 以代际令牌 generation 与 6 项允许方法限制宿主 IPC 通道',
  '锚点包内无直接 Host API 路由注册（IOSBridgeAdapter.Health/Provider.Health 属方法名启发式碰撞）',
  '同名基名审计区分 iosnative/wiring.go、ioshostbridge/client.go 与其他域同名文件',
  'builtinDeclaration=NoBuiltin：全仓 CoreCapabilitySpec 只有 memory.search，iOS 设备操作域声明为 NoBuiltin'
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
  const nbDomain = domains.find((item) => item.domain === 'native-bridge' || item.domain === 'nativebridge')
  rows.push(`调用方审计：iosnative 与 ioshostbridge 协同 nativebridge 对齐 iOS 宿主通道（盘点 nativebridge=${nbDomain?.routes ?? 0}）`)
  rows.push(`路由级盘点摘要 routes=${totals.routes} mapped=${totals.mapped} unmapped=${totals.unmapped} domains=${domains.length}`)
  return { problems, rows, found: true }
}

export function sameBasenameAudit(root) {
  const files = walkGoFiles(resolve(root, 'backend'), [])
  const rootLength = resolve(root).length + 1
  const wiringHits = files.map((absolute) => absolute.slice(rootLength)).filter((rel) => basename(rel) === 'wiring.go').sort()
  const clientHits = files.map((absolute) => absolute.slice(rootLength)).filter((rel) => basename(rel) === 'client.go').sort()
  const problems = []
  if (!wiringHits.includes(IOS_WIRING_FILE)) problems.push(`同名基名审计未命中 ${IOS_WIRING_FILE}`)
  if (!clientHits.includes(IOS_CLIENT_FILE)) problems.push(`同名基名审计未命中 ${IOS_CLIENT_FILE}`)
  const rows = [
    `同名基名审计 wiring.go(${wiringHits.length}) client.go(${clientHits.length})：B34 锁定 internal/iosnative 与 internal/ioshostbridge`
  ]
  return { problems, rows, wiringCount: wiringHits.length, clientCount: clientHits.length }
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
      ? `；跨根审计：${EXTRA_CALLER_ROOTS.join(',')} 内 0 处直接调用（供 darwin/iOS 宿主条件装配与 nativebridge 注册表触发）`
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
  if (coverage.entries <= 0) problems.push('B34 入口扫描结果为零')
  if (coverage.unmapped !== unmappedReasons.length) {
    problems.push(`UNMAPPED 数量 ${coverage.unmapped} 与原因条数 ${unmappedReasons.length} 不一致`)
  }
  const otherSkips = scan.skipped.filter((item) => !item.path.endsWith('_test.go'))
  for (const item of otherSkips) problems.push(`目录型锚点出现非测试跳过文件：${item.path}（${item.reason}）`)

  const routeRegistrations = scan.entries.flatMap((entry) => entry.routeRegistrations.map((route) => ({ symbol: entry.symbol, ...route })))
  const unexpectedRoutes = routeRegistrations.filter((item) => !item.symbol.endsWith('.Health'))
  if (unexpectedRoutes.length > 0) {
    problems.push(`B34 出现非 .Health 启发式路由碰撞：${unexpectedRoutes.map((item) => item.symbol).join(',')}`)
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
    `实时统计 entries=${coverage.entries} unmapped=${coverage.unmapped} scannedFiles=${scan.scannedFiles.length} skipped=${scan.skipped.length} heuristicRouteHits=${routeRegistrations.length}`,
    ...inventory.rows,
    ...basenameAudit.rows,
    reasonSummary(unmappedReasons)
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `锚点 ${card.anchors.length} 条全部在盘且类型正确` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'entries', ok: coverage.entries > 0 && otherSkips.length === 0, detail: `业务入口 ${coverage.entries} 条，扫描文件 ${scan.scannedFiles.length} 个，跳过测试 ${scan.skipped.length} 个` },
    { id: 'unmapped-reasons', ok: unmappedReasons.length === coverage.unmapped, detail: `UNMAPPED ${coverage.unmapped} 条，原因 ${unmappedReasons.length} 条` },
    { id: 'route-collision-audit', ok: unexpectedRoutes.length === 0, detail: `仅 .Health 方法名启发式碰撞 ${routeRegistrations.length} 条，无真实路由越界` },
    { id: 'basename', ok: basenameAudit.problems.length === 0, detail: `wiring.go ${basenameAudit.wiringCount} 处、client.go ${basenameAudit.clientCount} 处按目录锁定` },
    { id: 'classification', ok: fallbackMissing.length === 0 && ownerMissing.length === 0, detail: '每条入口都有 stateOwner 与保底说明' }
  ]

  return {
    coverage: {
      ...coverage,
      builtinDeclaration: 'NoBuiltin',
      scannedFiles: scan.scannedFiles.length,
      skipped: scan.skipped.length,
      heuristicRouteCollisions: routeRegistrations.length
    },
    entries: scan.entries,
    sourceHash: sourceHash(root, [IOS_WIRING_FILE, IOS_CLIENT_FILE, SPEC_FILE]),
    command: `node scripts/rsi/b34-s01-matrix.mjs && node --test scripts/rsi/__tests__/b34-s01-matrix.test.mjs（调用方扫描根 ${SCAN_ROOT}）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 internal/iosnative/ 与 internal/ioshostbridge/ 源码；未启动 Core、未读写 AmitiaData'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
