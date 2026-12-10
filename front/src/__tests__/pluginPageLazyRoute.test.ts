import { describe, expect, it } from "vitest";
import { createMemoryHistory, createRouter } from "vue-router";
import type { UIProviderDefinition } from "@/ui-runtime/types";
import { collectEffectiveProviderRoutes, syncProviderRoutes } from "@/ui-runtime/providerRoutes";
import { PageModuleLoader } from "@/ui-runtime/pageProviderLoader";
import type { PageModuleDescriptor } from "@/ui-runtime/pageModuleRuntime";
import { navigateAndConfirm } from "@/ui-runtime/navigationCommand";

function provider(input: Partial<UIProviderDefinition> & Pick<UIProviderDefinition, "providerId" | "extensionId" | "capability">): UIProviderDefinition {
  return {
    mode: "augment",
    priority: 0,
    entries: { web: { type: "declarative" } },
    enabled: true,
    builtin: false,
    placement: "any",
    metadata: {},
    ...input,
  } as UIProviderDefinition;
}

function store(providers: UIProviderDefinition[]) {
  return {
    snapshot: { providers, providerContext: { platform: "web" } },
    getProviders(capability?: string) {
      return capability ? providers.filter((item) => item.capability === capability) : providers;
    },
    getResolvedProvider() {
      return null;
    },
  } as any;
}

const pageProviders = [
  provider({
    providerId: "lab-routes",
    extensionId: "com.example/lab",
    capability: "route.registry",
    priority: 120,
    metadata: {
      routes: [{
        id: "lab-page",
        path: "/extensions/lab-page",
        providerId: "lab-page-module",
        capability: "page.provider",
        title: "实验页面",
        priority: 120,
      }],
      navigationItems: [{ id: "lab-page", label: "实验页面", route: "/extensions/lab-page", icon: "extension", order: 120 }],
    },
  }),
  provider({
    providerId: "lab-page-module",
    extensionId: "com.example/lab",
    capability: "page.provider",
    priority: 120,
    entries: { web: { type: "web_module", path: "lab-page.js" } },
    metadata: { pageDescriptors: [] },
  }),
];

const descriptor: PageModuleDescriptor = {
  extensionId: "com.example/lab",
  pageId: "lab-page",
  generation: 1,
  entryPath: "lab-page.js",
  moduleToken: "module-token",
};

describe("新增插件页面注册与懒加载", () => {
  it("route.registry 贡献注册为真实路由并可导航", async () => {
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: "/", component: {} },
        { path: "/chat", component: {} },
        { path: "/extensions", component: {} },
      ],
    });
    await router.push("/chat");
    expect(router.resolve("/extensions/lab-page").matched).toHaveLength(0);
    syncProviderRoutes(router, store(pageProviders));
    const resolved = router.resolve("/extensions/lab-page");
    expect(resolved.matched.length).toBeGreaterThan(0);
    expect(resolved.meta.extensionRoute).toBe(true);
    expect(resolved.meta.uiProviderId).toBe("lab-page-module");
    await expect(navigateAndConfirm(router, "/extensions/lab-page")).resolves.toBe("/extensions/lab-page");
  });

  it("页面模块首次访问才导入，随后命中缓存", async () => {
    const loader = new PageModuleLoader({
      resolveURL: async (value) => `https://modules.test/${value.extensionId}/${value.pageId}.js`,
      importModule: async () => ({ default: { template: "<div>lab page</div>" } }),
    });
    expect(loader.stats()).toMatchObject({ planned: 0, imported: 0, cacheHits: 0 });
    const plan = loader.plan(descriptor);
    expect(plan.key).toBe("com.example/lab:lab-page:1:lab-page.js:");
    const loaded = await loader.load(descriptor);
    expect(loaded.component).toBeTruthy();
    expect(loaded.degraded).toBe(false);
    expect(loader.stats()).toMatchObject({ imported: 1, cacheHits: 0 });
    const cached = await loader.load(descriptor);
    expect(cached.component).toBe(loaded.component);
    expect(loader.stats()).toMatchObject({ imported: 1, cacheHits: 1 });
  });

  it("注册、懒加载与导航组成的新页面链路可用", async () => {
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [{ path: "/", component: {} }, { path: "/chat", component: {} }],
    });
    await router.push("/chat");
    syncProviderRoutes(router, store(pageProviders));
    expect(collectEffectiveProviderRoutes(store(pageProviders)).map((route) => route.path)).toEqual(["/extensions/lab-page"]);
    const loader = new PageModuleLoader({
      importModule: async () => ({ default: { name: "LabPage", template: "<div>lab page</div>" } }),
    });
    const loaded = await loader.load(descriptor);
    expect(loaded.component).toBeTruthy();
    await expect(navigateAndConfirm(router, "/extensions/lab-page")).resolves.toBe("/extensions/lab-page");
  });
});
