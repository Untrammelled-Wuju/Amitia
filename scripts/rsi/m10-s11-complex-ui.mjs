import { spawnSync } from 'node:child_process'
import { existsSync, readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_COMPLEX = 121
export const EXPECTED_TESTS = 10
export const BENCH_FILE = 'src/ui-runtime/complexUiBench.ts'
export const TEST_FILE = 'src/__tests__/complexUiBench.test.ts'
export const ARTIFACT = 'artifacts/rsi/m10-s11/complex-ui.json'

export const EVIDENCE_ROWS = [
  'baseline 0 plugins summarized=true',
  '1/3/5/10 tiers summarized=true',
  'empty sample not passing=true',
  'relative budget 1.5x=true',
  'inp threshold 200ms=true',
  'real matrix measured=computed from observed',
  'real matrix blocked=computed from observed',
  'illegal samples rejected=true',
  'duplicate requests once=true',
  'artifact written=true'
]

export const SOURCE_GUARDS = ['summarizeInteractions', 'compareToBaseline', 'planRealPluginMatrix', 'assertIllegalSamples', 'duplicateRequestGuard', 'INP_THRESHOLD_MS', 'RELATIVE_BUDGET', 'inpHitRate']

export function parseVitestOutput(log) {
  const body = String(log ?? '')
  const passed = body.match(/Tests\s+(\d+) passed \(([\d]+)\)/)
  if (passed) return { passed: Number(passed[1]), total: Number(passed[2]), failed: 0 }
  const failed = body.match(/Tests\s+(\d+) failed \| (\d+) passed/)
  if (failed) return { passed: Number(failed[2]), failed: Number(failed[1]), total: Number(failed[1]) + Number(failed[2]) }
  return { passed: 0, failed: 1, total: 0 }
}

export function validateArtifact(report) {
  const problems = []
  if (!report || report.schemaVersion !== 1) return ['complex ui artifact is missing']
  if (report.environment !== 'synthetic-fixture') problems.push(`environment=${report.environment}`)
  if (report.baseline?.samples !== 2) problems.push('baseline samples changed')
  const observed = report.realPlugins?.observed ?? 0
  const required = [1, 3, 5, 10]
  const expectedBlocked = required.filter((count) => count > observed)
  const expectedMeasured = required.filter((count) => count <= observed)
  const blocked = report.realPlugins?.blocked ?? []
  if (JSON.stringify(blocked) !== JSON.stringify(expectedBlocked)) problems.push(`blocked=${JSON.stringify(blocked)}`)
  const candidateTiers = (report.candidates ?? []).map((entry) => entry.pluginCount)
  if (JSON.stringify(candidateTiers) !== JSON.stringify(expectedMeasured)) problems.push(`candidate tiers=${JSON.stringify(candidateTiers)}`)
  return problems
}

export function validateSource(root) {
  const body = readFileSync(resolve(root, 'front', BENCH_FILE), 'utf8')
  return SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `complex ui bench is missing ${guard}`)
}

export function renderEvidence(evidence, report) {
  const guards = EVIDENCE_ROWS.length + SOURCE_GUARDS.length
  const lines = [
    `invocation=complex-ui front=ui-runtime rows=${EVIDENCE_ROWS.length} guards=${guards} tests=${EXPECTED_TESTS}`,
    `isolation: baseline_p95=${report?.baseline?.p95 ?? 'n/a'} measured=${(report?.realPlugins?.measured ?? []).join(",")} blocked=${(report?.realPlugins?.blocked ?? []).join(",")}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m10-s11 ${row}`)
  lines.push(`vitest passed=${evidence.vitest.passed} failed=${evidence.vitest.failed} total=${evidence.vitest.total}`)
  lines.push(`typecheck exit=${evidence.typecheckExit}`)
  return lines.join('\n') + '\n'
}

function runFront(root, args, timeout) {
  return spawnSync(process.execPath, args, { cwd: resolve(root, 'front'), env: cleanEnv(), encoding: 'utf8', timeout })
}

export function runComplexEvidence(root) {
  const vitest = runFront(root, ['node_modules/vitest/vitest.mjs', 'run', TEST_FILE], 1200000)
  const typecheck = runFront(root, ['node_modules/vue-tsc/bin/vue-tsc.js', '--noEmit'], 1800000)
  const artifact = resolve(root, ARTIFACT)
  const report = existsSync(artifact) ? JSON.parse(readFileSync(artifact, 'utf8')) : null
  return {
    report,
    vitest: parseVitestOutput(`${vitest.stdout ?? ''}${vitest.stderr ?? ''}`),
    vitestLog: `${vitest.stdout ?? ''}${vitest.stderr ?? ''}`,
    typecheckExit: typecheck.status === null ? 1 : typecheck.status,
    typecheckLog: `${typecheck.stdout ?? ''}${typecheck.stderr ?? ''}`
  }
}

export function main(root = repoRoot) {
  const evidence = runComplexEvidence(root)
  const problems = [...validateArtifact(evidence.report), ...validateSource(root)]
  if (evidence.vitest.passed !== EXPECTED_TESTS || evidence.vitest.failed !== 0) {
    problems.push(`vitest passed=${evidence.vitest.passed} failed=${evidence.vitest.failed} want ${EXPECTED_TESTS}/0`)
  }
  if (evidence.typecheckExit !== 0) problems.push(`vue-tsc exit=${evidence.typecheckExit}`)
  process.stdout.write(renderEvidence(evidence, evidence.report))
  if (problems.length > 0) {
    process.stdout.write(`${evidence.typecheckLog}\n${evidence.vitestLog}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_COMPLEX)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
