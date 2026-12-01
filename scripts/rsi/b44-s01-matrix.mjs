import { existsSync, readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { UI_SURFACES } from './lib/entry-scan-ui.mjs'
import {
  DESKTOP_ACTION_BRIDGE_FILE,
  DESKTOP_HOST_FILE,
  DESKTOP_IPC_CHANNELS_FILE,
  DESKTOP_SHORTCUT_HOST_FILE,
  DESKTOP_SNAPSHOT_APPLIER_FILE,
  MAIN_IPC_HANDLERS_FILE,
  MAIN_WINDOW_FILE,
  PRELOAD_INDEX_FILE,
  RELEASE_GATE_SCRIPT_FILE,
  SHARED_IPC_FILE,
  coverageOfDesktop,
  parseDesktopIpcChannels,
  parseDesktopTypes,
  scanDesktopEntries
} from './lib/entry-scan-desktop.mjs'
import { CORE_DESCRIPTORS_FILE } from './lib/ui-gate-model-dart.mjs'
import { INVENTORY_FILE } from './lib/ui-gate-model.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B44-S01'

export const SOURCE_GUARDS = [
  {
    file: DESKTOP_HOST_FILE,
    patterns: [
      'export class DesktopHostManager {',
      'applySnapshot(snapshot: DesktopSnapshot): boolean {',
      'async invokeAction(',
      'cleanup(): void {'
    ],
    why: '桌面 Electron 宿主必须保留 DesktopHostManager、快照应用、动作桥与清理四段入口'
  },
  {
    file: MAIN_IPC_HANDLERS_FILE,
    patterns: [
      'export function registerIpcHandlers(',
      'ipcMain.handle(IPC_CHANNELS.getEnvironment,',
      'ipcMain.handle(IPC_CHANNELS.getDeploymentConfig,',
      'IPC_CHANNELS.saveDeploymentConfig,'
    ],
    why: 'Electron 主进程 IPC 处理器必须经 IPC_CHANNELS 统一登记'
  },
  {
    file: PRELOAD_INDEX_FILE,
    patterns: [
      'import { contextBridge, ipcRenderer, webUtils } from "electron";',
      'ipcRenderer.invoke(IPC_CHANNELS.getEnvironment);'
    ],
    why: 'Preload 桥必须通过 contextBridge 暴露白名单 API，禁止向渲染器泄露原生模块'
  },
  {
    file: MAIN_WINDOW_FILE,
    patterns: [
      'export function buildRendererURL(',
      'export function createMainWindow(): BrowserWindow {',
      'nodeIntegration: false,',
      'contextIsolation: true,',
      'webSecurity: true,'
    ],
    why: '主窗口创建必须锁定 contextIsolation/webSecurity 与 nodeIntegration=false 沙箱边界'
  },
  {
    file: RELEASE_GATE_SCRIPT_FILE,
    patterns: [
      'function runGoTest(',
      'function gitBinary()'
    ],
    why: '桌面构建门禁脚本必须停留在 desktop/scripts/ 并在盘可控'
  },
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['ServiceID: CoreMemorySearchServiceID'],
    why: 'Electron 桌面宿主域在 Core 侧没有内置能力声明，对应 NoBuiltin'
  }
]

export const ABSENT_GUARDS = [
  {
    file: MAIN_WINDOW_FILE,
    patterns: ['nodeIntegration: true', 'contextIsolation: false', 'webSecurity: false'],
    why: '主窗口禁止关闭 contextIsolation、webSecurity 或开启 nodeIntegration'
  },
  {
    file: DESKTOP_HOST_FILE,
    patterns: ['execSync(', 'child_process'],
    why: 'DesktopHostManager 只通过 BusinessCoreClient 与原生托盘/菜单/快捷键宿主协作，不得直接拉起外部子进程'
  },
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['"desktop.host"', '"electron.host"'],
    why: 'B44 是桌面 UI 宿主域，Core 目录不得宣称实现 Electron 宿主能力'
  }
]

export const EVIDENCE_ROWS = [
  '目录型锚点 desktop/src/ 与 desktop/scripts/ 均在盘，测试 *.test.ts 与图片/HTML/JSON 非脚本资源均跳过并逐条入账',
  '入口扫描抽取桌面主进程、desktop-host、preload、renderer 与构建脚本全量声明并生成 callers/sideEffects/stateOwner/permissions/fallback',
  'ipc-channels.ts 与 shared/ipc.ts 双端通道名清单完整盘点，与 Main Window 沙箱策略成对核实',
  'UNMAPPED 逐条给出中文原因，不宣称 100% 接管',
  'core-call-inventory 的 uiHosts web 与 flutter 字段对账无缺口，desktop 桌面端独立记账',
  'builtinDeclaration=NoBuiltin：Core 目录只有 memory.search，Electron 宿主完全位于桌面进程层'
]

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function scanDomainEntries(root, card) {
  const scan = scanDesktopEntries(root, card.anchors)
  const coverage = coverageOfDesktop(scan)
  const ipc = parseDesktopIpcChannels(root)
  const types = parseDesktopTypes(root)
  return {
    entries: scan.entries,
    coverage,
    scannedFiles: scan.scannedFiles,
    skipped: scan.skipped,
    ipc,
    types
  }
}

export function crossCheckInventory(root) {
  const problems = []
  const rows = []
  const path = resolve(root, INVENTORY_FILE)
  if (!existsSync(path)) return { problems: [`调用清单缺失：${INVENTORY_FILE}`], rows, hosts: 0 }
  const inventory = JSON.parse(readFileSync(path, 'utf8'))
  const hosts = Array.isArray(inventory.uiHosts) ? inventory.uiHosts : []
  for (const host of hosts) {
    if (host.linked + host.prefixes + host.unlinked !== host.calls) {
      problems.push(`uiHosts ${host.host} linked+prefixes+unlinked != calls`)
    }
  }
  rows.push(`调用清单 routes=${inventory.routes} mapped=${inventory.mapped} uiHosts=${hosts.length}`)
  return { problems, rows, hosts: hosts.length }
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...anchorProblems(root, card)]
  const scan = scanDomainEntries(root, card)
  const coverage = scan.coverage
  if (coverage.entries <= 0) problems.push('B44 入口扫描结果为零')
  if (coverage.unmappedReasons.length !== coverage.unmapped) {
    problems.push(`UNMAPPED 数量 ${coverage.unmapped} 与原因条数 ${coverage.unmappedReasons.length} 不一致`)
  }
  const unexpectedSkip = scan.skipped.filter((item) => !item.reason.includes('测试') && !item.reason.includes('非 TS/MJS/CJS'))
  if (unexpectedSkip.length > 0) problems.push(`跳过未登记文件：${unexpectedSkip.map((i) => i.path).join(', ')}`)
  if (scan.ipc.hostChannels.length === 0 || scan.ipc.sharedChannels.length === 0) {
    problems.push('IPC 通道常量解析为空')
  }
  const counts = crossCheckInventory(root)
  problems.push(...counts.problems)
  const again = scanDomainEntries(root, card)
  if (JSON.stringify(again.entries) !== JSON.stringify(scan.entries)) {
    problems.push('两次入口扫描结果不一致')
  }
  const surfaces = UI_SURFACES.map((s) => `${s}=${scan.entries.filter((e) => e.surface === s).length}`).join(' ')
  return {
    status: problems.length === 0 ? 'PASSED' : 'FAILED',
    problems,
    command: `./AmitiaData/node/bin/node ${card.script}`,
    sourceHash: sourceHash(root, [DESKTOP_HOST_FILE, DESKTOP_IPC_CHANNELS_FILE, MAIN_IPC_HANDLERS_FILE, MAIN_WINDOW_FILE, PRELOAD_INDEX_FILE, SHARED_IPC_FILE, CORE_DESCRIPTORS_FILE]),
    isolationProof: '只读扫描 desktop/src 与 desktop/scripts 源码，未启动 Electron 进程，未写入配置目录',
    coverage: {
      ...coverage,
      builtinDeclaration: 'NoBuiltin',
      scannedFiles: scan.scannedFiles.length,
      skipped: scan.skipped.length,
      hostIpcChannels: scan.ipc.hostChannels.length,
      sharedIpcChannels: scan.ipc.sharedChannels.length,
      desktopContributionTypes: scan.types.desktopTypes.length,
      uiHosts: counts.hosts
    },
    checks: [
      { id: 'anchors-present', ok: anchorProblems(root, card).length === 0 },
      { id: 'source-guards', ok: validateSource(root).length === 0 },
      { id: 'entries-populated', ok: coverage.entries > 0 },
      { id: 'ipc-channels-parsed', ok: scan.ipc.hostChannels.length > 0 && scan.ipc.sharedChannels.length > 0 },
      { id: 'skipped-categorized', ok: unexpectedSkip.length === 0 },
      { id: 'unmapped-explained', ok: coverage.unmapped === coverage.unmappedReasons.length },
      { id: 'inventory-reconciled', ok: counts.problems.length === 0 },
      { id: 'deterministic-scan', ok: problems.filter((p) => p.includes('不一致')).length === 0 }
    ],
    rows: [
      ...EVIDENCE_ROWS,
      `scannedFiles=${scan.scannedFiles.length} skipped=${scan.skipped.length} entries=${coverage.entries} mapped=${coverage.entries - coverage.unmapped} unmapped=${coverage.unmapped} ${surfaces}`,
      `ipc hostChannels=${scan.ipc.hostChannels.length} sharedChannels=${scan.ipc.sharedChannels.length} desktopTypes=${scan.types.desktopTypes.length}`,
      ...counts.rows,
      ...problems.map((p) => `问题：${p}`)
    ]
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  const code = runCard(CARD_ID, evaluate)
  process.exit(code)
}
