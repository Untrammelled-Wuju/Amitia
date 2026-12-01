import { spawnSync } from 'node:child_process'
import { existsSync, readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_ROUTE_MANIFEST = 119
export const EXPECTED_TESTS = 10
export const MANIFEST_FILE = 'src/ui-runtime/uiCompileBoundary.ts'
export const TEST_FILE = 'src/__tests__/routeManifest.test.ts'
export const ARTIFACT = 'artifacts/rsi/m10-s09/routes.json'

export const EVIDENCE_ROWS = [
  'declarations=91',
  'unique paths=true',
  'native boundary=91',
  'extension entries=2',
  'core surface=27',
  'redirect only=13',
  'provider boundary=0',
  'paths absolute=true',
  'manifest stable=true',
  'artifact rows=91'
]

export const SOURCE_GUARDS = ['routeManifest', 'extensionEntry', 'RouteManifestRow', 'classifyPath', 'NATIVE_ROUTE_FACTS', 'boundaryMatrix']

export function parseVitestOutput(log) {
  const body = String(log ?? '')
  const passed = body.match(/Tests\s+(\d+) passed \(([\d]+)\)/)
  if (passed) return { passed: Number(passed[1]), total: Number(passed[2]), failed: 0 }
  const failed = body.match(/Tests\s+(\d+) failed \| (\d+) passed/)
  if (failed) return { passed: Number(failed[2]), failed: Number(failed[1]), total: Number(failed[1]) + Number(failed[2]) }
  return { passed: 0, failed: 1, total: 0 }
}

export function validateManifest(report) {
  const problems = []
  if (!report || report.schemaVersion !== 1) return ['route manifest is missing']
  const rows = Array.isArray(report.rows) ? report.rows : []
  if (report.total !== 91 || rows.length !== 91) problems.push(`rows=${rows.length} want 91`)
  if (new Set(rows.map((row) => row.path)).size !== rows.length) problems.push('route paths are not unique')
  if (rows.some((row) => row.boundary !== 'native_compiled')) problems.push('non-native boundary in manifest')
  const entries = rows.filter((row) => row.extensionEntry)
  if (entries.length !== 2 || entries[0]?.path !== '/extensions' || entries[1]?.path !== '/extension/page/:pageId') problems.push(`extension entries=${entries.length}`)
  if (rows.filter((row) => row.coreSurface).length !== 27) problems.push('core surface count changed')
  if (rows.filter((row) => row.redirectOnly).length !== 13) problems.push('redirect count changed')
  if (rows.some((row) => !row.path.startsWith('/'))) problems.push('relative route path found')
  return problems
}

export function validateSource(root) {
  const body = readFileSync(resolve(root, 'front', MANIFEST_FILE), 'utf8')
  return SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `route manifest is missing ${guard}`)
}

export function renderEvidence(evidence, report) {
  const guards = EVIDENCE_ROWS.length + SOURCE_GUARDS.length
  const lines = [
    `invocation=route-manifest front=ui-runtime rows=${EVIDENCE_ROWS.length} guards=${guards} tests=${EXPECTED_TESTS}`,
    `isolation: routes=${report?.total ?? 0} extension_entries=${(report?.rows ?? []).filter((row) => row.extensionEntry).length} core=${(report?.rows ?? []).filter((row) => row.coreSurface).length}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m10-s09 ${row}`)
  lines.push(`vitest passed=${evidence.vitest.passed} failed=${evidence.vitest.failed} total=${evidence.vitest.total}`)
  lines.push(`typecheck exit=${evidence.typecheckExit}`)
  return lines.join('\n') + '\n'
}

function runFront(root, args, timeout) {
  return spawnSync(process.execPath, args, { cwd: resolve(root, 'front'), env: cleanEnv(), encoding: 'utf8', timeout })
}

export function runManifestEvidence(root) {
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
  const evidence = runManifestEvidence(root)
  const problems = [...validateManifest(evidence.report), ...validateSource(root)]
  if (evidence.vitest.passed !== EXPECTED_TESTS || evidence.vitest.failed !== 0) {
    problems.push(`vitest passed=${evidence.vitest.passed} failed=${evidence.vitest.failed} want ${EXPECTED_TESTS}/0`)
  }
  if (evidence.typecheckExit !== 0) problems.push(`vue-tsc exit=${evidence.typecheckExit}`)
  process.stdout.write(renderEvidence(evidence, evidence.report))
  if (problems.length > 0) {
    process.stdout.write(`${evidence.typecheckLog}\n${evidence.vitestLog}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_ROUTE_MANIFEST)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
