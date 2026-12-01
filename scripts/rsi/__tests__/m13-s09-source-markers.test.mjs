import { test } from 'node:test'
import assert from 'node:assert/strict'
import { COMPANION_FILES, EVIDENCE_ROWS, EXIT_SOURCE_MARKERS, SOURCE_GUARDS, renderEvidence, validateSource, validateSourceText } from '../m13-s09-source-markers.mjs'

const SOURCE = `MemorySourceKey = "source"
MemorySourceRefKey = "sourceRef"
MemorySourceReflectionKey = "reflection"
MemorySourceCorrectionKey = "userCorrection"
MemorySourceManual = "manual"
MemorySourceReviewed = "reviewed"
MemorySourceUserCorrection MemorySource = "user_correction"
MemorySourceImport MemorySource = "import"
MemorySourceMarkerWriteDefault = false
var memorySourceMarkerWrites atomic.Bool
type MemorySource string
type MemorySourceMarkers struct {}
func NewMemorySourceMarkers(source MemorySource, ref string) (MemorySourceMarkers, error) { return MemorySourceMarkers{}, nil }
func MemorySourceMarkerKeys() []string { return nil }
func (m MemorySourceMarkers) Content() map[string]any { return nil }
func MemorySourceMarkerWritesEnabled() bool { return false }`

const COMPANIONS = {
  [COMPANION_FILES[0]]: 'var memoryContentMetadataKeys = []string{"source","sourceRef","reflection","userCorrection"}',
  [COMPANION_FILES[1]]: 'if MemorySourceMarkerWritesEnabled() { NewMemorySourceMarkers(MemorySourceManual, request.RequestID) }'
}

test('S09 退出码独占', () => assert.equal(EXIT_SOURCE_MARKERS, 149))
test('S09 用例数固定', () => assert.equal(EVIDENCE_ROWS.length, 12))
test('S09 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 16)
})
test('S09 渲染包含 12 行与 go 结果', () => {
  const text = renderEvidence({ exit: 0, passed: 12 })
  assert.ok(text.includes('rows=12 guards=23 goPassed=12'))
  assert.equal((text.match(/m13-s09 /g) ?? []).length, 12)
})
test('S09 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('marker keys fixed'))
  assert.ok(EVIDENCE_ROWS[5].includes('embedding input only when enabled'))
  assert.ok(EVIDENCE_ROWS[7].includes('value whitelist'))
  assert.ok(EVIDENCE_ROWS[11].includes('ref bounded'))
})
test('S09 白名单缺项被发现', () => {
  const problems = validateSourceText(SOURCE, { [COMPANION_FILES[0]]: 'var memoryContentMetadataKeys = []string{"source"}', [COMPANION_FILES[1]]: COMPANIONS[COMPANION_FILES[1]] })
  assert.ok(problems.some((item) => item.includes('白名单')))
  assert.deepEqual(validateSourceText(SOURCE, COMPANIONS), [])
})
test('S09 写入路径未受开关保护被发现', () => {
  const problems = validateSourceText(SOURCE, { [COMPANION_FILES[0]]: COMPANIONS[COMPANION_FILES[0]], [COMPANION_FILES[1]]: 'NewMemorySourceMarkers(MemorySourceManual, request.RequestID)' })
  assert.ok(problems.some((item) => item.includes('默认关闭开关保护')))
})
test('S09 资源类型越界被发现', () => {
  const problems = validateSourceText(`${SOURCE}\nfunc wrong() { Kind: "reflection" }`, COMPANIONS)
  assert.ok(problems.some((item) => item.includes('资源变更类型')))
})
test('S09 默认关闭常量被守卫', () => {
  const problems = validateSourceText(SOURCE.replace('MemorySourceMarkerWriteDefault = false', 'MemorySourceMarkerWriteDefault = true'), COMPANIONS)
  assert.ok(problems.some((item) => item.includes('MemorySourceMarkerWriteDefault')))
})
