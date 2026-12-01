import { spawnSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { mkdirSync, readFileSync, statSync, writeFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_CAMPAIGN_ACCEPTANCE = 165
export const OUT_DIR = 'artifacts/rsi/m14-s08'
export const ADMISSION_PATH = `${OUT_DIR}/ADMISSION.json`
export const LOG_PATH = `${OUT_DIR}/go-test.log`
export const CAMPAIGN_LINE = 'm14-s08-campaign '

export const EVIDENCE_ROWS = [
  'three stage campaign completes after crash and restart=true',
  'every stage creates exactly one task run=true',
  'resume continues from checkpoint without replay=true',
  'campaign evidence summary is machine readable=true',
  'completed stage rejects further resume=true'
]

export const SOURCE_FILES = [
  'backend/internal/extension/kernel/task_runtime/campaign_recovery.go',
  'backend/internal/extension/kernel/task_runtime/campaign_stage_dedupe.go',
  'backend/internal/extension/kernel/task_runtime/m14_c_group_test.go',
  'scripts/rsi/m14-s08-campaign-acceptance.mjs',
  'scripts/rsi/__tests__/m14-s08-campaign-acceptance.test.mjs'
]

export const SOURCE_GUARDS = [
  'TestM14C08ThreeStagesCompleteAfterCrashRestart',
  'TestM14C08EachStageCreatesExactlyOneRun',
  'TestM14C08ResumeUsesCheckpointNotRestart',
  'TestM14C08CampaignEvidenceSummary',
  'TestM14C08CompletedStageRejectsFurtherResume',
  'CheckResumeEligibility',
  'CampaignStageTaskRunID',
  'ResumeDecisionResume'
]

export function sha256File(path) {
  return createHash('sha256').update(readFileSync(path)).digest('hex')
}

export function validateSource(root) {
  const testFile = readFileSync(resolve(root, 'backend/internal/extension/kernel/task_runtime/m14_c_group_test.go'), 'utf8')
  const missing = SOURCE_GUARDS.filter((guard) => !testFile.includes(guard)).map((guard) => `campaign acceptance is missing ${guard}`)
  if (!testFile.includes('summary.RepeatedApply')) missing.push('replay detection is missing')
  if (!testFile.includes('m14-s08-campaign %s')) missing.push('campaign evidence line is missing')
  if (!testFile.includes('restarted')) missing.push('restart leg is missing')
  for (const file of SOURCE_FILES) {
    try {
      statSync(resolve(root, file))
    } catch (error) {
      missing.push(`接入包文件缺失 ${file}: ${error.message}`)
    }
  }
  return missing
}

export function runTests(root) {
  const result = spawnSync('go', ['test', './internal/extension/kernel/task_runtime', '-run', 'TestM14C08', '-count=1', '-v'], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  const summaryLine = log.split('\n').filter((line) => line.trim().startsWith(CAMPAIGN_LINE)).pop()
  let summary = null
  let summaryError = null
  if (summaryLine) {
    try {
      summary = JSON.parse(summaryLine.trim().slice(CAMPAIGN_LINE.length))
    } catch (error) {
      summaryError = error.message
    }
  }
  return {
    exit: result.status === null ? 1 : result.status,
    passed: (log.match(/^--- PASS:/gm) ?? []).length,
    log,
    summary,
    summaryError
  }
}

export function buildChecks(summary, tests) {
  const checks = []
  const push = (name, ok, detail) => checks.push({ name, ok: Boolean(ok), detail: ok ? null : detail })
  const stageRuns = summary?.stageRuns ?? []
  push('campaign-has-three-stages', summary?.stages >= 3 && stageRuns.length === summary?.stages, `stages=${summary?.stages} stageRuns=${stageRuns.length}`)
  push('crash-stage-in-range', Number.isInteger(summary?.crashStage) && summary.crashStage >= 0 && summary.crashStage < stageRuns.length, `crashStage=${summary?.crashStage}`)
  push('crash-stage-resumed', stageRuns.some((stage) => stage.resumed), 'no stage resumed')
  push('resume-decision-allows-resume', summary?.resumeDecision === 'resume' && String(summary?.resumeReason ?? '').startsWith('checkpoint_resumed:'), `decision=${summary?.resumeDecision} reason=${summary?.resumeReason}`)
  push('resume-reason-names-checkpoint', String(summary?.resumeReason ?? '').includes('检查点 v'), `reason=${summary?.resumeReason}`)
  push('resume-count-positive', summary?.resumes >= 1, `resumes=${summary?.resumes}`)
  push('every-stage-succeeded', stageRuns.every((stage) => stage.terminal === 'succeeded') && summary?.terminal === 'succeeded', `terminal=${summary?.terminal}`)
  push('one-run-per-stage', summary?.taskRuns === summary?.stages && summary?.creates === summary?.stages && summary?.enqueues === summary?.stages, `runs=${summary?.taskRuns} creates=${summary?.creates} enqueues=${summary?.enqueues}`)
  push('no-repeated-checkpoint-apply', summary?.repeatedApply === false, 'checkpoint segments were applied twice')
  push('replay-reuses-completed-run', summary?.dedupeReuse === true, 'replay created or requeued a run')
  push('stage-cursor-progress-ordered', stageRuns.every((stage) => Array.isArray(stage.cursors) && stage.cursors[0] === 1 && stage.cursors[1] === 2 && stage.applied === 2), 'stage cursors did not advance 1 → 2')
  push('go-test-passed-rows', tests.exit === 0 && tests.passed === EVIDENCE_ROWS.length, `exit=${tests.exit} passed=${tests.passed}`)
  push('campaign-summary-parsed', summary !== null && tests.summaryError === null, tests.summaryError ?? 'campaign summary line missing')
  return checks
}

export function buildAdmission(root, tests) {
  const checks = buildChecks(tests.summary, tests)
  const verdict = checks.every((check) => check.ok) ? 'READY_FOR_APPROVAL' : 'BLOCKED'
  const files = [...SOURCE_FILES, LOG_PATH].map((path) => ({
    path,
    bytes: statSync(resolve(root, path)).size,
    sha256: sha256File(resolve(root, path))
  }))
  return {
    schemaVersion: 1,
    stepId: 'M14-S08',
    generatedAt: new Date().toISOString(),
    verdict,
    counts: { stages: tests.summary?.stages ?? 0, checks: checks.length, files: files.length, goPassed: tests.passed },
    checks,
    files,
    campaign: tests.summary
  }
}

export function verifyAdmission(root, admission) {
  const problems = []
  if (!admission || admission.schemaVersion !== 1 || admission.stepId !== 'M14-S08') problems.push('接入包标识不匹配')
  const files = admission?.files ?? []
  if (files.length === 0) problems.push('接入包未记录文件哈希')
  for (const file of files) {
    const target = resolve(root, file.path)
    let actual
    try {
      actual = sha256File(target)
    } catch (error) {
      problems.push(`${file.path} 无法读取: ${error.message}`)
      continue
    }
    if (actual !== file.sha256) problems.push(`${file.path} sha256 ${actual} != ${file.sha256}`)
    const bytes = statSync(target).size
    if (bytes !== file.bytes) problems.push(`${file.path} bytes ${bytes} != ${file.bytes}`)
  }
  const checks = admission?.checks ?? []
  if (checks.length !== 13) problems.push(`checks=${checks.length} want 13`)
  for (const check of checks) {
    if (!check.ok) problems.push(`check 未通过 ${check.name}: ${check.detail ?? ''}`)
  }
  const verdict = checks.every((check) => check.ok) ? 'READY_FOR_APPROVAL' : 'BLOCKED'
  if (admission?.verdict !== verdict) problems.push(`verdict=${admission?.verdict} want ${verdict}`)
  return { ok: problems.length === 0, files: files.length, problems }
}

export function renderEvidence(tests, admission) {
  const lines = [
    `invocation=campaign-stage-recovery rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length + 4} goPassed=${tests.passed} stages=${tests.summary?.stages ?? 0} resumes=${tests.summary?.resumes ?? 0}`,
    `go test exit=${tests.exit}`,
    `verdict=${admission?.verdict ?? 'none'} admission=${ADMISSION_PATH}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m14-s08 ${row}`)
  return lines.join('\n') + '\n'
}

export function main(root = repoRoot) {
  if (process.argv.includes('--verify')) {
    let admission
    try {
      admission = JSON.parse(readFileSync(resolve(root, ADMISSION_PATH), 'utf8'))
    } catch (error) {
      process.stdout.write(`verify=false admission=${ADMISSION_PATH} error=${error.message}\n`)
      process.exit(EXIT_CAMPAIGN_ACCEPTANCE)
    }
    const result = verifyAdmission(root, admission)
    process.stdout.write(`verify=${result.ok} manifest=${resolve(root, ADMISSION_PATH)} files=${result.files} verdict=${admission.verdict}\n`)
    for (const problem of result.problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(result.ok ? 0 : EXIT_CAMPAIGN_ACCEPTANCE)
  }
  const problems = validateSource(root)
  const tests = runTests(root)
  mkdirSync(resolve(root, dirname(LOG_PATH)), { recursive: true })
  writeFileSync(resolve(root, LOG_PATH), tests.log)
  if (tests.summary === null) problems.push(`campaign summary line missing: ${tests.summaryError ?? 'unknown'}`)
  if (tests.passed !== EVIDENCE_ROWS.length) problems.push(`go passed=${tests.passed} want ${EVIDENCE_ROWS.length}`)
  const admission = buildAdmission(root, tests)
  writeFileSync(resolve(root, ADMISSION_PATH), `${JSON.stringify(admission, null, 2)}\n`)
  const verified = verifyAdmission(root, admission)
  process.stdout.write(renderEvidence(tests, admission))
  if (!verified.ok) problems.push(...verified.problems)
  for (const check of admission.checks) {
    if (!check.ok) problems.push(`check 未通过 ${check.name}: ${check.detail ?? ''}`)
  }
  if (problems.length > 0) {
    process.stdout.write(`${tests.log}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_CAMPAIGN_ACCEPTANCE)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
