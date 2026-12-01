import { existsSync, readFileSync, readdirSync, statSync } from 'node:fs'
import { dirname, resolve } from 'node:path'

export const UI_SCAN_ROOT = 'front/src'

export const UI_EXTENSIONS = ['.ts', '.tsx']

export const UI_CALLER_EXTENSIONS = ['.ts', '.tsx', '.vue']

export const UI_SURFACES = ['route', 'page', 'style', 'component']

export const UI_ENTRY_KINDS = ['function', 'const', 'type', 'interface', 'class', 'route', 'registration']

export const UI_EFFECT_ORDER = ['dom.read', 'dom.write', 'storage.read', 'storage.write', 'network.request', 'route.change', 'event.subscribe']

export const CALLER_LIMIT = 60

const EFFECT_PATTERNS = [
  ['dom.read', [/document\.querySelector/, /getComputedStyle\(/, /getBoundingClientRect\(/, /document\.body/]],
  ['dom.write', [/document\.createElement\(/, /document\.head\./, /\.setAttribute\(/, /\.classList\./, /\.appendChild\(/, /setProperty\(/, /\.remove\(\)/]],
  ['storage.read', [/localStorage\.getItem/, /sessionStorage\.getItem/]],
  ['storage.write', [/localStorage\.setItem/, /sessionStorage\.setItem/, /localStorage\.removeItem/]],
  ['network.request', [/\bfetch\(/, /apiClient\./, /axios\./]],
  ['route.change', [/router\.(push|replace|addRoute|removeRoute)\(/, /\.addRoute\(/, /history\.(pushState|replaceState)/]],
  ['event.subscribe', [/addEventListener\(/, /\.subscribe\(/, /new EventSource\(/]]
]

const DECL_EXPORT_FUNCTION = /^\s*export\s+(?:default\s+)?(?:async\s+)?function\s+([A-Za-z_$][\w$]*)/
const DECL_EXPORT_VALUE = /^\s*export\s+(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*[:=]/
const DECL_EXPORT_TYPEISH = /^\s*export\s+(?:interface|type|class|enum|abstract\s+class)\s+([A-Za-z_$][\w$]*)/
const DECL_LOCAL_FUNCTION = /^(?:async\s+)?function\s+([A-Za-z_$][\w$]*)\s*[(<]/
const DECL_LOCAL_ARROW = /^(?:const|let)\s+([A-Za-z_$][\w$]*)\s*(?::[^=]+)?=\s*(?:async\s*)?[^\s;]/

const REGISTRATION_CALL = /^\s*(?:void\s+|await\s+)?((?:[A-Za-z_$][\w$]*\.)*(?:register[A-Z][\w$]*|provide[A-Z][\w$]*|addRoute|define[A-Z][\w$]*))\s*\(/

const textCache = new Map()

export function stripComments(text) {
  let out = ''
  let index = 0
  let quote = ''
  while (index < text.length) {
    const char = text[index]
    if (quote) {
      out += char
      if (char === '\\') {
        out += text[index + 1] ?? ''
        index += 2
        continue
      }
      if (char === quote) quote = ''
      index += 1
      continue
    }
    if (char === '"' || char === "'" || char === '`') {
      quote = char
      out += char
      index += 1
      continue
    }
    if (char === '/' && text[index + 1] === '/') {
      while (index < text.length && text[index] !== '\n') {
        out += ' '
        index += 1
      }
      continue
    }
    if (char === '/' && text[index + 1] === '*') {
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
    out += char
    index += 1
  }
  return out
}

export function readUIText(absolute) {
  if (textCache.has(absolute)) return textCache.get(absolute)
  const text = readFileSync(absolute, 'utf8')
  textCache.set(absolute, text)
  return text
}

export function clearUITextCache() {
  textCache.clear()
}

function walkTSFiles(absoluteDir, skipped, anchor) {
  const files = []
  const names = readdirSync(absoluteDir, { withFileTypes: true }).sort((left, right) => (left.name < right.name ? -1 : 1))
  for (const name of names) {
    const absolute = resolve(absoluteDir, name.name)
    if (name.isDirectory()) {
      files.push(...walkTSFiles(absolute, skipped, anchor))
      continue
    }
    if (!name.isFile()) continue
    if (!UI_EXTENSIONS.some((extension) => name.name.endsWith(extension))) {
      skipped.push({ path: absolute, reason: `非 TypeScript 源文件，本卡入口扫描只认 .ts/.tsx（锚点 ${anchor}）` })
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
      const walked = walkTSFiles(absolute, skipped, anchor).sort()
      files.push(...walked)
      scannedFiles.push(...walked)
      continue
    }
    if (!stats.isFile()) {
      skipped.push({ path: absolute, reason: `锚点既不是文件也不是目录（${anchor}）` })
      continue
    }
    if (!UI_EXTENSIONS.some((extension) => anchor.endsWith(extension))) {
      skipped.push({ path: absolute, reason: `非 TypeScript 源文件，本卡入口扫描只认 .ts/.tsx（${anchor}）` })
      continue
    }
    files.push(absolute)
    scannedFiles.push(absolute)
  }
  return files
}

function scanRootFiles(root, skipped) {
  const absoluteRoot = resolve(root, UI_SCAN_ROOT)
  if (!existsSync(absoluteRoot)) {
    skipped.push({ path: absoluteRoot, reason: `引用点扫描根目录不存在（${UI_SCAN_ROOT}）` })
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
      if (!UI_CALLER_EXTENSIONS.some((extension) => name.name.endsWith(extension))) continue
      files.push(absolute)
    }
  }
  files.sort()
  return files
}

function offsetOfLine(text, lineIndex) {
  let line = 0
  for (let index = 0; index < text.length; index += 1) {
    if (line === lineIndex) return index
    if (text[index] === '\n') line += 1
  }
  return text.length
}

function matchBracket(text, index) {
  const open = text[index]
  const close = open === '{' ? '}' : open === '[' ? ']' : ')'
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
    if (char === '"' || char === "'" || char === '`') {
      quote = char
      continue
    }
    if (char === open) depth += 1
    if (char === close) {
      depth -= 1
      if (depth === 0) return cursor
    }
  }
  return -1
}

function splitTopLevel(text) {
  const items = []
  let start = 0
  let quote = ''
  for (let cursor = 0; cursor < text.length; cursor += 1) {
    const char = text[cursor]
    if (quote) {
      if (char === '\\') {
        cursor += 1
        continue
      }
      if (char === quote) quote = ''
      continue
    }
    if (char === '"' || char === "'" || char === '`') {
      quote = char
      continue
    }
    if (char === '{' || char === '[' || char === '(') {
      const end = matchBracket(text, cursor)
      if (end < 0) break
      cursor = end
      continue
    }
    if (char === ',') {
      items.push(text.slice(start, cursor))
      start = cursor + 1
    }
  }
  const tail = text.slice(start)
  if (tail.trim()) items.push(tail)
  return items.map((item) => item.trim()).filter(Boolean)
}

function namedString(objectText, name) {
  const pattern = new RegExp(`\\b${name}\\s*:\\s*(?:"([^"]*)"|'([^']*)')`)
  const match = pattern.exec(objectText)
  if (!match) return null
  return match[1] ?? match[2] ?? null
}

function joinPath(parent, child) {
  if (!child) return parent ?? ''
  if (child.startsWith('/')) return child
  if (!parent) return child
  return `${parent.replace(/\/+$/, '')}/${child}`
}

export function parseUIRouteRecords(arrayText, parentPath = null, records = []) {
  for (const item of splitTopLevel(arrayText)) {
    if (!item.startsWith('{')) continue
    const end = matchBracket(item, 0)
    const objectText = end < 0 ? item : item.slice(0, end + 1)
    const childrenIndex = objectText.search(/\bchildren\s*:\s*\[/)
    let ownText = objectText
    let childrenText = ''
    if (childrenIndex >= 0) {
      const bracket = objectText.indexOf('[', childrenIndex)
      const childrenEnd = matchBracket(objectText, bracket)
      if (childrenEnd > bracket) {
        childrenText = objectText.slice(bracket + 1, childrenEnd)
        ownText = `${objectText.slice(0, childrenIndex)}${objectText.slice(childrenEnd + 1)}`
      }
    }
    const path = joinPath(parentPath, namedString(ownText, 'path'))
    records.push({
      path,
      name: namedString(ownText, 'name'),
      component: /import\(\s*["']([^"']+)["']\s*\)/.exec(ownText)?.[1] ?? null,
      redirect: namedString(ownText, 'redirect') ?? (/\bredirect\s*:\s*[^,}\n]+/.test(ownText) ? 'expression' : null),
      requiresAuth: /\brequiresAuth\s*:\s*true\b/.test(ownText),
      allowsExtensionChildren: /\ballowsExtensionChildren\s*:\s*true\b/.test(ownText),
      coreSurface: /\bcoreSurface\s*:\s*true\b/.test(ownText),
      fullHeight: /\bfullHeight\s*:\s*true\b/.test(ownText),
      runtimeCapability: namedString(ownText, 'runtimeCapability')
    })
    if (childrenText) parseUIRouteRecords(childrenText, path, records)
  }
  return records
}

function bodyOf(lines, start) {
  const body = [lines[start]]
  for (let index = start + 1; index < lines.length && body.length < 120; index += 1) {
    if (/^(?:export|function|const|let|var|class|interface|type|async)\b/.test(lines[index])) break
    body.push(lines[index])
  }
  return body.join('\n')
}

function initializerBracket(stripped, lineIndex, line) {
  const start = offsetOfLine(stripped, lineIndex)
  const lineEnd = start + line.length
  const equals = stripped.indexOf('=', start)
  if (equals < 0 || equals > lineEnd) return -1
  const bracket = stripped.indexOf('[', equals)
  if (bracket < 0 || bracket > lineEnd) return -1
  return bracket
}

function routeBody(record) {
  return [
    `path=${record.path}`,
    `name=${record.name ?? ''}`,
    `component=${record.component ?? ''}`,
    `redirect=${record.redirect ?? ''}`,
    `requiresAuth=${record.requiresAuth}`,
    `allowsExtensionChildren=${record.allowsExtensionChildren}`,
    `coreSurface=${record.coreSurface}`
  ].join(' ')
}

export function parseUIDeclarations(text) {
  const stripped = stripComments(text)
  const lines = stripped.split('\n')
  const declarations = []
  for (let index = 0; index < lines.length; index += 1) {
    const line = lines[index]
    const exported = DECL_EXPORT_FUNCTION.exec(line)
    if (exported) {
      declarations.push({ kind: 'function', name: exported[1], exported: true, line: index + 1, body: bodyOf(lines, index) })
      continue
    }
    const value = DECL_EXPORT_VALUE.exec(line)
    if (value) {
      const bracket = initializerBracket(stripped, index, line)
      if (bracket >= 0) {
        const end = matchBracket(stripped, bracket)
        if (end > bracket) {
          const records = parseUIRouteRecords(stripped.slice(bracket + 1, end))
          if (records.length > 0) {
            for (const record of records) {
              declarations.push({
                kind: 'route',
                name: record.path,
                exported: true,
                line: index + 1,
                body: routeBody(record),
                route: record,
                container: value[1]
              })
            }
            continue
          }
        }
      }
      declarations.push({ kind: 'const', name: value[1], exported: true, line: index + 1, body: bodyOf(lines, index) })
      continue
    }
    const typeish = DECL_EXPORT_TYPEISH.exec(line)
    if (typeish) {
      const kind = /^\s*export\s+interface/.test(line) ? 'interface' : /^\s*export\s+(?:abstract\s+)?class/.test(line) ? 'class' : 'type'
      declarations.push({ kind, name: typeish[1], exported: true, line: index + 1, body: bodyOf(lines, index) })
      continue
    }
    const localFunction = DECL_LOCAL_FUNCTION.exec(line)
    if (localFunction) {
      declarations.push({ kind: 'function', name: localFunction[1], exported: false, line: index + 1, body: bodyOf(lines, index) })
      continue
    }
    const localArrow = DECL_LOCAL_ARROW.exec(line)
    if (localArrow) {
      declarations.push({ kind: 'const', name: localArrow[1], exported: false, line: index + 1, body: bodyOf(lines, index) })
      continue
    }
    const registration = REGISTRATION_CALL.exec(line)
    if (registration) {
      declarations.push({ kind: 'registration', name: registration[1], exported: false, line: index + 1, body: bodyOf(lines, index) })
    }
  }
  return declarations
}

export function packageAliasUI(relativeFile) {
  return dirname(relativeFile).split('/').slice(-2).join('.')
}

export function detectUISideEffects(body) {
  const hits = EFFECT_PATTERNS.filter(([, patterns]) => patterns.some((pattern) => pattern.test(body))).map(([effect]) => effect)
  const ordered = UI_EFFECT_ORDER.filter((effect) => hits.includes(effect))
  return ordered.length === 0 ? ['none'] : ordered
}

export function detectUISurface(entry) {
  const file = String(entry.file ?? '')
  const symbol = String(entry.name ?? '')
  const body = String(entry.body ?? '')
  if (entry.kind === 'route') return 'route'
  if (file.includes('/router/')) return 'route'
  if (/navigation|Navigation/.test(file) || /Navigation/.test(symbol)) return 'route'
  if (/style|Style|theme|Theme|tokens|palette/.test(file)) return 'style'
  if (/Style|style|Token|token|palette|Palette/.test(symbol)) return 'style'
  if (/pageProvider|PageProvider/.test(file) || /PageProvider/.test(symbol)) return 'page'
  if (/page\.provider/.test(body)) return 'page'
  return 'component'
}

function detectUIStateOwner(entry) {
  const alias = packageAliasUI(String(entry.file ?? 'front/src/unknown.ts'))
  if (entry.kind === 'route') return `${alias}@route-table`
  if (entry.kind === 'type' || entry.kind === 'interface') return `${alias}@type-only`
  if (entry.kind === 'registration') return `${alias}@registration-sink`
  const body = String(entry.body ?? '')
  if (/defineStore\(|useStore\(|reactive\(|\bref\(|computed\(/.test(body)) return `${alias}@vue-reactive`
  if (/localStorage|sessionStorage/.test(body)) return `${alias}@browser-storage`
  if (/document\.|documentElement/.test(body)) return `${alias}@document`
  if (/new Map\(|new Set\(/.test(body)) return `${alias}@in-memory`
  if (/\buse[A-Z][\w]*\(/.test(body)) return `${alias}@vue-reactive`
  return `${alias}@stateless`
}

export function uiPermissionsFor(sideEffects) {
  if (sideEffects.includes('none')) return []
  const permissions = []
  if (sideEffects.includes('dom.read')) permissions.push('ui.dom.read')
  if (sideEffects.includes('dom.write')) permissions.push('ui.dom.write')
  if (sideEffects.includes('storage.read')) permissions.push('ui.storage.read')
  if (sideEffects.includes('storage.write')) permissions.push('ui.storage.write')
  if (sideEffects.includes('network.request')) permissions.push('ui.network.request')
  if (sideEffects.includes('route.change')) permissions.push('ui.route.change')
  if (sideEffects.includes('event.subscribe')) permissions.push('ui.event.subscribe')
  return [...new Set(permissions)].sort()
}

export function uiFallbackFor(body, sideEffects, kind) {
  if (kind === 'type' || kind === 'interface') return '类型声明，无运行时保底路径'
  if (/return null/.test(body)) return '解析不到提供者时返回 null，调用方回退内建视图'
  if (/throw new Error/.test(body)) return '声明非法直接抛错，由调用方拒绝该声明'
  if (/\?\?/.test(body)) return '缺失字段回退固定默认值，不抛异常'
  if (/\|\|\s*"/.test(body)) return '空值回退默认文案，不抛异常'
  if (sideEffects.includes('dom.write')) return '写入失败原样抛出，不吞异常、不静默忽略'
  if (sideEffects.includes('none')) return '无副作用，无保底路径'
  return '异常原样透传调用方，不降级为空结果'
}

export function classifyUIEntry(entry) {
  const sideEffects = detectUISideEffects(String(entry.body ?? ''))
  return {
    ...entry,
    surface: entry.surface ?? detectUISurface(entry),
    sideEffects,
    stateOwner: detectUIStateOwner(entry),
    permissions: uiPermissionsFor(sideEffects),
    fallback: uiFallbackFor(String(entry.body ?? ''), sideEffects, entry.kind)
  }
}

function escapeLiteral(value) {
  return value.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
}

export function callerPattern(entry) {
  const name = escapeLiteral(entry.name)
  if (entry.kind === 'function' || entry.kind === 'class') return new RegExp(`(?<![\\w$.])${name}\\s*\\(`)
  if (entry.kind === 'const' || entry.kind === 'registration') return new RegExp(`(?<![\\w$.])${name}\\s*(?:\\(|\\.)`)
  return new RegExp(`(?<![\\w$])${name}(?![\\w$])`)
}

export function routeLiteralHit(line, path) {
  return line.includes(`"${path}"`) || line.includes(`'${path}'`) || line.includes(`\`${path}\``)
}

export function findUICallers(entry, relative, rootFiles, root) {
  const rootLength = resolve(root).length + 1
  const pattern = entry.kind === 'route' ? null : callerPattern(entry)
  const callers = []
  let truncated = false
  for (const absolute of rootFiles) {
    const text = readUIText(absolute)
    const probe = entry.kind === 'route' ? routeLiteralHit(text, entry.name) : text.includes(entry.name)
    if (!probe) continue
    const current = absolute.slice(rootLength)
    const lines = text.split('\n')
    for (let index = 0; index < lines.length; index += 1) {
      const lineNumber = index + 1
      if (current === relative && lineNumber === entry.line) continue
      const trimmed = lines[index].trim()
      if (trimmed.startsWith('//') || trimmed.startsWith('*') || trimmed.startsWith('/*')) continue
      const hit = entry.kind === 'route' ? routeLiteralHit(lines[index], entry.name) : pattern.test(lines[index])
      if (!hit) continue
      if (callers.length >= CALLER_LIMIT) {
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

export function scanUIEntries(root, anchors) {
  const skipped = []
  const scannedFiles = []
  const anchorFiles = collectAnchorFiles(root, anchors, skipped, scannedFiles)
  const rootFiles = scanRootFiles(root, skipped)
  const entries = []
  const rootLength = resolve(root).length + 1
  for (const absolute of anchorFiles) {
    const relative = absolute.slice(rootLength)
    for (const declaration of parseUIDeclarations(readUIText(absolute))) {
      const base = {
        symbol: declaration.kind === 'route' ? `route:${declaration.name}` : declaration.name,
        name: declaration.name,
        kind: declaration.kind,
        exported: declaration.exported,
        file: relative,
        line: declaration.line,
        route: declaration.route ?? null,
        container: declaration.container ?? null,
        body: declaration.body
      }
      const found = findUICallers(base, relative, rootFiles, root)
      entries.push(classifyUIEntry({ ...base, callers: found.callers, callersTruncated: found.truncated }))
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
    skipped: skipped.sort((left, right) => (left.path < right.path ? -1 : 1))
  }
}

export function coverageOfUI(scan) {
  const unmapped = scan.entries.filter((entry) => entry.kind === 'type' || entry.kind === 'interface' || entry.callers.length === 0)
  return {
    entries: scan.entries.length,
    unmapped: unmapped.length,
    unmappedReasons: unmapped.map((entry) => {
      if (entry.kind === 'type' || entry.kind === 'interface') return `${entry.symbol} 是类型/接口声明，不是可执行入口`
      if (entry.kind === 'route') return `路由 ${entry.symbol} 在 ${UI_SCAN_ROOT} 内未找到该路径的字面量引用与导航项（可能由模板字符串拼装或 Host 命令直达，需人工确认）`
      return `${entry.symbol} 在 ${UI_SCAN_ROOT} 内无生产引用（仅可能被同文件内部或测试引用）`
    }),
    unmappedSymbols: unmapped.map((entry) => entry.symbol)
  }
}
