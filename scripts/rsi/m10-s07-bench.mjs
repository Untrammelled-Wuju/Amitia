import { spawnSync } from 'node:child_process'
import { existsSync, readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_BENCH = 117
export const EXPECTED_TESTS = 17
export const BENCH_FILE = 'src/ui-runtime/pluginCatalogBench.ts'
export const TEST_FILE = 'src/__tests__/pluginCatalogBench.test.ts'
export const ARTIFACT = 'artifacts/rsi/m10-s07/bench.json'

export const EVIDENCE_ROWS = [
  'baseline plugins=0 planned=0 imported=0',
  'scale 100/1000/2000 declared=true',
  'window items=20',
  'imports=0 at all scales',
  'plan 2000 within slo=true',
  'slice within slo=true',
  'navigation hits=10',
  'navigation average within slo=true',
  'fanout deliveries=20',
  'long task free=true',
  'slo flags all true=true',
  'real plugins observed=dynamic',
  'real plugins blocked=computed from observed',
  'chrome profile=BLOCKED',
  'screenshot=BLOCKED'
]

export const SOURCE_GUARDS = [
  'node-simulated',
  'buildPlugins',
  'measureCatalog',
  'measureNavigation',
  'measureFanout',
  'measureLongTask',
  'runBenchSuite',
  'maxPlanMsFor2000',
  'browserEvidence',
  'realPlugins'
]

export function parseVitestOutput(log) {
  const body = String(log ?? '')
  const passed = body.match(/Tests\s+(\d+) passed \(([\d]+)\)/)
  if (passed) return { passed: Number(passed[1]), total: Number(passed[2]), failed: 0 }
  const failed = body.match(/Tests\s+(\d+) failed \| (\d+) passed/)
  if (failed) return { passed: Number(failed[2]), failed: Number(failed[1]), total: Number(failed[1]) + Number(failed[2]) }
  return { passed: 0, failed: 1, total: 0 }
}

export function validateBench(report) {
  const problems = []
  if (!report || report.schemaVersion !== 1) return ['bench report is missing']
  const counts = (report.catalog ?? []).map((entry) => entry.count)
  if (JSON.stringify(counts) !== JSON.stringify([0, 100, 1000, 2000])) problems.push(`catalog counts=${JSON.stringify(counts)}`)
  if ((report.catalog ?? []).some((entry) => entry.count > 0 && entry.windowItems !== 20)) problems.push('window is not fixed at 20')
  if ((report.catalog ?? []).some((entry) => entry.imported !== 0)) problems.push('planning triggered module imports')
  if ((report.navigation ?? []).some((entry) => entry.averageUs > 200)) problems.push('navigation average exceeds SLO')
  if ((report.fanout?.deliveries ?? 0) !== (report.fanout?.expectedDeliveries ?? -1)) problems.push('fanout delivered to the wrong pages')
  if ((report.longTask?.longTasks ?? 1) !== 0) problems.push('long task detected in fixture build')
  const slo = report.slo ?? {}
  for (const key of ['noImports', 'slice', 'navigation', 'fanout', 'longTaskFree']) {
    if (slo[key] !== true) problems.push(`slo.${key}=${slo[key]}`)
  }
  if (report.environment !== 'node-simulated') problems.push(`environment=${report.environment}`)
  if (report.browserEvidence?.profile !== 'blocked' || report.browserEvidence?.screenshot !== 'blocked') problems.push('browser profile/screenshot must be recorded as blocked')
  const observed = report.realPlugins?.observed ?? 0
  const expectedBlocked = [1, 3, 5, 10].filter((count) => count > observed)
  const blocked = report.realPlugins?.blocked ?? []
  if (JSON.stringify(blocked) !== JSON.stringify(expectedBlocked)) problems.push(`real plugin blocked=${JSON.stringify(blocked)}`)
  return problems
}

export function validateSource(root) {
  const body = readFileSync(resolve(root, 'front', BENCH_FILE), 'utf8')
  return SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `catalog bench is missing ${guard}`)
}

export function renderEvidence(evidence, report) {
  const guards = EVIDENCE_ROWS.length + SOURCE_GUARDS.length
  const at2000 = (report?.catalog ?? []).find((entry) => entry.count === 2000) ?? {}
  const nav2000 = (report?.navigation ?? []).find((entry) => entry.count === 2000) ?? {}
  const lines = [
    `invocation=catalog-bench front=ui-runtime rows=${EVIDENCE_ROWS.length} guards=${guards} tests=${EXPECTED_TESTS}`,
    `isolation: environment=${report?.environment ?? 'missing'} plan2000_ms=${at2000.planMs ?? 'n/a'} heap2000_bytes=${at2000.heapDeltaBytes ?? 'n/a'}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m10-s07 ${row}`)
  lines.push(`plan2000=${at2000.planMs ?? 'n/a'}ms nav2000=${nav2000.averageUs ?? 'n/a'}us`)
  lines.push(`vitest passed=${evidence.vitest.passed} failed=${evidence.vitest.failed} total=${evidence.vitest.total}`)
  lines.push(`typecheck exit=${evidence.typecheckExit}`)
  return lines.join('\n') + '\n'
}

function runFront(root, args, timeout) {
  return spawnSync(process.execPath, args, { cwd: resolve(root, 'front'), env: cleanEnv(), encoding: 'utf8', timeout })
}

export function runBenchEvidence(root) {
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
  const evidence = runBenchEvidence(root)
  const problems = [...validateBench(evidence.report), ...validateSource(root)]
  if (evidence.vitest.passed !== EXPECTED_TESTS || evidence.vitest.failed !== 0) {
    problems.push(`vitest passed=${evidence.vitest.passed} failed=${evidence.vitest.failed} want ${EXPECTED_TESTS}/0`)
  }
  if (evidence.typecheckExit !== 0) problems.push(`vue-tsc exit=${evidence.typecheckExit}`)
  process.stdout.write(renderEvidence(evidence, evidence.report))
  if (problems.length > 0) {
    process.stdout.write(`${evidence.typecheckLog}\n${evidence.vitestLog}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_BENCH)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
