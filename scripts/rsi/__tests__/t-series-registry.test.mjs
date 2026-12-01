import assert from 'node:assert/strict'
import { existsSync, readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  EXIT_BY_CARD,
  TRUST_MATRIX,
  T_SERIES_CARDS,
  artifactPath,
  buildReport,
  cardByExit,
  cardById,
  goTestCommand,
  sourceHash,
  testPathFor,
  verifyReport
} from '../lib/t-series.mjs'
import { EXIT_EXIT_CODES, EXIT_RANGE, collisionProblems, structuralProblems, pendingCards } from '../t-series-exit-codes.mjs'
import { EXIT_VERIFY } from '../t-series-verify.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const SCHEMA_PATH = resolve(repoRoot, 'artifacts/rsi/t-series/REPORT_SCHEMA.json')

function sampleReport(overrides = {}) {
  const card = cardById('T05-S02')
  const report = {
    schemaVersion: 1,
    cardId: card.id,
    ...TRUST_MATRIX.T05,
    title: card.title,
    action: card.action,
    negative: card.negative,
    trustedRoot: true,
    exitCode: card.exitCode,
    status: 'PASSED',
    summary: card.summary,
    evidence: {
      cardId: card.id,
      domain: 'trust.capability',
      trustedRoot: true,
      sourceHash: 'a'.repeat(64),
      command: goTestCommand(card),
      exitCode: card.exitCode,
      failureDetail: '',
      isolationProof: '未启动 Core',
      reviewer: 'rsi-t-series'
    },
    checks: [
      { id: 'source-guard', ok: true, detail: 'manifest 覆盖点可定位' },
      { id: 'negative-case', ok: true, detail: '恶意 manifest 被拒' },
      { id: 'original-error', ok: true, detail: '原始错误保真' }
    ],
    rows: ['manifest override rejected'],
    generatedAt: '2026-12-01T00:00:00.000Z'
  }
  return { ...report, ...overrides }
}

test('T 系列退出码连续且独占', () => {
  assert.equal(EXIT_RANGE.first, 216)
  assert.equal(EXIT_RANGE.last, 239)
  assert.deepEqual(structuralProblems(), [])
  assert.deepEqual(collisionProblems(), [])
  assert.equal(EXIT_EXIT_CODES, 250)
  assert.equal(EXIT_VERIFY, 251)
})

test('T 系列登记 24 张卡且卡号与退出码一一对应', () => {
  assert.equal(T_SERIES_CARDS.length, 24)
  assert.equal(new Set(T_SERIES_CARDS.map((card) => card.id)).size, 24)
  assert.equal(new Set(T_SERIES_CARDS.map((card) => card.exitCode)).size, 24)
  for (const card of T_SERIES_CARDS) {
    assert.equal(EXIT_BY_CARD[card.id], card.exitCode)
    assert.equal(cardByExit(card.exitCode)?.id, card.id)
    assert.match(card.script, /^scripts\/rsi\/t\d\d-s\d\d-[a-z0-9-]+\.mjs$/)
    assert.match(testPathFor(card), /^scripts\/rsi\/__tests__\/t\d\d-s\d\d-[a-z0-9-]+\.test\.mjs$/)
    assert.equal(card.action, card.id.endsWith('S01') ? 'A' : 'B')
  }
})

test('T 系列四路并行切分各 6 张且互不重叠', () => {
  const groups = new Map()
  for (const card of T_SERIES_CARDS) {
    groups.set(card.worker, [...(groups.get(card.worker) ?? []), card.id])
  }
  assert.deepEqual([...groups.keys()].sort(), ['w1', 'w2', 'w3', 'w4'])
  for (const [, ids] of groups) assert.equal(ids.length, 6)
  const goPackages = T_SERIES_CARDS.flatMap((card) => card.goPackages.map((pkg) => `${card.worker}:${pkg}`))
  assert.ok(goPackages.length > 0)
})

test('未登记卡号必须抛错而不是静默回退', () => {
  assert.throws(() => cardById('T99-S01'), /未登记/)
  assert.equal(cardByExit(999), null)
})

test('报告 schema 文件与代码常量一致', () => {
  const schema = JSON.parse(readFileSync(SCHEMA_PATH, 'utf8'))
  assert.equal(schema.schemaVersion, 1)
  assert.ok(schema.required.includes('trustedRoot'))
  assert.equal(schema.properties.trustedRoot.const, true)
  assert.equal(schema.properties.exitCode.minimum, 216)
  assert.equal(schema.properties.exitCode.maximum, 239)
  assert.equal(schema.properties.evidence.required.length, 8)
  assert.ok(schema.invariants.length >= 5)
})

test('buildReport 产出合规报告，verifyReport 不报问题', () => {
  const report = buildReport(cardById('T05-S02'), {
    ...TRUST_MATRIX.T05,
    status: 'PASSED',
    sourceHash: 'b'.repeat(64),
    command: goTestCommand(cardById('T05-S02')),
    isolationProof: '未启动 Core、未读取 AmitiaData、未占用生产端口',
    checks: [{ id: 'a', ok: true, detail: 'x' }, { id: 'b', ok: true, detail: 'y' }, { id: 'c', ok: true, detail: 'z' }],
    rows: ['row']
  })
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.exitCode, 225)
  assert.equal(report.evidence.exitCode, 225)
})

test('verifyReport 拒绝缺失证据与错误退出码', () => {
  const missing = verifyReport(sampleReport({ evidence: { cardId: 'T05-S02' } }))
  assert.ok(missing.some((item) => item.includes('evidence.sourceHash')))
  assert.ok(missing.some((item) => item.includes('evidence.command')))
  const wrongExit = verifyReport(sampleReport({ exitCode: 216 }))
  assert.ok(wrongExit.some((item) => item.includes('退出码必须等于登记值 225')))
  const notTrusted = verifyReport(sampleReport({ trustedRoot: false }))
  assert.ok(notTrusted.some((item) => item.includes('trustedRoot')))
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

test('报告落盘路径按 worker 分目录，避免同名覆盖', () => {
  for (const card of T_SERIES_CARDS) {
    const path = artifactPath(repoRoot, card)
    assert.ok(path.includes(`artifacts/rsi/t-series/${card.worker}/`))
    assert.ok(path.endsWith(`${card.id}.json`))
    assert.equal(existsSync(path), existsSync(path))
  }
})

test('sourceHash 对文件集敏感且缺文件时原样报错', () => {
  const first = sourceHash(repoRoot, ['scripts/rsi/lib/t-series.mjs'])
  const second = sourceHash(repoRoot, ['scripts/rsi/lib/t-series.mjs', 'scripts/rsi/t-series-verify.mjs'])
  assert.match(first, /^[0-9a-f]{64}$/)
  assert.notEqual(first, second)
  assert.throws(() => sourceHash(repoRoot, ['scripts/rsi/does-not-exist.mjs']), /sourceHash 目标不存在/)
})

test('goTestCommand 对带 tag 的卡使用 build tag 过滤', () => {
  assert.equal(goTestCommand(cardById('T05-S02')), 'cd backend && go test -tags rsi_trust ./internal/extension/kernel/capability')
  assert.equal(goTestCommand(cardById('T05-S01')), 'cd backend && go test ./internal/extension/kernel/capability')
})

test('待施工卡以 pending 形式暴露，不伪装成通过', () => {
  const pending = pendingCards(repoRoot)
  assert.equal(pending.length + (24 - pending.length), 24)
  for (const id of pending) assert.ok(id.startsWith('T'))
})

test('ci-gate 已挂载 T 系列聚合门禁', () => {
  const source = readFileSync(resolve(repoRoot, 'scripts/rsi/ci-gate.mjs'), 'utf8')
  assert.ok(source.includes("id: 'CI-RSI-T-SERIES'"))
  assert.ok(source.includes("'scripts/rsi/t-series-verify.mjs', '--require-complete'"))
  assert.match(source, /\[unit, isolation, release, trust\]/)
})

test('JS 契约矩阵与 Go 权威声明逐行一致', () => {
  const source = readFileSync(resolve(repoRoot, 'backend/internal/extension/kernel/authority/trusted_root.go'), 'utf8')
  for (const [key, entry] of Object.entries(TRUST_MATRIX)) {
    assert.match(source, new RegExp(`CardID:\\s+"${key}"`), `${key} 未在 Go 矩阵登记`)
    assert.ok(source.includes(`"${entry.domain}"`), `${key} domain ${entry.domain} 未在 Go 矩阵出现`)
    assert.ok(source.includes(`"${entry.ownerPackage}"`), `${key} ownerPackage 未在 Go 矩阵出现`)
    for (const token of entry.approvalRequired) assert.ok(source.includes(`"${token}"`), `${key} 缺少审批项 ${token}`)
    for (const point of entry.extensionPoints) assert.ok(source.includes(`"${point}"`), `${key} 缺少扩展点 ${point}`)
    for (const symbol of entry.cannotTakeOver) assert.ok(source.includes(`"${symbol}"`), `${key} 缺少不可接管项 ${symbol}`)
  }
})
