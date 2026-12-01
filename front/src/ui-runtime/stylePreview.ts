import type { StyleDocument, StylePatch, StyleRule } from "./styleProfile";
import { isSafeStyleProperty, isSafeStyleValue } from "./styleEngine";
import { DYNAMIC_STYLE_PATCH_KEYS } from "./uiCompileBoundary";

export type StyleAction = "apply" | "reset" | "inspect" | "undo";

export type StylePreviewErrorCode =
  | "revision_required"
  | "revision_conflict"
  | "invalid_field"
  | "unsafe_style"
  | "empty_command"
  | "unsupported_action";

export class StylePreviewError extends Error {
  readonly code: StylePreviewErrorCode;
  readonly expected?: number;
  readonly actual?: number;
  readonly fields: string[];

  constructor(code: StylePreviewErrorCode, message: string, extras: { expected?: number; actual?: number; fields?: string[] } = {}) {
    super(message);
    this.name = "StylePreviewError";
    this.code = code;
    this.expected = extras.expected;
    this.actual = extras.actual;
    this.fields = extras.fields ?? [];
  }
}

export interface StylePreviewInput {
  revision: number;
  patch: StylePatch;
  rules: readonly StyleRule[];
}

export interface StyleDiff {
  addedFields: string[];
  changedFields: string[];
  removedFields: string[];
  addedRules: string[];
  changedRules: string[];
  removedRules: string[];
}

export interface StylePreview {
  ok: true;
  action: StyleAction;
  expectedUiRevision: number;
  revision: number;
  applied: false;
  diff: StyleDiff;
  patch: StylePatch;
  rules: StyleRule[];
}

const ACTION_FIELDS: Record<StyleAction, readonly string[]> = {
  apply: [
    "targets", "rules", "target",
    "themeMode", "accentColor", "fontScale", "cornerStyle", "dynamicEffect", "reduceAnimation", "customPalette",
    "background",
    "palette", "typography", "layout", "icons", "components", "componentVariants",
    "transactionId", "platform", "page", "surface", "states", "state", "properties", "property", "source", "scope",
  ],
  reset: ["scope", "platform", "page", "surface", "target", "states", "state", "properties", "property", "source", "transactionId", "ruleIds"],
  inspect: ["scope", "platform", "page", "surface", "target", "limit", "includeComputed"],
  undo: ["transactionId"],
};

const RULE_FIELDS = ["target", "properties", "scope", "platform", "page", "surface", "states", "state", "source", "transactionId", "id"];

function isRecord(value: unknown): value is Record<string, unknown> {
  return !!value && typeof value === "object" && !Array.isArray(value);
}

function clone<T>(value: T): T {
  return JSON.parse(JSON.stringify(value)) as T;
}

function asAction(action: string): StyleAction {
  if (action === "apply" || action === "reset" || action === "inspect" || action === "undo") return action;
  throw new StylePreviewError("unsupported_action", `unsupported style action: ${action}`);
}

export function validateStyleCommand(action: string, changes: Record<string, unknown>): string[] {
  const kind = asAction(action);
  const allowed = ACTION_FIELDS[kind];
  const problems: string[] = [];
  for (const key of Object.keys(changes)) {
    if (!allowed.includes(key)) problems.push(`style field is not allowed for ${kind}: ${key}`);
  }
  const rawRules = kind === "apply"
    ? Array.isArray(changes.rules)
      ? changes.rules
      : changes.target
        ? [changes]
        : Array.isArray(changes.targets)
          ? changes.targets
          : []
    : [];
  for (const [index, rule] of rawRules.entries()) {
    if (!isRecord(rule)) {
      problems.push(`style rule ${index} must be an object`);
      continue;
    }
    for (const key of Object.keys(rule)) {
      if (!RULE_FIELDS.includes(key)) problems.push(`style rule field is not allowed: ${key}`);
    }
    if (typeof rule.target !== "string" || !rule.target.trim()) problems.push(`style rule ${index} target is empty`);
    if (!isRecord(rule.properties) || Object.keys(rule.properties).length === 0) problems.push(`style rule ${index} properties are empty`);
    if (isRecord(rule.properties)) {
      for (const [property, value] of Object.entries(rule.properties)) {
        if (!isSafeStyleProperty(property)) problems.push(`style property is not safe: ${property}`);
        if (!isSafeStyleValue(value, property)) problems.push(`style value is not safe: ${property}`);
      }
    }
  }
  const propertyMaps: unknown[] = [];
  if (isRecord(changes.properties)) propertyMaps.push(changes.properties);
  if (Array.isArray(changes.properties)) propertyMaps.push(changes.properties);
  if (Array.isArray(changes.property)) propertyMaps.push(changes.property);
  if (isRecord(changes.scope) && isRecord(changes.scope.properties)) propertyMaps.push(changes.scope.properties);
  for (const map of propertyMaps) {
    if (Array.isArray(map)) {
      for (const item of map) {
        if (typeof item !== "string" || !isSafeStyleProperty(item)) problems.push(`style property is not safe: ${String(item)}`);
      }
      continue;
    }
    for (const [property, value] of Object.entries(map as Record<string, unknown>)) {
      if (!isSafeStyleProperty(property)) problems.push(`style property is not safe: ${property}`);
      if (!isSafeStyleValue(value, property)) problems.push(`style value is not safe: ${property}`);
    }
  }
  return problems;
}

function ruleSignature(rule: StyleRule): string {
  return JSON.stringify(rule);
}

export function diffStyleState(before: StylePreviewInput, after: { patch: StylePatch; rules: readonly StyleRule[] }): StyleDiff {
  const addedFields: string[] = [];
  const changedFields: string[] = [];
  const removedFields: string[] = [];
  for (const key of DYNAMIC_STYLE_PATCH_KEYS) {
    const previous = (before.patch as Record<string, unknown>)[key];
    const next = (after.patch as Record<string, unknown>)[key];
    if (previous === undefined && next !== undefined) addedFields.push(key);
    else if (previous !== undefined && next === undefined) removedFields.push(key);
    else if (JSON.stringify(previous) !== JSON.stringify(next)) changedFields.push(key);
  }
  const beforeRules = new Map(before.rules.map((rule) => [rule.id, rule]));
  const afterRules = new Map(after.rules.map((rule) => [rule.id, rule]));
  const addedRules = [...afterRules.keys()].filter((id) => !beforeRules.has(id));
  const removedRules = [...beforeRules.keys()].filter((id) => !afterRules.has(id));
  const changedRules = [...afterRules.keys()].filter((id) => {
    const previous = beforeRules.get(id);
    return previous !== undefined && ruleSignature(previous) !== ruleSignature(afterRules.get(id)!);
  });
  return { addedFields, changedFields, removedFields, addedRules, changedRules, removedRules };
}

function normalizeRule(rule: Record<string, unknown>, index: number, revision: number): StyleRule {
  return {
    id: typeof rule.id === "string" && rule.id.trim() ? String(rule.id) : `preview-${revision}-${index}`,
    target: String(rule.target ?? "").trim(),
    properties: clone(rule.properties) as Record<string, unknown>,
    scope: isRecord(rule.scope) ? (clone(rule.scope) as StyleRule["scope"]) : {},
    states: Array.isArray(rule.states) ? rule.states.map(String) : rule.state ? [String(rule.state)] : [],
    source: rule.source === "user" || rule.source === "ai" ? rule.source : "ai",
    transactionId: typeof rule.transactionId === "string" ? rule.transactionId : undefined,
    createdAt: new Date(0).toISOString(),
  };
}

export function previewStyleCommand(
  action: string,
  expectedUiRevision: number,
  changes: Record<string, unknown>,
  current: StylePreviewInput
): StylePreview {
  const kind = asAction(action);
  if (!Number.isInteger(expectedUiRevision) || expectedUiRevision < 1) {
    throw new StylePreviewError("revision_required", "style preview requires a positive expectedUiRevision");
  }
  if (expectedUiRevision !== current.revision) {
    throw new StylePreviewError(
      "revision_conflict",
      `style revision conflict: expected ${expectedUiRevision}, current ${current.revision}`,
      { expected: expectedUiRevision, actual: current.revision }
    );
  }
  if ((!isRecord(changes) || Object.keys(changes).length === 0) && kind !== "reset" && kind !== "inspect") {
    throw new StylePreviewError("empty_command", "style command is empty");
  }
  const problems = validateStyleCommand(kind, changes);
  if (problems.length > 0) {
    const unsafe = problems.some((problem) => problem.includes("not safe"));
    throw new StylePreviewError(unsafe ? "unsafe_style" : "invalid_field", problems.join("; "), { fields: problems });
  }
  const patch = clone(current.patch);
  const rules = clone([...current.rules]);
  if (kind === "apply") {
    for (const key of DYNAMIC_STYLE_PATCH_KEYS) {
      if (isRecord(changes[key])) {
        patch[key] = { ...(isRecord(patch[key]) ? patch[key] : {}), ...clone(changes[key] as Record<string, unknown>) };
      }
    }
    const rawRules = Array.isArray(changes.rules)
      ? changes.rules
      : Array.isArray(changes.targets)
        ? changes.targets
        : changes.target
          ? [changes]
          : [];
    for (const [index, rule] of rawRules.entries()) {
      rules.push(normalizeRule(rule as Record<string, unknown>, index, current.revision));
    }
  }
  if (kind === "reset") {
    const filters = isRecord(changes.scope) ? changes.scope : changes;
    const filtered = rules.filter((rule) => {
      if (typeof filters.target === "string" && rule.target !== filters.target) return true;
      if (typeof filters.source === "string" && rule.source !== filters.source) return true;
      return false;
    });
    rules.length = 0;
    rules.push(...filtered);
    if (!hasPartialReset(changes)) {
      for (const key of DYNAMIC_STYLE_PATCH_KEYS) delete patch[key];
    }
  }
  const diff = diffStyleState(current, { patch, rules });
  if (diff.addedFields.length + diff.changedFields.length + diff.removedFields.length + diff.addedRules.length + diff.changedRules.length + diff.removedRules.length === 0) {
    throw new StylePreviewError("empty_command", "style preview has no changes");
  }
  return {
    ok: true,
    action: kind,
    expectedUiRevision,
    revision: current.revision + 1,
    applied: false,
    diff,
    patch,
    rules,
  };
}

function hasPartialReset(changes: Record<string, unknown>): boolean {
  return ["scope", "platform", "page", "surface", "target", "states", "state", "properties", "property", "source", "transactionId", "ruleIds"].some(
    (key) => changes[key] !== undefined
  );
}

export function commitStylePreview(preview: StylePreview, currentRevision: number): { patch: StylePatch; rules: StyleRule[]; revision: number } {
  if (preview.expectedUiRevision !== currentRevision) {
    throw new StylePreviewError(
      "revision_conflict",
      `style revision conflict: expected ${preview.expectedUiRevision}, current ${currentRevision}`,
      { expected: preview.expectedUiRevision, actual: currentRevision }
    );
  }
  return { patch: clone(preview.patch), rules: clone(preview.rules), revision: preview.revision };
}

export function previewDocumentOf(document: StyleDocument): StylePreviewInput {
  return { revision: document.revision, patch: document.patch, rules: document.rules };
}
