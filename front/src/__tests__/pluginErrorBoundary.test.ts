import { describe, expect, it, vi } from "vitest";
import { defineComponent, h, nextTick, onMounted, ref } from "vue";
import { mount } from "@vue/test-utils";
import ExtensionErrorBoundary from "../components/extension/ExtensionErrorBoundary.vue";

const mocks = vi.hoisted(() => ({
  recordError: vi.fn(),
  reportEntryError: vi.fn(() => false),
}));
const { recordError } = mocks;

vi.mock("@/stores/extensionUI", () => ({
  useExtensionUIStore: () => ({ recordError: mocks.recordError }),
}));
vi.mock("@/ui-runtime/clientPluginRuntime", () => ({
  browserClientPluginRuntime: { slots: { reportEntryError: mocks.reportEntryError } },
}));

const boom = new Error("plugin render exploded");

let shouldThrow = true;

const BoomChild = defineComponent({
  name: "BoomChild",
  setup() {
    onMounted(() => {
      if (shouldThrow) throw boom;
    });
    return () => h("div", { class: "plugin-content" }, "插件内容");
  },
});

const HealthyChild = defineComponent({
  name: "HealthyChild",
  setup() {
    return () => h("div", { class: "healthy-plugin" }, "正常插件");
  },
});

const ChatInput = defineComponent({
  name: "ChatInput",
  setup() {
    const text = ref("");
    return () =>
      h("div", { class: "chat-shell" }, [
        h("input", {
          class: "chat-input",
          value: text.value,
          onInput: (event: Event) => {
            text.value = (event.target as HTMLInputElement).value;
          },
        }),
        h("button", { class: "chat-send" }, "发送"),
      ]);
  },
});

function boundary(props: Record<string, unknown> = {}, slots: Record<string, unknown> = {}) {
  return mount(ExtensionErrorBoundary, {
    props: { slotId: "extension.page.main", contributionId: "com.amitia/emote", ...props },
    slots: { default: () => h(HealthyChild), ...slots },
  });
}

describe("插件组件错误边界", () => {
  it("正常插件直接渲染", () => {
    const wrapper = boundary();
    expect(wrapper.find(".healthy-plugin").exists()).toBe(true);
    expect(wrapper.find('[role="alert"]').exists()).toBe(false);
  });

  it("插件抛错时只渲染 fallback", async () => {
    shouldThrow = true;
    const wrapper = boundary({}, { default: () => h(BoomChild) });
    await nextTick();
    expect(wrapper.find(".plugin-content").exists()).toBe(false);
    expect(wrapper.find(".extension-error-boundary__error").exists()).toBe(true);
  });

  it("fallback 带 role=alert 与原始错误消息", async () => {
    shouldThrow = true;
    const wrapper = boundary({}, { default: () => h(BoomChild) });
    await nextTick();
    const alert = wrapper.find('[role="alert"]');
    expect(alert.exists()).toBe(true);
    expect(alert.text()).toContain("plugin render exploded");
  });

  it("完整堆栈被保留而不是只留一句话", async () => {
    shouldThrow = true;
    const wrapper = boundary({}, { default: () => h(BoomChild) });
    await nextTick();
    expect(wrapper.find(".extension-error-boundary__error-stack").text()).toContain("Error: plugin render exploded");
  });

  it("边界外的聊天输入仍可操作", async () => {
    shouldThrow = true;
    const Root = defineComponent({
      setup() {
        return () =>
          h("div", { class: "app" }, [
            h(ChatInput),
            h(ExtensionErrorBoundary, { slotId: "extension.page.main", contributionId: "com.amitia/emote" }, {
              default: () => h(BoomChild),
            }),
          ]);
      },
    });
    const wrapper = mount(Root);
    await nextTick();
    const input = wrapper.find(".chat-input");
    expect(input.exists()).toBe(true);
    await input.setValue("还在聊天");
    expect((input.element as HTMLInputElement).value).toBe("还在聊天");
    expect(wrapper.find(".chat-send").exists()).toBe(true);
  });

  it("失败事件透传原始 Error 实例与钩子名", async () => {
    shouldThrow = true;
    const wrapper = boundary({}, { default: () => h(BoomChild) });
    await nextTick();
    const events = wrapper.emitted("failure");
    expect(events).toBeTruthy();
    expect(events?.[0]?.[0]).toBe(boom);
    expect(String(events?.[0]?.[1])).toContain("mounted");
  });

  it("错误不会冒泡到全局 errorHandler", async () => {
    shouldThrow = true;
    const errorHandler = vi.fn();
    const wrapper = mount(ExtensionErrorBoundary, {
      props: { slotId: "extension.page.main", contributionId: "com.amitia/emote" },
      slots: { default: () => h(BoomChild) },
      global: { config: { errorHandler } },
    });
    await nextTick();
    expect(errorHandler).not.toHaveBeenCalled();
    expect(wrapper.find(".extension-error-boundary__error").exists()).toBe(true);
  });

  it("重试可以重新挂载插件", async () => {
    shouldThrow = true;
    const wrapper = boundary({ maxRetries: 2 }, { default: () => h(BoomChild) });
    await nextTick();
    expect(wrapper.find(".extension-error-boundary__retry").exists()).toBe(true);
    shouldThrow = false;
    await wrapper.find(".extension-error-boundary__retry").trigger("click");
    await nextTick();
    expect(wrapper.find(".plugin-content").exists()).toBe(true);
    expect(wrapper.find(".extension-error-boundary__error").exists()).toBe(false);
  });

  it("重试次数耗尽后不再提供按钮", async () => {
    shouldThrow = true;
    const wrapper = boundary({ maxRetries: 0 }, { default: () => h(BoomChild) });
    await nextTick();
    expect(wrapper.find(".extension-error-boundary__retry").exists()).toBe(false);
    expect(wrapper.text()).toContain("错误次数过多");
  });

  it("自定义 fallback 插槽收到错误与重试句柄", async () => {
    shouldThrow = true;
    const wrapper = boundary(
      {},
      {
        default: () => h(BoomChild),
        fallback: (props: { error: Error | null; retry: () => void }) =>
          h("div", { class: "custom-fallback" }, [h("span", props.error?.message), h("button", { onClick: props.retry }, "再试")]),
      }
    );
    await nextTick();
    expect(wrapper.find(".custom-fallback").text()).toContain("plugin render exploded");
    expect(wrapper.find(".extension-error-boundary__error").exists()).toBe(false);
  });

  it("两个边界互不影响", async () => {
    shouldThrow = true;
    const Root = defineComponent({
      setup() {
        return () =>
          h("div", {}, [
            h(ExtensionErrorBoundary, { slotId: "a", contributionId: "one" }, { default: () => h(BoomChild) }),
            h(ExtensionErrorBoundary, { slotId: "b", contributionId: "two" }, { default: () => h(HealthyChild) }),
          ]);
      },
    });
    const wrapper = mount(Root);
    await nextTick();
    expect(wrapper.findAll(".extension-error-boundary__error")).toHaveLength(1);
    expect(wrapper.find(".healthy-plugin").exists()).toBe(true);
  });

  it("边界标记携带贡献身份", async () => {
    const wrapper = boundary();
    expect(wrapper.attributes("data-plugin-boundary")).toBe("provider");
    expect(wrapper.attributes("data-contribution-id")).toBe("com.amitia/emote");
    expect(wrapper.attributes("data-slot-id")).toBe("extension.page.main");
  });

  it("非 Error 抛出也能转成可读错误", async () => {
    const WeirdChild = defineComponent({
      setup() {
        onMounted(() => {
          throw "字符串故障";
        });
        return () => h("div");
      },
    });
    const wrapper = boundary({}, { default: () => h(WeirdChild) });
    await nextTick();
    expect(wrapper.find('[role="alert"]').text()).toContain("字符串故障");
  });

  it("失败会被记录到扩展错误账本", async () => {
    recordError.mockClear();
    shouldThrow = true;
    boundary({}, { default: () => h(BoomChild) });
    await nextTick();
    expect(recordError).toHaveBeenCalledWith(
      expect.objectContaining({ contributionId: "com.amitia/emote", slotId: "extension.page.main", recoverable: true })
    );
  });

  it("卸载故障边界不影响外层应用", async () => {
    shouldThrow = true;
    const show = ref(true);
    const Root = defineComponent({
      setup() {
        return () =>
          h("div", {}, [
            h(ChatInput),
            show.value
              ? h(ExtensionErrorBoundary, { slotId: "extension.page.main", contributionId: "com.amitia/emote" }, { default: () => h(BoomChild) })
              : null,
          ]);
      },
    });
    const wrapper = mount(Root);
    await nextTick();
    expect(wrapper.find(".extension-error-boundary__error").exists()).toBe(true);
    show.value = false;
    await nextTick();
    expect(wrapper.find(".extension-error-boundary__error").exists()).toBe(false);
    const input = wrapper.find(".chat-input");
    await input.setValue("仍然可用");
    expect((input.element as HTMLInputElement).value).toBe("仍然可用");
  });
});
