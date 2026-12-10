import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { main } from './lib/m06-completion-gate.mjs'

export const CONFIG = Object.freeze({
  cardId: 's10',
  exitCode: 74,
  runPattern: 'TestPluginExecuteConcurrentActivationMerged',
  expectedPassed: 1,
  testFile: 'execute_test.go',
  rows: ['concurrent workers=20 spawn_calls=1 invokes=20'],
  guardFiles: ['execute.go', 'execute_test.go'],
  guards: [
    { file: 'install.go', value: 'type activationFlight struct' },
    { file: 'execute.go', value: 'func waitActivation(' },
    { file: 'activation.go', value: 'i.activations[pluginID] = flight' },
    { file: 'execute_test.go', value: 'func TestPluginExecuteConcurrentActivationMerged(t *testing.T) {' }
  ]
})

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main(CONFIG)
}
