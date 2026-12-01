import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_PROMOTION_ENTRY = 198
export const SOURCE_FILE = 'backend/internal/promotion/surface/entry.go'
export const TEST_FILE = 'backend/internal/promotion/surface/m17_c_group_test.go'
export const TEST_PATTERN = 'TestM17C06'
export const GO_PASSED = 7

export const EVIDENCE_ROWS = [
  'core mode parsed=true',
  'plugin mode parsed=true',
  'auto mode parsed=true',
  'version chars validated=true',
  'unknown input rejected without guessing=true',
  'cross scope auto confirmed=true',
  'entry mode semantics resolved=true'
]

export const SOURCE_GUARDS = [
  'func ParseTargetRequest(text string) (TargetRequest, error)',
  'func ResolveEntry(request TargetRequest, available []Target) (ResolvedEntry, error)',
  'EntryModeCore   EntryMode = "core"',
  'EntryModePlugin EntryMode = "plugin"',
  'EntryModeAuto   EntryMode = "auto"',
  'ResolvedModeCoreOnly   ResolvedMode = "core_only"',
  'ResolvedModePluginOnly ResolvedMode = "plugin_only"',
  'ResolvedModeAuto       ResolvedMode = "auto"',
  'core.ErrPromotionInput',
  'core.ErrPromotionUnconfirmed',
  'func validateVersionChars(version string) error',
  'func capabilityToken(token string) (string, bool)'
]

export const MODE_WORDS = ['core', 'plugin', '插件', 'auto', '自动']

export const FORBIDDEN_SOURCE = ['AutoMigrate', 'database/sql', 'net/http', 'os/exec', 'go func(', 'cmd/server', 'time.After(']

export function validateSource(root) {
  const problems = []
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  if (!body.startsWith('//go:build rsi_promote')) problems.push('自然语言入口必须放在 rsi_promote 构建标签内')
  for (const guard of SOURCE_GUARDS) {
    if (!body.includes(guard)) problems.push(`自然语言入口缺少守卫 ${guard}`)
  }
  for (const forbidden of FORBIDDEN_SOURCE) {
    if (body.includes(forbidden)) problems.push(`自然语言入口不得包含 ${forbidden}`)
  }
  for (const word of MODE_WORDS) {
    if (!body.includes(`"${word}"`)) problems.push(`闭集模式词 ${word} 未登记`)
  }
  if (body.includes('strings.Contains(text, "插件")')) problems.push('闭集匹配不得退化为子串猜测')
  const testBody = readFileSync(resolve(root, TEST_FILE), 'utf8')
  for (const name of ['TestM17C06ParseCoreMode', 'TestM17C06UnknownInputNeverGuessed', 'TestM17C06ResolveCrossScopeConfirm']) {
    if (!testBody.includes(name)) problems.push(`缺少用例 ${name}`)
  }
  const services = readFileSync(resolve(root, 'backend/cmd/server/services.go'), 'utf8')
  if (services.includes('promotion.') || services.includes('ParseTargetRequest')) problems.push('生产装配不得引用自然语言入口')
  return problems
}

export function runTests(root) {
  const result = spawnSync('go', ['test', '-tags', 'rsi_promote', './internal/promotion/surface', '-run', TEST_PATTERN, '-count=1', '-v'], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  return { exit: result.status === null ? 1 : result.status, passed: (log.match(/^--- PASS: /gm) ?? []).length, log }
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=promotion-entry rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length} goPassed=${tests.passed}`,
    `go test -tags rsi_promote ./internal/promotion/surface -run ${TEST_PATTERN} exit=${tests.exit} passed=${tests.passed}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m17-s06 ${row}`)
  return lines.join('\n') + '\n'
}

export function main(root = repoRoot) {
  const problems = validateSource(root)
  const tests = runTests(root)
  process.stdout.write(renderEvidence(tests))
  if (tests.exit !== 0) problems.push(`go test exit=${tests.exit}`)
  if (tests.passed !== EVIDENCE_ROWS.length) problems.push(`go passed=${tests.passed} want ${EVIDENCE_ROWS.length}`)
  if (problems.length > 0) {
    process.stdout.write(`${tests.log}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_PROMOTION_ENTRY)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
