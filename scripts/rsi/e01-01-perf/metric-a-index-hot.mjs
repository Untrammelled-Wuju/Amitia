import { writeFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { artifactRoot, backendRoot, ensureDir, goBinary, parseRows, run, sha256File, systemLoad, writeJson } from './lib.mjs'

export const METRIC_DIR = resolve(artifactRoot, 'metric-a')
export const PACKAGE_PATH = './internal/extension/kernel/capability'
export const RUN_PATTERN = 'TestScaleHotQueryLatency'
export const GO_TEST_FLAGS = ['-tags', 'rsi_scale', '-race', '-count=1', '-timeout', '900s', '-run', RUN_PATTERN, '-v']

export function parseHotDetail(log) {
  for (const line of log.split('\n')) {
    const marker = 'm05-s07-detail '
    if (!line.includes(marker)) continue
    const body = line.slice(line.indexOf(marker) + marker.length).trim()
    if (!body.startsWith('hot ')) continue
    const fields = Object.fromEntries(body.split(/\s+/).slice(1).map((token) => {
      const [key, value] = token.split('=')
      return [key, Number.parseInt(value, 10)]
    }))
    return fields
  }
  return null
}

export function parsePassFail(log) {
  return {
    passed: (log.match(/--- PASS: /g) ?? []).length,
    failed: (log.match(/--- FAIL: /g) ?? []).length,
    skip: (log.match(/--- SKIP: /g) ?? []).length
  }
}

export function runMetricA() {
  ensureDir(METRIC_DIR)
  const loadBefore = systemLoad()
  const result = run(goBinary, ['test', ...GO_TEST_FLAGS, PACKAGE_PATH], {
    timeoutMs: 1200000,
    maxBuffer: 64 * 1024 * 1024,
    spawn: { cwd: backendRoot }
  })
  const loadAfter = systemLoad()
  const logPath = resolve(METRIC_DIR, 'metric-a-go-test.log')
  writeFileSync(logPath, `${result.stdout}${result.stderr}`, 'utf8')
  const counts = parsePassFail(`${result.stdout}${result.stderr}`)
  const detail = parseHotDetail(`${result.stdout}${result.stderr}`)
  const summary = {
    metric: 'A',
    name: '记忆索引热查询 p95',
    target_ms: 100,
    probe: {
      package: PACKAGE_PATH,
      run: RUN_PATTERN,
      flags: GO_TEST_FLAGS,
      go: goBinary,
      log: logPath,
      log_sha256: sha256File(logPath)
    },
    exit_status: result.status,
    signal: result.signal,
    error: result.error,
    counts,
    detail_us: detail,
    p95_ms: detail ? detail.p95_us / 1000 : null,
    pass: result.status === 0 && counts.failed === 0 && detail !== null && detail.p95_us / 1000 <= 100,
    load_before: loadBefore,
    load_after: loadAfter,
    captured_at: new Date().toISOString()
  }
  writeJson(resolve(METRIC_DIR, 'metric-a-summary.json'), summary)
  return summary
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  try {
    const summary = runMetricA()
    process.stdout.write(`${JSON.stringify(summary, null, 2)}\n`)
    process.exit(summary.pass ? 0 : 9)
  } catch (error) {
    process.stderr.write(`指标 A 失败：${error.message}\n${error.stack ?? ''}\n`)
    process.exit(7)
  }
}
