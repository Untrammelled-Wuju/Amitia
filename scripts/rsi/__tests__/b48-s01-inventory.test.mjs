import assert from 'node:assert/strict'
import { mkdtempSync, mkdirSync, writeFileSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { dirname, join } from 'node:path'
import test from 'node:test'
import { parseReferences, traceDependencies } from '../b48-s01-inventory.mjs'

test('Vue 模板与注释不产生调用，跨行泛型调用保留原行号', () => {
  const text = `<template>😀 apiClient.get('/fake')</template>\n<script setup lang="ts">\n// import Missing from './missing'\nimport Real from './Real.vue'\napiClient.get<\n  Record<string, unknown>\n>('/api/real')\n</script>`
  const parsed = parseReferences(text, 'Page.vue')
  assert.deepEqual(parsed.modules, ['./Real.vue'])
  assert.equal(parsed.calls.length, 1)
  assert.equal(parsed.calls[0].line, 5)
  assert.equal(parsed.calls[0].url, '/api/real')
})

test('动态 URL 不猜测为静态端点', () => {
  const parsed = parseReferences('post(`${apiBase}/configs`, payload)', 'config.ts')
  assert.equal(parsed.calls[0].dynamic, true)
  assert.equal(parsed.calls[0].url, null)
  assert.equal(parsed.calls[0].status, 'UNMAPPED')
})

test('模板事件保留修饰符、行号和动态事件名，调用保留所属函数', () => {
  const parsed = parseReferences(`<template>\n<button @click.capture="save" @[event]="handler" />\n</template>\n<script setup>\nasync function save() { await apiClient.put('/api/value', {}) }\n</script>`, 'Page.vue')
  assert.equal(parsed.events.length, 2)
  assert.equal(parsed.events[0].line, 2)
  assert.deepEqual(parsed.events[0].modifiers, ['capture'])
  assert.equal(parsed.events[0].handler, 'save')
  assert.equal(parsed.events[0].dynamicEvent, false)
  assert.equal(parsed.events[1].dynamicEvent, true)
  assert.equal(parsed.calls[0].functionName, 'save')
})

test('动态导入与重新导出进入依赖清单', () => {
  assert.deepEqual(parseReferences(`export { x } from './x'; const p = import('./Page.vue')`, 'entry.ts').modules, ['./x', './Page.vue'])
})

test('隐式模型更新与生命周期保留为未映射触发点', () => {
  const parsed = parseReferences(`<template><input v-model.trim="settings.name" /><Widget v-model:[field]="value" /></template>\n<script setup>onMounted(load); watch(value, save);</script>`, 'Settings.vue')
  assert.equal(parsed.models.length, 2)
  assert.equal(parsed.models[0].expression, 'settings.name')
  assert.deepEqual(parsed.models[0].modifiers, ['trim'])
  assert.equal(parsed.models[1].dynamicArgument, true)
  assert.deepEqual(parsed.lifecycle.map((hook) => hook.hook), ['onMounted', 'watch'])
  assert.ok([...parsed.models, ...parsed.lifecycle].every((entry) => entry.status === 'UNMAPPED'))
})

test('解析失败保留诊断并拒绝产出正常清单', () => {
  assert.throws(() => parseReferences('const = ;', 'broken.ts'), /broken.ts/)
})

test('递归依赖终止循环，缺失和越界引用保留原因', () => {
  const root = mkdtempSync(join(tmpdir(), 'b48-inventory-'))
  try {
    const files = {
      'front/src/Page.vue': `<script setup>import './a'; import './missing'; import '../../outside';</script>`,
      'front/src/a.ts': `import './Page.vue'; apiClient.put('/api/value', {})`
    }
    for (const [file, content] of Object.entries(files)) {
      mkdirSync(dirname(join(root, file)), { recursive: true })
      writeFileSync(join(root, file), content)
    }
    const trace = traceDependencies(root, 'front/src/Page.vue')
    assert.equal(trace.files.length, 2)
    assert.equal(trace.calls.length, 1)
    assert.equal(trace.unresolved.length, 2)
    assert.match(trace.unresolved[0].reason, /未能静态定位/)
    assert.match(trace.unresolved[1].reason, /源码目录外/)
  } finally {
    rmSync(root, { recursive: true, force: true })
  }
})
