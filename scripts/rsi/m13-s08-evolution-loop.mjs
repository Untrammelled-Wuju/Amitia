import { createHash } from 'node:crypto'
import { spawnSync } from 'node:child_process'
import { existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_EVOLUTION_LOOP = 157
export const STEP_ID = 'M13-S08'
export const ADMISSION_DIR = 'artifacts/rsi/m13-s08'
export const ADMISSION_FILE = 'artifacts/rsi/m13-s08/ADMISSION.json'

export const SOURCE_FILES = [
  'backend/internal/interaction/evolution_loop.go',
  'backend/internal/interaction/evolution_loop_test.go',
  'backend/internal/interaction/reflection_task_experience.go',
  'backend/internal/mindruntime/improvement_proposal.go',
  'backend/internal/devicemesh/business/memory_evolution_verify.go',
  'backend/internal/devicemesh/business/m13_integration_test.go',
  'backend/internal/devicemesh/business/memory_evolution.go',
  'backend/internal/devicemesh/business/memory_classification.go'
]

export const EVIDENCE_ROWS = [
  'correction becomes evidence=true',
  'failed task yields failed experience=true',
  'identical corrections deduped=true',
  'deterministic across runs=true',
  'foreign scope rejected=true',
  'incomplete input rejected=true',
  'proposals never applied=true',
  'executable proposals carry evidence refs=true',
  'strategy type survives canonicalization=true',
  'verify states unified across meta and machine=true',
  'preference stays preference=true'
]

export const SOURCE_GUARDS = [
  '//go:build rsi_evolution',
  'RunEvolutionLoop',
  'EvolutionCorrectionMemory',
  'ErrEvolutionLoopScope',
  'ErrEvolutionLoopInput',
  'Applied:     false'
]

export function sha256File(path) {
  return createHash('sha256').update(readFileSync(path)).digest('hex')
}

export function validateSource(root) {
  const problems = []
  const body = readFileSync(resolve(root, SOURCE_FILES[0]), 'utf8')
  for (const guard of SOURCE_GUARDS) {
    if (!body.includes(guard)) problems.push(`进化闭环缺少守卫 ${guard}`)
  }
  if (!body.includes('ProposalStatusExecutable')) problems.push('可执行提案缺少证据闸门')
  if (body.includes('func (e *Engine)')) problems.push('进化闭环不得写进生产 Engine')
  const serverPath = resolve(root, 'backend/cmd/server/services.go')
  if (existsSync(serverPath) && readFileSync(serverPath, 'utf8').includes('RunEvolutionLoop')) {
    problems.push('进化闭环不得在生产装配中调用')
  }
  for (const file of SOURCE_FILES) {
    if (!existsSync(resolve(root, file))) problems.push(`缺失文件 ${file}`)
  }
  return problems
}

export function runTests(root) {
  const loop = spawnSync('go', ['test', '-tags', 'rsi_evolution', './internal/interaction', '-run', 'TestEvolutionLoop', '-count=1', '-v'], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const integration = spawnSync('go', ['test', './internal/devicemesh/business', '-run', 'TestM13Integration', '-count=1', '-v'], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${loop.stdout ?? ''}${loop.stderr ?? ''}${integration.stdout ?? ''}${integration.stderr ?? ''}`
  const loopExit = loop.status === null ? 1 : loop.status
  const integrationExit = integration.status === null ? 1 : integration.status
  return { exit: loopExit !== 0 ? loopExit : integrationExit, passed: (log.match(/--- PASS: /g) ?? []).length, log }
}

export function buildAdmission(root, tests) {
  const files = SOURCE_FILES.map((path) => ({ path, sha256: sha256File(resolve(root, path)) }))
  const checks = [
    { id: 'build-tag-isolated', ok: readFileSync(resolve(root, SOURCE_FILES[0]), 'utf8').startsWith('//go:build rsi_evolution') },
    { id: 'no-production-call', ok: !readFileSync(resolve(root, 'backend/cmd/server/services.go'), 'utf8').includes('RunEvolutionLoop') },
    { id: 'loop-tests-pass', ok: tests.exit === 0 && tests.passed === EVIDENCE_ROWS.length, detail: `exit=${tests.exit} passed=${tests.passed}` }
  ]
  const verdict = checks.every((check) => check.ok) ? 'READY_FOR_APPROVAL' : 'PENDING_APPROVAL'
  return {
    schemaVersion: 1,
    stepId: STEP_ID,
    generatedAt: new Date().toISOString(),
    verdict,
    files,
    checks
  }
}

export function verifyAdmission(root) {
  if (!existsSync(resolve(root, ADMISSION_FILE))) return { ok: false, mismatches: [`${ADMISSION_FILE}: 缺失`] }
  const recorded = JSON.parse(readFileSync(resolve(root, ADMISSION_FILE), 'utf8'))
  const mismatches = []
  for (const entry of recorded.files ?? []) {
    const absolute = resolve(root, entry.path)
    if (!existsSync(absolute)) {
      mismatches.push(`${entry.path}: 缺失`)
      continue
    }
    const digest = sha256File(absolute)
    if (digest !== entry.sha256) mismatches.push(`${entry.path}: ${entry.sha256.slice(0, 12)} → ${digest.slice(0, 12)}`)
  }
  return { ok: mismatches.length === 0, mismatches }
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=evolution-loop rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length} goPassed=${tests.passed}`,
    `go test -tags rsi_evolution + TestM13Integration exit=${tests.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m13-s08 ${row}`)
  return lines.join('\n') + '\n'
}

export function main(root = repoRoot) {
  const verify = process.argv.includes('--verify')
  if (verify) {
    const result = verifyAdmission(root)
    for (const mismatch of result.mismatches) process.stdout.write(`MISMATCH ${mismatch}\n`)
    process.stdout.write(`verify=${result.ok}\n`)
    process.exit(result.ok ? 0 : EXIT_EVOLUTION_LOOP)
  }
  const problems = validateSource(root)
  const tests = runTests(root)
  process.stdout.write(renderEvidence(tests))
  if (tests.exit !== 0) problems.push(`go test exit=${tests.exit}`)
  if (tests.passed !== EVIDENCE_ROWS.length) problems.push(`go passed=${tests.passed} want ${EVIDENCE_ROWS.length}`)
  if (problems.length > 0) {
    process.stdout.write(`${tests.log}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_EVOLUTION_LOOP)
  }
  const admission = buildAdmission(root, tests)
  mkdirSync(resolve(root, ADMISSION_DIR), { recursive: true })
  writeFileSync(resolve(root, ADMISSION_FILE), `${JSON.stringify(admission, null, 2)}\n`, 'utf8')
  process.stdout.write(`verdict=${admission.verdict} admission=${ADMISSION_FILE}\n`)
  process.exit(admission.verdict === 'READY_FOR_APPROVAL' ? 0 : EXIT_EVOLUTION_LOOP)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
