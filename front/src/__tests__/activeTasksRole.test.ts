import { flushPromises, shallowMount } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";
import ActiveTasksView from "../views/tasks/ActiveTasksView.vue";

const api = vi.hoisted(() => ({
  get: vi.fn(),
  post: vi.fn(),
  put: vi.fn(),
  delete: vi.fn(),
}));
const confirm = vi.hoisted(() => vi.fn());

interface TaskViewState {
  tasks: Array<{ id: string; kind?: string; title: string; generation: number; enabled: number }>;
  form: {
    kind: string;
    title: string;
    content: string;
    remindAt: string;
    repeatRule: string;
    weekdays: number[];
    intervalSeconds: number;
    cron: string;
    timezone: string;
    endAt: string;
    maxOccurrences: number;
    systemNotification: boolean;
  };
  error: string;
  createError: string;
  editError: string;
  createOpen: boolean;
  editOpen: boolean;
  historyOpen: boolean;
  historyError: string;
  openCreate(): void;
  openEdit(task: { id: string; kind?: string; title: string; content?: string; localRemindAt?: string; remindAt?: string; repeatRule?: string; recurrence?: { type?: string }; timezone?: string; generation?: number; enabled?: number; systemNotification?: boolean }): void;
  createTask(): Promise<void>;
  saveTask(): Promise<void>;
  removeTask(task: { id: string; title: string; generation: number }): Promise<void>;
  runAction(task: { id: string; generation: number }, action: string): Promise<void>;
  trigger(task: { id: string; title: string; kind: string; generation: number; enabled: number }): Promise<void>;
}

vi.mock("@/composables/useApi", () => ({ apiClient: api }));
vi.mock("element-plus", async (importOriginal) => {
  const actual = await importOriginal<typeof import("element-plus")>();
  return {
    ...actual,
    ElMessage: { success: vi.fn(), warning: vi.fn(), error: vi.fn() },
    ElMessageBox: { confirm },
  };
});

function openView() {
  const wrapper = shallowMount(ActiveTasksView, {
    global: {
      directives: { loading: {} },
      stubs: {
        ElDialog: true,
        ElForm: true,
        ElFormItem: true,
        ElInput: true,
        ElSelect: true,
        ElOption: true,
        ElButton: true,
        ElEmpty: true,
        ElAlert: true,
        ElTag: true,
        ElSwitch: true,
        RouterLink: true,
      },
    },
  });
  const instance = wrapper.vm.$ as unknown as { setupState: TaskViewState };
  return { wrapper, view: instance.setupState };
}

describe("桌面主动任务合并页面", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    api.get.mockResolvedValue({ data: { data: [] } });
    api.post.mockResolvedValue({ data: { data: {} } });
    api.put.mockResolvedValue({ data: { data: {} } });
    api.delete.mockResolvedValue({ data: { data: {} } });
    confirm.mockResolvedValue(true);
  });

  it("默认一次加载两类任务且不再按 kind 过滤", async () => {
    api.get.mockResolvedValue({
      data: {
        data: [
          { id: "task-a", kind: "user_reminder", title: "喝水", generation: 1, enabled: 1 },
          { id: "task-b", kind: "proactive_task", title: "问候", generation: 2, enabled: 1 },
        ],
      },
    });
    const { wrapper, view } = openView();
    await flushPromises();
    expect(api.get).toHaveBeenCalledWith("/api/reminders");
    expect(view.tasks.map((task) => task.id)).toEqual(["task-a", "task-b"]);
    wrapper.unmount();
  });

  it("在同一表单分别创建提醒与主动消息，只提交局部执行内容", async () => {
    const { wrapper, view } = openView();
    view.openCreate();
    view.form.title = "喝水";
    view.form.remindAt = "2030-12-31T20:00";
    await view.createTask();
    expect(api.post).toHaveBeenLastCalledWith(
      "/api/reminders",
      expect.objectContaining({
        title: "喝水",
        kind: "user_reminder",
        repeatRule: "none",
        recurrence: { type: "none" },
        systemNotification: true,
        enabled: true,
      }),
    );

    view.openCreate();
    view.form.kind = "proactive_task";
    view.form.title = "晚间问候";
    view.form.remindAt = "2030-12-31T21:00";
    view.form.repeatRule = "cron";
    view.form.cron = "0 21 * * *";
    await view.createTask();
    const payload = api.post.mock.calls.at(-1)?.[1] as Record<string, unknown>;
    expect(payload).toEqual(
      expect.objectContaining({
        title: "晚间问候",
        kind: "proactive_task",
        repeatRule: "cron",
        recurrence: { type: "cron", cron: "0 21 * * *" },
      }),
    );
    expect(payload).not.toHaveProperty("characterId");
    expect(payload).not.toHaveProperty("policy");
    expect(payload).not.toHaveProperty("conversationId");
    expect(payload).not.toHaveProperty("activeLevel");
    expect(payload).not.toHaveProperty("maxPerDay");
    wrapper.unmount();
  });

  it("编辑沿用记录真实 kind，并提交更新与既有启用状态", async () => {
    const { wrapper, view } = openView();
    view.openEdit({
      id: "task-b",
      kind: "proactive_task",
      title: "原问候",
      content: "内容",
      localRemindAt: "2030-12-31T21:00:00+08:00",
      repeatRule: "cron",
      timezone: "Asia/Shanghai",
      generation: 7,
      enabled: 0,
      systemNotification: false,
    });
    expect(view.editOpen).toBe(true);
    expect(view.form.kind).toBe("proactive_task");
    expect(view.form.timezone).toBe("Asia/Shanghai");
    expect(view.form.systemNotification).toBe(false);
    view.form.title = "新问候";
    await view.saveTask();
    expect(api.put).toHaveBeenCalledWith(
      "/api/reminders/task-b",
      expect.objectContaining({
        kind: "proactive_task",
        title: "新问候",
        generation: 7,
        enabled: 0,
        systemNotification: false,
      }),
    );
    const updatePayload = api.put.mock.calls[0][1] as Record<string, unknown>;
    expect(updatePayload).not.toHaveProperty("characterId");
    expect(updatePayload).not.toHaveProperty("policy");
    wrapper.unmount();
  });

  it("删除使用独立接口与版本号，不携带角色或会话", async () => {
    const { wrapper, view } = openView();
    await view.removeTask({ id: "task-a", title: "喝水", generation: 3 });
    expect(confirm).toHaveBeenCalled();
    expect(api.delete).toHaveBeenCalledWith("/api/reminders/task-a", {
      data: { generation: 3 },
    });
    wrapper.unmount();
  });

  it("加载失败与立即执行失败原样回显，操作成功仍走统一动作入口", async () => {
    api.get.mockRejectedValue(new Error("列表读取失败"));
    const { wrapper, view } = openView();
    await flushPromises();
    expect(view.error).toContain("列表读取失败");

    api.get.mockResolvedValue({ data: { data: [] } });
    api.post.mockRejectedValueOnce(new Error("触发被拒绝"));
    await view.trigger({ id: "task", title: "喝水", kind: "user_reminder", generation: 1, enabled: 1 });
    await flushPromises();
    expect(view.historyOpen).toBe(true);
    expect(view.historyError).toContain("触发被拒绝");

    api.post.mockResolvedValueOnce({ data: { data: {} } });
    await view.runAction({ id: "task", generation: 1 }, "pause");
    expect(api.post).toHaveBeenLastCalledWith("/api/reminders/task/action", {
      action: "pause",
      generation: 1,
    });
    wrapper.unmount();
  });
});
