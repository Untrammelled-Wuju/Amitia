import { describe, expect, it, vi } from "vitest";
import {
  PluginPageCatalog,
  PluginPageResourceError,
  PluginPageResourceRegistry,
  metadataFromContribution,
  pluginPageEventBus,
  publishPluginPageEvent,
  subscribePluginPageEvent,
} from "@/ui-runtime/pluginPageLifecycle";

function fixtures(count: number) {
  return Array.from({ length: count }, (_, index) => ({
    pageId: `page-${index}`,
    extensionId: `com.bench/ext-${index}`,
    title: `插件页面 ${index}`,
    kind: index % 2 === 0 ? "schema_page" : "web_page",
    route: `/extensions/page-${index}`,
    priority: index,
    generation: 1,
    entryPath: "desktop/index.js",
    entryHash: `hash-${index}`,
    moduleToken: `token-${index}`,
  }));
}

describe("插件页元数据与实例化分离", () => {
  it("数百条插件元数据只做规划，不导入任何页面", async () => {
    const catalog = new PluginPageCatalog(fixtures(500), {
      pageSize: 20,
      windowSize: 20,
      importModule: async () => ({ default: { name: "BenchPage" } }),
    });
    expect(catalog.allItems()).toHaveLength(500);
    expect(catalog.pageCount()).toBe(25);
    expect(catalog.pageItems()).toHaveLength(20);
    expect(catalog.stats().planned).toBe(0);
    expect(catalog.stats().imported).toBe(0);

    await catalog.materialize(catalog.pageItems()[0]!);
    expect(catalog.materializedCount).toBe(1);
    expect(catalog.stats().imported).toBe(1);

    catalog.setPage(24);
    expect(catalog.pageItems().map((item) => item.pageId)).toEqual(
      Array.from({ length: 20 }, (_, index) => `page-${480 + index}`),
    );
    await Promise.all(catalog.pageItems().map((item) => catalog.materialize(item)));
    expect(catalog.materializedCount).toBe(21);
    expect(catalog.stats().imported).toBe(21);
  });

  it("窗口只包含元数据，翻到哪页就只实例化哪页", async () => {
    const catalog = new PluginPageCatalog(fixtures(100), {
      pageSize: 10,
      windowSize: 10,
      importModule: async () => ({ default: { name: "Page" } }),
      cacheLimit: 100,
    });
    expect(catalog.pageItems().map((item) => item.pageId)).toEqual([
      "page-0", "page-1", "page-2", "page-3", "page-4", "page-5", "page-6", "page-7", "page-8", "page-9",
    ]);
    await Promise.all(catalog.pageItems().map((item) => catalog.materialize(item)));
    expect(catalog.stats().imported).toBe(10);
    catalog.setPage(9);
    await Promise.all(catalog.pageItems().map((item) => catalog.materialize(item)));
    expect(catalog.stats().imported).toBe(20);
    expect(catalog.materializedCount).toBe(20);
  });

  it("贡献点转元数据时丢弃组件形态，只保留身份与路由", () => {
    const metadata = metadataFromContribution({
      contributionId: "emote-page",
      extensionId: "com.amitia/emote",
      title: "表情包管理",
      kind: "schema_page",
      ordering: 7,
      visible: true,
      effective: true,
      enabled: true,
      runtimeReady: true,
    }, "/extensions/emote");
    expect(metadata).toEqual({
      pageId: "emote-page",
      extensionId: "com.amitia/emote",
      title: "表情包管理",
      kind: "schema_page",
      route: "/extensions/emote",
      priority: 7,
      providerId: undefined,
      generation: undefined,
      entryPath: undefined,
      entryHash: undefined,
      moduleToken: undefined,
    });
    expect(metadataFromContribution({ contributionId: "", extensionId: "x" }, "/x")).toBeNull();
  });

  it("按需加载失败时保留原始错误而不是静默吞掉", async () => {
    const failure = new Error("模块下载失败");
    const catalog = new PluginPageCatalog(fixtures(2), {
      importModule: async () => {
        throw failure;
      },
    });
    const result = await catalog.materialize(catalog.pageItems()[0]!);
    expect(result.degraded).toBe(true);
    expect(result.error).toBe(failure);
    expect(result.component).toBeNull();
    expect(catalog.stats().failures).toBe(1);
  });
});

describe("插件页资源释放账本", () => {
  it("退出页面释放全部订阅、计时器与监听器", async () => {
    const registry = new PluginPageResourceRegistry();
    const disposed: string[] = [];
    registry.register("ext/page-a", "timer", "poll", () => { disposed.push("timer"); });
    registry.register("ext/page-a", "subscription", "event-bus", () => { disposed.push("subscription"); });
    registry.register("ext/page-a", "listener", "window", () => { disposed.push("listener"); });
    registry.register("ext/page-a", "cache", "module", () => { disposed.push("cache"); });
    registry.register("ext/page-b", "timer", "poll-b", () => { disposed.push("other"); });
    expect(registry.liveCount()).toBe(5);
    expect(registry.liveCount("ext/page-a")).toBe(4);

    const report = await registry.releasePage("ext/page-a");
    expect(report.released).toBe(4);
    expect(report.failures).toEqual([]);
    expect(disposed).toEqual(["timer", "subscription", "listener", "cache"]);
    expect(registry.liveCount("ext/page-a")).toBe(0);
    expect(registry.leakReport()).toEqual({ "ext/page-b": 1 });
    expect(() => registry.assertReleased("ext/page-a")).not.toThrow();
    expect(() => registry.assertReleased("ext/page-b")).toThrow(PluginPageResourceError);
  });

  it("释放失败保留原始错误实例", async () => {
    const registry = new PluginPageResourceRegistry();
    const boom = new Error("close session failed");
    registry.register("ext/page", "subscription", "session", () => {
      throw boom;
    });
    const report = await registry.releasePage("ext/page");
    expect(report.released).toBe(1);
    expect(report.failures).toEqual([boom]);
    expect(report.failures[0]).toBe(boom);
  });

  it("重复释放同一资源不会重复执行", async () => {
    const registry = new PluginPageResourceRegistry();
    const dispose = vi.fn();
    const release = registry.register("ext/page", "timer", "poll", dispose);
    release();
    release();
    const report = await registry.releasePage("ext/page");
    expect(dispose).toHaveBeenCalledTimes(1);
    expect(report.released).toBe(0);
  });

  it("releaseAll 清空所有页面的资源", async () => {
    const registry = new PluginPageResourceRegistry();
    registry.register("a", "timer", "a", () => undefined);
    registry.register("b", "cache", "b", () => undefined);
    const reports = await registry.releaseAll();
    expect(reports.map((report) => report.pageId).sort()).toEqual(["a", "b"]);
    expect(registry.liveCount()).toBe(0);
    expect(registry.leakReport()).toEqual({});
  });

  it("空页面 id 被拒绝", () => {
    const registry = new PluginPageResourceRegistry();
    expect(() => registry.register(" ", "timer", "x", () => undefined)).toThrow(/page id is required/);
  });
});

describe("插件页增量事件通道", () => {
  it("页面事件只送达对应页面，退订即释放", () => {
    const pageA = vi.fn();
    const pageB = vi.fn();
    const releaseA = subscribePluginPageEvent("ext/page-a", pageA);
    subscribePluginPageEvent("ext/page-b", pageB);
    expect(publishPluginPageEvent({ pageIds: ["ext/page-a"], pluginIds: ["ext"], kind: "updated" })).toBe(1);
    expect(pageA).toHaveBeenCalledTimes(1);
    expect(pageB).not.toHaveBeenCalled();
    releaseA();
    expect(publishPluginPageEvent({ pageIds: ["ext/page-a"] })).toBe(0);
    pluginPageEventBus.disposeAll();
  });

  it("监听器抛错不影响其它页面且原样记录", async () => {
    const spy = vi.spyOn(console, "error").mockImplementation(() => undefined);
    subscribePluginPageEvent("ext/page-a", () => {
      throw new Error("listener crashed");
    });
    const healthy = vi.fn();
    subscribePluginPageEvent("ext/page-a", healthy);
    expect(publishPluginPageEvent({ pageIds: ["ext/page-a"] })).toBe(1);
    expect(healthy).toHaveBeenCalledTimes(1);
    await Promise.resolve();
    expect(spy).toHaveBeenCalledWith("[original-error]", expect.any(Error));
    spy.mockRestore();
    pluginPageEventBus.disposeAll();
  });
});
