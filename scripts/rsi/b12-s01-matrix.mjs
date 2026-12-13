import { existsSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, runCard, sourceHash } from './lib/b-series.mjs'
import {
  FORBIDDEN_TOKEN_GROUPS,
  REQUIRED_TOKEN_GROUPS,
  RETIRED_PATHS,
  describeRetirement,
  replanRetirementInventory
} from './lib/replan-retirement.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B12-S01'

export const REPLAN_FILE = 'backend/internal/interaction/runtime_replan.go'

export const EVIDENCE_ROWS = [
  '原 B12「任务规划与重规划」以 RuntimePipeline.Replan 为唯一入口，R11-15 因休眠零调用整体删除 runtime_replan.go',
  `退役路径 ${RETIRED_PATHS.length} 条逐一确认不存在，不做字符串模糊匹配`,
  '孤儿符号按全仓生产 Go 文件扫描：RuntimeReplanResult/hasAchievedGoalsOnly/(*RuntimePipeline).Replan/Replanner 不得复活',
  '宿主与插件路由面禁用标识逐组扫描，缺锚点即报缺失而非静默跳过',
  '目标上下文 buildGoalContext/goalsForDecision、RuntimePipeline 本体与续跑 ReplanCount/MaxReplans 契约作为后继锚点保留',
  '本卡只做负向退役验收，不再执行已删实现的探针'
]

export function validateSource(root) {
  return replanRetirementInventory(root).problems
}

export function evaluate({ root }) {
  const inventory = replanRetirementInventory(root)
  const problems = [...inventory.problems]
  const checks = [
    { id: 'retired-paths', ok: inventory.retiredPaths.present.length === 0, detail: `退役路径 ${inventory.retiredPaths.total} 条全部缺席` },
    { id: 'orphan-symbols', ok: inventory.orphans.hits === 0, detail: `孤儿符号 ${inventory.orphans.symbols.length} 个生产引用命中 ${inventory.orphans.hits} 处` },
    { id: 'forbidden-tokens', ok: inventory.forbidden.hits === 0 && !problems.some((item) => item.includes('负向门禁锚点缺失')), detail: `${inventory.forbidden.files} 个生产文件禁用标识命中 ${inventory.forbidden.hits} 处` },
    { id: 'successor-anchors', ok: !problems.some((item) => item.includes('缺少必需标识') || item.includes('正向锚点缺失')), detail: `后继正向锚点 ${inventory.required.groups.length} 组全部命中` }
  ]
  return {
    coverage: {
      entries: inventory.entries,
      unmapped: 0,
      routeRegistrations: 0,
      builtinDeclaration: 'Retired'
    },
    entries: [],
    sourceHash: sourceHash(root, [
      ...RETIRED_PATHS.filter((file) => existsSync(resolve(root, file))),
      ...FORBIDDEN_TOKEN_GROUPS.map((group) => group.file),
      ...REQUIRED_TOKEN_GROUPS.map((group) => group.file)
    ]),
    command: 'node scripts/rsi/b12-s01-matrix.mjs && node --test scripts/rsi/__tests__/b12-s01-matrix.test.mjs（静态负向退役验收，不启动 Core）',
    checks,
    rows: [...EVIDENCE_ROWS, ...describeRetirement(inventory)],
    problems,
    isolationProof: '仅静态读取源码；未启动 Core、未读写 AmitiaData、未占用生产端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
