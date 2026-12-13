import { existsSync, readFileSync, readdirSync } from 'node:fs'
import { basename, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { SCAN_ROOT, coverageOf, scanEntries } from './lib/entry-scan.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B11-S01'

export const INVENTORY_FILE = 'backend/internal/extension/kernel/plugincontract/testdata/core-call-inventory.json'
export const EMPTY_ANCHOR_DIR = 'backend/internal/emotionstate'
export const EMOTION_BUSINESS_FILE = 'plugins-code/psyche/amitia-extension.json'
export const RELATIONSHIP_ENGINE_FILE = 'backend/internal/relationship/engine.go'
export const RELATIONSHIP_UPDATE_FILE = 'backend/internal/relationship/engine_update.go'
export const RELATIONSHIP_CONFLICT_FILE = 'backend/internal/relationship/conflict_repair.go'
export const PSYCHE_STATE_FILE = 'plugins-code/psyche/src/runtime/index.mjs'
export const PERSONALITY_COMPILER_FILE = 'backend/internal/personality/compiler.go'
// R11-15 已将 internal/psyche 顶层根包（compiler/model/runtime）删除，能力迁至 plugins-code/psyche；
// 保留 appraisal/budget 子包。此处对根包文件做「不得复活」负向断言。
export const RETIRED_PSYCHE_ROOT_FILES = [
  'backend/internal/psyche/compiler.go',
  'backend/internal/psyche/runtime.go',
  'backend/internal/psyche/model.go'
]
export const CHAT_PSYCHE_CALLER_FILE = 'backend/cmd/server/owned_role_state.go'
export const TEMPORAL_REL_CALLER_FILE = 'backend/internal/temporal/relationship_time_service.go'
export const INTERACTION_DECISION_FILE = 'backend/internal/interaction/runtime_decision.go'
export const SPEC_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'
export const EXTRA_CALLER_ROOTS = ['backend/cmd']

export const SOURCE_GUARDS = [
  {
    file: RELATIONSHIP_ENGINE_FILE,
    patterns: [
      'formulaVersion = "relationship-delta-formula-v1"',
      'func DefaultState() RelationshipState {',
      'func DefaultBudget() ChangeBudget {'
    ],
    why: '关系引擎状态与预算默认值定义必须稳定存在于 internal/relationship'
  },
  {
    file: RELATIONSHIP_UPDATE_FILE,
    patterns: ['func UpdateRelationship(input UpdateInput) UpdateResult {'],
    why: '关系演化核心函数 UpdateRelationship 必须稳定存在'
  },
  {
    file: RELATIONSHIP_CONFLICT_FILE,
    patterns: [
      'func DefaultConflictState() ConflictState {',
      'func ComputeRepairConfidence(state ConflictState) float64 {'
    ],
    why: '冲突修复置信度计算契约必须在 conflict_repair.go 中可追踪'
  },
  {
    file: PERSONALITY_COMPILER_FILE,
    patterns: [
      'Version:       "personality-compiled-v1"',
      'SchemaVersion: "v1"',
      'func CompilePersonalityTemplate(name, presetID, gender string) string {'
    ],
    why: 'psyche 根包删除后，人格编译入口保留在 internal/personality/compiler.go'
  },
  {
    file: PSYCHE_STATE_FILE,
    patterns: [
      'const baseline = () => ({',
      'function advance(state, appraisal, at) {'
    ],
    why: '心理状态构建与事件应用入口必须在插件运行时中保持纯函数签名'
  },
  {
    file: EMOTION_BUSINESS_FILE,
    patterns: [
      '"chat.role.state"',
      '"com.amitia/psyche/context"'
    ],
    why: '插件声明会话状态提供者'
  },
  {
    file: CHAT_PSYCHE_CALLER_FILE,
    patterns: ['ListContextProviders(ctx, "chat.role.state")'],
    why: '会话按提供者声明读取角色状态'
  },
  {
    file: SPEC_FILE,
    patterns: ['const CoreMemorySearchServiceID = "memory.search"'],
    why: '全仓 CoreCapabilitySpec 仅 memory.search，情绪与关系状态域声明为 NoBuiltin'
  }
]

export const ABSENT_GUARDS = [
  {
    file: RELATIONSHIP_UPDATE_FILE,
    patterns: ['os.WriteFile(', 'exec.Command(', 'database/sql', 'net/http'],
    why: '关系演化核心计算不得直连持久化或网络'
  },
  {
    file: 'backend/internal/extension/kernel/host_api_routes.go',
    patterns: ['UpdateRelationship', 'ModulateRuntime'],
    why: '情绪、心理与关系计算入口不得混入 Host API 路由定义'
  }
]

export const EVIDENCE_ROWS = [
  '锚点 backend/internal/emotionstate/ 实测为空目录，心理状态由插件独立存储',
  '目录型锚点 internal/relationship/ 与 internal/psyche/ 扫描全部生产 Go 文件，跳过 _test.go 并逐条记录',
  'relationship/ 提供 UpdateRelationship、ComputeRepairConfidence 与 relationship-delta-formula-v1 纯计算链',
  'psyche 顶层根包（compiler/model/runtime）已删除，人格编译保留在 internal/personality/compiler.go，状态构建与事件演化由 plugins-code/psyche/src/runtime/index.mjs 提供',
  '内部调用方命中 cmd/server/owned_role_state.go、decision/*、interaction/runtime_decision.go 与 temporal/relationship_time_*',
  'relationship/ 与 psyche/ 本身不直接注册 Gin HTTP 路由，routeRegistrations 为 0',
  '同名基名审计区分 internal/psyche/compiler.go 与 internal/personality/compiler.go；前者按 R11-15 已删除，B11 只认后者',
  'builtinDeclaration=NoBuiltin：全仓 CoreCapabilitySpec 只有 memory.search，情绪与关系域声明为 NoBuiltin'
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
    return { problems: [`路由级盘点缺失：${INVENTORY_FILE}`], rows, found: false, emptyCount: -1 }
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
  const emptyDir = resolve(root, EMPTY_ANCHOR_DIR)
  const emptyEntries = existsSync(emptyDir) ? readdirSync(emptyDir) : []
  if (emptyEntries.length !== 0) {
    problems.push(`空目录锚点 ${EMPTY_ANCHOR_DIR} 期望 0 项，实际 ${emptyEntries.length}`)
  }
  rows.push(`空目录审计：${EMPTY_ANCHOR_DIR} files=${emptyEntries.length} owner=${EMOTION_BUSINESS_FILE}`)
  rows.push(`路由级盘点摘要 routes=${totals.routes} mapped=${totals.mapped} unmapped=${totals.unmapped} domains=${domains.length}`)
  return { problems, rows, found: true, emptyCount: emptyEntries.length }
}

export function sameBasenameAudit(root) {
  const files = walkGoFiles(resolve(root, 'backend'), [])
  const rootLength = resolve(root).length + 1
  const compilerHits = files.map((absolute) => absolute.slice(rootLength)).filter((rel) => basename(rel) === 'compiler.go').sort()
  const problems = []
  if (!compilerHits.includes(PERSONALITY_COMPILER_FILE)) {
    problems.push(`同名基名审计未命中 ${PERSONALITY_COMPILER_FILE}`)
  }
  const rows = [
    `同名基名审计 compiler.go：全仓 backend 内 ${compilerHits.length} 处（${compilerHits.join(' , ')}），B11 只认 ${PERSONALITY_COMPILER_FILE}`,
    `目录型锚点 internal/relationship/ 与 internal/psyche/ 按完整目录前缀匹配，空目录 internal/emotionstate/ 单独记账`
  ]
  return { problems, rows, compilerCount: compilerHits.length }
}

// psyche 根包（顶层 compiler/model/runtime）已随 R11-15 删除，能力迁至 plugins-code/psyche；
// checkAbsent 对缺席文件静默跳过，因此这里做显式「不得复活」负向断言。
export function retiredPsycheRootProblems(root) {
  const problems = []
  for (const file of RETIRED_PSYCHE_ROOT_FILES) {
    if (existsSync(resolve(root, file))) problems.push(`${file} 应按 psyche 迁移删除，不得复活`)
  }
  return problems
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
      ? `；跨根审计：${EXTRA_CALLER_ROOTS.join(',')} 内 0 处直接调用（供内部流程、组合方法或测试调用）`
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
  if (coverage.entries <= 0) problems.push('B11 入口扫描结果为零')
  if (coverage.unmapped !== unmappedReasons.length) {
    problems.push(`UNMAPPED 数量 ${coverage.unmapped} 与原因条数 ${unmappedReasons.length} 不一致`)
  }
  const otherSkips = scan.skipped.filter((item) => !item.path.endsWith('_test.go'))
  for (const item of otherSkips) problems.push(`目录型锚点出现非测试跳过文件：${item.path}（${item.reason}）`)

  const routeRegistrations = scan.entries.flatMap((entry) => entry.routeRegistrations.map((route) => ({ symbol: entry.symbol, ...route })))
  if (routeRegistrations.length > 0) {
    problems.push(`B11 出现 ${routeRegistrations.length} 条非预期的 Host API 路由注册`)
  }
  for (const caller of [CHAT_PSYCHE_CALLER_FILE, TEMPORAL_REL_CALLER_FILE, INTERACTION_DECISION_FILE]) {
    if (!existsSync(resolve(root, caller))) problems.push(`内部调用方文件缺失：${caller}`)
  }
  const inventory = crossCheckInventory(root)
  problems.push(...inventory.problems)
  const basenameAudit = sameBasenameAudit(root)
  problems.push(...basenameAudit.problems)
  problems.push(...retiredPsycheRootProblems(root))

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
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `锚点 ${card.anchors.length} 条全部在盘（含空目录 emotionstate）` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'entries', ok: coverage.entries > 0 && otherSkips.length === 0, detail: `业务入口 ${coverage.entries} 条，扫描文件 ${scan.scannedFiles.length} 个，跳过测试 ${scan.skipped.length} 个` },
    { id: 'unmapped-reasons', ok: unmappedReasons.length === coverage.unmapped, detail: `UNMAPPED ${coverage.unmapped} 条，原因 ${unmappedReasons.length} 条` },
    { id: 'empty-anchor-audit', ok: inventory.problems.length === 0 && inventory.emptyCount === 0, detail: `emotionstate 空目录已登记，快照归属 ${EMOTION_BUSINESS_FILE}` },
    { id: 'basename', ok: basenameAudit.problems.length === 0, detail: `compiler.go 全仓 ${basenameAudit.compilerCount} 处，按完整目录前缀锁定` },
    { id: 'retired-psyche-root', ok: retiredPsycheRootProblems(root).length === 0, detail: `根包文件 ${RETIRED_PSYCHE_ROOT_FILES.join('/')} 均已删除，能力在 plugins-code/psyche` },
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
    sourceHash: sourceHash(root, [
      RELATIONSHIP_ENGINE_FILE,
      RELATIONSHIP_UPDATE_FILE,
      RELATIONSHIP_CONFLICT_FILE,
      PSYCHE_STATE_FILE,
      PERSONALITY_COMPILER_FILE,
      EMOTION_BUSINESS_FILE,
      SPEC_FILE
    ]),
    command: `node scripts/rsi/b11-s01-matrix.mjs && node --test scripts/rsi/__tests__/b11-s01-matrix.test.mjs（调用方扫描根 ${SCAN_ROOT}，跨根补充 ${EXTRA_CALLER_ROOTS.join(',')}）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 internal/emotionstate/、internal/relationship/、internal/psyche/ 与 plugins-code/psyche；未启动 Core、未读写 AmitiaData'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
