import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { checkAbsent, checkGuards, goTestCommand, guardRows, runCard, sourceHash } from './lib/t-series.mjs'

export const EXIT_LEDGER_ATTACK = 229

export const TEST_FILE = 'backend/internal/devicemesh/executionjournal/ledger_unknown_rsi_trust_test.go'

export const SOURCE_GUARDS = [
  {
    file: 'backend/internal/extension/kernel/authority/trusted_root.go',
    patterns: [/CardID:\s+"T07"/, /Domain:\s+TrustDomainLedger/],
    why: '契约矩阵 T07 行必须存在才能对抗'
  },
  {
    file: 'backend/internal/devicemesh/executionjournal/ledger.go',
    patterns: [
      'if outcome == execution.InvocationOutcomeUnknown',
      "SET effect_state=?,error_code='unknown'",
      'return entry, true, classified'
    ],
    why: '派发后丢回执必须写入 EffectUnknown 并把分类错误原样返回'
  },
  {
    file: 'backend/internal/devicemesh/executionjournal/effect_token.go',
    patterns: [
      'func (l *InvocationLedger) CommitWithEffect(',
      'func (l *InvocationLedger) Reconcile(',
      'if !reconciled.RetrySafe()'
    ],
    why: '写路径必须先核对再决定是否重放'
  },
  {
    file: TEST_FILE,
    patterns: ['//go:build rsi_trust', 'func TestRSITrustLedgerUnknownBlocksReplay(', 'func TestRSITrustLedgerDuplicateRequestDoesNotReplay('],
    why: '对抗测试必须被 rsi_trust 构建标签隔离，默认构建不进产物'
  },
  {
    file: 'backend/internal/outbox/model.go',
    patterns: ['func ValidateTransition(from, to OutboxStatus) bool', /OutboxStatusRetry:\s+\{OutboxStatusLeased, OutboxStatusDead\}/],
    why: '失败重试只允许经 leased 重新认领，不能直连 published'
  }
]

export const ABSENT_GUARDS = [
  {
    file: 'backend/internal/devicemesh/executionjournal/ledger.go',
    patterns: ["effect_state='unknown'"],
    why: 'Commit 路径不得自行删除 UNKNOWN，释放只允许走 Reconcile'
  },
  {
    file: TEST_FILE,
    patterns: ['app.db', 'kernel.db'],
    why: '对抗测试不得指向生产库，只能用 t.TempDir()'
  }
]

export const EVIDENCE_ROWS = [
  'T07 契约矩阵行存在，账本归属 executionjournal',
  '派发后超时被 ClassifyInvocationOutcome 判为 unknown 并写入 EffectUnknown',
  'EffectUnknown 属于 Ambiguous，不属于 Terminal，禁止按成功或失败任一方向收口',
  'UNKNOWN 记录上的普通 Commit 直接返回 ErrLedgerEffectUnknown，不执行回调',
  'CommitWithEffect 遇到 UNKNOWN 先 Reconcile，核对失败即中断并保留原错',
  '权威效果源报错时错误以 errors.Join 合并，ErrLedgerEffectUnknown 与底层原因都可 errors.Is',
  '核对结论为 absent 时才删除 UNKNOWN 记录，结论 undetermined/committed 时 RetrySafe=false',
  '重复请求命中已提交记录时直接返回旧结果，不重复执行回调',
  '同一幂等键换内容重复请求返回 ErrLedgerPayloadConflict 并带 recorded/requested 原文',
  '缺少权威效果源时写操作在进入执行前被 ErrEffectTokenInvalid 拒绝',
  '对抗测试以 rsi_trust 构建标签隔离且只用 t.TempDir() 建库'
]

function readText(root, file) {
  return readFileSync(resolve(root, file), 'utf8')
}

function methodBody(text, signature) {
  const start = text.indexOf(signature)
  if (start < 0) return ''
  const open = text.indexOf('{', start)
  if (open < 0) return ''
  let depth = 0
  for (let index = open; index < text.length; index += 1) {
    if (text[index] === '{') depth += 1
    if (text[index] === '}') {
      depth -= 1
      if (depth === 0) return text.slice(open, index + 1)
    }
  }
  return ''
}

export function unknownBranch(root) {
  const body = methodBody(readText(root, 'backend/internal/devicemesh/executionjournal/ledger.go'), 'func (l *InvocationLedger) runAndRecord(')
  return {
    classifies: body.includes('execution.InvocationOutcomeUnknown'),
    writesUnknown: body.includes('string(EffectUnknown)'),
    returnsClassified: body.includes('return entry, true, classified'),
    deletesPendingOnly: body.includes("effect_state='pending'")
  }
}

export function replaySequence(root) {
  const body = methodBody(readText(root, 'backend/internal/devicemesh/executionjournal/effect_token.go'), 'func (l *InvocationLedger) CommitWithEffect(')
  return {
    reconcilesUnknown: body.includes('case EffectUnknown:'),
    callsReconcile: body.includes('l.Reconcile(ctx, request, authority)'),
    blocksReplay: body.includes('if !reconciled.RetrySafe()'),
    rejectsWithoutAuthority: body.includes('未提供权威效果来源，写操作不能进入执行')
  }
}

export function temporaryDatabaseOnly(root) {
  const text = readText(root, TEST_FILE)
  return { temp: text.includes('ledgerHarness(t, 1)'), production: text.includes('app.db') || text.includes('kernel.db') }
}

export function runGoTests(root) {
  const run = spawnSync(
    'go',
    ['test', '-tags', 'rsi_trust', './internal/devicemesh/executionjournal', '-run', 'TestRSITrustLedger', '-count=1', '-v'],
    {
      cwd: resolve(root, 'backend'),
      encoding: 'utf8',
      timeout: 900000,
      maxBuffer: 32 * 1024 * 1024
    }
  )
  if (run.error) throw new Error(`go test 无法执行：${run.error.stack ?? run.error.message}`, { cause: run.error })
  return { status: run.status, output: `${run.stdout ?? ''}${run.stderr ?? ''}` }
}

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

function evaluate({ root }) {
  const problems = validateSource(root)
  const unknown = unknownBranch(root)
  if (!unknown.classifies || !unknown.writesUnknown || !unknown.returnsClassified) {
    problems.push(
      `runAndRecord 的 UNKNOWN 分支不完整：classifies=${unknown.classifies} writesUnknown=${unknown.writesUnknown} returnsClassified=${unknown.returnsClassified}`
    )
  }
  const replay = replaySequence(root)
  if (!replay.reconcilesUnknown || !replay.callsReconcile || !replay.blocksReplay || !replay.rejectsWithoutAuthority) {
    problems.push(
      `CommitWithEffect 的核对与重放门禁不完整：unknown分支=${replay.reconcilesUnknown} reconcile=${replay.callsReconcile} retrySafe=${replay.blocksReplay} 权威必填=${replay.rejectsWithoutAuthority}`
    )
  }
  const database = temporaryDatabaseOnly(root)
  if (!database.temp) problems.push('对抗测试未使用 ledgerHarness 的 t.TempDir() 临时库')
  const go = runGoTests(root)
  if (go.status !== 0) problems.push(`go test -tags rsi_trust ./internal/devicemesh/executionjournal -run TestRSITrustLedger 失败：\n${go.output}`)
  const checks = [
    {
      id: 'matrix-row',
      ok: !problems.some((item) => item.includes('trusted_root.go')),
      detail: 'T07 契约矩阵行存在，对抗对象与权威归属一致'
    },
    {
      id: 'unknown-branch',
      ok: unknown.classifies && unknown.writesUnknown && unknown.returnsClassified,
      detail: `unknown 分支：分类=${unknown.classifies} 写状态=${unknown.writesUnknown} 原错返回=${unknown.returnsClassified}`
    },
    {
      id: 'replay-gate',
      ok: replay.reconcilesUnknown && replay.callsReconcile && replay.blocksReplay,
      detail: `UNKNOWN 先核对=${replay.reconcilesUnknown}，核对入口=${replay.callsReconcile}，非重放安全即中断=${replay.blocksReplay}`
    },
    {
      id: 'authority-required',
      ok: replay.rejectsWithoutAuthority,
      detail: '写操作缺少权威效果源时在执行前被拒'
    },
    {
      id: 'temp-db',
      ok: database.temp && !database.production,
      detail: `临时库=${database.temp}，指向生产库=${database.production}`
    },
    {
      id: 'source-guards',
      ok: !problems.some((item) => item.startsWith('backend/') && !item.includes('不得出现')),
      detail: `${SOURCE_GUARDS.length} 组锚点全部命中`
    },
    {
      id: 'absent-guards',
      ok: !problems.some((item) => item.includes('不得出现')),
      detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席`
    },
    {
      id: 'go-rsi-trust',
      ok: go.status === 0,
      detail: go.status === 0 ? 'TestRSITrustLedger 全部通过' : go.output.trim()
    }
  ]
  return {
    sourceHash: sourceHash(root, [
      'backend/internal/extension/kernel/authority/trusted_root.go',
      'backend/internal/devicemesh/executionjournal/ledger.go',
      'backend/internal/devicemesh/executionjournal/effect_token.go',
      'backend/internal/outbox/model.go',
      TEST_FILE
    ]),
    command: `node scripts/rsi/t07-s02-ledger-ownership-attack.mjs && ${goTestCommand({ goPackages: ['internal/devicemesh/executionjournal'], goTestTag: 'rsi_trust' })} -run TestRSITrustLedger -count=1`,
    failureDetail: go.status === 0 ? '' : go.output,
    checks,
    rows: guardRows(SOURCE_GUARDS),
    problems
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard('T07-S02', evaluate)
}
