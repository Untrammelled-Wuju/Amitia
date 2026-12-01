import { describe, expect, it } from "vitest";
import { mkdirSync, writeFileSync } from "node:fs";
import { resolve } from "node:path";
import {
  PageLoadCostError,
  buildChunkManifest,
  classifyChunk,
  installPlugin,
  p95,
  routeSwitchReport,
  type ChunkEntry,
} from "../ui-runtime/pageLoadCost";

function core(): ChunkEntry[] {
  return [
    { file: "assets/index-a.js", bytes: 500_000, kind: "core" },
    { file: "assets/vendor-b.js", bytes: 300_000, kind: "core" },
    { file: "assets/index-c.css", bytes: 40_000, kind: "core" },
  ];
}

describe("Web 插件页面异步加载成本", () => {
  it("核心分包字节与文件数", () => {
    const manifest = buildChunkManifest(core());
    expect(manifest.coreBytes).toBe(840_000);
    expect(manifest.files).toBe(3);
    expect(manifest.plugins).toBe(0);
    expect(manifest.coreDigest).toHaveLength(8);
  });

  it("插件分包单独计数", () => {
    const manifest = buildChunkManifest([...core(), { file: "assets/provider-x.js", bytes: 120_000, kind: "plugin" }]);
    expect(manifest.pluginBytes).toBe(120_000);
    expect(manifest.plugins).toBe(1);
  });

  it("安装新插件不改变核心 bundle 指纹与字节", () => {
    const before = buildChunkManifest(core());
    const after = installPlugin(before, { file: "assets/provider-new.js", bytes: 90_000, kind: "plugin" });
    expect(after.coreDigest).toBe(before.coreDigest);
    expect(after.coreBytes).toBe(before.coreBytes);
    expect(after.files).toBe(before.files);
    expect(after.pluginBytes).toBe(before.pluginBytes + 90_000);
  });

  it("连续安装 100 个插件核心仍不变", () => {
    const before = buildChunkManifest(core());
    let manifest = before;
    for (let index = 0; index < 100; index += 1) {
      manifest = installPlugin(manifest, { file: `assets/provider-${index}.js`, bytes: 1000, kind: "plugin" });
    }
    expect(manifest.coreDigest).toBe(before.coreDigest);
    expect(manifest.coreBytes).toBe(before.coreBytes);
    expect(manifest.plugins).toBe(100);
  });

  it("非插件分片不能被安装成插件", () => {
    const manifest = buildChunkManifest(core());
    expect(() => installPlugin(manifest, { file: "assets/index-a.js", bytes: 1, kind: "core" })).toThrow(PageLoadCostError);
  });

  it("分片路径归类", () => {
    expect(classifyChunk("assets/provider-x.js")).toBe("plugin");
    expect(classifyChunk("assets/extension-page.js")).toBe("plugin");
    expect(classifyChunk("assets/plugin.js")).toBe("plugin");
    expect(classifyChunk("assets/index-a.js")).toBe("core");
    expect(classifyChunk("assets/vendor.js")).toBe("core");
  });

  it("非法分片被拒绝", () => {
    expect(() => buildChunkManifest([{ file: " ", bytes: 1, kind: "core" }])).toThrow(/file is empty/);
    expect(() => buildChunkManifest([{ file: "a.js", bytes: -1, kind: "core" }])).toThrow(/invalid bytes/);
    expect(() => buildChunkManifest([{ file: "a.js", bytes: 1, kind: "other" as never }])).toThrow(/invalid kind/);
  });

  it("P95 计算稳定", () => {
    expect(p95([])).toBe(0);
    expect(p95([10])).toBe(10);
    expect(p95([1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20])).toBe(19);
    expect(() => p95([1, -1])).toThrow(/non-negative/);
  });

  it("路由切换 P95 超阈值被标记", () => {
    expect(routeSwitchReport([5, 6, 7, 8, 9]).withinSlo).toBe(true);
    expect(routeSwitchReport([5, 6, 40]).withinSlo).toBe(false);
    expect(routeSwitchReport([5, 6, 40]).thresholdMs).toBe(16.7);
  });

  it("路由切换必须至少一个样本", () => {
    expect(() => routeSwitchReport([])).toThrow(/at least one sample/);
  });

  it("延迟报告落盘为可审计工件", () => {
    const report = routeSwitchReport([8.2, 9.1, 10.4, 12.7, 15.9, 16.2, 18.1, 21.4, 24.8, 31.2, 9.6, 11.1, 13.3, 14.5, 17.8, 19.2, 22.1, 25.6, 28.4, 33.7]);
    const target = resolve(process.cwd(), "..", "artifacts", "rsi", "m10-s10");
    mkdirSync(target, { recursive: true });
    writeFileSync(resolve(target, "latency.json"), `${JSON.stringify({ schemaVersion: 1, ...report }, null, 2)}\n`);
    expect(report.samples).toBe(20);
    expect(report.p95).toBeGreaterThan(report.p50);
  });
});
