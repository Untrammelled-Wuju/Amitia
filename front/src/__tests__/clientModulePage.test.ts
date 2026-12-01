import { beforeEach, describe, expect, it, vi } from "vitest";
import { defineComponent, h, nextTick } from "vue";
import { flushPromises, mount } from "@vue/test-utils";

const mocks = vi.hoisted(() => ({
  load: vi.fn(),
}));

vi.mock("@/ui-runtime/pageProviderLoader", () => ({
  PageModuleLoader: class {
    load = mocks.load;
  },
}));

import ClientModulePage from "../components/extension/ClientModulePage.vue";

const FakePage = defineComponent({
  name: "FakePage",
  props: { uiContext: { type: Object, default: () => ({}) }, uiActions: { type: Object, default: undefined } },
  setup(props) {
    return () => h("div", { class: "fake-page" }, String((props.uiContext as { pageId?: string }).pageId ?? ""));
  },
});

function baseProps() {
  return {
    extensionId: "com.amitia/emote",
    pageId: "emote-manager",
    generation: 1,
    entryPath: "desktop/index.js",
    entryHash: "hash-a",
    moduleToken: "token-a",
    context: { theme: "dark" },
    actions: { save: vi.fn() },
  };
}

describe("插件模块页接入惰性加载器", () => {
  beforeEach(() => {
    mocks.load.mockReset();
  });

  it("加载成功后渲染插件组件并注入上下文", async () => {
    mocks.load.mockResolvedValueOnce({ key: "k", component: FakePage, degraded: false });
    const wrapper = mount(ClientModulePage, { props: baseProps() });
    await flushPromises();
    expect(wrapper.find(".fake-page").text()).toBe("emote-manager");
    expect(mocks.load).toHaveBeenCalledTimes(1);
  });

  it("加载中显示占位而不是空白", async () => {
    let resolve: (value: unknown) => void = () => undefined;
    mocks.load.mockReturnValueOnce(new Promise((done) => { resolve = done; }));
    const wrapper = mount(ClientModulePage, { props: baseProps() });
    await nextTick();
    expect(wrapper.find(".client-module-page__loading").exists()).toBe(true);
    resolve({ key: "k", component: FakePage, degraded: false });
    await flushPromises();
    expect(wrapper.find(".fake-page").exists()).toBe(true);
  });

  it("加载失败展示原始堆栈与重试按钮", async () => {
    const failure = new Error("模块下载失败");
    mocks.load.mockResolvedValueOnce({ key: "k", component: null, degraded: true, error: failure });
    const wrapper = mount(ClientModulePage, { props: baseProps() });
    await flushPromises();
    const alert = wrapper.find('[role="alert"]');
    expect(alert.exists()).toBe(true);
    expect(alert.text()).toContain("模块下载失败");
    expect(wrapper.find(".client-module-page__error-detail").text()).toContain("Error: 模块下载失败");
    expect(wrapper.find(".client-module-page__retry").exists()).toBe(true);
  });

  it("重试会再次调用加载器并恢复页面", async () => {
    mocks.load
      .mockResolvedValueOnce({ key: "k", component: null, degraded: true, error: new Error("offline") })
      .mockResolvedValueOnce({ key: "k", component: FakePage, degraded: false });
    const wrapper = mount(ClientModulePage, { props: baseProps() });
    await flushPromises();
    await wrapper.find(".client-module-page__retry").trigger("click");
    await flushPromises();
    expect(mocks.load).toHaveBeenCalledTimes(2);
    expect(wrapper.find(".fake-page").exists()).toBe(true);
  });

  it("降级时保留上一份组件并标注状态", async () => {
    mocks.load.mockResolvedValueOnce({ key: "k", component: FakePage, degraded: true, error: new Error("new version failed") });
    const wrapper = mount(ClientModulePage, { props: baseProps() });
    await flushPromises();
    expect(wrapper.find(".fake-page").exists()).toBe(true);
    const status = wrapper.find('[role="status"]');
    expect(status.exists()).toBe(true);
    expect(status.text()).toContain("插件已降级到上一份可用版本");
  });

  it("页面身份变化会重新加载", async () => {
    mocks.load.mockResolvedValue({ key: "k", component: FakePage, degraded: false });
    const wrapper = mount(ClientModulePage, { props: baseProps() });
    await flushPromises();
    await wrapper.setProps({ generation: 2 });
    await flushPromises();
    expect(mocks.load).toHaveBeenCalledTimes(2);
  });
});
