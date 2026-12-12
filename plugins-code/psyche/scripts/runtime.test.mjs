import assert from 'node:assert/strict'
import { test } from 'node:test'
import { readFileSync } from 'node:fs'

let extension
globalThis.defineExtension = entry => { extension = entry }
await import('../src/runtime/index.mjs')
delete globalThis.defineExtension

async function start(store = new Map()) {
  const tools = {}
  const host = {
    async call(method, input) {
      if (method === 'host.character.list') return { items: ['a','b','c'].map(id => ({ id, displayName: '同名角色' })) }
      const row = store.get(input.key) || { found: false, version: 0 }
      if (method === 'host.state.get') return structuredClone(row)
      assert.equal(method, 'host.state.cas')
      if (input.expectedVersion !== row.version) return { swapped: false }
      store.set(input.key, { found: true, version: row.version + 1, value: structuredClone(input.newValue) })
      return { swapped: true }
    }
  }
  await extension.activate({ host, handlers: { bindTool(name, fn) { tools[name] = fn } } })
  return {
    command: (action, role, data = {}) => tools.command({ action, payload: { role, ...data } }),
    toggle: (role, mode) => tools.command({ action: 'set', payload: { role, mode } }),
    read: characterId => tools.context({ characterId, phase: 'read' }),
    commit: (characterId, epoch, messageId) => tools.context({ characterId, phase: 'commit', data: { messageId, epoch, at: '2026-12-12T10:00:00Z', appraisal: { eventType: 'praise', psycheDelta: .2 } } })
  }
}

test('独立角色开关、重启持久化、全部关闭和目录边界', async () => {
  const store = new Map()
  const first = await start(store)
  assert.equal((await first.command('list')).summary['已开启'], '0 / 3')
  await first.toggle('a','on')
  await first.toggle('b','on')
  const next = await start(store)
  assert.equal((await next.command('list')).summary['已开启'], '2 / 3')
  assert.deepEqual(await next.read('c'), { enabled: false })
  await next.toggle('a','off')
  assert.equal((await next.read('b')).enabled, true)
  await next.command('disableAll')
  assert.equal((await next.command('list')).summary['已开启'], '0 / 3')
  await assert.rejects(next.toggle('foreign','on'), /不属于当前空间/)
})

test('重复提交、过期回合和关闭期间的消息不能写入状态', async () => {
  const t = await start()
  await t.toggle('a','on')
  await t.toggle('b','on')
  const { epoch } = await t.read('a')
  await t.commit('a', epoch, 'turn')
  await t.commit('a', epoch, 'turn')
  assert.equal((await t.read('a')).state.valence, .59)
  assert.equal((await t.read('b')).state.valence, .5)
  await t.toggle('a','off')
  await t.commit('a', epoch, 'off')
  await t.toggle('a','on')
  await t.commit('a', epoch, 'stale')
  assert.equal((await t.command('inspect','a')).history.length, 1)
  await t.command('delete','a',{ record:'turn' })
  assert.equal((await t.command('inspect','a')).history.length, 0)
  await t.command('threshold','b',{ threshold:.1 })
  await t.commit('b',(await t.read('b')).epoch,'turn')
  assert.equal((await t.command('inspect','b')).history.length, 0)
  await assert.rejects(t.command('threshold','b',{ threshold:2 }), /阈值/)
})

test('桌面和移动页面均使用目录返回的角色 ID', async () => {
  for (const family of ['desktop','mobile']) {
    const doc = JSON.parse(readFileSync(new URL('../ui/schema/' + family + '.json',import.meta.url)))
    const roles = doc.children[0].children.find(x => x.id === 'roles')
    assert.equal(roles.props.itemActions[1].input.payload.role, '$item.id')
    assert.equal(doc.lifecycle.onMount[0].input.action, 'list')
  }
})
