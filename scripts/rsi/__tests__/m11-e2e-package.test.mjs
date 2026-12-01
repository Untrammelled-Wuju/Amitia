import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  EVIDENCE_ROWS,
  EXIT_E2E_PACKAGE,
  EXPECTED_CLOSED,
  EXPECTED_MODES,
  PINNED_RUNTIME,
  PINNED_SHA,
  PINNED_SIZE,
  SOURCE_GUARDS,
  parseFlutterOutput,
  renderEvidence,
  validatePackage
} from '../m11-s08-e2e-package.mjs'

const BUILD = {
  variant: 'profile',
  applicationId: 'com.amitia.amitia_app',
  apkSha256: PINNED_SHA,
  apkSizeBytes: PINNED_SIZE,
  runtimePackageSha256: PINNED_RUNTIME,
  runtimeBundled: false,
  dirtyFiles: 183
}
const EMULATOR = { blocked: true, adb: 'offline', boot: 'completed' }
const ACTUAL = { sha256: PINNED_SHA, size: PINNED_SIZE }

test('S08 退出码独占', () => assert.equal(EXIT_E2E_PACKAGE, 130))
test('S08 套件数固定', () => {
  assert.equal(EXPECTED_CLOSED, 20)
  assert.equal(EXPECTED_MODES, 75)
})
test('S08 包清单通过', () => assert.deepEqual(validatePackage(BUILD, EMULATOR, ACTUAL), []))
test('S08 篡改与缺失即报', () => {
  assert.ok(validatePackage({ ...BUILD, apkSha256: '0' }, EMULATOR, ACTUAL).some((problem) => problem.includes('apk sha')))
  assert.ok(validatePackage(BUILD, EMULATOR, { ...ACTUAL, size: 1 }).some((problem) => problem.includes('disk')))
  assert.ok(validatePackage({ ...BUILD, runtimePackageSha256: '0' }, EMULATOR, ACTUAL).some((problem) => problem.includes('runtime package')))
  assert.ok(validatePackage({ ...BUILD, runtimeBundled: true }, EMULATOR, ACTUAL).some((problem) => problem.includes('declared')))
  assert.ok(validatePackage({ ...BUILD, dirtyFiles: 0 }, EMULATOR, ACTUAL).some((problem) => problem.includes('dirty')))
  assert.ok(validatePackage(BUILD, { blocked: false }, ACTUAL).some((problem) => problem.includes('emulator')))
})
test('S08 Flutter 输出解析', () => {
  assert.deepEqual(parseFlutterOutput('00:01 +20: All tests passed!'), { passed: 20, failed: 0 })
  assert.deepEqual(parseFlutterOutput('00:01 +67 -1: Some tests failed.'), { passed: 67, failed: 1 })
})
test('S08 渲染包含包与阻塞事实', () => {
  const text = renderEvidence(BUILD, EMULATOR, { passed: 20, failed: 0 }, { passed: 68, failed: 0 })
  assert.ok(text.includes(`sha=${PINNED_SHA}`))
  assert.ok(text.includes('runtime_bundled=false dirty=183'))
  assert.ok(text.includes('emulator blocked=true adb=offline boot=completed'))
  assert.equal((text.match(/m11-s08 /g) ?? []).length, 12)
})
test('S08 证据行与文件固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 12)
  assert.equal(SOURCE_GUARDS.length, 3)
  assert.ok(EVIDENCE_ROWS[11].includes('emulator blocked'))
})
