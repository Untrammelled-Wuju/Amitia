const baseline = () => ({
  valence: .5, dominance: .5, arousal: .5, moodValence: .5, moodArousal: .5,
  stress: 0, fatigue: .3, moodPressure: .5, socialLoad: .2, recoveryHours: 0,
})
const clamp = v => Math.round(Math.min(1, Math.max(0, v)) * 10000) / 10000
const pct = v => Math.round(v * 100) + '%'
const label = s => s.stress > .55 ? '紧张' : s.valence > .55 ? '积极' : s.valence < .45 ? '消极' : '平静'
const date = at => new Date(at).toLocaleString('zh-CN', { hour12: false })
const needNames = { connection: '连接', reassurance: '安心', autonomy: '自主', clarity: '清晰', novelty: '新鲜', expression: '表达', rest: '休息' }
const relations = { trust: '信任', familiarity: '熟悉', security: '安全感', tension: '张力', repairConfidence: '修复信心', boundary: '边界' }

function coreClock(value) {
  const raw = typeof value === 'string' ? value : ''
  const instant = value instanceof Date ? value : new Date(raw || Date.now())
  if (Number.isNaN(instant.getTime())) return null
  const match = raw.match(/([+-])(\d{2}):?(\d{2})$/)
  let offsetMinutes = -instant.getTimezoneOffset()
  if (match) offsetMinutes = (match[1] === '-' ? -1 : 1) * (Number(match[2]) * 60 + Number(match[3]))
  const local = new Date(instant.getTime() + offsetMinutes * 60000)
  return {
    instant,
    offsetMinutes,
    year: local.getUTCFullYear(),
    month: local.getUTCMonth() + 1,
    day: local.getUTCDate(),
    hour: local.getUTCHours(),
    minute: local.getUTCMinutes(),
    weekday: local.getUTCDay(),
    dateKey: `${local.getUTCFullYear()}-${String(local.getUTCMonth() + 1).padStart(2, '0')}-${String(local.getUTCDate()).padStart(2, '0')}`,
  }
}

function advance(state, appraisal, at) {
  const clock = coreClock(at)
  const hour = clock ? clock.hour : new Date(at).getHours()
  const cost = .03 * (hour >= 22 || hour < 6 ? 1.5 : hour >= 14 && hour < 16 ? 1.2 : 1) * (1 + state.stress * 1.5)
  const delta = appraisal?.psycheDelta ?? 0
  const pressure = Math.max(0, (appraisal?.severity ?? 0) - .6)
  const events = new Map([
    ['praise', [.06 + delta * .15, .04, .04, -.04, .02]],
    ['cold', [-.05 + delta * .12, -.03, -.03, .03, -.02]],
    ['help', [.02, .03, .02, .02, -.03]],
    ['complaint', [-.04, .02, -.02, .05, -.04]],
    ['boundary_cross', [-.02, .05, -.04, .06, -.02]],
    ['apology', [.03, -.02, .03, -.02, -.01]],
    ['emotional', [delta * .18, .06, -.02, .03, -.03]],
    ['chat', [.01, 0, 0, 0, -.01]],
  ])
  const [v, a, d, stress, energy] = events.get(appraisal?.eventType ?? 'chat') ?? [0, 0, 0, 0, -.01]
  const next = {
    ...state, valence: clamp(state.valence + v), arousal: clamp(state.arousal + a),
    dominance: clamp(state.dominance + d), moodValence: clamp(state.moodValence + v * .1),
    moodArousal: clamp(state.moodArousal + a * .08), stress: clamp(state.stress + stress + pressure * .1),
    fatigue: clamp(state.fatigue + cost - energy + pressure * .06), socialLoad: clamp(state.socialLoad + Math.abs(delta) * .08),
  }
  next.moodPressure = clamp(.5 + (.5 - next.moodValence) * .5 + next.stress * .25)
  return next
}

async function read(host, id) {
  if (typeof id !== 'string' || !id.trim()) throw new Error('缺少角色 ID')
  const key = 'role.' + encodeURIComponent(id)
  const row = await host.call('host.state.get', { key })
  if (typeof row?.found !== 'boolean') throw new Error('host.state.get: ' + JSON.stringify(row))
  const value = row.found ? row.value : { enabled: false, epoch: 0, state: baseline(), history: [], seen: [], threshold: 0, record: true }
  return { value, version: row.version, key }
}

async function update(host, id, change) {
  const row = await read(host, id)
  const next = change(row.value)
  if (!next) return
  const result = await host.call('host.state.cas', { key: row.key, expectedVersion: row.version, newValue: next })
  if (!result?.swapped) throw new Error('保存角色状态冲突 ' + id + ' ' + JSON.stringify(result))
}

async function context(host, { characterId, phase, data }) {
  if (phase === 'read') {
    const { value } = await read(host, characterId)
    return value.enabled ? { enabled: true, epoch: String(value.epoch), state: value.state } : { enabled: false }
  }
  if (phase !== 'commit' || !data?.messageId || !Number.isFinite(Date.parse(data.at))) throw new Error('无效的会话事件 ' + JSON.stringify({ phase, data }))
  await update(host, characterId, row => {
    if (!row.enabled || String(row.epoch) !== data.epoch || row.seen.includes(data.messageId)) return
    const state = advance(row.state, data.appraisal, data.at)
    const intensity = Math.max(...Object.keys(state).map(k => Math.abs(state[k] - row.state[k])))
    const entry = { id: data.messageId, at: data.at, label: label(state), valence: state.valence, stress: state.stress, energy: 1 - state.fatigue }
    return {
      ...row, state, at: data.at, relationship: data.relationship, needs: data.needs, beliefs: data.beliefs,
      history: row.record && intensity >= row.threshold ? [entry, ...row.history].slice(0, 100) : row.history,
      seen: [data.messageId, ...row.seen].slice(0, 128),
    }
  })
  return { ok: true }
}

async function command(host, { action, payload = {} }) {
  const catalog = await host.call('host.character.list', { includeDisabled: true })
  if (!Array.isArray(catalog?.items)) throw new Error('host.character.list: ' + JSON.stringify(catalog))
  const roles = catalog.items
  const selected = payload.role || payload.characterId || (['list', 'disableAll'].includes(action) ? roles[0]?.id : undefined)
  if (!selected && !['list', 'disableAll'].includes(action)) throw new Error('请先选择角色')
  if (selected && !roles.some(r => r.id === selected)) throw new Error('角色不属于当前空间 ' + selected)
  const set = (id, enabled) => update(host, id, row => row.enabled === enabled ? null : { ...row, enabled, epoch: row.epoch + 1 })
  switch (action) {
    case 'list':
    case 'inspect': break
    case 'set':
      if (!['on','off'].includes(payload.mode)) throw new Error('无效开关 ' + payload.mode)
      await set(selected, payload.mode === 'on')
      break
    case 'disableAll':
      for (const role of roles) await set(role.id, false)
      break
    case 'delete':
      if (!payload.record) throw new Error('缺少历史记录 ID')
      await update(host, selected, row => ({ ...row, history: row.history.filter(x => x.id !== payload.record) }))
      break
    case 'clear':
      if (!payload.role) throw new Error('请先选择角色')
      await update(host, selected, row => ({ ...row, history: [] }))
      break
    case 'record':
      await update(host, selected, row => ({ ...row, record: !row.record }))
      break
    case 'threshold': {
      const threshold = payload.threshold
      if (!Number.isFinite(threshold) || threshold < 0 || threshold > 1) throw new Error('记录阈值应在 0 到 1 之间 ' + payload.threshold)
      await update(host, selected, row => ({ ...row, threshold }))
      break
    }
    default: throw new Error('未知心理状态操作 ' + action)
  }
  const records = new Map()
  for (const role of roles) records.set(role.id, (await read(host, role.id)).value)
  const current = records.get(selected)
  const state = current?.state
  const active = roles.filter(r => records.get(r.id).enabled)
  const roleName = r => r.displayName || r.id
  const enabled = current?.enabled
  return {
    selected, summary: { '已开启': active.length + ' / ' + roles.length, '使用中': active.map(roleName).join('、') || '未选择角色' },
    roles: roles.map(r => {
      const row = records.get(r.id)
      return { id: r.id, name: roleName(r), summary: row.enabled ? '已开启 · ' + label(row.state) : '未开启', button: row.enabled ? '关闭' : '开启', mode: row.enabled ? 'off' : 'on' }
    }),
    overview: current ? { '角色': roleName(roles.find(r => r.id === selected)), '心理状态': enabled ? label(state) : '已关闭，停止采样', '采样时间': current.at ? date(current.at) : '暂无采样', '历史记录': current.record ? '开启 · 阈值 ' + pct(current.threshold) : '关闭' } : {},
    metrics: enabled ? { '积极': pct(state.valence), '消极': pct(1-state.valence), '唤醒度': pct(state.arousal), '支配度': pct(state.dominance), '效价': pct(state.moodValence), '张力': pct(state.moodArousal), '压力': pct(state.stress), '精力': pct(1-state.fatigue) } : {},
    needs: Object.fromEntries((current?.needs ?? []).map(n => [needNames[n.kind] || n.kind, pct(n.level)])),
    relationship: Object.fromEntries(Object.entries(current?.relationship ?? {}).filter(([k]) => relations[k]).map(([k,v]) => [relations[k], pct(v)])),
    beliefs: Object.fromEntries((current?.beliefs ?? []).map(b => [b.key, b.value + ' · ' + pct(b.confidence)])),
    history: (current?.history ?? []).map(h => ({ role: selected, id: h.id, title: date(h.at) + ' · ' + h.label, detail: '积极 ' + pct(h.valence) + '　压力 ' + pct(h.stress) + '　精力 ' + pct(h.energy) })),
  }
}

globalThis.defineExtension({
  async activate({ host, handlers }) {
    handlers.bindTool('command', input => command(host, input))
    handlers.bindTool('context', input => context(host, input))
  },
})
