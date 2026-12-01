import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_EVOLUTION_AUTHORIZATION = 177
export const SOURCE_FILE = 'backend/internal/interaction/evolution_authorization.go'
export const TEST_FILE = 'backend/internal/interaction/m15_s09_authorization_test.go'
export const TEST_PREFIX = 'TestM15AS09'
export const RUN_PATTERN = 'TestM15A'
export const FORBIDDEN_ASSEMBLY = ['PlanEvolutionTick', 'RunEvolutionLoop', 'DecideEvolutionBudgetStop']

export const EVIDENCE_ROWS = [
  'freeze requires non empty source revision and activator=true',
  'freeze idempotent and deterministic without clock=true',
  'revision change rejected with old to new message=true',
  'expired authorization rejected at boundary=true',
  'matching authorization accepted and tamper rejected=true',
  'freeze writes no persistence and copies input=true'
]

export const SOURCE_GUARDS = [
  'EvolutionAuthorization',
  'FrozenAuthorization',
  'func Freeze(authz EvolutionAuthorization)',
  'ValidateFrozenAuthorization',
  'evolutionAuthorizationDigest',
  'ErrEvolutionAuthz',
  'FrozenAt',
  'sha256.Sum256'
]

export function validateSource(root) {
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  const tests = readFileSync(resolve(root, TEST_FILE), 'utf8')
  const problems = SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `授权缺少守卫 ${guard}`)
  if (!body.includes('授权版本从 %s 变为 %s')) problems.push('版本变化必须给出旧→新文案')
  if (!body.includes('!frozen.ExpiresAt.IsZero() && !now.Before(frozen.ExpiresAt)')) problems.push('过期判定必须包含边界')
  if (!body.includes('expected != frozen.Digest')) problems.push('冻结凭据必须校验摘要')
  for (const marker of ['AutoMigrate', 'database/sql', 'os.WriteFile', 'os.Create', 'gorm.io', 'sqlx.']) {
    if (body.includes(marker)) problems.push(`授权冻结不得触碰持久化 ${marker}`)
  }
  if (body.includes('time.Now(')) problems.push('授权冻结不得读取系统时钟')
  const serverPath = resolve(root, 'backend/cmd/server/services.go')
  const server = readFileSync(serverPath, 'utf8')
  for (const symbol of FORBIDDEN_ASSEMBLY) {
    if (server.includes(symbol)) problems.push(`生产装配不得出现 ${symbol}`)
  }
  if (!tests.includes('TestM15AS09FreezeWithoutPersistence')) problems.push('无持久化用例缺失')
  if (!tests.includes('TestM15AS09ValidateRejectsExpired')) problems.push('过期拒绝用例缺失')
  if (!tests.includes('strings.Contains(message, "rev-1")')) problems.push('旧→新文案用例缺失')
  return problems
}

export function runTests(root) {
  const result = spawnSync(
    'go',
    ['test', '-tags', 'rsi_evolve', './internal/interaction', '-run', RUN_PATTERN, '-count=1', '-v'],
    { cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000 }
  )
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  const passed = (log.match(new RegExp(`^--- PASS: ${TEST_PREFIX}`, 'gm')) ?? []).length
  const failed = (log.match(new RegExp(`^--- FAIL: ${TEST_PREFIX}`, 'gm')) ?? []).length
  return { exit: result.status === null ? 1 : result.status, passed, failed, log }
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=evolution-authorization rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length} goPassed=${tests.passed}`,
    `go test -tags rsi_evolve -run ${RUN_PATTERN} exit=${tests.exit} prefix=${TEST_PREFIX}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m15-s09 ${row}`)
  return lines.join('\n') + '\n'
}

export function main(root = repoRoot) {
  const problems = validateSource(root)
  const tests = runTests(root)
  process.stdout.write(renderEvidence(tests))
  if (tests.exit !== 0) problems.push(`go test exit=${tests.exit}`)
  if (tests.passed !== EVIDENCE_ROWS.length) problems.push(`go passed=${tests.passed} want ${EVIDENCE_ROWS.length}`)
  if (tests.failed !== 0) problems.push(`go failed=${tests.failed}`)
  if (problems.length > 0) {
    process.stdout.write(`${tests.log}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_EVOLUTION_AUTHORIZATION)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
