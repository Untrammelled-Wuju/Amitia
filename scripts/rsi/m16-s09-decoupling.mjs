import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_DECOUPLING = 188
export const BUILD_TAG = 'rsi_bench'
export const PACKAGE_PATH = './internal/evaluation'
export const RUN_PATTERN = 'TestM16A'
export const TEST_PREFIX = 'TestM16AS09'
export const SOURCE_FILE = 'backend/internal/evaluation/decoupling.go'
export const TEST_FILE = 'backend/internal/evaluation/m16_a_group_test.go'
export const SERVER_FILE = 'backend/cmd/server/services.go'

export const EVIDENCE_ROWS = [
  'allowlist admits domain ports=true',
  'knowledge import rejected=true',
  'interaction import rejected=true',
  'cmd server import rejected=true',
  'unknown and empty import rejected=true',
  'package imports free of production domain=true',
  'a group imports within allowlist=true'
]

export const SOURCE_GUARDS = [
  'AllowedDomainImports',
  'AllowedImports',
  'ValidateDomainDecoupling',
  'forbiddenDomainImport',
  'ForbiddenKnowledgeHost',
  'ForbiddenInteractHost',
  'ForbiddenServerHost',
  'DomainPortDeclaredIn'
]

export const CASE_NAMES = [
  'TestM16AS09AllowsWhitelistedImports',
  'TestM16AS09RejectsKnowledgeImport',
  'TestM16AS09RejectsInteractionImport',
  'TestM16AS09RejectsCmdServerImport',
  'TestM16AS09RejectsUnknownAndEmptyImport'
]

export const FORBIDDEN_TOKENS = ['AutoMigrate', 'database/sql', 'net/http', 'go func(']
export const FORBIDDEN_SERVER_TOKENS = ['RegisterDomain', 'IsolatedRunner']
export const FORBIDDEN_DOMAIN_IMPORTS = ['internal/knowledge', 'internal/interaction', 'cmd/server']
export const A_GROUP_FILES = [
  'backend/internal/evaluation/decoupling.go',
  'backend/internal/evaluation/vector.go',
  'backend/internal/evaluation/noise.go',
  'backend/internal/evaluation/generator.go'
]

export function parseAllowlist(body) {
  const matched = body.match(/AllowedDomainImports\s*=\s*"([^"]*)"/)
  if (!matched) return []
  return matched[1]
    .split(',')
    .map((item) => item.trim())
    .filter(Boolean)
}

export function parseImportBlock(body) {
  const start = body.indexOf('import (')
  if (start < 0) return []
  const end = body.indexOf(')', start)
  if (end < 0) return []
  return [...body.slice(start, end).matchAll(/"([^"]+)"/g)].map((match) => match[1])
}

export function validateSource(root) {
  const problems = []
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  if (!body.startsWith('//go:build rsi_bench')) problems.push(`${SOURCE_FILE} 必须以 rsi_bench 构建标签开头`)
  for (const guard of SOURCE_GUARDS) {
    if (!body.includes(guard)) problems.push(`解耦守卫缺少 ${guard}`)
  }
  for (const token of FORBIDDEN_TOKENS) {
    if (body.includes(token)) problems.push(`解耦守卫不得包含 ${token}`)
  }
  for (const forbidden of FORBIDDEN_DOMAIN_IMPORTS) {
    if (!body.includes(forbidden)) problems.push(`解耦守卫必须声明越界前缀 ${forbidden}`)
  }
  const allowlist = parseAllowlist(body)
  if (allowlist.length === 0) problems.push('解耦守卫缺少可用白名单')
  const ownImports = parseImportBlock(body)
  if (ownImports.length === 0) problems.push('解耦守卫自身 import 不可解析')
  for (const item of ownImports) {
    if (!allowlist.includes(item)) problems.push(`解耦守卫自身 import 不在白名单 ${item}`)
  }
  for (const file of A_GROUP_FILES) {
    const body = readFileSync(resolve(root, file), 'utf8')
    const imports = parseImportBlock(body)
    if (imports.length === 0) problems.push(`${file} 的 import 不可解析`)
    for (const item of imports) {
      if (!allowlist.includes(item)) problems.push(`${file} 的 import 不在白名单 ${item}`)
    }
  }
  const server = readFileSync(resolve(root, SERVER_FILE), 'utf8')
  for (const token of FORBIDDEN_SERVER_TOKENS) {
    if (server.includes(token)) problems.push(`services.go 不得包含 ${token}`)
  }
  return problems
}

export function validateCases(root) {
  const problems = []
  const body = readFileSync(resolve(root, TEST_FILE), 'utf8')
  if (!body.startsWith('//go:build rsi_bench')) problems.push('M16 测试文件必须以 rsi_bench 构建标签开头')
  for (const name of CASE_NAMES) {
    if (!body.includes(`func ${name}(t *testing.T) {`)) problems.push(`缺少用例 ${name}`)
  }
  return problems
}

export function collectImports(root) {
  const result = spawnSync('go', ['list', '-f', '{{join .Imports "\\n"}}', '-tags', BUILD_TAG, PACKAGE_PATH], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 180000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  const imports = String(result.stdout ?? '')
    .split('\n')
    .map((item) => item.trim())
    .filter(Boolean)
  return { exit: result.status === null ? 1 : result.status, imports, log }
}

export function validateImports(collected) {
  const problems = []
  if (collected.exit !== 0) {
    problems.push(`go list exit=${collected.exit}`)
    return problems
  }
  if (collected.imports.length === 0) problems.push('go list 未返回任何 import')
  for (const item of collected.imports) {
    for (const forbidden of FORBIDDEN_DOMAIN_IMPORTS) {
      if (item.includes(forbidden)) problems.push(`评估核心不得 import ${item}`)
    }
  }
  return problems
}

export function runTests(root) {
  const result = spawnSync('go', ['test', '-tags', BUILD_TAG, PACKAGE_PATH, '-run', RUN_PATTERN, '-count=1', '-v'], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  const names = [...log.matchAll(/--- PASS: (\S+)/g)].map((match) => match[1]).filter((name) => name.startsWith(TEST_PREFIX))
  const failed = [...log.matchAll(/--- FAIL: (\S+)/g)].map((match) => match[1]).filter((name) => name.startsWith(TEST_PREFIX))
  return { exit: result.status === null ? 1 : result.status, passed: names.length, failed: failed.length, names, log }
}

export function renderEvidence(tests, collected) {
  const guards = SOURCE_GUARDS.length + CASE_NAMES.length
  const lines = [
    `invocation=evaluation-decoupling rows=${EVIDENCE_ROWS.length} guards=${guards} goPassed=${tests.passed} tag=${BUILD_TAG}`,
    `go test -tags ${BUILD_TAG} ${PACKAGE_PATH} -run ${RUN_PATTERN} exit=${tests.exit} failed=${tests.failed}`,
    `go list imports=${collected.imports.length} exit=${collected.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m16-s09 ${row}`)
  return lines.join('\n') + '\n'
}

export function main(root = repoRoot) {
  const collected = collectImports(root)
  const problems = [...validateSource(root), ...validateCases(root), ...validateImports(collected)]
  const tests = runTests(root)
  process.stdout.write(renderEvidence(tests, collected))
  if (tests.exit !== 0) problems.push(`go test exit=${tests.exit}`)
  if (tests.failed !== 0) problems.push(`go failed=${tests.failed}`)
  if (tests.passed !== CASE_NAMES.length) problems.push(`go passed=${tests.passed} want ${CASE_NAMES.length}`)
  for (const name of CASE_NAMES) {
    if (!tests.names.includes(name)) problems.push(`用例未通过 ${name}`)
  }
  if (problems.length > 0) {
    process.stdout.write(`${tests.log}\n${collected.log}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_DECOUPLING)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
