import { normalizeMessageState } from "./amrp";

const metadataErrorFields = [
  "provider",
  "errorType",
  "errorCode",
  "stage",
  "toolName",
] as const;

const diagnosticErrorFields = [
  "userMessage",
  "internalMessage",
  "message",
  "error",
  "detail",
  "cause",
  "rawError",
  "stackTrace",
  "stack",
] as const;

const primarySummaryFields = [
  "userMessage",
  "message",
  "error",
  "rawError",
  "internalMessage",
  "detail",
  "cause",
] as const;

export interface TurnErrorMetadataEntry {
  key: string;
  value: string;
}

export interface TurnErrorNotice {
  summary: string;
  metadata: TurnErrorMetadataEntry[];
  rawDetail: string;
  hasDetails: boolean;
}

function toErrorText(value: unknown): string {
  if (value === undefined || value === null) return "";
  if (typeof value === "string") return value;
  try {
    return JSON.stringify(value, null, 2);
  } catch (error) {
    console.error("[original-error]", error);
    return `${String(error)}\n${String(value)}`;
  }
}

function lastTurnErrorItem(turn: any): any {
  return [...(turn?.items || [])]
    .reverse()
    .find((candidate) => candidate?.type === "error");
}

function parseErrorPayload(
  item: any,
): { payload: Record<string, unknown> | null; parseError?: unknown } {
  try {
    const parsed = JSON.parse(String(item?.resultJson || "{}"));
    if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
      return { payload: null };
    }
    return { payload: parsed as Record<string, unknown> };
  } catch (error) {
    console.error("[original-error]", error);
    return { payload: null, parseError: error };
  }
}

function stringifyPayload(payload: Record<string, unknown>): string {
  try {
    return JSON.stringify(payload, null, 2);
  } catch (error) {
    console.error("[original-error]", error);
    return `${String(error)}\n${String(payload)}`;
  }
}

export function projectTurnErrorNotice(turn: any, fallback = ""): TurnErrorNotice {
  const cleanFallback = fallback.trim();
  const item = lastTurnErrorItem(turn);
  if (!item) {
    const summary = cleanFallback || "任务执行失败，未返回具体原因";
    return {
      summary,
      metadata: [],
      rawDetail: summary,
      hasDetails: false,
    };
  }

  const { payload, parseError } = parseErrorPayload(item);
  if (parseError) {
    const rawDetail =
      [item.content, item.resultJson, String(parseError)].filter(Boolean).join("\n\n") ||
      cleanFallback ||
      "任务执行失败，未返回具体原因";
    const summary = String(item.content || "").trim() || cleanFallback || rawDetail;
    return {
      summary,
      metadata: item.errorCode ? [{ key: "errorCode", value: String(item.errorCode).trim() }] : [],
      rawDetail,
      hasDetails: rawDetail !== summary,
    };
  }

  if (!payload) {
    const summary =
      String(item.content || "").trim() ||
      String(item.errorCode || "").trim() ||
      cleanFallback ||
      "任务执行失败，未返回具体原因";
    return {
      summary,
      metadata: item.errorCode ? [{ key: "errorCode", value: String(item.errorCode).trim() }] : [],
      rawDetail: summary,
      hasDetails: false,
    };
  }

  const metadata: TurnErrorMetadataEntry[] = [];
  for (const field of metadataErrorFields) {
    const text = toErrorText(payload[field]).trim();
    if (text) metadata.push({ key: field, value: text });
  }
  if (!metadata.some((entry) => entry.key === "errorCode") && item.errorCode) {
    const code = String(item.errorCode).trim();
    if (code) metadata.push({ key: "errorCode", value: code });
  }

  let summary = "";
  for (const field of primarySummaryFields) {
    const text = toErrorText(payload[field]).trim();
    if (text) {
      summary = text;
      break;
    }
  }
  if (!summary) {
    summary =
      String(item.content || "").trim() ||
      String(item.errorCode || "").trim() ||
      cleanFallback ||
      "任务执行失败，未返回具体原因";
  }

  const rawParts: string[] = [];
  const stackTrace = toErrorText(payload.stackTrace ?? payload.stack).trim();
  if (stackTrace && stackTrace !== summary) {
    rawParts.push(stackTrace);
  }
  if (Object.keys(payload).length) {
    rawParts.push(`originalPayload:\n${stringifyPayload(payload)}`);
  }
  const rawDetail = rawParts.join("\n\n") || summary;

  return {
    summary,
    metadata,
    rawDetail,
    hasDetails: Object.keys(payload).length > 0 || rawDetail !== summary,
  };
}

export function formatTurnErrorDetail(turn: any, fallback = ""): string {
  const item = lastTurnErrorItem(turn);
  if (!item) return fallback.trim() || "任务执行失败，未返回具体原因";

  const { payload, parseError } = parseErrorPayload(item);
  if (parseError) {
    return [item.content, item.resultJson, String(parseError)].filter(Boolean).join("\n\n");
  }
  if (!payload) {
    return item.content || item.errorCode || fallback.trim() || "任务执行失败，未返回具体原因";
  }

  const values: string[] = [];
  for (const field of metadataErrorFields) {
    const text = toErrorText(payload[field]).trim();
    if (text) values.push(`${field}: ${text}`);
  }
  const seenDiagnostics = new Set<string>();
  for (const field of diagnosticErrorFields) {
    const text = toErrorText(payload[field]).trim();
    if (!text || seenDiagnostics.has(text)) continue;
    seenDiagnostics.add(text);
    values.push(`${field}: ${text}`);
  }
  if (!values.length) {
    const value = item.content || item.errorCode || fallback.trim();
    if (value) values.push(String(value));
  }
  if (Object.keys(payload).length) {
    values.push(`originalPayload:\n${stringifyPayload(payload)}`);
  }
  return values.join("\n\n");
}

export function hasRenderableMessageContent(message: Record<string, any> | undefined): boolean {
  if (!message) return false;
  if (String(message.content || message.markdown || "").trim()) return true;
  return Array.isArray(message.blocks) && message.blocks.length > 0;
}

export function shouldShowTurnErrorNotice(
  message: Record<string, any> | undefined,
  modelError = "",
): boolean {
  if (!message) return false;
  const state = normalizeMessageState(message);
  if (message.role === "user") return state === "failed";
  if (message.role !== "assistant") return false;
  if (state === "failed") return true;
  return (
    state === "interrupted" &&
    !hasRenderableMessageContent(message) &&
    Boolean(String(modelError || "").trim())
  );
}
