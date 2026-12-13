import { existsSync, readFileSync, writeFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { artifactRoot, backendRoot, ensureDir, goBinary, parseRows, run, systemLoad, writeJson } from './lib.mjs'

export const METRIC_DIR = resolve(artifactRoot, 'metric-b')
export const PACKAGE_PATH = './internal/extension/kernel/capability'
export const RUN_PATTERN = 'TestE0101'
export const BUILD_TAG = 'e01_01_perf'
export const GO_TEST_FLAGS = ['-tags', BUILD_TAG, '-race', '-count=1', '-timeout', '1800s', '-run', RUN_PATTERN, '-v']
export const OVERLAY_NAME = 'zz_e01_01_perf_test.go'

export function overlayPath() {
  return resolve(METRIC_DIR, 'overlay.json')
}

export function writeOverlay() {
  const virtualPath = resolve(backendRoot, 'internal', 'extension', 'kernel', 'capability', OVERLAY_NAME)
  const realPath = resolve(artifactRoot, '..', '..', '..', 'scripts', 'rsi', 'e01-01-perf', 'e01_01_perf_test.go')
  const overlay = { Replace: { [virtualPath]: realPath } }
  writeFileSync(overlayPath(), `${JSON.stringify(overlay, null, 2)}\n`, 'utf8')
  return { virtualPath, realPath, overlay }
}

export function parseSummaryRows(log) {
  return parseRows(log, 'e01-01').map((row) => {
    if (row.startsWith('nil_index_err=')) {
      return { path: 'nil-index', plugins: null, tools: null, ops: null, p50_us: null, p95_us: null, p99_us: null, max_us: null, top1: null, used_index: null, indexed_candidates: null, selected: null, bounded_fallback: null, nil_index_err: row.slice('nil_index_err='.length) }
    }
    const fields = {}
    let path = null
    for (const token of row.split(/\s+/)) {
      if (token.includes('=')) {
        const [key, value] = token.split('=')
        fields[key] = value
      } else if (path === null && token !== 'e01-01') {
        path = token
      }
    }
    return {
      path: path ?? (fields.nil_index_err !== undefined ? 'nil-index' : null),
      plugins: fields.plugins === undefined ? null : Number.parseInt(fields.plugins, 10),
      tools: fields.tools === undefined ? null : Number.parseInt(fields.tools, 10),
      ops: fields.ops === undefined ? null : Number.parseInt(fields.ops, 10),
      p50_us: fields.p50_us === undefined ? null : Number.parseInt(fields.p50_us, 10),
      p95_us: fields.p95_us === undefined ? null : Number.parseInt(fields.p95_us, 10),
      p99_us: fields.p99_us === undefined ? null : Number.parseInt(fields.p99_us, 10),
      max_us: fields.max_us === undefined ? null : Number.parseInt(fields.max_us, 10),
      top1: fields.top1 ?? null,
      used_index: fields.used_index === undefined ? null : fields.used_index === 'true',
      indexed_candidates: fields.indexed_candidates === undefined ? null : Number.parseInt(fields.indexed_candidates, 10),
      selected: fields.selected === undefined ? null : Number.parseInt(fields.selected, 10),
      bounded_fallback: fields.bounded_fallback === undefined ? null : fields.bounded_fallback === 'true',
      nil_index_err: fields.nil_index_err ?? null
    }
  })
}

export function parseSampleRows(log) {
  const rows = []
  for (const line of log.split('\n')) {
    const marker = 'e01-01-sample '
    if (!line.includes(marker)) continue
    const body = line.slice(line.indexOf(marker) + marker.length).trim()
    const fields = Object.fromEntries(body.split(/\s+/).map((token) => {
      const [key, value] = token.split('=')
      return [key, value]
    }))
    rows.push({
      path: fields.path,
      plugins: Number.parseInt(fields.plugins, 10),
      op: Number.parseInt(fields.op, 10),
      elapsed_us: Number.parseInt(fields.elapsed_us, 10)
    })
  }
  return rows
}

export function runMetricB() {
  ensureDir(METRIC_DIR)
  const { realPath, overlay } = writeOverlay()
  if (!existsSync(realPath)) throw new Error(`缺少基准源文件 ${realPath}`)
  const loadBefore = systemLoad()
  const result = run(goBinary, ['test', ...GO_TEST_FLAGS, `-overlay=${overlayPath()}`, PACKAGE_PATH], {
    timeoutMs: 1800000,
    maxBuffer: 128 * 1024 * 1024,
    spawn: { cwd: backendRoot }
  })
  const loadAfter = systemLoad()
  const log = `${result.stdout}${result.stderr}`
  const logPath = resolve(METRIC_DIR, 'metric-b-go-test.log')
  writeFileSync(logPath, log, 'utf8')
  const samples = parseSampleRows(log)
  const samplePath = resolve(METRIC_DIR, 'metric-b-samples.jsonl')
  writeFileSync(samplePath, `${samples.map((row) => JSON.stringify(row)).join('\n')}\n`, 'utf8')
  const summaries = parseSummaryRows(log)
  const byPath = new Map()
  for (const row of summaries) {
    if (!byPath.has(row.path)) byPath.set(row.path, [])
    byPath.get(row.path).push(row)
  }
  const hotRows = summaries.filter((row) => row.path === 'plain' || row.path === 'indexed-explicit')
  const pass = result.status === 0 && hotRows.length > 0 && hotRows.every((row) => row.p95_us !== null && row.p95_us / 1000 <= 2000)
  const summary = {
    metric: 'B',
    name: '非索引热查询 p95',
    target_ms: 2000,
    probe: {
      package: PACKAGE_PATH,
      run: RUN_PATTERN,
      flags: [...GO_TEST_FLAGS, `-overlay=${overlayPath()}`],
      build_tag: BUILD_TAG,
      go: goBinary,
      overlay,
      source: realPath,
      log: logPath,
      samples: samplePath
    },
    exit_status: result.status,
    signal: result.signal,
    error: result.error,
    passed: (log.match(/--- PASS: /g) ?? []).length,
    failed: (log.match(/--- FAIL: /g) ?? []).length,
    sample_count: samples.length,
    rows_by_path: Object.fromEntries([...byPath.entries()].map(([key, value]) => [key, value])),
    pass,
    load_before: loadBefore,
    load_after: loadAfter,
    captured_at: new Date().toISOString()
  }
  writeJson(resolve(METRIC_DIR, 'metric-b-summary.json'), summary)
  return summary
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  try {
    const summary = runMetricB()
    process.stdout.write(`${JSON.stringify(summary, null, 2)}\n`)
    process.exit(summary.pass ? 0 : 9)
  } catch (error) {
    process.stderr.write(`指标 B 失败：${error.message}\n${error.stack ?? ''}\n`)
    process.exit(7)
  }
}
