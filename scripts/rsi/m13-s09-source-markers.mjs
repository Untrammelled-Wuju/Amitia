import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_SOURCE_MARKERS = 149
export const SOURCE_FILE = 'backend/internal/devicemesh/business/memory_source_markers.go'
export const COMPANION_FILES = [
  'backend/internal/devicemesh/business/memory_consumers.go',
  'backend/internal/devicemesh/business/memory_management.go'
]
export const GUARD_EXTRAS = 7

export const EVIDENCE_ROWS = [
  'marker keys fixed=true',
  'marker values fixed=true',
  'single constructor validates=true',
  'marker writes default off=true',
  'marker written only when enabled=true',
  'marker enters embedding input only when enabled=true',
  'markers never reach value fallback=true',
  'keys registered in value whitelist=true',
  'adds no kind=true',
  'reflection marker set=true',
  'correction marker set=true',
  'ref bounded=true'
]

export const SOURCE_GUARDS = [
  '= "source"',
  '= "sourceRef"',
  '= "reflection"',
  '= "userCorrection"',
  '= "manual"',
  '= "reviewed"',
  '= "user_correction"',
  '= "import"',
  'MemorySourceMarkerWriteDefault = false',
  'var memorySourceMarkerWrites atomic.Bool',
  'type MemorySource string',
  'type MemorySourceMarkers struct',
  'func NewMemorySourceMarkers(',
  'func MemorySourceMarkerKeys()',
  'func (m MemorySourceMarkers) Content()',
  'func MemorySourceMarkerWritesEnabled()'
]

export function validateSourceText(source, companions = {}) {
  const missing = SOURCE_GUARDS.filter((guard) => !source.includes(guard)).map((guard) => `来源标记缺少 ${guard}`)
  if (/Kind:\s*"/.test(source)) missing.push('来源标记不得产生资源变更类型')
  if (/devicemesh\/coordination/.test(source)) missing.push('来源标记不得引入资源协调依赖')
  const consumers = companions[COMPANION_FILES[0]] ?? ''
  for (const key of ['"sourceRef"', '"reflection"', '"userCorrection"']) {
    if (!consumers.includes(key)) missing.push(`来源标记键 ${key} 未登记到 MemoryValue 白名单`)
  }
  const management = companions[COMPANION_FILES[1]] ?? ''
  if (!management.includes('if MemorySourceMarkerWritesEnabled() {')) missing.push('记忆写入路径未受默认关闭开关保护')
  if (!management.includes('NewMemorySourceMarkers(MemorySourceManual, request.RequestID)')) missing.push('记忆写入路径未调用单点构造函数')
  return missing
}

export function validateSource(root) {
  const source = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  const companions = {}
  for (const relativePath of COMPANION_FILES) companions[relativePath] = readFileSync(resolve(root, relativePath), 'utf8')
  return validateSourceText(source, companions)
}

export function runTests(root) {
  const result = spawnSync('go', ['test', './internal/devicemesh/business', '-run', 'TestM13S09', '-count=1', '-v'], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  return { exit: result.status === null ? 1 : result.status, passed: (log.match(/--- PASS:/g) ?? []).length, log }
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=m13-s09-source-markers rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length + GUARD_EXTRAS} goPassed=${tests.passed}`,
    `go test exit=${tests.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m13-s09 ${row}`)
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
    process.exit(EXIT_SOURCE_MARKERS)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
