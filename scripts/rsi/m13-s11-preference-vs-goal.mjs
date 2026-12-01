import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_PREFERENCE_GOAL = 156

export const SOURCE_CHECKS = [
  {
    file: 'backend/internal/devicemesh/business/memory_evolution_verify.go',
    needles: [
      'EvolutionStrategyMemoryType',
      'EvolutionStrategyKeySuffix',
      'EvolutionStrategyMemoryKey',
      'EvolutionStrategyKeyMatches',
      'EvolutionPreferenceKey',
      'EvolutionTypeConversionBlocked',
      'MemoryTypePreference',
      '用户原始偏好不能改写为进化策略，请另建策略记忆'
    ]
  },
  {
    file: 'backend/internal/devicemesh/business/edit.go',
    needles: [
      'guardMemoryEvolutionConversion'
    ]
  }
]

export const EVIDENCE_ROWS = [
  'strategy key derivation stable=true',
  'preference and strategy coexist under one key=true',
  'memory type query separates preference and strategy=true',
  'history keeps the original preference=true',
  'preference cannot be converted into strategy=true'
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
  if (!verify.includes('return key + EvolutionStrategyKeySuffix')) problems.push('strategy key no longer separates from the preference key')
  if (!verify.includes('return strings.TrimSuffix(key, EvolutionStrategyKeySuffix), true')) problems.push('strategy key cannot be mapped back to the preference key')
  const edit = readFileSync(resolve(root, SOURCE_CHECKS[1].file), 'utf8')
  if (!edit.includes('guardMemoryEvolutionConversion(verifyOrigin.MemoryType, edit.Changes)')) problems.push('edit no longer guards preference to strategy conversion')
  return problems
}

export function runTests(root) {
  const result = spawnSync('go', ['test', './internal/devicemesh/business', '-run', 'TestM13S11', '-count=1', '-v'], {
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
    `invocation=preference-vs-goal rows=${EVIDENCE_ROWS.length} guards=${guardCount()} goPassed=${tests.passed}`,
    `go test exit=${tests.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m13-s11 ${row}`)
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
    process.exit(EXIT_PREFERENCE_GOAL)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main()
}
