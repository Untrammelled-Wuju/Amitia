import { existsSync, readFileSync, readdirSync, statSync } from 'node:fs'
import { basename, dirname, resolve } from 'node:path'

export const SCAN_ROOT = 'backend/internal'

export const ROUTE_FILES = [
  'backend/internal/extension/kernel/host_api_routes.go',
  'backend/internal/extension/kernel/plugin_broker_routes.go'
]

export const HOST_API_METHOD_FILE = 'backend/internal/extension/kernel/host_api/types.go'

const EFFECT_ORDER = ['db.read', 'db.write', 'file.write', 'stream.write']

const EFFECT_PATTERNS = [
  ['db.read', [/\.Resource\(/, /\.Get\(ctx/, /\.Latest\(ctx/, /\.List\(/, /\.Query\(/, /\.Find\(/]],
  ['db.write', [/coordination\.Mutation\{/, /\.Commit\(/, /Mutation\{/, /ExpectedRevision/, /\.Advance\(/]],
  ['file.write', [/os\.WriteFile\(/, /os\.Create\(/, /os\.MkdirAll\(/, /ioutil\.WriteFile\(/]],
  ['stream.write', [/\.Stream\(/, /\.Flush\(\)/]]
]

const DECL_METHOD = /^func \(([A-Za-z_][A-Za-z0-9_]*)\s+(\*?)([A-Za-z_][A-Za-z0-9_]*)\)\s+([A-Za-z_][A-Za-z0-9_]*)\s*\(/
const DECL_FUNC = /^func ([A-Za-z_][A-Za-z0-9_]*)\s*\(/
const DECL_TYPE = /^type ([A-Za-z_][A-Za-z0-9_]*)\s+(struct|interface|func|map|\[|[A-Za-z_])/

const fileCache = new Map()

function readText(absolute) {
  if (fileCache.has(absolute)) return fileCache.get(absolute)
  const text = readFileSync(absolute, 'utf8')
  fileCache.set(absolute, text)
  return text
}

function walkGoFiles(absoluteDir, skipped, anchor) {
  const files = []
  for (const name of readdirSync(absoluteDir, { withFileTypes: true })) {
    const absolute = resolve(absoluteDir, name.name)
    if (name.isDirectory()) {
      files.push(...walkGoFiles(absolute, skipped, anchor))
      continue
    }
    if (!name.isFile()) continue
    if (!name.name.endsWith('.go')) {
      skipped.push({ path: absolute, reason: `非 Go 源文件，不参与入口扫描（锚点 ${anchor}）` })
      continue
    }
    if (name.name.endsWith('_test.go')) {
      skipped.push({ path: absolute, reason: `测试文件不是生产入口（锚点 ${anchor}）` })
      continue
    }
    files.push(absolute)
  }
  return files
}

function collectAnchorFiles(root, anchors, skipped, scannedFiles) {
  const files = []
  for (const anchor of [...anchors].sort()) {
    const absolute = resolve(root, anchor)
    if (!existsSync(absolute)) {
      skipped.push({ path: absolute, reason: `锚点不存在（${anchor}）` })
      continue
    }
    const stats = statSync(absolute)
    if (stats.isDirectory()) {
      const walked = walkGoFiles(absolute, skipped, anchor)
      walked.sort()
      files.push(...walked)
      scannedFiles.push(...walked)
      continue
    }
    if (!stats.isFile()) {
      skipped.push({ path: absolute, reason: `锚点既不是文件也不是目录（${anchor}）` })
      continue
    }
    if (!anchor.endsWith('.go')) {
      skipped.push({ path: absolute, reason: `非 Go 源文件，本卡入口扫描只认 Go 声明（${anchor}）` })
      continue
    }
    if (anchor.endsWith('_test.go')) {
      skipped.push({ path: absolute, reason: `测试文件不是生产入口（${anchor}）` })
      continue
    }
    files.push(absolute)
    scannedFiles.push(absolute)
  }
  return files
}

function scanRootFiles(root, skipped) {
  const absoluteRoot = resolve(root, SCAN_ROOT)
  if (!existsSync(absoluteRoot)) {
    skipped.push({ path: absoluteRoot, reason: `调用方扫描根目录不存在（${SCAN_ROOT}）` })
    return []
  }
  const files = []
  const pending = [absoluteRoot]
  while (pending.length > 0) {
    const current = pending.pop()
    for (const name of readdirSync(current, { withFileTypes: true })) {
      const absolute = resolve(current, name.name)
      if (name.isDirectory()) {
        pending.push(absolute)
        continue
      }
      if (!name.isFile() || !name.name.endsWith('.go') || name.name.endsWith('_test.go')) continue
      files.push(absolute)
    }
  }
  files.sort()
  return files
}

export function parseDeclarations(text) {
  const lines = text.split('\n')
  const declarations = []
  for (let index = 0; index < lines.length; index += 1) {
    const line = lines[index]
    const method = DECL_METHOD.exec(line)
    if (method) {
      declarations.push({
        kind: 'method',
        receiver: `${method[2]}${method[3]}`,
        name: method[4],
        symbol: `(${method[2]}${method[3]}).${method[4]}`,
        line: index + 1,
        body: declBody(lines, index)
      })
      continue
    }
    const fn = DECL_FUNC.exec(line)
    if (fn) {
      declarations.push({ kind: 'function', receiver: null, name: fn[1], symbol: fn[1], line: index + 1, body: declBody(lines, index) })
      continue
    }
    const type = DECL_TYPE.exec(line)
    if (type) {
      declarations.push({ kind: 'type', receiver: null, name: type[1], symbol: type[1], line: index + 1, body: declBody(lines, index) })
    }
  }
  return declarations
}

function declBody(lines, start) {
  const body = [lines[start]]
  for (let index = start + 1; index < lines.length; index += 1) {
    body.push(lines[index])
    if (lines[index] === '}') break
  }
  return body.join('\n')
}

function callerPattern(name) {
  return new RegExp(`(?<![A-Za-z0-9_])${name}\\s*\\(`)
}

export function findCallers(name, file, line, rootFiles, root, selfs, options = {}) {
  const pattern = callerPattern(name)
  const callers = []
  const rootLength = resolve(root).length + 1
  const scopeDir = options.sameDir ? dirname(file) : ''
  for (const absolute of rootFiles) {
    if (scopeDir && dirname(absolute.slice(rootLength)) !== scopeDir) continue
    const text = readText(absolute)
    if (!text.includes(name)) continue
    const relative = absolute.slice(rootLength)
    const lines = text.split('\n')
    for (let index = 0; index < lines.length; index += 1) {
      const current = index + 1
      const trimmed = lines[index].trim()
      if (trimmed.startsWith('//') || trimmed.startsWith('*')) continue
      if (!pattern.test(lines[index])) continue
      if (selfs.has(`${relative}:${current}`)) continue
      callers.push({ file: relative, line: current })
    }
  }
  return callers.sort((left, right) => (left.file === right.file ? left.line - right.line : left.file < right.file ? -1 : 1))
}

function resolveHostAPIMethod(root, constName) {
  const path = resolve(root, HOST_API_METHOD_FILE)
  if (!existsSync(path)) return ''
  const text = readText(path)
  const pattern = new RegExp(`\\b${constName}\\s+Method\\s*=\\s*"([^"]+)"`)
  const match = pattern.exec(text)
  return match ? match[1] : ''
}

export function findRouteRegistrations(root, entry) {
  const registrations = []
  const pattern =
    entry.kind === 'method'
      ? new RegExp(`\\.${entry.name}\\s*[),]`)
      : new RegExp(`(?<![A-Za-z0-9_.])${entry.name}\\s*[),]`)
  for (const file of ROUTE_FILES) {
    const absolute = resolve(root, file)
    if (!existsSync(absolute)) continue
    const lines = readText(absolute).split('\n')
    for (let index = 0; index < lines.length; index += 1) {
      const line = lines[index]
      if (line.trim().startsWith('//')) continue
      if (!pattern.test(line)) continue
      const window = lines.slice(Math.max(0, index - 40), index + 41).join('\n')
      const named = /host_api\.(Method[A-Za-z0-9_]+)/.exec(window)
      const literal = /Method:\s*"([^"]+)"/.exec(window)
      if (!named && !literal) continue
      const methodConst = named ? named[1] : ''
      const methodPath = literal ? literal[1] : resolveHostAPIMethod(root, methodConst)
      registrations.push({
        method: methodPath || methodConst || 'unknown',
        path: methodPath || methodConst || 'unknown',
        file,
        line: index + 1
      })
    }
  }
  return registrations.sort((left, right) => (left.file === right.file ? left.line - right.line : left.file < right.file ? -1 : 1))
}

export function detectSideEffects(body) {
  const hits = EFFECT_PATTERNS.filter(([, patterns]) => patterns.some((pattern) => pattern.test(body))).map(([effect]) => effect)
  const ordered = EFFECT_ORDER.filter((effect) => hits.includes(effect))
  return ordered.length === 0 ? ['none'] : ordered
}

export function detectStateKind(body) {
  const kind = /Kind:\s*"([a-z][a-z0-9._-]*)"/.exec(body) ?? /Resource\([^)]*"([a-z][a-z0-9._-]*)"/.exec(body)
  return kind ? kind[1] : ''
}

export function packageAlias(relativeFile) {
  return dirname(relativeFile).split('/').slice(-2).join('.')
}

export function anchorDomains(files) {
  const map = new Map()
  const perFile = files.map((absolute) => basename(absolute).replace(/\.go$/, '').split('_').filter(Boolean))
  let shared = perFile[0]?.[0] ?? ''
  for (const tokens of perFile) {
    if ((tokens[0] ?? '') !== shared) {
      shared = ''
      break
    }
  }
  for (let index = 0; index < files.length; index += 1) {
    map.set(files[index], shared || perFile[index][0] || 'unknown')
  }
  return map
}

export function permissionsFor(domain, sideEffects) {
  if (sideEffects.includes('none')) return []
  const permissions = []
  if (sideEffects.includes('db.read')) permissions.push(`${domain}.read`)
  if (sideEffects.includes('db.write')) {
    permissions.push(`${domain}.read`)
    permissions.push(`${domain}.write`)
  }
  if (sideEffects.includes('file.write')) permissions.push(`${domain}.write`)
  if (sideEffects.includes('stream.write')) permissions.push(`${domain}.emit`)
  return [...new Set(permissions)].sort()
}

export function fallbackFor(body, sideEffects) {
  if (/coordination\.ResourcePort/.test(body) || /if !ok \{/.test(body)) {
    return '数据端口缺失时退回内存默认值，不阻塞业务入口'
  }
  if (sideEffects.includes('db.write')) return '写入失败原样返回调用方，不吞异常、不自动重试'
  if (sideEffects.includes('db.read')) return '读取失败原样透传，不降级为空结果'
  return '无副作用，无保底路径'
}

export function classifyEntry(entry) {
  const sideEffects = detectSideEffects(entry.body)
  const kind = detectStateKind(entry.body)
  return {
    ...entry,
    sideEffects,
    stateOwner: kind ? `${packageAlias(entry.file)}@${kind}` : `${packageAlias(entry.file)}@in-memory`,
    permissions: permissionsFor(entry.domain, sideEffects),
    fallback: fallbackFor(entry.body, sideEffects)
  }
}

export function scanEntries(root, anchors) {
  const skipped = []
  const scannedFiles = []
  const anchorFiles = collectAnchorFiles(root, anchors, skipped, scannedFiles)
  const rootFiles = scanRootFiles(root, skipped)
  const domains = anchorDomains(anchorFiles)
  const entries = []
  const rootLength = resolve(root).length + 1
  for (const absolute of anchorFiles) {
    const relative = absolute.slice(rootLength)
    for (const declaration of parseDeclarations(readText(absolute))) {
      entries.push(
        classifyEntry({
          symbol: declaration.symbol,
          name: declaration.name,
          kind: declaration.kind,
          receiver: declaration.receiver,
          file: relative,
          line: declaration.line,
          domain: domains.get(absolute) ?? packageAlias(relative),
          callers:
            declaration.kind === 'type'
              ? []
              : findCallers(declaration.name, relative, declaration.line, rootFiles, root, new Set([`${relative}:${declaration.line}`]), {
                  sameDir: !/^[A-Z]/.test(declaration.name)
                }),
          routeRegistrations: findRouteRegistrations(root, declaration),
          body: declaration.body
        })
      )
    }
  }
  const ordered = entries
    .sort((left, right) => (left.file === right.file ? left.line - right.line : left.file < right.file ? -1 : 1))
    .map(({ body, ...rest }) => rest)
  return {
    entries: ordered,
    scannedFiles: [...new Set(scannedFiles)].sort(),
    skipped: skipped.sort((left, right) => (left.path < right.path ? -1 : 1))
  }
}

export function coverageOf(scan) {
  const unmapped = scan.entries.filter((entry) => entry.kind === 'type' || entry.callers.length === 0)
  return {
    entries: scan.entries.length,
    unmapped: unmapped.length,
    unmappedReasons: unmapped.map((entry) =>
      entry.kind === 'type'
        ? `${entry.symbol} 是数据结构声明，不是可调用业务入口`
        : `${entry.symbol} 在 ${SCAN_ROOT} 无生产调用方（仅可能被测试或反射引用）`
    ),
    unmappedSymbols: unmapped.map((entry) => entry.symbol)
  }
}
