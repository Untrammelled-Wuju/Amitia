import { resolve } from 'node:path'
import { envSnapshot, repoRoot, runCapture, writeJson } from './provenance.mjs'

const MOBILE = resolve(repoRoot, 'mobile_app')
const FLUTTER_BIN = '/usr/local/share/flutter/bin'
const TEST_FILE = 'test/core/ui_runtime/mobile_plugin_frame_bench_test.dart'
const ARTIFACT_DIR = resolve(repoRoot, 'artifacts/rsi/r08-05')

function flutterEnv() {
  const path = `${FLUTTER_BIN}:${process.env.HOME ?? ''}/.cargo/bin:${process.env.PATH ?? ''}`
  return { ...process.env, PATH: path }
}

export function parseFlutterSummary(log) {
  const body = String(log ?? '')
  const passed = body.match(/\+(\d+)(?:\s*-\d+)?:\s*All tests passed!/)
  if (passed) return { passed: Number(passed[1]), failed: 0, total: Number(passed[1]) }
  const failed = body.match(/\+(\d+)\s*-\s*(\d+):\s*Some tests failed\./)
  if (failed) return { passed: Number(failed[1]), failed: Number(failed[2]), total: Number(failed[1]) + Number(failed[2]) }
  return { passed: 0, failed: 1, total: 0 }
}

export function buildMobileReport({ skipRun = false } = {}) {
  const environment = envSnapshot({ flutterBin: FLUTTER_BIN })
  const result = skipRun
    ? { status: null, stdout: '', stderr: '', skipped: true }
    : runCapture(resolve(FLUTTER_BIN, 'flutter'), ['test', TEST_FILE], { cwd: MOBILE, timeout: 600000, env: flutterEnv() })
  const summary = parseFlutterSummary(`${result.stdout}\n${result.stderr}`)
  const adb = runCapture('/usr/local/share/android-sdk/platform-tools/adb', ['devices'])
  const deviceLines = adb.stdout.split(/\r?\n/).slice(1).filter((line) => line.trim() && !line.startsWith('*'))
  const deviceAvailable = deviceLines.some((line) => /\bdevice$/.test(line))

  const report = {
    schemaVersion: 1,
    card: 'R08-05',
    generatedAt: new Date().toISOString(),
    environment,
    command: `cd mobile_app && PATH="${FLUTTER_BIN}:$HOME/.cargo/bin:$PATH" flutter test ${TEST_FILE}`,
    flutterTest: summary,
    device: {
      adbDevices: deviceLines,
      available: deviceAvailable
    },
    metrics: [
      {
        name: 'frame.budget',
        tier: 60,
        kind: 'fixture',
        value: 16666,
        unit: 'us',
        load: 'frame-cost arithmetic model over constant plugin costs',
        source: 'mobile_plugin_frame_bench.dart',
        note: 'cost model, not on-device frame timing'
      },
      {
        name: 'frame.budget',
        tier: 90,
        kind: 'fixture',
        value: 11111,
        unit: 'us',
        load: 'frame-cost arithmetic model over constant plugin costs',
        source: 'mobile_plugin_frame_bench.dart',
        note: 'cost model, not on-device frame timing'
      },
      {
        name: 'frame.budget',
        tier: 120,
        kind: 'fixture',
        value: 8333,
        unit: 'us',
        load: 'frame-cost arithmetic model over constant plugin costs',
        source: 'mobile_plugin_frame_bench.dart',
        note: 'cost model, not on-device frame timing'
      },
      {
        name: 'coldStart',
        tier: 0,
        kind: 'blocked',
        value: null,
        unit: 'ms',
        reason: deviceAvailable ? 'not measured this round' : 'no Android/iOS device attached',
        requiredEnvironment: 'physical device or simulator with flutter run + trace'
      },
      {
        name: 'frame.timing',
        tier: 0,
        kind: 'blocked',
        value: null,
        unit: 'us',
        reason: deviceAvailable ? 'not measured this round' : 'no Android/iOS device attached',
        requiredEnvironment: 'on-device frame timing via Flutter timeline/Profiler'
      }
    ],
    provenanceNote:
      'MobilePluginFrameBench.realPluginsAvailable uses pluginId prefix only; it is a harness availability flag, not a real-device frame measurement.'
  }
  return report
}

function main() {
  const report = buildMobileReport()
  const target = writeJson(resolve(ARTIFACT_DIR, 'mobile-perf-matrix.json'), report)
  process.stdout.write(`${JSON.stringify({ output: target, flutterTest: report.flutterTest, deviceAvailable: report.device.available }, null, 2)}\n`)
  if (report.flutterTest.failed > 0 || report.flutterTest.passed === 0) process.exit(1)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
