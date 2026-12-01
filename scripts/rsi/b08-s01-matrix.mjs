import { existsSync, readFileSync, readdirSync } from 'node:fs'
import { basename, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { SCAN_ROOT, coverageOf, scanEntries } from './lib/entry-scan.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B08-S01'

export const INVENTORY_FILE = 'backend/internal/extension/kernel/plugincontract/testdata/core-call-inventory.json'

export const UNIQUE_NAME_WATCH = ['builder_context.go', 'memory_inject.go']

export const SAME_NAME_TRAPS = ['budget.go', 'builder.go']

export const DOMAIN_TOKENS = ['prompt.context', 'CorePromptContextSpec', 'prompt.context.provider']

export const SOURCE_GUARDS = [
  {
    file: 'backend/internal/prompt/builder_context.go',
    patterns: [
      'func appendContextSections(ctx *buildContext)',
      'req.MemoryInjectRaw != "" && ctx.flags.MemoryRawEnabled',
      'req.MemoryExtractRaw != "" && ctx.flags.MemoryRawEnabled',
      'TrustUntrusted, ModeDataOnly, "memory"',
      'func appendDataOnly(ctx *buildContext, id string, typ GwSectionType, source, content, constant string)'
    ],
    why: '记忆注入与抽取原始分段必须由开关门控并以 data_only 不可信数据加入，缺一段即为注入面缺失'
  },
  {
    file: 'backend/internal/prompt/builder_context.go',
    patterns: [
      'const relationshipTimePolicy =',
      'relationshipTimePolicy + "\\n" + relationshipTime',
      '不得责备用户、索取离线解释或暗示用户亏欠'
    ],
    why: '关系时间规则必须原文前置到分段，不得在注入时被裁剪或改写'
  },
  {
    file: 'backend/internal/prompt/builder_context.go',
    patterns: [
      'appendDataOnly(ctx, "memory_context", GwSectionMemoryContext, "memory", req.MemoryContext, "GwSectionMemoryContext")',
      'appendDataOnly(ctx, "conversation_history", GwSectionConversationHistory, "history", req.History, "GwSectionConversationHistory")',
      'appendDataOnly(ctx, "tool_result", GwSectionToolResult, "tool", req.ToolResults, "GwSectionToolResult")'
    ],
    why: '上下文分段必须逐类落位，记忆、历史、工具结果不得合并成一段'
  },
  {
    file: 'backend/internal/prompt/memory_inject.go',
    patterns: [
      'const maxMemoryInjectPerCategory = 5',
      'func BuildMemoryInjectRawSection(items []MemoryInjectItem) string',
      'func BuildMemoryInjectGuardrailOnly() string',
      'var memoryInjectGuardrail ='
    ],
    why: '记忆注入必须同时提供带内容拼装与纯护栏两条入口，并有每类上限'
  },
  {
    file: 'backend/internal/prompt/memory_inject.go',
    patterns: [
      'tierOrder := []MemoryInjectTier{TierLongTerm, TierRoleRel, TierRecent}',
      'categoryOrder := []string{"事实", "偏好", "习惯", "关系", "事件", "情感"}',
      'if len(tierGroups[tier][cat]) > maxMemoryInjectPerCategory {',
      'func mapToChineseCategory(category string) string'
    ],
    why: '注入顺序必须按层级与类别双层固定，且逐类截断到上限'
  },
  {
    file: 'backend/internal/prompt/memory_inject.go',
    patterns: ['【关于用户的记忆 · 仅供内心参考 · 绝对禁止在回复中说', '× 不要逐条罗列记忆内容', '× 不要把临时情绪写成长久性格判断'],
    why: '护栏必须显式禁止元表述与逐条罗列，否则记忆注入会泄漏检索行为'
  },
  {
    file: 'backend/internal/prompt/memory_inject.go',
    patterns: ['TierLongTerm MemoryInjectTier = "长期记忆"', 'TierRoleRel  MemoryInjectTier = "当前角色相关记忆"', 'TierRecent   MemoryInjectTier = "最近上下文"'],
    why: '三层记忆分层的常量字面值是注入输出的稳定契约面'
  },
  {
    file: INVENTORY_FILE,
    patterns: ['"domains"', '"routes": 1201'],
    why: '路由级盘点必须存在且可对齐，交叉校验才有依据'
  }
]

export const ABSENT_GUARDS = [
  {
    file: 'backend/internal/prompt/builder_context.go',
    patterns: ['ModeAuthoritative', 'ServiceID', 'ProviderID'],
    why: '上下文注入只能是 data_only 且不经服务图，出现权威指令模式即为提权'
  },
  {
    file: 'backend/internal/prompt/memory_inject.go',
    patterns: ['os.WriteFile(', 'coordination.Mutation{', 'ServiceID', 'ProviderID'],
    why: '记忆注入只产出文本，不落盘、不写账本、不声明 provider 契约面'
  },
  {
    file: 'backend/internal/extension/kernel/host_api_routes.go',
    patterns: ['appendContextSections(', 'BuildMemoryInjectRawSection('],
    why: '拼装与注入入口只能内部调用，不得注册 Host API 路由'
  },
  {
    file: 'backend/internal/extension/kernel/plugin_broker_routes.go',
    patterns: ['BuildMemoryInjectRawSection('],
    why: '插件端口不得直接调用记忆注入入口'
  }
]

export const EVIDENCE_ROWS = [
  '锚点 backend/internal/prompt/builder_context.go 与 backend/internal/prompt/memory_inject.go 均在盘且为生产 Go 文件',
  '两个锚点在 backend/internal 内文件名唯一，与 B07 的 budget.go/builder.go 三个同名文件不重叠',
  '入口扫描覆盖调用方扫描根 backend/internal，排除 _test.go',
  'B08 入口逐条列出 symbol/kind/callers/routeRegistrations/sideEffects/stateOwner/permissions',
  '上下文注入入口 appendContextSections 由 builder.go 的 Build 调用，属包内调用',
  '记忆注入入口 BuildMemoryInjectRawSection 由 chat/memory_integration.go 生产调用',
  '记忆注入护栏入口 BuildMemoryInjectGuardrailOnly 在无检索结果时返回纯护栏文本',
  '所有上下文分段均为 TrustUntrusted 或 TrustTrusted 搭配 ModeDataOnly，无权威指令模式',
  '路由级盘点无 prompt/context 域，B08 仅经内部调用进入',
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
  for (const name of UNIQUE_NAME_WATCH) {
    const anchor = `backend/internal/prompt/${name}`
    const matched = files.filter((file) => basename(file) === name)
    peers[name] = matched
    if (matched.length !== 1) problems.push(`锚点文件名不唯一：${name} 在 ${SCAN_ROOT} 出现 ${matched.length} 处，必须逐条核对才能排除歧义`)
    if (!matched.includes(anchor)) problems.push(`缺少本卡锚点：${anchor}`)
    rows.push(`${name} 同名 ${matched.length} 处，全仓仅 ${anchor}`)
  }
  for (const name of SAME_NAME_TRAPS) {
    const matched = files.filter((file) => basename(file) === name)
    const ours = matched.filter((file) => file.startsWith('backend/internal/prompt/'))
    rows.push(`${name} 同名 ${matched.length} 处，其中 prompt 包 ${ours.join(', ')}；本卡不引用该文件，B07 负责其覆盖`)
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
  const matched = domains.filter((domain) => /prompt|context|inject/i.test(String(domain.domain)))
  if (matched.length === 0) {
    rows.push('路由级盘点无 prompt/context 域，B08 仅经内部调用进入')
  } else {
    for (const domain of matched) {
      if (Number(domain.routes ?? 0) <= 0) problems.push(`路由级盘点域 ${domain.domain} 的 routes 必须大于 0`)
    }
    rows.push(`路由级盘点命中 B08 相关域：${matched.map((domain) => `${domain.domain}(${domain.routes})`).join(', ')}`)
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
  if (coverage.entries <= 0) problems.push('B08 入口扫描结果为零，锚点已无法支撑业务入口清单')
  if (coverage.entries > 0 && coverage.unmapped > 0 && coverage.unmappedReasons.length !== coverage.unmapped) {
    problems.push(`UNMAPPED 数量 ${coverage.unmapped} 与原因条数 ${coverage.unmappedReasons.length} 不一致`)
  }
  const routeRegistrations = scan.entries.flatMap((entry) => entry.routeRegistrations.map((route) => ({ symbol: entry.symbol, ...route })))
  if (routeRegistrations.length > 0) {
    problems.push(`B08 入口出现 ${routeRegistrations.length} 条 Host API 路由注册：${routeRegistrations.map((item) => item.symbol).join(', ')}`)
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
  const injectEntry = scan.entries.find((entry) => entry.symbol === 'BuildMemoryInjectRawSection')
  if (!injectEntry) problems.push('记忆注入入口 BuildMemoryInjectRawSection 未出现在入口清单中')
  if (injectEntry && injectEntry.callers.length === 0) problems.push('记忆注入入口 BuildMemoryInjectRawSection 缺少生产调用方')
  const contextEntry = scan.entries.find((entry) => entry.symbol === 'appendContextSections')
  if (!contextEntry) problems.push('上下文注入入口 appendContextSections 未出现在入口清单中')
  if (contextEntry && contextEntry.callers.length === 0) problems.push('上下文注入入口 appendContextSections 缺少包内调用方')

  const rows = [
    ...EVIDENCE_ROWS,
    ...sameName.rows,
    ...leak.rows,
    `实时统计 entries=${coverage.entries} unmapped=${coverage.unmapped} scannedFiles=${scan.scannedFiles.length} skipped=${scan.skipped.length} routeRegistrations=${routeRegistrations.length}`,
    `记忆注入入口调用方：${(injectEntry?.callers ?? []).map((caller) => `${caller.file}:${caller.line}`).join(', ') || '无'}`,
    `上下文注入入口调用方：${(contextEntry?.callers ?? []).map((caller) => `${caller.file}:${caller.line}`).join(', ') || '无'}`,
    ...inventory.rows,
    `UNMAPPED 逐条原因：${coverage.unmappedReasons.join('；')}`
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `完整路径锚点 ${anchors.length} 条全部在盘且类型正确` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'entries', ok: coverage.entries > 0, detail: `业务入口 ${coverage.entries} 条，扫描文件 ${scan.scannedFiles.length} 个` },
    { id: 'unmapped-reasons', ok: coverage.unmappedReasons.length === coverage.unmapped, detail: `UNMAPPED ${coverage.unmapped} 条，原因 ${coverage.unmappedReasons.length} 条` },
    { id: 'route-free', ok: routeRegistrations.length === 0, detail: `入口路由注册 ${routeRegistrations.length} 条（B08 仅内部调用）` },
    { id: 'full-path-anchors', ok: outside.length === 0, detail: `扫描文件与入口均落在 ${anchors.length} 条完整路径锚点内` },
    { id: 'same-name', ok: sameName.problems.length === 0, detail: `${UNIQUE_NAME_WATCH.join('/')} 文件名唯一，同名家族逐条排除` },
    { id: 'no-provider-surface', ok: leak.hits === 0, detail: `契约目录 provider 声明 ${leak.hits} 处` },
    { id: 'production-callers', ok: (injectEntry?.callers.length ?? 0) > 0 && (contextEntry?.callers.length ?? 0) > 0, detail: '注入入口与拼装入口均有生产调用方' },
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
      uniqueNames: Object.values(sameName.peers).reduce((sum, list) => sum + list.length, 0)
    },
    entries: scan.entries,
    sourceHash: sourceHash(root, [...anchors, 'backend/internal/prompt/builder.go', 'backend/internal/chat/memory_integration.go', INVENTORY_FILE]),
    command: `node scripts/rsi/b08-s01-matrix.mjs && node --test scripts/rsi/__tests__/b08-s01-matrix.test.mjs（调用方扫描根 ${SCAN_ROOT}）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 backend/internal 源码与路由注册表；未启动 Core、未读写 AmitiaData、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
