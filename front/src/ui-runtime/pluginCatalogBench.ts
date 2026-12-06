import { PageModuleLoader } from "./pageProviderLoader";
import type { PageModuleDescriptor } from "./pageModuleRuntime";
import { PluginListChannel, PluginListWindow } from "./pluginListWindow";
export interface BenchPlugin {
  pluginId: string;
  providerId: string;
  extensionId: string;
  entryType: "schema_renderer" | "web_module";
  route: string;
}

export interface CatalogMeasurement {
  count: number;
  planned: number;
  imported: number;
  planMs: number;
  sliceMs: number;
  windowItems: number;
  heapDeltaBytes: number | null;
}

export interface NavigationMeasurement {
  count: number;
  buildMs: number;
  lookups: number;
  totalMs: number;
  averageUs: number;
  hits: number;
}

export interface FanoutMeasurement {
  pages: number;
  listenersPerPage: number;
  deliveries: number;
  expectedDeliveries: number;
  totalMs: number;
}

export interface LongTaskMeasurement {
  totalMs: number;
  longTasks: number;
  thresholdMs: number;
}

export interface BenchReport {
  schemaVersion: 1;
  generatedAt: string;
  environment: "node-simulated";
  catalog: CatalogMeasurement[];
  navigation: NavigationMeasurement[];
  fanout: FanoutMeasurement;
  longTask: LongTaskMeasurement;
  slo: Record<string, boolean>;
  realPlugins: { observed: number; required: number[]; blocked: number[] };
  browserEvidence: { profile: string; screenshot: string; reason: string };
}

export const SLO = {
  maxPlanMsFor2000: 50,
  maxSliceMs: 2,
  maxNavigationAverageUs: 200,
  maxFanoutMs: 5,
  maxHeapDeltaBytesFor2000: 32 * 1024 * 1024
};

export function buildPlugins(count: number): BenchPlugin[] {
  if (!Number.isInteger(count) || count < 0) throw new Error("plugin fixture count must be a non-negative integer");
  return Array.from({ length: count }, (_, index) => ({
    pluginId: `com.bench/plugin-${index}`,
    providerId: `com.bench/provider-${index}`,
    extensionId: `com.bench/ext-${index}`,
    entryType: index % 2 === 0 ? "schema_renderer" : "web_module",
    route: `/bench/plugin-${index}`
  }));
}

export function descriptorsOf(plugins: readonly BenchPlugin[]): PageModuleDescriptor[] {
  return plugins
    .filter((plugin) => plugin.entryType === "web_module")
    .map((plugin, index) => ({
      extensionId: plugin.extensionId,
      pageId: `page-${index}`,
      generation: 1,
      entryPath: "index.js",
      entryHash: `hash-${index}`,
      moduleToken: `token-${index}`
    }));
}

function now(): number {
  return typeof performance !== "undefined" ? performance.now() : Date.now();
}

function heapUsed(): number | null {
  const runtime = globalThis as { process?: { memoryUsage?: () => { heapUsed: number } } };
  try {
    return runtime.process?.memoryUsage?.().heapUsed ?? null;
  } catch (error) {
    return null;
  }
}

export function measureCatalog(count: number): CatalogMeasurement {
  const plugins = buildPlugins(count);
  const descriptors = descriptorsOf(plugins);
  let imported = 0;
  const loader = new PageModuleLoader({
    resolveURL: async (descriptor) => `https://bench.test/${descriptor.pageId}`,
    importModule: async () => {
      imported += 1;
      return { default: {} };
    },
    cacheLimit: 1
  });
  const before = heapUsed();
  const started = now();
  const plans = loader.planAll(descriptors);
  const planMs = now() - started;
  const after = heapUsed();
  const window = new PluginListWindow({ pageSize: 20, windowSize: 20 });
  window.setTotal(plugins.length);
  const sliceStart = now();
  const slice = window.slice();
  const sliceMs = now() - sliceStart;
  return {
    count,
    planned: plans.length,
    imported,
    planMs: Number(planMs.toFixed(3)),
    sliceMs: Number(sliceMs.toFixed(4)),
    windowItems: Math.max(0, slice.end - slice.start),
    heapDeltaBytes: before === null || after === null ? null : after - before
  };
}

export function measureNavigation(count: number): NavigationMeasurement {
  const plugins = buildPlugins(count);
  const buildStarted = now();
  const table = new Map(plugins.map((plugin) => [plugin.route, plugin.providerId]));
  const buildMs = now() - buildStarted;
  const targets = plugins.filter((_, index) => index % Math.max(1, Math.floor(count / 10)) === 0).slice(0, 10);
  const started = now();
  let hits = 0;
  for (const plugin of targets) {
    if (table.get(plugin.route) === plugin.providerId) hits += 1;
  }
  const totalMs = now() - started;
  const lookups = Math.max(1, targets.length);
  return {
    count,
    buildMs: Number(buildMs.toFixed(4)),
    lookups,
    totalMs: Number(totalMs.toFixed(4)),
    averageUs: Number(((totalMs * 1000) / lookups).toFixed(3)),
    hits
  };
}

export function measureFanout(pages: number, listenersPerPage: number): FanoutMeasurement {
  const channel = new PluginListChannel();
  let deliveries = 0;
  for (let page = 0; page < pages; page += 1) {
    for (let index = 0; index < listenersPerPage; index += 1) {
      channel.subscribe(`page-${page}`, () => {
        deliveries += 1;
      });
    }
  }
  const started = now();
  channel.publish({ pageIds: ["page-0"], pluginIds: ["com.bench/plugin-0"], kind: "updated" });
  const totalMs = now() - started;
  channel.disposeAll();
  return {
    pages,
    listenersPerPage,
    deliveries,
    expectedDeliveries: listenersPerPage,
    totalMs: Number(totalMs.toFixed(4))
  };
}

export function measureLongTask(work: () => void): LongTaskMeasurement {
  const started = now();
  work();
  const totalMs = now() - started;
  return { totalMs: Number(totalMs.toFixed(3)), longTasks: totalMs > 50 ? 1 : 0, thresholdMs: 50 };
}

export interface BenchRunOptions {
  realPlugins?: readonly BenchPlugin[];
}

export function runBenchSuite(counts: readonly number[] = [0, 100, 1000, 2000], options: BenchRunOptions = {}): BenchReport {
  const catalog = counts.map((count) => measureCatalog(count));
  const navigation = counts.map((count) => measureNavigation(count));
  const fanout = measureFanout(50, 20);
  const longTask = measureLongTask(() => buildPlugins(2000));
  const at2000 = catalog.find((entry) => entry.count === 2000);
  const slo = {
    plan2000: (at2000?.planMs ?? Number.POSITIVE_INFINITY) <= SLO.maxPlanMsFor2000,
    slice: catalog.every((entry) => entry.sliceMs <= SLO.maxSliceMs),
    noImports: catalog.every((entry) => entry.imported === 0),
    navigation: navigation.every((entry) => entry.averageUs <= SLO.maxNavigationAverageUs),
    fanout: fanout.totalMs <= SLO.maxFanoutMs && fanout.deliveries === fanout.expectedDeliveries,
    heap: (at2000?.heapDeltaBytes ?? 0) <= SLO.maxHeapDeltaBytesFor2000,
    longTaskFree: longTask.longTasks === 0
  };
  const required = [1, 3, 5, 10];
  const observed = new Set((options.realPlugins ?? []).map((plugin) => plugin.pluginId)).size;
  const blocked = required.filter((count) => count > observed);
  return {
    schemaVersion: 1,
    generatedAt: new Date().toISOString(),
    environment: "node-simulated",
    catalog,
    navigation,
    fanout,
    longTask,
    slo,
    realPlugins: { observed, required, blocked },
    browserEvidence: { profile: "blocked", screenshot: "blocked", reason: "no-chrome-runner" }
  };
}
