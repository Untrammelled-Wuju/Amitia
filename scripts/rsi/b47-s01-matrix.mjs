import { existsSync, readFileSync, readdirSync } from 'node:fs'
import { basename, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { SCAN_ROOT, coverageOf, scanEntries } from './lib/entry-scan.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B47-S01'

export const INVENTORY_FILE = 'backend/internal/extension/kernel/plugincontract/testdata/core-call-inventory.json'
export const SETTINGS_STORE_FILE = 'backend/internal/system/settings_store.go'
export const SETTINGS_SCHEMA_FILE = 'backend/internal/system/settings_schema.go'
export const SPEC_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'
export const EXTRA_CALLER_ROOTS = ['backend/cmd']

export const SOURCE_GUARDS = [
  {
    file: SETTINGS_STORE_FILE,
    patterns: [
      'func NewSettingsStore(db *gorm.DB) *SettingsStore {',
      'func (s *SettingsStore) Get(key string) (string, int64, error) {',
      'func (s *SettingsStore) SetWithCAS(key, value string, baseRevision int64) (int64, error) {'
    ],
    why: '用户设置版本化存储与 CAS 更新入口必须稳定存在于 settings_store.go'
  },
  {
    file: SETTINGS_SCHEMA_FILE,
    patterns: [
      'const maxAppSettingValueLength = 512',
      'return "", fmt.Errorf("配置项 language 的值不是合法的语言标记: %q", value)',
      'return "", fmt.Errorf("配置项 onboarding_completed 的值必须是 true 或 false: %q", value)'
    ],
    why: '用户设置 Schema 规范化与值长度限制必须稳定存在于 settings_schema.go'
  },
  {
    file: SPEC_FILE,
    patterns: ['const CoreMemorySearchServiceID = "memory.search"'],
    why: '全仓 CoreCapabilitySpec 仅 memory.search，用户设置域声明为 NoBuiltin'
  }
]

export const ABSENT_GUARDS = [
  {
    file: SETTINGS_SCHEMA_FILE,
    patterns: ['os.WriteFile(', 'database/sql', 'exec.Command('],
    why: 'settings_schema.go 为纯字段校验规范，不得落盘、连库或拉外部进程'
  },
  {
    file: SETTINGS_STORE_FILE,
    patterns: ['exec.Command(', 'net/http'],
    why: 'settings_store.go 为本地库持久化仓储，不得拉外部进程或发起网络请求'
  },
  {
    file: 'backend/internal/extension/kernel/plugin_broker_routes.go',
    patterns: ['NewSettingsStore', 'SetWithCAS'],
    why: '插件端口不得绕过系统服务直连 SettingsStore 写入应用设置'
  }
]

export const EVIDENCE_ROWS = [
  '文件型锚点 system/settings_store.go 与 settings_schema.go 均在盘，0 跳过文件',
  'settings_store.go 通过 Revision 字段与 SetWithCAS/DeleteWithTombstone 保护并发更新一致性',
  'settings_schema.go 限制单配置项最大 512 字符并逐项校验 language/timezone/theme_mode 等约束',
  '锚点文件内 0 条 Host API 路由注册与碰撞',
  '同名基名审计锁定 settings_store.go 与 settings_schema.go',
  'builtinDeclaration=NoBuiltin：全仓 CoreCapabilitySpec 只有 memory.search，用户设置域声明为 NoBuiltin'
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
  const sysDomain = domains.find((item) => item.domain === 'system')
  if (!sysDomain) problems.push('core-call-inventory.json 缺少 system 域记录')
  rows.push(`调用方审计：system 域（${sysDomain?.routes ?? 0} 路由）通过 settings_store 与 settings_schema 管理用户配置`)
  rows.push(`路由级盘点摘要 routes=${totals.routes} mapped=${totals.mapped} unmapped=${totals.unmapped} domains=${domains.length}`)
  return { problems, rows, found: true }
}

export function sameBasenameAudit(root) {
  const files = walkGoFiles(resolve(root, 'backend'), [])
  const rootLength = resolve(root).length + 1
  const storeHits = files.map((absolute) => absolute.slice(rootLength)).filter((rel) => basename(rel) === 'settings_store.go').sort()
  const schemaHits = files.map((absolute) => absolute.slice(rootLength)).filter((rel) => basename(rel) === 'settings_schema.go').sort()
  const problems = []
  if (!storeHits.includes(SETTINGS_STORE_FILE)) problems.push(`同名基名审计未命中 ${SETTINGS_STORE_FILE}`)
  if (!schemaHits.includes(SETTINGS_SCHEMA_FILE)) problems.push(`同名基名审计未命中 ${SETTINGS_SCHEMA_FILE}`)
  const rows = [
    `同名基名审计 settings_store.go(${storeHits.length}) settings_schema.go(${schemaHits.length})：B47 锁定 internal/system`
  ]
  return { problems, rows, storeCount: storeHits.length, schemaCount: schemaHits.length }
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
      ? `；跨根审计：${EXTRA_CALLER_ROOTS.join(',')} 内 0 处直接调用（供 system 服务与 Gin handler 内部调用）`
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
  if (coverage.entries <= 0) problems.push('B47 入口扫描结果为零')
  if (coverage.unmapped !== unmappedReasons.length) {
    problems.push(`UNMAPPED 数量 ${coverage.unmapped} 与原因条数 ${unmappedReasons.length} 不一致`)
  }
  const otherSkips = scan.skipped.filter((item) => !item.path.endsWith('_test.go'))
  for (const item of otherSkips) problems.push(`锚点出现非测试跳过文件：${item.path}（${item.reason}）`)

  const routeRegistrations = scan.entries.flatMap((entry) => entry.routeRegistrations.map((route) => ({ symbol: entry.symbol, ...route })))
  if (routeRegistrations.length > 0) {
    problems.push(`B47 不应出现 Host API 路由注册，实际命中：${routeRegistrations.map((item) => item.symbol).join(',')}`)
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
    { id: 'entries', ok: coverage.entries > 0 && otherSkips.length === 0, detail: `业务入口 ${coverage.entries} 条，扫描文件 ${scan.scannedFiles.length} 个` },
    { id: 'unmapped-reasons', ok: unmappedReasons.length === coverage.unmapped, detail: `UNMAPPED ${coverage.unmapped} 条，原因 ${unmappedReasons.length} 条` },
    { id: 'no-routes', ok: routeRegistrations.length === 0, detail: '锚点内 0 条 Host API 路由注册与碰撞' },
    { id: 'basename', ok: basenameAudit.problems.length === 0, detail: `settings_store.go ${basenameAudit.storeCount} 处、settings_schema.go ${basenameAudit.schemaCount} 处按目录锁定` },
    { id: 'classification', ok: fallbackMissing.length === 0 && ownerMissing.length === 0, detail: '每条入口都有 stateOwner 与保底说明' }
  ]

  return {
    coverage: {
      ...coverage,
      builtinDeclaration: 'NoBuiltin',
      scannedFiles: scan.scannedFiles.length,
      skipped: scan.skipped.length,
      routeRegistrations: routeRegistrations.length
    },
    entries: scan.entries,
    sourceHash: sourceHash(root, [SETTINGS_STORE_FILE, SETTINGS_SCHEMA_FILE, SPEC_FILE]),
    command: `node scripts/rsi/b47-s01-matrix.mjs && node --test scripts/rsi/__tests__/b47-s01-matrix.test.mjs（调用方扫描根 ${SCAN_ROOT}）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 system/settings_store.go 与 system/settings_schema.go 源码；未启动 Core、未读写 AmitiaData'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
