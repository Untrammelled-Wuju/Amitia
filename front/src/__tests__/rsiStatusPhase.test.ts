import { describe, expect, it } from "vitest";
import {
  campaignControlDecision,
  campaignControlNotice,
  noticeKindForRSIStatus,
  presentRSIPhase,
  shouldShowRetryAction,
} from "../views/kernel/rsi-status-phase";

const CANONICAL_FOUR = ["queued", "running", "failed", "applied"] as const;

describe("P09-03 RSI 面板四态展示", () => {
  it("mock queued/running/failed/applied 四态映射到真实阶段", () => {
    const queued = presentRSIPhase("queued");
    expect(queued.status).toBe("queued");
    expect(queued.label).toBe("排队中");
    expect(queued.tagType).toBe("info");
    expect(queued.isTerminalSuccess).toBe(false);

    const running = presentRSIPhase("running");
    expect(running.status).toBe("running");
    expect(running.label).toBe("执行中");
    expect(running.tagType).toBe("primary");
    expect(running.isTerminalSuccess).toBe(false);

    const failed = presentRSIPhase("failed");
    expect(failed.status).toBe("failed");
    expect(failed.label).toBe("执行失败");
    expect(failed.tagType).toBe("danger");
    expect(failed.isTerminalSuccess).toBe(false);

    const applied = presentRSIPhase("applied");
    expect(applied.status).toBe("applied");
    expect(applied.label).toBe("已应用待确认");
    expect(applied.isTerminalSuccess).toBe(false);
  });

  it("queued 不得显示成功（负向断言）", () => {
    const phase = presentRSIPhase("queued");
    expect(phase.isTerminalSuccess).toBe(false);
    expect(phase.tagType).not.toBe("success");
    expect(noticeKindForRSIStatus("queued")).not.toBe("success");
    expect(noticeKindForRSIStatus("queued")).toBe("info");
  });

  it("running 不得显示成功", () => {
    const phase = presentRSIPhase("running");
    expect(phase.isTerminalSuccess).toBe(false);
    expect(phase.tagType).not.toBe("success");
    expect(noticeKindForRSIStatus("running")).not.toBe("success");
    expect(noticeKindForRSIStatus("running")).toBe("info");
  });

  it("failed 显示 error，不得显示成功", () => {
    const phase = presentRSIPhase("failed");
    expect(phase.tagType).toBe("danger");
    expect(phase.isTerminalSuccess).toBe(false);
    expect(noticeKindForRSIStatus("failed")).toBe("error");
    expect(noticeKindForRSIStatus("failed")).not.toBe("success");
  });

  it("applied 为已应用待确认：warning，不得显示成功；verified 才是终局成功", () => {
    const applied = presentRSIPhase("applied");
    expect(applied.label).toBe("已应用待确认");
    expect(applied.isTerminalSuccess).toBe(false);
    expect(noticeKindForRSIStatus("applied")).not.toBe("success");
    expect(noticeKindForRSIStatus("applied")).toBe("warning");

    const verified = presentRSIPhase("verified");
    expect(verified.label).toBe("已生效已核验");
    expect(verified.isTerminalSuccess).toBe(true);
    expect(noticeKindForRSIStatus("verified")).toBe("success");
  });

  it("canonical 四态一律不触发 success 通知", () => {
    for (const status of CANONICAL_FOUR) {
      expect(noticeKindForRSIStatus(status)).not.toBe("success");
      expect(presentRSIPhase(status).isTerminalSuccess).toBe(false);
    }
  });

  it("未知/空状态不得伪造为成功", () => {
    expect(noticeKindForRSIStatus("")).not.toBe("success");
    expect(noticeKindForRSIStatus(undefined)).not.toBe("success");
    expect(noticeKindForRSIStatus(null)).not.toBe("success");
    expect(presentRSIPhase("").isTerminalSuccess).toBe(false);
    expect(presentRSIPhase(undefined).label).toContain("状态未知");
    expect(presentRSIPhase("totally-unknown").isTerminalSuccess).toBe(false);
  });

  it("正常聊天回执状态映射到既有阶段，且一律不伪造成功", () => {
    expect(presentRSIPhase("accepted").status).toBe("queued");
    expect(presentRSIPhase("auto_evolve_disabled").status).toBe("paused");
    expect(presentRSIPhase("pending_target").status).toBe("waiting_device");
    expect(presentRSIPhase("capability_reused").status).toBe("evaluated");
    for (const status of ["accepted", "auto_evolve_disabled", "pending_target", "capability_reused"]) {
      expect(presentRSIPhase(status).isTerminalSuccess).toBe(false);
      expect(noticeKindForRSIStatus(status)).not.toBe("success");
    }
  });

  it("仅 verified/promoted 终局成功可显示 success", () => {
    expect(presentRSIPhase("verified").tagType).toBe("success");
    expect(presentRSIPhase("promoted").isTerminalSuccess).toBe(true);
    expect(noticeKindForRSIStatus("promoted")).toBe("success");
    expect(noticeKindForRSIStatus("completed")).toBe("success");
    expect(noticeKindForRSIStatus("applied_unverified")).not.toBe("success");
    expect(noticeKindForRSIStatus("waiting_approval")).not.toBe("success");
    expect(noticeKindForRSIStatus("paused")).not.toBe("success");
  });
});

describe("P09-03 任务控制结果提示（campaignControlNotice）", () => {
  it("queued 的控制结果不得显示成功", () => {
    const notice = campaignControlNotice("queued");
    expect(notice.type).not.toBe("success");
    expect(notice.type).toBe("info");
    expect(notice.message).toBe("任务状态：排队中");
  });

  it("running 的控制结果不得显示成功", () => {
    const notice = campaignControlNotice("running");
    expect(notice.type).not.toBe("success");
    expect(notice.message).toBe("任务状态：执行中");
  });

  it("failed 的控制结果显示 error，不得显示成功", () => {
    const notice = campaignControlNotice("failed");
    expect(notice.type).toBe("error");
    expect(notice.message).toBe("任务状态：执行失败");
  });

  it("applied_unverified 的控制结果为 warning，不得显示成功", () => {
    const notice = campaignControlNotice("applied_unverified");
    expect(notice.type).toBe("warning");
    expect(notice.message).toBe("任务状态：已写入待核验");
  });

  it("completed 与 verified 才允许 success", () => {
    expect(campaignControlNotice("completed").type).toBe("success");
    expect(campaignControlNotice("verified").type).toBe("success");
    expect(campaignControlNotice("unknown").type).toBe("warning");
    expect(campaignControlNotice("unknown").message).toContain("核实");
  });
});

describe("P09-03b 任务重试（retry）", () => {
  it("仅 failed 与 unknown 显示重试入口（负向断言）", () => {
    expect(shouldShowRetryAction("failed")).toBe(true);
    expect(shouldShowRetryAction("unknown")).toBe(true);
    for (const status of [
      "queued",
      "running",
      "paused",
      "waiting_approval",
      "completed",
      "cancelled",
      "applied_unverified",
      "",
    ]) {
      expect(shouldShowRetryAction(status)).toBe(false);
    }
    expect(shouldShowRetryAction(undefined)).toBe(false);
    expect(shouldShowRetryAction(null)).toBe(false);
  });

  it("retry 命中 queued 幂等结果时静默成功（无提示、非失败）", () => {
    const decision = campaignControlDecision("retry", "queued");
    expect(decision.silent).toBe(true);
    expect(decision.notice).toBeUndefined();
  });

  it("retry 的非 queued 结果按真实状态提示，不伪造成功", () => {
    const running = campaignControlDecision("retry", "running");
    expect(running.silent).toBe(false);
    expect(running.notice?.type).not.toBe("success");
    expect(running.notice?.message).toBe("任务状态：执行中");

    const failed = campaignControlDecision("pause", "failed");
    expect(failed.silent).toBe(false);
    expect(failed.notice?.type).toBe("error");
    expect(failed.notice?.message).toBe("任务状态：执行失败");

    const unknown = campaignControlDecision("cancel", "unknown");
    expect(unknown.silent).toBe(false);
    expect(unknown.notice?.type).not.toBe("success");
    expect(unknown.notice?.message).toContain("核实");
  });
});
