export interface WindowOptions {
  pageSize: number;
  windowSize: number;
  overscan?: number;
}

export interface WindowSlice {
  page: number;
  pageCount: number;
  start: number;
  end: number;
  offset: number;
  total: number;
}

export interface PluginListEvent {
  pluginIds?: readonly string[];
  pageIds?: readonly string[];
  kind?: string;
}

export type PluginListListener = (event: PluginListEvent, patch: PluginListPatch) => void;

export interface PluginListPatch {
  pageId: string;
  pluginIds: readonly string[];
  kind: string;
  full: false;
}

export class PluginListWindowError extends Error {
  readonly field: string;

  constructor(field: string, message: string) {
    super(message);
    this.name = "PluginListWindowError";
    this.field = field;
  }
}

function positiveInteger(value: number, field: string): number {
  if (!Number.isInteger(value) || value < 1) throw new PluginListWindowError(field, `${field} must be a positive integer`);
  return value;
}

export class PluginListWindow {
  readonly pageSize: number;
  readonly windowSize: number;
  readonly overscan: number;
  private totalValue = 0;
  private pageValue = 0;

  constructor(options: WindowOptions) {
    this.pageSize = positiveInteger(options.pageSize, "pageSize");
    this.windowSize = positiveInteger(options.windowSize, "windowSize");
    this.overscan = options.overscan === undefined ? 0 : Math.max(0, Math.floor(options.overscan));
    if (this.windowSize > this.pageSize) throw new PluginListWindowError("windowSize", "windowSize must not exceed pageSize");
  }

  setTotal(total: number): void {
    if (!Number.isInteger(total) || total < 0) throw new PluginListWindowError("total", "total must be a non-negative integer");
    this.totalValue = total;
    const last = this.pageCount() - 1;
    if (this.pageValue > last) this.pageValue = Math.max(0, last);
  }

  total(): number {
    return this.totalValue;
  }

  page(): number {
    return this.pageValue;
  }

  pageCount(): number {
    return this.totalValue === 0 ? 0 : Math.ceil(this.totalValue / this.pageSize);
  }

  setPage(page: number): void {
    if (!Number.isInteger(page) || page < 0) throw new PluginListWindowError("page", "page must be a non-negative integer");
    const last = Math.max(0, this.pageCount() - 1);
    this.pageValue = Math.min(page, last);
  }

  slice(): WindowSlice {
    const start = this.pageValue * this.pageSize;
    const end = Math.min(start + this.windowSize, this.totalValue);
    const offset = Math.max(0, start - this.overscan);
    return {
      page: this.pageValue,
      pageCount: this.pageCount(),
      start: Math.max(0, start),
      end: Math.max(start, end),
      offset,
      total: this.totalValue
    };
  }
}

interface Subscription {
  pageId: string;
  listener: PluginListListener;
}

export class PluginListChannel {
  private readonly subscriptions = new Set<Subscription>();
  private readonly byPage = new Map<string, Set<Subscription>>();

  subscribe(pageId: string, listener: PluginListListener): () => void {
    const page = String(pageId ?? "").trim();
    if (!page) throw new PluginListWindowError("pageId", "pageId is empty");
    if (typeof listener !== "function") throw new PluginListWindowError("listener", "listener must be a function");
    const subscription: Subscription = { pageId: page, listener };
    this.subscriptions.add(subscription);
    const bucket = this.byPage.get(page) ?? new Set<Subscription>();
    bucket.add(subscription);
    this.byPage.set(page, bucket);
    return () => this.remove(subscription);
  }

  private remove(subscription: Subscription): void {
    if (!this.subscriptions.delete(subscription)) return;
    const bucket = this.byPage.get(subscription.pageId);
    if (!bucket) return;
    bucket.delete(subscription);
    if (bucket.size === 0) this.byPage.delete(subscription.pageId);
  }

  listenerCount(pageId?: string): number {
    if (pageId === undefined) return this.subscriptions.size;
    return this.byPage.get(pageId)?.size ?? 0;
  }

  publish(event: PluginListEvent): number {
    const pageIds = Array.isArray(event.pageIds) ? event.pageIds.map(String).filter(Boolean) : [];
    const pluginIds = Array.isArray(event.pluginIds) ? event.pluginIds.map(String) : [];
    const kind = String(event.kind ?? "update");
    let delivered = 0;
    if (pageIds.length === 0) {
      for (const subscription of [...this.subscriptions]) {
        if (this.deliver(subscription, event, { pageId: subscription.pageId, pluginIds, kind, full: false })) delivered += 1;
      }
      return delivered;
    }
    const seen = new Set<Subscription>();
    for (const pageId of pageIds) {
      const bucket = this.byPage.get(pageId);
      if (!bucket) continue;
      for (const subscription of [...bucket]) {
        if (seen.has(subscription)) continue;
        seen.add(subscription);
        if (this.deliver(subscription, event, { pageId, pluginIds, kind, full: false })) delivered += 1;
      }
    }
    return delivered;
  }

  private deliver(subscription: Subscription, event: PluginListEvent, patch: PluginListPatch): boolean {
    try {
      subscription.listener(event, patch);
      return true;
    } catch (error) {
      queueMicrotask(() => {
        console.error("[original-error]", error);
      });
      return false;
    }
  }

  disposeAll(): void {
    this.subscriptions.clear();
    this.byPage.clear();
  }
}

export class PluginPageBinding {
  private readonly channel: PluginListChannel;
  private release: (() => void) | null = null;

  constructor(channel: PluginListChannel) {
    this.channel = channel;
  }

  bind(pageId: string, listener: PluginListListener): void {
    this.release?.();
    this.release = this.channel.subscribe(pageId, listener);
  }

  leave(): void {
    this.release?.();
    this.release = null;
  }

  active(): boolean {
    return this.release !== null;
  }
}
