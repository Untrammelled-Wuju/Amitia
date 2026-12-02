import { spawnSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_BUNDLE = 107
export const PACKAGE_INDEX = [
  { packagePath: './internal/chat', taggedFiles: ['interaction_intent.go', 'provenance.go'] },
  { packagePath: './internal/system', taggedFiles: ['setting_plan.go'] },
  { packagePath: './internal/execution', taggedFiles: ['call_plan_check.go', 'stage_contract.go'] },
  { packagePath: './internal/workspace', taggedFiles: ['undo_snapshot.go'] },
  { packagePath: './internal/interaction', taggedFiles: ['isolation_guard.go'] }
]
export const ALL_TAGS = 'rsi_intent rsi_provenance rsi_settingsplan rsi_plancheck rsi_tristage rsi_undo rsi_isolation'

export const STEPS = [
  { id: 'S01', gate: 'scripts/rsi/m09-s01-intent.mjs', log: 'artifacts/rsi/m09-s01/intent.log', exit: 100 },
  { id: 'S02', gate: 'scripts/rsi/m09-s02-provenance.mjs', log: 'artifacts/rsi/m09-s02/provenance.log', exit: 101 },
  { id: 'S03', gate: 'scripts/rsi/m09-s03-setting.mjs', log: 'artifacts/rsi/m09-s03/setting.log', exit: 102 },
  { id: 'S04', gate: 'scripts/rsi/m09-s04-plancheck.mjs', log: 'artifacts/rsi/m09-s04/plancheck.log', exit: 103 },
  { id: 'S05', gate: 'scripts/rsi/m09-s05-tristage.mjs', log: 'artifacts/rsi/m09-s05/tristage.log', exit: 104 },
  { id: 'S06', gate: 'scripts/rsi/m09-s06-undo.mjs', log: 'artifacts/rsi/m09-s06/undo.log', exit: 105 },
  { id: 'S07', gate: 'scripts/rsi/m09-s07-isolation.mjs', log: 'artifacts/rsi/m09-s07/isolation.log', exit: 106 }
]

export function parseSummary(log) {
  const body = typeof log === 'string' ? log : ''
  const match = body.match(/passed=(\d+) failed=(\d+) exit=(\d+)/)
  if (!match) return null
  return { passed: Number(match[1]), failed: Number(match[2]), exit: Number(match[3]) }
}

export function validateStepResults(results) {
  const problems = []
  for (const step of STEPS) {
    const result = results.find((entry) => entry.id === step.id)
    if (!result) {
      problems.push(`missing step ${step.id}`)
      continue
    }
    if (result.exit !== 0) problems.push(`step ${step.id} gate exit=${result.exit} want 0`)
    if (result.summary === null) {
      problems.push(`step ${step.id} log has no summary`)
      continue
    }
    if (result.summary.failed !== 0) problems.push(`step ${step.id} failed=${result.summary.failed}`)
    if (result.summary.passed === 0) problems.push(`step ${step.id} passed=0`)
    if (result.summary.exit !== 0) problems.push(`step ${step.id} go test exit=${result.summary.exit}`)
  }
  return problems
}

export function validateClosedState(index, closedState) {
  const problems = []
  for (const entry of index) {
    const state = closedState[entry.packagePath]
    if (!state) {
      problems.push(`missing closed-state snapshot for ${entry.packagePath}`)
      continue
    }
    for (const file of entry.taggedFiles) {
      if (!state.defaultFiles.includes(file)) problems.push(`default build missing ${entry.packagePath}/${file}`)
      if (!state.taggedFiles.includes(file)) problems.push(`tagged build missing ${entry.packagePath}/${file}`)
    }
    if (state.defaultBuildExit !== 0) problems.push(`default build failed for ${entry.packagePath}`)
  }
  return problems
}

export function computeBundleDigest(results, closedState) {
  const lines = []
  for (const step of STEPS) {
    const result = results.find((entry) => entry.id === step.id)
    lines.push(`${step.id}|${result ? result.logSha : 'missing'}|${result ? result.exit : 'x'}`)
  }
  for (const entry of PACKAGE_INDEX) {
    const state = closedState[entry.packagePath]
    lines.push(`${entry.packagePath}|${state ? state.defaultFiles.length : 'x'}|${state ? state.taggedFiles.length : 'x'}`)
  }
  return createHash('sha256').update(lines.join('\n')).digest('hex')
}

export function renderRows(results, closedState, digest) {
  const rows = []
  for (const step of STEPS) {
    const result = results.find((entry) => entry.id === step.id)
    rows.push(`m09-s08 ${step.id} exit=${result ? result.exit : 'x'} passed=${result && result.summary ? result.summary.passed : 0}`)
  }
  for (const entry of PACKAGE_INDEX) {
    const state = closedState[entry.packagePath]
    rows.push(`m09-s08 closed ${entry.packagePath} default=${state ? state.defaultFiles.length : 0} tagged=${state ? state.taggedFiles.length : 0}`)
  }
  rows.push(`m09-s08 bundle digest=${digest.slice(0, 12)} steps=${STEPS.length} closed=${PACKAGE_INDEX.length}`)
  return rows
}

function runGate(root, step) {
  const result = spawnSync('node', [step.gate], {
    cwd: root,
    env: cleanEnv(),
    encoding: 'utf8',
    timeout: 1200000
  })
  return { id: step.id, exit: result.status === null ? 1 : result.status, stdout: `${result.stdout ?? ''}${result.stderr ?? ''}` }
}

function goList(root, packagePath, extraArgs) {
  const result = spawnSync('go', ['list', '-f', '{{.GoFiles}}', ...extraArgs, packagePath], {
    cwd: resolve(root, 'backend'),
    env: cleanEnv(),
    encoding: 'utf8',
    timeout: 120000
  })
  const body = `${result.stdout ?? ''}`.trim()
  const files = body.startsWith('[') && body.endsWith(']') && body !== '[]' ? body.slice(1, -1).split(/\s+/).sort() : []
  return { files, exit: result.status === null ? 1 : result.status }
}

export function main(root = repoRoot) {
  const results = []
  for (const step of STEPS) {
    const run = runGate(root, step)
    const logPath = resolve(root, step.log)
    const logBody = existsSync(logPath) ? readFileSync(logPath, 'utf8') : ''
    const logSha = createHash('sha256').update(logBody).digest('hex')
    const summary = parseSummary(logBody)
    results.push({ id: step.id, exit: run.exit, stdout: run.stdout, logSha, summary })
  }
  const closedState = {}
  for (const entry of PACKAGE_INDEX) {
    const defaultList = goList(root, entry.packagePath, [])
    const taggedList = goList(root, entry.packagePath, ['-tags', ALL_TAGS])
    const build = spawnSync('go', ['build', entry.packagePath], {
      cwd: resolve(root, 'backend'),
      env: cleanEnv(),
      encoding: 'utf8',
      timeout: 300000
    })
    closedState[entry.packagePath] = {
      defaultFiles: defaultList.files,
      taggedFiles: taggedList.files,
      defaultBuildExit: build.status === null ? 1 : build.status
    }
  }
  const problems = [...validateStepResults(results), ...validateClosedState(PACKAGE_INDEX, closedState)]
  const digest = computeBundleDigest(results, closedState)
  const rows = renderRows(results, closedState, digest)
  for (const row of rows) process.stdout.write(row + '\n')
  if (problems.length === 0) {
    const dir = resolve(root, 'artifacts/rsi/m09-s08')
    mkdirSync(dir, { recursive: true })
    const manifest = {
      schemaVersion: 1,
      module: 'M09',
      steps: results.map((result) => ({ id: result.id, exit: result.exit, logSha: result.logSha })),
      closedState,
      digest
    }
    writeFileSync(resolve(dir, 'M09-PACKAGE.json'), JSON.stringify(manifest, null, 2) + '\n')
    process.stdout.write(`m09-s08 manifest=artifacts/rsi/m09-s08/M09-PACKAGE.json\n`)
  }
  for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
  if (problems.length > 0) {
    process.exit(EXIT_BUNDLE)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
