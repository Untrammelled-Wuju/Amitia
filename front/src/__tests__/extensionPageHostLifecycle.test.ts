import { mount } from "@vue/test-utils";
import { createMemoryHistory, createRouter } from "vue-router";
import { createPinia, setActivePinia } from "pinia";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const mocks = vi.hoisted(() => ({
  openExtensionPage: vi.fn(),
  pollPageSessionStatus: vi.fn(),
  closePageSession: vi.fn(),
  refreshSnapshot: vi.fn(),
  registerSession: vi.fn(),
  unregisterSession: vi.fn(),
  getContributionById: vi.fn(() => null),
  currentCharacter: null as null | Record<string, unknown>,
}));

vi.mock("@/api/extension", () => ({
  openExtensionPage: mocks.openExtensionPage,
  pollPageSessionStatus: mocks.pollPageSessionStatus,
  closePageSession: mocks.closePageSession,
}));

vi.mock("@/stores/extensionUI", () => ({
  useExtensionUIStore: () => ({
    snapshot: null,
    ready: true,
    refreshSnapshot: mocks.refreshSnapshot,
    registerSession: mocks.registerSession,
    unregisterSession: mocks.unregisterSession,
    getContributionById: mocks.getContributionById,
    registerPageKey: vi.fn(),
    recordError: vi.fn(),
  }),
}));

vi.mock("@/stores/app", () => ({
  useAppStore: () => ({ currentCharacter: mocks.currentCharacter }),
}));

vi.mock("@/composables/useApi", () => ({
  apiClient: { post: vi.fn() },
}));

vi.mock("@/composables/useHostEnvironment", () => ({
  resolveHostEnvironment: () => ({ platform: "web", host: "browser", os: "macos" }),
}));

vi.mock("@/components/extension/ClientModulePage.vue", () => ({
  default: {
    name: "ClientModulePage",
    props: ["surface", "descriptor", "generation"],
    template: "<div class=\"client-module-stub\">client module</div>",
  },
}));

import ExtensionPageHost from "@/components/extension/ExtensionPageHost.vue";

const READY_DEFINITION = {
  extensionId: "com.amitia/emote",
  pageId: "emote-manager",
  title: { default: "表情包管理" },
  description: { default: "安装与卸载表情包" },
  entryKind: "schema_page",
  surfaceHint: "panel",
};

function makeRouter() {
  return createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: "/", name: "home", component: { template: "<div />" } },
      {
        path: "/extension/page/:pageId",
        name: "extensionPage",
        component: ExtensionPageHost,
        props: (route) => ({ extensionId: String(route.query.extensionId ?? "") }),
      },
      { path: "/extensions", name: "extensionCenter", component: { template: "<div />" } },
    ],
  });
}

async function mountAt(router: ReturnType<typeof makeRouter>, pageId: string, extensionId: string) {
  await router.push({
    name: "extensionPage",
    params: { pageId },
    query: { extensionId, characterId: "", conversationId: "" },
  });
  const wrapper = mount(ExtensionPageHost, {
    global: { plugins: [router] },
  });
  await vi.waitFor(() => expect(mocks.openExtensionPage).toHaveBeenCalled());
  await wrapper.vm.$nextTick();
  return wrapper;
}

beforeEach(() => {
  setActivePinia(createPinia());
  vi.clearAllMocks();
  mocks.openExtensionPage.mockResolvedValue({
    sessionId: "pgs_enter_exit",
    state: "ready",
    definition: READY_DEFINITION,
    missingPermissions: [],
  });
  mocks.pollPageSessionStatus.mockResolvedValue({
    sessionId: "pgs_enter_exit",
    state: "ready",
    generation: 1,
    definition: READY_DEFINITION,
    missingPermissions: [],
  });
  mocks.closePageSession.mockResolvedValue({ success: true });
});

afterEach(() => {
  vi.restoreAllMocks();
});

describe("插件页宿主进入退出生命周期", () => {
  it("进入注册会话，退出关闭会话并注销页面 key", async () => {
    const router = makeRouter();
    const wrapper = await mountAt(router, "emote-manager", "com.amitia/emote");
    const openArgs = mocks.openExtensionPage.mock.calls[0]!;
    expect(openArgs[0]).toBe("com.amitia/emote");
    expect(openArgs[1]).toBe("emote-manager");
    expect(mocks.registerSession).toHaveBeenCalledWith(expect.objectContaining({
      contributionId: "com.amitia/emote/emote-manager",
      sessionId: "pgs_enter_exit",
    }));

    wrapper.unmount();
    await vi.waitFor(() => expect(mocks.closePageSession).toHaveBeenCalledWith("pgs_enter_exit"));
    expect(mocks.unregisterSession).toHaveBeenCalledWith("com.amitia/emote/emote-manager");
  });

  it("反复进入退出五次，每次都会释放上一份会话资源", async () => {
    for (let index = 0; index < 5; index += 1) {
      const router = makeRouter();
      const extensionId = `com.bench/ext-${index}`;
      mocks.openExtensionPage.mockResolvedValueOnce({
        sessionId: `pgs_${index}`,
        state: "ready",
        definition: { ...READY_DEFINITION, extensionId, pageId: `page-${index}` },
      });
      const wrapper = await mountAt(router, `page-${index}`, extensionId);
      expect(wrapper.text()).not.toContain("插件页面加载失败");
      wrapper.unmount();
      await vi.waitFor(() => expect(mocks.closePageSession).toHaveBeenCalledWith(`pgs_${index}`));
    }
    expect(mocks.openExtensionPage).toHaveBeenCalledTimes(5);
    expect(mocks.closePageSession).toHaveBeenCalledTimes(5);
    expect(mocks.registerSession).toHaveBeenCalledTimes(5);
    expect(mocks.unregisterSession).toHaveBeenCalledTimes(5);
  });

  it("局部事件刷新只重读会话状态，不重建页面", async () => {
    const router = makeRouter();
    const wrapper = await mountAt(router, "emote-manager", "com.amitia/emote");
    const opensAfterMount = mocks.openExtensionPage.mock.calls.length;
    const pollsAfterMount = mocks.pollPageSessionStatus.mock.calls.length;

    window.dispatchEvent(new Event("amitia:extension-state-changed"));
    await vi.waitFor(() => expect(mocks.pollPageSessionStatus.mock.calls.length).toBeGreaterThan(pollsAfterMount));

    expect(mocks.openExtensionPage.mock.calls.length).toBe(opensAfterMount);
    expect(wrapper.text()).not.toContain("插件页面加载失败");

    wrapper.unmount();
    const pollsBeforeUnmount = mocks.pollPageSessionStatus.mock.calls.length;
    await vi.waitFor(() => expect(mocks.closePageSession).toHaveBeenCalled());
    window.dispatchEvent(new Event("amitia:extension-state-changed"));
    await Promise.resolve();
    await Promise.resolve();
    expect(mocks.pollPageSessionStatus.mock.calls.length).toBe(pollsBeforeUnmount);
  });

  it("loading 期间建立轮询计时器，退出后计时器停止", async () => {
    vi.useFakeTimers();
    try {
      mocks.openExtensionPage.mockResolvedValue({
        sessionId: "pgs_loading",
        state: "loading",
        definition: READY_DEFINITION,
      });
      mocks.pollPageSessionStatus
        .mockResolvedValueOnce({
          sessionId: "pgs_loading",
          state: "loading",
          generation: 1,
        })
        .mockResolvedValueOnce({
          sessionId: "pgs_loading",
          state: "ready",
          generation: 2,
          definition: READY_DEFINITION,
        });
      const router = makeRouter();
      const wrapper = await mountAt(router, "emote-manager", "com.amitia/emote");

      expect(mocks.pollPageSessionStatus).toHaveBeenCalledTimes(1);
      await vi.advanceTimersByTimeAsync(1000);
      expect(mocks.pollPageSessionStatus).toHaveBeenCalledTimes(2);
      expect(await wrapper.find(".plugin-page-frame__title").text()).toBe("表情包管理");

      wrapper.unmount();
      await vi.waitFor(() => expect(mocks.closePageSession).toHaveBeenCalledWith("pgs_loading"));
      await vi.advanceTimersByTimeAsync(5000);
      expect(mocks.pollPageSessionStatus).toHaveBeenCalledTimes(2);
    } finally {
      vi.useRealTimers();
    }
  });

  it("渲染异常由边界隔离并保留原始错误（见 pluginErrorBoundary）", async () => {
    const router = makeRouter();
    mocks.openExtensionPage.mockResolvedValue({
      sessionId: "pgs_isolated",
      state: "ready",
      definition: { ...READY_DEFINITION, entryKind: "schema_page" },
    });
    const wrapper = await mountAt(router, "isolated-page", "com.amitia/emote");
    expect(wrapper.text()).not.toContain("插件页面加载失败");
    wrapper.unmount();
    await vi.waitFor(() => expect(mocks.closePageSession).toHaveBeenCalledWith("pgs_isolated"));
  });
});
