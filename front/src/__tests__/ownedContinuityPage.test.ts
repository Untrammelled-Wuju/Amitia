import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { ref } from "vue";
import { flushPromises, mount } from "@vue/test-utils";
vi.mock("vue-router", () => ({
  useRoute: () => mocks.route,
  useRouter: () => ({ replace: vi.fn() }),
}));
import ContinuityThreadsView from "../views/continuity/ContinuityThreadsView.vue";
const mocks = vi.hoisted(() => ({ list: vi.fn(), get: vi.fn(), update: vi.fn(), create: vi.fn(), cancel: vi.fn(), confirm: vi.fn(), refresh: vi.fn(), data: vi.fn(), historicalRoles: vi.fn(), owned: null as any, route: { params: {} as Record<string, string>, query: {} as Record<string, string> } }));
vi.mock("../composables/useDeviceOwnedConversation", () => ({ useDeviceOwnedConversation: () => mocks.owned }));
vi.mock("../views/continuity/api", () => ({ listContinuityThreads: mocks.list, getContinuityThread: mocks.get, updateContinuityThread: mocks.update, createContinuityThread: mocks.create, cancelContinuityWait: mocks.cancel, resolveContinuityWait: vi.fn(), createContinuityWait: vi.fn(), confirmContinuityExecution: vi.fn() }));
vi.mock("element-plus", () => ({ ElMessage: { error: vi.fn(), warning: vi.fn() }, ElMessageBox: { confirm: mocks.confirm, prompt: vi.fn() } }));
const global = { stubs: {
  ElButton: { props: ["disabled"], emits: ["click"], template: "<button :disabled='disabled' @click='$emit(\"click\")'><slot /></button>" },
  ElSelect: { props: ["modelValue"], emits: ["update:modelValue", "change"], template: "<select :value='modelValue' @change='$emit(\"update:modelValue\", $event.target.value); $emit(\"change\")'><slot /></select>" },
  ElOption: { props: ["value", "label"], template: "<option :value='value'>{{ label }}</option>" },
  ElInput: { props: ["modelValue"], emits: ["update:modelValue"], template: "<input :value='modelValue' @input='$emit(\"update:modelValue\", $event.target.value)' />" },
  ElDrawer: { props: ["modelValue"], template: "<aside v-if='modelValue'><slot /></aside>" }, ElDialog: { props: ["modelValue"], template: "<section v-if='modelValue' class='dialog'><slot /><slot name='footer' /></section>" },
  ElAlert: { props: ["title"], template: "<p>{{ title }}</p>" }, ElTable: { template: "<div><slot /></div>" }, ElTableColumn: true,
  ElDescriptions: { template: "<div><slot /></div>" }, ElDescriptionsItem: { template: "<div><slot /></div>" }, ElForm: { template: "<div><slot /></div>" }, ElFormItem: { template: "<div><slot /></div>" }, ElTag: true, ElEmpty: true, ElTimeline: true, ElTimelineItem: true, ElDatePicker: true,
} };
describe("持续事项页面的原始详情意图", () => {
  const wrappers: ReturnType<typeof mount>[] = [];
  let scope: any;
  let document: any;
  const open = () => { const wrapper = mount(ContinuityThreadsView, { global }); wrappers.push(wrapper); return wrapper; };
  const button = (wrapper: ReturnType<typeof mount>, text: string) => wrapper.findAll("button").find((item) => item.text() === text)!;
  beforeEach(() => {
    Object.values(mocks).filter((value) => typeof value === "function").forEach((mock: any) => mock.mockReset());
    mocks.route.params = {};
    mocks.route.query = {};
    scope = { coreId: "core", roleId: "role", resourceOwnerId: "source", modeRevision: 1, permissionRevision: 1, providerEpoch: 1 };
    document = { thread: { id: "same-id", characterId: "role", title: "当前事项", status: "paused", revision: 1 }, ownerId: "source", coreId: "core", modeRevision: 1, executionScope: scope, waits: [], events: [] };
    mocks.owned = { enabled: ref(true), coreId: ref("core"), coordinated: ref(true), roles: ref([{ id: "role", name: "当前角色" }]), policy: ref({ providerEpoch: 1, modeRevision: 1, permissionRevision: 1 }), notice: ref(""), selectInitialRole: () => "role", refresh: mocks.refresh, data: mocks.data, historicalRoles: mocks.historicalRoles };
    mocks.refresh.mockResolvedValue(true);
    mocks.historicalRoles.mockResolvedValue([{ id: "old-1", name: "旧角色一" }, { id: "old-2", name: "旧角色二" }]);
    mocks.data.mockResolvedValue({ executionScope: scope });
    mocks.list.mockImplementation(async (params) => [{ ...document.thread, ownedDocument: { ...document, readOnly: !!params.historicalRoleId } }]);
    mocks.get.mockImplementation(async (_id, intent) => ({ ...intent, bindings: [] }));
    mocks.update.mockResolvedValue(document.thread);
  });
  afterEach(() => wrappers.splice(0).forEach((wrapper) => wrapper.unmount()));
  it("只保留查看范围并默认全部事项", async () => {
    const wrapper=open(); await flushPromises();
    expect(wrapper.findAll('select[aria-label="事项查看范围"]')).toHaveLength(1);
    expect(wrapper.find('select[aria-label="工作角色"]').exists()).toBe(false);
    expect((wrapper.find('select[aria-label="事项查看范围"]').element as HTMLSelectElement).value).toBe("all");
    expect(mocks.list.mock.calls[0][0].memoryView).toBe("all");
  });
  it("详情修改使用被打开记录的原 scope，而非提交时刷新另一份详情", async () => {
    const wrapper = open(); await flushPromises();
    await wrapper.get(".thread-card").trigger("click"); await flushPromises();
    await button(wrapper, "恢复").trigger("click"); await flushPromises();
    expect(mocks.update.mock.calls[0]).toEqual(["same-id", { status: "active" }, { ...document, readOnly: false, bindings: [] }]);
  });
  it("多个旧角色需明确选择，历史详情隐藏恢复及新建入口", async () => {
    const wrapper = open(); await flushPromises();
    expect(mocks.list.mock.calls[0][0].historicalRoleId).toBeUndefined();
    const source = wrapper.findAll("select").find((item) => item.text().includes("旧角色二"))!;
    await source.setValue("history:old-2"); await flushPromises();
    expect(mocks.list.mock.calls.at(-1)?.[0].historicalRoleId).toBe("old-2");
    await wrapper.get(".thread-card").trigger("click"); await flushPromises();
    expect(wrapper.text()).toContain("仅供读取");
    expect(wrapper.findAll("button").some((item) => item.text() === "恢复")).toBe(false);
    expect(button(wrapper, "新建事项").attributes("disabled")).toBeDefined();
  });
  it("连续查看不同事项时，旧详情响应不能覆盖最新选择", async () => {
    const wrapper = open(); await flushPromises();
    let resolveFirst!: (value: any) => void;
    let count = 0;
    mocks.get.mockImplementation(() => {
      count++;
      if (count === 1) return new Promise(resolve => { resolveFirst = resolve; });
      return Promise.resolve({ ...document, thread: { ...document.thread, id: "newer", goal: "最新详情" }, bindings: [] });
    });
    const first = wrapper.get(".thread-card");
    await first.trigger("click");
    await first.trigger("click"); await flushPromises();
    resolveFirst({ ...document, bindings: [] }); await flushPromises();
    expect(wrapper.find("aside").text()).toContain("最新详情");
  });
  it("执行中或未知回执的目标不显示编辑入口", async () => {
    const wrapper = open(); await flushPromises();
    mocks.get.mockResolvedValue({ ...document, lease: { state: "unknown" }, bindings: [] });
    await wrapper.get(".thread-card").trigger("click"); await flushPromises();
    expect(wrapper.text()).not.toContain("编辑目标与下一步");
  });
  it("Core 变化立即关闭已打开详情及创建表单，迟到详情不能重新打开", async () => {
    const wrapper = open(); await flushPromises();
    await button(wrapper, "新建事项").trigger("click"); await flushPromises();
    expect(wrapper.find(".dialog").exists()).toBe(true);
    let resolveDetail!: (value: any) => void;
    mocks.get.mockImplementation(() => new Promise((resolve) => { resolveDetail = resolve; }));
    await wrapper.get(".thread-card").trigger("click");
    mocks.owned.coreId.value = "core-c";
    await flushPromises();
    resolveDetail({ ...document, bindings: [] });
    await flushPromises();
    expect(wrapper.find("aside").exists()).toBe(false);
    expect(wrapper.find(".dialog").exists()).toBe(false);
    expect(wrapper.findAll(".thread-card")).toHaveLength(0);
    expect(mocks.create).not.toHaveBeenCalled();
  });
  it("深链 /continuity/:id 自动打开对应事项", async () => {
    mocks.route.params = { id: "same-id" };
    const wrapper = open(); await flushPromises();
    expect(wrapper.find("aside").exists()).toBe(true);
    expect(mocks.get.mock.calls[0][0]).toBe("same-id");
  });
  it("旧 threadId 查询深链同样定位事项", async () => {
    mocks.route.query = { threadId: "same-id" };
    const wrapper = open(); await flushPromises();
    expect(wrapper.find("aside").exists()).toBe(true);
    expect(mocks.get.mock.calls[0][0]).toBe("same-id");
  });
});
