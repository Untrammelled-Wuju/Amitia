import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_DEFECT_AGGREGATION = 152
export const SOURCE_FILE = 'backend/internal/mindruntime/reflection_defect_aggregation.go'
export const TRIGGER_FILE = 'backend/internal/mindruntime/reflection_trigger.go'

export const EVIDENCE_ROWS = [
  'same signature single cluster=true',
  'distinct signatures separate clusters=true',
  'below min occurrences no cluster=true',
  'noise tasks no cluster flood=true',
  'cluster count capped=true',
  'aggregation deterministic=true',
  'cluster keeps original refs=true',
  'signature variants merge=true',
  'depth gate blocks beyond limit=true',
  'depth gate unlimited by default=true',
  'frequency gate configurable=true',
  'suppression reason deterministic=true',
  'low importance noise ignored=true',
  'suppressed result keeps counters=true'
]

export const SOURCE_GUARDS = [
  'AggregateReflectionDefects',
  'ReflectionDefect',
  'DefectAggregationConfig',
  'DefectCluster',
  'NormalizeDefectSignature',
  'RecognizePatterns',
  'MergePatternCandidates',
  'DefaultDefectAggregationConfig',
  'MaxClusters',
  'MinOccurrences',
  'defectClusterID'
]

export const TRIGGER_GUARDS = [
  'MaxReflectionDepth',
  'MinReflectionInterval',
  'Suppressed',
  'Depth'
]

export function validateSource(root) {
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  const trigger = readFileSync(resolve(root, TRIGGER_FILE), 'utf8')
  const missing = SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `defect aggregation is missing ${guard}`)
  const triggerMissing = TRIGGER_GUARDS.filter((guard) => !trigger.includes(guard)).map((guard) => `reflection trigger is missing ${guard}`)
  if (!body.includes('patterns = MergePatternCandidates(patterns)')) missing.push('pattern merge is not reused')
  if (!body.includes('bySignature[signature] = append(bySignature[signature], eventID)')) missing.push('signature dedupe is missing')
  if (!body.includes('return nil') || !body.includes('len(events) < cfg.MinOccurrences')) missing.push('occurrence threshold gate is missing')
  if (!trigger.includes('if config.MaxReflectionDepth > 0 && state.Depth >= config.MaxReflectionDepth')) triggerMissing.push('depth gate is missing')
  if (!trigger.includes('if config.MinReflectionInterval > 0 && !state.LastReflectionAt.IsZero()')) triggerMissing.push('frequency gate is missing')
  if (!trigger.includes('result.Reason = fmt.Sprintf')) triggerMissing.push('suppression reason is missing')
  if (!trigger.includes('MinReflectionInterval:   0,') || !trigger.includes('MaxReflectionDepth:      0,')) triggerMissing.push('trigger defaults are not unlimited')
  return [...missing, ...triggerMissing]
}

export function runTests(root) {
  const result = spawnSync('go', ['test', './internal/mindruntime', '-run', 'TestM13S06', '-count=1', '-v'], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  return { exit: result.status === null ? 1 : result.status, passed: (log.match(/^--- PASS:/gm) ?? []).length, log }
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=reflection-defect-aggregation rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length + TRIGGER_GUARDS.length + 6} goPassed=${tests.passed}`,
    `go test exit=${tests.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m13-s06 ${row}`)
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
    process.exit(EXIT_DEFECT_AGGREGATION)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
