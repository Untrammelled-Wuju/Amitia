const CONFIG_KEY = "v1/config/"
const DISPATCH_KEY = "v1/dispatched/"
const SUPPORTED_EVENTS = new Map([
  ["conversation.created", 0.7],
  ["workflow.completed", 0.6],
  ["character.updated", 0.35],
])
const MAX_DISPATCHED = 200

function defaultConfig() {
  return { version: 1, enabled: false, authorized: false, mode: "default" }
}

function clamp(value, min, max) {
  return Math.min(max, Math.max(min, value))
}

function roleId(role) {
  return String(role?.id ?? role?.characterId ?? "").trim()
}

function normalizeRole(role) {
  const id = roleId(role)
  const profile = role?.profile && typeof role.profile === "object" ? role.profile : {}
  const personality = profile.personalityConfig && typeof profile.personalityConfig === "object" ? profile.personalityConfig : {}
  const rawInitiative = Number(personality.initiative ?? role?.initiative ?? 0.5)
  return {
    id,
    name: String(role?.displayName || role?.name || id),
    isDefault: Boolean(role?.isDefault ?? role?.default),
    disabled: Boolean(role?.disabled),
    enabled: role?.enabled === undefined ? !Boolean(role?.disabled) : Boolean(role?.enabled),
    initiative: Number.isFinite(rawInitiative) ? clamp(rawInitiative, 0, 1) : 0.5,
  }
}

function normalizeRoles(payload) {
  const list = Array.isArray(payload) ? payload : payload?.items || payload?.roles || []
  return list.map(normalizeRole).filter(role => role.id)
}

function uniqueDefaultRole(roles) {
  const matches = roles.filter(role => role.isDefault && role.enabled && !role.disabled)
  if (matches.length !== 1) return null
  return matches[0]
}

function eventSummary(eventType, payload) {
  const text = String(payload?.text ?? payload?.title ?? payload?.summary ?? payload?.name ?? "").replace(/\s+/g, " ").trim()
  if (text) return text.slice(0, 120)
  return eventType
}

export function evaluateCandidate(config, roles, event) {
  const options = config || defaultConfig()
  if (!options.enabled) return { candidate: null, reason: "extension_disabled", eligibleRoles: roles.length }
  if (!options.authorized) return { candidate: null, reason: "not_authorized", eligibleRoles: roles.length }
  const affinity = SUPPORTED_EVENTS.get(event?.eventType)
  if (affinity === undefined) return { candidate: null, reason: "unsupported_event", eligibleRoles: roles.length }
  const eligible = roles.filter(role => role.enabled && !role.disabled)
  let selected = null
  if (options.mode === "roles") {
    if (eligible.length === 0) return { candidate: null, reason: "no_authorized_role", eligibleRoles: 0 }
    let best = -Infinity
    for (const role of eligible) {
      const score = 0.6 * role.initiative + 0.4 * affinity
      if (score > best || (score === best && selected && role.id < selected.id)) {
        best = score
        selected = role
      }
    }
  } else {
    selected = uniqueDefaultRole(eligible)
    if (!selected) return { candidate: null, reason: "no_unique_default_role", eligibleRoles: eligible.length }
  }
  const summary = eventSummary(event.eventType, event.payload)
  return {
    candidate: {
      title: "主动消息",
      content: summary,
      instruction: "向用户主动发送一条消息：" + summary,
      senderRoleId: selected.id,
      senderName: selected.name,
      score: clamp(0.6 * selected.initiative + 0.4 * affinity, 0, 1),
      mode: options.mode,
      eventType: event.eventType,
    },
    reason: "selected",
    eligibleRoles: eligible.length,
  }
}

async function readState(host, key) {
  const row = await host.call("host.state.get", { key })
  if (!row?.found) return { value: null, version: 0 }
  return { value: row.value, version: row.version }
}

async function writeState(host, key, value, expectedVersion) {
  const result = await host.call("host.state.cas", { key, expectedVersion, newValue: value })
  return Boolean(result?.swapped)
}

async function loadConfig(host) {
  const row = await readState(host, CONFIG_KEY)
  if (!row.value || typeof row.value !== "object") return { config: defaultConfig(), version: row.version }
  const merged = { ...defaultConfig(), ...row.value }
  return { config: merged, version: row.version }
}

async function saveConfig(host, config) {
  for (let attempt = 0; attempt < 5; attempt += 1) {
    const row = await readState(host, CONFIG_KEY)
    const current = row.value && typeof row.value === "object" ? row.value : defaultConfig()
    const next = { ...current, ...config, version: 1 }
    if (await writeState(host, CONFIG_KEY, next, row.version)) return next
  }
  throw new Error("扩展配置写入冲突")
}

async function dispatchedIds(host) {
  const row = await readState(host, DISPATCH_KEY)
  return Array.isArray(row.value?.ids) ? row.value.ids : []
}

async function markDispatched(host, eventId) {
  for (let attempt = 0; attempt < 5; attempt += 1) {
    const row = await readState(host, DISPATCH_KEY)
    const ids = Array.isArray(row.value?.ids) ? row.value.ids : []
    if (ids.includes(eventId)) return true
    const next = [...ids, eventId].slice(-MAX_DISPATCHED)
    if (await writeState(host, DISPATCH_KEY, { ids: next }, row.version)) return true
  }
  return false
}

async function roleCatalog(host) {
  const result = await host.call("host.character.list", { includeDisabled: true })
  return normalizeRoles(result)
}

function configSummary(config, roles) {
  const enabledRoles = roles.filter(role => role.enabled && !role.disabled)
  const defaultRole = uniqueDefaultRole(enabledRoles)
  return [
    { label: "扩展状态", value: config.enabled ? "已启用" : "未启用" },
    { label: "自主推送授权", value: config.authorized ? "已授权" : "未授权" },
    { label: "发送范围", value: config.mode === "roles" ? "所有启用且获授权的角色" : "仅默认角色" },
    { label: "可用角色数", value: String(enabledRoles.length) },
    { label: "默认角色", value: defaultRole ? defaultRole.name : "未配置唯一默认角色" },
  ]
}

async function submitCandidate(host, candidate, event) {
  const requestId = ["proactive-initiative", event.eventType, event.id].join("/")
  const parsed = Date.parse(event.at)
  const base = Number.isFinite(parsed) ? parsed : Date.now()
  const remindAt = new Date(Math.max(base, Date.now() + 2000)).toISOString()
  return host.call("host.proactive_task.create", {
    requestId,
    kind: "proactive_task",
    title: candidate.title,
    content: candidate.instruction,
    characterId: candidate.senderRoleId,
    remindAt,
    systemNotification: false,
    policy: { enabled: true, ruleType: "none" },
  })
}

export async function dispatchEvent(host, log, event) {
  try {
    const id = String(event?.eventId ?? event?.id ?? "").trim()
    const eventType = String(event?.eventType ?? event?.eventTypeId ?? "").trim()
    if (!id || !eventType) return { skipped: "missing_event_id" }
    const dispatched = await dispatchedIds(host)
    if (dispatched.includes(id)) return { skipped: "already_dispatched" }
    const { config } = await loadConfig(host)
    const roles = await roleCatalog(host)
    const { candidate, reason } = evaluateCandidate(config, roles, { eventType, payload: event?.payload })
    if (!candidate) return { skipped: reason }
    const submitted = await submitCandidate(host, candidate, { ...event, id, eventType })
    await markDispatched(host, id)
    return { dispatched: id, candidate, submitted }
  } catch (error) {
    log?.warn?.(String(error?.message || error))
    return { skipped: "error", message: String(error?.message || error) }
  }
}

async function setConfig(host, patch) {
  const { config } = await loadConfig(host)
  const next = { ...config, ...patch }
  if (next.mode !== "default" && next.mode !== "roles") throw new Error("发送范围必须是 default 或 roles")
  if (typeof next.enabled !== "boolean" || typeof next.authorized !== "boolean") throw new Error("启用与授权状态必须是布尔值")
  return saveConfig(host, next)
}

async function cancelPendingCandidates(host, log) {
  try {
    const listed = await host.call("host.proactive_task.list", {})
    const items = Array.isArray(listed?.items) ? listed.items : []
    let cancelled = 0
    for (const item of items) {
      const id = String(item?.id ?? "").trim()
      if (!id) continue
      const history = await host.call("host.proactive_task.history", { id, page: 1, pageSize: 1 })
      if (Number(history?.total ?? 0) > 0) continue
      await host.call("host.proactive_task.cancel", { id, generation: Number(item?.generation ?? 0) })
      cancelled += 1
    }
    return { cancelled }
  } catch (error) {
    log?.warn?.(String(error?.message || error))
    return { cancelled: 0, error: String(error?.message || error) }
  }
}

globalThis.defineExtension({
  async activate({ host, handlers, log }) {
    handlers.bindTool("evaluate", async input => {
      const { config } = await loadConfig(host)
      let roles
      try {
        roles = Array.isArray(input?.roles) ? normalizeRoles(input.roles) : await roleCatalog(host)
      } catch (error) {
        return { candidate: null, reason: "role_catalog_unavailable", message: String(error?.message || error), config: { enabled: config.enabled, authorized: config.authorized, mode: config.mode } }
      }
      const result = evaluateCandidate(config, roles, { eventType: input?.eventType, payload: input?.payload })
      return { ...result, config: { enabled: config.enabled, authorized: config.authorized, mode: config.mode } }
    })
    handlers.bindTool("config", async input => {
      if (input?.action === "get") {
        const { config } = await loadConfig(host)
        let roles = []
        try {
          roles = await roleCatalog(host)
        } catch (error) {
          log?.warn?.(String(error?.message || error))
        }
        return { ...config, summary: configSummary(config, roles) }
      }
      if (input?.action === "set") return setConfig(host, input.config || {})
      throw new Error("未知配置操作 " + String(input?.action))
    })
  },
  async deactivate({ host, log }) {
    await cancelPendingCandidates(host, log)
  },
  _internals: { evaluateCandidate, dispatchEvent, loadConfig, setConfig, normalizeRoles, defaultConfig, configSummary },
})
