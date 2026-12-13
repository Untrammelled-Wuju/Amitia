import { createHash } from 'node:crypto'
import { existsSync, mkdirSync, readFileSync, statSync, writeFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

export const B_SERIES_SCHEMA_VERSION = 1

export const B_SERIES_ROOT = 'artifacts/rsi/b-series'

export const EXIT_FACES = Object.freeze({
  MATRIX: 240,
  CONTRACT: 241,
  CANDIDATE: 242,
  E2E: 243,
  EVIDENCE: 244,
  ISOLATION: 245,
  PRODUCTION: 246,
  TIMEOUT: 247,
  AGGREGATE: 248,
  REGISTRY: 249,
  FOUNDATION: 252,
  BUDGET: 253,
  TOOLCHAIN: 254,
  RESERVED: 255
})

export const STEP_FACE = Object.freeze({ S01: 'MATRIX', S02: 'CONTRACT', S03: 'CANDIDATE', S04: 'E2E' })

export const STEP_SLUG = Object.freeze({ S01: 'matrix', S02: 'contract', S03: 'candidate', S04: 'e2e' })

export const STANDARD_EVIDENCE_FIELDS = [
  'cardId',
  'module',
  'step',
  'anchors',
  'sourceHash',
  'command',
  'exitCode',
  'isolationProof',
  'reviewer'
]

export const TEMPLATES = Object.freeze({
  A1: '从锚点路径向调用方与外部端点追查每条真实业务入口，分类输入/输出、State Owner、权限、平台、读写副作用与保底实现',
  A2: '复用 ServiceCatalog 的 ServiceID/ContractHash/Scope；给现有 Core 实现接入 Builtin Provider；若无 Core 实现则声明 NoBuiltin',
  A3: '通过现有 Host API/Provider 注册候选插件 Adapter，校验权限、版本、Placement、资源与取消传播；新增插件源码只能落 plugins-code',
  A4: '真实业务入口测试 Core→插件→Core 或无内置时 UNAVAILABLE；对只读和副作用路径分别演练超时/崩溃/未知结果',
  C1: '所有该域生产调用入口写入覆盖矩阵；不明入口保留 UNMAPPED，不得宣称 100% 控制/接管',
  C2: '在隔离实例中原始内置路径和新适配路径结果/错误/状态一致，旧默认路由不变',
  C3: '插件可在隔离环境执行相同契约，合同不兼容/未授权/离线被拒绝且不会修改 Core 权威业务状态',
  C4: '真实调用走 ProviderRouter 且有 Trace/Receipt；UNKNOWN 不双执行、关闭态零影响、跨设备目标正确，允许该业务域申请原子发布',
  N1: '非法输入、重复请求、取消/重启之一必须覆盖；未完成模块不得改变默认路由、存储或 UI',
  N2: '候选不得读取隐藏答案或修改发布裁决；无显著收益时必须拒绝/不确定，不宣称能力已提升',
  N3: '已执行后丢回执应进入 UNKNOWN/核对；不得盲目重放，回滚不得隐瞒已产生外部效果',
  N1_B38: '目标端离线、错误 Surface、动态 Schema 非法或组件崩溃时，旧页面仍可用且不可伪报 VERIFIED',
  N1_B51: '测试同时记录 0 插件基线及 1/3/5/10 真实插件；安装/启用/激活/执行负载分开，不能将模拟测试充当真机证据'
})

const UI_MODULES = new Set(['B38', 'B39', 'B40', 'B41', 'B42', 'B43', 'B44', 'B48', 'B49'])

const RAW_MODULES = [
  ['B01', '记忆检索与排序', 'devicemesh/business/memory_adaptive.go', 'devicemesh/business/memory_search_filter.go', 'w1'],
  ['B02', '记忆写入与形成', 'devicemesh/business/memory_candidates.go', 'devicemesh/business/memory_observation.go', 'w1'],
  ['B03', '记忆合并与冲突', 'devicemesh/business/memory_consolidation.go', 'devicemesh/business/memory_lifecycle.go', 'w1'],
  ['B04', '记忆隐私与删除', 'devicemesh/business/memory_privacy.go', 'devicemesh/business/memory_deletion.go', 'w1'],
  ['B05', '记忆图谱与时间线', 'devicemesh/business/memory_relations.go', 'devicemesh/business/memory_temporal.go', 'w1'],
  ['B06', '世界书与知识', 'devicemesh/business/worldbook.go', 'knowledge/', 'w1'],
  ['B07', '模型上下文预算', 'prompt/budget.go', 'prompt/builder.go', 'w2'],
  ['B08', 'Prompt 拼装与记忆注入', 'prompt/builder_context.go', 'prompt/memory_inject.go', 'w2'],
  ['B09', '反思与信念更新', 'interaction/reflection.go', 'mindruntime/reflection_run.go', 'w2'],
  ['B10', '角色与个性', 'character/', 'personality/', 'w2'],
  ['B11', '情绪与关系画像', 'interaction/runtime_appraisal.go', 'relationship/', 'w2', 'psyche/'],
  ['B12', '任务规划与重规划（重规划休眠入口已退役）', 'interaction/runtime_goal.go', 'interaction/runtime_pipeline.go', 'w2'],
  ['B13', '多 Agent 协作', 'interaction/multi_agent.go', 'interaction/multi_agent_dependency_plan.go', 'w2'],
  ['B14', 'Agent 路由', 'agent/router.go', 'agent/service.go', 'w3'],
  ['B15', '工具注册与选择', 'extension/kernel/capability/registry.go', 'extension/kernel/capability/exposure.go', 'w3'],
  ['B16', '工具执行与回执', 'extension/kernel/capability/executor.go', 'extension/kernel/capability/invocation.go', 'w3'],
  ['B17', 'Skill 注册与执行', 'extension/kernel/agent_skill/', 'extension/kernel/skill/', 'w3'],
  ['B18', 'MCP 连接与工具桥接', 'extension/kernel/mcp/', 'extension/mcpruntime/', 'w3'],
  ['B19', '插件能力获取', 'extension/kernel/capability/acquisition/', '', 'w3'],
  ['B20', '扩展安装与启停', 'extension/kernel/lifecycle_manager/', 'extension/kernel/enablement/', 'w4'],
  ['B21', '扩展贡献与插槽', 'extension/kernel/contribution/', 'extension/kernel/ui_contribution/', 'w4'],
  ['B22', '插件事件与订阅', 'extension/kernel/event/event_dispatcher.go', 'extension/kernel/event/event_subscription.go', 'w4'],
  ['B23', '任务运行时与宿主', 'extension/kernel/task_runtime/', 'scheduler/', 'w4'],
  ['B24', '持续事项', 'devicemesh/business/continuity_worker.go', 'continuity/', 'w1'],
  ['B25', '主动消息与提醒', 'devicemesh/business/scheduled.go', 'reminder/', 'w1'],
  ['B26', '渠道消息发送', 'channel/', 'delivery/', 'w4'],
  ['B27', '聊天编排与模型网关', 'chat/model_gateway.go', 'chat/llm_client.go', 'w5'],
  ['B28', '语音识别 ASR', 'asr/service.go', 'asr/runtime_recognizer.go', 'w5'],
  ['B29', '语音合成 TTS', 'tts/service.go', 'tts/router.go', 'w5'],
  ['B30', '实时通话', 'devicemesh/business/realtime.go', 'devicemesh/business/realtime_invitation.go', 'w5'],
  ['B31', '图片生成与处理', 'imagegen/', 'imageprovider/', 'w5'],
  ['B32', '浏览器与自动化', 'browseragent/', 'agent/browser_agent.go', 'w3'],
  ['B33', 'Android 设备操作', 'androidnative/', 'androidsystem/', 'w4'],
  ['B34', 'iOS 设备操作', 'iosnative/', 'ioshostbridge/', 'w4'],
  ['B35', '设备能力与会话', 'devicemesh/capabilities/', 'devicemesh/protocol/', 'w4'],
  ['B36', '本地与远程执行', 'extension/kernel/task_runtime/mesh_remote_executor.go', 'devicemesh/agent/', 'w4'],
  ['B37', 'UI Agent', 'uiagent/intent.go', 'uiagent/executor.go', 'w3'],
  ['B38', 'Web 页面与导航', 'front/src/router/builtinRoutes.ts', 'front/src/ui-runtime/navigationRegistry.ts', 'w6'],
  ['B39', 'Web 组件与样式', 'front/src/ui-runtime/styleRuntime.ts', 'front/src/ui-runtime/pageProviderRegistry.ts', 'w6'],
  ['B40', 'Web 插件 UI 宿主', 'front/src/ui-runtime/clientPluginRuntime.ts', 'front/src/components/extension/ExtensionPageHost.vue', 'w6'],
  ['B41', 'Flutter 导航', 'mobile_app/lib/core/ui_runtime/ui_navigation_registry.dart', 'mobile_app/lib/core/ui_runtime/mobile_ui_host_command_host.dart', 'w6'],
  ['B42', 'Flutter 动态 Schema', 'mobile_app/lib/core/ui_runtime/mobile_dynamic_runtime.dart', 'mobile_app/lib/core/ui_runtime/mobile_style_runtime.dart', 'w6'],
  ['B43', 'Flutter 插件页', 'mobile_app/lib/core/ui_runtime/provider_tab_host.dart', 'mobile_app/lib/core/ui_runtime/route_surface_provider_host.dart', 'w6'],
  ['B44', '桌面 Electron 宿主', 'desktop/src/', 'desktop/scripts/', 'w6'],
  ['B45', '聊天导入全链路退役（负向验收）', 'system/router.go', 'devicemesh/business/chat_management.go', 'w5', 'migration/baseline.sql'],
  ['B46', '备份与数据治理', 'system/data_portability_handler.go', 'system/storage_service.go', 'w5'],
  ['B47', '用户设置', 'system/settings_store.go', 'system/settings_schema.go', 'w5'],
  ['B48', 'Web 设置界面', 'front/src/views/settings/', 'front/src/views/model-config/', 'w6'],
  ['B49', 'Flutter 设置界面', 'mobile_app/lib/features/settings/', 'mobile_app/lib/core/settings/', 'w6'],
  ['B50', '工作区与代码操作', 'gitworktree/checkpoint.go', 'interaction/multi_agent_coding_worktree.go', 'w2'],
  ['B51', '整体性能与可观测', 'runtimeobservability/', 'extension/kernel/observability/', 'w5']
]

function absoluteAnchor(path) {
  if (!path) return ''
  if (path.startsWith('front/') || path.startsWith('mobile_app/') || path.startsWith('desktop/') || path.startsWith('plugins-code/')) return path
  return `backend/internal/${path}`
}

export const B_SERIES_MODULES = RAW_MODULES.map(([id, title, first, second, worker, third]) => ({
  id,
  title,
  worker,
  anchors: [first, second, third].filter(Boolean).map(absoluteAnchor),
  uiSurface: UI_MODULES.has(id)
}))

function negativeFor(moduleId, step) {
  if (moduleId === 'B38' && step !== 'S04') return 'N1_B38'
  if (moduleId === 'B51' && step !== 'S04') return 'N1_B51'
  if (step === 'S03') return 'N2'
  if (step === 'S04') return 'N3'
  return 'N1'
}

function formFor(moduleId, step) {
  if (step === 'S04') return 'c'
  if (step === 'S02') return UI_MODULES.has(moduleId) ? 'b' : 'c'
  return 'b'
}

export const B_SERIES_CARDS = B_SERIES_MODULES.flatMap((module) =>
  ['S01', 'S02', 'S03', 'S04'].map((step) => {
    const slug = module.id.toLowerCase()
    return {
      id: `${module.id}-${step}`,
      module: module.id,
      step,
      title: module.title,
      worker: module.worker,
      anchors: module.anchors,
      action: `A${step.slice(2)}`,
      negative: negativeFor(module.id, step),
      form: formFor(module.id, step),
      face: STEP_FACE[step],
      exitCode: EXIT_FACES[STEP_FACE[step]],
      script: `scripts/rsi/${slug}-${step.toLowerCase()}-${STEP_SLUG[step]}.mjs`
    }
  })
)

function locateRoot() {
  return resolve(dirname(fileURLToPath(import.meta.url)), '..', '..', '..')
}

export function cardById(cardId) {
  const card = B_SERIES_CARDS.find((item) => item.id === cardId)
  if (!card) throw new Error(`B 系列卡号未登记：${cardId}`)
  return card
}

export function moduleById(moduleId) {
  const module = B_SERIES_MODULES.find((item) => item.id === moduleId)
  if (!module) throw new Error(`B 系列模块未登记：${moduleId}`)
  return module
}

export function cardsFor(moduleId) {
  return B_SERIES_CARDS.filter((card) => card.module === moduleId)
}

export function testPathFor(card) {
  return `scripts/rsi/__tests__/${card.script.split('/').pop().replace(/\.mjs$/, '.test.mjs')}`
}

export function artifactPath(root, card) {
  return resolve(root ?? locateRoot(), B_SERIES_ROOT, card.worker, `${card.id}.json`)
}

export function anchorProblems(root, card) {
  const problems = []
  for (const anchor of card.anchors) {
    const absolute = resolve(root, anchor)
    if (!existsSync(absolute)) {
      problems.push(`锚点不存在：${anchor}`)
      continue
    }
    const stats = statSync(absolute)
    if (anchor.endsWith('/')) {
      if (!stats.isDirectory()) problems.push(`锚点应为目录：${anchor}`)
    } else if (!stats.isFile()) {
      problems.push(`锚点应为文件：${anchor}`)
    }
    if (anchor.endsWith('_test.go')) problems.push(`锚点指向测试文件而非生产入口：${anchor}`)
  }
  return problems
}

export function sourceHash(root, files) {
  const digest = createHash('sha256')
  for (const file of [...files].sort()) {
    const absolute = resolve(root, file)
    if (!existsSync(absolute)) throw new Error(`sourceHash 目标不存在：${file}`)
    digest.update(file)
    digest.update('\x00')
    digest.update(createHash('sha256').update(readFileSync(absolute)).digest('hex'))
    digest.update('\x00')
  }
  return digest.digest('hex')
}

export function buildReport(card, fields) {
  const report = {
    schemaVersion: B_SERIES_SCHEMA_VERSION,
    cardId: card.id,
    module: card.module,
    step: card.step,
    title: card.title,
    action: card.action,
    negative: card.negative,
    form: card.form,
    face: card.face,
    anchors: card.anchors,
    exitCode: card.exitCode,
    status: fields.status,
    evidence: {
      cardId: card.id,
      module: card.module,
      step: card.step,
      anchors: card.anchors,
      sourceHash: fields.sourceHash,
      command: fields.command,
      exitCode: card.exitCode,
      isolationProof: fields.isolationProof,
      reviewer: fields.reviewer ?? 'rsi-b-series'
    },
    coverage: fields.coverage ?? {},
    checks: fields.checks ?? [],
    rows: fields.rows ?? [],
    generatedAt: new Date().toISOString()
  }
  const problems = verifyReport(report)
  if (problems.length > 0) throw new Error(`B 系列报告不合规：${problems.join('；')}`)
  return report
}

export function verifyReport(report) {
  const problems = []
  if (report.schemaVersion !== B_SERIES_SCHEMA_VERSION) problems.push(`schemaVersion 必须为 ${B_SERIES_SCHEMA_VERSION}`)
  const card = B_SERIES_CARDS.find((item) => item.id === report.cardId)
  if (!card) {
    problems.push(`未登记的卡号：${report.cardId}`)
    return problems
  }
  if (report.exitCode !== card.exitCode) problems.push(`退出码必须等于失败面 ${card.face}(${card.exitCode})，实际 ${report.exitCode}`)
  if (report.evidence?.exitCode !== card.exitCode) problems.push('evidence.exitCode 必须等于失败面退出码')
  if (!['PASSED', 'FAILED', 'BLOCKED'].includes(report.status)) problems.push(`status 非法：${report.status}`)
  if (!Array.isArray(report.anchors) || report.anchors.length === 0) problems.push('anchors 不得为空')
  if (!Array.isArray(report.checks) || report.checks.length < 3) problems.push('checks 至少 3 条')
  if (!Array.isArray(report.rows) || report.rows.length === 0) problems.push('rows 不得为空')
  for (const field of STANDARD_EVIDENCE_FIELDS) {
    const value = report.evidence?.[field]
    if (value === undefined || value === null || value === '') problems.push(`evidence.${field} 缺失`)
  }
  if (!/^[0-9a-f]{64}$/.test(String(report.evidence?.sourceHash ?? ''))) problems.push('evidence.sourceHash 必须为 sha256')
  if (Number.isNaN(Date.parse(String(report.generatedAt ?? '')))) problems.push('generatedAt 必须为 ISO 时间')
  if (report.step === 'S01') {
    const total = Number(report.coverage?.entries ?? 0)
    const unmapped = Number(report.coverage?.unmapped ?? 0)
    if (!Number.isFinite(total) || total <= 0) problems.push(`S01 必须给出非零 coverage.entries，实际 ${total}`)
    if (!Number.isFinite(unmapped) || unmapped < 0) problems.push('S01 必须给出 coverage.unmapped')
    if (total > 0 && unmapped > 0 && !Array.isArray(report.coverage?.unmappedReasons)) {
      problems.push('S01 存在 UNMAPPED 时必须逐条给出 unmappedReasons')
    }
  }
  if (report.status === 'PASSED' && report.checks.some((item) => item.ok !== true)) {
    problems.push('status=PASSED 时所有 checks 必须 ok')
  }
  return problems
}

export function writeReport(root, report) {
  const card = cardById(report.cardId)
  const path = artifactPath(root, card)
  mkdirSync(dirname(path), { recursive: true })
  writeFileSync(path, `${JSON.stringify(report, null, 2)}\n`, 'utf8')
  return path
}

export function renderEvidence(card, rows, extra = {}) {
  const suffix = Object.entries(extra)
    .map(([key, value]) => `${key}=${value}`)
    .join(' ')
  const header = `${card.id.toLowerCase()} rows=${rows.length} exit=${card.exitCode} face=${card.face}${suffix ? ` ${suffix}` : ''}`
  return [header, ...rows.map((row) => `${card.id.toLowerCase()} ${row}`)].join('\n')
}

export function runCard(cardId, evaluate) {
  const card = cardById(cardId)
  const root = locateRoot()
  const verifyOnly = process.argv.includes('--verify')
  let outcome
  try {
    outcome = evaluate({ root, card, verifyOnly })
  } catch (error) {
    process.stderr.write(`${card.id} 执行失败（失败面 ${card.face}）：${error?.stack ?? error}\n`)
    process.exit(card.exitCode)
  }
  const problems = outcome?.problems ?? []
  const status = outcome?.status ?? (problems.length === 0 ? 'PASSED' : 'FAILED')
  const report = buildReport(card, {
    status,
    sourceHash: outcome?.sourceHash,
    command: outcome?.command,
    isolationProof: outcome?.isolationProof ?? '未启动 Core、未读取 AmitiaData、未占用生产端口；仅静态读取源码与临时目录',
    reviewer: outcome?.reviewer,
    coverage: outcome?.coverage,
    checks: outcome?.checks,
    rows: outcome?.rows
  })
  const path = verifyOnly ? null : writeReport(root, report)
  process.stdout.write(`${renderEvidence(card, report.rows, { checks: report.checks.length, status })}\n`)
  process.stdout.write(`${JSON.stringify({ cardId: card.id, status, exitCode: card.exitCode, face: card.face, report: path ?? artifactPath(root, card), problems }, null, 2)}\n`)
  if (problems.length > 0) {
    for (const problem of problems) process.stderr.write(`${card.id} 未通过（失败面 ${card.face}）：${problem}\n`)
    process.exit(card.exitCode)
  }
  process.exit(0)
}
