import { describe, expect, it } from "vitest";
import { spawnSync } from "node:child_process";
import { existsSync, mkdirSync, readdirSync, writeFileSync } from "node:fs";
import { join, resolve } from "node:path";
import {
  INP_THRESHOLD_MS,
  RELATIVE_BUDGET,
  assertIllegalSamples,
  compareToBaseline,
  duplicateRequestGuard,
  planRealPluginMatrix,
  summarizeInteractions,
  type InteractionSample,
} from "../ui-runtime/complexUiBench";

function samples(): InteractionSample[] {
  return [
    { pluginCount: 0, interaction: "open-settings", durationMs: 90 },
    { pluginCount: 0, interaction: "send-message", durationMs: 100 },
    { pluginCount: 1, interaction: "open-settings", durationMs: 105 },
    { pluginCount: 1, interaction: "send-message", durationMs: 110 },
    { pluginCount: 3, interaction: "open-settings", durationMs: 120 },
    { pluginCount: 3, interaction: "send-message", durationMs: 130 },
    { pluginCount: 5, interaction: "open-settings", durationMs: 150 },
    { pluginCount: 10, interaction: "open-settings", durationMs: 180 },
  ];
}

// 真实包口径与 web-perf-matrix.mjs、pluginCatalogBench/r08RealPluginPerf 对齐：
// plugin/ 缓存 + 官方 fixture（scripts/rsi/perf/fixtures/agent-identity），按 manifest.plugin.id 计数。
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

function countRealPlugins(): number {
  const root = resolve(process.cwd(), "..");
  const roots = [resolve(root, "plugin"), resolve(root, "scripts/rsi/perf/fixtures/agent-identity")].filter((dir) =>
    existsSync(dir)
  );
  const found = new Set<string>();
  const walk = (dir: string) => {
    for (const entry of readdirSync(dir, { withFileTypes: true })) {
      const full = join(dir, entry.name);
      if (entry.isDirectory()) {
        walk(full);
        continue;
      }
      if (!entry.name.endsWith(".amitiax")) continue;
      found.add(manifestIdOf(readManifest(full)) ?? stripVersion(entry.name));
    }
  };
  for (const dir of roots) walk(dir);
  return found.size;
}

describe("复杂 UI 插件规模基准", () => {
  it("0 插件基线可汇总", () => {
    expect(summarizeInteractions(samples(), 0)).toMatchObject({ samples: 2, p50: 90, p95: 100, withinBudget: true });
  });

  it("1/3/5/10 档分别汇总", () => {
    expect(summarizeInteractions(samples(), 1).p95).toBe(110);
    expect(summarizeInteractions(samples(), 3).p95).toBe(130);
    expect(summarizeInteractions(samples(), 5).p95).toBe(150);
    expect(summarizeInteractions(samples(), 10).p95).toBe(180);
  });

  it("空样本不被当作达标", () => {
    expect(summarizeInteractions(samples(), 7)).toMatchObject({ samples: 0, withinBudget: false, inpHitRate: 0 });
  });

  it("相对 0 插件基线比较", () => {
    const baseline = summarizeInteractions(samples(), 0);
    expect(compareToBaseline(baseline, summarizeInteractions(samples(), 3))).toEqual({ ratio: 1.3, ok: true });
    expect(compareToBaseline(baseline, summarizeInteractions(samples(), 10)).ok).toBe(false);
    expect(compareToBaseline(summarizeInteractions([], 0), baseline).ok).toBe(false);
  });

  it("INP 阈值内才达标", () => {
    const slow = summarizeInteractions([{ pluginCount: 1, interaction: "x", durationMs: INP_THRESHOLD_MS + 1 }], 1);
    expect(slow.withinBudget).toBe(false);
    expect(INP_THRESHOLD_MS).toBe(200);
    expect(RELATIVE_BUDGET).toBe(1.5);
  });

  it("真实插件矩阵只测已有档位", () => {
    expect(planRealPluginMatrix(4)).toEqual({ observed: 4, measured: [1, 3], blocked: [5, 10] });
    expect(planRealPluginMatrix(0)).toEqual({ observed: 0, measured: [], blocked: [1, 3, 5, 10] });
    expect(() => planRealPluginMatrix(-1)).toThrow(/non-negative/);
  });

  it("非法样本被逐条列出", () => {
    const problems = assertIllegalSamples([
      { pluginCount: -1, interaction: "x", durationMs: 1 },
      { pluginCount: 1, interaction: " ", durationMs: -5 },
    ]);
    expect(problems.some((problem) => problem.includes("invalid pluginCount"))).toBe(true);
    expect(problems.some((problem) => problem.includes("invalid duration"))).toBe(true);
    expect(problems.some((problem) => problem.includes("empty interaction"))).toBe(true);
    expect(assertIllegalSamples(samples())).toEqual([]);
  });

  it("重复请求只执行一次", () => {
    expect(duplicateRequestGuard(["open", "open", "send"])).toEqual({ accepted: ["open", "send"], duplicates: ["open"] });
  });

  it("P95 用上取整位置", () => {
    const result = summarizeInteractions(
      Array.from({ length: 20 }, (_, index) => ({ pluginCount: 1, interaction: "x", durationMs: index + 1 })),
      1
    );
    expect(result.p95).toBe(19);
  });

  it("结论文档落盘并标注真实插件缺口", () => {
    const observed = countRealPlugins();
    const baseline = summarizeInteractions(samples(), 0);
    const matrix = planRealPluginMatrix(observed);
    const report = {
      schemaVersion: 1,
      generatedAt: new Date().toISOString(),
      environment: "synthetic-fixture",
      provenance: {
        samples: "constant InteractionSample literals; not a measurement",
        realPluginSource: "disk .amitiax discovery",
        measuredTiersRequireFullStack: true
      },
      baseline,
      candidates: matrix.measured.map((count) => summarizeInteractions(samples(), count)),
      realPlugins: matrix
    };
    const target = resolve(process.cwd(), "..", "artifacts", "rsi", "m10-s11");
    mkdirSync(target, { recursive: true });
    writeFileSync(resolve(target, "complex-ui.json"), `${JSON.stringify(report, null, 2)}\n`);
    expect(report.realPlugins.blocked).toEqual([1, 3, 5, 10].filter((count) => count > observed));
    expect(report.candidates).toHaveLength(matrix.measured.length);
    expect(report.provenance.samples).toContain("not a measurement");
  });
});
