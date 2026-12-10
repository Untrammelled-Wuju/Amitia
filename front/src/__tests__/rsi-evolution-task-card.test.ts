import { mount, flushPromises } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";

const control = vi.hoisted(() => vi.fn());
const fetchCampaigns = vi.hoisted(() => vi.fn());

vi.mock("@/views/kernel/rsi-api", () => ({
  controlRSICampaign: control,
  fetchRSICampaigns: fetchCampaigns,
  extractRawError: (cause: unknown) => (cause instanceof Error ? cause.message : String(cause)),
}));

vi.mock("element-plus", () => ({ ElMessage: vi.fn() }));

import RsiEvolutionTaskCard from "@/components/chat/RsiEvolutionTaskCard.vue";
import type { RSICampaignRecord } from "@/views/kernel/rsi-api";

function campaign(overrides: Partial<RSICampaignRecord> = {}): RSICampaignRecord {
  return {
    id: "cmp-1",
    goalId: "goal-1",
    objective: "提升检索稳定性",
    phase: "research",
    status: "queued",
    attempt: 0,
    maxAttempts: 3,
    revision: 1,
    updatedAt: "2026-12-08T10:00:00Z",
    ...overrides,
  };
}

async function mountCard(target: Partial<RSICampaignRecord> | null) {
  const wrapper = mount(RsiEvolutionTaskCard, {
    props: target ? { campaign: campaign(target), receipt: null } : { receipt: { goalId: "goal-1", campaignId: "cmp-1", status: "accepted" }, campaign: null },
  });
  await flushPromises();
  return wrapper;
}

describe("R09-02 普通聊天任务卡片", () => {
  beforeEach(() => {
    control.mockReset();
    fetchCampaigns.mockReset();
    fetchCampaigns.mockResolvedValue({ campaigns: [], total: 0, offset: 0 });
  });

  it("failed 卡片展示原始错误原文并提供重试入口", async () => {
    const raw = "rsi campaign: verification missing: builder exit 7";
    const wrapper = await mountCard({ status: "failed", lastError: raw });
    expect(wrapper.text()).toContain("执行失败");
    await wrapper.find(".rsi-task-error-toggle").trigger("click");
    const errorText = wrapper.find(".rsi-task-error-text");
    expect(errorText.exists()).toBe(true);
    expect(errorText.text()).toBe(raw);

    const retry = wrapper.find(".rsi-task-action--retry");
    expect(retry.exists()).toBe(true);
    expect(retry.text()).toBe("重试");
    expect(wrapper.find(".rsi-task-action--danger").exists()).toBe(false);
  });

  it("applied_unverified 不渲染重试按钮，并说明未核验", async () => {
    const wrapper = await mountCard({ status: "applied_unverified" });
    expect(wrapper.text()).toContain("已写入待核验");
    expect(wrapper.find(".rsi-task-action--retry").exists()).toBe(false);
    expect(wrapper.text()).toContain("不开放盲重试");
  });

  it("unknown + unverifiable 只允许查看/取消，重试被禁用说明", async () => {
    const wrapper = await mountCard({
      status: "unknown",
      unknownReconciliation: { verdict: "unverifiable", reason: "kernel container unavailable", allowedActions: ["inspect", "cancel"] },
    });
    expect(wrapper.find(".rsi-task-action--retry").exists()).toBe(false);
    expect(wrapper.text()).toContain("无法核实真实副作用");
    expect(wrapper.text()).toContain("kernel container unavailable");
    expect(wrapper.find(".rsi-task-action--danger").exists()).toBe(true);
  });

  it("unknown 未对账时按钮为核实并重试，不伪装成普通重试", async () => {
    const wrapper = await mountCard({ status: "unknown" });
    const retry = wrapper.find(".rsi-task-action--retry");
    expect(retry.exists()).toBe(true);
    expect(retry.text()).toBe("核实并重试");
  });

  it("completed 显示已核验而非已晋升，且不出现重试/取消", async () => {
    const wrapper = await mountCard({ status: "completed", attempt: 3, maxAttempts: 3 });
    expect(wrapper.text()).toContain("已生效已核验");
    expect(wrapper.text()).toContain("已核验");
    expect(wrapper.text()).not.toContain("已晋升");
    expect(wrapper.find(".rsi-task-action--retry").exists()).toBe(false);
    expect(wrapper.find(".rsi-task-action--danger").exists()).toBe(false);
  });

  it("取消调用既有控制端点并回传服务端确认结果", async () => {
    control.mockResolvedValue({ campaign: campaign({ id: "cmp-1", status: "cancelled" }) });
    const wrapper = await mountCard({ status: "running", attempt: 1, maxAttempts: 3 });
    await wrapper.find(".rsi-task-action--danger").trigger("click");
    await flushPromises();
    expect(control).toHaveBeenCalledWith("cmp-1", "cancel");
    expect(wrapper.emitted("changed")?.[0]).toEqual([campaign({ id: "cmp-1", status: "cancelled" })]);
  });

  it("控制失败时原始 422 文案在卡片内可查看，不改写不截断", async () => {
    control.mockRejectedValue(new Error("rsi campaign: cannot retry status running"));
    const wrapper = await mountCard({ status: "failed", lastError: "" });
    await wrapper.find(".rsi-task-action--retry").trigger("click");
    await flushPromises();
    await wrapper.find(".rsi-task-error-toggle").trigger("click");
    expect(wrapper.find(".rsi-task-error-text").text()).toBe("rsi campaign: cannot retry status running");
    expect(wrapper.emitted("error")?.[0]).toEqual(["rsi campaign: cannot retry status running"]);
  });
});
