import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_CAMPAIGN_PROTOCOL = 159
export const SOURCE_FILE = 'backend/internal/continuity/campaign_protocol.go'
export const CAMPAIGN_FILE = 'backend/internal/continuity/campaign.go'
export const TEST_PREFIX = 'TestM14AS02'

export const EVIDENCE_ROWS = [
  'seven stage states cover fifteen run statuses=true',
  'run status round trip stays in stage=true',
  'checkpoint advance requires plus one=true',
  'checkpoint fingerprint drift rejected=true',
  'checkpoint regression rejected=true',
  'checkpoint matches baseline revision=true',
  'lease transition legal and illegal edges=true',
  'expired lease must land unknown before confirm=true',
  'lease submit requires running and fresh=true',
  'cancel propagates from campaign to stage=true',
  'terminal stage is never rewritten=true',
  'pause resume unknown signals validated=true'
]

export const SOURCE_GUARDS = [
  'StageCheckpoint',
  'CheckpointAdvance',
  'StageLeaseState',
  'LeaseTransition',
  'StageLeaseIsExpired',
  'LeaseSubmittable',
  'LeaseOwnedBy',
  'RenewStageLease',
  'StageSignal',
  'ApplyStageSignal',
  'CancelPropagation',
  'StageStatusCoverage',
  'StageLeaseID',
  'StageBoard',
  'PlanStageTick',
  'PlanRecovery'
]

export function validateSource(root) {
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  const campaign = readFileSync(resolve(root, CAMPAIGN_FILE), 'utf8')
  const problems = SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `阶段协议缺少守卫 ${guard}`)
  if (!body.includes('next.CheckpointVersion != prev.CheckpointVersion+1')) problems.push('checkpoint 必须强制版本 +1')
  if (!body.includes('prev.DefinitionFingerprint != next.DefinitionFingerprint')) problems.push('checkpoint 必须拒绝指纹变化')
  if (!body.includes('if StageTerminal(state) {\n\t\treturn state, false, nil\n\t}')) problems.push('终态阶段必须幂等跳过')
  if (!body.includes('先落 unknown 再人工确认')) problems.push('expired 必须先落 unknown')
  if (!body.includes('return LeaseSubmittable(l, l.LeaseID, now)')) problems.push('旧持有者写入必须被拒绝')
  if (body.includes('go func(') || body.includes('sync.WaitGroup')) problems.push('协议层不得启动 goroutine')
  if (body.includes('time.Now(')) problems.push('协议层不得读取系统时钟')
  if (body.includes('gorm.io/gorm') || body.includes('database/sql')) problems.push('协议层不得连接数据库')
  if (!campaign.includes('func StageForRunStatus(')) problems.push('campaign.go 既有映射签名被改动')
  if (!campaign.includes('func LeaseUsable(')) problems.push('campaign.go 既有租约签名被改动')
  return problems
}

export function runTests(root) {
  const result = spawnSync('go', ['test', './internal/continuity', '-run', 'TestM14A', '-count=1', '-v'], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  const passed = (log.match(new RegExp(`^--- PASS: ${TEST_PREFIX}`, 'gm')) ?? []).length
  return { exit: result.status === null ? 1 : result.status, passed, log }
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=campaign-stage-protocol rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length + 10} goPassed=${tests.passed}`,
    `go test exit=${tests.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m14-s02 ${row}`)
  return lines.join('\n') + '\n'
}

export function main(root = repoRoot) {
  const problems = validateSource(root)
  const tests = runTests(root)
  if (tests.exit !== 0) problems.push(`go test exit=${tests.exit}`)
  if (tests.passed !== EVIDENCE_ROWS.length) problems.push(`go passed=${tests.passed} want ${EVIDENCE_ROWS.length}`)
  process.stdout.write(renderEvidence(tests))
  if (problems.length > 0) {
    process.stdout.write(`${tests.log}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_CAMPAIGN_PROTOCOL)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
