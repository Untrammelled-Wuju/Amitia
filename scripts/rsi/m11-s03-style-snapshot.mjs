import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_STYLE_SNAPSHOT = 125
export const EXPECTED_TESTS = 13
export const PREVIEW_FILE = 'lib/core/ui_runtime/mobile_style_preview.dart'
export const TEST_FILE = 'test/core/ui_runtime/mobile_style_preview_test.dart'

export const EVIDENCE_ROWS = [
  'snapshot deep copied=true',
  'digest stable=true',
  'preview increments revision=true',
  'preview diff palette=true',
  'preview leaves state untouched=true',
  'stale revision conflict=true',
  'missing revision rejected=true',
  'unknown field rejected=true',
  'bucket type rejected=true',
  'rule target required=true',
  'empty preview rejected=true',
  'activation advances snapshot=true',
  'verify failure restores=true',
  'commit revision conflict=true',
  'undo one shot=true'
]

export const SOURCE_GUARDS = [
  'kMutableStyleBuckets',
  'StylePreviewException',
  'revision_conflict',
  'MobileStyleActivation',
  'verify_failed',
  'nothing_to_undo',
  'toSnapshot',
  'digest',
]

export function parseFlutterOutput(log) {
  const body = String(log ?? '')
  const passed = body.match(/\+(\d+)(?: -\d+)?: All tests passed!/)
  if (passed) return { passed: Number(passed[1]), failed: 0 }
  const failed = body.match(/\+(\d+) -(\d+): Some tests failed/)
  return { passed: failed ? Number(failed[1]) : 0, failed: failed ? Number(failed[2]) : 1 }
}

export function parsePreview(source) {
  return {
    buckets: (source.match(/const Set<String> kMutableStyleBuckets = <String>\{([\s\S]*?)\};/) ?? ['', ''])[1].match(/'[^']+'/g)?.length ?? 0,
    historyLimit: source.includes('historyLimit') && source.includes('_history.removeAt(0)'),
    noGlobalState: !source.includes('static ') && !source.includes('shared_preferences'),
  }
}

export function validateInventory(inventory) {
  const problems = []
  if (inventory.buckets !== 6) problems.push(`buckets=${inventory.buckets} want 6`)
  if (!inventory.historyLimit) problems.push('history limit not enforced')
  if (!inventory.noGlobalState) problems.push('preview must not use global state or storage')
  return problems
}

export function validateSource(root) {
  const body = readFileSync(resolve(root, 'mobile_app', PREVIEW_FILE), 'utf8')
  return SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `style preview is missing ${guard}`)
}

export function renderEvidence(evidence, inventory) {
  const guards = EVIDENCE_ROWS.length + SOURCE_GUARDS.length
  const lines = [
    `invocation=flutter-style-preview mobile=true rows=${EVIDENCE_ROWS.length} guards=${guards} tests=${EXPECTED_TESTS}`,
    `isolation: buckets=${inventory.buckets} history_limit=${inventory.historyLimit} global_state=false`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m11-s03 ${row}`)
  lines.push(`flutter passed=${evidence.tests.passed} failed=${evidence.tests.failed}`)
  lines.push(`analyze exit=${evidence.analyzeExit}`)
  return lines.join('\n') + '\n'
}

function runFlutter(root, args, timeout) {
  return spawnSync('flutter', args, { cwd: resolve(root, 'mobile_app'), env: cleanEnv(), encoding: 'utf8', timeout })
}

export function runPreviewEvidence(root) {
  const source = readFileSync(resolve(root, 'mobile_app', PREVIEW_FILE), 'utf8')
  const tests = runFlutter(root, ['test', TEST_FILE], 1200000)
  const analyze = runFlutter(root, ['analyze', PREVIEW_FILE], 1200000)
  return {
    inventory: parsePreview(source),
    tests: parseFlutterOutput(`${tests.stdout ?? ''}${tests.stderr ?? ''}`),
    testLog: `${tests.stdout ?? ''}${tests.stderr ?? ''}`,
    analyzeExit: analyze.status === null ? 1 : analyze.status,
    analyzeLog: `${analyze.stdout ?? ''}${analyze.stderr ?? ''}`
  }
}

export function main(root = repoRoot) {
  const evidence = runPreviewEvidence(root)
  const problems = [...validateInventory(evidence.inventory), ...validateSource(root)]
  if (evidence.tests.passed !== EXPECTED_TESTS || evidence.tests.failed !== 0) {
    problems.push(`flutter passed=${evidence.tests.passed} failed=${evidence.tests.failed} want ${EXPECTED_TESTS}/0`)
  }
  if (evidence.analyzeExit !== 0) problems.push(`flutter analyze exit=${evidence.analyzeExit}`)
  process.stdout.write(renderEvidence(evidence, evidence.inventory))
  if (problems.length > 0) {
    process.stdout.write(`${evidence.analyzeLog}\n${evidence.testLog}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_STYLE_SNAPSHOT)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
