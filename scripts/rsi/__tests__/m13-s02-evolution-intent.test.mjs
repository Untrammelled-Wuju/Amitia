import { test } from 'node:test'
import assert from 'node:assert/strict'
import { COMPANION_FILES, EVIDENCE_ROWS, EXIT_EVOLUTION_INTENT, SOURCE_GUARDS, renderEvidence, validateSource, validateSourceText } from '../m13-s02-evolution-intent.mjs'

const SOURCE = `type EvolutionIntent struct {}
func ClassifyEvolutionIntent(text string) EvolutionIntent { return EvolutionIntent{} }
func NormalizeEvolutionText(text string) string { return text }
func FoldEvolutionText(text string) string { return text }
func EvolutionIntentDedupeKey(text string) string { return text }
func matchedEvolutionPhrases(folded, group string, phrases []string) []string { return nil }
MemoryEvolutionIntentDedupeDefault = false
var memoryEvolutionIntentDedupe atomic.Bool
func MemoryEvolutionIntentDedupeEnabled() bool { return false }
memoryEvolutionStrongPhrases memoryEvolutionLearningPhrases memoryEvolutionFramingPhrases memoryEvolutionFailurePhrases memoryEvolutionArtifactPhrases`

const COMPANIONS = {
  [COMPANION_FILES[0]]: 'if MemoryEvolutionIntentDedupeEnabled() { ClassifyEvolutionIntent(input.Value); pendingEvolutionCandidate(ctx, scope, intent.DedupeKey) }',
  [COMPANION_FILES[1]]: 'func (e *Engine) pendingEvolutionCandidate() {} EvolutionIntentDedupeKey(candidate.Value) candidate.State != "pending"'
}

test('S02 退出码独占', () => assert.equal(EXIT_EVOLUTION_INTENT, 148))
test('S02 用例数固定', () => assert.equal(EVIDENCE_ROWS.length, 12))
test('S02 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 14)
})
test('S02 渲染包含 12 行与 go 结果', () => {
  const text = renderEvidence({ exit: 0, passed: 12 })
  assert.ok(text.includes('rows=12 guards=23 goPassed=12'))
  assert.equal((text.match(/m13-s02 /g) ?? []).length, 12)
})
test('S02 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('learning request detected'))
  assert.ok(EVIDENCE_ROWS[5].includes('explicit phrase detected'))
  assert.ok(EVIDENCE_ROWS[7].includes('duplicate submission suppressed'))
  assert.ok(EVIDENCE_ROWS[11].includes('non intent channel unchanged'))
})
test('S02 默认关闭被守卫', () => {
  const problems = validateSourceText(SOURCE.replace('MemoryEvolutionIntentDedupeDefault = false', 'MemoryEvolutionIntentDedupeDefault = true'), COMPANIONS)
  assert.ok(problems.length > 0)
  assert.deepEqual(validateSourceText(SOURCE, COMPANIONS), [])
})
test('S02 chat 依赖与随机源被发现', () => {
  const withChat = validateSourceText(`${SOURCE}\nimport "github.com/u-ai/backend/internal/devicemesh/chat"`, COMPANIONS)
  assert.ok(withChat.some((item) => item.includes('chat 包')))
  const withRandom = validateSourceText(`${SOURCE}\nfunc noise() int { return time.Now().Nanosecond() }`, COMPANIONS)
  assert.ok(withRandom.some((item) => item.includes('随机或时钟')))
})
test('S02 候选通道守卫缺失被发现', () => {
  const problems = validateSourceText(SOURCE, { [COMPANION_FILES[0]]: 'noop', [COMPANION_FILES[1]]: 'noop' })
  assert.ok(problems.some((item) => item.includes('默认关闭开关')))
  assert.ok(problems.some((item) => item.includes('候选去重查询实现')))
})
