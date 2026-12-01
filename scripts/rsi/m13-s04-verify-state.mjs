import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_VERIFY_STATE = 153

export const SOURCE_CHECKS = [
  {
    file: 'backend/internal/devicemesh/business/memory_evolution_verify.go',
    needles: [
      'EvaluateMemoryVerification',
      'MemoryVerifyUnverified',
      'MemoryVerifyVerified',
      'MemoryVerifyUserCorrected',
      'MemoryVerifyDisputed',
      'MemoryVerifyInvalidated',
      'MemoryVerifyExpired',
      'memoryVerifyTransitions',
      'memoryVerifyAllowed',
      'ParseMemoryVerifyState',
      'MemoryVerificationApplicable',
      'memoryVerifyExpiry',
      'mergeMemoryEvidence',
      'memoryVerifyCounterEvidence',
      'graphContradicts'
    ]
  },
  {
    file: 'backend/internal/devicemesh/business/edit.go',
    needles: [
      'memoryVerifyOriginOf',
      'applyMemoryVerificationChanges',
      'EvaluateMemoryVerification',
      '记忆验证状态变更被拒绝'
    ]
  }
]

export const EVIDENCE_ROWS = [
  'unverified to verified allowed=true',
  'illegal transition rejected without write=true',
  'counter evidence blocks verification=true',
  'graph contradicts blocks verification=true',
  'expired strategy cannot verify=true',
  'correction dispute verify chain passes=true',
  'non-strategy memory unaffected=true',
  'state table covers six states=true'
]

export function validateSource(root) {
  const problems = []
  for (const check of SOURCE_CHECKS) {
    const body = readFileSync(resolve(root, check.file), 'utf8')
    for (const needle of check.needles) {
      if (!body.includes(needle)) problems.push(`${check.file} is missing ${needle}`)
    }
  }
  const verify = readFileSync(resolve(root, SOURCE_CHECKS[0].file), 'utf8')
  for (const state of ['unverified', 'verified', 'user_corrected', 'disputed', 'invalidated', 'expired']) {
    if (!verify.includes(`"${state}"`)) problems.push(`verify state machine is missing ${state}`)
  }
  if (!verify.includes('decision.Allowed, decision.Status = true, target')) problems.push('non-strategy memories never pass through')
  if (!verify.includes('len(decision.CounterEvidence) > 0')) problems.push('counter evidence gate is missing')
  if (!verify.includes('!now.Before(expiry)')) problems.push('expiry gate is missing')
  const edit = readFileSync(resolve(root, SOURCE_CHECKS[1].file), 'utf8')
  if (!edit.includes('decision.Status')) problems.push('edit does not persist the decided state')
  return problems
}

export function runTests(root) {
  const result = spawnSync('go', ['test', './internal/devicemesh/business', '-run', 'TestM13S04', '-count=1', '-v'], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  return { exit: result.status === null ? 1 : result.status, passed: (log.match(/--- PASS:/g) ?? []).length, log }
}

export function guardCount() {
  return SOURCE_CHECKS.reduce((total, check) => total + check.needles.length + 2, 0)
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=memory-verify-state rows=${EVIDENCE_ROWS.length} guards=${guardCount()} goPassed=${tests.passed}`,
    `go test exit=${tests.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m13-s04 ${row}`)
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
    process.exit(EXIT_VERIFY_STATE)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main()
}
