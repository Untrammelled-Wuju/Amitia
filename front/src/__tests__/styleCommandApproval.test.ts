import { beforeEach, describe, expect, it, vi } from "vitest";
import { createPinia, setActivePinia } from "pinia";
import { flushPromises, mount } from "@vue/test-utils";
import { StyleApprovalTimeoutError, useStyleCommandApprovalStore } from "../stores/styleCommandApproval";
import StyleCommandApprovalCard from "../components/StyleCommandApprovalCard.vue";
import { stylePatch, styleRevision, styleRules } from "../ui-runtime/styleProfile";

function preview() {
  return {
    patch: { palette: { primary: "#445566" } },
    rules: [],
    expectedUiRevision: 3,
    diff: {
      addedFields: [],
      changedFields: ["palette"],
      removedFields: [],
      addedRules: [],
      changedRules: [],
      removedRules: [],
    },
  } as never;
}

beforeEach(() => {
  setActivePinia(createPinia());
});

describe("样式变更确认流程", () => {
  it("请求挂起后确认会提交并返回结果", async () => {
    const store = useStyleCommandApprovalStore();
    const commit = vi.fn(async () => ({ ok: true, revision: 4 }));
    const decisionPromise = store.request({ preview: preview(), expectedRevision: 3 }, commit);
    expect(store.pending?.input.expectedRevision).toBe(3);
    const decision = await store.approve();
    expect(decision).toEqual({ approved: true, result: { ok: true, revision: 4 } });
    expect(await decisionPromise).toEqual({ approved: true, result: { ok: true, revision: 4 } });
    expect(store.pending).toBeNull();
  });

  it("取消不提交并返回原因", async () => {
    const store = useStyleCommandApprovalStore();
    const commit = vi.fn(async () => ({ ok: true }));
    const decisionPromise = store.request({ preview: preview(), expectedRevision: 3 }, commit);
    store.reject(new Error("用户取消"));
    const decision = await decisionPromise;
    expect(decision.approved).toBe(false);
    expect((decision.error as Error).message).toBe("用户取消");
    expect(commit).not.toHaveBeenCalled();
    expect(store.pending).toBeNull();
  });

  it("提交失败保留原始错误且清空待确认", async () => {
    const store = useStyleCommandApprovalStore();
    const boom = new Error("commit failed");
    const decisionPromise = store.request({ preview: preview(), expectedRevision: 3 }, async () => {
      throw boom;
    });
    const decision = await store.approve();
    expect(decision.approved).toBe(false);
    expect(decision.error).toBe(boom);
    expect(store.pending).not.toBeNull();
    store.reject(boom);
    expect((await decisionPromise).error).toBe(boom);
  });

  it("已有待确认时新请求排队等待", async () => {
    const store = useStyleCommandApprovalStore();
    const first = store.request({ preview: preview(), expectedRevision: 3 }, async () => ({ n: 1 }));
    const second = store.request({ preview: preview(), expectedRevision: 3 }, async () => ({ n: 2 }));
    expect(store.queued).toBe(1);
    await store.approve();
    expect(store.pending).not.toBeNull();
    await store.approve();
    expect((await second).approved).toBe(true);
    expect((await first).result).toEqual({ n: 1 });
    expect(store.queued).toBe(0);
  });

  it("超时时长可配置", async () => {
    vi.useFakeTimers();
    const store = useStyleCommandApprovalStore();
    store.configure({ timeoutMs: 10 });
    const decision = store.request({ preview: preview(), expectedRevision: 3 }, async () => ({ ok: true }));
    vi.advanceTimersByTime(10);
    const settled = await decision;
    expect(settled.approved).toBe(false);
    expect((settled.error as Error).message).toContain("timed out after 10ms");
    vi.useRealTimers();
  });

  it("队列超过上限时拒绝新请求", async () => {
    const store = useStyleCommandApprovalStore();
    store.configure({ queueLimit: 1 });
    const first = store.request({ preview: preview(), expectedRevision: 3 }, async () => ({ n: 1 }));
    store.request({ preview: preview(), expectedRevision: 3 }, async () => ({ n: 2 }));
    const third = await store.request({ preview: preview(), expectedRevision: 3 }, async () => ({ n: 3 }));
    expect(third.approved).toBe(false);
    expect((third.error as Error).message).toContain("queue is full");
    store.reject();
    await store.approve();
    expect((await first).approved).toBe(false);
  });

  it("超时后自动拒绝并释放槽位", async () => {
    vi.useFakeTimers();
    const store = useStyleCommandApprovalStore();
    const decision = store.request({ preview: preview(), expectedRevision: 3 }, async () => ({ ok: true }));
    vi.advanceTimersByTime(120_000);
    const settled = await decision;
    expect(settled.approved).toBe(false);
    expect(settled.error).toBeInstanceOf(StyleApprovalTimeoutError);
    expect(store.pending).toBeNull();
    vi.useRealTimers();
  });

  it("等待执行结果时不会把已经确认的命令拒绝为超时", async () => {
    vi.useFakeTimers();
    try {
      const store = useStyleCommandApprovalStore();
      store.configure({ timeoutMs: 10 });
      let finishCommit!: (result: Record<string, unknown>) => void;
      const response = store.request({ preview: preview(), expectedRevision: 3 }, () => new Promise(resolve => { finishCommit = resolve; }));
      const approval = store.approve();
      await vi.advanceTimersByTimeAsync(20);
      expect(store.pending).not.toBeNull();
      expect(store.reject().error).toMatchObject({ message: "style command is being applied" });
      finishCommit({ revision: 4 });
      expect(await approval).toEqual({ approved: true, result: { revision: 4 } });
      expect(await response).toEqual({ approved: true, result: { revision: 4 } });
    } finally {
      vi.useRealTimers();
    }
  });

  it("排队的确认使用 Core 原截止时间，超时后不会执行", async () => {
    vi.useFakeTimers();
    try {
      const store = useStyleCommandApprovalStore();
      const commit = vi.fn(async () => ({ revision: 4 }));
      const first = store.request({ preview: preview(), expectedRevision: 3 }, commit);
      const expired = store.request({ preview: preview(), expectedRevision: 3, expiresAt: Date.now() + 10 }, commit);
      await vi.advanceTimersByTimeAsync(11);
      expect(await expired).toMatchObject({ approved: false, error: { name: "StyleApprovalTimeoutError" } });
      expect(store.queued).toBe(0);
      store.reject();
      await first;
      expect(commit).not.toHaveBeenCalled();
    } finally {
      vi.useRealTimers();
    }
  });

  it("待确认队列可以提交实际样式快照", async () => {
    styleRevision.value = 3;
    stylePatch.value = { palette: { primary: "#112233" } };
    styleRules.value = [];
    const store = useStyleCommandApprovalStore();
    const response = store.request({ preview: preview(), expectedRevision: 3 });
    const applied = await store.approve();
    if (!applied.approved) throw applied.error;
    expect(applied).toMatchObject({ approved: true, result: { revision: 4 } });
    expect(await response).toEqual(applied);
    expect(stylePatch.value).toEqual({ palette: { primary: "#445566" } });
  });

  it("没有待确认时确认或取消都返回错误", async () => {
    const store = useStyleCommandApprovalStore();
    expect((await store.approve()).approved).toBe(false);
    expect(store.reject().approved).toBe(false);
  });

  it("卡片展示差异并在确认后消失", async () => {
    const store = useStyleCommandApprovalStore();
    const commit = vi.fn(async () => ({ ok: true, revision: 4 }));
    store.request({ preview: preview(), expectedRevision: 3 }, commit);
    const wrapper = mount(StyleCommandApprovalCard);
    expect(wrapper.text()).toContain("样式变更待确认");
    expect(wrapper.text()).toContain("修改 palette");
    expect(wrapper.text()).toContain("revision 3 → 4");
    await wrapper.find(".style-approval__approve").trigger("click");
    await flushPromises();
    expect(commit).toHaveBeenCalledTimes(1);
    expect(wrapper.find(".style-approval").exists()).toBe(false);
  });

  it("卡片显示排队的待确认数量", async () => {
    const store = useStyleCommandApprovalStore();
    store.request({ preview: preview(), expectedRevision: 3 }, async () => ({ n: 1 }));
    store.request({ preview: preview(), expectedRevision: 3 }, async () => ({ n: 2 }));
    const wrapper = mount(StyleCommandApprovalCard);
    expect(wrapper.find(".style-approval__queued").text()).toContain("另有 1 条待确认");
  });

  it("取消按钮关闭卡片且不提交", async () => {
    const store = useStyleCommandApprovalStore();
    const commit = vi.fn(async () => ({}));
    store.request({ preview: preview(), expectedRevision: 3 }, commit);
    const wrapper = mount(StyleCommandApprovalCard);
    await wrapper.find(".style-approval__reject").trigger("click");
    await flushPromises();
    expect(commit).not.toHaveBeenCalled();
    expect(wrapper.find(".style-approval").exists()).toBe(false);
  });

  it("提交失败在卡片内展示原始堆栈", async () => {
    const store = useStyleCommandApprovalStore();
    const boom = new Error("commit exploded", { cause: new Error("original storage failure") });
    store.request({ preview: preview(), expectedRevision: 3 }, async () => {
      throw boom;
    });
    const wrapper = mount(StyleCommandApprovalCard);
    await wrapper.find(".style-approval__approve").trigger("click");
    await flushPromises();
    const alert = wrapper.find('[role="alert"]');
    expect(alert.exists()).toBe(true);
    expect(alert.text()).toContain("Error: commit exploded");
    expect(alert.text()).toContain("original storage failure");
  });
});
