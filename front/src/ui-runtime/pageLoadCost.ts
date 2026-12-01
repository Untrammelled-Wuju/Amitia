export type ChunkKind = "core" | "plugin";

export interface ChunkEntry {
  file: string;
  bytes: number;
  kind: ChunkKind;
}

export interface ChunkManifest {
  coreBytes: number;
  pluginBytes: number;
  coreDigest: string;
  files: number;
  plugins: number;
}

export class PageLoadCostError extends Error {
  readonly field: string;

  constructor(field: string, message: string) {
    super(message);
    this.name = "PageLoadCostError";
    this.field = field;
  }
}

function assertEntry(entry: ChunkEntry): void {
  if (!entry.file || !entry.file.trim()) throw new PageLoadCostError("file", "chunk file is empty");
  if (!Number.isInteger(entry.bytes) || entry.bytes < 0) throw new PageLoadCostError("bytes", `chunk ${entry.file} has invalid bytes`);
  if (entry.kind !== "core" && entry.kind !== "plugin") throw new PageLoadCostError("kind", `chunk ${entry.file} has invalid kind`);
}

function digestOf(entries: readonly ChunkEntry[]): string {
  const body = entries
    .map((entry) => `${entry.file}:${entry.bytes}`)
    .sort()
    .join("|");
  let hash = 2166136261;
  for (let index = 0; index < body.length; index += 1) {
    hash ^= body.charCodeAt(index);
    hash = Math.imul(hash, 16777619);
  }
  return (hash >>> 0).toString(16).padStart(8, "0");
}

export function buildChunkManifest(entries: readonly ChunkEntry[]): ChunkManifest {
  let coreBytes = 0;
  let pluginBytes = 0;
  let plugins = 0;
  const core: ChunkEntry[] = [];
  for (const entry of entries) {
    assertEntry(entry);
    if (entry.kind === "plugin") {
      pluginBytes += entry.bytes;
      plugins += 1;
      continue;
    }
    coreBytes += entry.bytes;
    core.push(entry);
  }
  return {
    coreBytes,
    pluginBytes,
    coreDigest: digestOf(core),
    files: core.length,
    plugins
  };
}

export function installPlugin(manifest: ChunkManifest, plugin: ChunkEntry): ChunkManifest {
  if (plugin.kind !== "plugin") throw new PageLoadCostError("kind", "installed chunk must be a plugin chunk");
  assertEntry(plugin);
  return {
    ...manifest,
    pluginBytes: manifest.pluginBytes + plugin.bytes,
    plugins: manifest.plugins + 1
  };
}

export function classifyChunk(file: string): ChunkKind {
  return /(^|[/_-])(provider|extension|plugin)([/_.-]|$)/i.test(file) ? "plugin" : "core";
}

export function p95(samples: readonly number[]): number {
  if (samples.length === 0) return 0;
  for (const sample of samples) {
    if (typeof sample !== "number" || Number.isNaN(sample) || sample < 0) {
      throw new PageLoadCostError("samples", "latency samples must be non-negative numbers");
    }
  }
  const sorted = [...samples].sort((left, right) => left - right);
  const index = Math.min(sorted.length - 1, Math.ceil(sorted.length * 0.95) - 1);
  return Number(sorted[index].toFixed(3));
}

export interface RouteSwitchReport {
  samples: number;
  p50: number;
  p95: number;
  thresholdMs: number;
  withinSlo: boolean;
}

export function routeSwitchReport(samples: readonly number[], thresholdMs = 16.7): RouteSwitchReport {
  if (samples.length === 0) throw new PageLoadCostError("samples", "route switch needs at least one sample");
  const sorted = [...samples].sort((left, right) => left - right);
  const p50 = sorted[Math.min(sorted.length - 1, Math.floor((sorted.length - 1) * 0.5))];
  const value = p95(samples);
  return {
    samples: samples.length,
    p50: Number(p50.toFixed(3)),
    p95: value,
    thresholdMs,
    withinSlo: value <= thresholdMs
  };
}
