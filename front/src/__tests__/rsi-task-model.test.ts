import { describe, expect, it } from "vitest";
import type { RSICampaignRecord, RSIEvolutionReceipt } from "@/views/kernel/rsi-api";
import { buildRSITaskCardModel, describeUnknownVerdict } from "@/views/kernel/rsi-task-model";

function receipt(overrides: Partial<RSIEvolutionReceipt> = {}): RSIEvolutionReceipt {
  return {
    goalId: "goal-1",
    campaignId: "cmp-1",
    status: "accepted",
    queued: true,
    created: true,
    ...overrides,
  };
}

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
    ...overrides,
  };
}

describe("R09-02 普通聊天任务卡片模型", () => {
  it("从真实回执还原任务引用与阶段，不把已入队当成功", () => {
    const model = buildRSITaskCardModel({ receipt: receipt({ campaignStatus: "queued", status: "accepted" }) });
    expect(model).not.toBeNull();
    expect(model?.goalId).toBe("goal-1");
    expect(model?.campaignId).toBe("cmp-1");
    expect(model?.phase.status).toBe("queued");
    expect(model?.phase.isTerminalSuccess).toBe(false);
    expect(model?.verified).toBe(false);
    expect(model?.retryMode).toBe("none");
  });

  it("服务端 completed 才算真实 verified，且显示核验标记而非晋升", () => {
    const model = buildRSITaskCardModel({
      receipt: receipt({ campaignStatus: "completed", status: "applied" }),
      campaign: campaign({ status: "completed", attempt: 3, maxAttempts: 3 }),
    });
    expect(model?.verified).toBe(true);
    expect(model?.phase.label).toBe("已生效已核验");
    expect(model?.phase.tagType).toBe("success");
    expect(model?.phase.label).not.toContain("晋升");
    expect(model?.retryMode).toBe("none");
    expect(model?.canCancel).toBe(false);
  });

  it("promoted 不当作 verified：降级为待核验，不显示成功终局", () => {
    const model = buildRSITaskCardModel({
      receipt: receipt({ campaignStatus: "promoted", status: "applied" }),
    });
    expect(model?.verified).toBe(false);
    expect(model?.phase.status).toBe("applied_unverified");
    expect(model?.phase.isTerminalSuccess).toBe(false);
    expect(model?.phase.tagType).not.toBe("success");
  });

  it("failed 保留原始错误原文并允许重试", () => {
    const raw = "rsi campaign: verification missing: builder exit 7";
    const model = buildRSITaskCardModel({
      receipt: receipt({ campaignStatus: "failed", status: "failed" }),
      campaign: campaign({ status: "failed", lastError: raw }),
    });
    expect(model?.lastError).toBe(raw);
    expect(model?.phase.tagType).toBe("danger");
    expect(model?.retryMode).toBe("retry");
  });

  it("applied_unverified 与 waiting_approval 都不开放盲重试", () => {
    const applied = buildRSITaskCardModel({
      receipt: receipt({ campaignStatus: "applied_unverified", status: "applied" }),
      campaign: campaign({ status: "applied_unverified" }),
    });
    expect(applied?.verified).toBe(false);
    expect(applied?.retryMode).toBe("none");
    expect(applied?.retryDisabledReason).toContain("核验");

    const approval = buildRSITaskCardModel({
      receipt: receipt({ campaignStatus: "waiting_approval", status: "waiting_approval" }),
      campaign: campaign({ status: "waiting_approval" }),
    });
    expect(approval?.pendingApproval).toBe(true);
    expect(approval?.retryMode).toBe("none");
    expect(approval?.retryDisabledReason).toContain("审批");
  });

  it("unknown 未对账时走核实语义；unverifiable 只允许查看/取消", () => {
    const pending = buildRSITaskCardModel({
      receipt: receipt({ campaignStatus: "unknown", status: "unknown" }),
      campaign: campaign({ status: "unknown" }),
    });
    expect(pending?.retryMode).toBe("reconcile");
    expect(pending?.unknown).toBeNull();

    const unverifiable = buildRSITaskCardModel({
      campaign: campaign({
        status: "unknown",
        unknownReconciliation: { verdict: "unverifiable", reason: "kernel container unavailable", allowedActions: ["inspect", "cancel"] },
      }),
    });
    expect(unverifiable?.retryMode).toBe("none");
    expect(unverifiable?.retryDisabledReason).toContain("无法核实");
    expect(unverifiable?.canCancel).toBe(true);
    expect(unverifiable?.unknown?.reason).toContain("kernel container unavailable");
  });

  it("unknown 对账为 not_applied 且允许 retry 时才恢复重试", () => {
    const model = buildRSITaskCardModel({
      campaign: campaign({
        status: "unknown",
        unknownReconciliation: { verdict: "not_applied", reason: "no side effect observed", allowedActions: ["retry"] },
      }),
    });
    expect(model?.retryMode).toBe("retry");
    expect(describeUnknownVerdict("not_applied")).toBe("未生效（可重试）");
    expect(describeUnknownVerdict("applied")).toBe("已生效（对账核实）");
  });

  it("尚未生成 campaign 的回执不显示无效取消按钮", () => {
    const model = buildRSITaskCardModel({ receipt: receipt({ status: "pending_target", campaignId: undefined, campaignStatus: undefined }) });
    expect(model?.campaignId).toBe("");
    expect(model?.canCancel).toBe(false);
  });

  it("attempt/maxAttempts 与粗粒度进度如实展示", () => {
    const running = buildRSITaskCardModel({ campaign: campaign({ status: "running", attempt: 2, maxAttempts: 4 }) });
    expect(running?.attempt).toBe(2);
    expect(running?.maxAttempts).toBe(4);
    expect(running?.progress).toBe(50);

    const verified = buildRSITaskCardModel({ campaign: campaign({ status: "completed", attempt: 4, maxAttempts: 4 }) });
    expect(verified?.progress).toBe(100);
  });
});
