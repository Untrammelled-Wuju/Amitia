import test from 'node:test'
import assert from 'node:assert/strict'
import { parseDoc } from '../doc-ledger-audit.mjs'

test('unscoped or unrelated status cannot change every card', () => {
  const result = parseDoc(`
#### P00-01 baseline
#### P00-02 entry
### 工作卡：P00-01
状态：已验收。
### 补充核验：without card identifiers
状态：进行中。
### Other heading
状态：阻塞。
### 工作卡复核：P00-02
状态：进行中。
`)
  assert.equal(result.latestByCard.get('P00-01'), '已验收')
  assert.equal(result.latestByCard.get('P00-02'), '进行中')
  assert.equal(result.history.get('P00-01').length, 1)
})
