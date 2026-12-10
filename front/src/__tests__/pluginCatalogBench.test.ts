import { describe, expect, it } from "vitest";
import { spawnSync } from "node:child_process";
import { existsSync, mkdirSync, readdirSync, writeFileSync } from "node:fs";
import { join, resolve } from "node:path";
import {
  SLO,
  type BenchPlugin,
  buildPlugins,
  descriptorsOf,
  measureCatalog,
  measureFanout,
  measureLongTask,
  measureNavigation,
  runBenchSuite,
} from "../ui-runtime/pluginCatalogBench";
import { PluginListChannel } from "../ui-runtime/pluginListWindow";

// 真实包口径与 web-perf-matrix.mjs、complexUiBench/r08RealPluginPerf 对齐：
// plugin/ 缓存 + 官方 fixture（scripts/rsi/perf/fixtures/agent-identity），按 manifest.plugin.id 去重。
function realPluginRoots(root: string): string[] {
  return [resolve(root, "plugin"), resolve(root, "scripts/rsi/perf/fixtures/agent-identity")].filter((dir) =>
    existsSync(dir)
  );
}

function stripVersion(name: string): string {
  return name.replace(/-\d+(?:\.\d+)*\.amitiax$/, "");
}

function readManifest(absolutePath: string): Record<string, unknown> | null {
  const result = spawnSync("unzip", ["-p", absolutePath, "manifest.json"], { encoding: "utf8", maxBuffer: 64 << 20 });
  if (result.status !== 0) return null;
  try {
    return JSON.parse(result.stdout) as Record<string, unknown>;
  } catch {
    return null;
  }
}

function manifestIdOf(manifest: Record<string, unknown> | null): string | null {
  for (const key of ["plugin", "extension"] as const) {
    const section = manifest?.[key];
    if (!section || typeof section !== "object") continue;
    const id = (section as Record<string, unknown>).id;
    if (typeof id === "string" && id) return id;
  }
  return null;
}

function collectRealPlugins(root: string): BenchPlugin[] {
  const found = new Map<string, BenchPlugin>();
  const walk = (dir: string) => {
    for (const entry of readdirSync(dir, { withFileTypes: true })) {
      const full = join(dir, entry.name);
      if (entry.isDirectory()) {
        walk(full);
        continue;
      }
      if (!entry.name.endsWith(".amitiax")) continue;
      const baseId = manifestIdOf(readManifest(full)) ?? stripVersion(entry.name);
      if (!found.has(baseId)) {
        found.set(baseId, {
          pluginId: baseId,
          providerId: `${baseId}.provider`,
          extensionId: baseId,
          entryType: baseId.includes("channel") ? "schema_renderer" : "web_module",
          route: `/extension/${baseId}`,
        });
      }
    }
  };
  for (const dir of realPluginRoots(root)) walk(dir);
  return Array.from(found.values());
}

describe("插件规模基准", () => {
  it("100/1000/2000 fixture 规模正确", () => {
    expect(buildPlugins(0)).toHaveLength(0);
    expect(buildPlugins(100)).toHaveLength(100);
    expect(buildPlugins(1000)).toHaveLength(1000);
    expect(buildPlugins(2000)).toHaveLength(2000);
    expect(() => buildPlugins(-1)).toThrow(/non-negative/);
  });

  it("插件 ID 唯一", () => {
    const plugins = buildPlugins(2000);
    expect(new Set(plugins.map((plugin) => plugin.pluginId)).size).toBe(2000);
    expect(new Set(plugins.map((plugin) => plugin.route)).size).toBe(2000);
  });

  it("fixture 覆盖 schema 与模块两类入口", () => {
    const plugins = buildPlugins(10);
    expect(plugins.filter((plugin) => plugin.entryType === "schema_renderer")).toHaveLength(5);
    expect(plugins.filter((plugin) => plugin.entryType === "web_module")).toHaveLength(5);
  });

  it("只有 web_module 生成惰性描述符", () => {
    expect(descriptorsOf(buildPlugins(2000))).toHaveLength(1000);
    expect(descriptorsOf(buildPlugins(0))).toHaveLength(0);
  });

  it("2000 个插件计划阶段零 import", () => {
    const measurement = measureCatalog(2000);
    expect(measurement.planned).toBe(1000);
    expect(measurement.imported).toBe(0);
  });

  it("空目录窗口为空", () => {
    expect(measureCatalog(0).windowItems).toBe(0);
  });

  it("窗口始终只取 20 条", () => {
    expect(measureCatalog(100).windowItems).toBe(20);
    expect(measureCatalog(1000).windowItems).toBe(20);
    expect(measureCatalog(2000).windowItems).toBe(20);
  });

  it("计划 2000 条在 SLO 内", () => {
    expect(measureCatalog(2000).planMs).toBeLessThanOrEqual(SLO.maxPlanMsFor2000);
  });

  it("路由表 2000 条命中全部目标", () => {
    const measurement = measureNavigation(2000);
    expect(measurement.lookups).toBe(10);
    expect(measurement.hits).toBe(10);
  });

  it("导航平均耗时在 SLO 内", () => {
    expect(measureNavigation(2000).averageUs).toBeLessThanOrEqual(SLO.maxNavigationAverageUs);
  });

  it("路由表构建时间可测", () => {
    expect(measureNavigation(2000).buildMs).toBeGreaterThanOrEqual(0);
  });

  it("单页事件只投递该页监听器", () => {
    const measurement = measureFanout(50, 20);
    expect(measurement.deliveries).toBe(20);
    expect(measurement.expectedDeliveries).toBe(20);
    expect(measurement.totalMs).toBeLessThanOrEqual(SLO.maxFanoutMs);
  });

  it("扇出后订阅清零", () => {
    const channel = new PluginListChannel();
    for (let index = 0; index < 20; index += 1) channel.subscribe("page-0", () => undefined);
    channel.publish({ pageIds: ["page-0"] });
    channel.disposeAll();
    expect(channel.listenerCount()).toBe(0);
  });

  it("超过 50ms 的任务被记为 Long Task", () => {
    const measurement = measureLongTask(() => {
      const start = Date.now();
      while (Date.now() - start < 60) {
        continue;
      }
    });
    expect(measurement.longTasks).toBe(1);
  });

  it("轻任务不产生 Long Task", () => {
    expect(measureLongTask(() => buildPlugins(1)).longTasks).toBe(0);
  });

  it("基准报告同时记录 SLO 与真实插件阻塞", () => {
    const emptyReport = runBenchSuite();
    expect(emptyReport.environment).toBe("node-simulated");
    expect(emptyReport.catalog.map((entry) => entry.count)).toEqual([0, 100, 1000, 2000]);
    expect(emptyReport.slo.noImports).toBe(true);
    expect(emptyReport.slo.slice).toBe(true);
    expect(emptyReport.slo.fanout).toBe(true);
    expect(emptyReport.slo.longTaskFree).toBe(true);
    expect(emptyReport.realPlugins).toEqual({ observed: 0, required: [1, 3, 5, 10], blocked: [1, 3, 5, 10] });

    const realPlugins = collectRealPlugins(resolve(process.cwd(), ".."));
    const report = runBenchSuite([0, 100, 1000, 2000], { realPlugins });
    expect(report.realPlugins.observed).toBe(realPlugins.length);
    expect(report.realPlugins.blocked).toEqual([1, 3, 5, 10].filter((n) => n > realPlugins.length));
  });

  it("基准结果落盘为可审计工件", () => {
    const realPlugins = collectRealPlugins(resolve(process.cwd(), ".."));
    const report = runBenchSuite([0, 100, 1000, 2000], { realPlugins });
    const target = resolve(process.cwd(), "..", "artifacts", "rsi", "m10-s07");
    mkdirSync(target, { recursive: true });
    writeFileSync(resolve(target, "bench.json"), `${JSON.stringify(report, null, 2)}\n`);
    expect(report.catalog).toHaveLength(4);
    expect(report.navigation).toHaveLength(4);
    expect(report.realPlugins.observed).toBe(realPlugins.length);
    expect(report.realPlugins.blocked).toEqual([1, 3, 5, 10].filter((count) => count > realPlugins.length));
  });
});
