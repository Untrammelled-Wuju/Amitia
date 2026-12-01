import { beforeEach, describe, expect, it, vi } from "vitest";

const runtime = vi.hoisted(() => ({ applyStyleRuntime: vi.fn(), applyStyleRules: vi.fn() }));

vi.mock("../ui-runtime/styleRuntime", () => ({
  applyStyleRuntime: runtime.applyStyleRuntime,
  applyStyleRules: runtime.applyStyleRules,
}));

vi.mock("../composables/backgroundStorage", async (importOriginal) => {
  const original = await importOriginal<typeof import("../composables/backgroundStorage")>();
  return { ...original, readBackground: async () => ({ settings: original.defaultBackground, media: null }) };
});

import { commitStyleCommandPreview } from "../ui-runtime/styleCommand";
import { stylePatch, styleRevision, styleRules } from "../ui-runtime/styleProfile";
import { ActivationError } from "../ui-runtime/layoutActivation";

function preview(overrides: Partial<{ patch: Record<string, unknown>; rules: never[]; expectedUiRevision: number }> = {}) {
  return {
    patch: { layout: { radius: 8 } },
    rules: [] as never[],
    expectedUiRevision: 3,
    ...overrides,
  };
}

beforeEach(() => {
  styleRevision.value = 3;
  stylePatch.value = { palette: { primary: "#112233" } };
  styleRules.value = [];
  runtime.applyStyleRuntime.mockReset();
  runtime.applyStyleRuntime.mockImplementation(() => undefined);
});

describe("样式预览的原子提交", () => {
  it("提交成功后 revision 与补丁一起前进", async () => {
    const result = await commitStyleCommandPreview(preview(), 3);
    expect(result).toMatchObject({ ok: true, applied: true, revision: 4, previousRevision: 3 });
    expect(styleRevision.value).toBe(4);
    expect(stylePatch.value).toEqual({ layout: { radius: 8 } });
    expect(String(result.snapshotHash)).toHaveLength(8);
  });

  it("预览提交与直接命令共用同一版本检查", async () => {
    const { executeStyleCommand } = await import("../ui-runtime/styleCommand");
    const command = executeStyleCommand("reset", 3, { target: "chat.root" });
    const commit = commitStyleCommandPreview(preview(), 3);
    const [first, second] = await Promise.allSettled([command, commit]);
    expect(first).toMatchObject({ status: "fulfilled", value: { revision: 4 } });
    expect(second).toMatchObject({ status: "rejected", reason: { message: "style revision conflict: expected 3, current 4" } });
    expect(stylePatch.value).toEqual({ palette: { primary: "#112233" } });
  });

  it("缺少正整数 revision 直接拒绝", async () => {
    await expect(commitStyleCommandPreview(preview({ expectedUiRevision: 0 }), 0)).rejects.toThrow(/positive expected revision/);
  });

  it("预览与提交的 revision 不一致被拒绝", async () => {
    await expect(commitStyleCommandPreview(preview({ expectedUiRevision: 2 }), 3)).rejects.toThrow(/built for revision 2/);
  });

  it("提交时 revision 已变化则冲突且零写入", async () => {
    await expect(commitStyleCommandPreview(preview({ expectedUiRevision: 2 }), 2)).rejects.toThrow(/expected 2, current 3/);
    expect(styleRevision.value).toBe(3);
    expect(stylePatch.value).toEqual({ palette: { primary: "#112233" } });
  });

  it("到达 Core 截止时间的预览不会写入", async () => {
    await expect(commitStyleCommandPreview(preview(), 3, Date.now())).rejects.toThrow(/expired/);
    expect(styleRevision.value).toBe(3);
    expect(runtime.applyStyleRuntime).not.toHaveBeenCalled();
  });

  it("应用失败时自动回退并保留原始错误", async () => {
    const boom = new Error("runtime apply failed");
    runtime.applyStyleRuntime.mockImplementationOnce(() => {
      throw boom;
    });
    let captured: ActivationError | null = null;
    try {
      await commitStyleCommandPreview(preview(), 3);
    } catch (error) {
      captured = error as ActivationError;
    }
    expect(captured?.code).toBe("apply_failed");
    expect(captured?.cause).toBe(boom);
    expect(captured?.restored).toBe(true);
    expect(styleRevision.value).toBe(3);
    expect(stylePatch.value).toEqual({ palette: { primary: "#112233" } });
  });

  it("回读不一致也会回退", async () => {
    let mutated = false;
    runtime.applyStyleRuntime.mockImplementation(() => {
      if (!mutated) {
        mutated = true;
        styleRevision.value = 99;
      }
    });
    let captured: ActivationError | null = null;
    try {
      await commitStyleCommandPreview(preview(), 3);
    } catch (error) {
      captured = error as ActivationError;
    }
    expect(captured?.code).toBe("verify_failed");
    expect(styleRevision.value).toBe(3);
  });
});
