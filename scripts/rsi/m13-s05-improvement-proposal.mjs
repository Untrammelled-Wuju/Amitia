import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_IMPROVEMENT_PROPOSAL = 151
export const SOURCE_FILE = 'backend/internal/mindruntime/improvement_proposal.go'
export const RUNTIME_FILE = 'backend/internal/mindruntime/reflection_run.go'
export const SUPERVISOR_FILE = 'backend/internal/mindruntime/reflection_supervisor.go'

export const EVIDENCE_ROWS = [
  'belief proposal carries evidence refs=true',
  'fabricated evidence ref rejected=true',
  'insufficient refs need evidence=true',
  'low confidence not executable=true',
  'zero confidence not executable=true',
  'merge keeps proposals=true',
  'merge dedupes proposals stably=true',
  'proposal id deterministic=true',
  'conditions structured=true',
  'default run keeps proposals empty=true',
  'enabled run emits proposals=true',
  'supervisor proposal cap enforced=true',
  'supervisor cap unlimited by default=true',
  'executable filter stable=true'
]

export const SOURCE_GUARDS = [
  'DeriveImprovementProposals',
  'ImprovementProposal',
  'ImprovementProposalConfig',
  'ProposalStatusExecutable',
  'ProposalStatusNeedsEvidence',
  'IsImprovementProposalExecutable',
  'FilterExecutableImprovementProposals',
  'MergeImprovementProposals',
  'EvidenceRefs',
  'Conditions',
  'improvementProposalID'
]

export function validateSource(root) {
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  const runtime = readFileSync(resolve(root, RUNTIME_FILE), 'utf8')
  const supervisor = readFileSync(resolve(root, SUPERVISOR_FILE), 'utf8')
  const missing = SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `improvement proposal is missing ${guard}`)
  if (!body.includes('if trimmed == "" || seen[trimmed] || !verifiable[trimmed]')) missing.push('unverifiable evidence ref gate is missing')
  if (!body.includes('if len(refs) < cfg.MinEvidenceRefs')) missing.push('evidence ref minimum gate is missing')
  if (!body.includes('status = ProposalStatusNeedsEvidence')) missing.push('needs evidence downgrade is missing')
  if (!runtime.includes('EnableImprovementProposals')) missing.push('proposal switch is missing from reflection run config')
  if (!runtime.includes('candidate.Proposals = DeriveImprovementProposals')) missing.push('run reflection never derives proposals')
  if (!runtime.includes('merged.Proposals = MergeImprovementProposals')) missing.push('merge drops proposals')
  if (!runtime.includes('if len(candidate.Proposals) > 0')) missing.push('proposals never count as significant')
  if (!supervisor.includes('MaxProposalsPerCycle > 0')) missing.push('proposal approval cap is missing')
  return missing
}

export function runTests(root) {
  const result = spawnSync('go', ['test', './internal/mindruntime', '-run', 'TestM13S05', '-count=1', '-v'], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  return { exit: result.status === null ? 1 : result.status, passed: (log.match(/^--- PASS:/gm) ?? []).length, log }
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=improvement-proposal-derivation rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length + 8} goPassed=${tests.passed}`,
    `go test exit=${tests.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m13-s05 ${row}`)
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
    process.exit(EXIT_IMPROVEMENT_PROPOSAL)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
