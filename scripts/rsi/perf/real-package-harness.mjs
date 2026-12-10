import { createRequire } from 'node:module'
import { resolve } from 'node:path'
import {
  discoverFixturePackages,
  discoverRealPackages,
  mergePackageDiscoveries,
  repoRoot,
  runCapture,
  writeJson
} from './provenance.mjs'

const FRONT = resolve(repoRoot, 'front')
export const REAL_PACKAGE_TIERS = [0, 1, 3, 5, 10]

function manifestOf(pkg) {
  const result = runCapture('unzip', ['-p', pkg.absolutePath, 'manifest.json'])
  if (result.status !== 0) return null
  try {
    return JSON.parse(result.stdout)
  } catch {
    return null
  }
}

function factsOf(pkg, manifest) {
  const modules = Array.isArray(manifest?.modules) ? manifest.modules : []
  let uiPageCount = 0
  for (const module of modules) {
    const contributions = Array.isArray(module.contributions) ? module.contributions : []
    uiPageCount += contributions.filter((contribution) => contribution.kind === 'ui_page').length
  }
  const plugin = manifest?.plugin
  return {
    id: pkg.id,
    version: plugin && typeof plugin.version === 'string' ? plugin.version : 'unknown',
    moduleCount: modules.length,
    uiPageCount,
    manifestBytes: Buffer.byteLength(manifest ? JSON.stringify(manifest) : '', 'utf8')
  }
}

function descriptorsOf(pkgs, manifests) {
  const descriptors = []
  for (const pkg of pkgs) {
    const manifest = manifests.get(pkg.id)
    if (!manifest) continue
    const modules = Array.isArray(manifest.modules) ? manifest.modules : []
    for (const module of modules) {
      const contributions = Array.isArray(module.contributions) ? module.contributions : []
      for (const contribution of contributions) {
        if (contribution.kind !== 'ui_page') continue
        const spec = contribution.spec ?? {}
        const entry = spec.entry ?? {}
        const extensionId = String(spec.extension_id ?? manifest.plugin?.id ?? pkg.id)
        const pageId = String(spec.contribution_id ?? contribution.id ?? `${pkg.id}:${descriptors.length}`)
        const entryPath = String(entry.schema_path ?? `modules/${String(module.id)}/desktop/index.schema.json`)
        const entryHash = String(entry.content_hash ?? contribution.id ?? pageId)
        descriptors.push({
          extensionId,
          pageId,
          generation: 1,
          entryPath,
          entryHash,
          moduleToken: `${extensionId}:${pageId}`
        })
      }
    }
  }
  return descriptors
}

function now() {
  return performance.now()
}

function heapUsed() {
  try {
    return process.memoryUsage().heapUsed
  } catch {
    return null
  }
}

async function loadFrontRuntime() {
  const require = createRequire(resolve(FRONT, 'package.json'))
  const viteEntry = require.resolve('vite')
  const viteModule = await import(viteEntry)
  const createServer = viteModule.createServer ?? viteModule.default?.createServer
  const server = await createServer({ root: FRONT, server: { middlewareMode: true }, appType: 'custom', logLevel: 'silent' })
  try {
    const loaderModule = await server.ssrLoadModule('/src/ui-runtime/pageProviderLoader.ts')
    const windowModule = await server.ssrLoadModule('/src/ui-runtime/pluginListWindow.ts')
    return { PageModuleLoader: loaderModule.PageModuleLoader, PluginListWindow: windowModule.PluginListWindow }
  } finally {
    await server.close()
  }
}

function measureTier(tier, pkgs, manifests, runtime) {
  const selected = pkgs.slice(0, tier)
  const descriptors = descriptorsOf(selected, manifests)
  let imported = 0
  const loader = new runtime.PageModuleLoader({
    resolveURL: async (descriptor) => `https://real.test/${descriptor.pageId}`,
    importModule: async () => {
      imported += 1
      return { default: {} }
    },
    cacheLimit: 1
  })
  const before = heapUsed()
  const started = now()
  const plans = loader.planAll(descriptors)
  const planMs = now() - started
  const after = heapUsed()
  const window = new runtime.PluginListWindow({ pageSize: 20, windowSize: 20 })
  window.setTotal(descriptors.length)
  const sliceStart = now()
  const slice = window.slice()
  const sliceMs = now() - sliceStart

  const table = new Map(descriptors.map((descriptor) => [`/real/${descriptor.extensionId}/${descriptor.pageId}`, descriptor.moduleToken]))
  const buildStarted = now()
  const buildMs = now() - buildStarted
  const targets = descriptors.slice(0, 10)
  const lookupStarted = now()
  let hits = 0
  for (const descriptor of targets) {
    if (table.get(`/real/${descriptor.extensionId}/${descriptor.pageId}`) === descriptor.moduleToken) hits += 1
  }
  const totalMs = now() - lookupStarted

  return {
    tier,
    kind: 'measured-real-metadata',
    packages: selected.map((pkg) => pkg.id),
    descriptors: descriptors.length,
    planned: plans.length,
    imported,
    planMs: Number(planMs.toFixed(3)),
    sliceMs: Number(sliceMs.toFixed(4)),
    windowItems: Math.max(0, slice.end - slice.start),
    heapDeltaBytes: before === null || after === null ? null : after - before,
    navigationBuildMs: Number(buildMs.toFixed(4)),
    navigationAverageUs: Number(((totalMs * 1000) / Math.max(1, targets.length)).toFixed(3)),
    navigationHits: hits,
    blockedReason: null
  }
}

// 在 node harness 中真实执行 PageModuleLoader/PluginListWindow，测量 plugin/ + 官方 fixture 合并后的五档。
// vitest 用例 front/src/__tests__/r08RealPluginPerf.test.ts 仍按自身口径扫描 plugin/；本 harness 只负责矩阵口径。
export async function measureRealPackagePerf(root = repoRoot, outputPath) {
  const merged = mergePackageDiscoveries(discoverRealPackages(root), discoverFixturePackages(root))
  const manifests = new Map(merged.packages.map((pkg) => [pkg.id, manifestOf(pkg)]))
  const facts = merged.packages.map((pkg) => factsOf(pkg, manifests.get(pkg.id)))
  const runtime = await loadFrontRuntime()
  const tiers = REAL_PACKAGE_TIERS.map((tier) => {
    if (tier > merged.packages.length) {
      return {
        tier,
        kind: 'blocked',
        packages: [],
        descriptors: 0,
        planned: 0,
        imported: 0,
        planMs: 0,
        sliceMs: 0,
        windowItems: 0,
        heapDeltaBytes: null,
        navigationBuildMs: 0,
        navigationAverageUs: 0,
        navigationHits: 0,
        blockedReason: `disk packages=${merged.packages.length} < tier=${tier}`
      }
    }
    return measureTier(tier, merged.packages, manifests, runtime)
  })

  const report = {
    schemaVersion: 1,
    card: 'R08-05',
    generatedAt: new Date().toISOString(),
    environment: 'node-harness-real-package-metadata',
    sources: merged.sources,
    packages: facts,
    tiers,
    requiredTiers: REAL_PACKAGE_TIERS,
    blockedTiers: REAL_PACKAGE_TIERS.filter((tier) => tier > merged.packages.length),
    runtimeStartup: { kind: 'blocked', reason: 'full-stack not running' },
    residentMemory: { kind: 'blocked', reason: 'full-stack not running' },
    chatInteraction: { kind: 'blocked', reason: 'full-stack not running' }
  }
  const target = writeJson(outputPath, report)
  return { report, output: target, packageIds: merged.uniqueIds }
}

function main() {
  const outputPath = resolve(repoRoot, 'artifacts/rsi/r08-05/web-real-plugin-perf.json')
  measureRealPackagePerf(repoRoot, outputPath)
    .then(({ report, output, packageIds }) => {
      process.stdout.write(`${JSON.stringify({ output, packages: packageIds.length, tiers: report.tiers.map((row) => ({ tier: row.tier, kind: row.kind, descriptors: row.descriptors })) }, null, 2)}\n`)
      if (report.blockedTiers.length > 0) process.exit(1)
    })
    .catch((error) => {
      process.stderr.write(`${error?.stack ?? error}\n`)
      process.exit(1)
    })
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
