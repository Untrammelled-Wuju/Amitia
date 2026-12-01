import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { main } from './lib/m06-completion-gate.mjs'

export const CONFIG = Object.freeze({
  cardId: 's12',
  exitCode: 76,
  runPattern: 'TestPluginHotGrant',
  expectedPassed: 2,
  testFile: 'hot_test.go',
  rows: [
    'grant_expired hot=false denial=grant_expired reuse=denied',
    'grant_tamper denied=true scope_mismatch=true'
  ],
  guardFiles: ['hot.go', 'hot_test.go'],
  guards: [
    { file: 'hot.go', value: 'type HotGrant struct' },
    { file: 'hot.go', value: 'hmac.New(sha256.New, h.grantKey)' },
    { file: 'hot.go', value: 'func (h *HotResidency) validateGrant(' },
    { file: 'hot.go', value: 'func (h *HotResidency) Expire() int' },
    { file: 'hot_test.go', value: 'func TestPluginHotGrantExpiresAndCannotSelfExtend(t *testing.T) {' }
  ]
})

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main(CONFIG)
}
