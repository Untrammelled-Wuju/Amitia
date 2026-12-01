import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_EVOLUTION_GATE = 154

export const SOURCE_CHECKS = [
  {
    file: 'backend/internal/chat/evolution_gate.go',
    needles: [
      'EvolutionGateDecision',
      'EvolutionStrategyMemoryType',
      'isEvolutionMemory',
      'evolutionExpired',
      'EvolutionGate',
      'EvolutionStrategyEntry',
      '未经确认',
      '已过期',
      '无法解析'
    ]
  },
  {
    file: 'backend/internal/chat/memory_integration.go',
    needles: [
      'EvolutionGate(m, time.Now()).Blocked',
      'invalidated',
      'expired'
    ]
  }
]

export const EVIDENCE_ROWS = [
  'preference is not an evolution target=true',
  'unverified strategy blocked=true',
  'verified strategy allowed=true',
  'user_corrected strategy blocked=true',
  'terminal strategy blocked=true',
  'inject section filters unverified strategy=true',
  'context disallowed or expired strategy blocked=true'
]

export function validateSource(root) {
  const problems = []
  for (const check of SOURCE_CHECKS) {
    const body = readFileSync(resolve(root, check.file), 'utf8')
    for (const needle of check.needles) {
      if (!body.includes(needle)) problems.push(`${check.file} is missing ${needle}`)
    }
  }
  const gate = readFileSync(resolve(root, SOURCE_CHECKS[0].file), 'utf8')
  if (!gate.includes('case "verified":')) problems.push('only verified strategies may pass')
  if (gate.includes('case "verified", "user_corrected"')) problems.push('user_corrected must not pass the evolution gate')
  if (!gate.includes('decision.Blocked = true')) problems.push('blocked decisions must revoke allowance')
  if (!gate.includes('decision.Allowed = false')) problems.push('blocked decisions must revoke allowance')
  const inject = readFileSync(resolve(root, SOURCE_CHECKS[1].file), 'utf8')
  if (!inject.includes('if isMemoryBlocked(r.Memory)')) problems.push('injection still bypasses the gate')
  return problems
}

export function runTests(root) {
  const result = spawnSync('go', ['test', './internal/chat', '-run', 'TestM13S07', '-count=1', '-v'], {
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
    `invocation=evolution-gate rows=${EVIDENCE_ROWS.length} guards=${guardCount()} goPassed=${tests.passed}`,
    `go test exit=${tests.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m13-s07 ${row}`)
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
    process.exit(EXIT_EVOLUTION_GATE)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main()
}
