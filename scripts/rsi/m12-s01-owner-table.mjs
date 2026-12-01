import { spawnSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_OWNER_TABLE = 135
export const TABLE_FILE = 'artifacts/rsi/m12-s01/owner-table.json'
export const SCOPE_FILE = 'backend/internal/devicemesh/coordination/service.go'
export const OWNERSHIP_FILE = 'backend/internal/devicemesh/coordination/ownership.go'
export const AUTHORITY_FILE = 'backend/internal/devicemesh/coordination/commit_authorities.go'

export const REQUIRED_SCOPE_FIELDS = [
  'SpaceID',
  'InitiatorDeviceID',
  'TargetDeviceID',
  'CoreID',
  'RoleID',
  'RoleOwnerID',
  'ResourceOwnerID',
  'RoleRevision',
  'ModeRevision',
  'PermissionRevision',
  'RequestID'
]

export const REQUIRED_ENTRIES = [
  ['Service', 'Begin'],
  ['Service', 'BeginWithResourceOwner'],
  ['Service', 'BeginWithOwners'],
  ['Service', 'Validate'],
  ['Service', 'ValidateCommitAuthorities'],
  ['Service', 'InitializeCoordinated'],
  ['Service', 'SelectRoleDomain'],
  ['Service', 'GrantAdministrator'],
  ['OwnershipStore', 'Apply'],
  ['OwnershipStore', 'List'],
  ['OwnershipStore', 'Get']
]

export const REQUIRED_COLUMNS = ['owner_id', 'kind', 'resource_id', 'role_id', 'revision']

export function sha256(text) {
  return createHash('sha256').update(text).digest('hex')
}

export function parseScope(source) {
  const body = String(source ?? '')
  const start = body.indexOf('type ExecutionScope struct {')
  if (start < 0) return []
  const end = body.indexOf('\n}', start)
  const block = body.slice(start, end)
  const fields = []
  for (const line of block.split('\n')) {
    const match = line.match(/^\s+([A-Z]\w+)\s+([\w\[\]\*\.]+)\s+`json:"([^",]+)/)
    if (match) fields.push({ name: match[1], type: match[2], json: match[3] })
  }
  return fields
}

export function parseEntries(sources) {
  const found = []
  for (const [file, body] of Object.entries(sources)) {
    const lines = body.split('\n')
    lines.forEach((line, index) => {
      const match = line.match(/^func \((s|o) \*(Service|OwnershipStore)\) (\w+)\(/)
      if (match) found.push({ receiver: match[2], name: match[3], file, line: index + 1 })
    })
  }
  return found
}

export function parseOwnershipColumns(source) {
  const match = String(source ?? '').match(/const ResourceSchema = `([\s\S]*?)`/)
  if (!match) return []
  return [...match[1].matchAll(/(\w+)\s+(TEXT|INTEGER|BLOB)/g)].map((row) => row[1])
}

export function buildTable(root) {
  const scopeSource = readFileSync(resolve(root, SCOPE_FILE), 'utf8')
  const ownershipSource = readFileSync(resolve(root, OWNERSHIP_FILE), 'utf8')
  const authoritySource = readFileSync(resolve(root, AUTHORITY_FILE), 'utf8')
  const entries = parseEntries({ [SCOPE_FILE]: scopeSource, [OWNERSHIP_FILE]: ownershipSource, [AUTHORITY_FILE]: authoritySource })
  return {
    schemaVersion: 1,
    stepId: 'M12-S01',
    generatedAt: new Date().toISOString(),
    sources: {
      [SCOPE_FILE]: sha256(scopeSource),
      [OWNERSHIP_FILE]: sha256(ownershipSource),
      [AUTHORITY_FILE]: sha256(authoritySource)
    },
    scopeFields: parseScope(scopeSource),
    ownershipColumns: parseOwnershipColumns(ownershipSource),
    entries,
    authority: {
      writes: ['OwnershipStore.Apply'],
      reads: ['OwnershipStore.List', 'OwnershipStore.Get'],
      scopeBuilders: ['Service.Begin', 'Service.BeginWithResourceOwner', 'Service.BeginWithOwners'],
      validators: ['Service.Validate', 'Service.ValidateCommitAuthorities']
    }
  }
}

export function validateTable(table, root) {
  const problems = []
  const scopeNames = new Set(table.scopeFields.map((field) => field.name))
  for (const field of REQUIRED_SCOPE_FIELDS) {
    if (!scopeNames.has(field)) problems.push(`ExecutionScope is missing ${field}`)
  }
  const columns = new Set(table.ownershipColumns)
  for (const column of REQUIRED_COLUMNS) {
    if (!columns.has(column)) problems.push(`ownership schema is missing ${column}`)
  }
  const entryKeys = new Set(table.entries.map((entry) => `${entry.receiver}.${entry.name}`))
  for (const [receiver, name] of REQUIRED_ENTRIES) {
    if (!entryKeys.has(`${receiver}.${name}`)) problems.push(`authority entry ${receiver}.${name} is missing`)
  }
  const current = buildTable(root)
  for (const file of Object.keys(table.sources)) {
    if (table.sources[file] !== current.sources[file]) problems.push(`source drift: ${file}`)
  }
  for (const field of current.scopeFields) {
    const pinned = table.scopeFields.find((item) => item.name === field.name)
    if (!pinned || pinned.json !== field.json || pinned.type !== field.type) problems.push(`scope field drift: ${field.name}`)
  }
  if (current.scopeFields.length !== table.scopeFields.length) problems.push('scope field count drifted')
  return problems
}

export function runGoTests(root) {
  const result = spawnSync(
    'go',
    ['test', './internal/devicemesh/coordination', '-run', 'TestOwnership|TestManagementFence|TestCurrentRemoteAuthority|TestCommitAuthorities', '-count=1'],
    { cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000 }
  )
  return { exit: result.status === null ? 1 : result.status, log: `${result.stdout ?? ''}${result.stderr ?? ''}` }
}

export function main(root = repoRoot) {
  const table = buildTable(root)
  const tablePath = resolve(root, TABLE_FILE)
  if (process.argv.includes('--update')) {
    mkdirSync(resolve(root, 'artifacts/rsi/m12-s01'), { recursive: true })
    writeFileSync(tablePath, `${JSON.stringify(table, null, 2)}\n`, 'utf8')
    process.stdout.write(`ownerTable=${TABLE_FILE} fields=${table.scopeFields.length} entries=${table.entries.length}\n`)
    process.exit(0)
  }
  if (!existsSync(tablePath)) {
    process.stdout.write(`PROBLEM owner table is missing: ${TABLE_FILE}\n`)
    process.exit(EXIT_OWNER_TABLE)
  }
  const pinned = JSON.parse(readFileSync(tablePath, 'utf8'))
  const problems = validateTable(pinned, root)
  const tests = runGoTests(root)
  if (tests.exit !== 0) problems.push(`go test exit=${tests.exit}`)
  process.stdout.write(
    [
      `invocation=devicemesh-owner-table rows=${REQUIRED_SCOPE_FIELDS.length + REQUIRED_COLUMNS.length + REQUIRED_ENTRIES.length} scopeFields=${pinned.scopeFields.length} entries=${pinned.entries.length}`,
      `sources: service=${pinned.sources[SCOPE_FILE]} ownership=${pinned.sources[OWNERSHIP_FILE]} authority=${pinned.sources[AUTHORITY_FILE]}`,
      `go test exit=${tests.exit}`
    ].join('\n') + '\n'
  )
  if (problems.length > 0) {
    process.stdout.write(`${tests.log}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_OWNER_TABLE)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
