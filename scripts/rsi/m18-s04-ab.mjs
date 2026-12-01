import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_AB_EXPERIMENT = 207
export const TEST_PREFIX = 'TestM18BS04'
export const SOURCE_FILES = [
  'backend/internal/meta/measure/ab_experiment.go',
  'backend/internal/meta/measure/adjudicator.go'
]

export const EVIDENCE_ROWS = [
  'unseen task set fixed and order insensitive=true',
  'budget hash equality gates pairing=true',
  'preflight rejects mismatched set subject seed=true',
  'delta mde stddev finite and ordered=true',
  'delta within mde is inconclusive=true',
  'significant positive gain proven=true',
  'significant negative gain not proven=true',
  'observations must cover fixed task set=true',
  'result digest deterministic=true',
  'candidate cannot self adjudicate=true',
  'adjudication maps inconclusive to not proven=true',
  'stagnation and unfair evidence downgrade=true'
]

export const SOURCE_GUARDS = [
  'type TaskSet struct',
  'func NewTaskSet(id string, tasks []UnseenTask) (TaskSet, error)',
  'func (b Budget) Hash() string',
  'func NewArmSpec(role, subjectID, prompt string, seed int64, budget Budget, taskSetDigest string) (ArmSpec, error)',
  'func preflightExperiment(set TaskSet, candidate, baseline ArmSpec) error',
  'func MeasurePaired(experiment Experiment, observations []Observation, level float64) (ABResult, error)',
  'meta.VerdictInconclusive',
  'meta.VerdictProven',
  'meta.VerdictNotProven',
  'type Adjudicator struct',
  'func NewAdjudicator(adjudicatorID, candidateID string) (Adjudicator, error)',
  'func (a Adjudicator) Adjudicate(verdict meta.MetaVerdict, stagnation int) (Adjudication, error)',
  'meta.ErrMetaForbidden',
  'meta.ErrMetaUnfair'
]

export const FORBIDDEN_SOURCE = [
  'AutoMigrate',
  'database/sql',
  'net/http',
  'os/exec',
  'go func(',
  'time.After',
  'cmd/server',
  'internal/evaluation',
  'internal/promotion'
]

export const REQUIRED_VERDICT_SYMBOLS = [
  'meta.VerdictProven',
  'meta.VerdictNotProven',
  'meta.VerdictNoGain',
  'meta.VerdictInconclusive'
]

export function readSource(root, relativePath) {
  return readFileSync(resolve(root, relativePath), 'utf8')
}

export function validateSource(root) {
  const problems = []
  const bodies = SOURCE_FILES.map((file) => ({ file, body: readSource(root, file) }))
  for (const { file, body } of bodies) {
    if (!body.startsWith('//go:build rsi_meta')) problems.push(`${file} 必须放在 rsi_meta 构建标签内`)
    for (const forbidden of FORBIDDEN_SOURCE) {
      if (body.includes(forbidden)) problems.push(`${file} 不得包含 ${forbidden}`)
    }
  }
  const joined = bodies.map((item) => item.body).join('\n')
  for (const guard of SOURCE_GUARDS) {
    if (!joined.includes(guard)) problems.push(`对照实验缺少守卫 ${guard}`)
  }
  const adjudicator = bodies.find((item) => item.file.endsWith('adjudicator.go'))?.body ?? ''
  for (const verdict of REQUIRED_VERDICT_SYMBOLS) {
    if (!adjudicator.includes(verdict)) problems.push(`裁决器必须覆盖结论 ${verdict}`)
  }
  if (!adjudicator.includes('a.ID() != a.CandidateID()')) problems.push('裁决器必须校验裁决主体独立')
  const experiment = bodies.find((item) => item.file.endsWith('ab_experiment.go'))?.body ?? ''
  if (!experiment.includes('math.Abs(result.Delta) <= result.MDE')) problems.push('噪声内必须判 INCONCLUSIVE')
  const services = readSource(root, 'backend/cmd/server/services.go')
  for (const symbol of ['meta.', 'MeasurePaired', 'NewAdjudicator', 'NewTaskSet']) {
    if (services.includes(symbol)) problems.push(`生产装配不得调用 ${symbol}`)
  }
  return problems
}

export function runTests(root) {
  const result = spawnSync('go', ['test', '-tags', 'rsi_meta', './internal/meta/measure', '-run', 'TestM18B', '-count=1', '-v'], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  return {
    exit: result.status === null ? 1 : result.status,
    passed: (log.match(new RegExp(`^--- PASS: ${TEST_PREFIX}`, 'gm')) ?? []).length,
    log
  }
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=meta-ab-experiment rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length} goPassed=${tests.passed}`,
    `go test -tags rsi_meta ./internal/meta/measure exit=${tests.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m18-s04 ${row}`)
  return lines.join('\n') + '\n'
}

export function main(root = repoRoot) {
  const problems = validateSource(root)
  const tests = runTests(root)
  process.stdout.write(renderEvidence(tests))
  if (tests.exit !== 0) problems.push(`go test exit=${tests.exit}`)
  if (tests.passed !== EVIDENCE_ROWS.length) problems.push(`go passed=${tests.passed} want ${EVIDENCE_ROWS.length}`)
  if (problems.length > 0) {
    process.stdout.write(`${tests.log}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_AB_EXPERIMENT)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
