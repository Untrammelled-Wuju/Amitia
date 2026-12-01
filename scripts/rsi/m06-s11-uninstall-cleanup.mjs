import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { main } from './lib/m06-completion-gate.mjs'

export const CONFIG = Object.freeze({
  cardId: 's11',
  exitCode: 75,
  runPattern: 'TestPluginReleaseUninstallActivated',
  expectedPassed: 2,
  testFile: 'leak_test.go',
  rows: [
    'uninstall_activated entries=0 stops=1 processes=0 workers=0',
    'uninstall_resources entries=0 stops=1 subscriptions=0 file=closed'
  ],
  guardFiles: ['install.go', 'leak_test.go'],
  guards: [
    { file: 'install.go', value: 'handle := i.handles[id]' },
    { file: 'install.go', value: 'closer.Close()' },
    { file: 'install.go', value: 'return fmt.Errorf("close runtime for %s: %w", id, err)' },
    { file: 'leak_test.go', value: 'func TestPluginReleaseUninstallActivatedCloses(t *testing.T) {' },
    { file: 'leak_test.go', value: 'func TestPluginReleaseUninstallActivatedReleasesResources(t *testing.T) {' }
  ]
})

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main(CONFIG)
}
