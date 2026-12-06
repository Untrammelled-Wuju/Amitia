import { describe, expect, it, vi } from "vitest";

vi.mock("@/composables/useApi", () => ({ apiClient: {} }));

import { extractRawError } from "@/views/kernel/rsi-api";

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
