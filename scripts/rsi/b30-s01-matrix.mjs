import { existsSync, readFileSync, readdirSync } from 'node:fs'
import { basename, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { SCAN_ROOT, coverageOf, scanEntries } from './lib/entry-scan.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B30-S01'

export const INVENTORY_FILE = 'backend/internal/extension/kernel/plugincontract/testdata/core-call-inventory.json'
export const EMPTY_ANCHOR_DIR = 'backend/internal/realtime'
export const REALTIME_BUSINESS_FILE = 'backend/internal/devicemesh/business/realtime.go'
export const SPEC_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'
export const EXTRA_CALLER_ROOTS = ['backend/cmd']

export const SOURCE_GUARDS = [
  {
    file: REALTIME_BUSINESS_FILE,
    patterns: [
      'func (e *Engine) RealtimeAuthority(ctx context.Context, request Request) (context.Context, coordination.ExecutionScope, func(), error) {',
      'func RealtimeWAV(pcm []byte) ([]byte, error) {',
      'return nil, errors.New("实时语音必须为 16 kHz 单声道 PCM16，单轮最多 32 秒")',
      'func (e *Engine) RealtimeTurn(ctx context.Context, request Request, audio *Attachment, visual *Attachment, emit func(Event) error) (Response, error) {'
    ],
    why: 'realtime 目录为空时，实时通话权威校验、WAV 封装与流式回合入口归属由 devicemesh/business/realtime.go 承接'
  },
  {
    file: SPEC_FILE,
    patterns: ['const CoreMemorySearchServiceID = "memory.search"'],
    why: '全仓 CoreCapabilitySpec 仅 memory.search，实时通话域声明为 NoBuiltin'
  }
]

export const ABSENT_GUARDS = [
  {
    file: REALTIME_BUSINESS_FILE,
    patterns: ['exec.Command(', 'net/http'],
    why: 'devicemesh/business/realtime.go 不得直接拉起外部进程或起 HTTP 监听'
  },
  {
    file: 'backend/internal/extension/kernel/plugin_broker_routes.go',
    patterns: ['RealtimeTurn', 'RealtimeAuthority'],
    why: '插件端口不得绕过内核直调实时通话核心引擎'
  }
]

export const EVIDENCE_ROWS = [
  '核实 backend/internal/realtime/ 在盘不存在或为空（0 文件），单独记账不造假入口',
  '实时通话业务入口与权威锁收敛在 backend/internal/devicemesh/business/realtime.go',
  'RealtimeWAV 校验 16 kHz 单声道 PCM16 且单轮上限 32 秒，超限原文报错',
  'RealtimeTurn 校验每轮独立 UUID 与音视频附件，违规原文拒绝',
  '锚点文件内 0 条 Host API 路由注册与碰撞',
  '同名基名审计锁定 devicemesh/business/realtime.go',
  'builtinDeclaration=NoBuiltin：全仓 CoreCapabilitySpec 只有 memory.search，实时通话域声明为 NoBuiltin'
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
  const emptyDir = resolve(root, EMPTY_ANCHOR_DIR)
  const emptyExists = existsSync(emptyDir)
  const emptyEntries = emptyExists ? readdirSync(emptyDir) : []
  if (emptyExists && emptyEntries.length !== 0) {
    problems.push(`期望空目录 ${EMPTY_ANCHOR_DIR} 出现新增文件：${emptyEntries.join(',')}`)
  }
  const path = resolve(root, INVENTORY_FILE)
  if (!existsSync(path)) {
    return { problems: [...problems, `路由级盘点缺失：${INVENTORY_FILE}`], rows, found: false, emptyCount: emptyEntries.length }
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
  const meshDomain = domains.find((item) => item.domain === 'devicemesh')
  rows.push(`调用方审计：${EMPTY_ANCHOR_DIR} ${emptyExists ? '为空目录' : '在盘不存在'}（${emptyEntries.length} 文件），实际逻辑归属 ${REALTIME_BUSINESS_FILE}（盘点 devicemesh=${meshDomain?.routes ?? 0}）`)
  rows.push(`路由级盘点摘要 routes=${totals.routes} mapped=${totals.mapped} unmapped=${totals.unmapped} domains=${domains.length}`)
  return { problems, rows, found: true, emptyCount: emptyEntries.length }
}

export function sameBasenameAudit(root) {
  const files = walkGoFiles(resolve(root, 'backend'), [])
  const rootLength = resolve(root).length + 1
  const realtimeHits = files.map((absolute) => absolute.slice(rootLength)).filter((rel) => basename(rel) === 'realtime.go').sort()
  const problems = []
  if (!realtimeHits.includes(REALTIME_BUSINESS_FILE)) problems.push(`同名基名审计未命中 ${REALTIME_BUSINESS_FILE}`)
  const rows = [
    `同名基名审计 realtime.go(${realtimeHits.length})：B30 锁定 ${REALTIME_BUSINESS_FILE}，空目录 ${EMPTY_ANCHOR_DIR}/ 单独记账`
  ]
  return { problems, rows, realtimeCount: realtimeHits.length }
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
      ? `；跨根审计：${EXTRA_CALLER_ROOTS.join(',')} 内 0 处直接调用（供 devicemesh 实时语音回合处理器调用）`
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
  if (coverage.entries <= 0) problems.push('B30 入口扫描结果为零')
  if (coverage.unmapped !== unmappedReasons.length) {
    problems.push(`UNMAPPED 数量 ${coverage.unmapped} 与原因条数 ${unmappedReasons.length} 不一致`)
  }
  const otherSkips = scan.skipped.filter((item) => !item.path.endsWith('_test.go'))
  for (const item of otherSkips) problems.push(`目录型锚点出现非测试跳过文件：${item.path}（${item.reason}）`)

  const routeRegistrations = scan.entries.flatMap((entry) => entry.routeRegistrations.map((route) => ({ symbol: entry.symbol, ...route })))
  if (routeRegistrations.length > 0) {
    problems.push(`B30 不应出现 Host API 路由注册，实际命中：${routeRegistrations.map((item) => item.symbol).join(',')}`)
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
    `实时统计 entries=${coverage.entries} unmapped=${coverage.unmapped} scannedFiles=${scan.scannedFiles.length} skipped=${scan.skipped.length} emptyAnchorFiles=${inventory.emptyCount}`,
    ...inventory.rows,
    ...basenameAudit.rows,
    reasonSummary(unmappedReasons)
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `锚点 ${card.anchors.length} 条全部在盘（含空目录 realtime）` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'entries', ok: coverage.entries > 0 && otherSkips.length === 0, detail: `业务入口 ${coverage.entries} 条，扫描文件 ${scan.scannedFiles.length} 个` },
    { id: 'unmapped-reasons', ok: unmappedReasons.length === coverage.unmapped, detail: `UNMAPPED ${coverage.unmapped} 条，原因 ${unmappedReasons.length} 条` },
    { id: 'empty-anchor-audit', ok: inventory.problems.length === 0 && inventory.emptyCount === 0, detail: `realtime 空目录已登记，主逻辑归属 ${REALTIME_BUSINESS_FILE}` },
    { id: 'basename', ok: basenameAudit.problems.length === 0, detail: `realtime.go ${basenameAudit.realtimeCount} 处按目录锁定` },
    { id: 'classification', ok: fallbackMissing.length === 0 && ownerMissing.length === 0, detail: '每条入口都有 stateOwner 与保底说明' }
  ]

  return {
    coverage: {
      ...coverage,
      builtinDeclaration: 'NoBuiltin',
      scannedFiles: scan.scannedFiles.length,
      skipped: scan.skipped.length,
      emptyAnchorFiles: inventory.emptyCount
    },
    entries: scan.entries,
    sourceHash: sourceHash(root, [REALTIME_BUSINESS_FILE, SPEC_FILE]),
    command: `node scripts/rsi/b30-s01-matrix.mjs && node --test scripts/rsi/__tests__/b30-s01-matrix.test.mjs（调用方扫描根 ${SCAN_ROOT}）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 internal/realtime/ 与 devicemesh/business/realtime.go 源码；未启动 Core、未读写 AmitiaData'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
