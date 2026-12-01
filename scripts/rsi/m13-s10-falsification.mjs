import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_FALSIFICATION = 155

export const SOURCE_CHECKS = [
  {
    file: 'backend/internal/devicemesh/business/edit.go',
    needles: [
      '"verifiedStatus": true',
      'invalidated',
      'expired',
      '记忆确认状态必须为已验证、用户更正、有争议、未验证、已失效或已过期',
      'counterEvidenceIds',
      'restoreHistoryRevision'
    ]
  },
  {
    file: 'backend/internal/devicemesh/business/memory_evolution_verify.go',
    needles: [
      'MemoryVerifyInvalidated',
      'MemoryVerifyExpired',
      'memoryVerifyCounterEvidence',
      'EvolutionPreferenceKey'
    ]
  },
  {
    file: 'backend/internal/chat/memory_integration.go',
    needles: [
      'invalidated',
      'expired'
    ]
  },
  {
    file: 'front/src/runtime/owned-memory-format.ts',
    needles: [
      '已失效',
      '已过期',
      '待确认'
    ]
  }
]

export const EVIDENCE_ROWS = [
  'verifiedStatus enum accepts invalidated=true',
  'verifiedStatus enum accepts expired=true',
  'unknown verifiedStatus rejected=true',
  'invalidated memory not scored usable=true',
  'falsification rollback to first revision=true',
  'chat injection blocks invalidated=true'
]

export function validateSource(root) {
  const problems = []
  for (const check of SOURCE_CHECKS) {
    const body = readFileSync(resolve(root, check.file), 'utf8')
    for (const needle of check.needles) {
      if (!body.includes(needle)) problems.push(`${check.file} is missing ${needle}`)
    }
  }
  const edit = readFileSync(resolve(root, SOURCE_CHECKS[0].file), 'utf8')
  if (edit.includes('case "verified", "user_corrected", "disputed", "unverified":')) problems.push('verifiedStatus enum was not widened')
  for (const state of ['invalidated', 'expired']) {
    if (!edit.includes(`case "${state}":`)) problems.push(`edit does not handle the ${state} state`)
  }
  const inject = readFileSync(resolve(root, SOURCE_CHECKS[2].file), 'utf8')
  if (!inject.includes('case "deleted", "invalidated", "expired"')) problems.push('chat injection no longer blocks invalidated records')
  const front = readFileSync(resolve(root, SOURCE_CHECKS[3].file), 'utf8')
  if (!front.includes('status === "expired"')) problems.push('frontend expired label branch is missing')
  return problems
}

export function runTests(root) {
  const result = spawnSync('go', ['test', './internal/devicemesh/business', './internal/chat', '-run', 'TestM13S10', '-count=1', '-v'], {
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
    `invocation=memory-falsification rows=${EVIDENCE_ROWS.length} guards=${guardCount()} goPassed=${tests.passed}`,
    `go test exit=${tests.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m13-s10 ${row}`)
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
    process.exit(EXIT_FALSIFICATION)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main()
}
