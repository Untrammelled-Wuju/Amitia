import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_DOMAIN_EVALUATION = 192
export const SOURCE_FILE = 'backend/internal/evaluation/domain.go'
export const PRIMARY_PACKAGE = './internal/evaluation'
export const PRIMARY_PATTERN = 'TestM16CS13'
export const SECONDARY_PACKAGE = './internal/knowledge'
export const SECONDARY_PATTERN = 'TestM16C'
export const SECONDARY_PASSED = 5

export const EVIDENCE_ROWS = [
  'duplicate and unknown domain kind rejected=true',
  'two domains emit structurally consistent receipts=true',
  'aggregate report judgeable=true'
]

export const SOURCE_GUARDS = [
  'DomainKind',
  'DomainEvaluator',
  'DomainObservation',
  'DomainRegistry',
  'RegisterDomain',
  'EvaluateAllDomains',
  'DomainResult',
  'DomainReport',
  'KnownDomainKind'
]

export function validateSource(root) {
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  const problems = SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `领域评估缺少守卫 ${guard}`)
  if (!body.startsWith('//go:build rsi_bench')) problems.push('领域评估必须放在 rsi_bench 构建标签内')
  for (const kind of ['knowledge', 'capability', 'strategy']) {
    if (!body.includes(`"${kind}"`)) problems.push(`领域枚举缺少 ${kind}`)
  }
  if (body.includes('internal/knowledge')) problems.push('领域层不得依赖 knowledge 内部类型')
  if (body.includes('knowledge.')) problems.push('领域层不得引用 knowledge 包符号')
  if (!body.includes('NewEvaluatorReceipt(') || !body.includes('VerifyEvaluatorReceipt(')) problems.push('领域评估必须走收据管线')
  if (!body.includes('m16CGateFailures(')) problems.push('领域评估必须复用同一硬门禁判定')
  for (const marker of ['AutoMigrate', 'database/sql', 'net/http', 'os.WriteFile']) {
    if (body.includes(marker)) problems.push(`领域评估不得触碰持久化或网络 ${marker}`)
  }
  const services = readFileSync(resolve(root, 'backend/cmd/server/services.go'), 'utf8')
  if (services.includes('RegisterDomain') || services.includes('EvaluateAllDomains')) problems.push('生产装配不得引用 RegisterDomain/EvaluateAllDomains')
  return problems
}

function runGo(root, pkg, pattern) {
  const result = spawnSync('go', ['test', '-tags', 'rsi_bench', pkg, '-run', pattern, '-count=1', '-v'], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  return { exit: result.status === null ? 1 : result.status, passed: (log.match(/^--- PASS: /gm) ?? []).length, log }
}

export function runTests(root) {
  const primary = runGo(root, PRIMARY_PACKAGE, PRIMARY_PATTERN)
  const secondary = runGo(root, SECONDARY_PACKAGE, SECONDARY_PATTERN)
  return {
    primary,
    secondary,
    exit: primary.exit !== 0 ? primary.exit : secondary.exit,
    passed: primary.passed + secondary.passed,
    log: `${primary.log}${secondary.log}`
  }
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=domain-evaluation rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length} goPassed=${tests.passed}`,
    `go test -tags rsi_bench ${PRIMARY_PACKAGE} -run ${PRIMARY_PATTERN} exit=${tests.primary.exit} passed=${tests.primary.passed}`,
    `go test -tags rsi_bench ${SECONDARY_PACKAGE} -run ${SECONDARY_PATTERN} exit=${tests.secondary.exit} passed=${tests.secondary.passed}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m16-s13 ${row}`)
  return lines.join('\n') + '\n'
}

export function main(root = repoRoot) {
  const problems = validateSource(root)
  const tests = runTests(root)
  process.stdout.write(renderEvidence(tests))
  if (tests.primary.exit !== 0) problems.push(`evaluation go test exit=${tests.primary.exit}`)
  if (tests.secondary.exit !== 0) problems.push(`knowledge go test exit=${tests.secondary.exit}`)
  if (tests.primary.passed !== EVIDENCE_ROWS.length) problems.push(`evaluation passed=${tests.primary.passed} want ${EVIDENCE_ROWS.length}`)
  if (tests.secondary.passed !== SECONDARY_PASSED) problems.push(`knowledge passed=${tests.secondary.passed} want ${SECONDARY_PASSED}`)
  if (tests.passed !== EVIDENCE_ROWS.length + SECONDARY_PASSED) problems.push(`累计 passed=${tests.passed} want ${EVIDENCE_ROWS.length + SECONDARY_PASSED}`)
  if (problems.length > 0) {
    process.stdout.write(`${tests.log}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_DOMAIN_EVALUATION)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
