import { test } from 'node:test'
import assert from 'node:assert/strict'
import { COMPANION_FILES, EVIDENCE_ROWS, EXIT_MEMORY_EVOLUTION, SOURCE_GUARDS, renderEvidence, validateSource, validateSourceText } from '../m13-s01-memory-evolution.mjs'

const SOURCE = `MemoryEvolutionContentKey = "evolution"
type MemoryEvolutionMeta struct {}
func MemoryEvolutionKeys() []string { return nil }
func (m MemoryEvolutionMeta) Empty() bool { return true }
func (m MemoryEvolutionMeta) Validate() error { return nil }
func ReadMemoryEvolution(content map[string]json.RawMessage) (MemoryEvolutionMeta, error) { return MemoryEvolutionMeta{}, nil }
func WriteMemoryEvolution(content map[string]json.RawMessage, meta MemoryEvolutionMeta) error { return nil }
func ReadMemoryEvolutionDocument(document map[string]json.RawMessage) (MemoryEvolutionMeta, error) { return MemoryEvolutionMeta{}, nil }
func WriteMemoryEvolutionDocument(document map[string]json.RawMessage, meta MemoryEvolutionMeta) error { return nil }
func ReadMemoryEvolutionEntry(entry MemoryConsumerEntry) (MemoryEvolutionMeta, error) { return MemoryEvolutionMeta{}, nil }
json:"counterExamples,omitempty" json:"verificationState,omitempty" json:"failureSignature,omitempty" json:"validFrom,omitempty" json:"validTo,omitempty"`

const COMPANIONS = { [COMPANION_FILES[0]]: 'var memoryContentMetadataKeys = []string{"evolution"}' }

test('S01 退出码独占', () => assert.equal(EXIT_MEMORY_EVOLUTION, 147))
test('S01 用例数固定', () => assert.equal(EVIDENCE_ROWS.length, 12))
test('S01 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 15)
})
test('S01 渲染包含 12 行与 go 结果', () => {
  const text = renderEvidence({ exit: 0, passed: 12 })
  assert.ok(text.includes('rows=12 guards=20 goPassed=12'))
  assert.equal((text.match(/m13-s01 /g) ?? []).length, 12)
})
test('S01 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('meta roundtrip stable'))
  assert.ok(EVIDENCE_ROWS[6].includes('adds no memory kind'))
  assert.ok(EVIDENCE_ROWS[8].includes('memory struct unchanged'))
  assert.ok(EVIDENCE_ROWS[11].includes('clearing removes known keys'))
})
test('S01 守卫缺失被发现', () => {
  const problems = validateSourceText(SOURCE.replace('func WriteMemoryEvolution(', 'func writeMemoryEvolution('), COMPANIONS, [])
  assert.ok(problems.some((item) => item.includes('WriteMemoryEvolution')))
})
test('S01 资源类型越界被发现', () => {
  const problems = validateSourceText(`${SOURCE}\nfunc evolve() { Kind: "evolution" }`, COMPANIONS, [])
  assert.ok(problems.some((item) => item.includes('资源变更类型')))
})
test('S01 白名单登记缺失被发现', () => {
  const problems = validateSourceText(SOURCE, { [COMPANION_FILES[0]]: 'var memoryContentMetadataKeys = []string{"source"}' }, [])
  assert.ok(problems.some((item) => item.includes('MemoryValue 白名单')))
  assert.deepEqual(validateSourceText(SOURCE, COMPANIONS, []), [])
})
test('S01 新表被发现', () => {
  const problems = validateSourceText(SOURCE, COMPANIONS, ['memory_evolution'])
  assert.ok(problems.some((item) => item.includes('memory_evolution')))
})
