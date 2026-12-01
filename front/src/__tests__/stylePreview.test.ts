import { describe, expect, it } from "vitest";
import {
  StylePreviewError,
  commitStylePreview,
  diffStyleState,
  previewStyleCommand,
  validateStyleCommand,
  type StylePreviewInput,
} from "../ui-runtime/stylePreview";

function current(): StylePreviewInput {
  return {
    revision: 3,
    patch: { palette: { primary: "#112233" } },
    rules: [
      {
        id: "rule-1",
        source: "ai",
        scope: {},
        target: "chat.root",
        states: [],
        properties: { color: "#ffffff" },
        createdAt: "2026-01-01T00:00:00.000Z",
      },
    ],
  };
}

function codeOf(run: () => unknown): string {
  try {
    run();
    return "none";
  } catch (error) {
    return error instanceof StylePreviewError ? error.code : "unknown";
  }
}

describe("布局预览与差异", () => {
  it("apply 预览只升 revision 不落地", () => {
    const preview = previewStyleCommand("apply", 3, { palette: { primary: "#445566" } }, current());
    expect(preview.applied).toBe(false);
    expect(preview.revision).toBe(4);
    expect(preview.patch.palette).toEqual({ primary: "#445566" });
  });

  it("预览不修改当前文档", () => {
    const input = current();
    const snapshot = JSON.stringify(input);
    previewStyleCommand("apply", 3, { palette: { primary: "#000000" } }, input);
    expect(JSON.stringify(input)).toBe(snapshot);
  });

  it("预览阶段正式 DOM 不改变", () => {
    const before = document.head.innerHTML;
    const beforeStyle = document.documentElement.getAttribute("style");
    previewStyleCommand("apply", 3, { palette: { primary: "#abcdef" }, layout: { radius: 12 } }, current());
    expect(document.head.innerHTML).toBe(before);
    expect(document.documentElement.getAttribute("style")).toBe(beforeStyle);
    expect(document.getElementById("amitia-ui-style-rules-v1")).toBeNull();
  });

  it("新增规则进入差异", () => {
    const preview = previewStyleCommand("apply", 3, { target: "chat.header", properties: { color: "#123456" } }, current());
    expect(preview.diff.addedRules).toEqual(["preview-3-0"]);
    expect(preview.rules).toHaveLength(2);
  });

  it("字段变化进入差异", () => {
    const preview = previewStyleCommand("apply", 3, { palette: { primary: "#445566" } }, current());
    expect(preview.diff.changedFields).toEqual(["palette"]);
  });

  it("陈旧 revision 立即拒绝并保留期望与实际", () => {
    let captured: StylePreviewError | null = null;
    try {
      previewStyleCommand("apply", 2, { palette: { primary: "#445566" } }, current());
    } catch (error) {
      captured = error as StylePreviewError;
    }
    expect(captured?.code).toBe("revision_conflict");
    expect(captured?.expected).toBe(2);
    expect(captured?.actual).toBe(3);
  });

  it("缺少 expectedUiRevision 直接拒绝", () => {
    expect(codeOf(() => previewStyleCommand("apply", 0, { palette: { primary: "#445566" } }, current()))).toBe("revision_required");
    expect(codeOf(() => previewStyleCommand("apply", Number.NaN, { palette: { primary: "#445566" } }, current()))).toBe("revision_required");
  });

  it("未知顶层字段被拒绝而不是静默忽略", () => {
    expect(codeOf(() => previewStyleCommand("apply", 3, { selector: "body" }, current()))).toBe("invalid_field");
    expect(validateStyleCommand("apply", { selector: "body" })).toContain("style field is not allowed for apply: selector");
  });

  it("规则未知字段被拒绝", () => {
    expect(codeOf(() => previewStyleCommand("apply", 3, { target: "chat", properties: { color: "#fff" }, rawCss: "x" }, current()))).toBe("invalid_field");
  });

  it("不安全属性被拒绝", () => {
    expect(codeOf(() => previewStyleCommand("apply", 3, { target: "chat", properties: { behavior: "url(x)" } }, current()))).toBe("unsafe_style");
  });

  it("不安全取值被拒绝", () => {
    expect(codeOf(() => previewStyleCommand("apply", 3, { target: "chat", properties: { background: "url(https://x)" } }, current()))).toBe("unsafe_style");
  });

  it("空命令被拒绝", () => {
    expect(codeOf(() => previewStyleCommand("apply", 3, {}, current()))).toBe("empty_command");
  });

  it("无差异的命令被拒绝", () => {
    expect(codeOf(() => previewStyleCommand("apply", 3, { palette: { primary: "#112233" } }, current()))).toBe("empty_command");
  });

  it("提交成功返回补丁且不改动预览对象", () => {
    const preview = previewStyleCommand("apply", 3, { layout: { radius: 8 } }, current());
    const commit = commitStylePreview(preview, 3);
    expect(commit.revision).toBe(4);
    expect(commit.patch.layout).toEqual({ radius: 8 });
    expect(preview.patch.layout).toEqual({ radius: 8 });
  });

  it("提交时 revision 已变化则冲突", () => {
    const preview = previewStyleCommand("apply", 3, { layout: { radius: 8 } }, current());
    expect(codeOf(() => commitStylePreview(preview, 4))).toBe("revision_conflict");
  });

  it("部分重置只移除匹配规则", () => {
    const preview = previewStyleCommand("reset", 3, { target: "chat.root" }, current());
    expect(preview.rules).toHaveLength(0);
    expect(preview.diff.removedRules).toEqual(["rule-1"]);
  });

  it("全量重置清空补丁与规则", () => {
    const preview = previewStyleCommand("reset", 3, {}, current());
    expect(preview.patch).toEqual({});
    expect(preview.rules).toEqual([]);
    expect(preview.diff.removedFields).toEqual(["palette"]);
  });

  it("差异计算对新旧规则逐条比对", () => {
    const before = current();
    const after = {
      patch: { palette: { primary: "#112233" } },
      rules: [{ ...before.rules[0], properties: { color: "#000000" } }],
    };
    const diff = diffStyleState(before, after);
    expect(diff.changedRules).toEqual(["rule-1"]);
    expect(diff.addedRules).toEqual([]);
  });
});
