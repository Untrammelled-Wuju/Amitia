import { spawnSync } from "node:child_process";
import { existsSync, mkdirSync, readdirSync, writeFileSync } from "node:fs";
import { join, resolve } from "node:path";
import { describe, expect, it } from "vitest";
import { PageModuleLoader } from "../ui-runtime/pageProviderLoader";
import type { PageModuleDescriptor } from "../ui-runtime/pageModuleRuntime";
import { PluginListWindow } from "../ui-runtime/pluginListWindow";

interface RealPackage {
  id: string;
  file: string;
  absolutePath: string;
  manifest: Record<string, unknown> | null;
  rank: number;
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

// manifest.plugin.id 为权威 id；旧版清单只有 extension.id 时同样视为权威 id。
function manifestIdOf(manifest: Record<string, unknown> | null): string | null {
  for (const key of ["plugin", "extension"] as const) {
    const section = manifest?.[key];
    if (!section || typeof section !== "object") continue;
    const id = (section as Record<string, unknown>).id;
    if (typeof id === "string" && id) return id;
  }
  return null;
}

// 真实包口径与 web-perf-matrix.mjs、pluginCatalogBench/complexUiBench 对齐：
// plugin/ 缓存 + 官方 fixture（scripts/rsi/perf/fixtures/agent-identity），按 manifest id 去重，文件名仅在无 id 时兜底。
function realPackageSources(root: string): string[] {
  return [
    resolve(root, "plugin"),
    resolve(root, "scripts/rsi/perf/fixtures/agent-identity")
  ].filter((dir) => existsSync(dir));
}

function discoverPackages(root: string): RealPackage[] {
  const sources = realPackageSources(root);
  if (sources.length === 0) return [];
  const files: string[] = [];
  const walk = (dir: string) => {
    for (const entry of readdirSync(dir, { withFileTypes: true })) {
      const full = join(dir, entry.name);
      if (entry.isDirectory()) {
        walk(full);
        continue;
      }
      if (entry.name.endsWith(".amitiax")) files.push(full);
    }
  };
  for (const dir of sources) walk(dir);
  const latest = new Map<string, RealPackage>();
  for (const file of files) {
    const manifest = readManifest(file);
    const id = manifestIdOf(manifest) ?? stripVersion(file.split("/").pop() ?? "");
    const rank = sources.findIndex((dir) => file.startsWith(`${dir}/`));
    const previous = latest.get(id);
    if (!previous || rank < previous.rank || (rank === previous.rank && file > previous.absolutePath)) {
      latest.set(id, { id, file: file.slice(sources[0].length + 1), absolutePath: file, manifest, rank });
    }
  }
  return Array.from(latest.values()).sort((left, right) => left.rank - right.rank || (left.id < right.id ? -1 : left.id > right.id ? 1 : 0));
}

interface ManifestFacts {
  id: string;
  version: string;
  moduleCount: number;
  uiPageCount: number;
  manifestBytes: number;
}

function factsOf(pkg: RealPackage, manifest: Record<string, unknown> | null): ManifestFacts {
  const modules = Array.isArray(manifest?.modules) ? (manifest?.modules as Array<Record<string, unknown>>) : [];
  let uiPageCount = 0;
  for (const module of modules) {
    const contributions = Array.isArray(module.contributions) ? (module.contributions as Array<Record<string, unknown>>) : [];
    uiPageCount += contributions.filter((contribution) => contribution.kind === "ui_page").length;
  }
  const serialized = manifest ? JSON.stringify(manifest) : "";
  return {
    id: pkg.id,
    version: typeof manifest?.plugin === "object" && manifest?.plugin !== null && "version" in (manifest?.plugin as Record<string, unknown>)
      ? String((manifest?.plugin as Record<string, unknown>).version)
      : "unknown",
    moduleCount: modules.length,
    uiPageCount,
    manifestBytes: Buffer.byteLength(serialized, "utf8")
  };
}

function descriptorsOf(pkgs: readonly RealPackage[], manifests: ReadonlyMap<string, Record<string, unknown> | null>): PageModuleDescriptor[] {
  const descriptors: PageModuleDescriptor[] = [];
  for (const pkg of pkgs) {
    const manifest = manifests.get(pkg.id);
    if (!manifest) continue;
    const modules = Array.isArray(manifest.modules) ? (manifest.modules as Array<Record<string, unknown>>) : [];
    for (const module of modules) {
      const contributions = Array.isArray(module.contributions) ? (module.contributions as Array<Record<string, unknown>>) : [];
      for (const contribution of contributions) {
        if (contribution.kind !== "ui_page") continue;
        const spec = contribution.spec as Record<string, unknown> | undefined;
        const entry = spec?.entry as Record<string, unknown> | undefined;
        const plugin = manifest.plugin as Record<string, unknown> | undefined;
        const extensionId = String(spec?.extension_id ?? plugin?.id ?? pkg.id);
        const pageId = String(spec?.contribution_id ?? contribution.id ?? `${pkg.id}:${descriptors.length}`);
        const entryPath = String(entry?.schema_path ?? `modules/${String(module.id)}/desktop/index.schema.json`);
        const entryHash = String(entry?.content_hash ?? contribution.id ?? pageId);
        descriptors.push({
          extensionId,
          pageId,
          generation: 1,
          entryPath,
          entryHash,
          moduleToken: `${extensionId}:${pageId}`
        });
      }
    }
  }
  return descriptors;
}

function now(): number {
  return performance.now();
}

function heapUsed(): number | null {
  const runtime = globalThis as { process?: { memoryUsage?: () => { heapUsed: number } } };
  try {
    return runtime.process?.memoryUsage?.().heapUsed ?? null;
  } catch {
    return null;
  }
}

interface RealTierRow {
  tier: number;
  kind: string;
  packages: string[];
  descriptors: number;
  planned: number;
  imported: number;
  planMs: number;
  sliceMs: number;
  windowItems: number;
  heapDeltaBytes: number | null;
  navigationBuildMs: number;
  navigationAverageUs: number;
  navigationHits: number;
  blockedReason: string | null;
}

function measureTier(tier: number, pkgs: readonly RealPackage[], manifests: ReadonlyMap<string, Record<string, unknown> | null>): RealTierRow {
  const selected = pkgs.slice(0, tier);
  const descriptors = descriptorsOf(selected, manifests);
  let imported = 0;
  const loader = new PageModuleLoader({
    resolveURL: async (descriptor) => `https://real.test/${descriptor.pageId}`,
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
  window.setTotal(descriptors.length);
  const sliceStart = now();
  const slice = window.slice();
  const sliceMs = now() - sliceStart;

  const routes = new Map(descriptors.map((descriptor, index) => [`/real/${descriptor.extensionId}/${descriptor.pageId}`, index]));
  const buildStarted = now();
  const table = new Map(descriptors.map((descriptor) => [`/real/${descriptor.extensionId}/${descriptor.pageId}`, descriptor.moduleToken]));
  const buildMs = now() - buildStarted;
  const targets = descriptors.slice(0, 10);
  const lookupStarted = now();
  let hits = 0;
  for (const descriptor of targets) {
    if (table.get(`/real/${descriptor.extensionId}/${descriptor.pageId}`) === descriptor.moduleToken) hits += 1;
  }
  const totalMs = now() - lookupStarted;

  return {
    tier,
    kind: "measured-real-metadata",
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
  };
}

describe("R08-05 真实插件包性能矩阵", () => {
  it("按磁盘真实包动态发现并测量 0/1/3/5/10 档", () => {
    const root = resolve(process.cwd(), "..");
    const packages = discoverPackages(root);
    const manifests = new Map(packages.map((pkg) => [pkg.id, pkg.manifest]));
    const facts = packages.map((pkg) => factsOf(pkg, manifests.get(pkg.id) ?? null));
    const tiers = [0, 1, 3, 5, 10];
    const rows = tiers.map((tier) => {
      if (tier > packages.length) {
        return {
          tier,
          kind: "blocked",
          packages: [] as string[],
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
          blockedReason: `disk packages=${packages.length} < tier=${tier}`
        };
      }
      return measureTier(tier, packages, manifests);
    });

    const report = {
      schemaVersion: 1,
      card: "R08-05",
      generatedAt: new Date().toISOString(),
      environment: "node-harness-real-package-metadata",
      source: realPackageSources(root).join("|"),
      packages: facts,
      tiers: rows,
      requiredTiers: tiers,
      blockedTiers: tiers.filter((tier) => tier > packages.length),
      runtimeStartup: { kind: "blocked", reason: "full-stack not running" },
      residentMemory: { kind: "blocked", reason: "full-stack not running" },
      chatInteraction: { kind: "blocked", reason: "full-stack not running" }
    };
    const target = resolve(process.cwd(), "..", "artifacts", "rsi", "r08-05");
    mkdirSync(target, { recursive: true });
    writeFileSync(resolve(target, "web-real-plugin-perf.json"), `${JSON.stringify(report, null, 2)}\n`);

    expect(rows).toHaveLength(5);
    expect(rows.map((row) => row.tier)).toEqual([0, 1, 3, 5, 10]);
    expect(rows.every((row) => row.imported === 0)).toBe(true);
    expect(
      rows
        .filter((row) => row.kind === "measured-real-metadata")
        .every((row) => row.windowItems === Math.min(20, row.descriptors))
    ).toBe(true);
    expect(rows.find((row) => row.tier === 10)?.kind).toBe(packages.length >= 10 ? "measured-real-metadata" : "blocked");
    expect(facts.length).toBe(packages.length);
    expect(facts.reduce((sum, fact) => sum + fact.uiPageCount, 0)).toBeGreaterThan(0);
  });
});
