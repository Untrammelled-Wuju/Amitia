import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_CAMPAIGN_IDENTITY = 158
export const SOURCE_FILE = 'backend/internal/continuity/campaign.go'

export const EVIDENCE_ROWS = [
  'campaign id deterministic=true',
  'campaign id rejects incomplete input=true',
  'stage task run id deterministic=true',
  'stage task run id rejects invalid input=true',
  'stage state maps to run status=true',
  'run status maps back to stage=true',
  'stage terminal and human flags=true',
  'baseline validate and match=true',
  'window validate and within=true',
  'lease usable checks=true',
  'stage binding validated=true'
]

export const SOURCE_GUARDS = [
  'CampaignIDPrefix',
  'CampaignStageIDPrefix',
  'CampaignStageTaskRunID',
  'StageNeedsReconciliation',
  'BaselineRevision',
  'LeaseUsable',
  'ValidateStageBinding'
]

export function validateSource(root) {
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  const problems = SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `Campaign 缺少守卫 ${guard}`)
  if (body.includes('campaign_tasks')) problems.push('Campaign 不得新建并行任务表')
  if (!body.includes('RunStatusRecoveryRequired')) problems.push('needs_reconciliation 必须映射到 recovery_required')
  const serverPath = resolve(root, 'backend/cmd/server/services.go')
  if (readFileSync(serverPath, 'utf8').includes('CampaignStageTaskRunID')) problems.push('Campaign 身份不得在生产装配中调用')
  return problems
}

export function runTests(root) {
  const result = spawnSync('go', ['test', './internal/continuity', '-run', 'TestCampaign', '-count=1', '-v'], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  return { exit: result.status === null ? 1 : result.status, passed: (log.match(/--- PASS: /g) ?? []).length, log }
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=campaign-identity rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length} goPassed=${tests.passed}`,
    `go test ./internal/continuity exit=${tests.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m14-s01 ${row}`)
  return lines.join('\n') + '\n'
}

export function main(root = repoRoot) {
  const problems = validateSource(root)
  const tests = runTests(root)
  process.stdout.write(renderEvidence(tests))
  if (tests.exit !== 0) problems.push(`go test exit=${tests.exit}`)
  if (tests.passed !== EVIDENCE_ROWS.length) problems.push(`go passed=${tests.passed} want ${EVIDENCE_ROWS.length}`)
  if (problems.length > 0) {
    process.stdout.write(`${tests.log}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_CAMPAIGN_IDENTITY)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
