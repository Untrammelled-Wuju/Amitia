import { beforeEach, describe, expect, it } from "vitest";
import { executeStyleCommand } from "../ui-runtime/styleCommand";
import { pushStyleHistory, stylePatch, styleRevision, styleRules, styleTransactions } from "../ui-runtime/styleProfile";

beforeEach(() => {
  styleRevision.value = 3;
  stylePatch.value = { palette: { primary: "#112233" } };
  styleRules.value = [];
  styleTransactions.value = [];
  localStorage.clear();
  document.head.innerHTML = "";
  document.documentElement.removeAttribute("style");
});

describe("样式命令接入预览与字段校验", () => {
  it("preview 只返回差异，不刷新 revision 与 DOM", async () => {
    const before = document.head.innerHTML;
    const result = await executeStyleCommand("preview", 3, { palette: { primary: "#445566" } });
    expect(result.applied).toBe(false);
    expect(result.revision).toBe(4);
    expect((result.diff as { changedFields: string[] }).changedFields).toEqual(["palette"]);
    expect(styleRevision.value).toBe(3);
    expect(stylePatch.value).toEqual({ palette: { primary: "#112233" } });
    expect(document.head.innerHTML).toBe(before);
  });

  it("preview 缺 expectedRevision 直接拒绝", async () => {
    await expect(executeStyleCommand("preview", 0, { palette: { primary: "#445566" } })).rejects.toThrow(/positive expectedUiRevision/);
  });

  it("preview 陈旧 revision 抛冲突", async () => {
    await expect(executeStyleCommand("preview", 2, { palette: { primary: "#445566" } })).rejects.toThrow(/expected 2, current 3/);
  });

  it("reset 预览返回 reset 动作与移除差异", async () => {
    styleRules.value = [
      { id: "rule-1", source: "ai", scope: {}, target: "chat.root", states: [], properties: { color: "#fff" }, createdAt: "2026-01-01T00:00:00.000Z" },
    ];
    const result = await executeStyleCommand("preview", 3, { target: "chat.root" }, "reset");
    expect(result.action).toBe("reset");
    expect((result.diff as { removedRules: string[] }).removedRules).toEqual(["rule-1"]);
    expect(styleRules.value).toHaveLength(1);
    expect(styleRevision.value).toBe(3);
  });

  it("undo 预览按 transactionId 移除规则且不改状态", async () => {
    styleRules.value = [
      { id: "rule-1", source: "ai", scope: {}, target: "chat.root", states: [], properties: { color: "#fff" }, createdAt: "2026-01-01T00:00:00.000Z", transactionId: "tx-1" },
      { id: "rule-2", source: "ai", scope: {}, target: "chat.root", states: [], properties: { color: "#000" }, createdAt: "2026-01-01T00:00:00.000Z", transactionId: "tx-2" },
    ];
    const result = await executeStyleCommand("preview", 3, { transactionId: "tx-1" }, "undo");
    expect(result.action).toBe("undo");
    expect((result.diff as { removedRules: string[] }).removedRules).toEqual(["rule-1"]);
    expect(styleRules.value).toHaveLength(2);
    expect(styleRevision.value).toBe(3);
  });

  it("undo 预览回退到历史快照", async () => {
    pushStyleHistory({ version: 1, revision: 2, patch: { layout: { radius: 4 } }, rules: [], transactions: [] });
    const result = await executeStyleCommand("preview", 3, {}, "undo");
    expect(result.action).toBe("undo");
    expect((result.diff as { removedFields: string[] }).removedFields).toEqual(["palette"]);
    expect(result.patch).toEqual({ layout: { radius: 4 } });
    expect(stylePatch.value).toEqual({ palette: { primary: "#112233" } });
  });

  it("没有可撤销内容时 undo 预览拒绝", async () => {
    await expect(executeStyleCommand("preview", 3, {}, "undo")).rejects.toThrow(/no style revision to undo/);
  });

  it("preview 未知字段被拒绝", async () => {
    await expect(executeStyleCommand("preview", 3, { selector: "body" })).rejects.toThrow(/not allowed/);
  });

  it("apply 未知字段在改动前被拒绝", async () => {
    await expect(executeStyleCommand("apply", 3, { selector: "body" })).rejects.toThrow(/style field is not allowed for apply: selector/);
    expect(styleRevision.value).toBe(3);
    expect(stylePatch.value).toEqual({ palette: { primary: "#112233" } });
  });

  it("apply 不安全属性在改动前被拒绝", async () => {
    await expect(executeStyleCommand("apply", 3, { target: "chat", properties: { behavior: "url(x)" } })).rejects.toThrow(/not safe/);
    expect(styleRevision.value).toBe(3);
  });

  it("reset 未知字段被拒绝", async () => {
    await expect(executeStyleCommand("reset", 3, { rawCss: "body{}" })).rejects.toThrow(/style field is not allowed for reset: rawCss/);
  });
});
