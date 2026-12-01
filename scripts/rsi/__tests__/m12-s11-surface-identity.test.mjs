import { test } from 'node:test'
import assert from 'node:assert/strict'
import { mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { dirname, resolve } from 'node:path'
import {
  EVIDENCE_ROWS,
  EXIT_SURFACE_IDENTITY,
  SOURCE_FILE,
  SOURCE_GATES,
  SOURCE_GUARDS,
  SOURCE_GUARD_TOTAL,
  renderEvidence,
  validateSource
} from '../m12-s11-surface-identity.mjs'

test('S11 退出码独占', () => assert.equal(EXIT_SURFACE_IDENTITY, 145))

test('S11 用例数固定', () => assert.equal(EVIDENCE_ROWS.length, 16))

test('S11 证据行前缀固定', () => {
  const text = renderEvidence({ exit: 0, passed: 16 })
  assert.equal((text.match(/m12-s11 /g) ?? []).length, 16)
})

test('S11 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 10)
  assert.equal(SOURCE_GATES.length, 11)
  assert.equal(SOURCE_GUARD_TOTAL, 21)
})

test('S11 渲染包含 16 行与守卫总数', () => {
  const text = renderEvidence({ exit: 0, passed: 16 })
  assert.ok(text.includes('rows=16 guards=21 goPassed=16'))
  assert.ok(text.includes('invocation=devicemesh-surface-identity'))
})

test('S11 证据行覆盖关键断言', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('electron and web are distinct'))
  assert.ok(EVIDENCE_ROWS[1].includes('device-only selector is ambiguous'))
  assert.ok(EVIDENCE_ROWS[4].includes('excludes other surface'))
  assert.ok(EVIDENCE_ROWS[11].includes('revoked target unresolvable'))
  assert.ok(EVIDENCE_ROWS[14].includes('deduplicates'))
  assert.ok(EVIDENCE_ROWS[15].includes('concurrent registration is single'))
})

test('S11 守卫能识破只给 deviceId 任选目标的变异', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-m12-s11-'))
  const target = resolve(root, SOURCE_FILE)
  mkdirSync(dirname(target), { recursive: true })
  const body = readFileSync(resolve(process.cwd(), SOURCE_FILE), 'utf8')
  const mutated = body
    .split('\n')
    .map((line) => {
      const trimmed = line.trim()
      const isAmbiguityReturn =
        trimmed.startsWith('return SurfaceTarget{}, fmt.Errorf') &&
        (trimmed.includes('存在 %d 个活跃 surface') || trimmed.includes('存在 %d 个活跃实例'))
      return isAmbiguityReturn ? '\t\treturn matches[0], nil' : line
    })
    .join('\n')
  assert.notEqual(mutated, body, 'ambiguity branches are missing')
  writeFileSync(target, mutated, 'utf8')

  const problems = validateSource(root)
  assert.ok(problems.includes('ambiguous selector never returns the first match'))
  assert.ok(problems.includes('device-only selector must report ambiguity'))
  assert.ok(problems.includes('ambiguity error must name candidate instances'))
})
