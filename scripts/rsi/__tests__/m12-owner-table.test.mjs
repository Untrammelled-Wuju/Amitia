import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  EXIT_OWNER_TABLE, REQUIRED_COLUMNS, REQUIRED_ENTRIES, REQUIRED_SCOPE_FIELDS,
  parseEntries, parseOwnershipColumns, parseScope, validateTable
} from '../m12-s01-owner-table.mjs'

const SCOPE = `type ExecutionScope struct {
\tSpaceID string \`json:"spaceId"\`
\tCoreID string \`json:"coreId"\`
\tRoleRevision int64 \`json:"roleRevision,omitempty"\`
}
`
const OWNERSHIP = 'const ResourceSchema = `CREATE TABLE kernel_device_owned_resources (owner_id TEXT NOT NULL, kind TEXT NOT NULL, resource_id TEXT NOT NULL, role_id TEXT NOT NULL, revision INTEGER NOT NULL)`'

test('S01 退出码独占', () => assert.equal(EXIT_OWNER_TABLE, 135))
test('S01 要求清单非空', () => {
  assert.ok(REQUIRED_SCOPE_FIELDS.includes('CoreID'))
  assert.ok(REQUIRED_SCOPE_FIELDS.includes('RoleRevision'))
  assert.ok(REQUIRED_COLUMNS.includes('owner_id'))
  assert.ok(REQUIRED_ENTRIES.some(([receiver, name]) => receiver === 'OwnershipStore' && name === 'Apply'))
})
test('S01 ExecutionScope 解析', () => {
  assert.deepEqual(parseScope(SCOPE), [
    { name: 'SpaceID', type: 'string', json: 'spaceId' },
    { name: 'CoreID', type: 'string', json: 'coreId' },
    { name: 'RoleRevision', type: 'int64', json: 'roleRevision' }
  ])
})
test('S01 所有权列解析', () => {
  assert.deepEqual(parseOwnershipColumns(OWNERSHIP), ['owner_id', 'kind', 'resource_id', 'role_id', 'revision'])
})
test('S01 入口解析', () => {
  const entries = parseEntries({ 'a.go': 'func (s *Service) Begin(' , 'b.go': 'func (s *OwnershipStore) Apply(' })
  assert.deepEqual(entries.map((entry) => `${entry.receiver}.${entry.name}`), ['Service.Begin', 'OwnershipStore.Apply'])
})
test('S01 缺字段即报', () => {
  const table = {
    sources: {}, scopeFields: [{ name: 'SpaceID', type: 'string', json: 'spaceId' }],
    ownershipColumns: ['owner_id'], entries: []
  }
  const problems = validateTable(table, process.cwd())
  assert.ok(problems.some((problem) => problem.includes('CoreID')))
  assert.ok(problems.some((problem) => problem.includes('kind')))
  assert.ok(problems.some((problem) => problem.includes('Service.Begin')))
})
