import { existsSync } from 'node:fs'
import { resolve } from 'node:path'
import {
  METRIC_KIND,
  discoverRealPackages,
  envSnapshot,
  parseVitestSummary,
  projectNode,
  readInstalledPlugins,
  readJson,
  repoRoot,
  runCapture,
  writeJson
} from './provenance.mjs'

const FRONT = resolve(repoRoot, 'front')
const ARTIFACT_DIR = resolve(repoRoot, 'artifacts/rsi/r08-05')
const TEST_FILES = [
  'src/__tests__/pluginCatalogBench.test.ts',
  'src/__tests__/complexUiBench.test.ts',
  'src/__tests__/r08RealPluginPerf.test.ts'
]

function runVitest() {
  const result = runCapture(projectNode, ['node_modules/vitest/vitest.mjs', 'run', ...TEST_FILES], {
    cwd: FRONT,
    timeout: 600000
  })
  return { ...result, summary: parseVitestSummary(`${result.stdout}\n${result.stderr}`) }
}

function loadIfExists(path) {
  return existsSync(path) ? readJson(path) : null
}

export function buildWebReport({ skipRun = false } = {}) {
  const environment = envSnapshot()
  const disk = discoverRealPackages(repoRoot)
  const installed = readInstalledPlugins(repoRoot)
  const vitest = skipRun
    ? { status: null, stdout: '', stderr: '', summary: { passed: 0, failed: 0, total: 0, skipped: true } }
    : runVitest()

  const syntheticCatalog = loadIfExists(resolve(repoRoot, 'artifacts/rsi/m10-s07/bench.json'))
  const syntheticComplex = loadIfExists(resolve(repoRoot, 'artifacts/rsi/m10-s11/complex-ui.json'))
  const realMetadata = loadIfExists(resolve(ARTIFACT_DIR, 'web-real-plugin-perf.json'))

  const metrics = []
  if (syntheticCatalog) {
    for (const row of syntheticCatalog.catalog ?? []) {
      metrics.push({
        name: 'catalog.plan',
        tier: row.count,
        kind: METRIC_KIND.fixture,
        value: row.planMs,
        unit: 'ms',
        imported: row.imported,
        windowItems: row.windowItems,
        heapDeltaBytes: row.heapDeltaBytes,
        load: 'generated fixture plugins',
        artifact: 'artifacts/rsi/m10-s07/bench.json'
      })
    }
    for (const row of syntheticCatalog.navigation ?? []) {
      metrics.push({
        name: 'route.lookup',
        tier: row.count,
        kind: METRIC_KIND.fixture,
        value: row.averageUs,
        unit: 'us',
        hits: row.hits,
        load: 'generated fixture routes',
        artifact: 'artifacts/rsi/m10-s07/bench.json'
      })
    }
  }
  if (syntheticComplex) {
    metrics.push({
      name: 'interaction.p95',
      tier: syntheticComplex.baseline?.pluginCount ?? 0,
      kind: METRIC_KIND.synthetic,
      value: syntheticComplex.baseline?.p95,
      unit: 'ms',
      load: 'constant samples in complexUiBench.test.ts; not a measurement',
      artifact: 'artifacts/rsi/m10-s11/complex-ui.json'
    })
  }
  if (realMetadata) {
    for (const row of realMetadata.tiers ?? []) {
      metrics.push({
        name: 'realPackage.plan',
        tier: row.tier,
        kind: row.kind,
        value: row.planMs,
        unit: 'ms',
        descriptors: row.descriptors,
        planned: row.planned,
        imported: row.imported,
        packages: row.packages,
        blockedReason: row.blockedReason,
        load: 'real .amitiax manifest metadata in node harness',
        artifact: 'artifacts/rsi/r08-05/web-real-plugin-perf.json'
      })
      metrics.push({
        name: 'realPackage.route',
        tier: row.tier,
        kind: row.kind,
        value: row.navigationAverageUs,
        unit: 'us',
        hits: row.navigationHits,
        blockedReason: row.blockedReason,
        load: 'real .amitiax manifest routes in node harness',
        artifact: 'artifacts/rsi/r08-05/web-real-plugin-perf.json'
      })
    }
  }

  return {
    schemaVersion: 1,
    card: 'R08-05',
    generatedAt: new Date().toISOString(),
    environment,
    realPlugins: {
      diskUniquePackages: disk.uniqueIds,
      diskFileCount: disk.fileCount,
      installed: installed.available
        ? { total: installed.total, enabled: installed.enabled, thirdParty: installed.thirdParty.length, source: installed.source }
        : { available: false, reason: installed.reason }
    },
    commands: {
      vitest: `cd front && ${projectNode} node_modules/vitest/vitest.mjs run ${TEST_FILES.join(' ')}`
    },
    vitest: vitest.summary,
    metrics,
    blocked: [
      { metric: 'runtime.startupMs', reason: 'full-stack not running; requires isolated data-root stack' },
      { metric: 'residentMemory', reason: 'full-stack not running' },
      { metric: 'chat.interaction.localRoute', reason: 'full-stack not running' },
      { metric: 'browser.firstPaint', reason: 'no Chrome runner; see browserEvidence' }
    ]
  }
}

function main() {
  const report = buildWebReport()
  const target = writeJson(resolve(ARTIFACT_DIR, 'web-perf-matrix.json'), report)
  process.stdout.write(`${JSON.stringify({ output: target, vitest: report.vitest, metrics: report.metrics.length, diskUniquePackages: report.realPlugins.diskUniquePackages.length }, null, 2)}\n`)
  if (report.vitest.failed > 0 || report.vitest.passed === 0) process.exit(1)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
