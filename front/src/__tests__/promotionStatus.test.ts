import { describe, expect, it } from "vitest";
import {
  normalizeEvents,
  phaseFor,
  phaseLabel,
  projectPromotionStatus,
  type PromotionEventInput,
  type PromotionSnapshotInput,
} from "@/views/kernel/promotion-status";

function snapshot(overrides: PromotionSnapshotInput = {}): PromotionSnapshotInput {
  return {
    goal: "cap.memory.write",
    targetMode: "自动",
    capabilityId: "cap.memory.write",
    version: "1.1.0",
    submitterId: "user-submitter",
    publisherId: "operator-publisher",
    approverId: "user-owner",
    evidenceDigest: "ev:1234",
    receiptCount: 2,
    candidateId: "candidate",
    candidateVersion: "1.1.0",
    championId: "champion",
    championVersion: "1.0.0",
    rolledBack: false,
    rollbackDigest: "snap:champion",
    events: [{ sequence: 1, stage: "decision", state: "proposed", percentage: 0 }],
    ...overrides,
  };
}

describe("promotion status projection", () => {
  it("判定空输入为未开始且不猜测字段", () => {
    const view = projectPromotionStatus();
    expect(view.phase).toBe("idle");
    expect(view.phaseLabel).toBe("未开始");
    expect(view.goal).toBe("未提供");
    expect(view.entry).toBe("未提供 · 未提供 · 未提供");
    expect(view.pair).toEqual({
      submitter: "未提供",
      publisher: "未提供",
      approver: "未提供",
      separated: false,
      ready: false,
    });
    expect(view.rollback.verified).toBe(false);
    expect(view.percentage).toBe(0);
    expect(view.receiptCount).toBe(0);
    expect(view.timeline).toEqual([]);
    expect(view.warnings).toContain("未提供进化目标");
    expect(projectPromotionStatus(null)).toEqual(view);
  });

  it("乱序事件按 sequence 归位并取末事件为当前阶段", () => {
    const view = projectPromotionStatus(
      snapshot({
        events: [
          { sequence: 3, stage: "full", state: "full", percentage: 100 },
          { sequence: 1, stage: "decision", state: "proposed", percentage: 0 },
          { sequence: 2, stage: "canary-50", state: "canary", percentage: 50 },
        ],
      })
    );
    expect(view.phase).toBe("full");
    expect(view.percentage).toBe(100);
    expect(view.timeline.map((item) => item.sequence)).toEqual([1, 2, 3]);
    expect(view.timeline.map((item) => item.percentage)).toEqual([0, 50, 100]);
  });

  it("忽略空事件且同序号保持输入顺序", () => {
    const events = [
      null,
      { sequence: null, stage: "decision" },
      { sequence: 2, state: "canary", percentage: Number.NaN },
      undefined,
    ] as Array<PromotionEventInput | null>;
    const ordered = normalizeEvents(events);
    expect(ordered).toHaveLength(2);
    expect(ordered[0].sequence).toBe(1);
    expect(ordered[0].stage).toBe("decision");
    expect(ordered[1].sequence).toBe(2);
    expect(ordered[1].percentage).toBeNull();
    const view = projectPromotionStatus(snapshot({ events }));
    expect(view.phase).toBe("canary");
    expect(view.percentage).toBe(0);
  });

  it("状态优先于阶段并且未知状态可判定", () => {
    expect(phaseFor("canary", "full")).toBe("canary");
    expect(phaseFor(null, "canary-10")).toBe("canary");
    expect(phaseFor("", "rollback")).toBe("rolled_back");
    expect(phaseFor("weird", "full")).toBe("unknown");
    expect(phaseLabel("unknown")).toBe("未知阶段");
    const view = projectPromotionStatus(snapshot({ events: [{ sequence: 1, state: "weird" }] }));
    expect(view.phase).toBe("unknown");
    expect(view.warnings).toContain("未识别的晋升状态");
  });

  it("百分比夹取在 0 到 100 之间", () => {
    expect(projectPromotionStatus(snapshot({ events: [{ sequence: 1, percentage: -20 }] })).percentage).toBe(0);
    expect(projectPromotionStatus(snapshot({ events: [{ sequence: 1, percentage: 250 }] })).percentage).toBe(100);
    expect(projectPromotionStatus(snapshot({ events: [{ sequence: 1, percentage: 33.7 }] })).percentage).toBe(34);
    expect(
      projectPromotionStatus(
        snapshot({
          events: [
            { sequence: 1, percentage: 50 },
            { sequence: 2, percentage: Number.NaN },
          ],
        })
      ).percentage
    ).toBe(50);
  });

  it("提交与发布主体兼任必须告警", () => {
    const view = projectPromotionStatus(snapshot({ submitterId: "same-person", publisherId: "same-person" }));
    expect(view.pair.separated).toBe(false);
    expect(view.pair.ready).toBe(false);
    expect(view.warnings).toContain("提交主体与发布主体兼任");
    expect(view.warnings).toContain("发布授权未就绪");
  });

  it("授权就绪需要分离主体、审批与密封证据", () => {
    expect(projectPromotionStatus(snapshot()).pair.ready).toBe(true);
    expect(projectPromotionStatus(snapshot({ approverId: "" })).pair.ready).toBe(false);
    expect(projectPromotionStatus(snapshot({ evidenceDigest: "" })).pair.ready).toBe(false);
    expect(projectPromotionStatus(snapshot({ publisherId: "" })).pair.ready).toBe(false);
    const rolled = projectPromotionStatus(
      snapshot({ rolledBack: true, events: [{ sequence: 9, state: "rolled_back" }] })
    );
    expect(rolled.pair.ready).toBe(false);
    expect(rolled.warnings).toContain("发布授权未就绪");
  });

  it("回滚校验需要回滚标记与校验摘要", () => {
    const verified = projectPromotionStatus(snapshot({ rolledBack: true }));
    expect(verified.rollback.state).toBe("已回滚");
    expect(verified.rollback.verified).toBe(true);
    expect(verified.rollback.digest).toBe("snap:champion");

    const missing = projectPromotionStatus(snapshot({ rolledBack: true, rollbackDigest: "" }));
    expect(missing.rollback.verified).toBe(false);
    expect(missing.warnings).toContain("回滚缺少校验摘要");

    const pending = projectPromotionStatus(
      snapshot({ rolledBack: false, events: [{ sequence: 7, state: "rolled_back" }] })
    );
    expect(pending.rollback.state).toBe("待确认回滚");
    expect(pending.warnings).toContain("状态显示已回滚但回滚标记缺失");
  });

  it("时间线标签稳定且多次投影一致", () => {
    const input = snapshot({
      events: [
        { sequence: 2, stage: "canary-10", state: "", percentage: 10 },
        { sequence: 1, stage: "decision", state: "proposed", percentage: 0 },
      ],
    });
    const first = projectPromotionStatus(input);
    const second = projectPromotionStatus(input);
    expect(first).toEqual(second);
    expect(first.timeline[0].label).toBe("proposed · 已决策");
    expect(first.timeline[1].label).toBe("canary-10 · 灰度");
    expect(first.timeline[1].stage).toBe("canary-10");
    expect(first.timeline[1].state).toBe("");
  });
});
