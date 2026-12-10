import { describe, expect, it, vi } from "vitest";

vi.mock("@/composables/useApi", () => ({ apiClient: {} }));

import { extractRawError, parseEvolutionReceipt, parseOwnedChatExtensions } from "@/views/kernel/rsi-api";

describe("RSI error details", () => {
  it("retains the original failure and the partial write status", () => {
    const text = extractRawError({
      message: "request failed",
      stack: "original stack",
      response: { data: { error: "storage cause", result: { writeStatus: "applied_unverified" } } },
    });
    expect(text).toContain("original stack");
    expect(text).toContain("storage cause");
    expect(text).toContain("applied_unverified");
  });
});

describe("RSI retry 错误原文透传", () => {
  it("非法状态 retry 的 422 原文不被包装或改写", () => {
    const raw = "rsi campaign: cannot retry status running";
    expect(extractRawError({ message: raw, code: 422 })).toBe(raw);
    expect(extractRawError({ message: raw, code: 422 })).not.toContain("控制失败");
    expect(extractRawError({ message: raw, code: 422 })).not.toMatch(/^retry failed:/);
  });

  it("unsupported action 与 CAS 冲突原文透传", () => {
    const unsupported = 'rsi campaign: unsupported control action "retry"';
    const cas = "rsi campaign: control cas conflict";
    const notFound = "record not found";
    expect(extractRawError({ message: unsupported })).toBe(unsupported);
    expect(extractRawError({ message: cas })).toBe(cas);
    expect(extractRawError({ message: notFound })).toBe(notFound);
  });
});

describe("R09-02 正常聊天进化回执解析", () => {
  it("接受真实回执字段且保留 campaignStatus 供核验判定", () => {
    const receipt = parseEvolutionReceipt({
      goalId: "goal-1",
      goalStatus: "active",
      targetKind: "strategy",
      targetId: "core.strategy",
      campaignId: "cmp-1",
      campaignStatus: "completed",
      status: "applied",
      queued: false,
      created: true,
      campaignCreated: true,
    });
    expect(receipt?.campaignId).toBe("cmp-1");
    expect(receipt?.campaignStatus).toBe("completed");
    expect(receipt?.status).toBe("applied");
    expect(receipt?.created).toBe(true);
  });

  it("缺少 goalId 或 status 的回执被拒绝，不伪造任务引用", () => {
    expect(parseEvolutionReceipt({ campaignId: "cmp-1", status: "accepted" })).toBeNull();
    expect(parseEvolutionReceipt({ goalId: "goal-1" })).toBeNull();
    expect(parseEvolutionReceipt({ goalId: "goal-1", status: "made-up-status" })).toBeNull();
    expect(parseEvolutionReceipt(null)).toBeNull();
  });

  it("扩展包装层只接受 evolutionReceipt，未知扩展报错不吞掉", () => {
    expect(parseOwnedChatExtensions(undefined)).toBeNull();
    expect(parseOwnedChatExtensions({})).toBeNull();
    const parsed = parseOwnedChatExtensions({ evolutionReceipt: { goalId: "g", status: "accepted" } });
    expect(parsed?.evolutionReceipt?.goalId).toBe("g");
    expect(() => parseOwnedChatExtensions({ evolutionReceipt: { status: "accepted" } })).toThrow(/evolutionReceipt/);
    expect(() => parseOwnedChatExtensions({ somethingElse: {} })).toThrow(/somethingElse/);
  });
});
