import { existsSync, readFileSync, readdirSync } from 'node:fs'
import { resolve } from 'node:path'

// R11-15 已将休眠零调用的 internal/interaction/runtime_replan.go 删除。
// B12「任务规划与重规划」随之改为负向退役验收：确认实现缺席、符号无生产引用，
// 并把仍存活的目标上下文/续跑契约作为后继锚点。
export const RETIRED_PATHS = [
  'backend/internal/interaction/runtime_replan.go',
  'backend/internal/interaction/runtime_replan_test.go'
]

export const ORPHAN_SYMBOLS = [
  'RuntimeReplanResult',
  'RuntimeReplanInput',
  'hasAchievedGoalsOnly',
  '(*RuntimePipeline).Replan',
  'Replanner'
]

// 这些生产文件不得再出现重规划标识；缺文件按“负向门禁锚点缺失”处理，不静默跳过。
export const FORBIDDEN_TOKEN_GROUPS = [
  {
    file: 'backend/internal/extension/kernel/host_api_routes.go',
    tokens: ['RuntimeReplanResult', 'RuntimeReplan', 'Replanner'],
    why: '重规划只能经内部调用进入，Host API 不得注册入口'
  },
  {
    file: 'backend/internal/extension/kernel/plugin_broker_routes.go',
    tokens: ['RuntimeReplanResult', 'RuntimeReplan', 'Replanner'],
    why: '插件端口不得直接注册重规划入口'
  },
  {
    file: 'backend/cmd/server/router.go',
    tokens: ['RuntimeReplanResult', 'ReplanHost', 'RegisterRuntimeReplan'],
    why: '宿主启动不得接线重规划 Provider'
  },
  {
    file: 'backend/internal/migration/baseline.sql',
    tokens: ['runtime_replan'],
    why: '新库 baseline 不得创建重规划专用表或列'
  }
]

// 重规划删除后仍必须存活的相邻契约（目标上下文与续跑计数）。
export const REQUIRED_TOKEN_GROUPS = [
  {
    file: 'backend/internal/interaction/runtime_goal.go',
    tokens: [
      'type RuntimeGoalContext struct',
      'func (p *RuntimePipeline) buildGoalContext(',
      'func goalsForDecision(goalCtx RuntimeGoalContext) []decision.Goal'
    ],
    why: '目标上下文合成与决策取目标出口仍须存在'
  },
  {
    file: 'backend/internal/interaction/runtime_pipeline.go',
    tokens: ['type RuntimePipeline struct', 'func NewRuntimePipeline('],
    why: '运行时管线本体仍须存在'
  },
  {
    file: 'backend/internal/decision/continuation.go',
    tokens: ['ReplanCount   int', 'MaxReplans            int', 'func EvaluateContinuation('],
    why: '续跑次数与上限仍是重规划语义的残留输入契约'
  },
  {
    file: 'backend/internal/interaction/runtime_decision.go',
    tokens: ['Goals:              goalsForDecision(goalContext)', 'Goals:      goalsForDecision(goalContext)'],
    why: '决策请求仍须携带同一份目标上下文'
  }
]

function isFilePresent(root, file) {
  return existsSync(resolve(root, file))
}

export function readSource(root, file) {
  const absolute = resolve(root, file)
  if (!existsSync(absolute)) return null
  return readFileSync(absolute, 'utf8')
}

export function findTokenHits(source, tokens) {
  const hits = []
  const lines = String(source).split('\n')
  for (const token of tokens) {
    for (let index = 0; index < lines.length; index += 1) {
      if (lines[index].includes(token)) hits.push({ token, line: index + 1, text: lines[index].trim() })
    }
  }
  return hits
}

export function retiredPathProblems(root) {
  const problems = []
  const present = []
  for (const path of RETIRED_PATHS) {
    if (existsSync(resolve(root, path))) {
      present.push(path)
      problems.push(`已退役实现仍存在：${path}`)
    }
  }
  return { problems, present }
}

export function orphanSymbolProblems(root) {
  const problems = []
  const symbols = []
  const backendRoot = resolve(root, 'backend')
  const files = []
  const pending = [backendRoot]
  while (pending.length > 0) {
    const current = pending.pop()
    let entries = []
    try {
      entries = readdirSync(current, { withFileTypes: true })
    } catch {
      continue
    }
    for (const entry of entries) {
      const absolute = resolve(current, entry.name)
      if (entry.isDirectory()) {
        if (entry.name === 'node_modules' || entry.name.startsWith('.')) continue
        pending.push(absolute)
        continue
      }
      if (entry.name.endsWith('.go')) files.push(absolute)
    }
  }
  for (const symbol of ORPHAN_SYMBOLS) {
    const hits = files
      .filter((file) => !file.endsWith('_test.go'))
      .filter((file) => readFileSync(file, 'utf8').includes(symbol))
      .map((file) => file.slice(backendRoot.length + 1))
    if (hits.length > 0) problems.push(`已退役符号仍有生产引用：${symbol} -> ${hits.join(',')}`)
    symbols.push({ symbol, hits: hits.length })
  }
  return { problems, symbols }
}

export function forbiddenTokenProblems(root) {
  const problems = []
  const groups = []
  let checkedFiles = 0
  for (const group of FORBIDDEN_TOKEN_GROUPS) {
    if (!isFilePresent(root, group.file)) {
      problems.push(`负向门禁锚点缺失：${group.file}`)
      continue
    }
    checkedFiles += 1
    const hits = findTokenHits(readSource(root, group.file), group.tokens)
    for (const hit of hits) problems.push(`${group.file}:${hit.line} 仍含禁用标识 ${hit.token}（${group.why}）`)
    groups.push({ file: group.file, tokens: group.tokens.length, hits: hits.length })
  }
  return { problems, groups, checkedFiles }
}

export function requiredTokenProblems(root) {
  const problems = []
  const groups = []
  for (const group of REQUIRED_TOKEN_GROUPS) {
    if (!isFilePresent(root, group.file)) {
      problems.push(`正向锚点缺失：${group.file}`)
      continue
    }
    const source = String(readSource(root, group.file))
    const missing = group.tokens.filter((token) => !source.includes(token))
    for (const token of missing) problems.push(`${group.file} 缺少必需标识 ${token}（${group.why}）`)
    groups.push({ file: group.file, missing })
  }
  return { problems, groups }
}

export function replanRetirementInventory(root) {
  const paths = retiredPathProblems(root)
  const orphans = orphanSymbolProblems(root)
  const forbidden = forbiddenTokenProblems(root)
  const required = requiredTokenProblems(root)
  const problems = [...paths.problems, ...orphans.problems, ...forbidden.problems, ...required.problems]
  const entries =
    RETIRED_PATHS.length +
    ORPHAN_SYMBOLS.length +
    forbidden.groups.length +
    required.groups.length
  return {
    entries,
    problems,
    retiredPaths: { total: RETIRED_PATHS.length, present: paths.present },
    orphans: { symbols: orphans.symbols, hits: orphans.symbols.reduce((sum, item) => sum + item.hits, 0) },
    forbidden: { files: forbidden.checkedFiles, groups: forbidden.groups, hits: forbidden.groups.reduce((sum, item) => sum + item.hits, 0) },
    required: { groups: required.groups }
  }
}

export function describeRetirement(inventory) {
  const rows = [
    `退役路径 ${inventory.retiredPaths.total} 条全部缺席（现存 ${inventory.retiredPaths.present.length}）`,
    `孤儿符号 ${inventory.orphans.symbols.length} 个生产引用命中 ${inventory.orphans.hits} 处`,
    `禁用标识扫描 ${inventory.forbidden.files} 个生产文件 / ${inventory.forbidden.groups.length} 组，命中 ${inventory.forbidden.hits} 处`,
    `后继正向锚点 ${inventory.required.groups.length} 组全部命中`
  ]
  for (const group of inventory.forbidden.groups) rows.push(`${group.file} 禁用标识 ${group.tokens} 个，命中 ${group.hits}`)
  for (const group of inventory.required.groups) rows.push(`${group.file} 必需标识 ${group.missing.length === 0 ? '全部命中' : `缺失 ${group.missing.join('/')}`}`)
  return rows
}
