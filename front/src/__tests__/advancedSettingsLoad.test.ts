import { flushPromises, mount } from "@vue/test-utils";
import ElementPlus, { ElMessageBox } from "element-plus";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import AdvancedSystemView from "../views/settings/AdvancedSystemView.vue";

const api = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn(), post: vi.fn(), delete: vi.fn() }));
vi.mock("../composables/useApi", () => ({ apiClient: api }));
const wrappers: ReturnType<typeof mount>[] = [];
const confirmed = "confirm" as Awaited<ReturnType<typeof ElMessageBox.confirm>>;
beforeEach(() => {
  vi.clearAllMocks();
  api.get.mockResolvedValue({ data: {} });
  api.put.mockResolvedValue({ data: {} });
});
afterEach(() => {
  wrappers.splice(0).forEach((wrapper) => wrapper.unmount());
  vi.restoreAllMocks();
});

it("读取失败展示每个请求的完整原始错误，不展示未确认的可操作页面", async () => {
  api.get.mockImplementation((url: string) => {
    if (url === "/api/audit/settings") return Promise.reject(new Error("audit failed", { cause: new Error("database locked") }));
    if (url === "/api/security/access-config") return Promise.reject({ message: "security failed", detail: "denied", reason: "scope changed" });
    return Promise.resolve({ data: {} });
  });
  const wrapper = mount(AdvancedSystemView, { global: { plugins: [ElementPlus] } });
  wrappers.push(wrapper);
  await flushPromises();
  expect(api.get).toHaveBeenCalledTimes(18);
  expect(wrapper.findAll("details")).toHaveLength(2);
  const text = wrapper.text();
  for (const message of ["audit failed", "database locked", "stack", "security failed", "denied", "scope changed"]) expect(text).toContain(message);
  expect(wrapper.find('[role="tablist"]').exists()).toBe(false);
  expect(api.put).not.toHaveBeenCalled();
  api.get.mockResolvedValue({ data: {} });
  await wrapper.get("button").trigger("click");
  await flushPromises();
  expect(api.get).toHaveBeenCalledTimes(36);
  expect(wrapper.find("details").exists()).toBe(false);
  expect(wrapper.find('[role="tablist"]').exists()).toBe(true);
});

it("全部读取完成前不开放保存入口，重复刷新不并发加载", async () => {
  let resolveRead!: (value: unknown) => void;
  api.get.mockReturnValue(new Promise((resolve) => { resolveRead = resolve; }));
  const wrapper = mount(AdvancedSystemView, { global: { plugins: [ElementPlus] } });
  wrappers.push(wrapper);
  await flushPromises();
  expect(wrapper.find('[role="tablist"]').exists()).toBe(false);
  await wrapper.get("button").trigger("click");
  expect(api.get).toHaveBeenCalledTimes(18);
  resolveRead({ data: {} });
  await flushPromises();
  expect(wrapper.find('[role="tablist"]').exists()).toBe(true);
});

it("保存失败显示接口原始响应与异常链，响应前阻止重复保存和刷新", async () => {
  let rejectSave!: (error: unknown) => void;
  api.put.mockReturnValueOnce(new Promise((_, reject) => { rejectSave = reject; }));
  const wrapper = mount(AdvancedSystemView, { global: { plugins: [ElementPlus] } });
  wrappers.push(wrapper);
  await flushPromises();
  const save = wrapper.get('.el-tab-pane button');
  await save.trigger('click');
  await save.trigger('click');
  await wrapper.get('.head button').trigger('click');
  expect(api.put).toHaveBeenCalledTimes(1);
  expect(api.put).toHaveBeenCalledWith('/api/security/access-config', { requireAuth: true, allowedOrigins: '*', rateLimit: true });
  expect(api.get).toHaveBeenCalledTimes(18);

  rejectSave({ raw: { detail: 'configuration rejected' }, cause: new Error('save failed', { cause: new Error('database locked') }) });
  await flushPromises();
  const errorDetails = wrapper.get('[role="alert"] details').text();
  for (const message of ['PUT /api/security/access-config', 'configuration rejected', 'save failed', 'database locked', 'stack']) {
    expect(errorDetails).toContain(message);
  }
  expect(api.get).toHaveBeenCalledTimes(18);
  await save.trigger('click');
  await flushPromises();
  expect(api.put).toHaveBeenCalledTimes(2);
  expect(api.get).toHaveBeenCalledTimes(36);
  expect(wrapper.find('[role="alert"]').exists()).toBe(false);
});

it("取消确认不调用清空接口，确认后的接口拒绝保留原始错误", async () => {
  vi.spyOn(ElMessageBox, 'confirm').mockRejectedValueOnce('cancel').mockResolvedValueOnce(confirmed);
  api.delete.mockRejectedValueOnce(new Error('clear denied', { cause: new Error('permission revoked') }));
  const wrapper = mount(AdvancedSystemView, { global: { plugins: [ElementPlus] } });
  wrappers.push(wrapper);
  await flushPromises();
  await wrapper.get('#tab-audit').trigger('click');
  const clear = wrapper.findAll('button').find(button => button.text() === '清空日志')!;
  await clear.trigger('click');
  await flushPromises();
  expect(api.delete).not.toHaveBeenCalled();
  expect(wrapper.find('[role="alert"]').exists()).toBe(false);
  await clear.trigger('click');
  await flushPromises();
  expect(api.delete).toHaveBeenCalledTimes(1);
  expect(api.delete).toHaveBeenCalledWith('/api/audit/logs');
  expect(wrapper.get('[role="alert"] details').text()).toContain('permission revoked');
  expect(api.get).toHaveBeenCalledTimes(18);
});

it("推进阶段成功后的读取失败单独展示，刷新只读取状态", async () => {
  api.post.mockResolvedValueOnce({ data: {} });
  const wrapper = mount(AdvancedSystemView, { global: { plugins: [ElementPlus] } });
  wrappers.push(wrapper);
  await flushPromises();
  api.get.mockImplementation((path: string) => path === '/api/shadow/status'
    ? Promise.reject({ detail: 'status unavailable', reason: 'scope changed' })
    : Promise.resolve({ data: {} }));
  await wrapper.get('#tab-observability').trigger('click');
  await wrapper.findAll('button').find(button => button.text() === '推进阶段')!.trigger('click');
  await flushPromises();

  expect(api.post).toHaveBeenCalledTimes(1);
  expect(api.post).toHaveBeenCalledWith('/api/shadow/phase/advance', {});
  const details = wrapper.get('[role="alert"] details').text();
  expect(details).toContain('/api/shadow/status');
  expect(details).toContain('status unavailable');
  expect(details).toContain('scope changed');
  expect(details).not.toContain('POST');

  api.get.mockResolvedValue({ data: {} });
  await wrapper.get('.head button').trigger('click');
  await flushPromises();
  expect(api.post).toHaveBeenCalledTimes(1);
  expect(api.get).toHaveBeenCalledTimes(54);
  expect(wrapper.find('[role="alert"]').exists()).toBe(false);
});

it("清空统计只提交已读取的设备范围", async () => {
  vi.spyOn(ElMessageBox, 'confirm').mockResolvedValue(confirmed);
  const wrapper = mount(AdvancedSystemView, { global: { plugins: [ElementPlus] } });
  wrappers.push(wrapper);
  await flushPromises();
  await wrapper.get('#tab-observability').trigger('click');
  const clear = wrapper.findAll('button').find(button => button.text() === '清空统计')!;
  await clear.trigger('click');
  await flushPromises();
  expect(api.delete).not.toHaveBeenCalled();
  expect(wrapper.get('[role="alert"] details').text()).toContain('请先重新加载统计范围');

  api.get.mockImplementation((path: string) => Promise.resolve({ data: path === '/api/usage/daily'
    ? { scope: { coreId: 'core-selected', deviceId: 'device-selected' } }
    : {} }));
  api.delete.mockResolvedValueOnce({ data: {} });
  await wrapper.get('.head button').trigger('click');
  await flushPromises();
  await wrapper.findAll('button').find(button => button.text() === '清空统计')!.trigger('click');
  await flushPromises();
  expect(api.delete).toHaveBeenCalledTimes(1);
  expect(api.delete).toHaveBeenCalledWith('/api/usage/clear', {
    params: { scope: 'device', expectedCoreId: 'core-selected', expectedDeviceId: 'device-selected' },
  });
});
