import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from '../toolchain-preflight.mjs'

export const BUILD_TAG = 'rsi_lifecycle'
export const PACKAGE_PATH = './internal/extension/kernel/enablement'

export function parseRows(log, cardId) {
  const marker = `m06-${cardId} `
  return String(log ?? '')
    .split(/\r?\n/)
    .filter((line) => line.includes(marker))
    .map((line) => line.slice(line.indexOf(marker) + marker.length).trim())
}

export function parseCounts(log) {
  return {
    passed: (String(log ?? '').match(/--- PASS: /g) ?? []).length,
    failed: (String(log ?? '').match(/--- FAIL: /g) ?? []).length
  }
}

function goList(root, args) {
  const result = spawnSync('go', ['list', '-f', '{{.GoFiles}}|{{.TestGoFiles}}|{{.XTestGoFiles}}', '-tags', BUILD_TAG, ...args, PACKAGE_PATH], {
    cwd: resolve(root, 'backend'),
    env: cleanEnv(),
    encoding: 'utf8',
    timeout: 120000
  })
  const [files = '', tests = '', external = ''] = String(result.stdout ?? '').trim().split('|')
  const parse = (value) => value.replace(/^\[|\]$/g, '').split(/\s+/).filter(Boolean).sort()
  return { files: parse(files), tests: [...parse(tests), ...parse(external)].sort(), status: result.status ?? 1 }
}

export function validateEvidence(config, evidence) {
  const problems = []
  const rows = Array.isArray(evidence.rows) ? evidence.rows : []
  for (const expected of config.rows) {
    if (rows.filter((row) => row === expected).length !== 1) problems.push(`missing evidence row: ${expected}`)
  }
  if (evidence.counts.passed !== config.expectedPassed) problems.push(`passed=${evidence.counts.passed} want ${config.expectedPassed}`)
  if (evidence.counts.failed !== 0) problems.push(`failed=${evidence.counts.failed} want 0`)
  if (evidence.exitCode !== 0) problems.push(`go test exit=${evidence.exitCode} want 0`)
  if (!evidence.listed.tests.includes(config.testFile)) problems.push(`tagged tests missing ${config.testFile}`)
  for (const file of evidence.listed.files) {
    if (file.endsWith('_test.go')) problems.push(`tagged production list leaked test ${file}`)
  }
  for (const guard of evidence.guards) {
    if (!guard.text.includes(guard.value)) problems.push(`${guard.file} missing ${guard.value}`)
  }
  return problems
}

export function runGate(config, root = repoRoot) {
  const listed = goList(root, [])
  const guards = config.guards.map((guard) => ({
    ...guard,
    text: readFileSync(resolve(root, 'backend/internal/extension/kernel/enablement', guard.file), 'utf8')
  }))
  const result = spawnSync('go', ['test', '-tags', BUILD_TAG, '-race', '-count=1', '-run', config.runPattern, '-v', PACKAGE_PATH], {
    cwd: resolve(root, 'backend'),
    env: cleanEnv(),
    encoding: 'utf8',
    timeout: 300000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  return {
    rows: parseRows(log, config.cardId),
    counts: parseCounts(log),
    exitCode: result.status ?? 1,
    listed,
    guards
  }
}

export function renderGate(config, evidence) {
  const lines = [
    `invocation=${config.cardId} run=${config.runPattern} rows=${evidence.rows.length} passed=${evidence.counts.passed} failed=${evidence.counts.failed} exit=${evidence.exitCode}`
  ]
  for (const row of evidence.rows) lines.push(`m06-${config.cardId} ${row}`)
  return `${lines.join('\n')}\n`
}

export function main(config, root = repoRoot) {
  const evidence = runGate(config, root)
  const problems = validateEvidence(config, evidence)
  process.stdout.write(renderGate(config, evidence))
  for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
  process.exit(problems.length === 0 ? 0 : config.exitCode)
}
