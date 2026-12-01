import { test } from 'node:test'
import assert from 'node:assert/strict'
import { mkdtempSync, mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { repoRoot } from '../toolchain-preflight.mjs'
import {
  A_GROUP_FILES,
  CASE_NAMES,
  EVIDENCE_ROWS,
  EXIT_DECOUPLING,
  RUN_PATTERN,
  SOURCE_GUARDS,
  TEST_PREFIX,
  parseAllowlist,
  parseImportBlock,
  renderEvidence,
  validateCases,
  validateImports,
  validateSource
} from '../m16-s09-decoupling.mjs'

function fixture(mutator) {
  const root = mkdtempSync(join(tmpdir(), 'm16-s09-'))
  for (const file of A_GROUP_FILES) {
    mkdirSync(join(root, file, '..'), { recursive: true })
    const body = readFileSync(join(repoRoot, file), 'utf8')
    writeFileSync(join(root, file), mutator(file, body))
  }
  mkdirSync(join(root, 'backend/cmd/server'), { recursive: true })
  writeFileSync(join(root, 'backend/cmd/server/services.go'), 'package server\n')
  mkdirSync(join(root, 'backend/internal/evaluation'), { recursive: true })
  writeFileSync(
    join(root, 'backend/internal/evaluation/m16_a_group_test.go'),
    readFileSync(join(repoRoot, 'backend/internal/evaluation/m16_a_group_test.go'), 'utf8')
  )
  return root
}

test('M16S09 退出码独占', () => assert.equal(EXIT_DECOUPLING, 188))
test('M16S09 用例行数固定', () => assert.equal(EVIDENCE_ROWS.length, 7))
test('M16S09 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
  assert.deepEqual(validateCases(repoRoot), [])
  assert.equal(SOURCE_GUARDS.length, 8)
  assert.equal(CASE_NAMES.length, 5)
  assert.equal(A_GROUP_FILES.length, 4)
})
test('M16S09 用例前缀统一', () => {
  assert.equal(TEST_PREFIX, 'TestM16AS09')
  assert.ok(RUN_PATTERN.startsWith('TestM16A'))
})
test('M16S09 渲染包含七行证据', () => {
  const text = renderEvidence({ exit: 0, passed: 5, failed: 0 }, { exit: 0, imports: ['context'], log: '' })
  assert.ok(text.includes('rows=7 guards=13 goPassed=5'))
  assert.ok(text.includes('go list imports=1 exit=0'))
  assert.equal((text.match(/m16-s09 /g) ?? []).length, 7)
})
test('M16S09 白名单可解析', () => {
  const body = readFileSync(join(repoRoot, 'backend/internal/evaluation/decoupling.go'), 'utf8')
  const allowlist = parseAllowlist(body)
  assert.ok(allowlist.includes('context'))
  assert.ok(allowlist.includes('math/rand'))
  const imports = parseImportBlock(body)
  assert.ok(imports.length > 0)
  for (const item of imports) assert.ok(allowlist.includes(item))
})
test('M16S09 越界 import 被点名', () => {
  const problems = validateImports({ exit: 0, imports: ['context', 'github.com/u-ai/backend/internal/knowledge'], log: '' })
  assert.ok(problems.some((item) => item.includes('internal/knowledge')))
  const serverProblems = validateImports({ exit: 0, imports: ['github.com/u-ai/backend/cmd/server'], log: '' })
  assert.ok(serverProblems.some((item) => item.includes('cmd/server')))
  const interactionProblems = validateImports({ exit: 0, imports: ['github.com/u-ai/backend/internal/interaction'], log: '' })
  assert.ok(interactionProblems.some((item) => item.includes('internal/interaction')))
})
test('M16S09 go list 失败被点名', () => {
  assert.ok(validateImports({ exit: 1, imports: [], log: 'boom' }).some((item) => item.includes('go list exit=1')))
})
test('M16S09 白名单缺项被点名', () => {
  const root = fixture((file, body) => (file.endsWith('decoupling.go') ? body.replace(',sort,', ',') : body))
  try {
    assert.ok(validateSource(root).some((item) => item.includes('sort')))
  } finally {
    rmSync(root, { recursive: true, force: true })
  }
})
test('M16S09 缺用例被点名', () => {
  const root = fixture((file, body) => body)
  try {
    const testPath = join(root, 'backend/internal/evaluation/m16_a_group_test.go')
    const stripped = readFileSync(testPath, 'utf8').replace('func TestM16AS09RejectsKnowledgeImport(t *testing.T) {', 'func TestM16AS09RejectsKnowledgeImportX(t *testing.T) {')
    writeFileSync(testPath, stripped)
    assert.ok(validateCases(root).some((item) => item.includes('TestM16AS09RejectsKnowledgeImport')))
  } finally {
    rmSync(root, { recursive: true, force: true })
  }
})
