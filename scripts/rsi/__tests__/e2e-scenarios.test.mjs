import assert from 'node:assert/strict'
import { existsSync, readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import test from 'node:test'
import { repoRoot } from '../toolchain-preflight.mjs'
import { SCENARIO_CATALOG } from '../e2e-scenarios.mjs'
import { loadGroups } from '../release-gate.mjs'

test('SCENARIO_CATALOG 覆盖 §38 全部 36 个端到端场景且无重复编号', () => {
  assert.equal(SCENARIO_CATALOG.length, 36)
  const ids = SCENARIO_CATALOG.map((item) => item.id)
  assert.equal(new Set(ids).size, 36)
  for (let i = 1; i <= 36; i += 1) {
    assert.ok(ids.includes(`E2E-${String(i).padStart(3, '0')}`))
  }
})

test('SCENARIO_CATALOG 引用的门禁全部登记在 M02 准入门禁中', () => {
  const m02Path = resolve(repoRoot, 'artifacts/rsi/m02-admission/M02-ADMISSION.json')
  if (!existsSync(m02Path)) return
  const m02 = JSON.parse(readFileSync(m02Path, 'utf8'))
  const gateIds = new Set((m02.gates ?? []).map((item) => item.id))
  for (const item of SCENARIO_CATALOG) {
    assert.ok(gateIds.has(item.gate), `missing M02 gate ${item.gate} for ${item.id}`)
  }
})

test('release-groups.json 中 G0-G7 无孤立依赖', () => {
  const groups = loadGroups()
  const ids = new Set(groups.groups.map((item) => item.id))
  for (const item of groups.groups) {
    for (const dep of item.blockedBy ?? []) {
      assert.ok(ids.has(dep), `unknown blockedBy ${dep} in ${item.id}`)
    }
  }
})
