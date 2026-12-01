import { flushPromises, mount } from "@vue/test-utils";
import ElementPlus from "element-plus";
import { createPinia, setActivePinia } from "pinia";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import ChatInput from "../components/ChatInput.vue";
import type { AgentSkillDefinition } from "../views/extensions/types";
import type { OwnedGroupMember } from "@/runtime/device-owned-chat";
import { useChatInputPreference } from "../composables/useChatInputPreference";

const fetchAgentSkillsMock = vi.hoisted(() => vi.fn());

vi.mock("../composables/useConversationWorkspace", async () => {
  const { ref } = await import("vue");
  return {
    useConversationWorkspace: () => ({
      currentWorkspace: ref(null),
      recentWorkspaces: ref([]),
      workspaceLoading: ref(false),
      refreshRecentWorkspaces: vi.fn(),
      loadConversationWorkspace: vi.fn(),
      chooseWorkspaceDirectory: vi.fn(),
      selectWorkspaceMount: vi.fn(),
      clearWorkspace: vi.fn(),
    }),
  };
});

vi.mock("../views/extensions/api", () => ({
  fetchAgentSkills: fetchAgentSkillsMock,
}));

const skills = [
  {
    id: "skill-a",
    extensionId: "extension-a",
    name: "browser-research",
    displayName: "浏览器研究",
    description: "检索网页并整理资料",
    shortDescription: "检索网页",
    scope: "global",
    enabled: true,
    source: "agent_skill",
    metadata: {},
    contentHash: "hash-a",
    resources: [],
    toolMappings: [],
    mcpDependencies: [],
    compatibilityStatus: "compatible",
    warnings: [],
    createdAt: "2026-10-27T00:00:00Z",
    updatedAt: "2026-10-27T00:00:00Z",
  },
] as AgentSkillDefinition[];

const members = [
  {
    memberId: "member-a",
    characterId: "role-a",
    roleOwnerId: "owner",
    characterName: "角色甲",
    status: "active",
    orderIndex: 0,
    joinedSequence: 0,
    historyStartSequence: 0,
    characterRevision: 1,
  },
] as OwnedGroupMember[];

function page(items = skills) {
  return {
    items,
    total: items.length,
    page: 1,
    pageSize: 50,
  };
}

async function mountInput(props: Record<string, unknown> = {}) {
  const pinia = createPinia();
  setActivePinia(pinia);
  return mount(ChatInput, {
    attachTo: document.body,
    props,
    global: {
      plugins: [pinia, ElementPlus],
    },
  });
}

describe("ChatInput command palette", () => {
  beforeEach(() => {
    localStorage.clear();
    const overlayRoot = document.createElement("div");
    overlayRoot.id = "amitia-overlay-root";
    document.body.appendChild(overlayRoot);
    fetchAgentSkillsMock.mockReset();
    fetchAgentSkillsMock.mockResolvedValue(page());
  });

  afterEach(() => {
    vi.restoreAllMocks();
    useChatInputPreference().reloadPreference();
    document.body.innerHTML = "";
  });

  it("preference failure pauses Enter sending while preserving button sending and reload", async () => {
    const wrapper = await mountInput();
    try {
      await flushPromises();
      const failure = new Error("preference read failed", { cause: new Error("storage denied") });
      const read = vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => { throw failure; });
      useChatInputPreference().reloadPreference();
      read.mockRestore();
      await flushPromises();
      const alert = wrapper.get(".chat-input-preference-error");
      expect(alert.get("pre").text()).toContain("preference read failed");
      expect(alert.get("pre").text()).toContain("storage denied");
      expect(alert.get("pre").text()).toContain("stack");
      await wrapper.get("textarea").setValue("manual send");
      await wrapper.get("textarea").trigger("keydown", { key: "Enter" });
      expect(wrapper.emitted("send")).toBeUndefined();
      await wrapper.get('[data-amitia-ui="chat.composer.send"]').trigger("click");
      expect(wrapper.emitted("send")?.[0]).toEqual(["manual send"]);
      await alert.get("button").trigger("click");
      await flushPromises();
      expect(wrapper.find(".chat-input-preference-error").exists()).toBe(false);
      await wrapper.get("textarea").setValue("keyboard send");
      await wrapper.get("textarea").trigger("keydown", { key: "Enter" });
      expect(wrapper.emitted("send")?.[1]).toEqual(["keyboard send"]);
    } finally {
      wrapper.unmount();
    }
  });

  it("uses one file input and one upload row in the plus menu", async () => {
    const wrapper = await mountInput();
    await flushPromises();
    expect(wrapper.findAll('input[type="file"]')).toHaveLength(1);
    expect(wrapper.get('input[type="file"]').attributes("accept")).toBeUndefined();

    await wrapper.get(".add-btn").trigger("click");
    const picker = wrapper.get(".composer-picker");
    expect(picker.classes()).toContain("composer-picker");
    expect(wrapper.findAll(".picker-action")).toHaveLength(1);
    expect(wrapper.get(".picker-action").text()).toContain("上传文件");
    expect(wrapper.find(".picker-action .picker-icon .el-icon").exists()).toBe(
      true,
    );
    expect(wrapper.get(".picker-option").text()).toContain("浏览器研究");
    expect(wrapper.get("textarea").attributes("aria-activedescendant")).toBe(
      "composer-picker-upload",
    );
    wrapper.unmount();
  });

  it("mounts the composer dock and toolbar extension seats", async () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    const wrapper = mount(ChatInput, {
      props: {
        characterId: "role-a",
        conversationId: "conversation-a",
      },
      global: {
        plugins: [pinia, ElementPlus],
        stubs: {
          ExtensionSlot: {
            props: ["slotId", "context"],
            template: '<div :data-slot-id="slotId"><slot /></div>',
          },
        },
      },
    });
    await flushPromises();
    const slotIds = wrapper.findAll("[data-slot-id]").map((item) => item.attributes("data-slot-id"));
    expect(slotIds).toEqual(expect.arrayContaining([
      "chat.composer.dock.top",
      "chat.composer.dock.bottom",
      "chat.composer.bar",
      "chat.composer.left",
      "chat.composer.right",
      "chat.composer.overlay",
      "chat.composer.model",
      "chat.composer.model.label",
      "chat.composer.permission",
    ]));
    await wrapper.get(".model-effort-trigger").trigger("click");
    await flushPromises();
    expect(document.querySelector('[data-slot-id="chat.composer.model.options"]')).not.toBeNull();
    wrapper.unmount();
  });

  it("opens skills from slash and selects with the keyboard", async () => {
    const wrapper = await mountInput();
    await flushPromises();
    await wrapper.get("textarea").setValue("/");
    await new Promise((resolve) => setTimeout(resolve, 200));
    await flushPromises();

    expect(wrapper.get(".composer-picker").text()).toContain("选择技能");
    await wrapper.get("textarea").trigger("keydown", { key: "Enter" });
    await flushPromises();

    expect(wrapper.find(".composer-picker").exists()).toBe(false);
    expect(wrapper.get(".skill-context-chip").text()).toContain(
      "$browser-research",
    );
    wrapper.unmount();
  });

  it("only opens mentions in group chats and inserts the selected member", async () => {
    const direct = await mountInput();
    await flushPromises();
    await direct.get("textarea").setValue("@");
    expect(direct.find(".composer-picker").exists()).toBe(false);
    direct.unmount();

    const group = await mountInput({
      isGroup: true,
      groupMembers: members,
    });
    await flushPromises();
    await group.get("textarea").setValue("@");
    expect(group.get(".composer-picker").text()).toContain("群成员");

    await group.get("textarea").trigger("keydown", { key: "ArrowDown" });
    await group.get("textarea").trigger("keydown", { key: "Enter" });
    await flushPromises();
    expect(group.get("textarea").element.value).toBe("@角色甲 ");
    group.unmount();
  });

  it("loads the next skill page when the list reaches the bottom", async () => {
    fetchAgentSkillsMock
      .mockResolvedValueOnce({ ...page(), total: 100 })
      .mockResolvedValueOnce({ ...page(), page: 2 });
    const wrapper = await mountInput();
    await flushPromises();
    await wrapper.get(".add-btn").trigger("click");

    const list = wrapper.get(".picker-list");
    Object.defineProperty(list.element, "scrollHeight", {
      configurable: true,
      value: 300,
    });
    Object.defineProperty(list.element, "clientHeight", {
      configurable: true,
      value: 200,
    });
    Object.defineProperty(list.element, "scrollTop", {
      configurable: true,
      value: 80,
    });
    await list.trigger("scroll");
    await flushPromises();

    expect(fetchAgentSkillsMock).toHaveBeenLastCalledWith(
      expect.objectContaining({ page: 2, pageSize: 50 }),
    );
    wrapper.unmount();
  });

  it("keeps picked files pending until the user sends them", async () => {
    const wrapper = await mountInput();
    await flushPromises();
    const input = wrapper.get('input[type="file"]');
    expect(input.attributes("multiple")).toBeDefined();
    const report = new File(["report"], "report.pdf", {
      type: "application/pdf",
    });
    const deck = new File(["deck"], "deck.pptx", {
      type: "application/vnd.openxmlformats-officedocument.presentationml.presentation",
    });
    Object.defineProperty(input.element, "files", {
      configurable: true,
      value: [report, deck],
    });
    await input.trigger("change");
    await flushPromises();

    expect(wrapper.emitted("file")).toBeUndefined();
    expect(wrapper.emitted("sendFiles")).toBeUndefined();
    const cards = wrapper.findAll(".attachment-card");
    expect(cards).toHaveLength(2);
    expect(cards[0].text()).toContain("report.pdf");
    expect(cards[1].text()).toContain("deck.pptx");

    await wrapper.get(".context-remove").trigger("click");
    await flushPromises();
    expect(wrapper.findAll(".attachment-card")).toHaveLength(1);

    await wrapper.get("textarea").setValue("看下这份材料");
    await wrapper.get('[data-amitia-ui="chat.composer.send"]').trigger("click");
    await flushPromises();

    expect(wrapper.emitted("sendFiles")?.[0]).toEqual(["看下这份材料", [deck]]);
    expect(wrapper.findAll(".attachment-card")).toHaveLength(0);
    expect(wrapper.get("textarea").element.value).toBe("");
    wrapper.unmount();
  });
});
