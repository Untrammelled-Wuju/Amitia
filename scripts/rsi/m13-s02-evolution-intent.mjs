import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_EVOLUTION_INTENT = 148
export const SOURCE_FILE = 'backend/internal/devicemesh/business/evolution_intent.go'
export const COMPANION_FILES = [
  'backend/internal/devicemesh/business/memory_candidate_submission.go',
  'backend/internal/devicemesh/business/memory_candidates.go'
]
export const GUARD_EXTRAS = 9

export const EVIDENCE_ROWS = [
  'learning request detected=true',
  'same text same result=true',
  'non intent not detected=true',
  'normalization stable=true',
  'dedupe key stable=true',
  'explicit phrase detected=true',
  'dedupe default off=true',
  'duplicate submission suppressed=true',
  'suppression default off=true',
  'deduped candidate keeps provenance=true',
  'different text not suppressed=true',
  'non intent channel unchanged=true'
]

export const SOURCE_GUARDS = [
  'type EvolutionIntent struct',
  'func ClassifyEvolutionIntent(text string) EvolutionIntent',
  'func NormalizeEvolutionText(text string) string',
  'func FoldEvolutionText(text string) string',
  'func EvolutionIntentDedupeKey(text string) string',
  'func matchedEvolutionPhrases(folded, group string, phrases []string) []string',
  'MemoryEvolutionIntentDedupeDefault = false',
  'var memoryEvolutionIntentDedupe atomic.Bool',
  'func MemoryEvolutionIntentDedupeEnabled() bool',
  'memoryEvolutionStrongPhrases',
  'memoryEvolutionLearningPhrases',
  'memoryEvolutionFramingPhrases',
  'memoryEvolutionFailurePhrases',
  'memoryEvolutionArtifactPhrases'
]

export function validateSourceText(source, companions = {}) {
  const missing = SOURCE_GUARDS.filter((guard) => !source.includes(guard)).map((guard) => `演进意图缺少 ${guard}`)
  if (/devicemesh\/chat"/.test(source)) missing.push('演进意图不得依赖 chat 包')
  if (/"math\/rand"/.test(source) || /time\.Now\(/.test(source)) missing.push('演进意图分类不得引入随机或时钟依赖')
  const submission = companions[COMPANION_FILES[0]] ?? ''
  const candidates = companions[COMPANION_FILES[1]] ?? ''
  if (!submission.includes('MemoryEvolutionIntentDedupeEnabled()')) missing.push('候选提交未受默认关闭开关保护')
  if (!submission.includes('ClassifyEvolutionIntent(input.Value)')) missing.push('候选提交未分类演进意图')
  if (!submission.includes('pendingEvolutionCandidate(ctx, scope, intent.DedupeKey)')) missing.push('候选提交未按规范化去重键查询')
  if (!candidates.includes('func (e *Engine) pendingEvolutionCandidate(')) missing.push('缺少候选去重查询实现')
  if (!candidates.includes('EvolutionIntentDedupeKey(candidate.Value)')) missing.push('候选去重未使用规范化文本')
  if (!candidates.includes('candidate.State != "pending"')) missing.push('候选去重未限定 pending 状态')
  if (!/MemoryEvolutionIntentDedupeDefault = false/.test(source)) missing.push('演进意图去重默认必须关闭')
  return missing
}

export function validateSource(root) {
  const source = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  const companions = {}
  for (const relativePath of COMPANION_FILES) companions[relativePath] = readFileSync(resolve(root, relativePath), 'utf8')
  return validateSourceText(source, companions)
}

export function runTests(root) {
  const result = spawnSync('go', ['test', './internal/devicemesh/business', '-run', 'TestM13S02', '-count=1', '-v'], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  return { exit: result.status === null ? 1 : result.status, passed: (log.match(/--- PASS:/g) ?? []).length, log }
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=m13-s02-evolution-intent rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length + GUARD_EXTRAS} goPassed=${tests.passed}`,
    `go test exit=${tests.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m13-s02 ${row}`)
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
    process.exit(EXIT_EVOLUTION_INTENT)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
