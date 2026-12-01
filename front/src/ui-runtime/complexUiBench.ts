export interface InteractionSample {
  pluginCount: number;
  interaction: string;
  durationMs: number;
}

export interface InteractionBenchmark {
  pluginCount: number;
  samples: number;
  p50: number;
  p95: number;
  inpHitRate: number;
  thresholdMs: number;
  withinBudget: boolean;
}

export interface RealPluginMatrix {
  observed: number;
  measured: number[];
  blocked: number[];
}

export const INP_THRESHOLD_MS = 200;
export const RELATIVE_BUDGET = 1.5;

export function summarizeInteractions(samples: readonly InteractionSample[], pluginCount: number, thresholdMs = INP_THRESHOLD_MS): InteractionBenchmark {
  const subset = samples.filter((sample) => sample.pluginCount === pluginCount).map((sample) => sample.durationMs);
  if (subset.length === 0) {
    return { pluginCount, samples: 0, p50: 0, p95: 0, inpHitRate: 0, thresholdMs, withinBudget: false };
  }
  const sorted = [...subset].sort((left, right) => left - right);
  const at = (fraction: number) => sorted[Math.min(sorted.length - 1, Math.ceil(sorted.length * fraction) - 1)];
  const within = subset.filter((value) => value <= thresholdMs).length;
  return {
    pluginCount,
    samples: subset.length,
    p50: Number(at(0.5).toFixed(3)),
    p95: Number(at(0.95).toFixed(3)),
    inpHitRate: Number((within / subset.length).toFixed(4)),
    thresholdMs,
    withinBudget: at(0.95) <= thresholdMs,
  };
}

export function compareToBaseline(baseline: InteractionBenchmark, candidate: InteractionBenchmark, relativeBudget = RELATIVE_BUDGET): { ratio: number; ok: boolean } {
  if (baseline.p95 <= 0) return { ratio: Number.POSITIVE_INFINITY, ok: false };
  const ratio = Number((candidate.p95 / baseline.p95).toFixed(3));
  return { ratio, ok: ratio <= relativeBudget && candidate.withinBudget };
}

export function planRealPluginMatrix(observed: number, required: readonly number[] = [1, 3, 5, 10]): RealPluginMatrix {
  if (!Number.isInteger(observed) || observed < 0) throw new Error("observed plugin count must be a non-negative integer");
  return {
    observed,
    measured: required.filter((count) => count <= observed),
    blocked: required.filter((count) => count > observed),
  };
}

export function assertIllegalSamples(samples: readonly InteractionSample[]): string[] {
  const problems: string[] = [];
  for (const sample of samples) {
    if (!Number.isInteger(sample.pluginCount) || sample.pluginCount < 0) problems.push(`invalid pluginCount: ${sample.pluginCount}`);
    if (!Number.isFinite(sample.durationMs) || sample.durationMs < 0) problems.push(`invalid duration: ${sample.durationMs}`);
    if (!sample.interaction || !sample.interaction.trim()) problems.push("empty interaction name");
  }
  return problems;
}

export function duplicateRequestGuard(requests: readonly string[]): { accepted: string[]; duplicates: string[] } {
  const seen = new Set<string>();
  const accepted: string[] = [];
  const duplicates: string[] = [];
  for (const request of requests) {
    if (seen.has(request)) {
      duplicates.push(request);
      continue;
    }
    seen.add(request);
    accepted.push(request);
  }
  return { accepted, duplicates };
}
