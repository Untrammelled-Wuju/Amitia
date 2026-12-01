import { existsSync, readFileSync, readdirSync, statSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { UI_SURFACES } from './entry-scan-ui.mjs'

export const DART_SCAN_ROOT = 'mobile_app/lib'

export const DART_EXTENSIONS = ['.dart']

export const DART_TEST_SUFFIX = '_test.dart'

export const DART_SURFACES = UI_SURFACES

export const DART_ENTRY_KINDS = ['function', 'const', 'class', 'enum', 'mixin', 'extension', 'typedef', 'route']

export const DART_EFFECT_ORDER = [
  'state.mutate',
  'storage.read',
  'storage.write',
  'network.request',
  'route.change',
  'event.subscribe',
  'frame.schedule'
]

export const DART_CALLER_LIMIT = 60

export const APP_ROUTES_FILE = 'mobile_app/lib/app/app_routes.dart'

const EFFECT_PATTERNS = [
  ['state.mutate', [/\.setState\(/, /\.sort\(/, /\.add\(/, /\.remove\(/, /\.clear\(/]],
  ['storage.read', [/SharedPreferences\.getInstance\(/, /\.getString\(/, /\.getBool\(/, /\.getInt\(/]],
  ['storage.write', [/\.setString\(/, /\.setBool\(/, /\.setInt\(/]],
  ['network.request', [/\bhttp\./, /\bdio\./, /apiClient\./, /extensionService\./, /\.post\(/, /\.get\(/]],
  ['route.change', [/router\.go\(/, /router\.push\(/, /context\.go\(/, /Navigator\.of\(/, /Navigator\.push/]],
  ['event.subscribe', [/\.listen\(/, /StreamSubscription/, /\.addListener\(/]],
  ['frame.schedule', [/addPostFrameCallback/, /WidgetsBinding\.instance/]]
]

const DART_KEYWORDS = new Set([
  'if',
  'for',
  'while',
  'switch',
  'catch',
  'return',
  'await',
  'else',
  'case',
  'assert',
  'super',
  'this',
  'throw',
  'try',
  'do',
  'new',
  'is',
  'as',
  'in',
  'yield',
  'final',
  'const',
  'var',
  'late',
  'static',
  'required',
  'break',
  'continue',
  'rethrow',
  'when',
  'with',
  'extends',
  'implements',
  'on',
  'show',
  'hide',
  'import',
  'export',
  'library',
  'part',
  'set',
  'get',
  'factory',
  'external',
  'abstract',
  'covariant',
  'async',
  'sync'
])

const DECL_CLASS = /^(\s*)(?:(?:abstract|final|sealed|base|interface|mixin)\s+)*(?:class|mixin)\s+([A-Za-z_]\w*)/

const DECL_ENUM = /^(\s*)enum\s+([A-Za-z_]\w*)/

const DECL_EXTENSION = /^(\s*)extension\s+([A-Za-z_]\w*)/

const DECL_TYPEDEF = /^(\s*)typedef\s+([A-Za-z_]\w*)/

const DECL_STATIC_VALUE = /^(\s*)static\s+(?:const|final)\s+(?:[A-Za-z_][\w<>,?.\s[\]]*\s+)?([A-Za-z_]\w*)\s*=/

const DECL_TOP_VALUE = /^(\s*)(?:const|final|var)\s+(?:[A-Za-z_][\w<>,?.\s[\]]*\s+)?([A-Za-z_]\w*)\s*=/

const DECL_MEMBER_FUNCTION = /^(\s*)(?:@[A-Za-z_]\w*(?:\([^)]*\))?\s+)*(?:static\s+|abstract\s+|factory\s+|external\s+|covariant\s+)*([A-Za-z_][\w<>,?.\s[\]]*?)\s+([A-Za-z_]\w*)\s*(?:<[^>]*>)?\s*\(/

const DECL_ROUTE_CALL_SOURCE = 'GoRoute\\s*\\('

const textCache = new Map()

function skipInterpolation(text, index) {
  let depth = 0
  let cursor = index
  while (cursor < text.length) {
    const char = text[cursor]
    if (char === '{') {
      depth += 1
      cursor += 1
      continue
    }
    if (char === '}') {
      depth -= 1
      cursor += 1
      if (depth === 0) return cursor
      continue
    }
    if (char === "'" || char === '"') {
      const quote = char
      cursor += 1
      while (cursor < text.length && text[cursor] !== quote) {
        cursor += text[cursor] === '\\' ? 2 : 1
      }
      cursor += 1
      continue
    }
    cursor += 1
  }
  return cursor
}

export function stripDartComments(text) {
  let out = ''
  let index = 0
  while (index < text.length) {
    const char = text[index]
    const next = text[index + 1]
    if (char === '/' && next === '/') {
      while (index < text.length && text[index] !== '\n') {
        out += ' '
        index += 1
      }
      continue
    }
    if (char === '/' && next === '*') {
      out += '  '
      index += 2
      while (index < text.length && !(text[index] === '*' && text[index + 1] === '/')) {
        out += text[index] === '\n' ? '\n' : ' '
        index += 1
      }
      if (index < text.length) {
        out += '  '
        index += 2
      }
      continue
    }
    const raw = char === 'r' && (next === "'" || next === '"')
    const quoteStart = raw ? index + 1 : index
    const quote = text[quoteStart]
    if (quote === "'" || quote === '"') {
      const triple = text.slice(quoteStart, quoteStart + 3) === quote.repeat(3)
      const width = triple ? 3 : 1
      if (raw) out += 'r'
      out += quote.repeat(width)
      index = quoteStart + width
      while (index < text.length) {
        if (text[index] === '\\') {
          out += text[index]
          out += text[index + 1] ?? ''
          index += 2
          continue
        }
        if (text[index] === '$' && text[index + 1] === '{') {
          const end = skipInterpolation(text, index + 1)
          out += text.slice(index, end)
          index = end
          continue
        }
        if (triple && text.slice(index, index + 3) === quote.repeat(3)) {
          out += quote.repeat(3)
          index += 3
          break
        }
        if (!triple && text[index] === quote) {
          out += quote
          index += 1
          break
        }
        out += text[index]
        index += 1
      }
      continue
    }
    out += char
    index += 1
  }
  return out
}

export function readDartText(absolute) {
  if (textCache.has(absolute)) return textCache.get(absolute)
  const text = readFileSync(absolute, 'utf8')
  textCache.set(absolute, text)
  return text
}

export function clearDartTextCache() {
  textCache.clear()
}

function indentOf(line) {
  const match = /^(\s*)/.exec(line)
  return match ? match[1].length : 0
}

function declarationAt(line) {
  const indent = indentOf(line)
  if (indent !== 0 && indent !== 2) return null
  const classMatch = DECL_CLASS.exec(line)
  if (classMatch) {
    const kind = /^\s*(?:(?:abstract|final|sealed|base|interface|mixin)\s+)*mixin\s/.test(line) ? 'mixin' : 'class'
    return { kind, name: classMatch[2], indent }
  }
  const enumMatch = DECL_ENUM.exec(line)
  if (enumMatch) return { kind: 'enum', name: enumMatch[2], indent }
  const extensionMatch = DECL_EXTENSION.exec(line)
  if (extensionMatch) return { kind: 'extension', name: extensionMatch[2], indent }
  const typedefMatch = DECL_TYPEDEF.exec(line)
  if (typedefMatch) return { kind: 'typedef', name: typedefMatch[2], indent }
  const staticValue = DECL_STATIC_VALUE.exec(line)
  if (staticValue) return { kind: 'const', name: staticValue[2], indent }
  if (indent === 0) {
    const topValue = DECL_TOP_VALUE.exec(line)
    if (topValue) return { kind: 'const', name: topValue[2], indent }
  }
  const fnMatch = DECL_MEMBER_FUNCTION.exec(line)
  if (fnMatch) {
    const typeHead = String(fnMatch[2] ?? '').trim().split(/[\s<]/)[0]
    if (!DART_KEYWORDS.has(typeHead) && !DART_KEYWORDS.has(fnMatch[3])) {
      return { kind: 'function', name: fnMatch[3], indent }
    }
  }
  const trimmed = line.slice(indent)
  if (indent === 2 && trimmed.startsWith('set ')) {
    const setter = /^set\s+([A-Za-z_]\w*)\s*\(/.exec(trimmed)
    if (setter) return { kind: 'function', name: setter[1], indent }
  }
  if (indent === 2 && trimmed.startsWith('get ')) {
    const getter = /^get\s+([A-Za-z_]\w*)\b/.exec(trimmed)
    if (getter) return { kind: 'function', name: getter[1], indent }
  }
  return null
}

function bodyOf(lines, start, indent) {
  const body = [lines[start]]
  const closing = new RegExp(`^\\s{0,${indent}}\\}\\s*;?\\s*$`)
  for (let index = start + 1; index < lines.length && body.length < 120; index += 1) {
    const line = lines[index]
    if (declarationAt(line)) break
    if (closing.test(line)) {
      body.push(line)
      break
    }
    body.push(line)
  }
  return body.join('\n')
}

export function parseAppRouteConstants(root) {
  const text = stripDartComments(readDartText(resolve(root, APP_ROUTES_FILE)))
  const constants = new Map()
  const pattern = /static\s+const\s+([A-Za-z_]\w*)\s*=\s*'([^']*)'/g
  let match = pattern.exec(text)
  while (match) {
    constants.set(match[1], match[2])
    match = pattern.exec(text)
  }
  return constants
}

export function resolveDartRouteExpression(expression, routeConstants) {
  const raw = String(expression ?? '').trim()
  if (!raw) return { path: null, source: 'empty' }
  const direct = /^(?:AppRoutes\.([A-Za-z_]\w*)|'([^']*)'|"([^"]*)")$/.exec(raw)
  if (!direct) return { path: null, source: 'expression' }
  if (direct[1]) {
    const resolved = routeConstants.get(direct[1])
    return resolved ? { path: resolved, source: `AppRoutes.${direct[1]}` } : { path: null, source: `missing AppRoutes.${direct[1]}` }
  }
  return { path: direct[2] ?? direct[3] ?? null, source: 'literal' }
}

function matchParen(text, index) {
  let depth = 0
  let quote = ''
  for (let cursor = index; cursor < text.length; cursor += 1) {
    const char = text[cursor]
    if (quote) {
      if (char === '\\') {
        cursor += 1
        continue
      }
      if (char === quote) quote = ''
      continue
    }
    if (char === "'" || char === '"') {
      quote = char
      continue
    }
    if (char === '(') depth += 1
    if (char === ')') {
      depth -= 1
      if (depth === 0) return cursor
    }
  }
  return -1
}

function lineOf(text, index) {
  let line = 1
  for (let cursor = 0; cursor < index; cursor += 1) {
    if (text[cursor] === '\n') line += 1
  }
  return line
}

export function parseDartRouteRegistrations(text, routeConstants) {
  const stripped = stripDartComments(text)
  const registrations = []
  const pattern = new RegExp(DECL_ROUTE_CALL_SOURCE, 'g')
  let match = pattern.exec(stripped)
  while (match) {
    const open = stripped.indexOf('(', match.index)
    const close = open < 0 ? -1 : matchParen(stripped, open)
    const callText = close > open ? stripped.slice(open + 1, close) : ''
    const pathMatch = /\bpath:\s*([^,]+?)\s*,/.exec(callText)
    const resolved = resolveDartRouteExpression(pathMatch?.[1] ?? '', routeConstants)
    const nameMatch = /\bname:\s*([^,]+?)\s*,/.exec(callText)
    registrations.push({
      path: resolved.path,
      pathSource: resolved.source,
      rawPath: pathMatch?.[1]?.trim() ?? '',
      name: nameMatch?.[1]?.trim() ?? null,
      hasRedirect: /\bredirect:/.test(callText),
      hasBuilder: /\bbuilder:/.test(callText),
      hasPageBuilder: /\bpageBuilder:/.test(callText),
      line: lineOf(stripped, match.index),
      body: callText.replace(/\s+/g, ' ').slice(0, 240)
    })
    match = pattern.exec(stripped)
  }
  return registrations
}

export function parseDartDeclarations(text) {
  const stripped = stripDartComments(text)
  const lines = stripped.split('\n')
  const declarations = []
  let container = null
  for (let index = 0; index < lines.length; index += 1) {
    const line = lines[index]
    const found = declarationAt(line)
    if (!found) {
      if (container && /^\}\s*;?\s*$/.test(line)) container = null
      continue
    }
    if (found.indent === 0) {
      container = found.kind === 'class' || found.kind === 'mixin' || found.kind === 'extension' ? found.name : null
    }
    declarations.push({
      kind: found.kind,
      name: found.name,
      exported: !found.name.startsWith('_'),
      line: index + 1,
      container: found.indent === 0 ? null : container,
      body: bodyOf(lines, index, found.indent)
    })
  }
  return declarations
}

export function packageAliasDart(relativeFile) {
  return dirname(relativeFile).split('/').slice(-2).join('.')
}

export function detectDartSideEffects(body) {
  const hits = EFFECT_PATTERNS.filter(([, patterns]) => patterns.some((pattern) => pattern.test(body))).map(([effect]) => effect)
  const ordered = DART_EFFECT_ORDER.filter((effect) => hits.includes(effect))
  return ordered.length === 0 ? ['none'] : ordered
}

export function detectDartSurface(entry) {
  const file = String(entry.file ?? '')
  const symbol = String(entry.symbol ?? entry.name ?? '')
  const body = String(entry.body ?? '')
  if (entry.kind === 'route') return 'route'
  if (file.includes('/routing/')) return 'route'
  if (/navigation|Navigation/.test(file) || /Navigation/.test(symbol)) return 'route'
  if (/style|Style|theme|Theme|typography|Typography|tokens|palette/.test(file)) return 'style'
  if (/Style|Token|palette|Palette/.test(symbol)) return 'style'
  if (/provider|Provider/.test(file) || /Provider/.test(symbol)) return 'page'
  if (/page\.provider|pageProvider/.test(body)) return 'page'
  return 'component'
}

export function detectDartStateOwner(entry) {
  const alias = packageAliasDart(String(entry.file ?? 'mobile_app/lib/unknown.dart'))
  const body = String(entry.body ?? '')
  if (entry.kind === 'route') return `${alias}@route-table`
  if (entry.kind === 'typedef' || entry.kind === 'enum') return `${alias}@type-only`
  if (entry.kind === 'class' && /extends\s+State\s*</.test(body)) return `${alias}@widget-state`
  if (entry.kind === 'class') return `${alias}@widget-or-registry`
  if (/\bsetState\(/.test(body)) return `${alias}@widget-state`
  if (/SharedPreferences/.test(body)) return `${alias}@device-storage`
  if (/static\s+const/.test(body)) return `${alias}@static-registry`
  if (/=\s*<[A-Z]/.test(body)) return `${alias}@in-memory`
  return `${alias}@stateless`
}

export function dartPermissionsFor(sideEffects) {
  if (sideEffects.includes('none')) return []
  const permissions = []
  if (sideEffects.includes('state.mutate')) permissions.push('ui.state.mutate')
  if (sideEffects.includes('storage.read')) permissions.push('ui.storage.read')
  if (sideEffects.includes('storage.write')) permissions.push('ui.storage.write')
  if (sideEffects.includes('network.request')) permissions.push('ui.network.request')
  if (sideEffects.includes('route.change')) permissions.push('ui.route.change')
  if (sideEffects.includes('event.subscribe')) permissions.push('ui.event.subscribe')
  if (sideEffects.includes('frame.schedule')) permissions.push('ui.frame.schedule')
  return [...new Set(permissions)].sort()
}

export function dartFallbackFor(body, sideEffects, kind) {
  if (kind === 'typedef' || kind === 'enum') return '类型声明，无运行时保底路径'
  if (/return\s+const\s+<[^>]*>\[\]/.test(body)) return '无提供者时返回空集合，宿主继续渲染内建导航'
  if (/\?\?/.test(body)) return '缺失字段回退固定默认值，不抛异常'
  if (/if\s*\([^)]*\)\s*(?:return;|\{\s*return;)/.test(body)) return '守卫不成立时直接返回，不改动宿主状态'
  if (/\[original-error\]/.test(body)) return '错误原样打印后继续，宿主不因单条命令崩溃'
  if (sideEffects.includes('none')) return '无副作用，无保底路径'
  return '异常原样透传调用方，不降级为空结果'
}

export function classifyDartEntry(entry) {
  const sideEffects = detectDartSideEffects(String(entry.body ?? ''))
  return {
    ...entry,
    surface: detectDartSurface(entry),
    sideEffects,
    stateOwner: detectDartStateOwner(entry),
    permissions: dartPermissionsFor(sideEffects),
    fallback: dartFallbackFor(String(entry.body ?? ''), sideEffects, entry.kind)
  }
}

function escapeLiteral(value) {
  return value.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
}

export function dartCallerPattern(entry) {
  const name = escapeLiteral(entry.name)
  if (entry.kind === 'function') return new RegExp(`(?<![\\w$])${name}\\s*\\(`)
  if (entry.kind === 'route') return null
  return new RegExp(`(?<![\\w$])${name}(?![\\w$])`)
}

export function dartRouteLiteralHit(text, path) {
  return text.includes(`'${path}'`) || text.includes(`"${path}"`)
}

function walkDartFiles(absoluteDir, skipped, anchor) {
  const files = []
  const names = readdirSync(absoluteDir, { withFileTypes: true }).sort((left, right) => (left.name < right.name ? -1 : 1))
  for (const name of names) {
    const absolute = resolve(absoluteDir, name.name)
    if (name.isDirectory()) {
      files.push(...walkDartFiles(absolute, skipped, anchor))
      continue
    }
    if (!name.isFile()) continue
    if (name.name.endsWith(DART_TEST_SUFFIX)) {
      skipped.push({ path: absolute, reason: `Dart 测试文件（_test.dart）一律跳过（锚点 ${anchor}）` })
      continue
    }
    if (!name.name.endsWith('.dart')) {
      skipped.push({ path: absolute, reason: `非 Dart 源文件，本卡入口扫描只认 .dart（锚点 ${anchor}）` })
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
      const walked = walkDartFiles(absolute, skipped, anchor).sort()
      files.push(...walked)
      scannedFiles.push(...walked)
      continue
    }
    if (!stats.isFile()) {
      skipped.push({ path: absolute, reason: `锚点既不是文件也不是目录（${anchor}）` })
      continue
    }
    if (anchor.endsWith(DART_TEST_SUFFIX)) {
      skipped.push({ path: absolute, reason: `Dart 测试文件（_test.dart）一律跳过（${anchor}）` })
      continue
    }
    if (!anchor.endsWith('.dart')) {
      skipped.push({ path: absolute, reason: `非 Dart 源文件，本卡入口扫描只认 .dart（${anchor}）` })
      continue
    }
    files.push(absolute)
    scannedFiles.push(absolute)
  }
  return files
}

function scanRootFiles(root, skipped) {
  const absoluteRoot = resolve(root, DART_SCAN_ROOT)
  if (!existsSync(absoluteRoot)) {
    skipped.push({ path: absoluteRoot, reason: `引用点扫描根目录不存在（${DART_SCAN_ROOT}）` })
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
      if (!name.isFile()) continue
      if (!name.name.endsWith('.dart')) continue
      if (name.name.endsWith(DART_TEST_SUFFIX)) {
        skipped.push({ path: absolute, reason: 'Dart 测试文件（_test.dart）一律跳过（引用点扫描）' })
        continue
      }
      files.push(absolute)
    }
  }
  files.sort()
  return files
}

export function findDartCallers(entry, relative, rootFiles, root) {
  const rootLength = resolve(root).length + 1
  const pattern = dartCallerPattern(entry)
  const callers = []
  let truncated = false
  for (const absolute of rootFiles) {
    const text = readDartText(absolute)
    const probe = entry.kind === 'route' ? dartRouteLiteralHit(text, entry.name) : text.includes(entry.name)
    if (!probe) continue
    const current = absolute.slice(rootLength)
    const lines = text.split('\n')
    for (let index = 0; index < lines.length; index += 1) {
      const lineNumber = index + 1
      if (current === relative && lineNumber === entry.line) continue
      const trimmed = lines[index].trim()
      if (trimmed.startsWith('//') || trimmed.startsWith('///') || trimmed.startsWith('*') || trimmed.startsWith('/*')) continue
      const hit = entry.kind === 'route' ? dartRouteLiteralHit(lines[index], entry.name) : pattern.test(lines[index])
      if (!hit) continue
      if (callers.length >= DART_CALLER_LIMIT) {
        truncated = true
        break
      }
      callers.push({ file: current, line: lineNumber })
    }
    if (truncated) break
  }
  callers.sort((left, right) => (left.file === right.file ? left.line - right.line : left.file < right.file ? -1 : 1))
  return { callers, truncated }
}

function entryForRoute(relative, registration, rootFiles, root) {
  const symbol = registration.path ?? `unresolved:${registration.rawPath || '?'}`
  const base = {
    symbol,
    name: symbol,
    kind: 'route',
    exported: true,
    file: relative,
    line: registration.line,
    container: null,
    body: registration.body,
    route: registration
  }
  const found = registration.path ? findDartCallers(base, relative, rootFiles, root) : { callers: [], truncated: false }
  return classifyDartEntry({ ...base, callers: found.callers, callersTruncated: found.truncated })
}

export function scanDartEntries(root, anchors, options = {}) {
  const skipped = []
  const scannedFiles = []
  const routeConstants = parseAppRouteConstants(root)
  const anchorFiles = collectAnchorFiles(root, anchors, skipped, scannedFiles)
  const rootFiles = scanRootFiles(root, skipped)
  const entries = []
  const rootLength = resolve(root).length + 1
  for (const absolute of anchorFiles) {
    const relative = absolute.slice(rootLength)
    const text = readDartText(absolute)
    for (const declaration of parseDartDeclarations(text)) {
      const base = {
        symbol: declaration.name,
        name: declaration.name,
        kind: declaration.kind,
        exported: declaration.exported,
        file: relative,
        line: declaration.line,
        container: declaration.container,
        body: declaration.body
      }
      const found = findDartCallers(base, relative, rootFiles, root)
      entries.push(classifyDartEntry({ ...base, callers: found.callers, callersTruncated: found.truncated }))
    }
    for (const registration of parseDartRouteRegistrations(text, routeConstants)) {
      entries.push(entryForRoute(relative, registration, rootFiles, root))
    }
  }
  for (const relative of options.extraRegistrationFiles ?? []) {
    const absolute = resolve(root, relative)
    if (!existsSync(absolute)) {
      skipped.push({ path: absolute, reason: `路由注册点来源文件不存在（${relative}）` })
      continue
    }
    scannedFiles.push(absolute)
    const text = readDartText(absolute)
    for (const registration of parseDartRouteRegistrations(text, routeConstants)) {
      entries.push(entryForRoute(relative, registration, rootFiles, root))
    }
  }
  const ordered = entries
    .sort((left, right) => {
      if (left.file !== right.file) return left.file < right.file ? -1 : 1
      if (left.line !== right.line) return left.line - right.line
      return left.symbol < right.symbol ? -1 : left.symbol > right.symbol ? 1 : 0
    })
    .map(({ body, ...rest }) => rest)
  return {
    entries: ordered,
    scannedFiles: [...new Set(scannedFiles)].sort(),
    skipped: skipped.sort((left, right) => (left.path < right.path ? -1 : 1)),
    routeConstants
  }
}

export function coverageOfDart(scan) {
  const unmapped = scan.entries.filter(
    (entry) => entry.kind === 'typedef' || entry.kind === 'enum' || entry.callers.length === 0
  )
  return {
    entries: scan.entries.length,
    unmapped: unmapped.length,
    unmappedReasons: unmapped.map((entry) => {
      if (entry.kind === 'typedef') return `${entry.symbol} 是 typedef 声明，不是可执行入口（${entry.file}）`
      if (entry.kind === 'enum') return `${entry.symbol} 是枚举声明，只作为常量名单出现，不是可执行入口（${entry.file}）`
      if (entry.kind === 'route') {
        return `路由注册点 ${entry.symbol} 在 ${DART_SCAN_ROOT} 内未找到该路径字面量引用（可能由 Host 命令或深链路直达，需人工确认）`
      }
      if (entry.exported) {
        return `${entry.symbol} 在 ${DART_SCAN_ROOT} 内无生产引用点（仅可能被同文件私有方法或未纳入扫描的测试引用）`
      }
      return `${entry.symbol} 为库私有成员（下划线前缀），仅在本文件内被引用，权威归属仍是 ${entry.file}`
    }),
    unmappedSymbols: unmapped.map((entry) => entry.symbol)
  }
}
