import { readFileSync, readdirSync } from 'node:fs'
import { resolve } from 'node:path'
import { UI_CALLER_EXTENSIONS, classifyUIEntry, findUICallers, parseUIDeclarations, stripComments } from './entry-scan-ui.mjs'

export const WEB_SCAN_ROOT = 'front/src'

export const CLIENT_RUNTIME_FILE = 'front/src/ui-runtime/clientPluginRuntime.ts'

export const EXTENSION_PAGE_HOST_FILE = 'front/src/components/extension/ExtensionPageHost.vue'

export const PLUGIN_SURFACE_RESOLVER_FILE = 'front/src/ui-runtime/pluginSurfaceResolver.ts'

export const CLIENT_SLOT_KINDS = ['single', 'keyed', 'list', 'chain', 'hoc']

export const CLIENT_SLOT_SCOPES = ['root', 'session-maybe', 'session']

const DECLARATIVE_OPERATORS = ['eq', 'ne', 'in', 'not_in', 'contains', 'exists']

const caches = new Map()

export function readSlotSource(root, relative) {
  const absolute = resolve(root, relative)
  if (caches.has(absolute)) return caches.get(absolute)
  const text = readFileSync(absolute, 'utf8')
  caches.set(absolute, text)
  return text
}

export function clearSlotCache() {
  caches.clear()
}

export function extractVueScript(text) {
  const match = /<script\b([^>]*)>([\s\S]*?)<\/script>/.exec(text)
  if (!match) return { script: '', offset: 0, attributes: '' }
  const contentStart = match.index + match[0].indexOf('>') + 1
  const offset = text.slice(0, contentStart).split('\n').length - 1
  return { script: match[2], offset, attributes: match[1] }
}

export function extractVueTemplate(text) {
  const match = /<template>([\s\S]*)<\/template>/.exec(text)
  return match ? match[1] : ''
}

export function parseVueDeclarations(text) {
  const { script, offset } = extractVueScript(text)
  if (!script) return []
  return parseUIDeclarations(script).map((declaration) => ({ ...declaration, line: declaration.line + offset }))
}

export function frontCallerFiles(root) {
  const absoluteRoot = resolve(root, WEB_SCAN_ROOT)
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
  return files.sort()
}

export function scanVueEntries(root, relative, callerFiles) {
  const text = readSlotSource(root, relative)
  const entries = []
  for (const declaration of parseVueDeclarations(text)) {
    const base = {
      symbol: declaration.name,
      name: declaration.name,
      kind: declaration.kind,
      exported: declaration.exported,
      file: relative,
      line: declaration.line,
      route: declaration.route ?? null,
      container: declaration.container ?? null,
      body: declaration.body
    }
    const found = findUICallers(base, relative, callerFiles, root)
    entries.push(classifyUIEntry({ ...base, callers: found.callers, callersTruncated: found.truncated }))
  }
  return entries
}

export function mergeUIEntrySets(sets) {
  return sets
    .flat()
    .sort((left, right) => {
      if (left.file !== right.file) return left.file < right.file ? -1 : 1
      if (left.line !== right.line) return left.line - right.line
      return left.symbol < right.symbol ? -1 : left.symbol > right.symbol ? 1 : 0
    })
    .map(({ body, ...rest }) => rest)
}

export function parseHostSlotInventory(root) {
  const host = readSlotSource(root, EXTENSION_PAGE_HOST_FILE)
  const runtime = stripComments(readSlotSource(root, CLIENT_RUNTIME_FILE))
  const slots = new Set()
  const surfaces = new Set()
  for (const pattern of [/slotId:\s*"([^"]+)"/g, /slot-id="([^"]+)"/g]) {
    let match = pattern.exec(host)
    while (match) {
      slots.add(match[1].replace(/^`|`$/g, ''))
      match = pattern.exec(host)
    }
  }
  const surfacePattern = /data-amitia-surface="([^"]+)"/g
  let surfaceMatch = surfacePattern.exec(host)
  while (surfaceMatch) {
    surfaces.add(surfaceMatch[1])
    surfaceMatch = surfacePattern.exec(host)
  }
  const prefixesText = /const CHAT_SURFACE_SLOT_PREFIXES = \[([^\]]*)\]/.exec(runtime)?.[1] ?? ''
  const containersText = /const CHAT_SURFACE_CONTAINER_SLOT_IDS = \[([^\]]*)\]/.exec(runtime)?.[1] ?? ''
  const quoted = (textValue) => {
    const values = []
    const pattern = /"([^"]*)"|'([^']*)'/g
    let match = pattern.exec(textValue)
    while (match) {
      values.push(match[1] ?? match[2] ?? '')
      match = pattern.exec(textValue)
    }
    return values
  }
  const prefixes = quoted(prefixesText)
  const containers = quoted(containersText)
  for (const id of containers) slots.add(id)
  return { slots: [...slots].sort(), surfaces: [...surfaces].sort(), prefixes, containers }
}

export function clientScopeCanContain(parent, child, allowRootChild = false) {
  if (allowRootChild && child === 'root') return true
  if (parent === 'session') return child === 'session'
  if (parent === 'session-maybe') return child === 'session-maybe' || child === 'session'
  return true
}

function trimValue(value) {
  return String(value ?? '').trim()
}

export function slotDeclarationIssue(definition, declaredSlots) {
  const slotId = trimValue(definition.slotId)
  const parentId = trimValue(definition.parentSlotId)
  const parent = parentId ? declaredSlots.get(parentId) : undefined
  if (parentId && !parent) return `parent client slot ${parentId} is not declared`
  if (parent && !clientScopeCanContain(parent.scope ?? 'root', definition.scope ?? parent.scope ?? 'root', definition.allowRootChild)) {
    return `child slot ${slotId} cannot escape parent scope ${parent.scope}`
  }
  if (!slotId) return 'slotId is required'
  const scope = definition.scope ?? 'root'
  if (!CLIENT_SLOT_SCOPES.includes(scope)) return `client slot ${slotId} has invalid scope ${scope}`
  if (declaredSlots.has(slotId)) return `client slot ${slotId} is already declared locally`
  return null
}

export function clientContributionIssue(input, context) {
  const pluginId = trimValue(input.pluginId)
  const slotId = trimValue(input.slotId)
  const key = trimValue(input.key)
  if (!pluginId) return 'pluginId is required'
  if (!slotId) return 'slotId is required'
  if (!key) return 'client slot contribution key is required'
  if (!input.component) return 'client slot contribution component is required'
  const parent = context.declaredSlots.get(slotId)
  if (!parent) return `client slot ${slotId} is not declared`
  const contributionId = `client:${pluginId}:${slotId}:${key}`
  const childIds = new Set()
  for (const child of input.children ?? []) {
    const childSlotId = trimValue(child.slotId)
    if (childSlotId === slotId) return `child slot ${childSlotId} cannot equal its parent`
    if (childIds.has(childSlotId)) return `duplicate child slot ${childSlotId}`
    if (!clientScopeCanContain(parent.scope ?? 'root', child.scope ?? parent.scope ?? 'root', child.allowRootChild)) {
      return `child slot ${childSlotId} cannot escape parent scope ${parent.scope}`
    }
    childIds.add(childSlotId)
    const existing = context.declaredSlots.get(childSlotId)
    if (!existing) continue
    if (!acceptsChildDeclaration(context.declaredSlots, slotId, childSlotId, context.prefixes ?? [])) {
      return `child slot ${childSlotId} belongs to ${existing.parentSlotId}, not ${slotId}`
    }
    if (existing.ownerEntryId && existing.ownerEntryId !== contributionId) {
      return `child slot ${childSlotId} is already owned by ${existing.ownerEntryId}`
    }
    if (existing.kind !== child.kind) return `child slot ${childSlotId} kind mismatch: host=${existing.kind}, requested=${child.kind}`
    if ((existing.scope ?? 'root') !== (child.scope ?? 'root')) {
      return `child slot ${childSlotId} scope mismatch: host=${existing.scope ?? 'root'}, requested=${child.scope ?? 'root'}`
    }
  }
  const mapKey = `${pluginId}:${key}`
  if (context.activeContributions?.has(`${slotId}/${mapKey}`)) return `client slot contribution ${slotId}/${mapKey} already registered`
  if (context.activeContributions?.has(contributionId)) return `client contribution ${contributionId} already registered`
  const kind = parent.kind
  if (kind === 'keyed' && !trimValue(input.entryKey)) return `keyed slot ${slotId} requires entryKey`
  if (kind === 'list' && !trimValue(input.cellId)) return `list slot ${slotId} requires id`
  if (kind === 'chain' && typeof input.select !== 'function') return `chain slot ${slotId} requires select()`
  return null
}

export function sharesChatSurface(contributionSlotId, parentSlotId, prefixes) {
  const prefixList = prefixes ?? []
  return prefixList.some((prefix) => contributionSlotId === prefix || contributionSlotId.startsWith(prefix)) &&
    prefixList.some((prefix) => parentSlotId === prefix || parentSlotId.startsWith(prefix))
}

export function acceptsChildDeclaration(declaredSlots, parentSlotId, childSlotId, prefixes) {
  const existing = declaredSlots.get(childSlotId)
  if (!existing) return true
  if (!existing.parentSlotId || existing.parentSlotId === 'root') return true
  if (existing.parentSlotId === parentSlotId) return true
  return sharesChatSurface(parentSlotId, existing.parentSlotId, prefixes)
}

export function declarativeContributionIssues(spec) {
  const id = trimValue(spec.id)
  const version = trimValue(spec.version)
  const issues = []
  if (!id || !version) {
    issues.push('declarative client package id and version are required')
    return issues
  }
  for (const item of spec.contributions ?? []) {
    if (Object.prototype.hasOwnProperty.call(item, 'clientCode')) {
      issues.push(`client package ${id}@${version} contribution ${item.key || '?'} clientCode is not supported`)
      continue
    }
    const slotId = trimValue(item.slotId)
    const key = trimValue(item.key)
    const sourceExtensionId = trimValue(item.sourceExtensionId)
    const sourceContributionId = trimValue(item.sourceContributionId)
    const halfSource = (sourceExtensionId && !sourceContributionId) || (!sourceExtensionId && sourceContributionId)
    if (!slotId || !key || halfSource) {
      issues.push(`client package ${id}@${version} contribution ${key || '?'} requires both sourceExtensionId and sourceContributionId`)
      continue
    }
    if (!(sourceExtensionId && sourceContributionId)) {
      issues.push(`client package ${id}@${version} contribution ${key || '?'} requires a published schema source`)
      continue
    }
  }
  for (const node of spec.conversationNodes ?? []) {
    const key = trimValue(node.key)
    const sourceExtensionId = trimValue(node.sourceExtensionId)
    const sourceContributionId = trimValue(node.sourceContributionId)
    if (!key || !sourceExtensionId || !sourceContributionId) {
      issues.push(`client package ${id}@${version} has an invalid conversation node`)
      continue
    }
    if (!node.projection?.eventTypes?.length || !node.projection?.startEvents?.length) {
      issues.push(`conversation node ${key} requires eventTypes and startEvents`)
    }
  }
  return issues
}

export function normalizeDeclarativeMatch(value) {
  if (!Array.isArray(value)) return undefined
  const rules = value.flatMap((item) => {
    if (!item || typeof item !== 'object') return []
    const field = typeof item.field === 'string' ? item.field.trim() : ''
    if (!field) return []
    const operator = typeof item.operator === 'string' ? item.operator : 'eq'
    if (!DECLARATIVE_OPERATORS.includes(operator)) return []
    return [{ field, operator, value: item.value }]
  })
  return rules.length ? rules : undefined
}

export function matchesDeclarativeOwner(owner, rules) {
  if (!rules?.length) return true
  const lookup = (path) => {
    let current = owner
    for (const segment of path.split('.')) {
      if (!current || typeof current !== 'object' || !(segment in current)) return undefined
      current = current[segment]
    }
    return current
  }
  return rules.every((rule) => {
    const actual = lookup(rule.field)
    switch (rule.operator ?? 'eq') {
      case 'eq':
        return actual === rule.value
      case 'ne':
        return actual !== rule.value
      case 'in':
        return Array.isArray(rule.value) && rule.value.includes(actual)
      case 'not_in':
        return Array.isArray(rule.value) && !rule.value.includes(actual)
      case 'contains':
        return typeof actual === 'string' && typeof rule.value === 'string' && actual.includes(rule.value)
      case 'exists':
        return actual !== undefined && actual !== null
      default:
        return false
    }
  })
}

export function resolvePluginSurfaceKind(contribution) {
  if (String(contribution.runtimeId ?? '').trim().startsWith('host.')) return 'host_runtime'
  if (contribution.sandbox === 'schema_renderer') return 'schema'
  if (contribution.sandbox === 'host_native') return 'native'
  if (['schema_page', 'settings_section', 'panel', 'card'].includes(contribution.kind)) return 'schema'
  if (contribution.sandbox === 'client_module') return 'none'
  if (
    [
      'action',
      'menu_item',
      'toolbar_item',
      'status_item',
      'message_action',
      'composer_action',
      'desktop_command',
      'badge'
    ].includes(contribution.kind)
  ) {
    return 'native'
  }
  return 'none'
}

export function clientPageStates(root) {
  const text = readSlotSource(root, EXTENSION_PAGE_HOST_FILE)
  const block = /type PageState =([\s\S]*?);/.exec(text)?.[1] ?? ''
  const states = []
  const pattern = /\|\s*"([a-z_]+)"/g
  let match = pattern.exec(block)
  while (match) {
    states.push(match[1])
    match = pattern.exec(block)
  }
  return states
}

export const ERROR_STATES = ['failed', 'disabled', 'not_installed', 'incompatible']

export function parseClientContributionKinds(root) {
  const text = stripComments(readSlotSource(root, CLIENT_RUNTIME_FILE))
  const kinds = new Set()
  const pattern = /supportedKinds:\s*\[([^\]]*)\]/g
  let match = pattern.exec(text)
  while (match) {
    for (const value of match[1].match(/"[^"]*"|'[^']*'/g) ?? []) kinds.add(value.slice(1, -1))
    match = pattern.exec(text)
  }
  return [...kinds].sort()
}
