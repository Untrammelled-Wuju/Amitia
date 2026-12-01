import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

describe("chat input preference", () => {
  beforeEach(() => { vi.resetModules(); localStorage.clear(); });
  afterEach(() => vi.restoreAllMocks());
  it("preserves read errors and requires a successful reload before writing", async () => {
    const failure = new Error("storage denied", { cause: new Error("blocked by policy") });
    const read = vi.spyOn(Storage.prototype, "getItem").mockImplementationOnce(() => { throw failure; });
    const write = vi.spyOn(Storage.prototype, "setItem");
    const { useChatInputPreference } = await import("../composables/useChatInputPreference");
    const preference = useChatInputPreference();
    expect(preference.preferenceError.value).toBe(failure);
    expect(() => preference.setSendOnEnter(false)).toThrow(failure);
    expect(write).not.toHaveBeenCalled();
    read.mockReturnValue("false");
    preference.reloadPreference();
    expect(preference.preferenceError.value).toBeNull();
    expect(preference.sendOnEnter.value).toBe(false);
  });
  it("preserves write errors without changing the active preference", async () => {
    const { useChatInputPreference } = await import("../composables/useChatInputPreference");
    const preference = useChatInputPreference();
    const failure = { message: "write denied", cause: { reason: "quota" } };
    vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => { throw failure; });
    try { preference.setSendOnEnter(false); expect.fail("write should fail"); }
    catch (error) { expect(error).toBe(failure); }
    expect(preference.preferenceError.value).toBe(failure);
    expect(preference.sendOnEnter.value).toBe(true);
  });
  it("shares and persists the desktop preference", async () => {
    const { useChatInputPreference } = await import("../composables/useChatInputPreference");
    const first = useChatInputPreference();
    expect(first.sendOnEnter.value).toBe(true);
    first.setSendOnEnter(false);
    expect(useChatInputPreference().sendOnEnter.value).toBe(false);
    vi.resetModules();
    expect((await import("../composables/useChatInputPreference")).useChatInputPreference().sendOnEnter.value).toBe(false);
  });
  it("protects composition and newline shortcuts", async () => {
    const { shouldEnterSend } = await import("../composables/useChatInputPreference");
    expect(shouldEnterSend(new KeyboardEvent("keydown", { key: "Enter" }), true)).toBe(true);
    for (const options of [{ shiftKey: true }, { isComposing: true }, { ctrlKey: true }, { repeat: true }]) {
      expect(shouldEnterSend(new KeyboardEvent("keydown", { key: "Enter", ...options }), true)).toBe(false);
    }
    expect(shouldEnterSend(new KeyboardEvent("keydown", { key: "Enter" }), false)).toBe(false);
  });
});
