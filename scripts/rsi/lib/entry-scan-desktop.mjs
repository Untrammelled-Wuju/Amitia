import { existsSync, readdirSync, statSync } from 'node:fs'
import { resolve } from 'node:path'
import {
  clearUITextCache,
  coverageOfUI,
  detectUISideEffects,
  detectUISurface,
  findUICallers,
  packageAliasUI,
  parseUIDeclarations,
  readUIText,
  stripComments,
  uiFallbackFor,
  uiPermissionsFor
} from './entry-scan-ui.mjs'

export const DESKTOP_CODE_EXTENSIONS = ['.ts', '.mjs', '.cjs']

export const DESKTOP_TEST_PATTERNS = ['.test.ts', '.production.test.ts']

export const DESKTOP_SCAN_ROOTS = ['desktop/src', 'desktop/scripts']

export const DESKTOP_HOST_FILE = 'desktop/src/main/desktop-host/desktop-host.ts'

export const DESKTOP_IPC_CHANNELS_FILE = 'desktop/src/main/desktop-host/ipc-channels.ts'

export const DESKTOP_ACTION_BRIDGE_FILE = 'desktop/src/main/desktop-host/action-bridge.ts'

export const DESKTOP_SNAPSHOT_APPLIER_FILE = 'desktop/src/main/desktop-host/snapshot-applier.ts'

export const DESKTOP_SHORTCUT_HOST_FILE = 'desktop/src/main/desktop-host/shortcut-host.ts'

export const DESKTOP_TYPES_FILE = 'desktop/src/main/desktop-host/types.ts'

export const MAIN_IPC_HANDLERS_FILE = 'desktop/src/main/ipc-handlers.ts'

export const SHARED_IPC_FILE = 'desktop/src/shared/ipc.ts'

export const PRELOAD_INDEX_FILE = 'desktop/src/preload/index.ts'

export const MAIN_WINDOW_FILE = 'desktop/src/main/window.ts'

export const MAIN_INDEX_FILE = 'desktop/src/main/index.ts'

export const RELEASE_GATE_SCRIPT_FILE = 'desktop/scripts/verify-release-prerequisites.mjs'

function isTestFile(name) {
  return DESKTOP_TEST_PATTERNS.some((suffix) => name.endsWith(suffix))
}

function isScriptFile(name) {
  return DESKTOP_CODE_EXTENSIONS.some((ext) => name.endsWith(ext))
}

function walkDesktopFiles(absoluteDir, skipped, anchor) {
  const files = []
  const entries = readdirSync(absoluteDir, { withFileTypes: true }).sort((a, b) => (a.name < b.name ? -1 : 1))
  for (const item of entries) {
    const absolute = resolve(absoluteDir, item.name)
    if (item.isDirectory()) {
      files.push(...walkDesktopFiles(absolute, skipped, anchor))
      continue
    }
    if (!item.isFile()) continue
    if (isTestFile(item.name)) {
      skipped.push({ path: absolute, reason: `桌面测试文件不计入生产入口（锚点 ${anchor}）` })
      continue
    }
    if (!isScriptFile(item.name)) {
      skipped.push({ path: absolute, reason: `非 TS/MJS/CJS 脚本资源（锚点 ${anchor}）` })
      continue
    }
    files.push(absolute)
  }
  return files
}

function collectDesktopCallerFiles(root) {
  const files = []
  for (const relRoot of DESKTOP_SCAN_ROOTS) {
    const absoluteRoot = resolve(root, relRoot)
    if (!existsSync(absoluteRoot)) continue
    const pending = [absoluteRoot]
    while (pending.length > 0) {
      const current = pending.pop()
      for (const item of readdirSync(current, { withFileTypes: true })) {
        const absolute = resolve(current, item.name)
        if (item.isDirectory()) {
          pending.push(absolute)
          continue
        }
        if (!item.isFile()) continue
        if (isTestFile(item.name) || !isScriptFile(item.name)) continue
        files.push(absolute)
      }
    }
  }
  return files.sort()
}

function desktopSurfaceFor(entry) {
  const file = String(entry.file ?? '')
  const symbol = String(entry.name ?? '')
  if (file.includes('/ipc') || symbol.includes('IPC') || symbol.includes('Channel') || symbol.includes('Route')) return 'route'
  if (file.includes('/window') || file.includes('/splash') || file.includes('/preload') || file.includes('/renderer')) return 'page'
  if (file.includes('theme') || file.includes('branding') || file.includes('chrome')) return 'style'
  return detectUISurface(entry)
}

function desktopStateOwnerFor(entry) {
  const alias = packageAliasUI(String(entry.file ?? 'desktop/src/unknown.ts'))
  if (entry.kind === 'type' || entry.kind === 'interface') return `${alias}@type-only`
  const file = String(entry.file ?? '')
  if (file.startsWith('desktop/scripts/')) return `${alias}@release-gate`
  if (/ipc|preload/i.test(file)) return `${alias}@electron-ipc`
  if (/desktop-host|pet|runtime/i.test(file)) return `${alias}@electron-main`
  return `${alias}@electron-host`
}

export function scanDesktopEntries(root, anchors) {
  clearUITextCache()
  const skipped = []
  const scannedFiles = []
  const rootLength = resolve(root).length + 1
  for (const anchor of [...anchors].sort()) {
    const absolute = resolve(root, anchor)
    if (!existsSync(absolute)) {
      skipped.push({ path: absolute, reason: `锚点不存在（${anchor}）` })
      continue
    }
    const stats = statSync(absolute)
    if (stats.isDirectory()) {
      scannedFiles.push(...walkDesktopFiles(absolute, skipped, anchor))
    } else if (stats.isFile()) {
      if (isTestFile(absolute)) {
        skipped.push({ path: absolute, reason: `桌面测试文件不计入生产入口（${anchor}）` })
      } else if (!isScriptFile(absolute)) {
        skipped.push({ path: absolute, reason: `非 TS/MJS/CJS 脚本资源（${anchor}）` })
      } else {
        scannedFiles.push(absolute)
      }
    }
  }
  const uniqueFiles = [...new Set(scannedFiles)].sort()
  const callerFiles = collectDesktopCallerFiles(root)
  const entries = []
  for (const absolute of uniqueFiles) {
    const relative = absolute.slice(rootLength)
    const text = readUIText(absolute)
    for (const declaration of parseUIDeclarations(text)) {
      const base = {
        symbol: declaration.name,
        name: declaration.name,
        kind: declaration.kind,
        exported: declaration.exported,
        file: relative,
        line: declaration.line,
        body: declaration.body
      }
      const found = findUICallers(base, relative, callerFiles, root)
      const sideEffects = detectUISideEffects(base.body)
      entries.push({
        symbol: base.symbol,
        name: base.name,
        kind: base.kind,
        exported: base.exported,
        file: base.file,
        line: base.line,
        surface: desktopSurfaceFor(base),
        callers: found.callers,
        callersTruncated: found.truncated,
        sideEffects,
        stateOwner: desktopStateOwnerFor(base),
        permissions: uiPermissionsFor(sideEffects),
        fallback: uiFallbackFor(base.body, sideEffects, base.kind)
      })
    }
  }
  const ordered = entries.sort((left, right) => {
    if (left.file !== right.file) return left.file < right.file ? -1 : 1
    if (left.line !== right.line) return left.line - right.line
    return left.symbol < right.symbol ? -1 : left.symbol > right.symbol ? 1 : 0
  })
  return {
    entries: ordered,
    scannedFiles: uniqueFiles,
    callerFilesCount: callerFiles.length,
    skipped: skipped.sort((left, right) => (left.path < right.path ? -1 : 1))
  }
}

export function coverageOfDesktop(scan) {
  const base = coverageOfUI(scan)
  return {
    ...base,
    unmappedReasons: base.unmappedReasons.map((reason) => reason.replace('front/src', 'desktop/{src,scripts}'))
  }
}

export function parseDesktopIpcChannels(root) {
  const hostText = stripComments(readUIText(resolve(root, DESKTOP_IPC_CHANNELS_FILE)))
  const sharedText = stripComments(readUIText(resolve(root, SHARED_IPC_FILE)))
  const extract = (text) => [...text.matchAll(/\b([A-Za-z0-9_]+)\s*:\s*["']([^"']+)["']/g)].map((m) => ({ key: m[1], channel: m[2] }))
  return {
    hostChannels: extract(hostText),
    sharedChannels: extract(sharedText)
  }
}

export function parseDesktopTypes(root) {
  const text = stripComments(readUIText(resolve(root, DESKTOP_TYPES_FILE)))
  const desktopTypes = [...text.matchAll(/"(app\.[^"]+)"/g)].map((m) => m[1])
  const statuses = [...text.matchAll(/"(declared|pending_permission|registered|conflict|unsupported|disabled|failed|quarantined)"/g)].map((m) => m[1])
  return {
    desktopTypes: [...new Set(desktopTypes)],
    statuses: [...new Set(statuses)]
  }
}
