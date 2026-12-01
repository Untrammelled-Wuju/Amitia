import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { parseUIRouteRecords, stripComments } from './entry-scan-ui.mjs'

export const BUILTIN_ROUTES_FILE = 'front/src/router/builtinRoutes.ts'

export const CORE_ROUTES_FILE = 'front/src/router/coreRoutes.ts'

export const ROUTER_INDEX_FILE = 'front/src/router/index.ts'

export const PROVIDER_ROUTES_FILE = 'front/src/ui-runtime/providerRoutes.ts'

export const PROVIDER_RUNTIME_FILE = 'front/src/ui-runtime/providerRuntime.ts'

export const PROVIDER_COLLECTION_FILE = 'front/src/ui-runtime/providerCollection.ts'

export const SURFACE_CATALOG_FILE = 'front/src/ui-runtime/uiSurfaceCatalog.ts'

export const PAGE_PROVIDER_FILE = 'front/src/ui-runtime/pageProviderRegistry.ts'

export const NAVIGATION_FILE = 'front/src/ui-runtime/navigationRegistry.ts'

export const UI_TYPES_FILE = 'front/src/ui-runtime/types.ts'

export const STYLE_RUNTIME_FILE = 'front/src/ui-runtime/styleRuntime.ts'

export const STYLE_PREVIEW_FILE = 'front/src/ui-runtime/stylePreview.ts'

export const STYLE_ENGINE_FILE = 'front/src/ui-runtime/styleEngine.ts'

export const INVENTORY_FILE = 'backend/internal/extension/kernel/plugincontract/testdata/core-call-inventory.json'

const fileCache = new Map()

export function readSource(root, relative) {
  const absolute = resolve(root, relative)
  if (fileCache.has(absolute)) return fileCache.get(absolute)
  const text = readFileSync(absolute, 'utf8')
  fileCache.set(absolute, text)
  return text
}

export function clearSourceCache() {
  fileCache.clear()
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

function quotedValues(text) {
  const values = []
  const pattern = /"([^"]*)"|'([^']*)'/g
  let match = pattern.exec(text)
  while (match) {
    values.push(match[1] ?? match[2] ?? '')
    match = pattern.exec(text)
  }
  return values
}

export function extractArrayText(text, anchorPattern) {
  const anchor = anchorPattern.exec(text)
  if (!anchor) return ''
  const start = text.indexOf('[', anchor.index + anchor[0].length - 1)
  if (start < 0) return ''
  const end = matchBracket(text, start)
  if (end <= start) return ''
  return text.slice(start + 1, end)
}

export function rootNamespace(path) {
  const normalized = String(path || '').trim()
  if (!normalized.startsWith('/') || normalized === '/') return null
  const segment = normalized.slice(1).split('/')[0]?.trim()
  if (!segment || segment.startsWith(':') || segment.includes('*')) return null
  return `/${segment}`
}

export function hasSafeRouteSyntax(path) {
  const normalized = String(path || '').trim()
  if (
    !normalized.startsWith('/') ||
    normalized === '/' ||
    normalized.includes('\\') ||
    normalized.includes('?') ||
    normalized.includes('#') ||
    normalized.includes('%') ||
    normalized.includes('\u0000') ||
    rootNamespace(normalized) === null
  ) {
    return false
  }
  return normalized
    .slice(1)
    .split('/')
    .every((segment) => segment.length > 0 && segment !== '.' && segment !== '..')
}

export function parseBuiltinRouteTable(root) {
  const text = stripComments(readSource(root, BUILTIN_ROUTES_FILE))
  const arrayText = extractArrayText(text, /builtinBusinessRoutes\s*:\s*RouteRecordRaw\[\]\s*=/)
  const routes = parseUIRouteRecords(arrayText)
    .sort((left, right) => (left.path === right.path ? String(left.name ?? '').localeCompare(String(right.name ?? '')) : left.path.localeCompare(right.path)))
  const paths = new Set(routes.map((route) => route.path))
  const openRoots = new Set(routes.filter((route) => route.allowsExtensionChildren).map((route) => rootNamespace(route.path)).filter(Boolean))
  const protectedRoots = new Set([...paths].map(rootNamespace).filter((value) => value !== null && !openRoots.has(value)))
  return {
    routes,
    paths,
    openRoots,
    protectedRoots,
    byPath: new Map(routes.map((route) => [route.path, route]))
  }
}

export function parseCoreRoutePaths(root) {
  const text = stripComments(readSource(root, CORE_ROUTES_FILE))
  const arrayText = extractArrayText(text, /CORE_ROUTE_PATHS\s*=/)
  return quotedValues(arrayText)
}

export function shadowsProtectedRoute(table, coreRoutePaths, path) {
  const normalized = String(path || '').trim()
  const namespace = rootNamespace(path)
  if (namespace === null) return false
  const coreRoots = new Set(coreRoutePaths.map(rootNamespace).filter(Boolean))
  if (coreRoots.has(namespace) || table.paths.has(normalized)) return true
  if (table.openRoots.has(namespace)) return false
  return table.protectedRoots.has(namespace)
}

export function normalizeUIRoute(raw) {
  const route = (raw || '/').split(/[?#]/, 1)[0].trim() || '/'
  const prefixed = route.startsWith('/') ? route : `/${route}`
  return prefixed.length > 1 ? prefixed.replace(/\/+$/, '') : prefixed
}

export function parseUISurfaceDefinitions(root) {
  const text = stripComments(readSource(root, SURFACE_CATALOG_FILE))
  const arrayText = extractArrayText(text, /UI_SURFACE_DEFINITIONS[^=]*=\s*\[/)
  return splitTopLevel(arrayText)
    .filter((item) => item.startsWith('{'))
    .map((item) => {
      const end = matchBracket(item, 0)
      const objectText = end < 0 ? item : item.slice(0, end + 1)
      const idMatch = /\bid:\s*"([^"]+)"/.exec(objectText)
      const prefixes = /routePrefixes:\s*\[([^\]]*)\]/.exec(objectText)
      const exact = /exactRoutes:\s*\[([^\]]*)\]/.exec(objectText)
      return {
        id: idMatch ? idMatch[1] : '',
        routePrefixes: prefixes ? quotedValues(prefixes[1]) : [],
        exactRoutes: exact ? quotedValues(exact[1]) : []
      }
    })
    .filter((item) => item.id)
}

function hasPrefix(route, prefix) {
  return route === prefix || route.startsWith(`${prefix}/`)
}

export function canonicalUISurfaceId(definitions, rawRoute) {
  const route = normalizeUIRoute(rawRoute)
  const found = definitions.find(
    (definition) => definition.exactRoutes.includes(route) || definition.routePrefixes.some((prefix) => hasPrefix(route, prefix))
  )
  return found ? found.id : definitions[definitions.length - 1]?.id ?? ''
}

export function matchesSurfacePattern(surfaceId, pattern) {
  const clean = String(pattern ?? '').trim()
  if (!clean) return false
  if (clean === '*' || clean === surfaceId) return true
  if (clean.endsWith('.*')) {
    const prefix = clean.slice(0, -2)
    return surfaceId === prefix || surfaceId.startsWith(`${prefix}.`)
  }
  return false
}

function routePattern(path, pattern) {
  const clean = String(pattern ?? '').trim()
  if (!clean) return false
  if (clean === '*' || clean === '/*') return true
  if (clean === path) return true
  if (clean.endsWith('/*')) {
    const prefix = clean.slice(0, -2)
    return path === prefix || path.startsWith(`${prefix}/`)
  }
  if (!clean.includes(':')) return false
  const routeParts = path.split('/').filter(Boolean)
  const patternParts = clean.split('/').filter(Boolean)
  if (routeParts.length !== patternParts.length) return false
  return patternParts.every((part, index) => part.startsWith(':') || part === '*' || part === routeParts[index])
}

export function selectProviderEntry(provider, platform) {
  const entries = provider.entries ?? {}
  if (['windows', 'macos', 'linux'].includes(platform)) {
    if (entries[`electron_${platform}`]) return entries[`electron_${platform}`]
    if (entries.electron_desktop) return entries.electron_desktop
  }
  if (entries[platform]) return entries[platform]
  if (['android', 'ios'].includes(platform) && entries.mobile) return entries.mobile
  if (['windows', 'macos', 'linux'].includes(platform) && entries.desktop) return entries.desktop
  if (entries.web && platform === 'web') return entries.web
  return entries['*'] ?? null
}

function hasFold(values, wanted) {
  return (values ?? []).some((value) => String(value).trim().toLowerCase() === String(wanted).trim().toLowerCase())
}

export function compareVersion(left, right) {
  const parse = (raw) => {
    const normalized = String(raw).trim().replace(/^v/i, '').split('-', 1)[0] ?? ''
    const parts = normalized.split('.')
    return Array.from({ length: 4 }, (_, index) => {
      const value = Number.parseInt(parts[index] ?? '0', 10)
      return Number.isFinite(value) ? value : 0
    })
  }
  const parsedLeft = parse(left)
  const parsedRight = parse(right)
  for (let index = 0; index < parsedLeft.length; index += 1) {
    if (parsedLeft[index] < parsedRight[index]) return -1
    if (parsedLeft[index] > parsedRight[index]) return 1
  }
  return 0
}

export function providerCompatibilityIssue(provider, context, platform) {
  if (!provider.enabled) return 'provider-disabled'
  if (!selectProviderEntry(provider, platform)) return `entry-unavailable:${platform}`
  const placement = provider.placement ?? (provider.builtin ? 'any' : 'cloud')
  const ctx = context ?? { platform }
  if (placement === 'device' && !ctx.localRuntime) {
    if (!ctx.deviceId) return 'device-identity-unavailable'
    if (!ctx.deviceOnline) return 'device-offline'
  }
  const requirements = provider.deviceRequirements
  if (!requirements) return null
  if (requirements.platforms?.length && !hasFold(requirements.platforms, platform)) return `platform-unsupported:${platform}`
  if (requirements.architectures?.length) {
    if (!ctx.architecture) return 'architecture-unavailable'
    if (!hasFold(requirements.architectures, ctx.architecture)) return `architecture-unsupported:${ctx.architecture}`
  }
  if (requirements.minAppVersion) {
    if (!ctx.appVersion) return 'app-version-unavailable'
    if (compareVersion(ctx.appVersion, requirements.minAppVersion) < 0) return `app-version-required:${requirements.minAppVersion}`
  }
  if (requirements.minRuntimeVersion) {
    if (!ctx.runtimeVersion) return 'runtime-version-unavailable'
    if (compareVersion(ctx.runtimeVersion, requirements.minRuntimeVersion) < 0) return `runtime-version-required:${requirements.minRuntimeVersion}`
  }
  for (const feature of requirements.requiredFeatures ?? []) {
    if (!hasFold(ctx.deviceCapabilities, feature)) return `feature-required:${feature}`
  }
  return null
}

export function isProviderCompatible(provider, context, platform) {
  return providerCompatibilityIssue(provider, context, platform) === null
}

export function providerHasRouteSelectors(provider) {
  const metadata = provider.metadata ?? {}
  return (
    (Array.isArray(metadata.routes) && metadata.routes.length > 0) ||
    (Array.isArray(metadata.routePatterns) && metadata.routePatterns.length > 0) ||
    (Array.isArray(metadata.surfaces) && metadata.surfaces.length > 0) ||
    (Array.isArray(metadata.surfacePatterns) && metadata.surfacePatterns.length > 0)
  )
}

export function providerMatchesRoute(provider, path, definitions) {
  const metadata = provider.metadata ?? {}
  const routes = Array.isArray(metadata.routes) ? metadata.routes : []
  const routePatterns = Array.isArray(metadata.routePatterns) ? metadata.routePatterns : []
  const routeSelectors = [...routes, ...routePatterns]
    .filter((item) => typeof item === 'string')
    .map((item) => String(item ?? '').trim())
    .filter(Boolean)
  if (routeSelectors.length > 0) return routeSelectors.some((pattern) => routePattern(path, pattern))

  const surfaces = Array.isArray(metadata.surfaces) ? metadata.surfaces : []
  const surfacePatterns = Array.isArray(metadata.surfacePatterns) ? metadata.surfacePatterns : []
  const surfaceSelectors = [...surfaces, ...surfacePatterns]
    .filter((item) => typeof item === 'string')
    .map((item) => String(item ?? '').trim())
    .filter(Boolean)
  const surfaceId = canonicalUISurfaceId(definitions, path)
  return surfaceSelectors.some((pattern) => matchesSurfacePattern(surfaceId, pattern))
}

export function resolvePageProvider(providers, resolved, capability, path, context, definitions, platform = 'web') {
  const builtin =
    providers.find(
      (provider) => provider.enabled && provider.builtin && provider.capability === capability && isProviderCompatible(provider, context, platform)
    ) ?? null

  const routeCandidates = providers
    .filter(
      (provider) =>
        provider.enabled &&
        !provider.builtin &&
        isProviderCompatible(provider, context, platform) &&
        provider.capability === capability &&
        providerHasRouteSelectors(provider) &&
        providerMatchesRoute(provider, path, definitions)
    )
    .sort((left, right) => (right.priority ?? 0) - (left.priority ?? 0) || String(left.providerId).localeCompare(String(right.providerId)))
  if (routeCandidates.length > 0) return routeCandidates[0]

  if (resolved?.enabled && resolved.capability === capability && isProviderCompatible(resolved, context, platform)) {
    if (resolved.builtin) return resolved
    if (!providerHasRouteSelectors(resolved)) return resolved
  }
  return builtin
}

export function parseNavigationRegistry(root) {
  const text = stripComments(readSource(root, NAVIGATION_FILE))
  const items = []
  const pattern = /\{\s*id:\s*"([^"]+)",\s*route:\s*"([^"]+)",\s*label:\s*"([^"]+)",\s*placement:\s*"([^"]+)"/g
  let match = pattern.exec(text)
  const lines = text.split('\n')
  while (match) {
    const lineStart = text.lastIndexOf('\n', match.index) + 1
    const lineEnd = text.indexOf('\n', match.index)
    const line = text.slice(lineStart, lineEnd < 0 ? text.length : lineEnd)
    const orderMatch = /\border:\s*(\d+)/.exec(line)
    const matchArray = /\bmatch:\s*\[([^\]]*)\]/.exec(line)
    items.push({
      id: match[1],
      route: match[2],
      label: match[3],
      placement: match[4],
      order: orderMatch ? Number(orderMatch[1]) : 1000,
      match: matchArray ? quotedValues(matchArray[1]) : [],
      mobile: /\bmobile:\s*true\b/.test(line),
      profile: /\bprofile:\s*true\b/.test(line)
    })
    match = pattern.exec(text)
  }
  const titlesText = /const corePageTitles:[^{]*\{([\s\S]*?)\n\};/.exec(text)
  const pageTitles = {}
  if (titlesText) {
    const titlePattern = /"([^"]+)":\s*"([^"]+)"/g
    let titleMatch = titlePattern.exec(titlesText[1])
    while (titleMatch) {
      pageTitles[titleMatch[1]] = titleMatch[2]
      titleMatch = titlePattern.exec(titlesText[1])
    }
  }
  return { items: items.sort((left, right) => left.order - right.order || left.id.localeCompare(right.id)), pageTitles, lines }
}

export function isUINavigationItemActive(path, item) {
  if (path === item.route || path.startsWith(`${item.route}/`)) return true
  return (item.match ?? []).some((prefix) => path === prefix || path.startsWith(`${prefix}/`))
}

export function resolvePageTitle(path, items, pageTitles) {
  const override = pageTitles[path]
  if (override) return override
  const item = items.find((entry) => isUINavigationItemActive(path, entry))
  return item?.label ?? 'AI-Amitia'
}

export function parseUICapabilities(root) {
  const text = stripComments(readSource(root, UI_TYPES_FILE))
  const arrayText = extractArrayText(text, /UI_PROVIDER_CAPABILITIES[^=]*=\s*\[/)
  return quotedValues(arrayText).sort()
}

export function isUIProviderCapability(capabilities, value) {
  return capabilities.includes(String(value))
}

export function parseStyleCommandFields(root) {
  const text = stripComments(readSource(root, STYLE_PREVIEW_FILE))
  const objectText = /const ACTION_FIELDS:[^=]*=\s*\{([\s\S]*?)\n\};/.exec(text)
  const actions = {}
  if (objectText) {
    for (const item of splitTopLevel(objectText[1])) {
      const index = item.indexOf(':')
      if (index <= 0) continue
      const key = item.slice(0, index).trim()
      const bracket = item.indexOf('[', index)
      if (bracket < 0) continue
      const end = matchBracket(item, bracket)
      if (end <= bracket) continue
      actions[key] = quotedValues(item.slice(bracket + 1, end))
    }
  }
  const ruleText = /const RULE_FIELDS\s*=\s*\[([^\]]*)\]/.exec(text)
  const ruleFields = ruleText ? quotedValues(ruleText[1]) : []
  return { actions, ruleFields }
}

function kebabCase(value) {
  if (value.startsWith('--')) return value
  return value.replace(/([a-z0-9])([A-Z])/g, '$1-$2').replace(/_/g, '-').toLowerCase()
}

export function isSafeStyleProperty(property) {
  if (String(property).startsWith('--')) return /^--[a-zA-Z0-9_-]+$/.test(property)
  const mapped = kebabCase(String(property))
  if (!/^-?[a-zA-Z][a-zA-Z0-9-]*$/.test(mapped)) return false
  if (mapped.startsWith('behavior') || mapped.includes('binding')) return false
  return true
}

function isRecord(value) {
  return !!value && typeof value === 'object' && !Array.isArray(value)
}

function serializeValue(value, property) {
  if (typeof value === 'number') return Number.isFinite(value) ? String(value) : null
  if (typeof value === 'boolean') return value ? '1' : '0'
  if (Array.isArray(value)) {
    const values = value.map((item) => serializeValue(item, property))
    return values.every((item) => item !== null) ? values.join(' ') : null
  }
  if (isRecord(value)) {
    if (property.endsWith('padding') || property.endsWith('margin') || property === 'inset' || property === 'gap') {
      const top = value.top ?? value.y ?? 0
      const right = value.right ?? value.x ?? 0
      const bottom = value.bottom ?? value.y ?? top
      const left = value.left ?? value.x ?? right
      return [top, right, bottom, left].every((item) => serializeValue(item, 'padding') !== null) ? 'shorthand' : null
    }
    return null
  }
  if (value === null || value === undefined) return null
  const text = String(value).trim()
  if (!text) return null
  if (/javascript\s*:/i.test(text)) return null
  if (/expression\s*\(/i.test(text)) return null
  if (/url\s*\(/i.test(text)) return null
  if (/@import/i.test(text)) return null
  if (/behavior\s*:/i.test(text)) return null
  if (/[;{}<>]/.test(text)) return null
  return text
}

export function isSafeStyleValue(value, property) {
  if (!isSafeStyleProperty(property)) return false
  return serializeValue(value, kebabCase(String(property))) !== null
}

export function validateStyleCommand(action, changes, model) {
  const allowed = model.actions[action]
  if (!allowed) throw new Error(`未登记的 style 动作：${action}`)
  const problems = []
  if (!isRecord(changes)) return [`style command for ${action} must be an object`]
  for (const key of Object.keys(changes)) {
    if (!allowed.includes(key)) problems.push(`style field is not allowed for ${action}: ${key}`)
  }
  const rawRules =
    action === 'apply'
      ? Array.isArray(changes.rules)
        ? changes.rules
        : changes.target
          ? [changes]
          : Array.isArray(changes.targets)
            ? changes.targets
            : []
      : []
  for (const [index, rule] of rawRules.entries()) {
    if (!isRecord(rule)) {
      problems.push(`style rule ${index} must be an object`)
      continue
    }
    for (const key of Object.keys(rule)) {
      if (!model.ruleFields.includes(key)) problems.push(`style rule field is not allowed: ${key}`)
    }
    if (typeof rule.target !== 'string' || !rule.target.trim()) problems.push(`style rule ${index} target is empty`)
    if (!isRecord(rule.properties) || Object.keys(rule.properties).length === 0) problems.push(`style rule ${index} properties are empty`)
    if (isRecord(rule.properties)) {
      for (const [property, value] of Object.entries(rule.properties)) {
        if (!isSafeStyleProperty(property)) problems.push(`style property is not safe: ${property}`)
        if (!isSafeStyleValue(value, property)) problems.push(`style value is not safe: ${property}`)
      }
    }
  }
  return problems
}

export function applyStylePatchTokens(patch) {
  const mapValue = (source, key) => {
    const value = source?.[key]
    return value && typeof value === 'object' && !Array.isArray(value) ? value : {}
  }
  const tokens = {}
  const palette = mapValue(patch, 'palette')
  if (Object.keys(palette).length > 0) tokens.colors = palette
  const typography = mapValue(patch, 'typography')
  if (Object.keys(typography).length > 0) tokens.typography = typography
  const layout = mapValue(patch, 'layout')
  const spacing = mapValue(layout, 'spacing')
  if (Object.keys(spacing).length > 0) tokens.spacing = spacing
  const radius = mapValue(layout, 'radius')
  if (Object.keys(radius).length > 0) tokens.radius = radius
  for (const key of ['density', 'listItemMinHeight', 'listItemMaxHeight', 'buttonHeight', 'inputMinHeight']) {
    if (layout[key] !== undefined) tokens[key] = layout[key]
  }
  const icons = mapValue(patch, 'icons')
  if (Object.keys(icons).length > 0) tokens.icons = icons
  const components = mapValue(patch, 'components')
  if (Object.keys(components).length > 0) tokens.components = components
  return { tokens, componentVariants: mapValue(patch, 'componentVariants') }
}

const PROVIDER_ROUTE_PREFIX = 'ui-provider:'

export function providerRouteName(route) {
  return `${PROVIDER_ROUTE_PREFIX}${route.extensionId}:${route.registryProviderId}:${route.id}`
}

export function collectProviderRoutes(provider, table, coreRoutePaths) {
  if (!provider.enabled || provider.builtin || provider.capability !== 'route.registry') return []
  const rawRoutes = provider.metadata?.routes
  if (!Array.isArray(rawRoutes)) return []
  const routes = []
  for (const item of rawRoutes) {
    if (!item || typeof item !== 'object') continue
    const id = String(item.id ?? '').trim()
    const path = String(item.path ?? '').trim()
    const targetProviderId = String(item.providerId ?? '').trim()
    const capabilityValue = String(item.capability ?? 'page.provider').trim()
    if (!id || !hasSafeRouteSyntax(path) || !targetProviderId || shadowsProtectedRoute(table, coreRoutePaths, path)) continue
    routes.push({
      id,
      path,
      providerId: targetProviderId,
      registryProviderId: provider.providerId,
      extensionId: provider.extensionId,
      capability: capabilityValue,
      priority: Number(item.priority ?? provider.priority ?? 0)
    })
  }
  return routes
}

export function collectEffectiveProviderRoutes(providers, table, coreRoutePaths, capabilities) {
  const candidates = providers
    .flatMap((provider) => collectProviderRoutes(provider, table, coreRoutePaths).filter((route) => isUIProviderCapability(capabilities, route.capability)))
    .sort(
      (left, right) =>
        right.priority - left.priority ||
        left.extensionId.localeCompare(right.extensionId) ||
        left.registryProviderId.localeCompare(right.registryProviderId) ||
        left.id.localeCompare(right.id)
    )
  const routes = []
  const seenPaths = new Set()
  for (const route of candidates) {
    if (seenPaths.has(route.path)) continue
    const target = providers.find((provider) => provider.providerId === route.providerId && provider.capability === route.capability)
    if (!target || target.extensionId !== route.extensionId || !target.enabled) continue
    seenPaths.add(route.path)
    routes.push(route)
  }
  return routes
}
