import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import ElementPlus from "element-plus";
import TimeoutSettings from "../components/TimeoutSettings.vue";
import { operationRequestTimeout } from "../runtime/operation-timeout";

const api = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn() }));
vi.mock("../composables/useApi", () => ({ apiClient: api }));

const wrappers: ReturnType<typeof mount>[] = [];
function render() {
  const wrapper = mount(TimeoutSettings, { global: { plugins: [ElementPlus] } });
  wrappers.push(wrapper);
  return wrapper;
}
function response(seconds = 180) {
  return { data: { disabled: false, seconds }, config: { baseURL: "audit-timeout-backend" } };
}

describe("B48 通用设置真实组件请求审计", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    api.get.mockResolvedValue(response());
    api.put.mockResolvedValue(response(300));
  });
  afterEach(() => {
    for (const wrapper of wrappers.splice(0)) wrapper.unmount();
    document.body.innerHTML = "";
  });

  it("挂载读取策略，保存提交当前值并应用服务返回的策略", async () => {
    const wrapper = render();
    await flushPromises();
    expect(api.get).toHaveBeenCalledTimes(1);
    expect(api.get).toHaveBeenCalledWith("/api/runtime/timeout/config");
    const save = wrapper.findAll("button").find((button) => button.text() === "保存")!;
    await save.trigger("click");
    await flushPromises();
    expect(api.put).toHaveBeenCalledTimes(1);
    expect(api.put).toHaveBeenCalledWith("/api/runtime/timeout/config", { disabled: false, seconds: 180 });
    expect(operationRequestTimeout("audit-timeout-backend")).toBe(305000);
  });

  it("读取失败显示完整原始错误，重新加载成功后恢复保存入口", async () => {
    const cause = new Error("database read failed");
    const failure = new Error("request failed", { cause });
    api.get.mockRejectedValueOnce(failure);
    const wrapper = render();
    await flushPromises();
    const detail = wrapper.get("details pre").text();
    expect(detail).toContain("request failed");
    expect(detail).toContain("database read failed");
    expect(detail).toContain("stack");
    expect(api.put).not.toHaveBeenCalled();
    const reload = wrapper.findAll("button").find((button) => button.text() === "重新加载")!;
    await reload.trigger("click");
    await flushPromises();
    expect(api.get).toHaveBeenCalledTimes(2);
    expect(wrapper.find("details").exists()).toBe(false);
    expect(wrapper.findAll("button").some((button) => button.text() === "保存")).toBe(true);
  });

  it("保存期间拒绝重复提交，失败展示原始错误链", async () => {
    let rejectSave!: (reason: unknown) => void;
    api.put.mockReturnValueOnce(new Promise((_resolve, reject) => { rejectSave = reject; }));
    const wrapper = render();
    await flushPromises();
    const save = wrapper.findAll("button").find((button) => button.text() === "保存")!;
    await save.trigger("click");
    await save.trigger("click");
    expect(api.put).toHaveBeenCalledTimes(1);
    rejectSave(new Error("write failed", { cause: new Error("disk unavailable") }));
    await flushPromises();
    const detail = wrapper.get("details pre").text();
    expect(detail).toContain("write failed");
    expect(detail).toContain("disk unavailable");
    expect(detail).toContain("stack");
  });
});
