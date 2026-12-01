export type ActivationErrorCode =
  | "revision_required"
  | "revision_conflict"
  | "invalid_layout"
  | "apply_failed"
  | "verify_failed"
  | "restore_failed"
  | "nothing_to_undo";

export interface LayoutSnapshot {
  revision: number;
  patch: Record<string, unknown>;
  rules: readonly Record<string, unknown>[];
  schema: unknown;
}

export interface ActivationResult {
  revision: number;
  previousRevision: number;
  snapshotHash: string;
  previous: LayoutSnapshot;
}

export interface ActivationHooks {
  apply: (candidate: LayoutSnapshot) => void | Promise<void>;
  verify: (candidate: LayoutSnapshot) => boolean | Promise<boolean>;
  restore: (snapshot: LayoutSnapshot) => void | Promise<void>;
}

export class ActivationError extends Error {
  readonly code: ActivationErrorCode;
  readonly expected?: number;
  readonly actual?: number;
  readonly restored: boolean;
  readonly restoreError?: unknown;

  constructor(
    code: ActivationErrorCode,
    message: string,
    options: { expected?: number; actual?: number; restored?: boolean; restoreError?: unknown; cause?: unknown } = {}
  ) {
    super(message, options.cause === undefined ? undefined : { cause: options.cause });
    this.name = "ActivationError";
    this.code = code;
    this.expected = options.expected;
    this.actual = options.actual;
    this.restored = options.restored ?? false;
    this.restoreError = options.restoreError;
  }
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return !!value && typeof value === "object" && !Array.isArray(value);
}

export function canonicalJSON(value: unknown): string {
  if (value === null || typeof value !== "object") return JSON.stringify(value) ?? "null";
  if (Array.isArray(value)) return `[${value.map((item) => canonicalJSON(item)).join(",")}]`;
  const record = value as Record<string, unknown>;
  const keys = Object.keys(record).sort();
  return `{${keys.map((key) => `${JSON.stringify(key)}:${canonicalJSON(record[key])}`).join(",")}}`;
}

export function layoutHash(snapshot: LayoutSnapshot): string {
  const body = canonicalJSON({ patch: snapshot.patch, rules: snapshot.rules, schema: snapshot.schema });
  let hash = 2166136261;
  for (let index = 0; index < body.length; index += 1) {
    hash ^= body.charCodeAt(index);
    hash = Math.imul(hash, 16777619);
  }
  return (hash >>> 0).toString(16).padStart(8, "0");
}

function cloneSnapshot(snapshot: LayoutSnapshot): LayoutSnapshot {
  const clone = typeof structuredClone === "function" ? structuredClone(snapshot) : JSON.parse(JSON.stringify(snapshot));
  return clone as LayoutSnapshot;
}

function validateLayout(snapshot: LayoutSnapshot): string[] {
  const problems: string[] = [];
  if (!isRecord(snapshot.patch)) problems.push("patch must be an object");
  if (!Array.isArray(snapshot.rules)) problems.push("rules must be an array");
  if (snapshot.schema !== null && snapshot.schema !== undefined && !isRecord(snapshot.schema) && !Array.isArray(snapshot.schema)) {
    problems.push("schema must be an object or array");
  }
  if (Object.keys(snapshot.patch ?? {}).length === 0 && (snapshot.rules ?? []).length === 0 && !snapshot.schema) {
    problems.push("layout has no patch, rules or schema");
  }
  return problems;
}

export class LayoutActivation {
  private state: LayoutSnapshot;
  private readonly hooks: ActivationHooks;
  private readonly historyLimit: number;
  private readonly history: LayoutSnapshot[] = [];
  private queue: Promise<unknown> = Promise.resolve();

  constructor(initial: LayoutSnapshot, hooks: ActivationHooks, historyLimit = 5) {
    const problems = validateLayout(initial);
    if (problems.length > 0) throw new ActivationError("invalid_layout", problems.join("; "));
    this.state = cloneSnapshot(initial);
    this.hooks = hooks;
    this.historyLimit = Math.max(1, historyLimit);
  }

  current(): LayoutSnapshot {
    return cloneSnapshot(this.state);
  }

  undoDepth(): number {
    return this.history.length;
  }

  activate(
    candidate: Omit<LayoutSnapshot, "revision">,
    expectedRevision: number
  ): Promise<ActivationResult> {
    const run = async (): Promise<ActivationResult> => {
      if (!Number.isInteger(expectedRevision) || expectedRevision < 1) {
        throw new ActivationError("revision_required", "activation requires a positive expected revision");
      }
      if (expectedRevision !== this.state.revision) {
        throw new ActivationError(
          "revision_conflict",
          `layout revision conflict: expected ${expectedRevision}, current ${this.state.revision}`,
          { expected: expectedRevision, actual: this.state.revision }
        );
      }
      const problems = validateLayout({ ...candidate, revision: this.state.revision + 1 });
      if (problems.length > 0) throw new ActivationError("invalid_layout", problems.join("; "));
      const previous = cloneSnapshot(this.state);
      const next = cloneSnapshot({
        revision: previous.revision + 1,
        patch: candidate.patch,
        rules: candidate.rules,
        schema: candidate.schema,
      });
      try {
        await this.hooks.apply(cloneSnapshot(next));
      } catch (error) {
        const restoreError = await this.tryRestore(previous);
        throw new ActivationError("apply_failed", "layout activation failed while applying", {
          restored: restoreError === undefined,
          restoreError,
          cause: error,
        });
      }
      let verified = false;
      try {
        verified = await this.hooks.verify(cloneSnapshot(next));
      } catch (error) {
        const restoreError = await this.tryRestore(previous);
        throw new ActivationError("verify_failed", "layout activation failed while verifying", {
          restored: restoreError === undefined,
          restoreError,
          cause: error,
        });
      }
      if (!verified) {
        const restoreError = await this.tryRestore(previous);
        throw new ActivationError("verify_failed", "layout readback does not match the candidate", {
          restored: restoreError === undefined,
          restoreError,
        });
      }
      this.history.push(previous);
      while (this.history.length > this.historyLimit) this.history.shift();
      this.state = next;
      return {
        revision: next.revision,
        previousRevision: previous.revision,
        snapshotHash: layoutHash(next),
        previous: cloneSnapshot(previous),
      };
    };
    const task = this.queue.then(run, run);
    this.queue = task.catch(() => undefined);
    return task;
  }

  undo(): Promise<LayoutSnapshot> {
    const run = async (): Promise<LayoutSnapshot> => {
      const previous = this.history.pop();
      if (!previous) throw new ActivationError("nothing_to_undo", "no stable layout snapshot to restore");
      try {
        await this.hooks.restore(cloneSnapshot(previous));
      } catch (error) {
        this.history.push(previous);
        throw new ActivationError("restore_failed", "layout undo failed to restore", { cause: error });
      }
      this.state = cloneSnapshot(previous);
      return cloneSnapshot(previous);
    };
    const task = this.queue.then(run, run);
    this.queue = task.catch(() => undefined);
    return task;
  }

  private async tryRestore(snapshot: LayoutSnapshot): Promise<unknown | undefined> {
    try {
      await this.hooks.restore(cloneSnapshot(snapshot));
      return undefined;
    } catch (error) {
      return error;
    }
  }
}
