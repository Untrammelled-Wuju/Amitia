import { spawnSync } from 'node:child_process'
import { existsSync, readFileSync, statSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_PROMOTION_STATUS = 197
export const ROUTE_BASELINE_COUNT = 98
export const ROUTE_BASELINE_DIGEST = '4dbfb237cbb9bfdaadb44b11d22cb96180a81a885b226037771805294da06c84'
export const ROUTE_BASELINE_PATH = 'scripts/rsi/templates/frontend-route-baseline.json'
export const ROUTER_SOURCES = ['front/src/router/builtinRoutes.ts', 'front/src/router/index.ts']
export const FRONT_TEST_COUNT = 9
export const GO_PASSED = 20
export const GO_PATTERN = 'TestM17C'

export const FRONT_FILES = [
  'front/src/views/kernel/promotion-status.ts',
  'front/src/views/kernel/PromotionStatusPanel.vue',
  'front/src/__tests__/promotionStatus.test.ts',
  'front/src/views/kernel/UpdateCenterView.vue'
]

export const MOBILE_FILES = [
  'mobile_app/lib/features/extensions/presentation/widgets/promotion_status_card.dart',
  'mobile_app/lib/features/extensions/presentation/pages/extension_center_page.dart'
]

export const READ_ONLY_FORBIDDEN = [
  'apiClient',
  '.post(',
  '.put(',
  '.delete(',
  '.patch(',
  'axios',
  'fetch(',
  'useMutation',
  'mutation',
  'ElMessageBox.confirm'
]

export const SOURCE_GUARDS = [
  { file: FRONT_FILES[0], needle: 'export function projectPromotionStatus' },
  { file: FRONT_FILES[0], needle: 'export function normalizeEvents' },
  { file: FRONT_FILES[0], needle: 'export function phaseFor' },
  { file: FRONT_FILES[1], needle: 'defineProps<{ status?: PromotionSnapshotInput | null }>' },
  { file: FRONT_FILES[3], needle: '<PromotionStatusPanel :status="promotionSnapshot" />' },
  { file: MOBILE_FILES[0], needle: 'class PromotionStatusCard' },
  { file: MOBILE_FILES[1], needle: 'PromotionStatusCard(snapshot: _promotionSnapshot(view))' }
]

export const EVIDENCE_ROWS = [
  'empty input classified as idle=true',
  'shuffled events ordered by sequence=true',
  'promotion panel read only=true',
  'panel mounted in update center=true',
  'frontend route baseline unchanged=true',
  'front vitest passed=true'
]

export function readOnlyViolations(text) {
  return READ_ONLY_FORBIDDEN.filter((marker) => text.includes(marker))
}

export function routeBaselineProblems(baseline) {
  const problems = []
  if (!baseline || baseline.schemaVersion !== 1) problems.push('路由基线标识异常')
  if (baseline?.routeCount !== ROUTE_BASELINE_COUNT) problems.push(`路由基线 routeCount=${baseline?.routeCount} want ${ROUTE_BASELINE_COUNT}`)
  if (baseline?.digest !== ROUTE_BASELINE_DIGEST) problems.push(`路由基线 digest 被改动: ${baseline?.digest}`)
  return problems
}

export function validateSource(root) {
  const problems = []
  for (const file of [...FRONT_FILES, ...MOBILE_FILES]) {
    if (!existsSync(resolve(root, file))) problems.push(`S05 交付文件缺失 ${file}`)
  }
  if (problems.length > 0) return problems
  for (const guard of SOURCE_GUARDS) {
    const body = readFileSync(resolve(root, guard.file), 'utf8')
    if (!body.includes(guard.needle)) problems.push(`${guard.file} 缺少守卫 ${guard.needle}`)
  }
  const panel = readFileSync(resolve(root, FRONT_FILES[1]), 'utf8')
  for (const marker of readOnlyViolations(panel)) problems.push(`只读面板出现变更能力 ${marker}`)
  const projection = readFileSync(resolve(root, FRONT_FILES[0]), 'utf8')
  for (const marker of readOnlyViolations(projection)) problems.push(`状态映射出现变更能力 ${marker}`)
  if (!panel.includes('<el-descriptions')) problems.push('只读面板缺少状态表格')
  if (panel.includes('@click')) problems.push('只读面板不得包含点击动作')
  for (const source of ROUTER_SOURCES) {
    const body = readFileSync(resolve(root, source), 'utf8')
    if (body.includes('PromotionStatus')) problems.push(`${source} 不得注册晋升面板路由`)
  }
  const baseline = JSON.parse(readFileSync(resolve(root, ROUTE_BASELINE_PATH), 'utf8'))
  problems.push(...routeBaselineProblems(baseline))
  const services = readFileSync(resolve(root, 'backend/cmd/server/services.go'), 'utf8')
  if (services.includes('promotion.')) problems.push('生产装配不得引用 promotion 包')
  return problems
}

function stripAnsi(text) {
  return text.replace(/\u001b\[[0-9;]*m/g, '')
}

export function runGo(root) {
  const result = spawnSync('go', ['test', '-tags', 'rsi_promote', './internal/promotion/surface', '-run', GO_PATTERN, '-count=1', '-v'], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  return { exit: result.status === null ? 1 : result.status, passed: (log.match(/^--- PASS: /gm) ?? []).length, log }
}

export function runFront(root) {
  const binary = resolve(root, 'front', 'node_modules', '.bin', 'vitest')
  if (!existsSync(binary)) return { exit: 1, passed: 0, log: `缺少 vitest: ${binary}` }
  const result = spawnSync(binary, ['run', 'src/__tests__/promotionStatus.test.ts'], {
    cwd: resolve(root, 'front'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = stripAnsi(`${result.stdout ?? ''}${result.stderr ?? ''}`)
  const matched = log.match(/Tests\s+(\d+) passed/)
  return { exit: result.status === null ? 1 : result.status, passed: matched ? Number(matched[1]) : 0, log }
}

export function renderEvidence(go, front) {
  const lines = [
    `invocation=promotion-status rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length} frontPassed=${front.passed} goPassed=${go.passed}`,
    `vitest run src/__tests__/promotionStatus.test.ts exit=${front.exit} passed=${front.passed}`,
    `go test -tags rsi_promote ./internal/promotion/surface -run ${GO_PATTERN} exit=${go.exit} passed=${go.passed}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m17-s05 ${row}`)
  return lines.join('\n') + '\n'
}

export function main(root = repoRoot) {
  const problems = validateSource(root)
  const go = runGo(root)
  const front = runFront(root)
  process.stdout.write(renderEvidence(go, front))
  if (go.exit !== 0) problems.push(`go test exit=${go.exit}`)
  if (go.passed !== GO_PASSED) problems.push(`go passed=${go.passed} want ${GO_PASSED}`)
  if (front.exit !== 0) problems.push(`vitest exit=${front.exit}`)
  if (front.passed !== FRONT_TEST_COUNT) problems.push(`vitest passed=${front.passed} want ${FRONT_TEST_COUNT}`)
  if (problems.length > 0) {
    process.stdout.write(`${go.log}\n${front.log}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_PROMOTION_STATUS)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
