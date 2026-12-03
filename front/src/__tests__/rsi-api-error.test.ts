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
