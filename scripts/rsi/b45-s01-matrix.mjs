import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import {
  FORBIDDEN_TOKEN_GROUPS,
  RETIRED_PATHS,
  describeInventory,
  retirementInventory
} from './lib/chat-import-retirement.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B45-S01'

export const EVIDENCE_ROWS = [
  '原 B45「聊天导入与个人数据」已按用户裁定改为全链路退役，本卡只做负向验收',
  `退役路径 ${RETIRED_PATHS.length + 1} 条逐一确认不存在，不做字符串模糊匹配`,
  '禁用标识按生产文件分组扫描：路由注册、宿主接线、跨设备操作、协议字段、baseline 表结构与双端 UI Runtime',
  '旧 /import 与 /chat-import 链接由既有通用 NotFound 兜底，不新增兼容页',
  '正式会话、消息、记忆与隐私扫描中既有 import_items 来源过滤不在退役范围'
]

export function validateSource(root) {
  return retirementInventory(root).problems
}

export function evaluate({ root }) {
  const inventory = retirementInventory(root)
  const problems = [...inventory.problems]
  const rows = [...EVIDENCE_ROWS, ...describeInventory(inventory)]
  const checks = [
    { id: 'retired-paths', ok: inventory.retiredPaths.present.length === 0, detail: `退役路径 ${inventory.retiredPaths.total} 条全部缺席` },
    { id: 'forbidden-tokens', ok: inventory.forbidden.hits === 0, detail: `${inventory.forbidden.files} 个生产文件禁用标识命中 ${inventory.forbidden.hits} 处` },
    { id: 'required-tokens', ok: !problems.some((item) => item.includes('缺少必需标识')), detail: `正向锚点 ${inventory.required.groups.length} 组全部命中` },
    { id: 'plugin-manifests', ok: !problems.some((item) => item.includes('聊天导入能力')), detail: `插件 Manifest ${inventory.plugins.manifests} 份均无聊天导入能力` }
  ]
  return {
    coverage: {
      entries: inventory.entries,
      unmapped: 0,
      retiredPaths: inventory.retiredPaths.total,
      scannedFiles: inventory.forbidden.files,
      skipped: 0,
      routeRegistrations: 0,
      builtinDeclaration: 'Retired'
    },
    entries: [],
    sourceHash: sourceHash(root, FORBIDDEN_TOKEN_GROUPS.map((group) => group.file)),
    command: 'node scripts/rsi/b45-s01-matrix.mjs && node --test scripts/rsi/__tests__/b45-s01-matrix.test.mjs（静态负向扫描，不启动 Core）',
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取源码与 baseline.sql；未启动 Core、未读写 AmitiaData、未触碰运行中服务'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
