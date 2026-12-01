import { flushPromises, mount } from "@vue/test-utils";
import { defineComponent, h } from "vue";
import { beforeEach, expect, it, vi } from "vitest";
import TestResultDialog from "../views/model-config/components/TestResultDialog.vue";
import { useModelConfig } from "../views/model-config/composables/useModelConfig";

const api = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }));
vi.mock("../composables/useApi", () => ({ useApi: () => api }));
vi.mock("../composables/useCoreConfigurationAccess", async (importOriginal) => {
  const original = await importOriginal<typeof import("../composables/useCoreConfigurationAccess")>();
  const { ref } = await import("vue");
  const context = ref("");
  return {
    ...original,
    useCoreConfigurationAccess: () => ({
      contextKey: context,
      requireAccess: async (expected?: string) => {
        if (expected !== undefined && expected !== context.value) throw new Error("scope changed");
        return context.value;
      },
    }),
    modelTestContext: context,
  };
});

const access = await import("../composables/useCoreConfigurationAccess") as unknown as { modelTestContext: { value: string } };
const coreA = JSON.stringify(["https://core-a.example.test", "core-a", 1, 2, 3]);
const coreB = JSON.stringify(["https://core-b.example.test", "core-b", 1, 2, 3]);

function mountModelTest() {
  let model!: ReturnType<typeof useModelConfig>;
  const view = defineComponent({
    setup() {
      model = useModelConfig({ withScenario: false });
      return () => h(TestResultDialog, { modelValue: model.testResultVisible.value, testResult: model.testResult.value });
    },
  });
  const wrapper = mount(view, {
    global: { stubs: { ElDialog: { props: ["modelValue"], template: '<div v-if="modelValue"><slot /></div>' }, ElIcon: true } },
  });
  return { model, wrapper };
}

beforeEach(() => {
  vi.resetAllMocks();
  access.modelTestContext.value = coreA;
  api.get.mockResolvedValue([]);
});

it("连接拒绝后对话框保留原始响应和异常链，并携带原配置的作用域", async () => {
  api.post.mockRejectedValueOnce({ raw: { error: "provider rejected", detail: "original response" }, cause: new Error("network failed", { cause: new Error("socket closed") }) });
  const { model, wrapper } = mountModelTest();
  try {
    await flushPromises();
    await model.testConfig(17);
    await flushPromises();
    expect(api.post).toHaveBeenCalledWith("/api/model/configs/17/test", { configId: 17 }, {
      headers: { "X-Amitia-Expected-Core-ID": "core-a", "X-Amitia-Expected-Configuration-Policy": "1:2:3" },
    });
    expect(wrapper.text()).toContain("连接失败");
    const detail = wrapper.get("details").text();
    for (const message of ["provider rejected", "original response", "network failed", "socket closed", "stack"]) {
      expect(detail).toContain(message);
    }
    expect(wrapper.text()).not.toContain("0ms");
  } finally {
    wrapper.unmount();
  }
});

it("连接成功后的列表刷新异常独立展示，且不重复请求连接测试", async () => {
  api.post.mockResolvedValueOnce({ success: true, latencyMs: 18, reply: "ready" });
  const { model, wrapper } = mountModelTest();
  try {
    await flushPromises();
    api.get.mockRejectedValueOnce(new Error("list refresh failed"));
    await model.testConfig(17);
    await flushPromises();
    expect(api.post).toHaveBeenCalledTimes(1);
    expect(wrapper.text()).toContain("连接成功");
    expect(wrapper.text()).toContain("18ms");
    expect(wrapper.text()).toContain("ready");
    expect(wrapper.get("details").text()).toContain("list refresh failed");
  } finally {
    wrapper.unmount();
  }
});

it("接口返回业务失败时保留映射结果和原始负载", async () => {
  api.post.mockResolvedValueOnce({ success: false, latencyMs: 12, message: "upstream declined", reason: { detail: "provider is unavailable" } });
  const { model, wrapper } = mountModelTest();
  try {
    await flushPromises();
    await model.testConfig(17);
    await flushPromises();
    expect(wrapper.text()).toContain("连接失败");
    expect(wrapper.text()).toContain("12ms");
    expect(wrapper.get("details").text()).toContain("provider is unavailable");
  } finally {
    wrapper.unmount();
  }
});

it("同一作用域内只执行一次测试，切换 Core 后旧请求的结果不进入当前界面", async () => {
  let resolveTest!: (result: unknown) => void;
  api.post.mockReturnValueOnce(new Promise(resolve => { resolveTest = resolve; }));
  const { model, wrapper } = mountModelTest();
  try {
    await flushPromises();
    const first = model.testConfig(17);
    await model.testConfig(18);
    await flushPromises();
    expect(api.post).toHaveBeenCalledTimes(1);
    access.modelTestContext.value = coreB;
    resolveTest({ success: true, reply: "previous Core result" });
    await first;
    await flushPromises();
    expect(model.testingId.value).toBeNull();
    expect(wrapper.text()).not.toContain("previous Core result");
    expect(model.testResultVisible.value).toBe(false);
  } finally {
    wrapper.unmount();
  }
});
