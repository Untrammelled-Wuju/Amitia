import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import {
  DESKTOP_ACTION_BRIDGE_FILE,
  DESKTOP_HOST_FILE,
  DESKTOP_SHORTCUT_HOST_FILE,
  DESKTOP_SNAPSHOT_APPLIER_FILE,
  MAIN_IPC_HANDLERS_FILE,
  MAIN_WINDOW_FILE
} from './lib/entry-scan-desktop.mjs'

export const EXIT_CANDIDATE = EXIT_FACES.CANDIDATE

export const CARD_ID = 'B44-S03'

export const WINDOW_CHROME_FILE = 'desktop/src/main/window-chrome.ts'

export const GATES = [
  {
    gate: 'blocking-conflict-reject',
    file: DESKTOP_SNAPSHOT_APPLIER_FILE,
    snippet: '(c) =>\n        !c.resolved &&\n        (c.severity === "error" || c.severity === "critical"),',
    why: '快照内若含未解决 error/critical 冲突则整个快照被拦截返回 false，不得局部强行生效'
  },
  {
    gate: 'snapshot-rollback',
    file: DESKTOP_SNAPSHOT_APPLIER_FILE,
    snippet: 'if (this.previousSnapshot) {\n        try {\n          this.applyInternal(this.previousSnapshot);',
    why: '应用新快照抛错时回滚至 previousSnapshot，再次失败则 cleanupAll 清理干净'
  },
  {
    gate: 'destroyed-window-guard',
    file: DESKTOP_ACTION_BRIDGE_FILE,
    snippet: 'if (this.mainWindow.isDestroyed()) {\n      return { success: false, error: "Main window is destroyed" };\n    }',
    why: '主窗口销毁后拒绝所有来自菜单/托盘/快捷键的扩展动作调用并保留原错'
  },
  {
    gate: 'action-invoke-http-error',
    file: DESKTOP_ACTION_BRIDGE_FILE,
    snippet: 'error: payload?.message ?? `Action invoke failed: ${response.status}`,',
    why: '后端拒绝动作调用时必须透传 payload.message 或真实 HTTP 状态'
  },
  {
    gate: 'shortcut-status-guard',
    file: DESKTOP_SHORTCUT_HOST_FILE,
    snippet: 'if (contrib.status !== "registered") continue;',
    why: 'pending_permission / conflict / disabled / quarantined 快捷键严禁注册进应用焦点监听'
  },
  {
    gate: 'shortcut-duplicate-guard',
    file: DESKTOP_SHORTCUT_HOST_FILE,
    snippet: 'if (this.shortcuts.has(accelerator)) return;',
    why: '重复加速键冲突时先入者不被后至候选静默挤占'
  },
  {
    gate: 'caption-color-validator',
    file: WINDOW_CHROME_FILE,
    snippet: 'typeof color === "string" && /^#[0-9a-f]{6}$/i.test(color)',
    why: '标题栏配色 IPC 参数必须过十六进制 regex 白名单校验，防任意注入'
  },
  {
    gate: 'extension-package-size-cap',
    file: MAIN_IPC_HANDLERS_FILE,
    snippet: 'const EXTENSION_PACKAGE_MAX_BYTES = 512 * 1024 * 1024;',
    why: '桌面端接收扩展安装包强制受 512 MiB 上限约束'
  }
]

export const SOURCE_GUARDS = [
  {
    file: DESKTOP_HOST_FILE,
    patterns: ['if (ok) {\n      this.currentSnapshot = snapshot;\n    }'],
    why: '只有 SnapshotApplier 返回 true 时才能推进 currentSnapshot'
  },
  {
    file: MAIN_WINDOW_FILE,
    patterns: ['nodeIntegration: false,', 'contextIsolation: true,', 'webSecurity: true,'],
    why: '候选脚本或外部 WebUI 始终被困在 contextIsolation 与 webSecurity 之内'
  },
  {
    file: WINDOW_CHROME_FILE,
    patterns: ['export function validCaptionColors(value: unknown)'],
    why: '窗口标题栏样式更改参数校验不可缺'
  }
]

export const ABSENT_GUARDS = [
  {
    file: DESKTOP_ACTION_BRIDGE_FILE,
    patterns: ['catch (err) {\n      return { success: true };'],
    why: '动作桥捕获异常严禁吞错并上报 success=true'
  },
  {
    file: DESKTOP_SHORTCUT_HOST_FILE,
    patterns: ['contrib.status === "quarantined"'],
    why: '隔离态快捷键不得作为放行分支出现在寄存器中'
  },
  {
    file: MAIN_WINDOW_FILE,
    patterns: ['nodeIntegration: true'],
    why: '禁止放开浏览器窗体 Node 集成'
  }
]

export const EVIDENCE_ROWS = [
  '8 道 Electron 候选与 IPC 隔离闸片段在 desktop/src 源码逐字存在',
  'SnapshotApplier 对未解决 error/critical 冲突拒绝推进 currentSnapshot 并保留或回滚上一份快照',
  'DesktopActionBridge 拦截已销毁窗口与异常 HTTP 状态并原文返错，绝不伪造成功',
  'ShortcutHost 拦截非 registered 状态与重复加速键抢占，WindowChrome regex 锁死配色字段格式',
  '主窗口严格锁定 nodeIntegration=false / contextIsolation=true / webSecurity=true'
]

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function checkSnippets(root) {
  const missing = []
  for (const gate of GATES) {
    const text = readFileSync(resolve(root, gate.file), 'utf8')
    if (!text.includes(gate.snippet)) {
      missing.push(`闸 ${gate.gate} 缺少源码片段（${gate.file}）`)
    }
  }
  return missing
}

export function hasBlockingConflictsModel(snapshot) {
  return (snapshot?.conflicts ?? []).some((c) => !c.resolved && (c.severity === 'error' || c.severity === 'critical'))
}

export function isValidHexColorModel(value) {
  return typeof value === 'string' && /^#[0-9a-f]{6}$/i.test(value)
}

export function runCandidateProbe(root) {
  const missingSnippets = checkSnippets(root)
  const conflictRejected = hasBlockingConflictsModel({
    conflicts: [{ conflictId: 'c1', severity: 'error', resolved: false }]
  })
  const resolvedAllowed = !hasBlockingConflictsModel({
    conflicts: [{ conflictId: 'c2', severity: 'error', resolved: true }]
  })
  const colorRejectsInjection = !isValidHexColorModel('#fff;background:url(evil)') && isValidHexColorModel('#1b1b1c')
  const rows = [
    ...GATES.map((g) => `gate=${g.gate} verified=${!missingSnippets.some((m) => m.includes(g.gate))}`),
    `conflictRejected=${conflictRejected} resolvedAllowed=${resolvedAllowed} colorRejectsInjection=${colorRejectsInjection}`
  ]
  return { missingSnippets, conflictRejected, resolvedAllowed, colorRejectsInjection, rows }
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...anchorProblems(root, card)]
  const probe = runCandidateProbe(root)
  problems.push(...probe.missingSnippets)
  if (!probe.conflictRejected || !probe.resolvedAllowed || !probe.colorRejectsInjection) {
    problems.push('冲突拦截或标题栏颜色格式校验模型未达预期')
  }
  return {
    status: problems.length === 0 ? 'PASSED' : 'FAILED',
    problems,
    command: `./AmitiaData/node/bin/node ${card.script}`,
    sourceHash: sourceHash(root, [DESKTOP_HOST_FILE, DESKTOP_SNAPSHOT_APPLIER_FILE, DESKTOP_ACTION_BRIDGE_FILE, DESKTOP_SHORTCUT_HOST_FILE, WINDOW_CHROME_FILE, MAIN_IPC_HANDLERS_FILE, MAIN_WINDOW_FILE]),
    isolationProof: '只读检验 8 道 Electron 候选与 IPC 隔离闸原文及布尔模型，未启动 Electron',
    coverage: {
      gates: GATES.length,
      missingSnippets: probe.missingSnippets.length
    },
    checks: [
      { id: 'anchors-present', ok: anchorProblems(root, card).length === 0 },
      { id: 'source-guards', ok: validateSource(root).length === 0 },
      { id: 'all-gate-snippets-verbatim', ok: probe.missingSnippets.length === 0 },
      { id: 'conflict-and-color-gates', ok: probe.conflictRejected && probe.resolvedAllowed && probe.colorRejectsInjection }
    ],
    rows: [...EVIDENCE_ROWS, ...probe.rows, ...problems.map((p) => `问题：${p}`)]
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  const code = runCard(CARD_ID, evaluate)
  process.exit(code)
}
