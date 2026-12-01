import { flushPromises, mount } from "@vue/test-utils";
import ElementPlus from "element-plus";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

const wrappers: ReturnType<typeof mount>[] = [];
beforeEach(() => { vi.resetModules(); localStorage.clear(); });
afterEach(() => {
  wrappers.splice(0).forEach((wrapper) => wrapper.unmount());
  vi.restoreAllMocks();
  document.body.innerHTML = "";
});

it("读取失败禁用开关并展示完整错误，重新加载后恢复实际值", async () => {
  const failure = new Error("read denied", { cause: new Error("storage policy") });
  const read = vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => { throw failure; });
  const { default: Component } = await import("../components/ChatInputSettings.vue");
  const wrapper = mount(Component, { global: { plugins: [ElementPlus] } });
  wrappers.push(wrapper);
  expect(wrapper.get('[role="switch"]').attributes("aria-disabled")).toBe("true");
  const detail = wrapper.get("details pre").text();
  expect(detail).toContain("read denied");
  expect(detail).toContain("storage policy");
  expect(detail).toContain("stack");
  read.mockReturnValue("false");
  await wrapper.get("button").trigger("click");
  await flushPromises();
  expect(wrapper.find("details").exists()).toBe(false);
  expect(wrapper.get('[role="switch"]').attributes("aria-checked")).toBe("false");
  expect(wrapper.get('[role="switch"]').attributes("aria-disabled")).not.toBe("true");
});

it("写入失败保留原值并在界面提供原始错误链", async () => {
  const { default: Component } = await import("../components/ChatInputSettings.vue");
  const wrapper = mount(Component, { global: { plugins: [ElementPlus] } });
  wrappers.push(wrapper);
  vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => { throw new Error("write denied", { cause: new Error("quota reached") }); });
  await wrapper.get('[role="switch"]').trigger("click");
  await flushPromises();
  expect(wrapper.get('[role="switch"]').attributes("aria-checked")).toBe("true");
  expect(wrapper.get("details pre").text()).toContain("quota reached");
});
