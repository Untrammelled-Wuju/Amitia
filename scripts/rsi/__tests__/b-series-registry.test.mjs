import assert from 'node:assert/strict'
import { mkdtempSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  B_SERIES_CARDS,
  B_SERIES_MODULES,
  EXIT_FACES,
  anchorProblems,
  artifactPath,
  buildReport,
  cardById,
  cardsFor,
  moduleById,
  renderEvidence,
  sourceHash,
  testPathFor,
  verifyReport
} from '../lib/b-series.mjs'
import { buildMatrix, verifyMatrix } from '../b-series-matrix.mjs'
import { EXIT_VERIFY } from '../b-series-verify.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

function sampleCoverage() {
  return { entries: 12, unmapped: 1, unmappedReasons: ['legacy handler without route registration'] }
}

function sampleReport(overrides = {}) {
  const card = cardById('B01-S01')
  const report = {
    schemaVersion: 1,
    cardId: card.id,
    module: card.module,
    step: card.step,
    title: card.title,
    action: card.action,
    negative: card.negative,
    form: card.form,
    face: card.face,
    anchors: card.anchors,
    exitCode: card.exitCode,
    status: 'PASSED',
    evidence: {
      cardId: card.id,
      module: card.module,
      step: card.step,
      anchors: card.anchors,
      sourceHash: 'c'.repeat(64),
      command: 'node scripts/rsi/b01-s01-matrix.mjs',
      exitCode: card.exitCode,
      isolationProof: '未启动 Core',
      reviewer: 'rsi-b-series'
    },
    coverage: sampleCoverage(),
    checks: [
      { id: 'anchor', ok: true, detail: 'x' },
      { id: 'inventory', ok: true, detail: 'y' },
      { id: 'unmapped', ok: true, detail: 'z' }
    ],
    rows: ['row'],
    generatedAt: '2026-12-01T00:00:00.000Z'
  }
  return { ...report, ...overrides }
}

test('B 系列 51 模块 204 卡且每模块四步齐全', () => {
  assert.equal(B_SERIES_MODULES.length, 51)
  assert.equal(B_SERIES_CARDS.length, 204)
  for (const module of B_SERIES_MODULES) {
    const cards = cardsFor(module.id)
    assert.deepEqual(cards.map((card) => card.step), ['S01', 'S02', 'S03', 'S04'])
    assert.ok(module.anchors.length >= 1)
  }
  assert.equal(new Set(B_SERIES_CARDS.map((card) => card.id)).size, 204)
  assert.equal(new Set(B_SERIES_CARDS.map((card) => card.script)).size, 204)
})

test('B 系列退出码按失败面分配而不是按卡独占', () => {
  assert.deepEqual(EXIT_FACES.MATRIX, 240)
  assert.deepEqual(EXIT_FACES.CONTRACT, 241)
  assert.deepEqual(EXIT_FACES.CANDIDATE, 242)
  assert.deepEqual(EXIT_FACES.E2E, 243)
  for (const card of B_SERIES_CARDS) {
    const expected = { S01: 240, S02: 241, S03: 242, S04: 243 }[card.step]
    assert.equal(card.exitCode, expected)
  }
  const codes = new Set(B_SERIES_CARDS.map((card) => card.exitCode))
  assert.equal(codes.size, 4)
})

test('B 系列六路并行切分合计 204 卡', () => {
  const groups = {}
  for (const card of B_SERIES_CARDS) groups[card.worker] = (groups[card.worker] ?? 0) + 1
  assert.deepEqual(groups, { w1: 32, w2: 32, w3: 32, w4: 36, w5: 36, w6: 36 })
  assert.equal(Object.keys(groups).length, 6)
})

test('B 系列每个锚点在真实仓库存在且不是测试文件', () => {
  for (const module of B_SERIES_MODULES) {
    assert.deepEqual(anchorProblems(repoRoot, module), [], `${module.id} 锚点异常`)
  }
})

test('情绪和实时通话登记真实业务源码', () => {
  assert.ok(moduleById('B11').anchors.includes('backend/internal/interaction/runtime_appraisal.go'))
  assert.ok(moduleById('B30').anchors.includes('backend/internal/devicemesh/business/realtime.go'))
  assert.ok(moduleById('B30').anchors.includes('backend/internal/devicemesh/business/realtime_invitation.go'))
  assert.ok(!moduleById('B11').anchors.includes('backend/internal/emotionstate/'))
  assert.ok(!moduleById('B30').anchors.includes('backend/internal/realtime/'))
})

test('B 系列九张 UI 卡的 S02 走 NoBuiltin 审计形态，其余 S02 需要写业务代码', () => {
  const ui = ['B38', 'B39', 'B40', 'B41', 'B42', 'B43', 'B44', 'B48', 'B49']
  for (const card of B_SERIES_CARDS) {
    if (card.step !== 'S02') {
      assert.equal(card.form, card.step === 'S04' ? 'c' : 'b')
      continue
    }
    assert.equal(card.form, ui.includes(card.module) ? 'b' : 'c', `${card.id} 形态判定错误`)
  }
})

test('B 系列负向条款按模块与步骤分流', () => {
  assert.equal(cardById('B01-S01').negative, 'N1')
  assert.equal(cardById('B01-S03').negative, 'N2')
  assert.equal(cardById('B01-S04').negative, 'N3')
  assert.equal(cardById('B38-S02').negative, 'N1_B38')
  assert.equal(cardById('B51-S03').negative, 'N1_B51')
})

test('未登记卡号必须抛错', () => {
  assert.throws(() => cardById('B99-S01'), /未登记/)
  assert.throws(() => moduleById('B99'), /未登记/)
})

test('buildReport 与 verifyReport 往返一致', () => {
  const card = cardById('B01-S01')
  const report = buildReport(card, {
    status: 'PASSED',
    sourceHash: 'd'.repeat(64),
    command: 'node scripts/rsi/b01-s01-matrix.mjs',
    isolationProof: '未启动 Core',
    coverage: sampleCoverage(),
    checks: [
      { id: 'a', ok: true, detail: 'x' },
      { id: 'b', ok: true, detail: 'y' },
      { id: 'c', ok: true, detail: 'z' }
    ],
    rows: ['row']
  })
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.exitCode, 240)
  assert.equal(report.coverage.unmapped, 1)
})

test('verifyReport 拒绝错误失败面与缺失覆盖矩阵', () => {
  const wrongFace = verifyReport(sampleReport({ exitCode: 241 }))
  assert.ok(wrongFace.some((item) => item.includes('失败面')))
  const noCoverage = verifyReport(sampleReport({ coverage: {} }))
  assert.ok(noCoverage.some((item) => item.includes('coverage.entries')))
  const unmappedWithoutReasons = verifyReport(sampleReport({ coverage: { entries: 3, unmapped: 2 } }))
  assert.ok(unmappedWithoutReasons.some((item) => item.includes('unmappedReasons')))
  const badStatus = verifyReport(sampleReport({ status: 'OK' }))
  assert.ok(badStatus.some((item) => item.includes('status 非法')))
})

test('status=PASSED 但存在失败 check 必须被判违规', () => {
  const problems = verifyReport(
    sampleReport({
      checks: [
        { id: 'a', ok: true, detail: 'x' },
        { id: 'b', ok: false, detail: 'y' },
        { id: 'c', ok: true, detail: 'z' }
      ]
    })
  )
  assert.ok(problems.some((item) => item.includes('所有 checks 必须 ok')))
})

test('产物路径按 worker 分目录', () => {
  const card = cardById('B44-S01')
  const path = artifactPath(repoRoot, card)
  assert.ok(path.includes('artifacts/rsi/b-series/w6/B44-S01.json'))
  assert.match(testPathFor(card), /^scripts\/rsi\/__tests__\/b44-s01-matrix\.test\.mjs$/)
})

test('renderEvidence 首行含失败面，便于失败时定位', () => {
  const card = cardById('B02-S03')
  const text = renderEvidence(card, ['a', 'b'], { checks: 5 })
  assert.ok(text.startsWith('b02-s03 rows=2 exit=242 face=CANDIDATE checks=5'))
})

test('sourceHash 对文件集敏感且缺文件原样报错', () => {
  const first = sourceHash(repoRoot, ['scripts/rsi/lib/b-series.mjs'])
  assert.match(first, /^[0-9a-f]{64}$/)
  assert.throws(() => sourceHash(repoRoot, ['scripts/rsi/nope.mjs']), /sourceHash 目标不存在/)
})

test('覆盖矩阵工具能生成并与真实锚点对账', () => {
  const matrix = buildMatrix(repoRoot)
  assert.equal(matrix.totals.modules, 51)
  assert.equal(matrix.totals.anchors, 102)
  assert.equal(matrix.totals.emptyAnchors, 0)
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-bmatrix-'))
  const path = resolve(dir, 'MATRIX.json')
  writeFileSync(path, `${JSON.stringify(matrix, null, 2)}\n`, 'utf8')
  assert.deepEqual(verifyMatrix(repoRoot, path), [])
})

test('矩阵篡改后必须被 verifyMatrix 抓住', () => {
  const matrix = buildMatrix(repoRoot)
  matrix.modules = matrix.modules.filter((item) => item.module !== 'B51')
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-bmatrix-bad-'))
  const path = resolve(dir, 'MATRIX.json')
  writeFileSync(path, `${JSON.stringify(matrix, null, 2)}\n`, 'utf8')
  const problems = verifyMatrix(repoRoot, path)
  assert.ok(problems.some((item) => item.includes('矩阵缺少模块：B51')))
})

test('B 聚合器用 248 表达汇总失败，且施工期默认不红', () => {
  assert.equal(EXIT_VERIFY, 248)
  assert.equal(EXIT_FACES.AGGREGATE, EXIT_VERIFY)
  assert.equal(EXIT_FACES.EVIDENCE, 244)
  assert.equal(EXIT_FACES.ISOLATION, 245)
  assert.equal(EXIT_FACES.PRODUCTION, 246)
})
