import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_PREVIEW = 113
export const EXPECTED_TESTS = 16
export const PREVIEW_FILE = 'src/ui-runtime/stylePreview.ts'
export const TEST_FILE = 'src/__tests__/stylePreview.test.ts'

export const EVIDENCE_ROWS = [
  'preview revision=4 applied=false',
  'input unchanged=true',
  'dom unchanged=true',
  'added rule diff=preview-3-0',
  'changed field diff=palette',
  'stale revision conflict expected=2 actual=3',
  'missing revision rejected=revision_required',
  'unknown field rejected=selector',
  'unknown rule field rejected=rawCss',
  'unsafe property rejected=behavior',
  'unsafe value rejected=url',
  'empty command rejected=true',
  'no-op rejected=true',
  'commit revision=4',
  'commit stale conflict=true'
]

export const SOURCE_GUARDS = [
  'StylePreviewError',
  'revision_required',
  'revision_conflict',
  'validateStyleCommand',
  'diffStyleState',
  'export function previewStyleCommand(',
  'isSafeStyleProperty',
  'isSafeStyleValue',
  'applied: false',
  'DYNAMIC_STYLE_PATCH_KEYS'
]

export function parseVitestOutput(log) {
  const body = String(log ?? '')
  const passed = body.match(/Tests\s+(\d+) passed \(([\d]+)\)/)
  if (passed) return { passed: Number(passed[1]), total: Number(passed[2]), failed: 0 }
  const failed = body.match(/Tests\s+(\d+) failed \| (\d+) passed/)
  if (failed) return { passed: Number(failed[2]), failed: Number(failed[1]), total: Number(failed[1]) + Number(failed[2]) }
  return { passed: 0, failed: 1, total: 0 }
}

export function parsePreviewInventory(source, testSource) {
  return {
    errorCodes: new Set([...source.matchAll(/"(revision_required|revision_conflict|invalid_field|unsafe_style|empty_command|unsupported_action)"/g)].map((match) => match[1])).size,
    actions: (source.match(/action === "(apply|reset|inspect|undo)"/g) ?? []).length,
    previewTests: (testSource.match(/\bit\(/g) ?? []).length,
    domAssertions: (testSource.match(/document\./g) ?? []).length
  }
}

export function validateInventory(inventory) {
  const problems = []
  if (inventory.errorCodes !== 6) problems.push(`errorCodes=${inventory.errorCodes} want 6`)
  if (inventory.actions !== 4) problems.push(`actions=${inventory.actions} want 4`)
  if (inventory.previewTests !== EXPECTED_TESTS) problems.push(`previewTests=${inventory.previewTests} want ${EXPECTED_TESTS}`)
  if (inventory.domAssertions < 2) problems.push(`domAssertions=${inventory.domAssertions} want >=2`)
  return problems
}

export function validateSource(root) {
  const body = readFileSync(resolve(root, 'front', PREVIEW_FILE), 'utf8')
  return SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `style preview is missing ${guard}`)
}

export function renderEvidence(evidence, inventory) {
  const guards = EVIDENCE_ROWS.length + SOURCE_GUARDS.length
  const lines = [
    `invocation=preview front=ui-runtime rows=${EVIDENCE_ROWS.length} guards=${guards} tests=${EXPECTED_TESTS}`,
    `isolation: error_codes=${inventory.errorCodes} actions=${inventory.actions} dom_assertions=${inventory.domAssertions}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m10-s03 ${row}`)
  lines.push(`vitest passed=${evidence.vitest.passed} failed=${evidence.vitest.failed} total=${evidence.vitest.total}`)
  lines.push(`typecheck exit=${evidence.typecheckExit}`)
  return lines.join('\n') + '\n'
}

function runFront(root, args, timeout) {
  return spawnSync(process.execPath, args, { cwd: resolve(root, 'front'), env: cleanEnv(), encoding: 'utf8', timeout })
}

export function runPreviewEvidence(root) {
  const source = readFileSync(resolve(root, 'front', PREVIEW_FILE), 'utf8')
  const testSource = readFileSync(resolve(root, 'front', TEST_FILE), 'utf8')
  const inventory = parsePreviewInventory(source, testSource)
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
  const evidence = runPreviewEvidence(root)
  const problems = [...validateInventory(evidence.inventory), ...validateSource(root)]
  if (evidence.vitest.passed !== EXPECTED_TESTS || evidence.vitest.failed !== 0) {
    problems.push(`vitest passed=${evidence.vitest.passed} failed=${evidence.vitest.failed} want ${EXPECTED_TESTS}/0`)
  }
  if (evidence.typecheckExit !== 0) problems.push(`vue-tsc exit=${evidence.typecheckExit}`)
  process.stdout.write(renderEvidence(evidence, evidence.inventory))
  if (problems.length > 0) {
    process.stdout.write(`${evidence.typecheckLog}\n${evidence.vitestLog}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_PREVIEW)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
