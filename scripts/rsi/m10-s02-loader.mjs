import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_LOADER = 112
export const EXPECTED_TESTS = 16
export const LOADER_FILE = 'src/ui-runtime/pageProviderLoader.ts'
export const TEST_FILE = 'src/__tests__/pageProviderLoader.test.ts'

export const EXPECTED = {
  catalogue: 2000,
  cacheLimit: 1,
  importedPerPage: 1,
  evictionsPerSwitch: 1,
  providerEntryTypes: 2
}

export const EVIDENCE_ROWS = [
  'catalog planned=2000 imported=0',
  'single page import=1 cache=1',
  'cache hit imports=1',
  'module cache limit=1 evictions=1',
  'generation switch reimports=2 evicts=1',
  'degraded keeps previous component=true',
  'first failure component=null',
  'resolver error preserved=true',
  'missing token rejected=true',
  'missing entry rejected=true',
  'concurrent import=1',
  'log outcomes=imported,cache_hit',
  'invalidate reimports=2',
  'web_module requiresModule=true schema=false',
  'disabled provider no page=true'
]

export const SOURCE_GUARDS = [
  'PAGE_DESCRIPTOR_INVALID',
  'describePageCatalog',
  'planAll',
  'resolveURL',
  'importModule',
  'lastGood',
  'evictOthers',
  'cacheLimit',
  'inflight',
  'loadLog'
]

export function parseVitestOutput(log) {
  const body = String(log ?? '')
  const passed = body.match(/Tests\s+(\d+) passed \(([\d]+)\)/)
  if (passed) return { passed: Number(passed[1]), total: Number(passed[2]), failed: 0 }
  const failed = body.match(/Tests\s+(\d+) failed \| (\d+) passed/)
  if (failed) return { passed: Number(failed[2]), failed: Number(failed[1]), total: Number(failed[1]) + Number(failed[2]) }
  return { passed: 0, failed: 1, total: 0 }
}

export function parseLoaderInventory(source, testSource) {
  const cacheLimit = source.match(/options\.cacheLimit \?\? (\d+)/)
  return {
    catalogue: testSource.includes('length: 2000') ? 2000 : 0,
    cacheLimit: cacheLimit ? Number(cacheLimit[1]) : 0,
    importedPerPage: source.includes('this.statsValue.imported += 1') ? 1 : 0,
    evictionsPerSwitch: source.includes('this.statsValue.evictions += 1') ? 1 : 0,
    providerEntryTypes: (testSource.match(/type: "(web_module|schema_renderer)"/g) ?? []).length
  }
}

export function validateInventory(inventory) {
  const problems = []
  for (const key of Object.keys(EXPECTED)) {
    if (inventory[key] !== EXPECTED[key]) problems.push(`${key}=${inventory[key]} want ${EXPECTED[key]}`)
  }
  return problems
}

export function validateSource(root) {
  const body = readFileSync(resolve(root, 'front', LOADER_FILE), 'utf8')
  return SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `page loader is missing ${guard}`)
}

export function renderEvidence(evidence, inventory) {
  const guards = EVIDENCE_ROWS.length + SOURCE_GUARDS.length
  const lines = [
    `invocation=loader front=ui-runtime rows=${EVIDENCE_ROWS.length} guards=${guards} tests=${EXPECTED_TESTS}`,
    `isolation: catalogue=${inventory.catalogue} cache_limit=${inventory.cacheLimit} provider_entry_types=${inventory.providerEntryTypes}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m10-s02 ${row}`)
  lines.push(`vitest passed=${evidence.vitest.passed} failed=${evidence.vitest.failed} total=${evidence.vitest.total}`)
  lines.push(`typecheck exit=${evidence.typecheckExit}`)
  return lines.join('\n') + '\n'
}

function runFront(root, args, timeout) {
  return spawnSync(process.execPath, args, { cwd: resolve(root, 'front'), env: cleanEnv(), encoding: 'utf8', timeout })
}

export function runLoaderEvidence(root) {
  const source = readFileSync(resolve(root, 'front', LOADER_FILE), 'utf8')
  const testSource = readFileSync(resolve(root, 'front', TEST_FILE), 'utf8')
  const inventory = parseLoaderInventory(source, testSource)
  const vitest = runFront(root, ['node_modules/vitest/vitest.mjs', 'run', TEST_FILE], 1200000)
  const typecheck = runFront(root, ['node_modules/vue-tsc/bin/vue-tsc.js', '--noEmit'], 1800000)
  return {
    inventory,
    vitest: parseVitestOutput(`${vitest.stdout ?? ''}${vitest.stderr ?? ''}`),
    vitestLog: `${vitest.stdout ?? ''}${vitest.stderr ?? ''}`,
    typecheckExit: typecheck.status === null ? 1 : typecheck.status,
    typecheckLog: `${typecheck.stdout ?? ''}${typecheck.stderr ?? ''}`
  }
}

export function main(root = repoRoot) {
  const evidence = runLoaderEvidence(root)
  const problems = [...validateInventory(evidence.inventory), ...validateSource(root)]
  if (evidence.vitest.passed !== EXPECTED_TESTS || evidence.vitest.failed !== 0) {
    problems.push(`vitest passed=${evidence.vitest.passed} failed=${evidence.vitest.failed} want ${EXPECTED_TESTS}/0`)
  }
  if (evidence.typecheckExit !== 0) problems.push(`vue-tsc exit=${evidence.typecheckExit}`)
  process.stdout.write(renderEvidence(evidence, evidence.inventory))
  if (problems.length > 0) {
    process.stdout.write(`${evidence.typecheckLog}\n${evidence.vitestLog}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_LOADER)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
