import { mount, flushPromises } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";

const fetchStatus = vi.hoisted(() => vi.fn());
const fetchCampaigns = vi.hoisted(() => vi.fn());
const resolveApproval = vi.hoisted(() => vi.fn());

vi.mock("@/views/kernel/rsi-api", () => ({
  fetchRSIStatus: fetchStatus,
  fetchRSICampaigns: fetchCampaigns,
  resolveRSIApproval: resolveApproval,
  controlRSICampaign: vi.fn(),
  extractRawError: (cause: unknown) => (cause instanceof Error ? cause.message : String(cause)),
}));

vi.mock("element-plus", () => ({ ElMessage: vi.fn() }));

import RsiEvolutionTaskTray from "@/components/chat/RsiEvolutionTaskTray.vue";

function campaign(overrides: Record<string, unknown> = {}) {
  return {
    id: "cmp-1",
    goalId: "goal-1",
    objective: "提升检索稳定性",
    phase: "research",
    status: "running",
    attempt: 1,
    maxAttempts: 3,
    revision: 1,
    updatedAt: "2026-12-08T10:00:00Z",
    ...overrides,
  };
}

describe("R09-02 普通聊天任务托盘（刷新恢复）", () => {
  beforeEach(() => {
    fetchStatus.mockReset();
    fetchCampaigns.mockReset();
    resolveApproval.mockReset();
    fetchStatus.mockResolvedValue({ pendingApprovals: [], goals: [] });
    fetchCampaigns.mockResolvedValue({ campaigns: [], total: 0, offset: 0 });
  });

  it("挂载即从服务端恢复进行中任务与待审批，且过滤已核验终态", async () => {
    fetchCampaigns.mockResolvedValue({
      campaigns: [
        campaign({ id: "cmp-running", status: "running" }),
        campaign({ id: "cmp-done", status: "completed", updatedAt: "2026-12-08T09:00:00Z" }),
        campaign({ id: "cmp-cancelled", status: "cancelled" }),
      ],
      total: 3,
      offset: 0,
    });
    fetchStatus.mockResolvedValue({
      pendingApprovals: [{ id: "appr-1", action: "evolution.promote", target: "cand-1", summary: "晋升候选", status: "pending" }],
    });
    const wrapper = mount(RsiEvolutionTaskTray);
    await flushPromises();
    expect(wrapper.text()).toContain("提升检索稳定性");
    expect(wrapper.text()).toContain("待审批：evolution.promote");
    expect(wrapper.text()).not.toContain("cmp-done");
    expect(wrapper.findAll(".rsi-task-card")).toHaveLength(1);
    wrapper.unmount();
  });

  it("批准动作复用既有 RSI 审批端点并移除已处理项", async () => {
    fetchStatus.mockResolvedValue({
      pendingApprovals: [{ id: "appr-1", action: "evolution.promote", target: "cand-1", summary: "晋升候选", status: "pending" }],
    });
    resolveApproval.mockResolvedValue({ approval: { id: "appr-1", status: "approved" } });
    const wrapper = mount(RsiEvolutionTaskTray);
    await flushPromises();
    const approveButton = wrapper.findAll(".rsi-tray-approval-actions button").find((button) => button.text() === "批准");
    expect(approveButton).toBeTruthy();
    await approveButton!.trigger("click");
    await flushPromises();
    expect(resolveApproval).toHaveBeenCalledWith("appr-1", true);
    expect(wrapper.text()).not.toContain("待审批：evolution.promote");
    wrapper.unmount();
  });

  it("服务端读取失败时展示原始错误，不伪造空状态成功", async () => {
    fetchCampaigns.mockRejectedValue(new Error("rsi: campaign runner unavailable"));
    const wrapper = mount(RsiEvolutionTaskTray);
    await flushPromises();
    expect(wrapper.text()).toContain("rsi: campaign runner unavailable");
    wrapper.unmount();
  });
});
