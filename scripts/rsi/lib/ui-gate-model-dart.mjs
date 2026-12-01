import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { APP_ROUTES_FILE, clearDartTextCache, parseAppRouteConstants, stripDartComments } from './entry-scan-dart.mjs'

export const NAVIGATION_REGISTRY_FILE = 'mobile_app/lib/core/ui_runtime/ui_navigation_registry.dart'

export const ROUTE_REGISTRY_FILE = 'mobile_app/lib/core/ui_runtime/ui_route_registry.dart'

export const UI_PROVIDER_FILE = 'mobile_app/lib/core/ui_runtime/ui_provider.dart'

export const SURFACE_CATALOG_FILE = 'mobile_app/lib/core/ui_runtime/routing/ui_surface_catalog.dart'

export const BUILTIN_ROUTE_CATALOG_FILE = 'mobile_app/lib/core/ui_runtime/routing/builtin_route_catalog.dart'

export const CHANNEL_PRESENTATION_FILE = 'mobile_app/lib/core/ui_runtime/channel_presentation.dart'

export const CORE_DESCRIPTORS_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'

export const FLUTTER_PLATFORM = 'android'

const PANEL_ORDER = { main: 0, more: 1 }

const PLACEMENTS = ['primary', 'settings', 'profile', 'workspace', 'contextual']

const sourceCache = new Map()

export function readDartSource(root, relative) {
  const absolute = resolve(root, relative)
  if (sourceCache.has(absolute)) return sourceCache.get(absolute)
  const text = readFileSync(absolute, 'utf8')
  sourceCache.set(absolute, text)
  return text
}

export function clearDartSourceCache() {
  sourceCache.clear()
  clearDartTextCache()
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
    if (char === "'" || char === '"') {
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

function blockAfter(text, index, open = '(') {
  const start = text.indexOf(open, index)
  if (start < 0) return ''
  const end = matchBracket(text, start)
  if (end <= start) return ''
  return text.slice(start + 1, end)
}

export function quotedValues(text) {
  const values = []
  const pattern = /'([^']*)'|"([^"]*)"/g
  let match = pattern.exec(text)
  while (match) {
    values.push(match[1] ?? match[2] ?? '')
    match = pattern.exec(text)
  }
  return values
}

export function dartRootNamespace(path) {
  const normalized = String(path ?? '').trim()
  if (!normalized.startsWith('/') || normalized === '/') return null
  const segment = normalized.slice(1).split('/')[0]?.trim()
  if (!segment || segment.startsWith(':') || segment.includes('*')) return null
  return `/${segment}`
}

export function dartIsSafeProviderRouteSyntax(path) {
  const normalized = String(path ?? '').trim()
  if (
    !normalized.startsWith('/') ||
    normalized === '/' ||
    normalized.includes('\\') ||
    normalized.includes('?') ||
    normalized.includes('#') ||
    normalized.includes('%') ||
    normalized.includes('\u0000') ||
    dartRootNamespace(normalized) === null
  ) {
    return false
  }
  return normalized
    .slice(1)
    .split('/')
    .every((segment) => segment.length > 0 && segment !== '.' && segment !== '..')
}

export function parseDartAppRoutes(root) {
  return parseAppRouteConstants(root)
}

function resolveDartRouteValue(raw, routeConstants) {
  const value = String(raw ?? '').trim()
  if (value.startsWith('/')) return value
  const prefixed = /^AppRoutes\.([A-Za-z_]\w*)$/.exec(value)
  if (!prefixed) return null
  return routeConstants.get(prefixed[1]) ?? null
}

export function parseDartBuiltinNavigation(root) {
  const text = stripDartComments(readDartSource(root, NAVIGATION_REGISTRY_FILE))
  const routeConstants = parseDartAppRoutes(root)
  const arrayStart = text.indexOf('builtinItems = <UINavigationItem>[')
  const arrayEnd = arrayStart < 0 ? -1 : matchBracket(text, text.indexOf('[', arrayStart))
  const arrayText = arrayStart >= 0 && arrayEnd > arrayStart ? text.slice(arrayStart, arrayEnd + 1) : ''
  const items = []
  for (const block of navigationBlocks(arrayText)) {
    const item = navigationItemFrom(block, routeConstants)
    if (item) items.push({ ...item, source: 'builtinItems' })
  }
  const singletonStart = text.indexOf('channelMessagesItem = UINavigationItem(')
  if (singletonStart >= 0) {
    const block = text.slice(singletonStart, matchBracket(text, text.indexOf('(', singletonStart)) + 1)
    const item = navigationItemFrom(block, routeConstants)
    if (item) items.push({ ...item, source: 'channelMessagesItem', conditional: true })
  }
  return { items, routeConstants, arrayText }
}

function navigationBlocks(text) {
  const blocks = []
  const pattern = /UINavigationItem\(/g
  let match = pattern.exec(text)
  while (match) {
    const open = text.indexOf('(', match.index)
    const end = matchBracket(text, open)
    if (end > open) {
      blocks.push(text.slice(open, end + 1))
      pattern.lastIndex = end
    }
    match = pattern.exec(text)
  }
  return blocks
}

function navigationItemFrom(block, routeConstants) {
  const id = /id:\s*'([^']*)'/.exec(block)?.[1] ?? ''
  if (!id) return null
  const rawRoute = /route:\s*([^,]+),/.exec(block)?.[1] ?? ''
  const route = resolveDartRouteValue(rawRoute, routeConstants)
  const panel = /panel:\s*UINavigationPanel\.(\w+)/.exec(block)?.[1] ?? 'main'
  const placement = /placement:\s*UINavigationPlacement\.(\w+)/.exec(block)?.[1] ?? 'contextual'
  const orderText = /order:\s*(\d+)/.exec(block)?.[1]
  return {
    id,
    label: /label:\s*'([^']*)'/.exec(block)?.[1] ?? '',
    route,
    rawRoute: rawRoute.trim(),
    panel,
    placement: PLACEMENTS.includes(placement) ? placement : 'contextual',
    group: /group:\s*'([^']*)'/.exec(block)?.[1] ?? '',
    order: orderText === undefined ? 0 : Number(orderText),
    builtin: /builtin:\s*true/.test(block),
    profile: /profile:\s*true/.test(block),
    tabLabel: /tabLabel:\s*'([^']*)'/.exec(block)?.[1] ?? ''
  }
}

function setTokens(text) {
  const tokens = []
  const pattern = /'([^']*)'|"([^"]*)"|(AppRoutes\.[A-Za-z_]\w*)|([A-Za-z_]\w*)/g
  let match = pattern.exec(text)
  while (match) {
    const value = match[1] ?? match[2] ?? match[3] ?? match[4] ?? ''
    if (value) tokens.push(value)
    match = pattern.exec(text)
  }
  return tokens
}

export function parseDartProtectedModel(root) {
  const text = stripDartComments(readDartSource(root, ROUTE_REGISTRY_FILE))
  const routeConstants = parseDartAppRoutes(root)
  const collect = (name) => {
    const marker = `${name} = <String>{`
    const start = text.indexOf(marker)
    if (start < 0) return []
    const open = text.indexOf('{', start)
    const end = matchBracket(text, open)
    if (end <= open) return []
    return setTokens(text.slice(open + 1, end))
      .map((value) => (value.startsWith('AppRoutes.') ? routeConstants.get(value.slice('AppRoutes.'.length)) : value))
      .filter((value) => typeof value === 'string' && value.length > 0)
  }
  const protectedNamespaces = collect('_protectedRouteNamespaces')
  const openNamespaces = collect('_openProviderRouteNamespaces')
  const protectedPaths = collect('_protectedProviderRoutePaths')
  const shellPaths = collect('_providerContentShellPaths')
  return {
    protectedNamespaces: new Set(protectedNamespaces),
    openNamespaces: new Set(openNamespaces),
    protectedPaths: new Set(protectedPaths),
    shellPaths: new Set(shellPaths),
    counts: {
      protectedNamespaces: protectedNamespaces.length,
      openNamespaces: openNamespaces.length,
      protectedPaths: protectedPaths.length,
      shellPaths: shellPaths.length
    }
  }
}

export function dartShadowsProtectedRoute(model, path) {
  const normalized = String(path ?? '').trim()
  if (model.shellPaths.has(normalized)) return false
  if (model.protectedPaths.has(normalized)) return true
  const namespace = dartRootNamespace(path)
  if (namespace === null) return false
  if (model.openNamespaces.has(namespace)) return normalized === namespace
  return model.protectedNamespaces.has(namespace)
}

export function parseDartCapabilities(root) {
  const text = stripDartComments(readDartSource(root, UI_PROVIDER_FILE))
  const classStart = text.indexOf('abstract final class UICapability {')
  const classOpen = classStart < 0 ? -1 : text.indexOf('{', classStart)
  const classEnd = classOpen < 0 ? -1 : matchBracket(text, classOpen)
  const classText = classOpen >= 0 && classEnd > classOpen ? text.slice(classOpen + 1, classEnd) : ''
  const constants = new Map()
  const constantPattern = /static\s+const\s+([A-Za-z_]\w*)\s*=\s*'([^']*)'/g
  let constantMatch = constantPattern.exec(classText)
  while (constantMatch) {
    constants.set(constantMatch[1], constantMatch[2])
    constantMatch = constantPattern.exec(classText)
  }
  const start = classText.indexOf('static const all = <String>[')
  if (start < 0) return []
  const open = classText.indexOf('[', start)
  const end = matchBracket(classText, open)
  if (end <= open) return []
  return setTokens(classText.slice(open + 1, end))
    .map((value) => constants.get(value) ?? value)
    .filter((value) => value.includes('.'))
}

export function dartProviderEntryFor(provider, platform) {
  const entries = provider.entries ?? {}
  const supported = (key) => {
    const entry = entries[key]
    if (!entry) return null
    if (entry.type === 'web_module' || entry.type === 'webModule') return null
    return entry
  }
  if (platform === 'android' || platform === 'ios') {
    const specific = supported(`flutter_${platform}`)
    if (specific) return specific
    const mobile = supported('flutter_mobile')
    if (mobile) return mobile
  }
  if (platform === 'windows' || platform === 'macos' || platform === 'linux') {
    const specific = supported(`flutter_${platform}`)
    if (specific) return specific
    const desktop = supported('flutter_desktop')
    if (desktop) return desktop
  }
  const direct = supported(platform)
  if (direct) return direct
  if (platform === 'android' || platform === 'ios') {
    const mobile = supported('mobile')
    if (mobile) return mobile
  }
  if (platform === 'windows' || platform === 'macos' || platform === 'linux') {
    const desktop = supported('desktop')
    if (desktop) return desktop
  }
  return supported('*')
}

export function dartCompareVersion(left, right) {
  const parse = (raw) => {
    let normalized = String(raw ?? '').trim()
    if (normalized.startsWith('v') || normalized.startsWith('V')) normalized = normalized.slice(1)
    normalized = normalized.split('-')[0] ?? ''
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

function hasFold(values, wanted) {
  return (values ?? []).some((value) => String(value).trim().toLowerCase() === String(wanted).trim().toLowerCase())
}

export function dartCompatibilityIssue(provider, context, platform) {
  if (!provider.enabled) return 'provider-disabled'
  if (!dartProviderEntryFor(provider, platform)) return `entry-unavailable:${platform}`
  const placement = provider.placement ?? (provider.builtin ? 'any' : 'cloud')
  const ctx = context ?? {}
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
    if (dartCompareVersion(ctx.appVersion, requirements.minAppVersion) < 0) return `app-version-required:${requirements.minAppVersion}`
  }
  if (requirements.minRuntimeVersion) {
    if (!ctx.runtimeVersion) return 'runtime-version-unavailable'
    if (dartCompareVersion(ctx.runtimeVersion, requirements.minRuntimeVersion) < 0) return `runtime-version-required:${requirements.minRuntimeVersion}`
  }
  for (const feature of requirements.requiredFeatures ?? []) {
    if (!hasFold(ctx.deviceCapabilities, feature)) return `feature-required:${feature}`
  }
  return null
}

export function dartIsCompatible(provider, context, platform) {
  return dartCompatibilityIssue(provider, context, platform) === null
}

function activeRegistries(snapshot, platform) {
  return (snapshot.providers ?? [])
    .filter(
      (provider) =>
        provider.enabled &&
        !provider.builtin &&
        provider.capability === 'route.registry' &&
        dartIsCompatible(provider, snapshot.context, platform)
    )
    .sort((left, right) => {
      const priority = (right.priority ?? 0) - (left.priority ?? 0)
      return priority !== 0 ? priority : String(left.providerId).localeCompare(String(right.providerId))
    })
}

export function dartResolveProviderRoutes(model, snapshot, platform = FLUTTER_PLATFORM) {
  if (!snapshot) return []
  const specs = []
  for (const registry of activeRegistries(snapshot, platform)) {
    const rawRoutes = registry.metadata?.routes
    if (!Array.isArray(rawRoutes)) continue
    for (const raw of rawRoutes) {
      if (!raw || typeof raw !== 'object') continue
      const id = String(raw.id ?? '').trim()
      const path = String(raw.path ?? '').trim()
      const providerId = String(raw.providerId ?? '').trim()
      const capability = String(raw.capability ?? 'page.provider').trim()
      if (
        !id ||
        !providerId ||
        !dartIsSafeProviderRouteSyntax(path) ||
        !model.capabilities.includes(capability) ||
        dartShadowsProtectedRoute(model.protected, path)
      ) {
        continue
      }
      const target = (snapshot.providers ?? []).find((provider) => provider.providerId === providerId)
      if (
        !target ||
        target.extensionId !== registry.extensionId ||
        target.capability !== capability ||
        !target.enabled ||
        !dartIsCompatible(target, snapshot.context, platform)
      ) {
        continue
      }
      specs.push({
        registryProviderId: registry.providerId,
        extensionId: registry.extensionId,
        id,
        path,
        providerId,
        capability,
        priority: Number.isFinite(raw.priority) ? Number(raw.priority) : registry.priority ?? 0
      })
    }
  }
  specs.sort((left, right) => {
    const priority = right.priority - left.priority
    if (priority !== 0) return priority
    const extension = left.extensionId.localeCompare(right.extensionId)
    if (extension !== 0) return extension
    const registry = left.registryProviderId.localeCompare(right.registryProviderId)
    return registry !== 0 ? registry : left.id.localeCompare(right.id)
  })
  const seen = new Set()
  return specs.filter((spec) => (seen.has(spec.path) ? false : (seen.add(spec.path), true)))
}

export function dartEffectiveRouteKeys(specs, ownerKey = 'providerId') {
  return new Set(specs.map((spec) => `${ownerKey === 'providerId' ? spec.registryProviderId : spec.extensionId}\u0000${spec.path}`))
}

function hasEffectiveRoute(effectiveRoutes, ownerId, route) {
  const exact = `${ownerId}\u0000${route}`
  if (effectiveRoutes.has(exact)) return true
  const childPrefix = `${exact}/`
  return [...effectiveRoutes].some((key) => key.startsWith(childPrefix))
}

function sortNavigation(items) {
  return [...items].sort((left, right) => {
    const panel = (PANEL_ORDER[left.panel] ?? 0) - (PANEL_ORDER[right.panel] ?? 0)
    if (panel !== 0) return panel
    const group = left.group.localeCompare(right.group)
    if (group !== 0) return group
    const order = left.order - right.order
    if (order !== 0) return order
    return left.id.localeCompare(right.id)
  })
}

export function dartResolveNavigation(model, snapshot, platform = FLUTTER_PLATFORM) {
  const builtin = model.builtinItems.filter((item) => item.route !== null)
  const items = [...builtin]
  const channelVisible = snapshot
    ? (snapshot.providers ?? []).some(
        (provider) =>
          provider.enabled &&
          !provider.builtin &&
          provider.capability === 'channel.presentation' &&
          dartIsCompatible(provider, snapshot.context, platform) &&
          String(provider.metadata?.channelId ?? '').trim() !== ''
      )
    : false
  if (channelVisible && model.channelItem?.route) items.push(model.channelItem)
  const rejected = []
  if (!snapshot) return { items: sortNavigation(items), rejected, contributed: 0 }
  const providerSpecs = dartResolveProviderRoutes(model, snapshot, platform)
  const effectiveProviderRoutes = dartEffectiveRouteKeys(providerSpecs, 'providerId')
  const effectiveExtensionRoutes = dartEffectiveRouteKeys(providerSpecs, 'extensionId')
  const sources = (snapshot.providers ?? [])
    .filter(
      (provider) =>
        provider.enabled &&
        !provider.builtin &&
        (provider.capability === 'app.navigation' || provider.capability === 'route.registry') &&
        dartIsCompatible(provider, snapshot.context, platform) &&
        Array.isArray(provider.metadata?.navigationItems)
    )
    .sort((left, right) => {
      const priority = (right.priority ?? 0) - (left.priority ?? 0)
      return priority !== 0 ? priority : String(left.providerId).localeCompare(String(right.providerId))
    })
  const seenIds = new Set()
  const occupiedRoutes = new Set(items.map((item) => item.route))
  const contributed = []
  for (const provider of sources) {
    for (const value of provider.metadata.navigationItems) {
      if (!value || typeof value !== 'object') continue
      const id = String(value.id ?? '').trim()
      const label = String(value.label ?? '').trim()
      const route = String(value.route ?? '').trim()
      const compositeId = `${provider.extensionId}:${id}`
      if (id === '' || label === '' || !route.startsWith('/') || route === '/') {
        rejected.push({ id: compositeId, route, reason: 'navigation-schema-invalid' })
        continue
      }
      if (provider.capability === 'route.registry') {
        if (!hasEffectiveRoute(effectiveProviderRoutes, provider.providerId, route)) {
          rejected.push({ id: compositeId, route, reason: 'no-effective-provider-route' })
          continue
        }
      } else if (!dartShadowsProtectedRoute(model.protected, route) && !hasEffectiveRoute(effectiveExtensionRoutes, provider.extensionId, route)) {
        rejected.push({ id: compositeId, route, reason: 'no-effective-extension-route' })
        continue
      }
      if (seenIds.has(compositeId)) {
        rejected.push({ id: compositeId, route, reason: 'duplicate-navigation-id' })
        continue
      }
      seenIds.add(compositeId)
      if (occupiedRoutes.has(route)) {
        rejected.push({ id: compositeId, route, reason: 'builtin-route-occupied' })
        continue
      }
      contributed.push({
        id: compositeId,
        label,
        route,
        panel: value.panel === 'main' || (value.panel == null && (value.mobile === true || String(value.tabLabel ?? '').trim() !== '')) ? 'main' : 'more',
        placement: String(value.placement ?? value.navigationPlacement ?? '').trim().toLowerCase() || 'contextual',
        group: String(value.group ?? '扩展').trim() || '扩展',
        order: Number.isFinite(value.order) ? Number(value.order) : 1000,
        builtin: false,
        extensionId: provider.extensionId
      })
    }
  }
  return { items: sortNavigation([...items, ...contributed]), rejected, contributed: contributed.length }
}

export function parseDartSurfaces(root) {
  const text = stripDartComments(readDartSource(root, SURFACE_CATALOG_FILE))
  const specs = []
  const pattern = /MobileUISurfaceSpec\(/g
  let match = pattern.exec(text)
  while (match) {
    const open = text.indexOf('(', match.index)
    const end = matchBracket(text, open)
    if (end > open) {
      const block = text.slice(open, end + 1)
      const id = /id:\s*'([^']*)'/.exec(block)?.[1] ?? ''
      const capabilities = blockAfter(block, block.indexOf('providerCapabilities:'), '[')
      const slots = blockAfter(block, block.indexOf('slotIds:'), '[')
      if (id) {
        specs.push({
          id,
          providerCapabilities: quotedValues(capabilities),
          slotIds: quotedValues(slots)
        })
      }
      pattern.lastIndex = end
    } else {
      pattern.lastIndex = match.index + 1
    }
    match = pattern.exec(text)
  }
  const rules = []
  const fnStart = text.indexOf('String canonicalUISurfaceId(String rawRoute) {')
  const fnOpen = fnStart < 0 ? -1 : text.indexOf('{', fnStart)
  const fnEnd = fnOpen < 0 ? -1 : matchBracket(text, fnOpen)
  const body = fnOpen >= 0 && fnEnd > fnOpen ? text.slice(fnOpen + 1, fnEnd) : ''
  const ifPattern = /if\s*\(/g
  let ifMatch = ifPattern.exec(body)
  while (ifMatch) {
    const conditionOpen = body.indexOf('(', ifMatch.index)
    const conditionEnd = matchBracket(body, conditionOpen)
    if (conditionEnd <= conditionOpen) break
    const condition = body.slice(conditionOpen + 1, conditionEnd)
    const blockOpen = body.indexOf('{', conditionEnd)
    const blockEnd = blockOpen < 0 ? -1 : matchBracket(body, blockOpen)
    if (blockOpen >= 0 && blockEnd > blockOpen) {
      const blockBody = body.slice(blockOpen + 1, blockEnd)
      const surface = /return\s*'([^']+)'/.exec(blockBody)?.[1] ?? ''
      const exact = []
      const prefixes = []
      const exactPattern = /route\s*==\s*'([^']+)'/g
      let exactMatch = exactPattern.exec(condition)
      while (exactMatch) {
        exact.push(exactMatch[1])
        exactMatch = exactPattern.exec(condition)
      }
      const prefixPattern = /_hasPrefix\(route,\s*'([^']+)'\)/g
      let prefixMatch = prefixPattern.exec(condition)
      while (prefixMatch) {
        prefixes.push(prefixMatch[1])
        prefixMatch = prefixPattern.exec(condition)
      }
      const setText = /const\s*\{([^}]*)\}/.exec(condition)?.[1] ?? ''
      const members = quotedValues(setText)
      if (surface) rules.push({ surface, exact, prefixes, members })
      ifPattern.lastIndex = blockEnd
    } else {
      ifPattern.lastIndex = conditionEnd
    }
    ifMatch = ifPattern.exec(body)
  }
  const fallbackMatch = /return\s*'([^']+)'\s*;\s*\}\s*$/.exec(body.trim())
  const returns = [...body.matchAll(/return\s*'([^']+)'/g)].map((item) => item[1])
  const fallback = fallbackMatch?.[1] ?? returns[returns.length - 1] ?? 'surface.page'
  return { specs, rules, fallback }
}

function hasPrefix(route, prefix) {
  return route === prefix || route.startsWith(`${prefix}/`)
}

export function normalizeDartRoute(raw) {
  const value = String(raw ?? '')
  const cut = Math.min(...['?', '#'].map((char) => (value.indexOf(char) < 0 ? value.length : value.indexOf(char))))
  let route = value.slice(0, cut).trim()
  if (!route) return '/'
  if (!route.startsWith('/')) route = `/${route}`
  while (route.length > 1 && route.endsWith('/')) route = route.slice(0, -1)
  return route
}

export function dartCanonicalSurfaceId(model, rawRoute) {
  const route = normalizeDartRoute(rawRoute)
  for (const rule of model.surfaces.rules) {
    if (rule.exact.includes(route)) return rule.surface
    if (rule.prefixes.some((prefix) => hasPrefix(route, prefix))) return rule.surface
    if (rule.members.includes(route)) return rule.surface
  }
  return model.surfaces.fallback
}

export function dartSurfaceSpecFor(model, surfaceId) {
  return model.surfaces.specs.find((spec) => spec.id === String(surfaceId ?? '').trim()) ?? null
}

export function dartSupportsSurfaceSlot(model, surfaceId, slotId) {
  const spec = dartSurfaceSpecFor(model, surfaceId)
  if (!spec) return false
  return spec.slotIds.includes(String(slotId ?? '').trim())
}

export function dartSupportsSurfaceCapability(model, surfaceId, capability) {
  const spec = dartSurfaceSpecFor(model, surfaceId)
  if (!spec) return false
  return spec.providerCapabilities.includes(String(capability ?? '').trim())
}

export function buildDartGateModel(root) {
  const navigation = parseDartBuiltinNavigation(root)
  const protectedModel = parseDartProtectedModel(root)
  const capabilities = parseDartCapabilities(root)
  const surfaces = parseDartSurfaces(root)
  return {
    builtinItems: navigation.items.filter((item) => item.source === 'builtinItems'),
    channelItem: navigation.items.find((item) => item.source === 'channelMessagesItem') ?? null,
    routeConstants: navigation.routeConstants,
    protected: protectedModel,
    capabilities,
    surfaces,
    appRoutesFile: APP_ROUTES_FILE
  }
}
