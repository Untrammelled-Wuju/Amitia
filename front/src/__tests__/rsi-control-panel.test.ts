import { describe, expect, it } from "vitest";
import { presentRSIPhase } from "@/views/kernel/rsi-status-phase";

describe("RSI status phase presentation", () => {
  it("never presents queued, running, waiting_approval, applied_unverified, or unknown as terminal success", () => {
    for (const status of ["queued", "running", "waiting_approval", "waiting_device", "evaluated", "applied", "applied_unverified", "failed", "unknown", "cancelled"]) {
      const presented = presentRSIPhase(status);
      expect(presented.isTerminalSuccess).toBe(false);
      expect(presented.tagType).not.toBe("success");
    }
  });

  it("presents verified and promoted as terminal success", () => {
    for (const status of ["verified", "promoted"]) {
      const presented = presentRSIPhase(status);
      expect(presented.isTerminalSuccess).toBe(true);
      expect(presented.tagType).toBe("success");
    }
  });

  it("disables automatic retry on unknown status and enables retry on failed or waiting_approval", () => {
    expect(presentRSIPhase("unknown").canRetry).toBe(false);
    expect(presentRSIPhase("failed").canRetry).toBe(true);
    expect(presentRSIPhase("waiting_approval").canRetry).toBe(true);
    expect(presentRSIPhase("queued").canCancel).toBe(true);
  });
});
