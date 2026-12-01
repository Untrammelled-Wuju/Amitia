// SPDX-FileCopyrightText: 2026 彭旭
// SPDX-License-Identifier: AGPL-3.0-only
import { ref, reactive, onMounted, onUnmounted, inject, shallowRef, watch } from "vue";
import { ElMessage, ElMessageBox } from "element-plus";
import type { FormInstance, FormRules } from "element-plus";
import { useApi } from "../../../composables/useApi";
import { useCoreConfigurationAccess, coreConfigurationRequestConfig } from "../../../composables/useCoreConfigurationAccess";

export interface TestResultData {
  success: boolean;
  latencyMs?: number;
  message: string;
  reply: string;
  failure?: { error: unknown };
  refreshFailure?: { error: unknown };
}

interface ModelConfigOptions {
  apiBase?: string;
  activatePath?: string;
  withScenario?: boolean;
  withDetect?: boolean;
  defaultApiType?: string;
  defaultModel?: string;
  defaultBaseUrl?: string;
  modelLabel?: string;
  showAdvanced?: boolean;
  showDetect?: boolean;
  modelPlaceholder?: string;
  extraFormFields?: Record<string, any>;
  transformPayload?: (payload: any) => any;
  transformConfig?: (config: any) => any;
  payloadFields?: string[];
  preserveEmptyOnUpdateFields?: string[];
  testResultMapper?: (result: any) => TestResultData;
  defaultIsActive?: number;
}

function defaultTestMapper(result: any): TestResultData {
  return {
    success:
      result?.test?.success ?? result?.success ?? result?.status === "ok",
    latencyMs:
      result?.test?.latencyMs ?? result?.latencyMs ?? result?.latency,
    message: result?.test?.message ?? result?.message ?? "",
    reply: result?.test?.reply ?? result?.reply ?? "",
  };
}

export function useModelConfig(options?: ModelConfigOptions) {
  const { get, post, postUpload, put, del } = useApi();
  const access = useCoreConfigurationAccess();
  const collectionContext = ref("");
  const editorContext = ref("");
  const refreshHealth = inject<() => void>("refreshHealth", () => {});

  const apiBase = options?.apiBase ?? "/api/model";
  const activatePath = options?.activatePath ?? "/active";
  const withScenario = options?.withScenario ?? true;
  const withDetect = options?.withDetect ?? true;
  const defaultApiType = options?.defaultApiType ?? "openai";
  const defaultModel = options?.defaultModel ?? "";
  const defaultBaseUrl = options?.defaultBaseUrl ?? "";
  const modelLabel = options?.modelLabel ?? "模型";
  const showAdvanced = options?.showAdvanced ?? true;
  const showDetect = options?.showDetect ?? true;
  const modelPlaceholder =
    options?.modelPlaceholder ?? "gpt-4o-mini / qwen2.5:7b / deepseek-chat";
  const extraFormFields = options?.extraFormFields;
  const transformPayload = options?.transformPayload;
  const transformConfig = options?.transformConfig;
  const payloadFields = options?.payloadFields;
  const preserveEmptyOnUpdateFields = options?.preserveEmptyOnUpdateFields ?? ["apiKey"];
  const testResultMapper = options?.testResultMapper ?? defaultTestMapper;
  const defaultIsActive = options?.defaultIsActive ?? 0;

  const configs = ref<any[]>([]);
  const visionSuspended = ref(false);
  const providers = ref<any[]>([]);
  const localModels = ref<any[]>([]);
  const currentProviderSchema = ref<any>(null);

  const dialogVisible = ref(false);
  const detectingModels = ref(false);
  const detectedModels = ref<{ id: string; owned_by?: string }[]>([]);
  const detectError = ref("");
  const editingId = ref<number | null>(null);
  const saving = ref(false);
  const showApiKey = ref(false);
  const showKeyId = ref<number | null>(null);
  const originalApiKey = ref("");
  const testingId = ref<number | null>(null);
  const testResultVisible = ref(false);
  const testResult = shallowRef<TestResultData | null>(null);
  let testAttempt: symbol | undefined;
  const dialogFormRef = ref<FormInstance | null>(null);
  const scenarioRoutes = ref<any[]>([]);
  const routeAssignments = ref<Record<string, number | null>>({});

  const form = reactive<{
    name: string;
    apiType: string;
    baseUrl: string;
    apiKey: string;
    modelName: string;
    temperature: number;
    maxTokens: number;
    timeoutSeconds: number;
    retryCount: number;
    supportsReasoning: boolean;
    defaultReasoningEffort: string;
    providerConfig: Record<string, any>;
    [key: string]: any;
  }>({
    name: "",
    apiType: defaultApiType,
    baseUrl: defaultBaseUrl,
    apiKey: "",
    modelName: defaultModel,
    temperature: 0.7,
    maxTokens: 4096,
    timeoutSeconds: 60,
    retryCount: 1,
    supportsReasoning: true,
    defaultReasoningEffort: "high",
    providerConfig: {},
  });

  if (extraFormFields) {
    for (const [key, val] of Object.entries(extraFormFields)) {
      (form as any)[key] = val;
    }
  }

  watch(access.contextKey, (key) => {
    testAttempt = undefined;
    testingId.value = null;
    testResultVisible.value = false;
    testResult.value = null;
    if (key !== editorContext.value) dialogVisible.value = false;
    if (key !== collectionContext.value) {
      configs.value = [];
      scenarioRoutes.value = [];
      routeAssignments.value = {};
      originalApiKey.value = "";
      form.apiKey = "";
      for (const field of ["realtimeAccessToken", "realtimeSecretKey"]) {
        if (field in form) form[field] = "";
      }
    }
  }, { flush: "sync" });
  onUnmounted(() => { testAttempt = undefined; });

  async function allowConfiguration(expected?: string) {
    try { return await access.requireAccess(expected); }
    catch (error: any) { ElMessage.warning(error?.message || access.explanation); return ""; }
  }

  const rules: FormRules = {
    name: [{ required: true, message: "请输入名称", trigger: "blur" }],
    apiType: [{ required: true, message: "请选择类型", trigger: "change" }],
    baseUrl: [{
      validator: (_rule, _value, callback) => {
        if (currentProviderSchema.value?.runtimeKind === "embedded") return callback();
        if (!String(form.baseUrl || "").trim()) return callback(new Error("请输入 Base URL"));
        callback();
      },
      trigger: "blur",
    }],
    modelName: [{ required: true, message: `请输入${modelLabel}名称`, trigger: "blur" }],
  };

  function providerName(apiType: string): string {
    const p = providers.value.find((pr: any) => pr.id === apiType);
    return p?.name || apiType;
  }

  function capLabel(key: string | number): string {
    const labels: Record<string, string> = {
      chat: "聊天",
      stream: "流式",
      vision: "视觉",
      tools: "工具",
      embeddings: "嵌入",
      local: "本地",
      remote: "远程",
    };
    const name = String(key);
    return labels[name] || name.replace(/_/g, " ");
  }

  function maskKey(key: string): string {
    if (!key) return "未设置";
    if (key.length <= 8) return "****";
    return key.slice(0, 4) + "****" + key.slice(-4);
  }

  function toggleKey(id: number) {
    showKeyId.value = showKeyId.value === id ? null : id;
  }

  function fmtDate(dateStr: string): string {
    if (!dateStr) return "";
    try {
      return new Date(dateStr).toLocaleString("zh-CN");
    } catch (error) {
  console.error("[original-error]", error);
return dateStr;
    }
  }

  async function fetchConfigs(expected?: string) {
    const context = expected === undefined ? await allowConfiguration() : await access.requireAccess(expected);
    if (!context || access.contextKey.value !== context) return;
    if (apiBase === "/api/vision") {
      const status = await get<{ mainModelVision: boolean }>("/api/vision/status");
      if (access.contextKey.value !== context) return;
      visionSuspended.value = status?.mainModelVision === true;
    }
    const rows = (await get<any[]>(`${apiBase}/configs`)) || [];
    if (access.contextKey.value !== context) return;
    collectionContext.value = context;
    configs.value = rows.map(
      (c) => {
        if (transformConfig) c = transformConfig(c);
        return { ...c, isActive: !!c.isActive };
      },
    );
  }

  async function loadProviders() {
    if (!await allowConfiguration()) return;
    try {
      providers.value = (await get<any[]>(`${apiBase}/providers`)) || [];
    } catch (error) {
  console.error("[original-error]", error);
providers.value = [];
    }
    if (apiBase === "/api/model") {
      try {
        localModels.value = (await get<any[]>("/api/model/local-models")) || [];
      } catch (error) {
  console.error("[original-error]", error);
localModels.value = [];
      }
    }
    onProviderChange(form.apiType);
  }

  function onProviderChange(apiType = form.apiType, applyDefaults = true) {
    currentProviderSchema.value =
      providers.value.find((p: any) => p.id === apiType) || null;
    detectedModels.value = [];
    detectError.value = "";
    const provider = currentProviderSchema.value as any;
    if (applyDefaults) form.providerConfig = {};
    if (provider && applyDefaults) {
      if (extraFormFields && "protocol" in extraFormFields) {
        form.protocol = provider.defaultProtocol || "";
      }
      if (provider.defaultBaseUrl) {
        form.baseUrl = provider.defaultBaseUrl;
      }
      if (provider.defaultModel) {
        form.modelName = provider.defaultModel;
      }
      if (provider.runtimeKind === "embedded") {
        form.baseUrl = "";
        form.apiKey = "";
        for (const field of provider.configFields || []) {
          if (field.default !== undefined && field.key !== "resourceUri" && field.key !== "modelResourceUri" && field.key !== "mmprojUri") {
            form.providerConfig[field.key] = field.default;
          }
        }
      }
    }
  }

  async function uploadLocalModel(file: File, name = "") {
    if (!await allowConfiguration(editorContext.value)) throw new Error("模型配置权限已变化");
    const result = await postUpload<any>("/api/model/local-models", file, "file", coreConfigurationRequestConfig(editorContext.value), { name });
    await loadProviders();
    return result;
  }

  async function detectModels() {
    if (!withDetect) return;
    if (!await allowConfiguration(editorContext.value)) return;
    detectError.value = "";
    detectedModels.value = [];
    detectingModels.value = true;
    try {
      const res = await post<any>(`${apiBase}/detect-models`, {
        baseUrl: form.baseUrl,
        apiKey: form.apiKey,
        apiType: form.apiType,
      }, coreConfigurationRequestConfig(editorContext.value));
      detectedModels.value = res?.models || [];
      if (detectedModels.value.length === 0) {
        detectError.value = "未检测到可用模型";
      }
    } catch (err: any) {
      detectError.value =
        err?.message || "检测失败，请检查 Base URL 和 API Key";
    } finally {
      detectingModels.value = false;
    }
  }

  async function showDialog(row: any) {
    if (saving.value) return;
    const context = await allowConfiguration(row ? collectionContext.value : undefined);
    if (!context) return;
    if (await blockIndependentVision()) return;
    editingId.value = row?.id || null;
    showApiKey.value = false;
    let fullConfig: any = null;
    if (row) {
      let cfg = row;
      if (transformConfig) cfg = transformConfig(row);
      form.name = cfg.name || "";
      form.apiType = cfg.apiType || defaultApiType;
      form.baseUrl = cfg.baseUrl || "";
      try {
        fullConfig = await get<any>(`${apiBase}/configs/${row.id}`);
        if (transformConfig) fullConfig = transformConfig(fullConfig);
        form.apiKey = fullConfig?.apiKey || "";
        originalApiKey.value = fullConfig?.apiKey || "";
      } catch (error) {
  console.error("[original-error]", error);
form.apiKey = "";
        originalApiKey.value = "";
      }
      form.modelName = cfg.modelName || "";
      form.temperature = cfg.temperature ?? 0.7;
      form.maxTokens = cfg.maxTokens ?? 4096;
      form.timeoutSeconds = cfg.timeoutSeconds ?? 60;
      form.retryCount = cfg.retryCount ?? 1;
      form.supportsReasoning = cfg.supportsReasoning === true;
      form.defaultReasoningEffort = cfg.defaultReasoningEffort || "high";
      try {
        form.providerConfig = typeof fullConfig?.providerConfig === "string"
          ? JSON.parse(fullConfig.providerConfig || "{}")
          : (fullConfig?.providerConfig || {});
      } catch (error) {
  console.error("[original-error]", error);
form.providerConfig = {};
      }
    } else {
      form.name = "";
      form.apiType = defaultApiType;
      form.baseUrl = defaultBaseUrl;
      form.apiKey = "";
      originalApiKey.value = "";
      form.modelName = defaultModel;
      form.temperature = 0.7;
      form.maxTokens = 4096;
      form.timeoutSeconds = 60;
      form.retryCount = 1;
      form.supportsReasoning = true;
      form.defaultReasoningEffort = "high";
      form.providerConfig = {};
    }
    if (extraFormFields) {
      for (const [key, defaultVal] of Object.entries(extraFormFields)) {
        (form as any)[key] = fullConfig?.[key] ?? row?.[key] ?? defaultVal;
      }
    }
    onProviderChange(form.apiType, !row);
    if (!await allowConfiguration(context)) return;
    editorContext.value = context;
    dialogVisible.value = true;
    setTimeout(() => dialogFormRef.value?.clearValidate(), 0);
  }

  async function saveConfig() {
    if (saving.value || !await allowConfiguration(editorContext.value)) return;
    if (await blockIndependentVision()) return;
    const valid = await dialogFormRef.value?.validate().catch((error) => {
  console.error("[original-error]", error);
  return false;
});
    if (!valid) return;
    if (!await allowConfiguration(editorContext.value)) return;

    if (apiBase === "/api/model" && "budgetRateVersion" in form) {
      if (typeof form.budgetRateVersion !== "string" || form.budgetRateVersion.trim() !== form.budgetRateVersion || new TextEncoder().encode(form.budgetRateVersion).length > 128 ||
        ![form.budgetInputRate, form.budgetOutputRate].every(rate => Number.isSafeInteger(rate) && rate >= 0 && rate <= 100000000)) {
        ElMessage.warning("预算计价版本最多 128 字节，计价上界须为 0–100000000 的整数");
        return;
      }
    }
    saving.value = true;
    try {
      let payload: any = { ...form };
      if (currentProviderSchema.value?.runtimeKind === "embedded") {
        delete payload.baseUrl;
        delete payload.apiKey;
        payload.providerConfig = form.providerConfig;
        if (Number(form.providerConfig?.contextSize) > 0) {
          payload.contextWindow = Number(form.providerConfig.contextSize);
        }
        if (Number(form.maxTokens) > 0) {
          payload.maxOutputTokens = Number(form.maxTokens);
        }
      }
      if (transformPayload) {
        payload = transformPayload(payload);
      }
      if (payloadFields?.length) {
        payload = Object.fromEntries(
          Object.entries(payload).filter(([key]) => payloadFields.includes(key)),
        );
      }
      if (!payload.apiKey || payload.apiKey === originalApiKey.value) {
        delete payload.apiKey;
      }
      if (editingId.value) {
        for (const field of preserveEmptyOnUpdateFields) {
          const value = payload[field];
          if (value === "" || value == null) delete payload[field];
        }
      }
      if (editingId.value) {
        await put(`${apiBase}/configs/${editingId.value}`, payload, coreConfigurationRequestConfig(editorContext.value));
      } else {
        if (defaultIsActive) {
          payload.isActive = defaultIsActive;
        }
        await post(`${apiBase}/configs`, { ...payload }, coreConfigurationRequestConfig(editorContext.value));
      }
      dialogVisible.value = false;
      ElMessage.success(editingId.value ? "保存成功" : "新建成功");
      await fetchConfigs();
    } catch (error) {
  console.error("[original-error]", error);
} finally {
      saving.value = false;
    }
  }

  async function testConfig(id: number) {
    if (testAttempt !== undefined) return;
    const context = collectionContext.value;
    const attempt = Symbol();
    testAttempt = attempt;
    testingId.value = id;
    testResultVisible.value = false;
    testResult.value = null;
    try {
      await access.requireAccess(context);
      if (testAttempt !== attempt) return;
      const visionBlocked = await blockIndependentVision(context);
      if (visionBlocked || testAttempt !== attempt) return;
      const result = await post<any>(`${apiBase}/configs/${id}/test`, {
        configId: id,
      }, coreConfigurationRequestConfig(context));
      if (testAttempt !== attempt) return;
      const outcome = testResultMapper(result);
      testResult.value = outcome.success ? outcome : { ...outcome, failure: { error: result } };
      testResultVisible.value = true;
      try {
        await fetchConfigs(context);
      } catch (error) {
        if (testAttempt === attempt && testResult.value) {
          testResult.value = { ...testResult.value, refreshFailure: { error } };
        }
      }
    } catch (error) {
      if (testAttempt !== attempt) return;
      testResult.value = { success: false, message: "", reply: "", failure: { error } };
      testResultVisible.value = true;
    } finally {
      if (testAttempt === attempt) {
        testAttempt = undefined;
        testingId.value = null;
      }
    }
  }

  async function setActive(id: number) {
    if (!await allowConfiguration(collectionContext.value)) return;
    if (await blockIndependentVision()) return;
    try {
      await post(`${apiBase}/configs/${id}${activatePath}`, undefined, coreConfigurationRequestConfig(collectionContext.value));
      ElMessage.success("已设为默认");
      await fetchConfigs();
      refreshHealth();
    } catch (error) {
  console.error("[original-error]", error);
}
  }

  async function delConfig(id: number) {
    const context = collectionContext.value;
    if (!await allowConfiguration(context)) return;
    if (await blockIndependentVision()) return;
    const cfg = configs.value.find((c) => c.id === id);
    if (cfg?.isActive && configs.value.length <= 1) {
      ElMessage.warning("不能删除唯一的激活配置");
      return;
    }
    await ElMessageBox.confirm(
      "确定删除此配置？如果是当前激活配置，将自动切换到其他配置。",
      "确认删除",
      { type: "warning", confirmButtonText: "删除" },
    );
    try {
      if (!await allowConfiguration(context)) return;
      await del(`${apiBase}/configs/${id}`, coreConfigurationRequestConfig(context));
      ElMessage.success("已删除");
      await fetchConfigs();
    } catch (error) {
  console.error("[original-error]", error);
}
  }

  async function fetchRoutes() {
    if (!withScenario) return;
    const context = await allowConfiguration();
    if (!context) return;
    try {
      const data = await get<any[]>(`${apiBase}/routes`);
      if (access.contextKey.value !== context) return;
      scenarioRoutes.value = Array.isArray(data)
        ? data
        : (data as any)?.data || [];
      for (const r of scenarioRoutes.value) {
        routeAssignments.value[r.scenario] = r.modelConfigId;
      }
    } catch (error) {
  console.error("[original-error]", error);
}
  }

  async function assignRoute(scenario: string, modelConfigId: number | null) {
    if (!withScenario) return;
    if (!await allowConfiguration(collectionContext.value)) return;
    try {
      await put(`${apiBase}/routes`, { routes: [{ scenario, modelConfigId: modelConfigId ?? 0 }] }, coreConfigurationRequestConfig(collectionContext.value));
      ElMessage.success("用途分配已更新");
      await fetchRoutes();
    } catch (error) {
  console.error("[original-error]", error);
await fetchRoutes();
    }
  }


  onMounted(async () => {
    await loadProviders();
    fetchConfigs();
    if (withScenario) fetchRoutes();
  });

  async function blockIndependentVision(expected?: string) {
    if (apiBase !== "/api/vision") return false;
    const wasSuspended = visionSuspended.value;
    const status = await get<{ mainModelVision: boolean }>("/api/vision/status");
    if (expected !== undefined && access.contextKey.value !== expected) return true;
    visionSuspended.value = status?.mainModelVision === true;
    if (wasSuspended !== visionSuspended.value) await fetchConfigs(expected);
    if (!visionSuspended.value) return false;
    await ElMessageBox.alert("主模型已开启视觉模式，如需单独启用视觉模型，请先关闭文本模型的支持识图功能", "主模型已接管视觉识别", { confirmButtonText: "知道了" }).catch((error) => {
  console.error("[original-error]", error);
});
    return true;
  }

  return {
    visionSuspended,
    configs,
    providers,
    localModels,
    currentProviderSchema,
    dialogVisible,
    detectingModels,
    detectedModels,
    detectError,
    editingId,
    saving,
    showApiKey,
    showKeyId,
    originalApiKey,
    testingId,
    testResultVisible,
    testResult,
    dialogFormRef,
    scenarioRoutes,
    routeAssignments,
    form,
    rules,
    showAdvanced,
    showDetect,
    modelPlaceholder,
    providerName,
    capLabel,
    maskKey,
    toggleKey,
    fmtDate,
    fetchConfigs,
    loadProviders,
    onProviderChange,
    uploadLocalModel,
    detectModels,
    showDialog,
    saveConfig,
    testConfig,
    setActive,
    delConfig,
    fetchRoutes,
    assignRoute,
  };
}
