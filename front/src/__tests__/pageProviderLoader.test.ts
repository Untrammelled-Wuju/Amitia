import { describe, expect, it, vi } from "vitest";
import {
  PAGE_DESCRIPTOR_INVALID,
  PageModuleLoader,
  describePageCatalog,
  describePagePlan,
  describeProviderPageEntry,
  pagePlanKey,
} from "../ui-runtime/pageProviderLoader";
import type { PageModuleDescriptor } from "../ui-runtime/pageModuleRuntime";
import type { UIProviderDefinition } from "../ui-runtime/types";

function descriptor(overrides: Partial<PageModuleDescriptor> = {}): PageModuleDescriptor {
  return {
    extensionId: "com.amitia/emote",
    pageId: "emote-manager",
    generation: 1,
    entryPath: "desktop/index.js",
    entryHash: "hash-a",
    moduleToken: "token-a",
    ...overrides,
  };
}

function loader(importer = vi.fn(async () => ({ default: { name: "Page" } }))) {
  return new PageModuleLoader({
    resolveURL: async (value) => `https://example.test/${value.pageId}/${value.generation}`,
    importModule: importer,
    now: () => 1000,
  });
}

describe("按需页面模块加载", () => {
  it("2000 个 Provider 描述只做计划，不请求模块", async () => {
    const importer = vi.fn(async () => ({ default: {} }));
    const pageLoader = loader(importer);
    const descriptors = Array.from({ length: 2000 }, (_, index) =>
      descriptor({ extensionId: `ext-${index}`, pageId: `page-${index}` })
    );
    const plans = pageLoader.planAll(descriptors);
    expect(plans).toHaveLength(2000);
    expect(new Set(plans.map((plan) => plan.key)).size).toBe(2000);
    expect(importer).not.toHaveBeenCalled();
    expect(pageLoader.stats()).toMatchObject({ planned: 2000, imported: 0, cacheHits: 0, cached: 0 });
  });

  it("目录描述不触发任何加载", () => {
    const plans = describePageCatalog([descriptor(), descriptor({ pageId: "second" })]);
    expect(plans.map((plan) => plan.pageId)).toEqual(["emote-manager", "second"]);
  });

  it("只加载被访问的页面并记录实际导入", async () => {
    const importer = vi.fn(async () => ({ default: { name: "Page" } }));
    const pageLoader = loader(importer);
    const plans = pageLoader.planAll(Array.from({ length: 2000 }, (_, index) => descriptor({ pageId: `page-${index}` })));
    const result = await pageLoader.load(descriptor({ pageId: "page-7" }));
    expect(result.degraded).toBe(false);
    expect(result.component).toBeTruthy();
    expect(plans).toHaveLength(2000);
    expect(importer).toHaveBeenCalledTimes(1);
    expect(pageLoader.stats()).toMatchObject({ imported: 1, failures: 0, cached: 1 });
    expect(pageLoader.loadLog().map((event) => event.outcome)).toEqual(["imported"]);
  });

  it("同一页面重复访问命中缓存", async () => {
    const importer = vi.fn(async () => ({ default: { name: "Page" } }));
    const pageLoader = loader(importer);
    const first = await pageLoader.load(descriptor());
    const second = await pageLoader.load(descriptor());
    expect(first.component).toBe(second.component);
    expect(importer).toHaveBeenCalledTimes(1);
    expect(pageLoader.stats()).toMatchObject({ imported: 1, cacheHits: 1 });
  });

  it("缓存只保留当前页面模块", async () => {
    const pageLoader = loader(vi.fn(async () => ({ default: {} })));
    await pageLoader.load(descriptor({ pageId: "a" }));
    await pageLoader.load(descriptor({ pageId: "b" }));
    expect(pageLoader.stats()).toMatchObject({ imported: 2, evictions: 1, cached: 1 });
  });

  it("切换代际会淘汰旧模块并重新导入", async () => {
    const importer = vi.fn(async () => ({ default: {} }));
    const pageLoader = loader(importer);
    await pageLoader.load(descriptor({ generation: 1 }));
    await pageLoader.load(descriptor({ generation: 2 }));
    expect(importer).toHaveBeenCalledTimes(2);
    expect(pageLoader.stats()).toMatchObject({ imported: 2, evictions: 1, cached: 1 });
    expect(pagePlanKey(descriptor({ generation: 1 }))).not.toBe(pagePlanKey(descriptor({ generation: 2 })));
  });

  it("新版本加载失败时保留上一份可用页面并透传原错误", async () => {
    const failure = new Error("network down");
    let call = 0;
    const pageLoader = loader(vi.fn(async () => {
      call += 1;
      if (call === 2) throw failure;
      return { default: { name: "Stable" } };
    }));
    const stable = await pageLoader.load(descriptor({ generation: 1 }));
    const degraded = await pageLoader.load(descriptor({ generation: 2 }));
    expect(degraded.degraded).toBe(true);
    expect(degraded.error).toBe(failure);
    expect(degraded.component).toBe(stable.component);
    expect(pageLoader.loadLog().map((event) => event.outcome)).toEqual(["imported", "degraded"]);
  });

  it("首次加载失败不伪造成功", async () => {
    const failure = new Error("offline");
    const pageLoader = loader(vi.fn(async () => {
      throw failure;
    }));
    const result = await pageLoader.load(descriptor());
    expect(result.component).toBeNull();
    expect(result.degraded).toBe(true);
    expect(result.error).toBe(failure);
    expect(pageLoader.stats()).toMatchObject({ imported: 0, failures: 1 });
  });

  it("地址解析失败保留原始错误", async () => {
    const failure = new Error("runtime offline");
    const pageLoader = new PageModuleLoader({
      resolveURL: async () => {
        throw failure;
      },
      importModule: vi.fn(async () => ({ default: {} })),
    });
    const result = await pageLoader.load(descriptor());
    expect(result.error).toBe(failure);
    expect(result.degraded).toBe(true);
  });

  it("缺少访问令牌的描述直接拒绝", () => {
    expect(() => describePagePlan(descriptor({ moduleToken: "" }))).toThrow(PAGE_DESCRIPTOR_INVALID);
  });

  it("缺少入口路径的描述直接拒绝", () => {
    expect(() => describePagePlan(descriptor({ entryPath: "  " }))).toThrow(/entryPath is empty/);
  });

  it("并发访问同一页面只导入一次", async () => {
    const importer = vi.fn(async () => ({ default: {} }));
    const pageLoader = loader(importer);
    const [first, second] = await Promise.all([pageLoader.load(descriptor()), pageLoader.load(descriptor())]);
    expect(first.component).toBe(second.component);
    expect(importer).toHaveBeenCalledTimes(1);
    expect(pageLoader.stats().imported).toBe(1);
  });

  it("加载日志区分导入与缓存命中", async () => {
    const pageLoader = loader(vi.fn(async () => ({ default: {} })));
    await pageLoader.load(descriptor());
    await pageLoader.load(descriptor());
    const events = pageLoader.loadLog();
    expect(events.map((event) => event.outcome)).toEqual(["imported", "cache_hit"]);
    expect(events.every((event) => event.at === 1000)).toBe(true);
  });

  it("手动失效后重新导入", async () => {
    const importer = vi.fn(async () => ({ default: {} }));
    const pageLoader = loader(importer);
    const plan = pageLoader.plan(descriptor());
    await pageLoader.load(descriptor());
    pageLoader.invalidate(plan.key);
    await pageLoader.load(descriptor());
    expect(importer).toHaveBeenCalledTimes(2);
  });

  it("web_module 入口才需要加载模块", () => {
    const provider = {
      providerId: "com.amitia/emote/ui",
      extensionId: "com.amitia/emote",
      capability: "page.provider",
      mode: "replace",
      enabled: true,
      entries: { web: { type: "web_module", path: "desktop/index.js" }, "*": { type: "schema_renderer", schemaPath: "page.json" } },
    } as unknown as UIProviderDefinition;
    expect(describeProviderPageEntry(provider, "web")).toMatchObject({ requiresModule: true, entryPath: "desktop/index.js" });
    expect(describeProviderPageEntry(provider, "android")).toMatchObject({ requiresModule: false, schemaPath: "page.json" });
  });

  it("非页面 Provider 或停用 Provider 不产生页面描述", () => {
    const disabled = { enabled: false, capability: "page.provider", entries: {}, providerId: "x", extensionId: "y" } as unknown as UIProviderDefinition;
    const conversation = { enabled: true, capability: "conversation.shell", entries: {}, providerId: "x", extensionId: "y" } as unknown as UIProviderDefinition;
    expect(describeProviderPageEntry(disabled, "web")).toBeNull();
    expect(describeProviderPageEntry(conversation, "web")).toBeNull();
  });
});
