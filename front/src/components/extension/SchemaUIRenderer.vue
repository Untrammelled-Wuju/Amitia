<script setup lang="ts">
import { ref, reactive, computed, watch, onMounted, onBeforeUnmount, onErrorCaptured, provide } from "vue";
import { ElMessage, ElMessageBox } from "element-plus";
import { requestSchemaActionConfirmation, type SchemaActionConfirmationHandle } from "./schema-action-confirmation";
import type { UIContributionSummary } from "@/stores/extensionUI";
import { useExtensionUIStore } from "@/stores/extensionUI";
import { apiClient } from "@/composables/useApi";
import { fetchSchemaDocument } from "@/api/extension";
import { resolveHostEnvironment } from "@/composables/useHostEnvironment";
import SchemaUINode from "./SchemaUINode.vue";
import ExtensionRenderState from "./ExtensionRenderState.vue";
import SchemaUIErrorPanel from "./SchemaUIErrorPanel.vue";
import { originalErrorMessage, originalErrorText } from "@/runtime/original-error";
import {
  validateDocument,
  countNodes,
  resolveActionInput,
  setPath,
  type SchemaUIDocument,
  type SchemaUINode as SchemaUINodeType,
  type SchemaUIActionBinding,
  type UITheme,
  type SchemaUIDataSource,
} from "./schema-ui-utils";

const props = defineProps<{
  contribution: UIContributionSummary;
  context?: Record<string, unknown>;
  slotId: string;
  hostActions?: Record<string, (input?: unknown) => unknown | Promise<unknown>>;
}>();

const emit = defineEmits<{
  (e: "error", error: string): void;
}>();

const uiStore = useExtensionUIStore();

const schema = ref<SchemaUIDocument | null>(null);
const loading = ref(true);
const error = ref<string | null>(null);
const validationErrors = ref<string[]>([]);
const sessionId = ref<string>("");
const sessionReady = ref(false);
const sessionOrigin = ref("");
const sessionContractVersion = ref(0);
const sessionToken = ref("");
const sessionGeneration = ref(0);
let bridgeNonceSequence = 0;
const actionLoading = reactive<Record<string, boolean>>({});
const capturedError = ref<string | null>(null);
const lifecycleMountKey = ref("");
const lifecycleRunning = ref(false);
const dataSourcesLoading = ref(false);
const mountFailure = ref<SchemaUIFailure | null>(null);
const actionFailure = ref<SchemaUIFailure | null>(null);
const bridgeInFlight = ref(false);
let bridgeAbort: AbortController | null = null;
const isLoading = computed(() => !error.value && !capturedError.value && !mountFailure.value && (loading.value || !sessionReady.value || lifecycleRunning.value || dataSourcesLoading.value));

const formState = reactive<Record<string, unknown>>({});
const localContextOverride = reactive<Record<string, unknown>>({});
const dataSourceState = reactive<Record<string, unknown>>({});
const busyNodeIds = reactive(new Set<string>());
provide("schema-ui-busy-node-ids", busyNodeIds);
provide("schema-ui-local-action", (payload: { action: SchemaUIActionBinding; node: SchemaUINodeType; item?: Record<string, unknown>; followUpActions?: SchemaUIActionBinding[] }) => invokeAction(payload, false));

const sessionScopeKey = computed(() =>
  `${props.contribution.contributionId}:${props.contribution.generation}:${props.context?.characterId || ""}:${props.context?.conversationId || ""}`
);

const surfaceTarget = computed(() =>
  `plugin.schema.${String(props.contribution.contributionId).trim().toLowerCase().replace(/[^a-z0-9_-]+/g, "-") || "root"}`
);

const surfaceRole = computed(() => {
  const surface = props.context?.surface as Record<string, unknown> | undefined;
  return String(surface?.role ?? props.context?.surfaceRole ?? "main");
});

function asRecord(value: unknown): Record<string, unknown> {
  return value && typeof value === "object" && !Array.isArray(value) ? value as Record<string, unknown> : {};
}

function unwrapActionResult(value: unknown): Record<string, unknown> {
  const result = asRecord(value);
  const structured = asRecord(result.structured);
  const data = asRecord(result.data);
  const nestedResult = asRecord(result.result);
  if (Object.keys(structured).length > 0) return { ...result, ...structured };
  if (Object.keys(data).length > 0) return { ...result, ...data };
  if (Object.keys(nestedResult).length > 0) return { ...result, ...nestedResult };
  return result;
}

function findActionFailure(value: unknown): string {
  if (Array.isArray(value)) {
    for (const item of value) {
      const message = findActionFailure(item);
      if (message) return message;
    }
    return "";
  }
  const data = asRecord(value);
  const status = typeof data.status === "string" ? data.status.toLowerCase() : "";
  if (["failed", "error", "rejected", "denied"].includes(status)) {
    for (const key of ["message", "errorMessage", "reason"]) {
      if (typeof data[key] === "string" && data[key]) return data[key] as string;
    }
    const error = asRecord(data.error);
    if (typeof error.message === "string" && error.message) return error.message;
  }
  for (const child of Object.values(data)) {
    const message = findActionFailure(child);
    if (message) return message;
  }
  return "";
}

function formatActionMessage(value: string): string {
  try {
    const parsed = JSON.parse(value) as { message?: unknown; with?: unknown };
    if (typeof parsed.message === "string" && parsed.message) return parsed.message;
    if (Array.isArray(parsed.with)) {
      const messages = parsed.with.filter((item): item is string => typeof item === "string" && item.length > 0);
      if (messages.length > 0) return messages.join(" ");
    }
  } catch (error) {
  console.error("[original-error]", error);
}
  return value;
}

const groupedDataSources = computed(() => {
  const groups: Record<string, Record<string, unknown>> = {};
  for (const source of schema.value?.dataSources ?? []) {
    const value = dataSourceState[source.id];
    if (value === undefined) continue;
    const group = groups[source.type] ?? (groups[source.type] = {});
    if (value && typeof value === "object" && !Array.isArray(value)) Object.assign(group, value);
    group[source.id] = value;
  }
  return groups;
});

const mergedContext = computed<Record<string, unknown>>(() => ({
  ...(props.context ?? {}),
  ...localContextOverride,
  extensionId: props.contribution.extensionId,
  contributionId: props.contribution.contributionId,
  moduleId: props.contribution.moduleId,
  slotId: props.slotId,
  permissions: props.contribution.permissions ?? [],
  runtimeReady: props.contribution.runtimeReady,
  enabled: props.contribution.enabled,
  effective: props.contribution.effective,
  sandbox: props.contribution.sandbox,
  input: { ...asRecord(props.context?.input), ...(groupedDataSources.value.input ?? {}) },
  query: { ...asRecord(props.context?.query), ...(groupedDataSources.value.query ?? {}) },
  runtime: { ...asRecord(props.context?.runtime), ...(groupedDataSources.value.runtime ?? {}) },
  runtimeStatus: { ...asRecord(props.context?.runtimeStatus ?? props.context?.runtime_status), ...(groupedDataSources.value.runtime_status ?? {}) },
  runtime_status: { ...asRecord(props.context?.runtimeStatus ?? props.context?.runtime_status), ...(groupedDataSources.value.runtime_status ?? {}) },
  resourceList: { ...asRecord(props.context?.resourceList ?? props.context?.resource_list), ...(groupedDataSources.value.resource_list ?? {}) },
  resource_list: { ...asRecord(props.context?.resourceList ?? props.context?.resource_list), ...(groupedDataSources.value.resource_list ?? {}) },
  dataSources: { ...dataSourceState },
  localState: localContextOverride,
  local_state: localContextOverride,
  form_state: formState,
  formState: formState,
}));

const contextCharacterId = computed(() => String(mergedContext.value.characterId || "").trim());
const contextConversationId = computed(() => String(mergedContext.value.conversationId || "").trim());

const rootNode = computed<SchemaUINodeType | null>(() => schema.value?.root ?? null);
const rootList = computed<SchemaUINodeType[]>(() => schema.value?.children ?? []);
const hasRoot = computed(() => rootNode.value !== null || rootList.value.length > 0);

const themeConfig = computed(() => schema.value?.theme ?? null);
const localeConfig = computed(() => schema.value?.locale ?? null);
const accessibilityConfig = computed(() => schema.value?.accessibility ?? null);
const performanceBudget = computed(() => schema.value?.performanceBudget ?? null);

const themeMode = computed<UITheme>(() => themeConfig.value?.mode ?? "auto");
const effectiveTheme = computed<"light" | "dark">(() => {
  if (themeMode.value === "auto") {
    const hostTheme = (props.context?.theme as { mode?: "light" | "dark" } | undefined)?.mode;
    if (hostTheme === "light" || hostTheme === "dark") return hostTheme;
    if (typeof window !== "undefined" && window.matchMedia("(prefers-color-scheme: dark)").matches) {
      return "dark";
    }
    return "light";
  }
  return themeMode.value;
});

const themeOverridesStyle = computed(() => {
  const overrides = themeConfig.value?.overrides;
  if (!overrides) return undefined;
  const allowedPrefix = "--amitia-";
  const forbiddenKeys = new Set(["position", "z-index", "zIndex", "display", "top", "left", "right", "bottom", "width", "height", "max-width", "max-height", "min-width", "min-height", "overflow", "pointer-events", "visibility", "opacity", "transform", "transition", "animation"]);
  const entries: string[] = [];
  for (const [k, v] of Object.entries(overrides)) {
    if (!k.startsWith(allowedPrefix)) {
      if (import.meta.env.DEV) console.warn(`[SchemaUI] theme override ignored (not in whitelist): ${k}`);
      continue;
    }
    const propName = k.slice(allowedPrefix.length);
    if (forbiddenKeys.has(propName)) {
      if (import.meta.env.DEV) console.warn(`[SchemaUI] theme override ignored (forbidden): ${k}`);
      continue;
    }
    entries.push(`${k}: ${v}`);
  }
  return entries.length > 0 ? entries.join("; ") : undefined;
});

const localeValue = computed(() => localeConfig.value?.current ?? "zh-CN");
provide("schema-ui-locale", localeValue);

const accessibilityAttrs = computed<Record<string, string>>(() => {
  const cfg = accessibilityConfig.value;
  if (!cfg || !cfg.enabled) return {};
  const attrs: Record<string, string> = {};
  attrs["role"] = "region";
  attrs["aria-label"] = schema.value?.title || "Schema UI";
  if (cfg.highContrast) attrs["data-high-contrast"] = "true";
  if (cfg.reducedMotion) attrs["data-reduced-motion"] = "true";
  if (cfg.screenReader) attrs["aria-live"] = "polite";
  if (cfg.keyboardNav) attrs["tabindex"] = "0";
  return attrs;
});

const nodeCountExceeded = computed(() => {
  const budget = performanceBudget.value;
  if (!budget || budget.maxNodeCount <= 0) return false;
  const roots: SchemaUINodeType[] = schema.value?.root ? [schema.value.root] : schema.value?.children ?? [];
  let total = 0;
  for (const r of roots) total += countNodes(r);
  return total > budget.maxNodeCount;
});

onErrorCaptured((err) => {
  const message = err instanceof Error ? err.message : String(err);
  capturedError.value = message;
  try {
    uiStore.recordError({
      contributionId: props.contribution.contributionId,
      slotId: props.slotId,
      message,
      timestamp: Date.now(),
      recoverable: true,
    });
  } catch (error) {
  console.error("[original-error]", error);
}
  return false;
});

let schemaLoadToken = 0;

async function loadSchema() {
  const token = ++schemaLoadToken;
  loading.value = true;
  error.value = null;
  capturedError.value = null;
  validationErrors.value = [];
  schema.value = null;
  try {
    const data = (await fetchSchemaDocument(
      props.contribution.extensionId,
      props.contribution.contributionId,
    )) as SchemaUIDocument;
    if (token !== schemaLoadToken) return;
    const result = validateDocument(data);
    if (!result.valid) {
      validationErrors.value = result.errors;
      error.value = `schema 校验未通过: ${result.errors.join("; ")}`;
      schema.value = data;
    } else {
      schema.value = data;
    }
    const roots: SchemaUINodeType[] = data.root ? [data.root] : data.children ?? [];
    for (const r of roots) initializeFormDefaults(r);
  } catch (e) {
    if (token !== schemaLoadToken) return;
    error.value = originalErrorMessage(e, "schema 文档加载失败");
  } finally {
    if (token === schemaLoadToken) {
      loading.value = false;
    }
  }
}

function initializeFormDefaults(node: SchemaUINodeType) {
  if (node.type === "select") {
    const nodeProps = node.props ?? {};
    const options = Array.isArray(nodeProps.options) ? (nodeProps.options as Record<string, unknown>[]) : [];
    for (const binding of node.bindings ?? []) {
      if (binding.source !== "form" || !binding.path) continue;
      const current = formState[binding.path];
      if (current !== undefined && current !== null && current !== "") continue;
      if (binding.default !== undefined && binding.default !== null && binding.default !== "") {
        formState[binding.path] = binding.default;
        continue;
      }
      const propDefault = nodeProps.defaultValue ?? nodeProps.default_value;
      if (propDefault !== undefined && propDefault !== null && propDefault !== "") {
        formState[binding.path] = propDefault;
        continue;
      }
      const first = options[0];
      if (first && first.value !== undefined && first.value !== null && first.value !== "") {
        formState[binding.path] = first.value;
      }
    }
  }
  for (const child of node.children ?? []) initializeFormDefaults(child);
}

let restartToken = 0;
let pendingCreateSessionId = "";
const activeSessionRegistryKey = ref<string>("");

async function createSession(expectedToken: number): Promise<string | null> {
  if (expectedToken !== restartToken) return null;
  const key = `${props.contribution.extensionId}/${props.contribution.contributionId}`;
  const surfaceData = (props.context?.surface as Record<string, unknown> | undefined) ?? {};
  const env = resolveHostEnvironment();
  pendingCreateSessionId = key;
  const res = await apiClient.post<{
    sessionId?: string;
    session_id?: string;
    origin?: string;
    contractVersion?: number;
    generation?: number;
    token?: string;
  }>("/api/extensions/ui/sessions", {
    contributionId: props.contribution.contributionId,
    surface: String(surfaceData.role ?? "main"),
    characterId: contextCharacterId.value,
    conversationId: contextConversationId.value,
    host: env.host,
    platform: env.platform,
    os: env.os,
  });
  if (expectedToken !== restartToken) {
    const staleSid = res.data?.sessionId ?? res.data?.session_id ?? "";
    if (staleSid) {
      apiClient.delete(`/api/extensions/ui/sessions/${staleSid}`).catch((error) => {
  console.error("[original-error]", error);
});
    }
    return null;
  }
  const data = res.data;
  const sid = data.sessionId ?? data.session_id ?? "";
  if (!sid) throw new Error("session 创建响应缺少 sessionId");
  sessionId.value = sid;
  sessionOrigin.value = data.origin ?? "";
  sessionContractVersion.value = data.contractVersion ?? props.contribution.contractVersion;
  sessionGeneration.value = data.generation ?? props.contribution.generation;
  sessionToken.value = data.token ?? "";
  if (!sessionToken.value) {
    sessionId.value = "";
    sessionOrigin.value = "";
    sessionContractVersion.value = 0;
    sessionGeneration.value = 0;
    sessionReady.value = false;
    apiClient.delete(`/api/extensions/ui/sessions/${sid}`).catch((error) => {
  console.error("[original-error]", error);
});
    throw new Error("session 创建响应缺少 token");
  }
  sessionReady.value = true;
  activeSessionRegistryKey.value = key;
  uiStore.registerSession({
    contributionId: key,
    sessionId: sid,
    token: sessionToken.value,
    generation: sessionGeneration.value,
    createdAt: Date.now(),
    lastActivity: Date.now(),
  });
  return sid;
}

async function disposeSession() {
  if (!sessionId.value) return;
  const oldSessionId = sessionId.value;
  const registryKey = activeSessionRegistryKey.value;
  sessionId.value = "";
  sessionReady.value = false;
  sessionToken.value = "";
  sessionGeneration.value = 0;
  activeSessionRegistryKey.value = "";
  try {
    await apiClient.delete(`/api/extensions/ui/sessions/${oldSessionId}`);
  } catch (error) {
  console.error("[original-error]", error);
}
  if (registryKey) {
    uiStore.unregisterSession(registryKey);
  }
}

async function restartSession() {
  const token = ++restartToken;
  await disposeSession();
  if (token !== restartToken) return;
  try {
    await createSession(token);
  } catch (e) {
    if (token !== restartToken) return;
    capturedError.value = originalErrorMessage(e, "插件会话创建失败");
  }
}

function nextBridgeNonce(): string {
  bridgeNonceSequence += 1;
  const random = new Uint32Array(2);
  if (typeof crypto !== "undefined" && typeof crypto.getRandomValues === "function") {
    crypto.getRandomValues(random);
  } else {
    random[0] = Math.floor(Math.random() * 0xffffffff);
    random[1] = Math.floor(Math.random() * 0xffffffff);
  }
  return `${Date.now().toString(36)}-${bridgeNonceSequence.toString(36)}-${random[0].toString(36)}${random[1].toString(36)}`;
}

type SchemaUIFailure = {
  code: string;
  summary: string;
  raw: string;
};

const BRIDGE_READ_TIMEOUT_MS = 20000;
const BRIDGE_ACTION_TIMEOUT_MS = 45000;

const FAILURE_SUMMARIES: Record<string, string> = {
  permission_denied: "宿主拒绝了该请求：插件未获得执行该操作的权限。",
  scope_denied: "宿主拒绝了该请求：动作或数据源超出当前会话作用域。",
  identity_invalid: "宿主拒绝了该请求：插件身份校验未通过。",
  action_timeout: "请求在应用或宿主侧超时，已被中止。",
  render_timeout: "插件渲染超时，宿主已中止本次调用。",
  action_cancelled: "请求已取消。",
  upstream_error: "插件依赖的上游服务返回错误，宿主已保留原始响应。",
  session_unavailable: "插件会话不可用，需重建会话后再试。",
  session_restarted: "插件会话已重建，需要重新执行本次操作。",
  runtime_unavailable: "插件运行时不可用，宿主未返回结果。",
};

class BridgeError extends Error {
  code?: string;
  detail?: unknown;

  constructor(message: string, code?: string, detail?: unknown) {
    super(message);
    this.name = "BridgeError";
    this.code = code;
    this.detail = detail;
  }
}

function normalizeFailureCode(code: string): string {
  switch (code) {
    case "ERR_CANCELED":
      return "action_cancelled";
    case "ECONNABORTED":
    case "ETIMEDOUT":
      return "action_timeout";
    default:
      return code;
  }
}

function failureCodeOf(error: unknown): string {
  if (!error || typeof error !== "object") return "";
  const record = error as Record<string, unknown>;
  const response = record.response;
  const envelope = response && typeof response === "object" ? (response as Record<string, unknown>).data : undefined;
  const envelopeRecord = envelope && typeof envelope === "object" ? envelope as Record<string, unknown> : undefined;
  const nested = envelopeRecord?.error && typeof envelopeRecord.error === "object" ? envelopeRecord.error as Record<string, unknown> : undefined;
  const code = nested?.code ?? envelopeRecord?.code ?? record.code;
  return typeof code === "string" ? normalizeFailureCode(code) : "";
}

function buildFailure(error: unknown, context: string): SchemaUIFailure {
  const code = failureCodeOf(error);
  const message = originalErrorMessage(error, context);
  return {
    code: code || "runtime_unavailable",
    summary: FAILURE_SUMMARIES[code] ?? message,
    raw: `${context}\n${originalErrorText(error)}`,
  };
}

function cancelBridgeRequest() {
  bridgeAbort?.abort();
}

function clearFailures() {
  mountFailure.value = null;
  actionFailure.value = null;
}

async function postBridge(method: string, payload: Record<string, unknown>, options: { timeout?: number; signal?: AbortSignal } = {}): Promise<unknown> {
  if (!sessionId.value || !sessionReady.value) {
    const token = ++restartToken;
    await createSession(token);
    if (token !== restartToken) {
      throw new BridgeError("插件会话已重建，请重试", "session_restarted");
    }
  }
  if (!sessionId.value || !sessionReady.value) {
    throw new BridgeError("插件会话不可用，请重试", "session_unavailable");
  }
  const response = await apiClient.post<{ ok?: boolean; result?: unknown; error?: { code?: string; message?: string; detail?: unknown } | string }>(
    `/api/extensions/ui/sessions/${sessionId.value}/bridge`,
    {
      method,
      contributionId: props.contribution.contributionId,
      origin: sessionOrigin.value,
      contractVersion: sessionContractVersion.value,
      token: sessionToken.value,
      generation: sessionGeneration.value,
      nonce: nextBridgeNonce(),
      payload,
    },
    {
      timeout: options.timeout ?? BRIDGE_READ_TIMEOUT_MS,
      signal: options.signal,
    },
  );
  const envelope = response.data ?? {};
  if (envelope.ok === false) {
    const detail = typeof envelope.error === "string" ? envelope.error : envelope.error?.message;
    const code = typeof envelope.error === "string" ? undefined : envelope.error?.code;
    const envelopeDetail = typeof envelope.error === "string" ? undefined : envelope.error?.detail;
    throw new BridgeError(detail || "Bridge 调用失败", code, envelopeDetail);
  }
  return envelope.result;
}

async function loadDataSources() {
  dataSourcesLoading.value = true;
  const failures: SchemaUIFailure[] = [];
  try {
    for (const key of Object.keys(dataSourceState)) delete dataSourceState[key];
    const sources = schema.value?.dataSources ?? [];
    const limit = performanceBudget.value?.maxDataFetchCount && performanceBudget.value.maxDataFetchCount > 0
      ? performanceBudget.value.maxDataFetchCount
      : sources.length;
    const selected = sources.slice(0, limit);
    const perSource = asRecord(props.context?.dataSourceInput);
    await Promise.all(selected.map(async (source: SchemaUIDataSource) => {
      try {
        const sourceInput = asRecord(perSource[source.id]);
        dataSourceState[source.id] = await postBridge("ui.data.request", {
          key: source.id,
          params: sourceInput,
        }, { timeout: BRIDGE_READ_TIMEOUT_MS });
      } catch (e) {
        failures.push(buildFailure(e, `数据源 ${source.id} 加载失败`));
      }
    }));
  } finally {
    dataSourcesLoading.value = false;
    if (failures.length > 0) {
      mountFailure.value = {
        code: failures[0].code,
        summary: failures.length === 1 ? failures[0].summary : `${failures[0].summary}（共 ${failures.length} 个数据源失败）`,
        raw: failures.map(item => item.raw).join("\n\n"),
      };
    }
  }
}

async function invokeAction(payload: { action: SchemaUIActionBinding; node: SchemaUINodeType; item?: Record<string, unknown>; files?: Array<Record<string, unknown>>; followUpActions?: SchemaUIActionBinding[] }, reportFailure = true) {
  const { action, node, item, files, followUpActions } = payload;
  if (!action?.action_id) {
    ElMessage.warning("操作缺少 action_id");
    return;
  }
  let confirmation: SchemaActionConfirmationHandle | null = null;
  if (action.confirmation) {
    confirmation = await requestSchemaActionConfirmation(
      action.confirmation,
      action.loadingText || "处理中",
      (message, title, options) => ElMessageBox.confirm(message, title, options),
    );
    if (!confirmation) return;
  }
  actionLoading[action.action_id] = true;
  const nodeId = typeof node?.id === "string" ? node.id : "";
  if (nodeId) busyNodeIds.add(nodeId);
  let actionSucceeded = false;
  try {
    const rawResolvedInput = resolveActionInput(action.input ?? {}, formState, mergedContext.value, item);
    if ((action.target ?? action.target_type) === "local") {
      const localValue = action.value !== undefined ? action.value : rawResolvedInput;
      if (action.statePath) {
        setPath(localContextOverride, action.statePath, localValue);
      }
      if (action.formPath) {
        setPath(formState, action.formPath, localValue);
      }
      actionSucceeded = true;
      return;
    }
    const resolvedInput = asRecord(rawResolvedInput);
    const actionPayload = asRecord(resolvedInput.payload);
    const actionScope = asRecord(actionPayload.scope);
    const characterId = String(actionPayload.characterId || actionScope.characterId || contextCharacterId.value || "").trim();
    const conversationId = String(actionScope.conversationId || contextConversationId.value || "").trim();
    if (characterId || conversationId) {
      resolvedInput.payload = {
        ...actionPayload,
        ...(characterId ? { characterId } : {}),
        scope: {
          ...actionScope,
          ...(characterId ? { characterId } : {}),
          ...(conversationId ? { conversationId } : {}),
        },
      };
    }
    const renderMeta = {
      node_id: node.id,
      form_state: { ...formState },
    };
    const localAction = props.hostActions?.[action.action_id];
    if (localAction) {
      const result = await localAction({ ...resolvedInput, ...(files ? { files } : {}), ...renderMeta });
      if (result && typeof result === "object") {
        const data = result as Record<string, unknown>;
        if (data.form_state && typeof data.form_state === "object") Object.assign(formState, data.form_state);
        if (data.context_update && typeof data.context_update === "object") Object.assign(localContextOverride, data.context_update);
        if (action.statePath) {
          setPath(localContextOverride, action.statePath, data);
        }
      }
      actionSucceeded = !findActionFailure(result);
      return;
    }
    const actionInput = {
      ...resolvedInput,
      ...(files ? { files } : {}),
    } as Record<string, unknown>;
    bridgeAbort?.abort();
    const controller = new AbortController();
    bridgeAbort = controller;
    bridgeInFlight.value = true;
    let bridgeResult: unknown;
    try {
      bridgeResult = await postBridge("ui.action.invoke", {
        action_id: action.action_id,
        input: actionInput,
        meta: renderMeta,
      }, { timeout: BRIDGE_ACTION_TIMEOUT_MS, signal: controller.signal });
    } finally {
      bridgeInFlight.value = false;
      if (bridgeAbort === controller) bridgeAbort = null;
    }
    const data = unwrapActionResult(bridgeResult);
    if (data && typeof data === "object") {
      const download = asRecord(data.download);
      if (typeof download.contentBase64 === "string" && download.contentBase64) {
        const binary = atob(download.contentBase64);
        const bytes = new Uint8Array(binary.length);
        for (let i = 0; i < binary.length; i += 1) bytes[i] = binary.charCodeAt(i);
        const url = URL.createObjectURL(new Blob([bytes], {
          type: String(download.mimeType || "application/octet-stream"),
        }));
        const link = document.createElement("a");
        link.href = url;
        link.download = String(download.filename || "amitia-export");
        link.click();
        setTimeout(() => URL.revokeObjectURL(url), 1000);
      } else if (typeof download.content === "string" && download.content) {
        const url = URL.createObjectURL(new Blob([download.content], {
          type: String(download.mimeType || "application/octet-stream"),
        }));
        const link = document.createElement("a");
        link.href = url;
        link.download = String(download.filename || "amitia-export");
        link.click();
        setTimeout(() => URL.revokeObjectURL(url), 1000);
      }
      if (data.clientExecute === true && typeof data.text === "string") {
        try {
          if (window.amitiaDesktop?.writeClipboardText) {
            await window.amitiaDesktop.writeClipboardText(data.text as string);
          } else if (navigator.clipboard) {
            await navigator.clipboard.writeText(data.text as string);
          } else {
            throw new Error("CLIPBOARD_HOST_UNAVAILABLE");
          }
          ElMessage.success("已复制到剪贴板");
        } catch (clipErr) {
          const clipMsg = clipErr instanceof Error ? clipErr.message : String(clipErr);
          throw new Error(clipMsg);
        }
      }
      if (data.form_state && typeof data.form_state === "object") {
        const incoming = data.form_state as Record<string, unknown>;
        for (const k of Object.keys(incoming)) formState[k] = incoming[k];
      }
      if (data.context_update && typeof data.context_update === "object") {
        const update = data.context_update as Record<string, unknown>;
        for (const k of Object.keys(update)) localContextOverride[k] = update[k];
      }
      if (data.reload_schema === true) {
        await loadSchema();
      }
      if (action.statePath) {
        const explicitState = data.state_update ?? data.stateUpdate;
        setPath(localContextOverride, action.statePath, explicitState ?? data);
      }
      if (reportFailure) {
        const failureMessage = findActionFailure(data);
        if (failureMessage) {
          actionFailure.value = {
            code: "runtime_unavailable",
            summary: formatActionMessage(failureMessage),
            raw: `动作 ${action.action_id} 返回失败状态\n${originalErrorText(data)}`,
          };
        } else if (!action.successMessage && typeof data.message === "string" && data.message) {
          ElMessage.success(data.message);
        }
      }
    }
    actionSucceeded = !findActionFailure(data);
    if (actionSucceeded) {
      actionFailure.value = null;
    }
  } catch (e) {
    const failure = buildFailure(e, `动作 ${action.action_id} 调用失败`);
    actionFailure.value = failure;
    try {
      uiStore.recordError({
        contributionId: props.contribution.contributionId,
        slotId: props.slotId,
        message: failure.summary,
        timestamp: Date.now(),
        recoverable: true,
      });
    } catch (error) {
      console.error("[original-error]", error);
    }
  } finally {
    actionLoading[action.action_id] = false;
    if (nodeId) busyNodeIds.delete(nodeId);
    if (confirmation) {
      confirmation.done();
    }
    if (actionSucceeded && action.successMessage) {
      ElMessage.success(action.successMessage);
    }
    for (const next of actionSucceeded ? followUpActions ?? [] : []) {
      try {
        await invokeAction({ action: next, node }, reportFailure);
      } catch (error) {
  console.error("[original-error]", error);
}
    }
  }
}

async function runLifecycleActions(
  actions: SchemaUIActionBinding[] | undefined,
  statePath: string,
) {
  if (!actions?.length || lifecycleRunning.value) return;
  lifecycleRunning.value = true;
  try {
    for (const action of actions) {
      await invokeAction({
        action: {
          ...action,
          statePath: action.statePath ?? statePath,
        },
        node: {
          id: `lifecycle:${action.action_id}`,
          type: "page",
        },
      }, false);
      if (actionFailure.value) {
        mountFailure.value = actionFailure.value;
        actionFailure.value = null;
        return;
      }
    }
  } finally {
    lifecycleRunning.value = false;
  }
}

function runMountLifecycle() {
  const current = schema.value;
  if (!current || !sessionReady.value) return;
  const generation = props.contribution.generation ?? 0;
  const key = `${props.contribution.contributionId}:${generation}:${sessionId.value}`;
  if (lifecycleMountKey.value === key) return;
  lifecycleMountKey.value = key;
  runLifecycleActions(current.lifecycle?.onMount, "result");
}

function onNodeError(payload: { nodeId: string; message: string }) {
  capturedError.value = `节点 ${payload.nodeId}: ${payload.message}`;
}

async function retry() {
  clearFailures();
  lifecycleMountKey.value = "";
  for (const k of Object.keys(dataSourceState)) delete dataSourceState[k];
  await Promise.all([loadSchema(), restartSession()]);
  if (schema.value && sessionReady.value) {
    if (Object.keys(dataSourceState).length === 0) {
      await loadDataSources();
    }
    runMountLifecycle();
  }
}

onMounted(() => {
  loadSchema();
  restartSession().catch((error) => {
  console.error("[original-error]", error);
});
});

watch(
  () => props.contribution.contributionId,
  async () => {
    for (const k of Object.keys(formState)) delete formState[k];
    for (const k of Object.keys(localContextOverride)) delete localContextOverride[k];
    for (const k of Object.keys(dataSourceState)) delete dataSourceState[k];
    lifecycleMountKey.value = "";
    capturedError.value = null;
    clearFailures();
    await loadSchema();
  }
);

watch(
  [schema, sessionReady],
  ([currentSchema, ready]) => {
    if (currentSchema && ready) {
      loadDataSources();
      runMountLifecycle();
    }
  },
);

watch(sessionScopeKey, async () => {
  lifecycleMountKey.value = "";
  await restartSession();
});

watch(
  () => props.contribution.schemaPath,
  () => {
    loadSchema();
  }
);

watch(
  () => props.contribution.generation,
  () => {
    loadSchema();
  }
);

onBeforeUnmount(() => {
  ++restartToken;
  ++schemaLoadToken;
  cancelBridgeRequest();
  disposeSession();
});
</script>

<template>
  <div
    class="schema-ui-renderer"
    :class="{ 'is-loading': isLoading }"
    data-amitia-ui="extension.surface"
    :data-amitia-node-target="surfaceTarget"
    :data-contribution-id="contribution.contributionId"
    :data-amitia-surface="surfaceRole"
    :data-theme="effectiveTheme"
    :style="themeOverridesStyle"
    v-bind="accessibilityAttrs"
  >
    <template v-if="isLoading">
      <ExtensionRenderState state="loading" />
      <div v-if="bridgeInFlight" class="schema-ui-renderer__cancel">
        <button type="button" class="schema-ui-renderer__cancel-button" @click="cancelBridgeRequest">取消请求</button>
      </div>
    </template>
    <template v-else-if="capturedError">
      <ExtensionRenderState state="error" :detail="capturedError" @retry="retry" />
    </template>
    <template v-else-if="error && !schema">
      <ExtensionRenderState state="error" :detail="error" @retry="retry" />
    </template>
    <template v-else-if="mountFailure">
      <SchemaUIErrorPanel
        :code="mountFailure.code"
        :summary="mountFailure.summary"
        :raw="mountFailure.raw"
        retryable
        @retry="retry"
      />
    </template>
    <template v-else-if="schema">
      <div
        v-if="validationErrors.length > 0"
        class="schema-ui-renderer__warning"
      >
        <span>schema 校验警告: {{ validationErrors.join("; ") }}</span>
      </div>
      <div
        v-if="nodeCountExceeded"
        class="schema-ui-renderer__warning"
      >
        <span>节点数量超出性能预算限制</span>
      </div>
      <div v-if="!nodeCountExceeded" class="schema-ui-renderer__content">
        <SchemaUIErrorPanel
          v-if="actionFailure"
          :code="actionFailure.code"
          :summary="actionFailure.summary"
          :raw="actionFailure.raw"
        />
        <div v-if="bridgeInFlight" class="schema-ui-renderer__cancel">
          <button type="button" class="schema-ui-renderer__cancel-button" @click="cancelBridgeRequest">取消请求</button>
        </div>
        <template v-if="hasRoot">
          <SchemaUINode
            v-if="rootNode"
            :node="rootNode"
            :depth="1"
            :form-state="formState"
            :context="mergedContext"
            :session-id="sessionId"
            :extension-id="contribution.extensionId"
            :contribution-id="contribution.contributionId"
            @action="invokeAction"
            @error="onNodeError"
          />
          <template v-else>
            <SchemaUINode
              v-for="r in rootList"
              :key="r.id"
              :node="r"
              :depth="1"
              :form-state="formState"
              :context="mergedContext"
              :session-id="sessionId"
              :extension-id="contribution.extensionId"
              :contribution-id="contribution.contributionId"
              @action="invokeAction"
              @error="onNodeError"
            />
          </template>
        </template>
        <ExtensionRenderState v-else state="empty" detail="该贡献未提供可渲染的 schema 内容" />
      </div>
    </template>
    <template v-else>
      <ExtensionRenderState state="empty" detail="暂无 schema 数据" />
    </template>
  </div>
</template>

<style scoped>
.schema-ui-renderer {
  position: relative;
  width: 100%;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 8px;
  max-width: 100%;
  color: var(--amitia-text-primary, var(--amitia-color-text, inherit));
  background: var(--amitia-bg-surface, var(--amitia-color-surface, transparent));
}
.schema-ui-renderer.is-loading { min-height: 160px; }
.schema-ui-renderer__loading {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 10px;
  font-size: 12px;
  color: var(--amitia-color-text-secondary, rgba(127, 127, 127, 0.8));
}
.schema-ui-renderer__spinner {
  width: 14px;
  height: 14px;
  border: 2px solid rgba(127, 127, 127, 0.2);
  border-top-color: var(--amitia-color-accent, rgba(127, 127, 127, 0.8));
  border-radius: 50%;
  animation: schema-ui-spin 0.9s linear infinite;
}
@keyframes schema-ui-spin {
  to {
    transform: rotate(360deg);
  }
}
.schema-ui-renderer__error {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 10px 12px;
  border-radius: 6px;
  background: var(--ac-color-danger-bg);
  border: 1px solid color-mix(in srgb, var(--ac-color-danger) 32%, var(--plugin-surface-border));
  color: var(--ac-color-danger);
  font-size: 12px;
}
.schema-ui-renderer__error-title {
  font-weight: 600;
  font-size: 13px;
}
.schema-ui-renderer__error-detail {
  opacity: 0.9;
  word-break: break-word;
}
.schema-ui-renderer__retry {
  align-self: flex-start;
  padding: 3px 10px;
  border: 1px solid rgba(220, 60, 60, 0.4);
  border-radius: 4px;
  background: transparent;
  color: rgb(180, 40, 40);
  font-size: 12px;
  cursor: pointer;
}
.schema-ui-renderer__retry:hover {
  background: rgba(220, 60, 60, 0.1);
}
.schema-ui-renderer__cancel {
  display: flex;
  justify-content: flex-end;
  padding: 2px 0;
}
.schema-ui-renderer__cancel-button {
  padding: 3px 10px;
  border-radius: 4px;
  border: 1px solid var(--amitia-color-border, rgba(127, 127, 127, 0.3));
  background: transparent;
  color: var(--amitia-color-text-secondary, rgba(127, 127, 127, 0.9));
  font-size: 12px;
  cursor: pointer;
}
.schema-ui-renderer__cancel-button:hover {
  color: var(--ac-color-danger);
  border-color: color-mix(in srgb, var(--ac-color-danger) 45%, transparent);
}
.schema-ui-renderer__warning {
  padding: 6px 10px;
  border-radius: 4px;
  background: var(--ac-color-warning-bg);
  border: 1px solid color-mix(in srgb, var(--ac-color-warning) 30%, var(--plugin-surface-border));
  color: var(--ac-color-warning);
  font-size: 11px;
  word-break: break-word;
}
.schema-ui-renderer__content {
  width: 100%;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.schema-ui-renderer__empty {
  padding: 12px;
  font-size: 12px;
  color: var(--amitia-color-text-secondary, rgba(127, 127, 127, 0.6));
  text-align: center;
  border: 1px dashed var(--amitia-color-border, rgba(127, 127, 127, 0.25));
  border-radius: 6px;
}
@media (max-width: 480px) {
  .schema-ui-renderer__content {
    gap: 8px;
  }
}
</style>
