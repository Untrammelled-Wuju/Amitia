import { defineStore } from "pinia";
import { ref, shallowRef } from "vue";
import type { StylePreview } from "@/ui-runtime/stylePreview";
import { commitStyleCommandPreview } from "@/ui-runtime/styleCommand";

export interface StyleApprovalRequest {
  preview: Pick<StylePreview, "patch" | "rules" | "expectedUiRevision" | "diff">;
  expectedRevision: number;
  expiresAt?: number;
}

export interface StyleApprovalDecision {
  approved: boolean;
  result?: Record<string, unknown>;
  error?: unknown;
}

type CommitFn = (preview: StyleApprovalRequest["preview"], revision: number, expiresAt: number) => Promise<Record<string, unknown>>;

interface PendingRequest {
  id: number;
  input: StyleApprovalRequest;
  commit: CommitFn;
  resolve: (decision: StyleApprovalDecision) => void;
  timer: ReturnType<typeof setTimeout> | null;
  expiresAt: number;
  timeLimit: number;
  lastFailure?: { error: unknown };
}

export class StyleApprovalTimeoutError extends Error {
  constructor(timeoutMs: number, cause?: unknown) {
    super(`style approval timed out after ${timeoutMs}ms`, { cause });
    this.name = "StyleApprovalTimeoutError";
  }
}

export const STYLE_APPROVAL_TIMEOUT_MS = 120_000
export const STYLE_APPROVAL_QUEUE_LIMIT = 8;

export const useStyleCommandApprovalStore = defineStore("styleCommandApproval", () => {
  const pending = shallowRef<PendingRequest | null>(null);
  const queued = ref(0);
  const busy = ref(false);
  let sequence = 0;
  const queue: PendingRequest[] = [];
  let timeoutMs = STYLE_APPROVAL_TIMEOUT_MS;
  let queueLimit = STYLE_APPROVAL_QUEUE_LIMIT;

  function clearTimer(entry: PendingRequest): void {
    if (entry.timer) {
      clearTimeout(entry.timer);
      entry.timer = null;
    }
  }

  function activate(entry: PendingRequest): void {
    pending.value = entry;
  }

  function armTimer(entry: PendingRequest): void {
    entry.timer = setTimeout(() => expire(entry), Math.max(0, entry.expiresAt - Date.now()));
  }

  function expire(entry: PendingRequest, cause = entry.lastFailure?.error): StyleApprovalDecision {
    clearTimer(entry);
    const decision = { approved: false, error: new StyleApprovalTimeoutError(entry.timeLimit, cause) };
    if (pending.value?.id === entry.id) {
      pending.value = null;
      entry.resolve(decision);
      promote();
    } else {
      const index = queue.findIndex(item => item.id === entry.id);
      if (index >= 0) queue.splice(index, 1);
      queued.value = queue.length;
      entry.resolve(decision);
    }
    return decision;
  }

  function promote(): void {
    const next = queue.shift();
    queued.value = queue.length;
    if (!next) return;
    if (next.expiresAt <= Date.now()) {
      expire(next);
      promote();
      return;
    }
    activate(next);
  }

  function request(
    input: StyleApprovalRequest,
    commit: CommitFn = commitStyleCommandPreview,
  ): Promise<StyleApprovalDecision> {
    return new Promise<StyleApprovalDecision>((resolve) => {
      const now = Date.now();
      const expiresAt = Math.min(now + timeoutMs, input.expiresAt ?? Infinity);
      const timeLimit = Math.max(0, expiresAt - now);
      if (!Number.isFinite(expiresAt) || expiresAt <= now) {
        resolve({ approved: false, error: new StyleApprovalTimeoutError(0) });
        return;
      }
      const entry: PendingRequest = { id: ++sequence, input, commit, resolve, timer: null, expiresAt, timeLimit };
      if (pending.value) {
        if (queue.length >= queueLimit) {
          resolve({ approved: false, error: new Error(`style approval queue is full (${queueLimit})`) });
          return;
        }
        queue.push(entry);
        queued.value = queue.length;
        armTimer(entry);
        return;
      }
      activate(entry);
      armTimer(entry);
    });
  }

  async function approve(): Promise<StyleApprovalDecision> {
    const current = pending.value;
    if (!current || busy.value) return { approved: false, error: new Error("no style command is pending") };
    if (current.expiresAt <= Date.now()) return expire(current);
    busy.value = true;
    clearTimer(current);
    try {
      const result = await current.commit(current.input.preview, current.input.expectedRevision, current.expiresAt);
      clearTimer(current);
      pending.value = null;
      current.resolve({ approved: true, result });
      promote();
      return { approved: true, result };
    } catch (error) {
      if (current.expiresAt <= Date.now()) return expire(current, error);
      current.lastFailure = { error };
      armTimer(current);
      return { approved: false, error };
    } finally {
      busy.value = false;
    }
  }

  function reject(reason: unknown = new Error("user rejected the style preview")): StyleApprovalDecision {
    const current = pending.value;
    if (!current) return { approved: false, error: new Error("no style command is pending") };
    if (busy.value) return { approved: false, error: new Error("style command is being applied") };
    clearTimer(current);
    pending.value = null;
    const decision: StyleApprovalDecision = { approved: false, error: reason };
    current.resolve(decision);
    promote();
    return decision;
  }

  function reset(): void {
    if (busy.value) return;
    const entries = queue.splice(0);
    if (pending.value) entries.push(pending.value);
    pending.value = null;
    queued.value = 0;
    for (const entry of entries) {
      clearTimer(entry);
      entry.resolve({ approved: false, error: new Error("style approval queue was reset", { cause: entry.lastFailure?.error }) });
    }
  }

  function configure(options: { timeoutMs?: number; queueLimit?: number }): void {
    if (options.timeoutMs !== undefined && Number.isFinite(options.timeoutMs) && options.timeoutMs > 0) timeoutMs = options.timeoutMs;
    if (options.queueLimit !== undefined && Number.isInteger(options.queueLimit) && options.queueLimit >= 0) queueLimit = options.queueLimit;
  }

  return { pending, queued, busy, request, approve, reject, reset, configure };
});
