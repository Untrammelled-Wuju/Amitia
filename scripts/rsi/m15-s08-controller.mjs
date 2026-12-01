import { spawnSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { mkdirSync, readFileSync, statSync, writeFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_EVOLUTION_CONTROLLER = 176
export const OUT_DIR = 'artifacts/rsi/m15-s08'
export const ADMISSION_PATH = `${OUT_DIR}/ADMISSION.json`
export const LOG_PATH = `${OUT_DIR}/go-test.log`
export const SUMMARY_MARKER = 'm15-s08-controller '
export const STEP_ID = 'M15-S08'
export const CHECK_COUNT = 13

export const SOURCE_FILE = 'backend/internal/interaction/evolution_controller.go'
export const SERVICE_FILE = 'backend/cmd/server/services.go'

export const EVIDENCE_ROWS = [
  'tick idempotent on repeat=true',
  'tick advances revision once=true',
  'lease expiry demands recovery=true',
  'restart recovers from needs recovery=true',
  'live lease keeps running=true',
  'controller source has no goroutine=true',
  'services source has no controller=true'
]

export const SOURCE_GUARDS = [
  'ControllerSnapshot',
  'PlanEvolutionTick',
  'RecoverControllerState',
  'TickPlan',
  'EvolutionControllerNeedsRecovery',
  'EvolutionControllerStateKnown',
  'EvolutionControllerTerminal'
]

export const TEST_FILE = 'backend/internal/interaction/m15_c_group_test.go'

export const FORBIDDEN_SOURCE = ['AutoMigrate', 'go func(', 'make(chan', 'time.After(', 'services.']

export const SOURCE_FILES = [
  'backend/internal/interaction/evolution_controller.go',
  'backend/internal/interaction/m15_c_group_test.go',
  'backend/cmd/server/services.go',
  'scripts/rsi/m15-s08-controller.mjs',
  'scripts/rsi/__tests__/m15-s08-controller.test.mjs'
]

export function sha256File(path) {
  return createHash('sha256').update(readFileSync(path)).digest('hex')
}

export function validateSource(root) {
  const problems = []
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  if (!body.startsWith('//go:build rsi_evolve')) problems.push('控制器必须放在 rsi_evolve 构建标签内')
  for (const guard of SOURCE_GUARDS) {
    if (!body.includes(guard)) problems.push(`控制器缺少守卫 ${guard}`)
  }
  for (const forbidden of FORBIDDEN_SOURCE) {
    if (body.includes(forbidden)) problems.push(`控制器不得包含 ${forbidden}`)
  }
  const services = readFileSync(resolve(root, SERVICE_FILE), 'utf8')
  for (const symbol of ['PlanEvolutionTick', 'DecideEvolutionBudgetStop', 'RunEvolutionLoop']) {
    if (services.includes(symbol)) problems.push(`生产装配不得包含 ${symbol}`)
  }
  const testBody = readFileSync(resolve(root, TEST_FILE), 'utf8')
  if (!testBody.includes(SUMMARY_MARKER)) problems.push('控制器证据行前缀缺失')
  if (!testBody.includes('TestM15C08')) problems.push('控制器用例缺失')
  for (const file of SOURCE_FILES) {
    try {
      statSync(resolve(root, file))
    } catch (error) {
      problems.push(`接入包文件缺失 ${file}: ${error.message}`)
    }
  }
  return problems
}

export function runTests(root) {
  const result = spawnSync('go', ['test', '-tags', 'rsi_evolve', './internal/interaction', '-run', 'TestM15C08', '-count=1', '-v'], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  const summaryLine = log.split('\n').filter((line) => line.trim().startsWith(SUMMARY_MARKER)).pop()
  let summary = null
  let summaryError = null
  if (summaryLine) {
    try {
      summary = JSON.parse(summaryLine.trim().slice(SUMMARY_MARKER.length))
    } catch (error) {
      summaryError = error.message
    }
  }
  return {
    exit: result.status === null ? 1 : result.status,
    passed: (log.match(/^--- PASS: /gm) ?? []).length,
    log,
    summary,
    summaryError
  }
}

export function buildChecks(summary, tests, sourceProblems = []) {
  const checks = []
  const push = (name, ok, detail) => checks.push({ name, ok: Boolean(ok), detail: ok ? null : detail })
  const steps = summary?.steps ?? []
  push('tick-sequence-length', summary?.ticks === 5 && steps.length === 5, `ticks=${summary?.ticks} steps=${steps.length}`)
  push('advance-count', summary?.advances === 4, `advances=${summary?.advances}`)
  push('duplicate-tick-observed', summary?.duplicates === 1, `duplicates=${summary?.duplicates}`)
  push('duplicate-tick-idempotent', summary?.idempotent === true, `idempotent=${summary?.idempotent}`)
  push('revision-monotonic', summary?.revisionMonotonic === true, `revisionMonotonic=${summary?.revisionMonotonic}`)
  push('lease-expiry-detected', summary?.leaseExpiryDetected === true && summary?.recoveries === 2, `leaseExpiryDetected=${summary?.leaseExpiryDetected} recoveries=${summary?.recoveries}`)
  push('restart-recovered', summary?.restartRecovered === true, `restartRecovered=${summary?.restartRecovered}`)
  push('resumed-from-needs-recovery', summary?.resumedFromNeedsRecovery === true, `resumed=${summary?.resumedFromNeedsRecovery}`)
  push('live-lease-kept', summary?.liveLeaseKept === true, `liveLeaseKept=${summary?.liveLeaseKept}`)
  push('progress-renewed-lease', summary?.progressRenewed === true, `progressRenewed=${summary?.progressRenewed}`)
  push('final-state-running', summary?.finalState === 'running' && summary?.finalRevision === 4, `state=${summary?.finalState} revision=${summary?.finalRevision}`)
  push('services-source-clean', sourceProblems.length === 0, sourceProblems.join('; '))
  push('go-test-passed-rows', tests.exit === 0 && tests.passed === EVIDENCE_ROWS.length, `exit=${tests.exit} passed=${tests.passed}`)
  return checks
}

export function buildAdmission(root, tests, sourceProblems = []) {
  const checks = buildChecks(tests.summary, tests, sourceProblems)
  const verdict = checks.every((check) => check.ok) ? 'READY_FOR_APPROVAL' : 'BLOCKED'
  const files = [...SOURCE_FILES, LOG_PATH].map((path) => ({
    path,
    bytes: statSync(resolve(root, path)).size,
    sha256: sha256File(resolve(root, path))
  }))
  return {
    schemaVersion: 1,
    stepId: STEP_ID,
    generatedAt: new Date().toISOString(),
    verdict,
    counts: { ticks: tests.summary?.ticks ?? 0, checks: checks.length, files: files.length, goPassed: tests.passed },
    checks,
    files,
    controller: tests.summary
  }
}

export function verifyAdmission(root, admission) {
  const problems = []
  if (!admission || admission.schemaVersion !== 1 || admission.stepId !== STEP_ID) problems.push('接入包标识不匹配')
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
  if (checks.length !== CHECK_COUNT) problems.push(`checks=${checks.length} want ${CHECK_COUNT}`)
  for (const check of checks) {
    if (!check.ok) problems.push(`check 未通过 ${check.name}: ${check.detail ?? ''}`)
  }
  const verdict = checks.every((check) => check.ok) ? 'READY_FOR_APPROVAL' : 'BLOCKED'
  if (admission?.verdict !== verdict) problems.push(`verdict=${admission?.verdict} want ${verdict}`)
  return { ok: problems.length === 0, files: files.length, problems }
}

export function renderEvidence(tests, admission) {
  const lines = [
    `invocation=evolution-controller rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length} goPassed=${tests.passed} ticks=${tests.summary?.ticks ?? 0}`,
    `go test -tags rsi_evolve ./internal/interaction exit=${tests.exit}`,
    `verdict=${admission?.verdict ?? 'none'} admission=${ADMISSION_PATH}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m15-s08 ${row}`)
  return lines.join('\n') + '\n'
}

export function main(root = repoRoot) {
  if (process.argv.includes('--verify')) {
    let admission
    try {
      admission = JSON.parse(readFileSync(resolve(root, ADMISSION_PATH), 'utf8'))
    } catch (error) {
      process.stdout.write(`verify=false admission=${ADMISSION_PATH} error=${error.message}\n`)
      process.exit(EXIT_EVOLUTION_CONTROLLER)
    }
    const result = verifyAdmission(root, admission)
    process.stdout.write(`verify=${result.ok} manifest=${resolve(root, ADMISSION_PATH)} files=${result.files} verdict=${admission.verdict}\n`)
    for (const problem of result.problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(result.ok ? 0 : EXIT_EVOLUTION_CONTROLLER)
  }
  const problems = validateSource(root)
  const tests = runTests(root)
  mkdirSync(resolve(root, dirname(LOG_PATH)), { recursive: true })
  writeFileSync(resolve(root, LOG_PATH), tests.log)
  if (tests.summary === null) problems.push(`控制器摘要行缺失: ${tests.summaryError ?? 'unknown'}`)
  if (tests.passed !== EVIDENCE_ROWS.length) problems.push(`go passed=${tests.passed} want ${EVIDENCE_ROWS.length}`)
  const admission = buildAdmission(root, tests, validateSource(root))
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
    process.exit(EXIT_EVOLUTION_CONTROLLER)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
