import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { beforeEach, describe, expect, it, vi } from "vitest";

const route = vi.hoisted(() => ({
  path: "/chat",
  fullPath: "/chat",
  query: {} as Record<string, string>,
}));
const push = vi.hoisted(() => vi.fn());
const replace = vi.hoisted(() => vi.fn());
const get = vi.hoisted(() => vi.fn());
const previewStyle = vi.hoisted(() => vi.fn());

vi.mock("vue-router", () => ({
  useRoute: () => route,
  useRouter: () => ({ push, replace }),
}));
vi.mock("element-plus", () => ({
  ElMessage: { error: vi.fn(), success: vi.fn() },
}));
vi.mock("@/composables/useApi", () => ({ apiClient: { get } }));
vi.mock("@/runtime/owned-chat-management", () => ({ ownedChatRuntimeRequest: vi.fn() }));
vi.mock("@/views/kernel/tasks/api", () => ({ decideSourceTaskApproval: vi.fn() }));
vi.mock("@/components/extension/ExtensionSlot.vue", () => ({ default: { template: "<div />" } }));
vi.mock("@/ui-runtime/styleCommand", () => ({ executeStyleCommand: previewStyle }));

import AgentApprovalGuard from "../components/OperationApprovalDialog.vue";
import { ownedChatRuntimeRequest } from "@/runtime/owned-chat-management";

const stubs = {
  ElDialog: {
    props: ["modelValue"],
    template: '<div data-test="approval-dialog" :data-visible="String(modelValue)"><slot name="header" /><slot /><slot name="footer" /></div>',
  },
  ElAlert: { template: "<div><slot /></div>" },
  ElTag: { template: "<span><slot /></span>" },
  ElButton: { template: "<button><slot /></button>" },
  ElTimeline: { template: "<div><slot /></div>" },
  ElTimelineItem: { template: "<div><slot /></div>" },
};

describe("attention action guard", () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    route.path = "/chat";
    route.fullPath = "/chat";
    route.query = {};
    get.mockReset();
    push.mockReset();
    replace.mockReset();
    previewStyle.mockReset();
  });

  it("shows the style diff in the shared tool approval dialog", async () => {
    route.query = { conversationId: "conversation-1" };
    route.fullPath = "/chat?conversationId=conversation-1";
    previewStyle.mockResolvedValue({ diff: { addedRules: ["composer"] } });
    get.mockResolvedValue({ data: [{ id: "style-approval", kind: "agent_approval", priority: 100, requiresAction: true, conversationId: "conversation-1", approvalId: "approval-1", title: "工具执行需要批准", createdAt: "2026-11-02T10:00:00Z", payload: { toolName: "uiagent.appearance", arguments: JSON.stringify({ action: "apply", expectedRevision: 3, changes: { targets: [{ target: "chat.composer.input", properties: { opacity: 0.5 } }] } }) } }] });
    const wrapper = mount(AgentApprovalGuard, { global: { stubs, plugins: [createPinia()] } });
    await flushPromises();
    expect(wrapper.text()).toContain("样式变更预览");
    expect(wrapper.text()).toContain("composer");
    expect(wrapper.text()).toContain("chat.composer.input");
    expect(previewStyle).toHaveBeenCalledWith("preview", 3, expect.any(Object), "apply");
    wrapper.unmount();
  });

  it("does not show an attention dialog outside a conversation detail page", async () => {
    get.mockResolvedValue({
      data: [
        {
          id: "approval:one",
          kind: "agent_approval",
          priority: 100,
          requiresAction: true,
          conversationId: "conversation-1",
          title: "工具执行需要批准",
          summary: "workspace.write",
          reason: "等待确认",
          createdAt: "2026-11-02T10:00:00Z",
        },
      ],
    });
    const wrapper = mount(AgentApprovalGuard, { global: { stubs, plugins: [createPinia()] } });
    await flushPromises();
    expect(wrapper.get('[data-test="approval-dialog"]').attributes("data-visible")).toBe("false");
    wrapper.unmount();
  });

  it("only shows actionable items for the conversation bound by the route", async () => {
    route.query = { conversationId: "conversation-2" };
    route.fullPath = "/chat?conversationId=conversation-2";
    get.mockResolvedValue({
      data: [
        {
          id: "approval:one",
          kind: "agent_approval",
          priority: 100,
          requiresAction: true,
          conversationId: "conversation-1",
          title: "错误会话",
          summary: "read",
          reason: "等待确认",
          createdAt: "2026-11-02T10:00:00Z",
        },
        {
          id: "approval:two",
          kind: "agent_approval",
          priority: 100,
          requiresAction: true,
          conversationId: "conversation-2",
          title: "工具执行需要批准",
          summary: "workspace.write",
          reason: "等待确认",
          createdAt: "2026-11-02T10:01:00Z",
          payload: { arguments: "{}", riskLevel: "high" },
        },
      ],
    });
    const wrapper = mount(AgentApprovalGuard, { global: { stubs, plugins: [createPinia()] } });
    await flushPromises();
    expect(wrapper.get('[data-test="approval-dialog"]').attributes("data-visible")).toBe("true");
    expect(wrapper.text()).toContain("workspace.write");
    expect(wrapper.text()).not.toContain("错误会话");
    wrapper.unmount();
  });

  it("prioritizes the attention item carried by a notification deep link", async () => {
    route.query = { conversationId: "conversation-2", attentionId: "approval:linked" };
    route.fullPath = "/chat?conversationId=conversation-2&attentionId=approval%3Alinked";
    get.mockResolvedValue({
      data: [
        {
          id: "approval:high",
          kind: "task_failed",
          priority: 100,
          requiresAction: true,
          conversationId: "conversation-2",
          title: "更高优先级",
          summary: "other",
          reason: "等待恢复",
          createdAt: "2026-11-02T10:00:00Z",
        },
        {
          id: "approval:linked",
          kind: "agent_approval",
          priority: 90,
          requiresAction: true,
          conversationId: "conversation-2",
          title: "通知指向事项",
          summary: "workspace.patch",
          reason: "等待确认",
          createdAt: "2026-11-02T10:01:00Z",
          payload: { arguments: "{}", riskLevel: "medium" },
        },
      ],
    });
    const wrapper = mount(AgentApprovalGuard, { global: { stubs, plugins: [createPinia()] } });
    await flushPromises();
    expect(wrapper.text()).toContain("通知指向事项");
    wrapper.unmount();
  });

  it("clears the notification deep link when the user defers an item", async () => {
    route.query = { conversationId: "conversation-2", attentionId: "approval:linked", characterId: "character-1" };
    route.fullPath = "/chat?conversationId=conversation-2&attentionId=approval%3Alinked&characterId=character-1";
    get.mockResolvedValue({
      data: [
        {
          id: "approval:linked",
          kind: "agent_approval",
          priority: 100,
          requiresAction: true,
          conversationId: "conversation-2",
          title: "通知指向事项",
          summary: "workspace.patch",
          reason: "等待确认",
          createdAt: "2026-11-02T10:01:00Z",
          payload: { arguments: "{}", riskLevel: "medium" },
        },
      ],
    });
    const wrapper = mount(AgentApprovalGuard, { global: { stubs, plugins: [createPinia()] } });
    await flushPromises();
    await wrapper.findAll("button")[0].trigger("click");
    expect(replace).toHaveBeenCalledWith({
      path: "/chat",
      query: { conversationId: "conversation-2", characterId: "character-1" },
    });
    wrapper.unmount();
  });
});

describe("conversation scoped approval", () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    route.path = "/chat";
    route.query = { conversationId: "conversation-2" };
    route.fullPath = "/chat?conversationId=conversation-2";
    get.mockReset();
    vi.mocked(ownedChatRuntimeRequest).mockReset();
  });

  it("resolves an approval item that has no turn binding", async () => {
    get.mockResolvedValue({
      data: [
        {
          id: "approval:conversation",
          kind: "agent_approval",
          priority: 100,
          requiresAction: true,
          conversationId: "conversation-2",
          title: "插件执行需要批准",
          summary: "amitia_approval_probe",
          reason: "DSH 审核探针",
          createdAt: "2026-11-16T00:50:00Z",
          approvalId: "approval:conversation",
          payload: { arguments: "{}", riskLevel: "medium" },
        },
      ],
    });
    vi.mocked(ownedChatRuntimeRequest).mockResolvedValue({ id: "approval:conversation", turnId: "", approved: true });
    const wrapper = mount(AgentApprovalGuard, { global: { stubs, plugins: [createPinia()] } });
    await flushPromises();
    expect(wrapper.get('[data-test="approval-dialog"]').attributes("data-visible")).toBe("true");
    const approve = wrapper.findAll("button").find((button) => button.text().includes("本次允许"));
    expect(approve).toBeTruthy();
    await approve!.trigger("click");
    await flushPromises();
    const call = vi.mocked(ownedChatRuntimeRequest).mock.calls[0];
    expect(call[0]).toBe("approval");
    expect(call[1]).toMatchObject({ conversationId: "conversation-2", turnId: "", approvalId: "approval:conversation", approved: true });
    expect(get.mock.calls.some(([path]) => String(path).includes("attention"))).toBe(true);
    wrapper.unmount();
  });

  it("displays and clears live SSE approval requests without waiting for attention items", async () => {
    route.query = { conversationId: "meshconv1:device-a:conv-1" };
    route.fullPath = "/chat?conversationId=meshconv1%3Adevice-a%3Aconv-1";
    get.mockResolvedValue({ data: [] });
    previewStyle.mockResolvedValue({ diff: { addedRules: ["chat.composer.input"] } });
    const wrapper = mount(AgentApprovalGuard, { global: { stubs, plugins: [createPinia()] } });
    await flushPromises();
    expect(wrapper.get('[data-test="approval-dialog"]').attributes("data-visible")).toBe("false");

    window.dispatchEvent(new CustomEvent("amitia:agent-approval", {
      detail: {
        action: "requested",
        id: "approval-live-1",
        approvalId: "approval-live-1",
        conversationId: "meshconv1:device-a:conv-1",
        roleId: "role-1",
        turnId: "turn-1",
        toolName: "uiagent.appearance",
        riskLevel: "medium",
        arguments: JSON.stringify({ action: "apply", expectedRevision: 3, changes: { targets: [{ target: "chat.composer.input", properties: { backgroundColor: "#000000" } }] } }),
      },
    }));
    await flushPromises();
    expect(wrapper.get('[data-test="approval-dialog"]').attributes("data-visible")).toBe("true");
    expect(wrapper.text()).toContain("uiagent.appearance");

    window.dispatchEvent(new CustomEvent("amitia:agent-approval", {
      detail: {
        action: "resolved",
        id: "approval-live-1",
        conversationId: "meshconv1:device-a:conv-1",
        turnId: "turn-1",
        approved: false,
      },
    }));
    await flushPromises();
    expect(wrapper.get('[data-test="approval-dialog"]').attributes("data-visible")).toBe("false");
    wrapper.unmount();
  });
});
