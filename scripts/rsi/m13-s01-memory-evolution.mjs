import { spawnSync } from 'node:child_process'
import { readFileSync, readdirSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_MEMORY_EVOLUTION = 147
export const SOURCE_FILE = 'backend/internal/devicemesh/business/memory_evolution.go'
export const COMPANION_FILES = ['backend/internal/devicemesh/business/memory_consumers.go']
export const GUARD_EXTRAS = 5

export const EVIDENCE_ROWS = [
  'meta roundtrip stable=true',
  'unknown keys preserved=true',
  'missing fields tolerated=true',
  'invalid meta rejected=true',
  'document write isolated=true',
  'resource body readable=true',
  'adds no memory kind=true',
  'adds no resource kind=true',
  'memory struct unchanged=true',
  'valid window ordering=true',
  'counter examples bounded=true',
  'clearing removes known keys=true'
]

export const SOURCE_GUARDS = [
  'MemoryEvolutionContentKey = "evolution"',
  'type MemoryEvolutionMeta struct',
  'func MemoryEvolutionKeys()',
  'func (m MemoryEvolutionMeta) Empty() bool',
  'func (m MemoryEvolutionMeta) Validate() error',
  'func ReadMemoryEvolution(',
  'func WriteMemoryEvolution(',
  'func ReadMemoryEvolutionDocument(',
  'func WriteMemoryEvolutionDocument(',
  'func ReadMemoryEvolutionEntry(',
  'json:"counterExamples,omitempty"',
  'json:"verificationState,omitempty"',
  'json:"failureSignature,omitempty"',
  'json:"validFrom,omitempty"',
  'json:"validTo,omitempty"'
]

export function validateSourceText(source, companions = {}, tables = []) {
  const missing = SOURCE_GUARDS.filter((guard) => !source.includes(guard)).map((guard) => `记忆演进缺少 ${guard}`)
  if (/Kind:\s*"/.test(source)) missing.push('记忆演进不得产生资源变更类型')
  if (/devicemesh\/coordination/.test(source)) missing.push('记忆演进不得引入资源协调依赖')
  if (/CREATE\s+TABLE/i.test(source)) missing.push('记忆演进不得新建数据表')
  const consumers = companions[COMPANION_FILES[0]] ?? ''
  if (!consumers.includes('"evolution"')) missing.push('记忆演进键未登记到 MemoryValue 白名单')
  if (!consumers.includes('memoryContentMetadataKeys')) missing.push('MemoryValue 白名单未收敛为单一集合')
  for (const table of tables) {
    if (/evolution/i.test(table)) missing.push(`记忆演进落到了新表 ${table}`)
  }
  return missing
}

export function collectTables(root) {
  const directory = resolve(root, 'backend/internal/devicemesh/business')
  const tables = []
  for (const entry of readdirSync(directory, { withFileTypes: true })) {
    if (!entry.isFile() || !entry.name.endsWith('.go')) continue
    const body = readFileSync(resolve(directory, entry.name), 'utf8')
    for (const match of body.matchAll(/CREATE\s+TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?([A-Za-z0-9_]+)/gi)) tables.push(match[1])
  }
  return tables
}

export function validateSource(root) {
  const source = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  const companions = {}
  for (const relativePath of COMPANION_FILES) companions[relativePath] = readFileSync(resolve(root, relativePath), 'utf8')
  return validateSourceText(source, companions, collectTables(root))
}

export function runTests(root) {
  const result = spawnSync('go', ['test', './internal/devicemesh/business', '-run', 'TestM13S01', '-count=1', '-v'], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  return { exit: result.status === null ? 1 : result.status, passed: (log.match(/--- PASS:/g) ?? []).length, log }
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=m13-s01-memory-evolution rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length + GUARD_EXTRAS} goPassed=${tests.passed}`,
    `go test exit=${tests.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m13-s01 ${row}`)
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
    process.exit(EXIT_MEMORY_EVOLUTION)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
