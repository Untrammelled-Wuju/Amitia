import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_PROMOTION_EVIDENCE = 201
export const SOURCE_FILE = 'backend/internal/promotion/surface/evidence.go'
export const TEST_FILE = 'backend/internal/promotion/surface/m17_c_group_test.go'
export const TEST_PATTERN = 'TestM17C09'
export const GO_PASSED = 7

export const EVIDENCE_ROWS = [
  'role collision rejected=true',
  'seal digest deterministic=true',
  'unsealed evidence rejected=true',
  'approval required=true',
  'approval bound to evidence digest=true',
  'self approval rejected=true',
  'independent roles authorize publish=true'
]

export const SOURCE_GUARDS = [
  'var ErrRoleCollision = errors.New("提交主体与发布主体不得兼任")',
  'type Submitter struct',
  'type Publisher struct',
  'type RoleBinding struct',
  'type SealedEvidence struct',
  'type Approval struct',
  'type PublishAuthorization struct',
  'func BindRoles(submitter Submitter, publisher Publisher) (RoleBinding, error)',
  'func SealEvidence(receipts []Receipt) (SealedEvidence, error)',
  'func AuthorizePublish(sealed SealedEvidence, publisher Publisher, approvals []Approval) (PublishAuthorization, error)',
  'core.ErrPromotionNoApproval',
  'core.ErrPromotionSelfApproval',
  'core.ErrPromotionEvidence',
  'core.PromotionDigest(core.PrefixEvidence'
]

export const FORBIDDEN_SOURCE = ['AutoMigrate', 'database/sql', 'net/http', 'os/exec', 'go func(', 'cmd/server', 'time.After(']

export function validateSource(root) {
  const problems = []
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  if (!body.startsWith('//go:build rsi_promote')) problems.push('证据与授权必须放在 rsi_promote 构建标签内')
  for (const guard of SOURCE_GUARDS) {
    if (!body.includes(guard)) problems.push(`证据与授权缺少守卫 ${guard}`)
  }
  for (const forbidden of FORBIDDEN_SOURCE) {
    if (body.includes(forbidden)) problems.push(`证据与授权不得包含 ${forbidden}`)
  }
  const submitterBlock = body.indexOf('type Submitter struct')
  const publisherBlock = body.indexOf('type Publisher struct')
  if (submitterBlock < 0 || publisherBlock < 0) problems.push('提交与发布必须是两个独立类型')
  if (!body.includes('strings.TrimSpace(sealed.Submitter.ID) == strings.TrimSpace(publisher.Principal.ID)')) {
    problems.push('发布授权必须比对提交与发布主体')
  }
  const testBody = readFileSync(resolve(root, TEST_FILE), 'utf8')
  for (const name of ['TestM17C09RoleCollisionRejected', 'TestM17C09UnsealedEvidenceRejected', 'TestM17C09ApprovalRequired', 'TestM17C09HappyPathAuthorizesPublish']) {
    if (!testBody.includes(name)) problems.push(`缺少用例 ${name}`)
  }
  const services = readFileSync(resolve(root, 'backend/cmd/server/services.go'), 'utf8')
  if (services.includes('promotion.') || services.includes('AuthorizePublish')) problems.push('生产装配不得引用发布授权')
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
    `invocation=promotion-evidence rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length} goPassed=${tests.passed}`,
    `go test -tags rsi_promote ./internal/promotion/surface -run ${TEST_PATTERN} exit=${tests.exit} passed=${tests.passed}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m17-s09 ${row}`)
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
    process.exit(EXIT_PROMOTION_EVIDENCE)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
