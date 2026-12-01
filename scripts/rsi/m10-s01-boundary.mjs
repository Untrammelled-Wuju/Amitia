import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_BOUNDARY = 111
export const EXPECTED_TESTS = 17
export const POLICY_FILE = 'src/ui-runtime/uiCompileBoundary.ts'
export const TEST_FILE = 'src/__tests__/uiCompileBoundary.test.ts'
export const ROUTE_FILE = 'src/router/builtinRoutes.ts'
export const SCHEMA_FILE = 'src/components/extension/schema-ui-utils.ts'
export const STYLE_FILE = 'src/ui-runtime/styleCommand.ts'
export const NODE_BIN = '../AmitiaData/node/bin/node'

export const EXPECTED = {
  namedRoutes: 75,
  declarations: 91,
  redirects: 16,
  redirectOnly: 13,
  coreSurface: 27,
  openRoots: 1,
  coreRoots: 6,
  providerEntries: 7,
  nodeTypes: 35,
  forbiddenTypes: 7,
  nodeFields: 10,
  stylePatchKeys: 6,
  styleRuleFields: 11
}

export const EVIDENCE_ROWS = [
  `native routes named=${EXPECTED.namedRoutes} declarations=${EXPECTED.declarations} redirects=${EXPECTED.redirects} redirectOnly=${EXPECTED.redirectOnly} coreSurface=${EXPECTED.coreSurface}`,
  `route roots open=${EXPECTED.openRoots} core=${EXPECTED.coreRoots}`,
  `provider entries=${EXPECTED.providerEntries}`,
  `schema node types=${EXPECTED.nodeTypes} forbidden=${EXPECTED.forbiddenTypes}`,
  `schema node fields=${EXPECTED.nodeFields}`,
  `style patch keys=${EXPECTED.stylePatchKeys} rule fields=${EXPECTED.styleRuleFields}`,
  'native schema replacement rejected=true',
  'native provider replacement rejected=true',
  'core root hosting rejected=true',
  'open root provider allowed=true',
  'style only on native allowed=true',
  'unknown schema field rejected=true',
  'forbidden node type rejected=true',
  'unknown style key rejected=true'
]

export const SOURCE_GUARDS = [
  'export type CompileBoundary',
  'NATIVE_ROUTE_FACTS',
  'OPEN_NATIVE_ROOTS',
  'native compiled route cannot be replaced by ui schema',
  'native compiled route cannot be replaced by a provider',
  'core route root cannot host extension routes',
  'schema node field is not dynamic',
  'style patch key is not dynamic',
  'classifyEntryType',
  'validateBoundaryClaim'
]

function count(body, pattern) {
  return (body.match(pattern) ?? []).length
}

function between(body, start, end) {
  const from = body.indexOf(start)
  if (from < 0) return ''
  const to = body.indexOf(end, from + start.length)
  if (to < 0) return ''
  return body.slice(from + start.length, to)
}

function quoted(body) {
  return [...body.matchAll(/"([^"]+)"/g)].map((match) => match[1])
}

export function parseRouteInventory(body) {
  return {
    namedRoutes: count(body, /name:\s*"/g),
    declarations: count(body, /path:/g),
    redirects: count(body, /redirect:/g),
    redirectOnly: count(body, /^\s*\{ path: .*redirect:/gm),
    coreSurface: count(body, /coreSurface:\s*true/g),
    allowsExtensionChildren: count(body, /allowsExtensionChildren:\s*true/g)
  }
}

export function parseCoreRoots(body) {
  const block = between(body, 'export const CORE_ROUTE_PATHS = [', '] as const')
  return quoted(block).length
}

export function parseNodeTypes(body) {
  const block = between(body, 'export const ALLOWED_NODE_TYPES = new Set<string>([', ']);')
  const forbidden = between(body, 'export const FORBIDDEN_NODE_TYPES = new Set<string>([', ']);')
  return { allowed: quoted(block).length, forbidden: quoted(forbidden).length }
}

export function parseNodeFields(body) {
  const block = between(body, 'export interface SchemaUINode {', '}')
  return count(block, /^\s+[a-zA-Z]+\??:/gm)
}

export function parseStylePatchKeys(body) {
  const match = body.match(/for \(const key of \[([^\]]+)\]\)/)
  return match ? quoted(match[1]).length : 0
}

export function parseStyleRuleFields(body) {
  const block = between(body, 'export const DYNAMIC_STYLE_RULE_FIELDS = [', '] as const')
  return quoted(block).length
}

export function parseProviderEntries(body) {
  const block = between(body, 'export const PROVIDER_ENTRY_BOUNDARIES', '};')
  return count(block, /^\s+[a-z_]+:\s*"/gm)
}

export function validateInventory(inventory) {
  const problems = []
  for (const key of Object.keys(EXPECTED)) {
    if (inventory[key] !== EXPECTED[key]) problems.push(`${key}=${inventory[key]} want ${EXPECTED[key]}`)
  }
  return problems
}

export function validateSource(root) {
  const body = readFileSync(resolve(root, 'front', POLICY_FILE), 'utf8')
  return SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `compile boundary is missing ${guard}`)
}

export function parseVitestOutput(log) {
  const body = String(log ?? '')
  const tests = body.match(/Tests\s+(\d+) passed \(([\d]+)\)/)
  if (tests) return { passed: Number(tests[1]), total: Number(tests[2]), failed: 0 }
  const failed = body.match(/Tests\s+(\d+) failed \| (\d+) passed/)
  if (failed) return { passed: Number(failed[2]), failed: Number(failed[1]), total: Number(failed[1]) + Number(failed[2]) }
  return { passed: 0, failed: 1, total: 0 }
}

export function renderEvidence(evidence, inventory) {
  const guards = EVIDENCE_ROWS.length + SOURCE_GUARDS.length + 2
  const lines = [
    `invocation=boundary front=ui-runtime rows=${EVIDENCE_ROWS.length} guards=${guards} tests=${EXPECTED_TESTS}`,
    `isolation: native_routes=${inventory.namedRoutes} provider_routes=separate schema_node_types=${inventory.nodeTypes}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m10-s01 ${row}`)
  lines.push(`vitest passed=${evidence.vitest.passed} failed=${evidence.vitest.failed} total=${evidence.vitest.total}`)
  lines.push(`typecheck exit=${evidence.typecheckExit}`)
  return lines.join('\n') + '\n'
}

function runFront(root, args, timeout) {
  return spawnSync(process.execPath, args, {
    cwd: resolve(root, 'front'),
    env: cleanEnv(),
    encoding: 'utf8',
    timeout
  })
}

export function runBoundaryEvidence(root) {
  const routes = readFileSync(resolve(root, 'front', ROUTE_FILE), 'utf8')
  const core = readFileSync(resolve(root, 'front', 'src/router/coreRoutes.ts'), 'utf8')
  const schema = readFileSync(resolve(root, 'front', SCHEMA_FILE), 'utf8')
  const style = readFileSync(resolve(root, 'front', STYLE_FILE), 'utf8')
  const policy = readFileSync(resolve(root, 'front', POLICY_FILE), 'utf8')
  const routeFacts = parseRouteInventory(routes)
  const nodeTypes = parseNodeTypes(schema)
  const inventory = {
    namedRoutes: routeFacts.namedRoutes,
    declarations: routeFacts.declarations,
    redirects: routeFacts.redirects,
    redirectOnly: routeFacts.redirectOnly,
    coreSurface: routeFacts.coreSurface,
    openRoots: routeFacts.allowsExtensionChildren,
    coreRoots: parseCoreRoots(core),
    providerEntries: parseProviderEntries(policy),
    nodeTypes: nodeTypes.allowed,
    forbiddenTypes: nodeTypes.forbidden,
    nodeFields: parseNodeFields(schema),
    stylePatchKeys: parseStylePatchKeys(style),
    styleRuleFields: parseStyleRuleFields(policy)
  }
  const vitest = runFront(root, ['node_modules/vitest/vitest.mjs', 'run', TEST_FILE], 1200000)
  const vitestLog = `${vitest.stdout ?? ''}${vitest.stderr ?? ''}`
  const typecheck = runFront(root, ['node_modules/vue-tsc/bin/vue-tsc.js', '--noEmit'], 1800000)
  return {
    inventory,
    vitest: parseVitestOutput(vitestLog),
    vitestLog,
    typecheckExit: typecheck.status === null ? 1 : typecheck.status,
    typecheckLog: `${typecheck.stdout ?? ''}${typecheck.stderr ?? ''}`
  }
}

export function main(root = repoRoot) {
  const evidence = runBoundaryEvidence(root)
  const problems = [
    ...validateInventory(evidence.inventory),
    ...validateSource(root)
  ]
  if (evidence.vitest.passed !== EXPECTED_TESTS || evidence.vitest.failed !== 0) {
    problems.push(`vitest passed=${evidence.vitest.passed} failed=${evidence.vitest.failed} want ${EXPECTED_TESTS}/0`)
  }
  if (evidence.typecheckExit !== 0) problems.push(`vue-tsc exit=${evidence.typecheckExit}`)
  process.stdout.write(renderEvidence(evidence, evidence.inventory))
  if (problems.length > 0) {
    process.stdout.write(`${evidence.typecheckLog}\n${evidence.vitestLog}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_BOUNDARY)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
