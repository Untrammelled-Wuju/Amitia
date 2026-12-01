import { flushPromises, mount } from "@vue/test-utils";
import ElementPlus, { ElMessage, ElMessageBox } from "element-plus";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import AsrModelConfigView from "../views/model-config/AsrModelConfigView.vue";

const api = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), put: vi.fn(), del: vi.fn(), multipart: vi.fn(), deployment: vi.fn() }));
vi.mock("../composables/useApi", () => ({ useApi: () => api, apiClient: { post: api.multipart } }));
vi.mock("../runtime/runtime-adapter", () => ({ getDeploymentConfig: api.deployment }));

const wrappers: ReturnType<typeof mount<typeof AsrModelConfigView>>[] = [];
const config = { id: 7, name: "测试配置", apiType: "volcengine", isActive: true };
const policyHeaders = { "X-Amitia-Expected-Core-ID": "core-a", "X-Amitia-Expected-Configuration-Policy": "1:2:3" };

beforeEach(() => {
  vi.resetAllMocks();
  api.deployment.mockResolvedValue({ mode: "cloud", serverURL: "https://core-a.example.test" });
  api.get.mockImplementation(async (path: string) => {
    if (path.endsWith("/coordination/me")) return { canAdminister: true, coreId: "core-a", policy: { coordinated: true, providerEpoch: 1, modeRevision: 2, permissionRevision: 3 } };
    if (path === "/api/asr/configs") return [config];
    if (path === "/api/asr/query") return { status: "success", result: "识别文本" };
    return [];
  });
  api.multipart.mockImplementation(async (path: string) => ({ data: path.endsWith("/upload") ? { url: "/api/asr/uploads/sample.wav" } : { taskId: "task-7" } }));
});

afterEach(() => {
  wrappers.splice(0).forEach(wrapper => wrapper.unmount());
  vi.useRealTimers();
  vi.restoreAllMocks();
});

async function mountPage() {
  const wrapper = mount(AsrModelConfigView, { global: { plugins: [ElementPlus] } });
  wrappers.push(wrapper);
  await flushPromises();
  return wrapper;
}

async function selectAudio(wrapper: Awaited<ReturnType<typeof mountPage>>) {
  const input = wrapper.get('input[type="file"]');
  Object.defineProperty(input.element, "files", { value: [new File(["sample"], "sample.wav", { type: "audio/wav" })] });
  await input.trigger("change");
  return wrapper.findAll("button").find(button => button.text() === "上传并识别")!;
}

function queryCalls() {
  return api.get.mock.calls.filter(([path]) => path === "/api/asr/query");
}

it("首次查询完成后不再轮询消费一次性的识别结果", async () => {
  const wrapper = await mountPage();
  const recognize = await selectAudio(wrapper);
  vi.useFakeTimers({ toFake: ["setInterval", "clearInterval", "setTimeout", "clearTimeout"] });
  await recognize.trigger("click");
  await flushPromises();
  await vi.advanceTimersByTimeAsync(6000);
  expect(queryCalls()).toHaveLength(1);
  expect(queryCalls()[0]).toEqual(["/api/asr/query", { taskId: "task-7" }, { headers: policyHeaders }]);
  expect(api.multipart.mock.calls.map(([path, , options]) => [path, options.headers])).toEqual([
    ["/api/asr/upload", { ...policyHeaders, "Content-Type": "multipart/form-data" }],
    ["/api/asr/submit", { ...policyHeaders, "Content-Type": "multipart/form-data" }],
  ]);
  expect(wrapper.get("textarea").element.value).toBe("识别文本");
});

it("查询串行执行，错误后停止并保留原始响应和异常链", async () => {
  let resolveSlow!: (response: unknown) => void;
  const baseGet = api.get.getMockImplementation()!;
  let queryCount = 0;
  api.get.mockImplementation((path: string) => {
    if (path !== "/api/asr/query") return baseGet(path);
    queryCount++;
    if (queryCount === 1) return Promise.resolve({ status: "processing" });
    if (queryCount === 2) return new Promise(resolve => { resolveSlow = resolve; });
    return Promise.reject({ reason: "provider unavailable", cause: new Error("query failed", { cause: new Error("connection closed") }) });
  });
  const wrapper = await mountPage();
  const recognize = await selectAudio(wrapper);
  vi.useFakeTimers({ toFake: ["setInterval", "clearInterval", "setTimeout", "clearTimeout"] });
  await recognize.trigger("click");
  await flushPromises();
  await vi.advanceTimersByTimeAsync(6000);
  expect(queryCalls()).toHaveLength(2);
  resolveSlow({ status: "processing" });
  await flushPromises();
  await vi.advanceTimersByTimeAsync(6000);
  expect(queryCalls()).toHaveLength(3);
  const detail = wrapper.get("details").text();
  for (const text of ["查询识别结果", "provider unavailable", "query failed", "connection closed", "stack"]) expect(detail).toContain(text);
  expect(api.multipart).toHaveBeenCalledTimes(2);
});

it("配置检查使用真实语义，拒绝时不丢失原始错误", async () => {
  const success = vi.spyOn(ElMessage, "success").mockReturnValue({ close: vi.fn() });
  api.post.mockRejectedValueOnce(new Error("missing credential", { cause: new Error("provider declaration") })).mockResolvedValueOnce({});
  const wrapper = await mountPage();
  const check = wrapper.findAll("button").find(button => button.text() === "检查配置");
  expect(check).toBeDefined();
  await check!.trigger("click");
  await flushPromises();
  expect(api.post).toHaveBeenCalledWith("/api/asr/configs/7/test", undefined, { headers: policyHeaders });
  expect(wrapper.get("details").text()).toContain("provider declaration");
  await check!.trigger("click");
  await flushPromises();
  expect(success).toHaveBeenCalledWith("ASR 配置检查通过");
  expect(wrapper.find("details").exists()).toBe(false);
});

it("上传期间切换 Core 时，旧音频回执不触发下一步提交", async () => {
  let finishUpload!: (response: unknown) => void;
  api.multipart.mockReturnValueOnce(new Promise(resolve => { finishUpload = resolve; }));
  const wrapper = await mountPage();
  const recognize = await selectAudio(wrapper);
  await recognize.trigger("click");
  await flushPromises();
  expect(api.multipart).toHaveBeenCalledTimes(1);

  const baseGet = api.get.getMockImplementation()!;
  api.deployment.mockResolvedValue({ mode: "cloud", serverURL: "https://core-b.example.test" });
  api.get.mockImplementation(async (path: string) => {
    if (path.endsWith("/coordination/me")) return { canAdminister: true, coreId: "core-b", policy: { coordinated: true, providerEpoch: 1, modeRevision: 2, permissionRevision: 3 } };
    return baseGet(path);
  });
  window.dispatchEvent(new Event("amitia:runtime-connection-changed"));
  finishUpload({ data: { url: "/api/asr/uploads/old.wav" } });
  await flushPromises();
  expect(api.multipart).toHaveBeenCalledTimes(1);
  expect(queryCalls()).toHaveLength(0);
  expect(wrapper.text()).not.toContain("任务 ID");
});

it("新增并启用以一次带作用域的请求保存，等待期间不重复创建", async () => {
  let finishCreate!: (result: unknown) => void;
  api.post.mockReturnValueOnce(new Promise(resolve => { finishCreate = resolve; }));
  const wrapper = await mountPage();
  await wrapper.findAll("button").find(button => button.text() === "新增 ASR 配置")!.trigger("click");
  await flushPromises();
  await wrapper.get(".el-dialog input").setValue("新配置");
  const save = wrapper.findAll("button").find(button => button.text() === "保存")!;
  await save.trigger("click");
  await save.trigger("click");
  await flushPromises();
  expect(api.post).toHaveBeenCalledTimes(1);
  expect(api.post).toHaveBeenCalledWith("/api/asr/configs", expect.objectContaining({ name: "新配置", isActive: 1 }), { headers: policyHeaders });
  finishCreate({ id: 19, isActive: 1 });
  await flushPromises();
  expect(api.post).toHaveBeenCalledTimes(1);
});

it("编辑写入失败保留当前表单和原始错误", async () => {
  api.put.mockRejectedValueOnce(new Error("update rejected", { cause: new Error("database busy") }));
  const wrapper = await mountPage();
  await wrapper.findAll("button").find(button => button.text() === "编辑")!.trigger("click");
  await flushPromises();
  const name = wrapper.get(".el-dialog input");
  await name.setValue("未保存的修改");
  await wrapper.findAll("button").find(button => button.text() === "保存")!.trigger("click");
  await flushPromises();
  expect(api.put).toHaveBeenCalledWith("/api/asr/configs/7", expect.objectContaining({ name: "未保存的修改", isActive: 1 }), { headers: policyHeaders });
  expect((name.element as HTMLInputElement).value).toBe("未保存的修改");
  expect(wrapper.get("details").text()).toContain("database busy");
  expect(api.post).not.toHaveBeenCalled();
});

it("取消删除和确认期间切换 Core 都不发送旧配置的删除请求", async () => {
  type ConfirmResult = Awaited<ReturnType<typeof ElMessageBox.confirm>>;
  let confirmDelete!: (result: ConfirmResult) => void;
  vi.spyOn(ElMessageBox, "confirm").mockRejectedValueOnce("cancel").mockReturnValueOnce(new Promise(resolve => { confirmDelete = resolve; }));
  const wrapper = await mountPage();
  const remove = wrapper.findAll("button").find(button => button.text() === "删除")!;
  await remove.trigger("click");
  await flushPromises();
  expect(api.del).not.toHaveBeenCalled();
  expect(wrapper.find("details").exists()).toBe(false);
  await remove.trigger("click");
  await flushPromises();
  window.dispatchEvent(new Event("amitia:runtime-connection-changed"));
  confirmDelete("confirm" as ConfirmResult);
  await flushPromises();
  expect(api.del).not.toHaveBeenCalled();
});

it("配置权限版本变化后拒绝旧表单写入", async () => {
  const wrapper = await mountPage();
  await wrapper.findAll("button").find(button => button.text() === "编辑")!.trigger("click");
  await flushPromises();
  const baseGet = api.get.getMockImplementation()!;
  api.get.mockImplementation(async (path: string) => {
    if (path.endsWith("/coordination/me")) return { canAdminister: true, coreId: "core-a", policy: { coordinated: true, providerEpoch: 1, modeRevision: 2, permissionRevision: 4 } };
    return baseGet(path);
  });
  await wrapper.findAll("button").find(button => button.text() === "保存")!.trigger("click");
  await flushPromises();
  expect(api.put).not.toHaveBeenCalled();
  expect(wrapper.get("details").text()).toContain("Core 或管理员权限已变化");
});
