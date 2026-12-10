import { PageModuleLoader, type PageLoadResult, type PageLoaderOptions } from "./pageProviderLoader";
import type { PageModuleDescriptor } from "./pageModuleRuntime";
import { PluginListChannel, PluginListWindow, type PluginListEvent, type WindowSlice } from "./pluginListWindow";

export type PluginPageResourceKind = "subscription" | "timer" | "cache" | "listener";

export interface PluginPageMetadata {
  pageId: string;
  extensionId: string;
  title: string;
  kind: string;
  route: string;
  priority: number;
  providerId?: string;
  generation?: number;
  entryPath?: string;
  entryHash?: string;
  moduleToken?: string;
}

export interface PluginPageContributionLike {
  contributionId?: string;
  extensionId?: string;
  title?: string;
  kind?: string;
  ordering?: number;
  priority?: number;
  providerId?: string;
  generation?: number;
  entryPath?: string;
  schemaPath?: string;
  visible?: boolean;
  effective?: boolean;
  enabled?: boolean;
  runtimeReady?: boolean;
}

/**
 * Plugin list entries are metadata first: the host resolves identities and
 * routes without instantiating a single page component. Components are only
 * materialized by PluginPageCatalog.materialize for the active window.
 */
export function metadataFromContribution(
  contribution: PluginPageContributionLike,
  route: string,
): PluginPageMetadata | null {
  const pageId = String(contribution.contributionId ?? "").trim();
  const extensionId = String(contribution.extensionId ?? "").trim();
  if (!pageId || !extensionId) return null;
  return {
    pageId,
    extensionId,
    title: String(contribution.title ?? pageId),
    kind: String(contribution.kind ?? "schema_page"),
    route,
    priority: Number(contribution.priority ?? contribution.ordering ?? 0) || 0,
    providerId: contribution.providerId?.trim() || undefined,
    generation: contribution.generation,
    entryPath: contribution.entryPath?.trim() || undefined,
    entryHash: undefined,
    moduleToken: undefined,
  };
}

export class PluginPageResourceError extends Error {
  readonly pageId: string;
  readonly failures: readonly unknown[];

  constructor(pageId: string, failures: readonly unknown[]) {
    super(`page ${pageId} failed to release ${failures.length} resource(s)`);
    this.name = "PluginPageResourceError";
    this.pageId = pageId;
    this.failures = failures;
  }
}

interface ResourceRecord {
  kind: PluginPageResourceKind;
  label: string;
  dispose: () => void | Promise<void>;
  released: boolean;
}

export interface PluginPageReleaseReport {
  pageId: string;
  released: number;
  failures: unknown[];
}

function normalizedPageId(pageId: string): string {
  const key = String(pageId ?? "").trim();
  if (!key) throw new Error("page id is required");
  return key;
}

/**
 * Per-page resource ledger. Every subscription, timer, cache and global
 * listener a plugin page acquires must be registered here so that leaving the
 * page releases exactly those resources. Original errors are preserved in the
 * release report instead of being swallowed.
 */
export class PluginPageResourceRegistry {
  private readonly pages = new Map<string, Set<ResourceRecord>>();

  register(
    pageId: string,
    kind: PluginPageResourceKind,
    label: string,
    dispose: () => void | Promise<void>,
  ): () => void {
    const key = normalizedPageId(pageId);
    if (typeof dispose !== "function") {
      throw new PluginPageResourceError(key, [new Error(`resource ${label} dispose must be a function`)]);
    }
    const record: ResourceRecord = { kind, label: String(label ?? ""), dispose, released: false };
    const bucket = this.pages.get(key) ?? new Set<ResourceRecord>();
    bucket.add(record);
    this.pages.set(key, bucket);
    let released = false;
    return () => {
      if (released || record.released) return;
      released = true;
      record.released = true;
      bucket.delete(record);
      if (bucket.size === 0) this.pages.delete(key);
      const outcome = record.dispose();
      if (outcome && typeof (outcome as PromiseLike<unknown>).then === "function") {
        (outcome as Promise<unknown>).catch((error) => {
          console.error("[original-error]", error);
        });
      }
    };
  }

  liveCount(pageId?: string): number {
    if (pageId === undefined) {
      let total = 0;
      for (const bucket of this.pages.values()) {
        for (const record of bucket) if (!record.released) total += 1;
      }
      return total;
    }
    const bucket = this.pages.get(normalizedPageId(pageId));
    if (!bucket) return 0;
    let total = 0;
    for (const record of bucket) if (!record.released) total += 1;
    return total;
  }

  async releasePage(pageId: string): Promise<PluginPageReleaseReport> {
    const key = normalizedPageId(pageId);
    const bucket = this.pages.get(key);
    const failures: unknown[] = [];
    let released = 0;
    if (bucket) {
      for (const record of [...bucket]) {
        if (record.released) continue;
        record.released = true;
        released += 1;
        try {
          await record.dispose();
        } catch (error) {
          failures.push(error);
        }
      }
      this.pages.delete(key);
    }
    return { pageId: key, released, failures };
  }

  async releaseAll(): Promise<PluginPageReleaseReport[]> {
    const reports: PluginPageReleaseReport[] = [];
    for (const key of [...this.pages.keys()]) {
      reports.push(await this.releasePage(key));
    }
    return reports;
  }

  assertReleased(pageId: string): void {
    const bucket = this.pages.get(normalizedPageId(pageId));
    if (bucket && bucket.size > 0) {
      throw new PluginPageResourceError(pageId, [`page ${pageId} still holds ${bucket.size} resource(s)`]);
    }
  }

  leakReport(): Record<string, number> {
    const report: Record<string, number> = {};
    for (const [pageId, bucket] of this.pages.entries()) {
      const live = [...bucket].filter((record) => !record.released).length;
      if (live > 0) report[pageId] = live;
    }
    return report;
  }
}

function descriptorFor(metadata: PluginPageMetadata): PageModuleDescriptor {
  return {
    extensionId: metadata.extensionId,
    pageId: metadata.pageId,
    generation: metadata.generation ?? 1,
    entryPath: metadata.entryPath ?? "",
    entryHash: metadata.entryHash,
    moduleToken: metadata.moduleToken,
  };
}

export interface PluginPageCatalogOptions {
  pageSize?: number;
  windowSize?: number;
  overscan?: number;
  loader?: PageModuleLoader;
  resolveURL?: PageLoaderOptions["resolveURL"];
  importModule?: PageLoaderOptions["importModule"];
  cacheLimit?: number;
}

export interface PluginPageCatalogStats {
  total: number;
  planned: number;
  materialized: number;
  imported: number;
  cacheHits: number;
  failures: number;
  evictions: number;
  cached: number;
}

/**
 * Metadata-only catalog with a paged render window. Planning never imports a
 * module; materialize() imports only the requested page, so hundreds of
 * installed plugins stay uninstantiated until their window is on screen.
 */
export class PluginPageCatalog {
  private readonly window: PluginListWindow;
  private readonly loader: PageModuleLoader;
  private items: PluginPageMetadata[] = [];
  private readonly materialized = new Set<string>();

  constructor(items: readonly PluginPageMetadata[] = [], options: PluginPageCatalogOptions = {}) {
    const pageSize = options.pageSize ?? 20;
    const windowSize = options.windowSize ?? pageSize;
    this.window = new PluginListWindow({ pageSize, windowSize, overscan: options.overscan });
    this.loader = options.loader ?? new PageModuleLoader({
      resolveURL: options.resolveURL,
      importModule: options.importModule,
      cacheLimit: options.cacheLimit ?? 1,
    });
    this.setItems(items);
  }

  setItems(items: readonly PluginPageMetadata[]): void {
    this.items = [...items];
    this.window.setTotal(this.items.length);
  }

  setPage(page: number): void {
    this.window.setPage(page);
  }

  page(): number {
    return this.window.page();
  }

  pageCount(): number {
    return this.window.pageCount();
  }

  slice(): WindowSlice {
    return this.window.slice();
  }

  /** Metadata rows in the current window only. */
  pageItems(): PluginPageMetadata[] {
    const slice = this.window.slice();
    if (slice.end <= slice.start) return [];
    return this.items.slice(slice.start, slice.end);
  }

  allItems(): PluginPageMetadata[] {
    return [...this.items];
  }

  async materialize(metadata: PluginPageMetadata): Promise<PageLoadResult> {
    this.materialized.add(metadata.pageId);
    return this.loader.load(descriptorFor(metadata));
  }

  get materializedCount(): number {
    return this.materialized.size;
  }

  stats(): PluginPageCatalogStats {
    const loaderStats = this.loader.stats();
    return {
      total: this.items.length,
      planned: loaderStats.planned,
      materialized: this.materialized.size,
      imported: loaderStats.imported,
      cacheHits: loaderStats.cacheHits,
      failures: loaderStats.failures,
      evictions: loaderStats.evictions,
      cached: loaderStats.cached,
    };
  }
}

export const pluginPageEventBus = new PluginListChannel();

export function publishPluginPageEvent(event: PluginListEvent): number {
  return pluginPageEventBus.publish(event);
}

export function subscribePluginPageEvent(
  pageId: string,
  listener: (event: PluginListEvent, patch: { pageId: string; pluginIds: readonly string[]; kind: string; full: false }) => void,
): () => void {
  return pluginPageEventBus.subscribe(pageId, listener);
}
