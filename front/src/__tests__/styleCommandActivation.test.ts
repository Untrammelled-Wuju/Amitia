import { beforeEach, describe, expect, it, vi } from "vitest";

const runtime = vi.hoisted(() => ({ applyStyleRuntime: vi.fn(), applyStyleRules: vi.fn() }));
vi.mock("../ui-runtime/styleRuntime", () => runtime);
vi.mock("../composables/useTheme", () => ({ useTheme: () => ({ snapshot: () => ({}), replaceState: () => {} }) }));
vi.mock("../composables/useBackgroundPreference", () => ({ useBackgroundPreference: () => ({ settings: { value: {} }, init: async () => {}, replace: async () => {} }) }));
vi.mock("../composables/backgroundStorage", async (importOriginal) => {
  const original = await importOriginal<typeof import("../composables/backgroundStorage")>();
  return { ...original, readBackground: async () => ({ settings: original.defaultBackground, media: null }) };
});

import { executeStyleCommand } from "../ui-runtime/styleCommand";
import { stylePatch, styleRevision, styleRules } from "../ui-runtime/styleProfile";

beforeEach(() => {
  styleRevision.value = 3;
  stylePatch.value = { palette: { primary: "#112233" } };
  styleRules.value = [];
  runtime.applyStyleRuntime.mockReset();
  runtime.applyStyleRuntime.mockImplementation(() => undefined);
  runtime.applyStyleRules.mockReset();
});

describe("统一样式执行的事务保护", () => {
  it("应用后版本和补丁一起更新", async () => {
    const result = await executeStyleCommand("apply", 3, { layout: { radius: 8 } });
    expect(result).toMatchObject({ ok: true, revision: 4, previousRevision: 3 });
    expect(styleRevision.value).toBe(4);
    expect(stylePatch.value).toMatchObject({ layout: { radius: 8 } });
  });

  it("版本冲突或超时不写入", async () => {
    await expect(executeStyleCommand("apply", 2, { layout: { radius: 8 } })).rejects.toThrow("expected 2, current 3");
    await expect(executeStyleCommand("apply", 3, { layout: { radius: 8 } }, "apply", Date.now())).rejects.toThrow("expired");
    expect(styleRevision.value).toBe(3);
    expect(runtime.applyStyleRuntime).not.toHaveBeenCalled();
  });

  it("应用失败时回滚并保留原始错误", async () => {
    const original = new Error("runtime apply failed");
    runtime.applyStyleRuntime.mockImplementationOnce(() => { throw original; });
    await expect(executeStyleCommand("apply", 3, { layout: { radius: 8 } })).rejects.toBe(original);
    expect(styleRevision.value).toBe(3);
    expect(stylePatch.value).toEqual({ palette: { primary: "#112233" } });
  });

  it("应用后的状态不一致时回滚", async () => {
    runtime.applyStyleRuntime.mockImplementationOnce(() => { styleRevision.value = 99; });
    await expect(executeStyleCommand("apply", 3, { layout: { radius: 8 } })).rejects.toThrow("style application verification failed");
    expect(styleRevision.value).toBe(3);
    expect(stylePatch.value).toEqual({ palette: { primary: "#112233" } });
  });

  it("撤销失败时恢复规则并保留原始错误", async () => {
    await executeStyleCommand("apply", 3, { targets: [{ target: "chat.composer.input", properties: { color: "#FFFFFF" } }] });
    const previous = JSON.stringify(styleRules.value);
    const original = new Error("undo render failed");
    runtime.applyStyleRules.mockImplementationOnce(() => { throw original; });
    await expect(executeStyleCommand("undo", 4, {})).rejects.toBe(original);
    expect(styleRevision.value).toBe(4);
    expect(JSON.stringify(styleRules.value)).toBe(previous);
  });
});
