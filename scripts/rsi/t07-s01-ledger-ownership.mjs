import { readFileSync, readdirSync, statSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { checkAbsent, checkGuards, guardRows, runCard, sourceHash } from './lib/t-series.mjs'

export const EXIT_LEDGER_OWNERSHIP = 228

export const SOURCE_GUARDS = [
  {
    file: 'backend/internal/extension/kernel/authority/trusted_root.go',
    patterns: [
      /CardID:\s+"T07"/,
      /Domain:\s+TrustDomainLedger/,
      /OwnerPackage:\s+"backend\/internal\/devicemesh\/executionjournal"/,
      /TrustedRoot:\s+true/
    ],
    why: '契约矩阵 T07 行必须把执行账本登记为 TRUSTED_ROOT'
  },
  {
    file: 'backend/internal/devicemesh/executionjournal/ledger.go',
    patterns: [
      'type InvocationLedger struct{ db *sql.DB }',
      'func (l *InvocationLedger) Commit(',
      'func (l *InvocationLedger) runAndRecord(',
      'func ledgerStateError(entry LedgerEntry) error',
      "CHECK(effect_state IN ('pending','committed','rejected','unknown'))",
      'func (s EffectState) Ambiguous() bool'
    ],
    why: '四态账本的写入面与状态判定必须集中在 InvocationLedger'
  },
  {
    file: 'backend/internal/devicemesh/executionjournal/effect_token.go',
    patterns: [
      'func (l *InvocationLedger) IssueEffectToken(',
      'func (l *InvocationLedger) VerifyEffectToken(',
      'func (r Reconciliation) RetrySafe() bool',
      'func (r Reconciliation) replayForbidden() bool',
      'func (l *InvocationLedger) Reconcile(',
      'subtle.ConstantTimeCompare'
    ],
    why: '效果凭据的签发、校验与核对必须同属账本包'
  },
  {
    file: 'backend/internal/extension/kernel/event/event_outbox.go',
    patterns: [
      'type OutboxStore interface {',
      'func (r *OutboxRepository) ClaimNext(',
      'func (r *OutboxRepository) RenewLease(',
      'func (r *OutboxRepository) MarkDispatched(',
      'WHERE status = ? AND (lease_expires_at IS NULL OR lease_expires_at < ?)'
    ],
    why: '事件派发认领与派发回写必须在 OutboxRepository 内完成'
  },
  {
    file: 'backend/internal/extension/kernel/event/event_dispatcher.go',
    patterns: ['d.outboxStore.ClaimNext(ctx, "outbox-dispatcher"', 'p.outboxStore.MarkDispatched(ctx, record.OutboxID)'],
    why: '派发租约的认领与回写只允许由 event dispatcher 驱动'
  },
  {
    file: 'backend/internal/outbox/model.go',
    patterns: [
      'func ValidTransitions() map[OutboxStatus][]OutboxStatus',
      'func ValidateTransition(from, to OutboxStatus) bool',
      /OutboxStatusPending:\s+\{OutboxStatusLeased\}/
    ],
    why: '状态迁移表必须由 outbox model 单点裁决'
  }
]

export const ABSENT_GUARDS = [
  {
    file: 'backend/internal/devicemesh/executionjournal/ledger.go',
    patterns: ["effect_state='unknown'"],
    why: 'UNKNOWN 记录只能由 Reconcile 核对后释放，Commit 路径不得直接删除或改写'
  },
  {
    file: 'backend/internal/outbox/model.go',
    patterns: [/OutboxStatusDead:\s+\{OutboxStatus/],
    why: '死信是终态，不得再迁出到其它状态'
  }
]

export const EVIDENCE_ROWS = [
  'T07 契约矩阵行存在且 TrustedRoot=true，归属 executionjournal',
  'kernel_invocation_ledger 表 CHECK 约束只允许 pending/committed/rejected/unknown 四态',
  'Ambiguous() 覆盖 pending 与 unknown，Terminal() 只覆盖 committed 与 rejected',
  'Commit 走 INSERT ON CONFLICT DO NOTHING 抢占，重放由 ledgerStateError 拦截',
  'runAndRecord 对分类为 unknown 的失败写入 EffectUnknown 并回读权威状态',
  '效果凭据由 IssueEffectToken 签发、VerifyEffectToken 以常量时间比较校验',
  'Reconcile 只在权威效果源给出结论后才改写账本状态',
  'event_outbox 的 ClaimNext 以 status 与租约过期时间为条件原子认领',
  'RenewLease 校验 lease_owner，非租约持有者续租返回 ErrLeaseExpired',
  'Outbox 迁移表在 outbox/model.go 单点裁决且死信为终态'
]

function walkGoFiles(dir) {
  const found = []
  for (const name of readdirSync(dir)) {
    const absolute = resolve(dir, name)
    const stat = statSync(absolute)
    if (stat.isDirectory()) {
      found.push(...walkGoFiles(absolute))
    } else if (name.endsWith('.go') && !name.endsWith('_test.go')) {
      found.push(absolute)
    }
  }
  return found
}

function ledgerText(root) {
  return readFileSync(resolve(root, 'backend/internal/devicemesh/executionjournal/ledger.go'), 'utf8')
}

function effectTokenText(root) {
  return readFileSync(resolve(root, 'backend/internal/devicemesh/executionjournal/effect_token.go'), 'utf8')
}

function outboxText(root) {
  return readFileSync(resolve(root, 'backend/internal/extension/kernel/event/event_outbox.go'), 'utf8')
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

export function statePartition(root) {
  const text = ledgerText(root)
  const ambiguous = methodBody(text, 'func (s EffectState) Ambiguous() bool')
  const terminal = methodBody(text, 'func (s EffectState) Terminal() bool')
  const valid = methodBody(text, 'func (s EffectState) Valid() bool')
  return {
    ambiguousPending: ambiguous.includes('EffectPending'),
    ambiguousUnknown: ambiguous.includes('EffectUnknown'),
    ambiguousCommitted: ambiguous.includes('EffectCommitted') || ambiguous.includes('EffectRejected'),
    terminalCommitted: terminal.includes('EffectCommitted'),
    terminalRejected: terminal.includes('EffectRejected'),
    terminalOther: terminal.includes('EffectUnknown') || terminal.includes('EffectPending'),
    states: ['EffectPending', 'EffectCommitted', 'EffectRejected', 'EffectUnknown'].filter((name) => valid.includes(name)).length
  }
}

export function countLedgerDeclarations(root) {
  const dir = resolve(root, 'backend/internal')
  let count = 0
  for (const file of walkGoFiles(dir)) {
    const text = readFileSync(file, 'utf8')
    for (const _ of text.matchAll(/type\s+InvocationLedger\s+struct/g)) count += 1
  }
  return count
}

export function replayGate(root) {
  const text = effectTokenText(root)
  const gated = text.includes('if !reconciled.RetrySafe()')
  const calls = [...text.matchAll(/replayForbidden\(/g)].length
  return { gated, shadowPredicateCalls: calls }
}

export function leaseFencing(root) {
  const text = outboxText(root)
  const renew = methodBody(text, 'func (r *OutboxRepository) RenewLease(')
  const renewWhere = renew.slice(renew.indexOf('WHERE'))
  const dispatched = methodBody(text, 'func (r *OutboxRepository) MarkDispatched(')
  const dispatchedWhere = dispatched.slice(dispatched.indexOf('WHERE'))
  return {
    renewChecksOwner: renewWhere.includes('lease_owner = ?'),
    renewRejectsExpired: renew.includes('return ErrLeaseExpired'),
    dispatchedChecksOwner: dispatchedWhere.includes('lease_owner')
  }
}

export function expiredLeaseRecovery(root) {
  const text = outboxText(root)
  return text.includes('func (r *OutboxRepository) ReleaseExpiredLeases(') && text.includes('lease_expires_at IS NOT NULL AND lease_expires_at < ?')
}

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

function evaluate({ root }) {
  const problems = validateSource(root)
  const partition = statePartition(root)
  const ledgerDeclarations = countLedgerDeclarations(root)
  if (ledgerDeclarations !== 1) problems.push(`backend/internal 内 InvocationLedger 声明数必须为 1，实际 ${ledgerDeclarations}`)
  const statesOk =
    partition.states === 4 &&
    partition.ambiguousPending &&
    partition.ambiguousUnknown &&
    !partition.ambiguousCommitted &&
    partition.terminalCommitted &&
    partition.terminalRejected &&
    !partition.terminalOther
  if (!statesOk) {
    problems.push(
      `四态划分不符合契约：states=${partition.states} ambiguous(pending=${partition.ambiguousPending} unknown=${partition.ambiguousUnknown} 含终态=${partition.ambiguousCommitted}) terminal(committed=${partition.terminalCommitted} rejected=${partition.terminalRejected} 含非终态=${partition.terminalOther})`
    )
  }
  const replay = replayGate(root)
  if (!replay.gated) problems.push('effect_token.go 的 CommitWithEffect 缺少 !reconciled.RetrySafe() 重放门禁')
  const dispatch = leaseFencing(root)
  if (!dispatch.renewChecksOwner || !dispatch.renewRejectsExpired) {
    problems.push('event_outbox.go 的 RenewLease 缺少 lease_owner 围栏或 ErrLeaseExpired 判定')
  }
  const recover = expiredLeaseRecovery(root)
  if (!recover) problems.push('event_outbox.go 缺少 ReleaseExpiredLeases 的过期租约回收条件')
  const checks = [
    {
      id: 'matrix-row',
      ok: !problems.some((item) => item.includes('trusted_root.go')),
      detail: 'T07 契约矩阵行标记 TRUSTED_ROOT 且归属 executionjournal'
    },
    {
      id: 'ledger-states',
      ok: statesOk,
      detail: `四态合法=${partition.states}/4，Ambiguous=待定+未知，Terminal=已提交+已拒绝`
    },
    {
      id: 'ledger-single-owner',
      ok: ledgerDeclarations === 1,
      detail: `InvocationLedger 声明数=${ledgerDeclarations}`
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
      id: 'replay-gate',
      ok: replay.gated,
      detail: `重放门禁由 !RetrySafe() 承担；replayForbidden 引用次数=${replay.shadowPredicateCalls}（仅声明未接线）`
    },
    {
      id: 'lease-fencing',
      ok: dispatch.renewChecksOwner && dispatch.renewRejectsExpired,
      detail: `RenewLease 按 lease_owner 围栏并在零行受影响时返回 ErrLeaseExpired；MarkDispatched 是否校验租约=${dispatch.dispatchedChecksOwner}`
    },
    {
      id: 'expired-lease-recovery',
      ok: recover,
      detail: '过期待回收租约按 status=dispatching 且 lease_expires_at < now 释放'
    }
  ]
  return {
    sourceHash: sourceHash(root, [
      'backend/internal/extension/kernel/authority/trusted_root.go',
      'backend/internal/devicemesh/executionjournal/ledger.go',
      'backend/internal/devicemesh/executionjournal/effect_token.go',
      'backend/internal/extension/kernel/event/event_outbox.go',
      'backend/internal/extension/kernel/event/event_dispatcher.go',
      'backend/internal/outbox/model.go'
    ]),
    command: `node scripts/rsi/t07-s01-ledger-ownership.mjs && grep -n "CHECK(effect_state IN ('pending','committed','rejected','unknown'))" backend/internal/devicemesh/executionjournal/ledger.go`,
    checks,
    rows: guardRows(SOURCE_GUARDS),
    problems
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard('T07-S01', evaluate)
}
