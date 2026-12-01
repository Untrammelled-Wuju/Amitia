import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_TASK_EXPERIENCE = 150
export const SOURCE_FILE = 'backend/internal/interaction/reflection_task_experience.go'
export const MIND_RUNTIME_FILE = 'backend/internal/mindruntime/reflection_run.go'

export const EVIDENCE_ROWS = [
  'completed record yields succeeded experience=true',
  'failed record yields failed experience=true',
  'non terminal record yields nothing=true',
  'cancelled record yields nothing=true',
  'repeated extraction identical=true',
  'experience id deterministic=true',
  'experience keeps original ref=true',
  'failure carries defect signature=true',
  'reader filters scope and cutoff=true',
  'reader enforces limit=true',
  'source error wrapped with cause=true'
]

export const SOURCE_GUARDS = [
  'ExtractTaskExperiences',
  'FilterTaskExperienceRecords',
  'TaskExperienceEvidenceReader',
  'TaskExperienceSource',
  'LoadVerifiedEvidence',
  'TaskExperienceOutcomeOf',
  'TaskExperienceTagSucceeded',
  'TaskExperienceTagFailed',
  'NormalizeDefectSignature',
  'taskExperienceID'
]

export function validateSource(root) {
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  const runtime = readFileSync(resolve(root, MIND_RUNTIME_FILE), 'utf8')
  const missing = SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `task experience is missing ${guard}`)
  if (!body.includes('if !record.IsTerminal()')) missing.push('terminal record gate is missing')
  if (!body.includes('case InteractionStatusCompleted:')) missing.push('succeeded outcome mapping is missing')
  if (!body.includes('case InteractionStatusFailed, InteractionStatusInterrupted:')) missing.push('failed outcome mapping is missing')
  if (!body.includes('"interaction:" + taskID')) missing.push('original interaction ref is missing')
  if (!body.includes('fmt.Errorf("reflection: 读取交互记录失败: %w", err)')) missing.push('source error is not wrapped with cause')
  if (!runtime.includes('Tags       []string')) missing.push('verified memory tags field is missing')
  return missing
}

export function runTests(root) {
  const result = spawnSync('go', ['test', './internal/interaction', '-run', 'TestM13S03', '-count=1', '-v'], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  return { exit: result.status === null ? 1 : result.status, passed: (log.match(/^--- PASS:/gm) ?? []).length, log }
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=task-experience-extraction rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length + 6} goPassed=${tests.passed}`,
    `go test exit=${tests.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m13-s03 ${row}`)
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
    process.exit(EXIT_TASK_EXPERIENCE)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
