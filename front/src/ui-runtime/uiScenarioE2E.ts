export type ScenarioStep = "navigate" | "apply" | "undo" | "plugin-failure" | "offline-compensation";

export interface StepAck {
  step: ScenarioStep;
  ack: boolean;
  detail?: string;
}

export interface AckRecord extends StepAck {
  hash: string;
  at: number;
}

export interface ScenarioResult {
  acked: boolean;
  steps: AckRecord[];
  failed?: { step: ScenarioStep; error: unknown };
  browserAck: "blocked";
}

export interface ScenarioHooks {
  navigate: () => StepAck | Promise<StepAck>;
  apply: () => StepAck | Promise<StepAck>;
  undo: () => StepAck | Promise<StepAck>;
  triggerPluginFailure: () => StepAck | Promise<StepAck>;
  compensateOffline: () => StepAck | Promise<StepAck>;
}

export class UiAckError extends Error {
  readonly step: string;

  constructor(step: string, message: string) {
    super(message);
    this.name = "UiAckError";
    this.step = step;
  }
}

function hash(value: string): string {
  let state = 2166136261;
  for (let index = 0; index < value.length; index += 1) {
    state ^= value.charCodeAt(index);
    state = Math.imul(state, 16777619);
  }
  return (state >>> 0).toString(16).padStart(8, "0");
}

export class UiAckLedger {
  private readonly records = new Map<ScenarioStep, AckRecord>();

  record(step: ScenarioStep, ack: boolean, at: number, detail?: string): AckRecord {
    if (this.records.has(step)) throw new UiAckError(step, `ui acknowledgement already recorded for ${step}`);
    const record: AckRecord = { step, ack, detail, hash: hash(`${step}:${ack}:${at}:${detail ?? ""}`), at };
    this.records.set(step, record);
    return record;
  }

  ackOf(step: ScenarioStep): AckRecord | null {
    return this.records.get(step) ?? null;
  }

  all(): AckRecord[] {
    return [...this.records.values()];
  }
}

const STEPS: ScenarioStep[] = ["navigate", "apply", "undo", "plugin-failure", "offline-compensation"];

const HOOK_NAMES: Record<ScenarioStep, keyof ScenarioHooks> = {
  navigate: "navigate",
  apply: "apply",
  undo: "undo",
  "plugin-failure": "triggerPluginFailure",
  "offline-compensation": "compensateOffline"
};

export async function runUiScenario(hooks: ScenarioHooks, now: () => number = () => Date.now()): Promise<ScenarioResult> {
  const ledger = new UiAckLedger();
  for (const step of STEPS) {
    let ack: StepAck;
    try {
      ack = await hooks[HOOK_NAMES[step]]();
    } catch (error) {
      return { acked: false, steps: ledger.all(), failed: { step, error }, browserAck: "blocked" };
    }
    if (!ack || ack.step !== step) {
      return { acked: false, steps: ledger.all(), failed: { step, error: new UiAckError(step, `step ${step} returned a mismatched acknowledgement`) }, browserAck: "blocked" };
    }
    ledger.record(step, ack.ack, now(), ack.detail);
    if (!ack.ack) return { acked: false, steps: ledger.all(), failed: { step, error: new UiAckError(step, `step ${step} was not acknowledged`) }, browserAck: "blocked" };
  }
  return { acked: true, steps: ledger.all(), browserAck: "blocked" };
}

export interface ReceiptVerdict {
  status: "CONFIRMED" | "UNKNOWN" | "NOT_EXECUTED";
  reconcile: boolean;
  replayAllowed: false;
}

export function classifyLostReceipt(executed: boolean, receipt: string | undefined): ReceiptVerdict {
  if (!executed) return { status: "NOT_EXECUTED", reconcile: false, replayAllowed: false };
  if (receipt && receipt.trim()) return { status: "CONFIRMED", reconcile: false, replayAllowed: false };
  return { status: "UNKNOWN", reconcile: true, replayAllowed: false };
}

export interface RollbackReport {
  clean: boolean;
  hidden: boolean;
  externalEffects: number;
  reason: string;
}

export function rollbackReport(effects: readonly { external: boolean }[]): RollbackReport {
  const externalEffects = effects.filter((effect) => effect.external).length;
  if (externalEffects > 0) {
    return {
      clean: false,
      hidden: false,
      externalEffects,
      reason: `rollback cannot hide ${externalEffects} external effect(s); reconciliation required`
    };
  }
  return { clean: true, hidden: false, externalEffects: 0, reason: "rollback restored local layout only" };
}
