import { existsSync, readFileSync, readdirSync } from 'node:fs'
import { basename, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { SCAN_ROOT, coverageOf, scanEntries } from './lib/entry-scan.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B07-S01'

export const INVENTORY_FILE = 'backend/internal/extension/kernel/plugincontract/testdata/core-call-inventory.json'

export const SAME_NAME_WATCH = ['budget.go', 'builder.go']

export const DOMAIN_TOKENS = ['prompt.budget', 'CorePromptBudgetSpec', 'prompt.budget.provider']

export const PRODUCTION_CALLER_FILE = 'backend/internal/chat/prompt_budget.go'
export const EXPECTED_PRODUCTION_CALLERS = 1

export const SOURCE_GUARDS = [
  {
    file: 'backend/internal/prompt/budget.go',
    patterns: [
      'func ApplyBudget(ir IR, policy BudgetPolicy) IR',
      'remaining := policy.MaxPromptTokens',
      'policy.MaxPromptTokens = 2048',
      'func resolveSectionBudget(policy BudgetPolicy, section Section) SectionBudget',
      'func defaultSectionMinTokens(section Section) int',
      'func trimSectionTokens(section Section, tokenLimit int) Section'
    ],
    why: '上下文预算必须由总预算、分节解析、最低保留与裁剪四段组成，缺一段即入口缺失'
  },
  {
    file: 'backend/internal/prompt/budget.go',
    patterns: [
      '"low_priority_memory_trimmed"',
      '"old_history_trimmed"',
      '"low_confidence_context_trimmed"',
      'func makeTrimRecord(section Section, afterTokens int, reason string) TrimRecord'
    ],
    why: '裁剪原因必须按分节类型逐条留痕，审计记录不得被合并成固定文案'
  },
  {
    file: 'backend/internal/prompt/budget.go',
    patterns: ['func estimateTokens(content string) int', 'func isCJKRune(r rune) bool', 'func splitByApproxTokenLimit(content string, tokenLimit int) (string, string)'],
    why: '中文密集文本必须按 CJK 规则估算成本，否则预算对中文提示词失效'
  },
  {
    file: 'backend/internal/prompt/budget.go',
    patterns: ['func SortSectionsForBudget(sections []Section, policy BudgetPolicy) []Section', 'return left.Priority > right.Priority'],
    why: '预算前的排序必须按优先级降序稳定排序，裁剪顺序才有确定性'
  },
  {
    file: 'backend/internal/prompt/builder.go',
    patterns: [
      'func (b *Builder) Build(req BuildRequest) GwIR',
      'ctx := buildContext{req: req, flags: flags}',
      'appendPolicySections(&ctx)',
      'appendCharacterSections(&ctx)',
      'appendContextSections(&ctx)',
      'appendSanitizerSections(&ctx)',
      'appendProactiveSections(&ctx)',
      'appendUserAndTraceSections(&ctx)'
    ],
    why: '拼装入口必须按政策→角色→上下文→输出→主动→用户六段固定顺序推进'
  },
  {
    file: 'backend/internal/prompt/builder.go',
    patterns: ['type BuildRequest struct', 'MemoryContext             string', 'CurrentUserInput  string', 'DropEmptySections bool'],
    why: 'BuildRequest 是拼装域唯一输入面，上下文与当前输入字段不得消失'
  },
  {
    file: 'backend/internal/prompt/builder.go',
    patterns: ['if config.AppCfg != nil {', 'flags = config.AppCfg.Prompt'],
    why: '特性开关必须从配置读取，缺省为零值开关而不是全开'
  },
  {
    file: INVENTORY_FILE,
    patterns: ['"domains"', '"routes": 1199'],
    why: '路由级盘点必须存在且可对齐，交叉校验才有依据'
  }
]

export const ABSENT_GUARDS = [
  {
    file: 'backend/internal/prompt/budget.go',
    patterns: ['ServiceID', 'ProviderID', 'ContractHash'],
    why: '预算域不是服务图节点，不得出现 provider 契约面声明'
  },
  {
    file: 'backend/internal/prompt/builder.go',
    patterns: ['ServiceID', 'ProviderID', 'ContractHash'],
    why: '拼装域不是服务图节点，不得出现 provider 契约面声明'
  },
  {
    file: 'backend/internal/extension/kernel/host_api_routes.go',
    patterns: ['ApplyBudget(', 'SortSectionsForBudget('],
    why: '预算入口只能内部调用，不得注册 Host API 路由'
  },
  {
    file: 'backend/internal/extension/kernel/plugin_broker_routes.go',
    patterns: ['ApplyBudget('],
    why: '插件端口不得直接注册上下文预算入口'
  }
]

export const EVIDENCE_ROWS = [
  '锚点 backend/internal/prompt/budget.go 与 backend/internal/prompt/builder.go 均在盘且为生产 Go 文件',
  '锚点使用完整路径，execution/budget.go、mindruntime/budget.go、composition/builder.go、agentcontext/builder.go 的同名文件被逐条排除',
  '入口扫描覆盖调用方扫描根 backend/internal，排除 _test.go',
  'B07 入口逐条列出 symbol/kind/callers/routeRegistrations/sideEffects/stateOwner/permissions',
  '预算总入口 ApplyBudget 命中纯内存状态归属，未声明任何数据库权限',
  '分节预算解析 resolveSectionBudget 与最低保留 defaultSectionMinTokens 成对存在',
  '裁剪原因按 memory/history/worldbook 三类分节逐条留痕',
  '拼装入口 (*Builder).Build 按六段固定顺序推进，无路由注册',
  '路由级盘点无 prompt/budget 域，预算入口不注册 Host API，仅由 B08 在 chat/prompt_budget.go 内部调用',
  'builtinDeclaration=NoBuiltin：本域无 CoreCapabilitySpec，S02 逐条验证'
]

function walkGoFiles(root) {
  const base = resolve(root, SCAN_ROOT)
  const files = []
  if (!existsSync(base)) return files
  const pending = [base]
  while (pending.length > 0) {
    const current = pending.pop()
    for (const entry of readdirSync(current, { withFileTypes: true })) {
      const absolute = resolve(current, entry.name)
      if (entry.isDirectory()) {
        pending.push(absolute)
        continue
      }
      if (entry.isFile() && entry.name.endsWith('.go')) files.push(absolute)
    }
  }
  return files.sort()
}

export function sameNameAudit(root) {
  const rootLength = resolve(root).length + 1
  const files = walkGoFiles(root).map((absolute) => absolute.slice(rootLength))
  const problems = []
  const rows = []
  const peers = {}
  for (const name of SAME_NAME_WATCH) {
    const anchor = `backend/internal/prompt/${name}`
    const matched = files.filter((file) => basename(file) === name)
    peers[name] = matched
    if (matched.length <= 1) problems.push(`同名文件歧义校验失效：${name} 在 ${SCAN_ROOT} 只有 1 处，无法证明同义文件已被排除`)
    if (!matched.includes(anchor)) problems.push(`同名文件中缺少本卡锚点：${anchor}`)
    const others = matched.filter((file) => file !== anchor)
    rows.push(`${name} 同名 ${matched.length} 处，锚点 ${anchor}，已排除 ${others.join(', ')}`)
  }
  return { problems, rows, peers }
}

export function domainLeakScan(root) {
  const problems = []
  const rows = []
  const dirs = ['backend/internal/extension/kernel/plugincontract', 'backend/internal/extension/kernel/coreadapter']
  const rootLength = resolve(root).length + 1
  let hits = 0
  for (const dir of dirs) {
    const absolute = resolve(root, dir)
    if (!existsSync(absolute)) continue
    for (const file of walkGoFiles(root).filter((item) => item.startsWith(absolute))) {
      const text = readFileSync(file, 'utf8')
      for (const token of DOMAIN_TOKENS) {
        if (text.includes(token)) {
          hits += 1
          problems.push(`契约目录出现本域 provider 声明：${file.slice(rootLength)} 含 ${token}`)
        }
      }
    }
  }
  rows.push(`契约目录 provider 声明命中 ${hits} 处（plugincontract 与 coreadapter 均无本域 spec/adapter）`)
  return { problems, rows, hits }
}

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function crossCheckInventory(root) {
  const problems = []
  const rows = []
  const path = resolve(root, INVENTORY_FILE)
  if (!existsSync(path)) return { problems: [`路由级盘点缺失：${INVENTORY_FILE}`], rows, found: false, domains: [] }
  const inventory = JSON.parse(readFileSync(path, 'utf8'))
  const domains = Array.isArray(inventory.domains) ? inventory.domains : []
  const totals = { routes: Number(inventory.routes ?? 0), mapped: Number(inventory.mapped ?? 0), unmapped: Number(inventory.unmapped ?? 0) }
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
  const matched = domains.filter((domain) => /prompt|budget|builder/i.test(String(domain.domain)))
  if (matched.length === 0) {
    rows.push('路由级盘点无 prompt/budget 域，B07 仅经内部调用进入')
  } else {
    for (const domain of matched) {
      if (Number(domain.routes ?? 0) <= 0) problems.push(`路由级盘点域 ${domain.domain} 的 routes 必须大于 0`)
    }
    rows.push(`路由级盘点命中 B07 相关域：${matched.map((domain) => `${domain.domain}(${domain.routes})`).join(', ')}`)
  }
  rows.push(`路由级盘点摘要 routes=${totals.routes} mapped=${totals.mapped} unmapped=${totals.unmapped} domains=${domains.length}`)
  return { problems, rows, found: matched.length > 0, domains: matched, totals }
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const anchors = card.anchors
  const problems = [...validateSource(root), ...anchorProblems(root, card)]
  const scan = scanEntries(root, anchors)
  const coverage = coverageOf(scan)
  if (coverage.entries <= 0) problems.push('B07 入口扫描结果为零，锚点已无法支撑业务入口清单')
  if (coverage.entries > 0 && coverage.unmapped > 0 && coverage.unmappedReasons.length !== coverage.unmapped) {
    problems.push(`UNMAPPED 数量 ${coverage.unmapped} 与原因条数 ${coverage.unmappedReasons.length} 不一致`)
  }
  const routeRegistrations = scan.entries.flatMap((entry) => entry.routeRegistrations.map((route) => ({ symbol: entry.symbol, ...route })))
  if (routeRegistrations.length > 0) {
    problems.push(`B07 入口出现 ${routeRegistrations.length} 条 Host API 路由注册：${routeRegistrations.map((item) => item.symbol).join(', ')}`)
  }
  if (scan.scannedFiles.length < anchors.length) problems.push(`锚点扫描文件数 ${scan.scannedFiles.length} 少于锚点数 ${anchors.length}`)
  const rootLength = resolve(root).length + 1
  const relativeScanned = scan.scannedFiles.map((file) => (file.startsWith(resolve(root)) ? file.slice(rootLength) : file))
  const outside = [...new Set([...relativeScanned, ...scan.entries.map((entry) => entry.file)])].filter((file) => !anchors.includes(file))
  if (outside.length > 0) problems.push(`入口扫描越出完整路径锚点：${outside.join(', ')}`)
  const sameName = sameNameAudit(root)
  problems.push(...sameName.problems)
  const leak = domainLeakScan(root)
  problems.push(...leak.problems)
  const inventory = crossCheckInventory(root)
  problems.push(...inventory.problems)
  const fallbackMissing = scan.entries.filter((entry) => !entry.fallback || entry.fallback.length === 0)
  if (fallbackMissing.length > 0) problems.push(`入口缺少保底说明：${fallbackMissing.map((entry) => entry.symbol).join(', ')}`)
  const ownerMissing = scan.entries.filter((entry) => !entry.stateOwner || !entry.stateOwner.includes('@'))
  if (ownerMissing.length > 0) problems.push(`入口缺少 stateOwner：${ownerMissing.map((entry) => entry.symbol).join(', ')}`)
  const budgetEntry = scan.entries.find((entry) => entry.symbol === 'ApplyBudget')
  if (!budgetEntry) problems.push('预算总入口 ApplyBudget 未出现在入口清单中')
  if (budgetEntry && budgetEntry.routeRegistrations.length > 0) {
    problems.push(`预算总入口 ApplyBudget 出现 ${budgetEntry.routeRegistrations.length} 条 Host API 路由注册，预算入口只能内部调用`)
  }
  if (budgetEntry && budgetEntry.callers.length !== EXPECTED_PRODUCTION_CALLERS) {
    problems.push(`预算总入口 ApplyBudget 生产调用方应为 ${EXPECTED_PRODUCTION_CALLERS} 处（B08 接入的 ${PRODUCTION_CALLER_FILE}），实际 ${budgetEntry.callers.length} 处，接线结论需重核`)
  }
  if (budgetEntry && budgetEntry.callers.some((caller) => caller.file !== PRODUCTION_CALLER_FILE)) {
    problems.push(`预算总入口 ApplyBudget 的生产调用方必须落在 ${PRODUCTION_CALLER_FILE}，实际还命中 ${budgetEntry.callers.filter((caller) => caller.file !== PRODUCTION_CALLER_FILE).map((caller) => `${caller.file}:${caller.line}`).join(', ')}`)
  }

  const rows = [
    ...EVIDENCE_ROWS,
    ...sameName.rows,
    ...leak.rows,
    `实时统计 entries=${coverage.entries} unmapped=${coverage.unmapped} scannedFiles=${scan.scannedFiles.length} skipped=${scan.skipped.length} routeRegistrations=${routeRegistrations.length}`,
    `预算总入口 ApplyBudget 生产调用方 ${budgetEntry?.callers.length ?? 0} 处：B08 已接入 ${PRODUCTION_CALLER_FILE}，仍不注册 Host API`,
    ...inventory.rows,
    `UNMAPPED 逐条原因：${coverage.unmappedReasons.join('；')}`
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `完整路径锚点 ${anchors.length} 条全部在盘且类型正确` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'entries', ok: coverage.entries > 0, detail: `业务入口 ${coverage.entries} 条，扫描文件 ${scan.scannedFiles.length} 个` },
    { id: 'unmapped-reasons', ok: coverage.unmappedReasons.length === coverage.unmapped, detail: `UNMAPPED ${coverage.unmapped} 条，原因 ${coverage.unmappedReasons.length} 条` },
    { id: 'route-free', ok: routeRegistrations.length === 0, detail: `入口路由注册 ${routeRegistrations.length} 条（B07 仅内部调用）` },
    {
      id: 'production-wiring',
      ok: budgetEntry?.callers.length === EXPECTED_PRODUCTION_CALLERS && budgetEntry.callers.every((caller) => caller.file === PRODUCTION_CALLER_FILE),
      detail: `ApplyBudget 生产调用方 ${budgetEntry?.callers.length ?? 0} 处，全部落在 ${PRODUCTION_CALLER_FILE}`
    },
    { id: 'full-path-anchors', ok: outside.length === 0, detail: `扫描文件与入口均落在 ${anchors.length} 条完整路径锚点内` },
    { id: 'same-name', ok: sameName.problems.length === 0, detail: `${SAME_NAME_WATCH.join('/')} 同名文件已逐条排除` },
    { id: 'no-provider-surface', ok: leak.hits === 0, detail: `契约目录 provider 声明 ${leak.hits} 处` },
    { id: 'inventory', ok: inventory.problems.length === 0, detail: inventory.found ? `路由级盘点命中 ${inventory.domains.length} 个相关域` : '路由级盘点无该域，仅经内部调用进入' },
    { id: 'classification', ok: fallbackMissing.length === 0 && ownerMissing.length === 0, detail: '每条入口都有 stateOwner 与保底说明' }
  ]

  return {
    coverage: {
      ...coverage,
      builtinDeclaration: 'NoBuiltin',
      scannedFiles: scan.scannedFiles.length,
      skipped: scan.skipped.length,
      routeRegistrations: routeRegistrations.length,
      sameNameFiles: Object.values(sameName.peers).reduce((sum, list) => sum + list.length, 0)
    },
    entries: scan.entries,
    sourceHash: sourceHash(root, [...anchors, 'backend/internal/prompt/builder_policy.go', INVENTORY_FILE]),
    command: `node scripts/rsi/b07-s01-matrix.mjs && node --test scripts/rsi/__tests__/b07-s01-matrix.test.mjs（调用方扫描根 ${SCAN_ROOT}）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 backend/internal 源码与路由注册表；未启动 Core、未读写 AmitiaData、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
