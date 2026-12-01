import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import {
  DESKTOP_ACTION_BRIDGE_FILE,
  DESKTOP_HOST_FILE,
  DESKTOP_IPC_CHANNELS_FILE,
  DESKTOP_SHORTCUT_HOST_FILE,
  DESKTOP_SNAPSHOT_APPLIER_FILE,
  DESKTOP_TYPES_FILE,
  MAIN_WINDOW_FILE,
  SHARED_IPC_FILE,
  parseDesktopIpcChannels,
  parseDesktopTypes
} from './lib/entry-scan-desktop.mjs'
import { CORE_DESCRIPTORS_FILE } from './lib/ui-gate-model-dart.mjs'

export const EXIT_CONTRACT = EXIT_FACES.CONTRACT

export const CARD_ID = 'B44-S02'

export const EXPECTED_DESKTOP_TYPES = [
  'app.menu.item',
  'app.menu.submenu',
  'app.tray.item',
  'app.tray.submenu',
  'app.shortcut.application',
  'app.shortcut.global'
]

export const EXPECTED_CONTRIB_STATUSES = [
  'declared',
  'pending_permission',
  'registered',
  'conflict',
  'unsupported',
  'disabled',
  'failed',
  'quarantined'
]

export const SOURCE_GUARDS = [
  {
    file: DESKTOP_SNAPSHOT_APPLIER_FILE,
    patterns: [
      'if (this.hasBlockingConflicts(snapshot)) {\n      return false;\n    }',
      'const filtered = this.filterSupported(snapshot);',
      'if (this.previousSnapshot) {',
      'this.applyInternal(this.previousSnapshot);',
      'this.cleanupAll();'
    ],
    why: 'SnapshotApplier 契约必须包含冲突拦截、平台过滤、异常回滚上一份 snapshot 与全量 cleanup 兜底'
  },
  {
    file: DESKTOP_ACTION_BRIDGE_FILE,
    patterns: [
      'if (this.mainWindow.isDestroyed()) {\n      return { success: false, error: "Main window is destroyed" };\n    }',
      'const controller = new AbortController();',
      'error: payload?.message ?? `Action invoke failed: ${response.status}`,',
      'error: err instanceof Error ? err.message : String(err),'
    ],
    why: 'DesktopActionBridge 契约必须检查窗口存活、设超时控制并原样传播后端与网络原始错误'
  },
  {
    file: DESKTOP_SHORTCUT_HOST_FILE,
    patterns: [
      'if (contrib.status !== "registered") continue;',
      'if (shortcut.global) continue;',
      'if (this.shortcuts.has(accelerator)) return;'
    ],
    why: '应用内快捷键宿主只登记 registered 且非 global 贡献，且重复加速键不得静默覆盖'
  },
  {
    file: MAIN_WINDOW_FILE,
    patterns: [
      'nodeIntegration: false,',
      'contextIsolation: true,',
      'webSecurity: true,'
    ],
    why: '渲染器窗口隔离契约锁定三大安全开关'
  },
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['ServiceID: CoreMemorySearchServiceID'],
    why: 'Core 目录只声明 memory.search，Electron 宿主对应 NoBuiltin'
  }
]

export const ABSENT_GUARDS = [
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['"desktop.host"', '"electron.host"'],
    why: 'Core 目录不得声明桌面宿主能力'
  },
  {
    file: DESKTOP_ACTION_BRIDGE_FILE,
    patterns: ['return { success: true }; // swallow error'],
    why: 'ActionInvokeResult 失败时禁止伪造 success=true'
  },
  {
    file: DESKTOP_SNAPSHOT_APPLIER_FILE,
    patterns: ['return true; // ignore blocking conflict'],
    why: '存在阻断级未解决冲突时禁止返回 true 应用快照'
  }
]

export const EVIDENCE_ROWS = [
  'Core 能力目录仅有 memory.search，Electron 桌面宿主在 Core 侧声明为 NoBuiltin',
  '桌面扩展贡献类型冻结为 6 类：menu/tray/shortcut（item/submenu & app/global）',
  'ResolvedContribution 状态机冻结 8 态，含 conflict/unsupported/disabled/failed/quarantined',
  'SnapshotApplier 存在未解决 error/critical 冲突直接拒绝，应用失败尝试回滚 previousSnapshot 或 cleanupAll',
  'DesktopActionBridge 超时中止并原样保留响应 message 或捕获 error 字符串，不吞错'
]

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function countCoreServiceIds(root) {
  const text = readFileSync(resolve(root, CORE_DESCRIPTORS_FILE), 'utf8')
  return [...text.matchAll(/ServiceID:\s*([A-Za-z0-9_]+)/g)].map((m) => m[1])
}

export function runDesktopContractProbe(root) {
  const coreServices = countCoreServiceIds(root)
  const types = parseDesktopTypes(root)
  const ipc = parseDesktopIpcChannels(root)
  const requiredHostKeys = ['SNAPSHOT_APPLY', 'SNAPSHOT_GET', 'ACTION_INVOKE', 'CLEANUP']
  const hostKeysPresent = requiredHostKeys.every((k) => ipc.hostChannels.some((c) => c.key === k))
  const rows = [
    `core services=${coreServices.length} domainHasCore=false`,
    `desktopTypes=${types.desktopTypes.join(',')}`,
    `statuses=${types.statuses.join(',')}`,
    `ipc hostChannels=${ipc.hostChannels.length} sharedChannels=${ipc.sharedChannels.length} coreKeysPresent=${hostKeysPresent}`
  ]
  return { coreServices, types, ipc, hostKeysPresent, rows }
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...anchorProblems(root, card)]
  const probe = runDesktopContractProbe(root)
  if (probe.coreServices.length !== 1) problems.push(`Core 服务数期望 1，实际 ${probe.coreServices.length}`)
  if (JSON.stringify(probe.types.desktopTypes) !== JSON.stringify(EXPECTED_DESKTOP_TYPES)) {
    problems.push(`desktopTypes 漂移：${probe.types.desktopTypes.join(',')}`)
  }
  if (JSON.stringify(probe.types.statuses) !== JSON.stringify(EXPECTED_CONTRIB_STATUSES)) {
    problems.push(`contribution statuses 漂移：${probe.types.statuses.join(',')}`)
  }
  if (!probe.hostKeysPresent) problems.push('桌面宿主必需 IPC 通道缺失')
  return {
    status: problems.length === 0 ? 'PASSED' : 'FAILED',
    problems,
    command: `./AmitiaData/node/bin/node ${card.script}`,
    sourceHash: sourceHash(root, [DESKTOP_HOST_FILE, DESKTOP_SNAPSHOT_APPLIER_FILE, DESKTOP_ACTION_BRIDGE_FILE, DESKTOP_TYPES_FILE, DESKTOP_IPC_CHANNELS_FILE, CORE_DESCRIPTORS_FILE]),
    isolationProof: '纯只读比对 desktop-host 契约类型、IPC 通道与 Core 目录定义，零启动 Electron',
    coverage: {
      builtinDeclaration: 'NoBuiltin',
      coreServiceCount: probe.coreServices.length,
      desktopTypeCount: probe.types.desktopTypes.length,
      statusCount: probe.types.statuses.length,
      hostIpcCount: probe.ipc.hostChannels.length
    },
    checks: [
      { id: 'anchors-present', ok: anchorProblems(root, card).length === 0 },
      { id: 'source-guards', ok: validateSource(root).length === 0 },
      { id: 'core-no-builtin', ok: probe.coreServices.length === 1 },
      { id: 'desktop-types-exact', ok: JSON.stringify(probe.types.desktopTypes) === JSON.stringify(EXPECTED_DESKTOP_TYPES) },
      { id: 'contrib-statuses-exact', ok: JSON.stringify(probe.types.statuses) === JSON.stringify(EXPECTED_CONTRIB_STATUSES) },
      { id: 'ipc-core-keys-present', ok: probe.hostKeysPresent }
    ],
    rows: [...EVIDENCE_ROWS, ...probe.rows, ...problems.map((p) => `问题：${p}`)]
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  const code = runCard(CARD_ID, evaluate)
  process.exit(code)
}
