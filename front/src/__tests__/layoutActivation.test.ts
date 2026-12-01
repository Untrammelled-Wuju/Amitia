import { describe, expect, it, vi } from "vitest";
import {
  ActivationError,
  LayoutActivation,
  canonicalJSON,
  layoutHash,
  type ActivationHooks,
  type LayoutSnapshot,
} from "../ui-runtime/layoutActivation";

function initial(): LayoutSnapshot {
  return {
    revision: 2,
    patch: { palette: { primary: "#112233" } },
    rules: [{ id: "rule-1", target: "chat", properties: { color: "#fff" } }],
    schema: { version: "schema-ui/1" },
  };
}

function hooks(overrides: Partial<ActivationHooks> = {}) {
  return {
    apply: vi.fn(overrides.apply ?? (() => undefined)),
    verify: vi.fn(overrides.verify ?? (() => true)),
    restore: vi.fn(overrides.restore ?? (() => undefined)),
  };
}

function codeOf(run: () => Promise<unknown>): Promise<string> {
  return run().then(
    () => "none",
    (error) => (error instanceof ActivationError ? error.code : "unknown")
  );
}

describe("动态 schema 的原子激活与快照", () => {
  it("成功激活只升一个 revision", async () => {
    const activation = new LayoutActivation(initial(), hooks());
    const result = await activation.activate({ patch: { layout: { radius: 8 } }, rules: [], schema: { version: "schema-ui/1" } }, 2);
    expect(result.revision).toBe(3);
    expect(result.previousRevision).toBe(2);
    expect(activation.current().patch).toEqual({ layout: { radius: 8 } });
    expect(result.snapshotHash).toHaveLength(8);
  });

  it("陈旧 revision 在调用 apply 之前拒绝", async () => {
    const spy = hooks();
    const activation = new LayoutActivation(initial(), spy);
    expect(await codeOf(() => activation.activate({ patch: { layout: {} }, rules: [], schema: null }, 1))).toBe("revision_conflict");
    expect(spy.apply).not.toHaveBeenCalled();
  });

  it("缺少 expectedRevision 直接拒绝", async () => {
    const activation = new LayoutActivation(initial(), hooks());
    expect(await codeOf(() => activation.activate({ patch: { layout: {} }, rules: [], schema: null }, 0))).toBe("revision_required");
  });

  it("apply 失败自动恢复上一份布局并保留原始错误", async () => {
    const failure = new Error("render failed");
    const spy = hooks({ apply: () => { throw failure; } });
    const activation = new LayoutActivation(initial(), spy);
    let captured: ActivationError | null = null;
    try {
      await activation.activate({ patch: { layout: { radius: 9 } }, rules: [], schema: null }, 2);
    } catch (error) {
      captured = error as ActivationError;
    }
    expect(captured?.code).toBe("apply_failed");
    expect(captured?.restored).toBe(true);
    expect(captured?.cause).toBe(failure);
    expect(spy.restore).toHaveBeenCalledWith(initial());
    expect(activation.current().revision).toBe(2);
  });

  it("回读不一致同样恢复并拒绝提交", async () => {
    const spy = hooks({ verify: () => false });
    const activation = new LayoutActivation(initial(), spy);
    expect(await codeOf(() => activation.activate({ patch: { layout: { radius: 9 } }, rules: [], schema: null }, 2))).toBe("verify_failed");
    expect(spy.restore).toHaveBeenCalledTimes(1);
    expect(activation.current().patch).toEqual(initial().patch);
  });

  it("verify 抛错时保留原始错误", async () => {
    const failure = new Error("readback crashed");
    const activation = new LayoutActivation(initial(), hooks({ verify: () => { throw failure; } }));
    let captured: ActivationError | null = null;
    try {
      await activation.activate({ patch: { layout: { radius: 9 } }, rules: [], schema: null }, 2);
    } catch (error) {
      captured = error as ActivationError;
    }
    expect(captured?.code).toBe("verify_failed");
    expect(captured?.cause).toBe(failure);
  });

  it("恢复失败也不丢原错误", async () => {
    const failure = new Error("render failed");
    const restoreFailure = new Error("restore failed");
    const activation = new LayoutActivation(initial(), hooks({ apply: () => { throw failure; }, restore: () => { throw restoreFailure; } }));
    let captured: ActivationError | null = null;
    try {
      await activation.activate({ patch: { layout: { radius: 9 } }, rules: [], schema: null }, 2);
    } catch (error) {
      captured = error as ActivationError;
    }
    expect(captured?.code).toBe("apply_failed");
    expect(captured?.restored).toBe(false);
    expect(captured?.restoreError).toBe(restoreFailure);
    expect(captured?.cause).toBe(failure);
  });

  it("失败激活不改变当前布局", async () => {
    const activation = new LayoutActivation(initial(), hooks({ verify: () => false }));
    await activation.activate({ patch: { layout: { radius: 9 } }, rules: [], schema: null }, 2).catch(() => undefined);
    expect(activation.current()).toEqual(initial());
    expect(activation.undoDepth()).toBe(0);
  });

  it("撤销恢复上一份有效布局", async () => {
    const activation = new LayoutActivation(initial(), hooks());
    await activation.activate({ patch: { layout: { radius: 8 } }, rules: [], schema: null }, 2);
    const restored = await activation.undo();
    expect(restored).toEqual(initial());
    expect(activation.current()).toEqual(initial());
    expect(activation.undoDepth()).toBe(0);
  });

  it("没有快照时撤销被拒绝", async () => {
    const activation = new LayoutActivation(initial(), hooks());
    expect(await codeOf(() => activation.undo())).toBe("nothing_to_undo");
  });

  it("撤销失败保留当前布局与快照", async () => {
    const failure = new Error("restore crashed");
    const activation = new LayoutActivation(initial(), hooks({ restore: () => { throw failure; } }));
    await activation.activate({ patch: { layout: { radius: 8 } }, rules: [], schema: null }, 2);
    const before = activation.current();
    let captured: ActivationError | null = null;
    try {
      await activation.undo();
    } catch (error) {
      captured = error as ActivationError;
    }
    expect(captured?.code).toBe("restore_failed");
    expect(captured?.cause).toBe(failure);
    expect(activation.current()).toEqual(before);
    expect(activation.undoDepth()).toBe(1);
  });

  it("空布局在 apply 前拒绝", async () => {
    const spy = hooks();
    const activation = new LayoutActivation(initial(), spy);
    expect(await codeOf(() => activation.activate({ patch: {}, rules: [], schema: null }, 2))).toBe("invalid_layout");
    expect(spy.apply).not.toHaveBeenCalled();
  });

  it("非法 schema 类型被拒绝", async () => {
    const activation = new LayoutActivation(initial(), hooks());
    expect(await codeOf(() => activation.activate({ patch: { layout: {} }, rules: [], schema: "text" as never }, 2))).toBe("invalid_layout");
  });

  it("快照历史上限生效", async () => {
    const activation = new LayoutActivation(initial(), hooks(), 2);
    await activation.activate({ patch: { a: 1 }, rules: [], schema: null }, 2);
    await activation.activate({ patch: { a: 2 }, rules: [], schema: null }, 3);
    await activation.activate({ patch: { a: 3 }, rules: [], schema: null }, 4);
    expect(activation.undoDepth()).toBe(2);
  });

  it("并发激活同一 revision 只有一个成功", async () => {
    const activation = new LayoutActivation(initial(), hooks());
    const results = await Promise.allSettled([
      activation.activate({ patch: { a: 1 }, rules: [], schema: null }, 2),
      activation.activate({ patch: { a: 2 }, rules: [], schema: null }, 2),
    ]);
    expect(results.filter((entry) => entry.status === "fulfilled")).toHaveLength(1);
    const rejected = results.find((entry) => entry.status === "rejected") as PromiseRejectedResult;
    expect((rejected.reason as ActivationError).code).toBe("revision_conflict");
    expect(activation.current().revision).toBe(3);
  });

  it("哈希与键顺序无关", () => {
    const left = { revision: 1, patch: { a: 1, b: 2 }, rules: [], schema: { x: 1, y: 2 } };
    const right = { revision: 9, patch: { b: 2, a: 1 }, rules: [], schema: { y: 2, x: 1 } };
    expect(canonicalJSON({ a: 1, b: 2 })).toBe('{"a":1,"b":2}');
    expect(layoutHash(left)).toBe(layoutHash(right));
  });

  it("激活不修改调用方传入的候选对象", async () => {
    const candidate = { patch: { layout: { radius: 8 } }, rules: [{ id: "r" }], schema: null };
    const snapshot = JSON.stringify(candidate);
    const activation = new LayoutActivation(initial(), hooks());
    await activation.activate(candidate, 2);
    expect(JSON.stringify(candidate)).toBe(snapshot);
  });
});
