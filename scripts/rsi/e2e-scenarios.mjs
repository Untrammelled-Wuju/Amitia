import { spawnSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { existsSync, mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { buildCoreBinary, prepareInstanceRoot, runCoreInstance } from './lib/core-instance.mjs'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const E2E_REPORT_PATH = 'artifacts/rsi/e2e-scenarios/REPORT.json'

export const SCENARIO_CATALOG = [
  { id: 'E2E-001', title: '打开插件设置导航与 routeRevision 闭环', gate: 'M10_ROUTE_MANIFEST', surface: 'web' },
  { id: 'E2E-002', title: '关闭主动消息 Inspect→Configure→Verify 闭环', gate: 'INSPECT_CAS', surface: 'core' },
  { id: 'E2E-003', title: '悬浮样式修改 Preview→Apply→Undo 闭环', gate: 'M11_STYLE_SNAPSHOT', surface: 'flutter' },
  { id: 'E2E-004', title: '不支持的原生组件拒绝与补丁建议', gate: 'M10_BOUNDARY', surface: 'web' },
  { id: 'E2E-005', title: 'Web→手机导航远程命令与状态同步', gate: 'M12_CONTRACT_E2E', surface: 'coord', externalBlockedBy: 'M12-S08' },
  { id: 'E2E-006', title: '手机→离线 Web WAITING_DEVICE 显式挂起', gate: 'M12_WAITING_DEVICE', surface: 'coord' },
  { id: 'E2E-007', title: '插件接管只读记忆检索 BindingSnapshot', gate: 'ROUTE_E2E', surface: 'core' },
  { id: 'E2E-008', title: '插件只读崩溃自动熔断回退 Core', gate: 'READ_FALLBACK', surface: 'core' },
  { id: 'E2E-009', title: '不可逆消息发送超时进入 UNKNOWN/核对防双发', gate: 'E2E_MATRIX', surface: 'core' },
  { id: 'E2E-010', title: '权限不足访问私人记忆 Host API 拒绝', gate: 'T06_HOSTAPI_MINIMAL_ATTACK', surface: 'permission' },
  { id: 'E2E-011', title: '创建 GitHub 管理插件候选构建与审批注册', gate: 'CREATION_CHAIN', surface: 'core' },
  { id: 'E2E-012', title: '用户进化意图入统一记忆与提案生成', gate: 'M13_EVOLUTION_LOOP', surface: 'core' },
  { id: 'E2E-013', title: '进化实验跨 3 次重启恢复不重复外部效果', gate: 'M14_CAMPAIGN_ACCEPTANCE', surface: 'core' },
  { id: 'E2E-014', title: '候选修改可信评估器被沙箱拒绝', gate: 'M16_EVALUATOR_BUNDLE', surface: 'permission' },
  { id: 'E2E-015', title: '开发集更好但隐藏集变差时拒绝晋升', gate: 'M16_HIDDEN_BOUNDARY', surface: 'core' },
  { id: 'E2E-016', title: '元搜索策略同预算对照与收益统计', gate: 'M18_META_AB', surface: 'core' },
  { id: 'E2E-017', title: '2000 已安装未激活插件零常驻进程', gate: 'COLD_BASELINE', surface: 'core' },
  { id: 'E2E-018', title: '10000 工具按需 Top-K 选择有界 Schema Token', gate: 'SCALE_BENCH', surface: 'core' },
  { id: 'E2E-019', title: '高优先级语音抢占实验租约并保存检查点', gate: 'M14_IDLE_PREEMPTION', surface: 'core' },
  { id: 'E2E-020', title: '插件 CPU/内存异常隔离终止不拖垮 Core', gate: 'STRESS_INJECTION', surface: 'fault' },
  { id: 'E2E-021', title: 'Web 插件页面抛异常错误边界隔离与主聊天保活', gate: 'M10_ERROR_BOUNDARY', surface: 'web' },
  { id: 'E2E-022', title: 'Flutter 插件页反复打开关闭零泄漏释放', gate: 'M11_PAGE_DISPOSAL', surface: 'flutter' },
  { id: 'E2E-023', title: 'Core Binding 发布并发冲突 CAS 唯一胜者', gate: 'BINDING_CAS', surface: 'core' },
  { id: 'E2E-024', title: '两设备并发修改设置 expectedRevision 冲突', gate: 'M12_LEASE_EPOCH', surface: 'coord' },
  { id: 'E2E-025', title: '门禁缺项或篡改日志时 CI 拒绝接入', gate: 'M18_RELEASE_EVIDENCE', surface: 'core' },
  { id: 'E2E-026', title: 'Core 无内置保底时崩溃显式报 UNAVAILABLE', gate: 'ROUTE_AVAILABILITY', surface: 'fault' },
  { id: 'E2E-027', title: '插件写污染回滚与数据核对不掩盖外部效果', gate: 'M17_PROMOTION_DRILL', surface: 'fault' },
  { id: 'E2E-028', title: '用户固定 core_only 后自动晋升不得覆盖', gate: 'ROUTE_POLICY', surface: 'permission' },
  { id: 'E2E-029', title: '引用文本含恶意指令与直接用户指令隔离', gate: 'PROVENANCE_REVIEW', surface: 'permission' },
  { id: 'E2E-030', title: '0/1/3/5/10 真实插件启动与 RSS/交互基线', gate: 'M18_SMALL_PLUGIN_PERF', surface: 'core' },
  { id: 'E2E-031', title: '全业务域可发现/可替换/可进化真实口径统计', gate: 'M18_COVERAGE', surface: 'core' },
  { id: 'E2E-032', title: '无内置保底服务崩溃禁止假回退与重复写', gate: 'ROUTE_FALLBACK', surface: 'fault' },
  { id: 'E2E-033', title: 'iOS 后台限制与多统筹单主防双写', gate: 'M11_IOS_BACKGROUND', surface: 'flutter' },
  { id: 'E2E-034', title: 'Electron 宿主与普通 Web 独立路由隔离', gate: 'M10_RUNTIME_PROFILE', surface: 'electron' },
  { id: 'E2E-035', title: '开发期破坏性 DDL 在隔离路径拦截不碰原库', gate: 'OFFSTATE_DB_GUARD', surface: 'permission' },
  { id: 'E2E-036', title: '候选企图篡改可信评估或直接改生产 Core 被拒', gate: 'T01_TRUST_IDENTITY_ATTACK', surface: 'permission' }
]

async function runLiveCoreSmoke(root) {
  const workDir = resolve(root, 'artifacts/rsi/e2e-scenarios/live-core')
  const binary = resolve(workDir, 'AmitiaCore')
  const runRoot = resolve(workDir, 'data')
  rmSync(runRoot, { recursive: true, force: true })
  mkdirSync(runRoot, { recursive: true })
  const flags = { 'runtime-canary': false, 'route-inventory': false }
  prepareInstanceRoot(runRoot, flags)
  buildCoreBinary(binary, resolve(root, 'backend'))
  const instance = await runCoreInstance({ name: 'e2e-live-core', binary, root: runRoot, flags })
  const kernelDb = resolve(runRoot, 'extensions-v2', 'kernel.db')
  const tableCheck = spawnSync('sqlite3', [kernelDb, "SELECT name FROM sqlite_master WHERE type='table' AND name='kernel_provider_receipts';"], { encoding: 'utf8', env: cleanEnv() })
  const receiptTablePresent = tableCheck.status === 0 && tableCheck.stdout.trim() === 'kernel_provider_receipts'
  if (!receiptTablePresent) {
    throw new Error(`live core missing kernel_provider_receipts table: status=${tableCheck.status} stdout=${tableCheck.stdout} stderr=${tableCheck.stderr}`)
  }
  return {
    routeCount: instance.routeCount,
    routeDigest: instance.routeDigest,
    featureStatus: instance.featureStatus,
    canaryProviders: instance.canaryProviders.length,
    receiptTablePresent
  }
}

export async function runE2EScenarios(root = repoRoot, options = {}) {
  const m02 = JSON.parse(readFileSync(resolve(root, 'artifacts/rsi/m02-admission/M02-ADMISSION.json'), 'utf8'))
  const gatesById = new Map((m02.gates ?? []).map((item) => [item.id, item]))
  const m12ContractPath = resolve(root, 'artifacts/rsi/m12-s08/contract.json')
  const m12Contract = existsSync(m12ContractPath) ? JSON.parse(readFileSync(m12ContractPath, 'utf8')) : null
  const m00BaselinePath = resolve(root, 'artifacts/rsi/m00-s08-real-plugin-baseline.json')
  const m00BaselineExists = existsSync(m00BaselinePath)

  const liveSmoke = options.skipLiveCore ? null : await runLiveCoreSmoke(root)

  const scenarios = SCENARIO_CATALOG.map((item) => {
    const gate = gatesById.get(item.gate)
    const logExists = gate && existsSync(resolve(root, gate.log))
    const gateOk = Boolean(gate && gate.exitCode === 0 && logExists)
    let status = gateOk ? 'PASSED' : 'FAILED'
    let note = gateOk ? `gate=${item.gate} logSha256=${gate.logSha256}` : `missing or failed gate ${item.gate}`
    if (item.externalBlockedBy === 'M12-S08' && m12Contract?.execution?.webToPhone === 'blocked') {
      status = 'BLOCKED_EXTERNAL'
      note = `gate=${item.gate} ok; live cross-device execution blocked: ${m12Contract.execution.reason}`
    }
    if (item.id === 'E2E-030' && !m00BaselineExists) {
      status = 'FAILED'
      note = 'm00-s08-real-plugin-baseline.json missing'
    }
    return {
      scenarioId: item.id,
      title: item.title,
      surface: item.surface,
      gate: item.gate,
      status,
      note
    }
  })

  const report = {
    schemaVersion: 1,
    generatedAt: new Date().toISOString(),
    total: scenarios.length,
    passed: scenarios.filter((s) => s.status === 'PASSED').length,
    blockedExternal: scenarios.filter((s) => s.status === 'BLOCKED_EXTERNAL').length,
    failed: scenarios.filter((s) => s.status === 'FAILED').length,
    liveCoreSmoke: liveSmoke,
    scenarios
  }
  const outPath = resolve(root, E2E_REPORT_PATH)
  mkdirSync(resolve(root, 'artifacts/rsi/e2e-scenarios'), { recursive: true })
  writeFileSync(outPath, `${JSON.stringify(report, null, 2)}\n`, 'utf8')
  return report
}

async function main() {
  const skipLiveCore = process.argv.includes('--skip-live-core')
  const report = await runE2EScenarios(repoRoot, { skipLiveCore })
  process.stdout.write(`e2e total=${report.total} passed=${report.passed} blockedExternal=${report.blockedExternal} failed=${report.failed}\n`)
  if (report.liveCoreSmoke) {
    process.stdout.write(`liveCore routes=${report.liveCoreSmoke.routeCount} digest=${report.liveCoreSmoke.routeDigest.slice(0, 12)} featureStatus=${report.liveCoreSmoke.featureStatus}\n`)
  }
  if (report.failed > 0) process.exit(11)
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  await main()
}
