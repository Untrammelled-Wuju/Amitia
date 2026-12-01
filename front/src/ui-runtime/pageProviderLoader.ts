import { markRaw, type Component } from "vue";
import { pageModuleURL, type PageModuleDescriptor } from "./pageModuleRuntime";
import type { UIProviderDefinition } from "./types";

export type PageLoadOutcome = "imported" | "cache_hit" | "degraded" | "failed";

export interface PagePlan {
  key: string;
  extensionId: string;
  pageId: string;
  generation: number;
  entryPath: string;
  entryHash: string;
}

export interface PageLoadResult {
  key: string;
  component: Component | null;
  degraded: boolean;
  error?: unknown;
}

export interface PageLoadEvent {
  key: string;
  outcome: PageLoadOutcome;
  at: number;
  error?: unknown;
}

export interface PageLoaderStats {
  planned: number;
  imported: number;
  cacheHits: number;
  failures: number;
  evictions: number;
  cached: number;
}

export interface PageLoaderOptions {
  resolveURL?: (descriptor: PageModuleDescriptor) => Promise<string>;
  importModule?: (url: string) => Promise<unknown>;
  cacheLimit?: number;
  now?: () => number;
}

export const PAGE_DESCRIPTOR_INVALID = "页面描述缺少扩展、页面、入口或访问令牌";

interface CacheEntry {
  key: string;
  pageKey: string;
  component: Component;
  loadedAt: number;
}

function pageKeyOf(descriptor: PageModuleDescriptor): string {
  return `${descriptor.extensionId}:${descriptor.pageId}`;
}

export function pagePlanKey(descriptor: PageModuleDescriptor): string {
  return [
    descriptor.extensionId,
    descriptor.pageId,
    descriptor.generation,
    descriptor.entryPath,
    descriptor.entryHash ?? ""
  ].join(":");
}

function normalizeDescriptor(descriptor: PageModuleDescriptor): PageModuleDescriptor {
  return {
    ...descriptor,
    extensionId: String(descriptor.extensionId ?? "").trim(),
    pageId: String(descriptor.pageId ?? "").trim(),
    entryPath: String(descriptor.entryPath ?? "").replace(/^\/+/, "").trim(),
    moduleToken: String(descriptor.moduleToken ?? "").trim(),
    entryHash: descriptor.entryHash ? String(descriptor.entryHash).trim() : undefined
  };
}

export function validatePageDescriptor(descriptor: PageModuleDescriptor): string[] {
  const value = normalizeDescriptor(descriptor);
  const problems: string[] = [];
  if (!value.extensionId) problems.push("extensionId is empty");
  if (!value.pageId) problems.push("pageId is empty");
  if (!value.entryPath) problems.push("entryPath is empty");
  if (!value.moduleToken) problems.push("moduleToken is empty");
  return problems;
}

export function describePagePlan(descriptor: PageModuleDescriptor): PagePlan {
  const problems = validatePageDescriptor(descriptor);
  if (problems.length > 0) throw new Error(`${PAGE_DESCRIPTOR_INVALID}: ${problems.join(", ")}`);
  const value = normalizeDescriptor(descriptor);
  return {
    key: pagePlanKey(value),
    extensionId: value.extensionId,
    pageId: value.pageId,
    generation: value.generation,
    entryPath: value.entryPath,
    entryHash: value.entryHash ?? ""
  };
}

export function describePageCatalog(descriptors: readonly PageModuleDescriptor[]): PagePlan[] {
  return descriptors.map((descriptor) => describePagePlan(descriptor));
}

export interface ProviderPageEntryDescriptor {
  providerId: string;
  extensionId: string;
  entryType: string;
  entryPath: string;
  schemaPath?: string;
  requiresModule: boolean;
}

export function describeProviderPageEntry(
  provider: UIProviderDefinition,
  platform: string
): ProviderPageEntryDescriptor | null {
  if (!provider.enabled || provider.capability !== "page.provider") return null;
  const entry = provider.entries?.[platform] ?? provider.entries?.["*"];
  if (!entry) return null;
  const entryType = String(entry.type ?? "");
  const entryPath = String(entry.path ?? "").trim();
  return {
    providerId: provider.providerId,
    extensionId: provider.extensionId,
    entryType,
    entryPath,
    schemaPath: entry.schemaPath ? String(entry.schemaPath) : undefined,
    requiresModule: entryType === "web_module" && entryPath.length > 0
  };
}

export class PageModuleLoader {
  private readonly resolveURL: (descriptor: PageModuleDescriptor) => Promise<string>;
  private readonly importModule: (url: string) => Promise<unknown>;
  private readonly cacheLimit: number;
  private readonly now: () => number;
  private readonly cache = new Map<string, CacheEntry>();
  private readonly lastGood = new Map<string, CacheEntry>();
  private readonly inflight = new Map<string, Promise<PageLoadResult>>();
  private readonly events: PageLoadEvent[] = [];
  private statsValue = { planned: 0, imported: 0, cacheHits: 0, failures: 0, evictions: 0 };

  constructor(options: PageLoaderOptions = {}) {
    this.resolveURL = options.resolveURL ?? pageModuleURL;
    this.importModule = options.importModule ?? ((url: string) => import(/* @vite-ignore */ url));
    this.cacheLimit = Math.max(1, options.cacheLimit ?? 1);
    this.now = options.now ?? (() => Date.now());
  }

  plan(descriptor: PageModuleDescriptor): PagePlan {
    this.statsValue.planned += 1;
    return describePagePlan(descriptor);
  }

  planAll(descriptors: readonly PageModuleDescriptor[]): PagePlan[] {
    return descriptors.map((descriptor) => this.plan(descriptor));
  }

  stats(): PageLoaderStats {
    return { ...this.statsValue, cached: this.cache.size };
  }

  loadLog(): PageLoadEvent[] {
    return this.events.map((event) => ({ ...event }));
  }

  invalidate(key: string): void {
    this.cache.delete(key);
  }

  private record(key: string, outcome: PageLoadOutcome, error?: unknown): void {
    this.events.push({ key, outcome, at: this.now(), error });
  }

  private evictOthers(keep: string): void {
    for (const key of [...this.cache.keys()]) {
      if (key === keep) continue;
      this.cache.delete(key);
      this.statsValue.evictions += 1;
    }
  }

  load(descriptor: PageModuleDescriptor): Promise<PageLoadResult> {
    const plan = this.plan(descriptor);
    const cached = this.cache.get(plan.key);
    if (cached) {
      this.statsValue.cacheHits += 1;
      this.record(plan.key, "cache_hit");
      return Promise.resolve({ key: plan.key, component: cached.component, degraded: false });
    }
    const pending = this.inflight.get(plan.key);
    if (pending) return pending;
    const task = this.importPage(normalizeDescriptor(descriptor), plan);
    this.inflight.set(plan.key, task);
    return task.finally(() => {
      this.inflight.delete(plan.key);
    });
  }

  private async importPage(descriptor: PageModuleDescriptor, plan: PagePlan): Promise<PageLoadResult> {
    const pageKey = pageKeyOf(descriptor);
    try {
      const url = await this.resolveURL(descriptor);
      const loaded = await this.importModule(url);
      const exported = (loaded as { default?: unknown })?.default ?? loaded;
      if (!exported || (typeof exported !== "object" && typeof exported !== "function")) {
        throw new Error(`页面 ${descriptor.extensionId}/${descriptor.pageId} 未导出内容`);
      }
      const component = markRaw(exported as Component);
      const entry: CacheEntry = { key: plan.key, pageKey, component, loadedAt: this.now() };
      this.cache.set(plan.key, entry);
      this.lastGood.set(pageKey, entry);
      this.statsValue.imported += 1;
      this.evictOthers(plan.key);
      this.record(plan.key, "imported");
      return { key: plan.key, component, degraded: false };
    } catch (error) {
      this.statsValue.failures += 1;
      const previous = this.lastGood.get(pageKey);
      if (previous) {
        this.record(plan.key, "degraded", error);
        return { key: plan.key, component: previous.component, degraded: true, error };
      }
      this.record(plan.key, "failed", error);
      return { key: plan.key, component: null, degraded: true, error };
    }
  }
}
