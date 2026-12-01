import { test } from 'node:test'
import assert from 'node:assert/strict'
import { EVIDENCE_ROWS, EXIT_CONTRACT_E2E, LAYERS, validateDevice, validateContract } from '../m12-s08-contract-e2e.mjs'
import { readFileSync } from 'node:fs'

const contract = JSON.parse(readFileSync('artifacts/rsi/m12-s08/contract.json', 'utf8'))

test('S08 退出码独占', () => assert.equal(EXIT_CONTRACT_E2E, 142))
test('S08 证据行固定', () => assert.equal(EVIDENCE_ROWS.length, 12))
test('S08 契约覆盖七层', () => assert.equal(LAYERS.length, 7))
test('S08 契约与源码一致', () => assert.deepEqual(validateContract(contract, process.cwd()), []))
test('S08 缺 token 即报', () => {
  const copy = structuredClone(contract)
  copy.layers[0].tokens = copy.layers[0].tokens.filter((token) => token !== 'StateVerified')
  assert.ok(validateContract(copy, process.cwd()).some((problem) => problem.includes('StateVerified')))
})
test('S08 设备收据缺失即报', () => {
  const problems = validateDevice({ debugPackage: { install: 'failed' }, runtime: {}, releaseApp: {} })
  assert.ok(problems.length >= 3)
})
