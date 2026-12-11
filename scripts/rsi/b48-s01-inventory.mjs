import { createHash } from 'node:crypto'
import { existsSync, readFileSync, readdirSync, statSync } from 'node:fs'
import { dirname, relative, resolve, sep } from 'node:path'
import { fileURLToPath } from 'node:url'
import { createRequire } from 'node:module'
import { parseBuiltinRouteTable } from './lib/ui-gate-model.mjs'

const require = createRequire(new URL('../../front/package.json', import.meta.url))
const ts = require('typescript')
const { parse } = require('@vue/compiler-sfc')

export function parseReferences(text, filename) {
  let script = text
  const events = []
  const models = []
  const lifecycle = []
  if (filename.endsWith('.vue')) {
    const parsed = parse(text, { filename })
    if (parsed.errors.length) throw new AggregateError(parsed.errors, `Vue 解析失败：${filename}`)
    function collectEvents(node) {
      for (const prop of node.props ?? []) {
        if (prop.type === 7 && prop.name === 'on') events.push({
          event: prop.arg?.content ?? null,
          dynamicEvent: prop.arg ? !prop.arg.isStatic : true,
          handler: prop.exp?.content ?? null,
          modifiers: prop.modifiers.map((modifier) => typeof modifier === 'string' ? modifier : modifier.content),
          line: prop.loc.start.line,
          status: 'UNMAPPED'
        })
        if (prop.type === 7 && prop.name === 'model') models.push({
          argument: prop.arg?.content ?? 'modelValue',
          dynamicArgument: prop.arg ? !prop.arg.isStatic : false,
          expression: prop.exp?.content ?? null,
          modifiers: prop.modifiers.map((modifier) => typeof modifier === 'string' ? modifier : modifier.content),
          line: prop.loc.start.line,
          status: 'UNMAPPED'
        })
      }
      for (const child of node.children ?? []) collectEvents(child)
    }
    if (parsed.descriptor.template?.ast) collectEvents(parsed.descriptor.template.ast)
    const characters = text.split('').map((character) => character === '\n' ? '\n' : ' ')
    for (const block of [parsed.descriptor.script, parsed.descriptor.scriptSetup].filter(Boolean)) {
      characters.splice(block.loc.start.offset, block.content.length, ...block.content.split(''))
    }
    script = characters.join('')
  }
  const source = ts.createSourceFile(filename, script, ts.ScriptTarget.Latest, true, filename.endsWith('.tsx') ? ts.ScriptKind.TSX : ts.ScriptKind.TS)
  if (source.parseDiagnostics.length) throw new Error(ts.formatDiagnostics(source.parseDiagnostics, {
    getCurrentDirectory: () => '', getCanonicalFileName: (file) => file, getNewLine: () => '\n'
  }))
  const modules = []
  const calls = []
  function visit(node) {
    if ((ts.isImportDeclaration(node) || ts.isExportDeclaration(node)) && node.moduleSpecifier && ts.isStringLiteral(node.moduleSpecifier)) modules.push(node.moduleSpecifier.text)
    if (ts.isCallExpression(node)) {
      if (node.expression.kind === ts.SyntaxKind.ImportKeyword && node.arguments[0] && ts.isStringLiteral(node.arguments[0])) modules.push(node.arguments[0].text)
      const expression = node.expression.getText(source)
      if (/^(?:onMounted|onBeforeMount|onUnmounted|onBeforeUnmount|onActivated|onDeactivated|watch|watchEffect)$/.test(expression)) lifecycle.push({
        hook: expression,
        expression: node.getText(source),
        line: source.getLineAndCharacterOfPosition(node.getStart(source)).line + 1,
        status: 'UNMAPPED'
      })
      if (/^(?:apiClient\.(?:get|post|put|patch|delete)|get|post|put|del|postUpload)$/.test(expression)) {
        const argument = node.arguments[0]
        const url = argument && (ts.isStringLiteral(argument) || ts.isNoSubstitutionTemplateLiteral(argument)) ? argument.text : null
        const template = argument && ts.isTemplateExpression(argument)
          ? {
              head: argument.head.text,
              spans: argument.templateSpans.map((span) => ({
                expression: span.expression.getText(source),
                literal: span.literal.text
              }))
            }
          : null
        let owner = node.parent
        while (owner && !ts.isFunctionLike(owner)) owner = owner.parent
        const functionName = owner?.name?.getText(source) ?? (owner?.parent && ts.isVariableDeclaration(owner.parent) ? owner.parent.name.getText(source) : null)
        calls.push({ line: source.getLineAndCharacterOfPosition(node.getStart(source)).line + 1, functionName, expression: node.getText(source), url, template, dynamic: url === null, status: 'UNMAPPED' })
      }
    }
    ts.forEachChild(node, visit)
  }
  visit(source)
  return { modules, calls, events, models, lifecycle }
}

export function traceDependencies(root, entry, cache = new Map()) {
  const sourceRoot = resolve(root, 'front/src')
  const pending = [resolve(root, entry)]
  const visited = new Set()
  const imports = []
  const calls = []
  const unresolved = []
  const events = []
  const models = []
  const lifecycle = []
  while (pending.length) {
    const file = pending.pop()
    if (visited.has(file)) continue
    visited.add(file)
    const text = readFileSync(file, 'utf8')
    const from = relative(root, file).split(sep).join('/')
    let parsed = cache.get(file)
    if (!parsed) {
      parsed = parseReferences(text, file)
      cache.set(file, parsed)
    }
    calls.push(...parsed.calls.map((call) => ({ file: from, ...call })))
    events.push(...parsed.events.map((event) => ({ file: from, ...event })))
    models.push(...parsed.models.map((model) => ({ file: from, ...model })))
    lifecycle.push(...parsed.lifecycle.map((hook) => ({ file: from, ...hook })))
    for (const specifier of parsed.modules) {
      if (!specifier.startsWith('@/') && !specifier.startsWith('.')) continue
      const base = specifier.startsWith('@/') ? resolve(sourceRoot, specifier.slice(2)) : resolve(dirname(file), specifier)
      if (base !== sourceRoot && !base.startsWith(`${sourceRoot}${sep}`)) {
        unresolved.push({ file: from, specifier, reason: '引用位于前端源码目录外' })
        continue
      }
      const target = [base, ...['.ts', '.tsx', '.vue', '.js', '/index.ts', '/index.js'].map((suffix) => base + suffix)].find((candidate) => existsSync(candidate) && statSync(candidate).isFile())
      if (!target) {
        unresolved.push({ file: from, specifier, reason: '未能静态定位本地模块' })
        continue
      }
      imports.push({ file: from, target: relative(root, target).split(sep).join('/') })
      if (/\.(?:ts|tsx|vue|js)$/.test(target)) pending.push(target)
    }
  }
  return { files: [...visited].map((file) => relative(root, file).split(sep).join('/')).sort(), imports, calls, events, models, lifecycle, unresolved }
}

function sourceFiles(root, directory) {
  return readdirSync(resolve(root, directory), { withFileTypes: true }).flatMap((entry) => {
    const file = `${directory}/${entry.name}`
    if (entry.isDirectory()) return sourceFiles(root, file)
    return entry.isFile() && /\.(?:ts|tsx|vue|js)$/.test(file) ? [file] : []
  }).sort()
}

export function inventory(root) {
  const routeFile = 'front/src/router/builtinRoutes.ts'
  const navigationFile = 'front/src/navigation/settings-navigation.ts'
  const table = parseBuiltinRouteTable(root).routes
  const routes = table
    .filter((route) => route.path === '/settings' || route.path.startsWith('/settings/'))
    .map((route) => {
      const file = route.component?.startsWith('@/') ? `front/src/${route.component.slice(2)}` : null
      return {
        path: route.path,
        component: file,
        exists: file !== null && existsSync(resolve(root, file)),
        redirect: route.redirect,
        routeAuthDeclared: route.requiresAuth,
        status: 'UNMAPPED',
        reason: '页面内操作、间接调用、权限和状态归属尚未逐项核实'
      }
    })
  const navigation = readFileSync(resolve(root, navigationFile), 'utf8')
  const menuPaths = [...navigation.matchAll(/\bpath:\s*["']([^"']+)["']/g)].map((match) => match[1])
  const externalMenuPaths = [...new Set(menuPaths.filter((path) => !path.startsWith('/settings/')))].sort()
  const externalRoutes = externalMenuPaths.map((path) => {
    const route = table.find((record) => record.path === path)
    const component = route?.component?.startsWith('@/') ? `front/src/${route.component.slice(2)}` : null
    return { path, component, exists: component !== null && existsSync(resolve(root, component)), status: 'UNMAPPED' }
  })
  const entryRoutes = [...routes, ...externalRoutes]
  const cache = new Map()
  const traces = entryRoutes.filter((route) => route.exists).map((route) => ({ path: route.path, ...traceDependencies(root, route.component, cache) }))
  const entryFiles = [...new Set([
    ...entryRoutes.map((route) => route.component).filter(Boolean),
    ...sourceFiles(root, 'front/src/views/settings'),
    ...sourceFiles(root, 'front/src/views/model-config')
  ])].sort().map((file) => ({
    file,
    routes: entryRoutes.filter((route) => route.component === file).map((route) => route.path),
    ...parseReferences(readFileSync(resolve(root, file), 'utf8'), file),
    stateOwner: 'UNMAPPED',
    permissions: 'UNMAPPED',
    sideEffects: 'UNMAPPED',
    fallback: 'UNMAPPED'
  }))
  const files = [routeFile, navigationFile, ...entryFiles.map((entry) => entry.file), ...traces.flatMap((trace) => trace.files)]
  const hashes = Object.fromEntries([...new Set(files)].sort().filter((file) => existsSync(resolve(root, file))).map((file) => [file, createHash('sha256').update(readFileSync(resolve(root, file))).digest('hex')]))
  return { routes, externalMenuPaths, externalRoutes, entryFiles, traces, hashes, status: 'IN_PROGRESS' }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  const result = inventory(process.cwd())
  process.stdout.write(`${JSON.stringify(result, null, 2)}\n`)
  if (result.routes.length === 0 || [...result.routes, ...result.externalRoutes].some((route) => !route.exists)) process.exitCode = 1
}
