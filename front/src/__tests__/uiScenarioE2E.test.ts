import { describe, expect, it, vi } from "vitest";
import { defineComponent, h, nextTick, onMounted, ref } from "vue";
import { mount } from "@vue/test-utils";
import ExtensionErrorBoundary from "../components/extension/ExtensionErrorBoundary.vue";
import {
  UiAckError,
  UiAckLedger,
  classifyLostReceipt,
  rollbackReport,
  runUiScenario,
  type ScenarioHooks,
  type StepAck,
} from "../ui-runtime/uiScenarioE2E";

vi.mock("@/stores/extensionUI", () => ({
  useExtensionUIStore: () => ({ recordError: vi.fn() }),
}));
vi.mock("@/ui-runtime/clientPluginRuntime", () => ({
  browserClientPluginRuntime: { slots: { reportEntryError: vi.fn(() => false) } },
}));

function ack(step: StepAck["step"], ok = true, detail = "ok"): StepAck {
  return { step, ack: ok, detail };
}

function hooks(overrides: Partial<ScenarioHooks> = {}): ScenarioHooks {
  return {
    navigate: async () => ack("navigate"),
    apply: async () => ack("apply"),
    undo: async () => ack("undo"),
    triggerPluginFailure: async () => ack("plugin-failure"),
    compensateOffline: async () => ack("offline-compensation"),
    ...overrides,
  };
}

describe("UI 场景 E2E 与补偿语义", () => {
  it("完整场景五步全部 ACK", async () => {
    const result = await runUiScenario(hooks(), () => 1000);
    expect(result.acked).toBe(true);
    expect(result.steps.map((step) => step.step)).toEqual(["navigate", "apply", "undo", "plugin-failure", "offline-compensation"]);
    expect(result.browserAck).toBe("blocked");
  });

  it("每一步 ACK 有独立指纹", async () => {
    const result = await runUiScenario(hooks(), () => 1000);
    expect(new Set(result.steps.map((step) => step.hash)).size).toBe(5);
    expect(result.steps.every((step) => step.hash.length === 8)).toBe(true);
  });

  it("导航抛错时保留原始错误并停在该步", async () => {
    const failure = new Error("router exploded");
    const result = await runUiScenario(hooks({ navigate: async () => { throw failure; } }));
    expect(result.acked).toBe(false);
    expect(result.failed?.step).toBe("navigate");
    expect(result.failed?.error).toBe(failure);
    expect(result.steps).toHaveLength(0);
  });

  it("未确认的步骤立即终止", async () => {
    const result = await runUiScenario(hooks({ apply: async () => ack("apply", false, "no ack") }));
    expect(result.steps.map((step) => step.step)).toEqual(["navigate", "apply"]);
    expect(result.steps[1].ack).toBe(false);
    expect(result.failed?.step).toBe("apply");
  });

  it("插件异常未确认也不会继续补偿步骤", async () => {
    const compensate = vi.fn(async () => ack("offline-compensation"));
    const result = await runUiScenario(hooks({ triggerPluginFailure: async () => ack("plugin-failure", false), compensateOffline: compensate }));
    expect(result.failed?.step).toBe("plugin-failure");
    expect(compensate).not.toHaveBeenCalled();
  });

  it("步骤返回错位 ACK 被拒绝", async () => {
    const result = await runUiScenario(hooks({ undo: async () => ack("apply") }));
    expect(result.acked).toBe(false);
    expect(result.failed?.error).toBeInstanceOf(UiAckError);
  });

  it("同一动作重复 ACK 被拒绝", () => {
    const ledger = new UiAckLedger();
    ledger.record("navigate", true, 1);
    expect(() => ledger.record("navigate", true, 2)).toThrow(UiAckError);
  });

  it("账本可按步骤查询", () => {
    const ledger = new UiAckLedger();
    ledger.record("apply", true, 1, "applied");
    expect(ledger.ackOf("apply")?.detail).toBe("applied");
    expect(ledger.ackOf("undo")).toBeNull();
    expect(ledger.all()).toHaveLength(1);
  });

  it("执行后丢失回执进入 UNKNOWN 并要求核对", () => {
    expect(classifyLostReceipt(true, undefined)).toEqual({ status: "UNKNOWN", reconcile: true, replayAllowed: false });
    expect(classifyLostReceipt(true, "  ").status).toBe("UNKNOWN");
  });

  it("有回执即 CONFIRMED 且不重放", () => {
    expect(classifyLostReceipt(true, "receipt-1")).toEqual({ status: "CONFIRMED", reconcile: false, replayAllowed: false });
  });

  it("未执行不会误报 UNKNOWN", () => {
    expect(classifyLostReceipt(false, undefined)).toEqual({ status: "NOT_EXECUTED", reconcile: false, replayAllowed: false });
  });

  it("回滚不得隐瞒外部效果", () => {
    const report = rollbackReport([{ external: true }, { external: false }, { external: true }]);
    expect(report.clean).toBe(false);
    expect(report.hidden).toBe(false);
    expect(report.externalEffects).toBe(2);
    expect(report.reason).toContain("rollback cannot hide");
  });

  it("纯本地回滚可以判定干净", () => {
    const report = rollbackReport([{ external: false }]);
    expect(report).toMatchObject({ clean: true, hidden: false, externalEffects: 0 });
  });

  it("组件级 E2E：导航 ACK + 插件崩溃 fallback + 聊天仍可用", async () => {
    const boom = new Error("plugin exploded");
    const Broken = defineComponent({
      setup() {
        onMounted(() => {
          throw boom;
        });
        return () => h("div", { class: "broken" });
      },
    });
    const chatText = ref("");
    const wrapper = mount({
      components: { ExtensionErrorBoundary, Broken },
      setup() {
        return { chatText };
      },
      template: `
        <div>
          <input class="chat-input" v-model="chatText" />
          <ExtensionErrorBoundary slot-id="extension.page.main" contribution-id="com.amitia/emote">
            <Broken />
          </ExtensionErrorBoundary>
        </div>
      `,
    });
    await nextTick();
    const fallback = wrapper.find('[role="alert"]');
    expect(fallback.exists()).toBe(true);
    const result = await runUiScenario(
      hooks({
        triggerPluginFailure: async () => ack("plugin-failure", wrapper.find(".extension-error-boundary__error").exists()),
      }),
      () => 2000
    );
    expect(result.acked).toBe(true);
    await wrapper.find(".chat-input").setValue("仍然可用");
    expect((wrapper.find(".chat-input").element as HTMLInputElement).value).toBe("仍然可用");
  });
});
