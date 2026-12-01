<!--
SPDX-FileCopyrightText: 2026 彭旭
SPDX-License-Identifier: AGPL-3.0-only
-->
<template>
  <div class="asr-config-view">
    <el-alert type="info" :closable="false" show-icon style="margin-bottom: 14px">
      <template #title>语音识别配置与测试任务均通过当前后端执行；API Key 仅保存在当前部署后端。</template>
    </el-alert>

    <div class="toolbar">
      <el-button type="primary" :icon="Plus" :disabled="loading || saving" @click="openCreate">新增 ASR 配置</el-button>
      <el-button :loading="loading" :disabled="saving" @click="loadAll">刷新</el-button>
    </div>

    <details v-if="configFailure && !dialogVisible" role="alert">
      <summary>{{ configFailure.operation }}失败，查看原始错误</summary>
      <pre class="error-detail">{{ originalErrorText(configFailure.error) }}</pre>
    </details>

    <el-table :data="configs" v-loading="loading" border style="width: 100%">
      <el-table-column prop="name" label="名称" min-width="150" />
      <el-table-column prop="apiType" label="Provider" width="130" />
      <el-table-column prop="resourceId" label="模型 / Resource ID" min-width="180" />
      <el-table-column prop="baseUrl" label="Base URL" min-width="220" show-overflow-tooltip />
      <el-table-column label="API Key" width="110">
        <template #default="{ row }">
          <el-tag :type="row.hasApiKey ? 'success' : 'warning'">{{ row.hasApiKey ? '已配置' : '未配置' }}</el-tag>
        </template>
      </el-table-column>
      <el-table-column label="状态" width="100">
        <template #default="{ row }">
          <el-tag :type="isActive(row) ? 'success' : 'info'">{{ isActive(row) ? '启用' : '未启用' }}</el-tag>
        </template>
      </el-table-column>
      <el-table-column label="操作" width="330" fixed="right">
        <template #default="{ row }">
          <el-button size="small" :disabled="saving" @click="openEdit(row)">编辑</el-button>
          <el-button size="small" :loading="testingId === String(row.id)" :disabled="!!testingId || saving" @click="testConfig(row)">检查配置</el-button>
          <el-button v-if="!isActive(row)" size="small" type="primary" plain :disabled="saving" @click="activate(row)">启用</el-button>
          <el-button size="small" type="danger" plain :disabled="saving" @click="remove(row)">删除</el-button>
        </template>
      </el-table-column>
    </el-table>

    <el-card class="recognition-card" shadow="never">
      <template #header><strong>音频识别测试</strong></template>
      <el-form label-width="100px">
        <el-form-item label="音频文件">
          <input ref="audioInput" type="file" accept="audio/*,.pcm" @change="onAudioSelected" />
          <span v-if="audioFile" class="file-name">{{ audioFile.name }}</span>
        </el-form-item>
        <el-form-item label="语言">
          <el-select v-model="language" style="width: 220px">
            <el-option label="自动识别" value="" />
            <el-option label="中文普通话" value="zh-CN" />
            <el-option label="英语" value="en-US" />
            <el-option label="日语" value="ja-JP" />
            <el-option label="韩语" value="ko-KR" />
          </el-select>
        </el-form-item>
        <el-form-item>
          <el-button type="primary" :loading="recognizing" :disabled="!audioFile || recognizing" @click="recognize">上传并识别</el-button>
        </el-form-item>
      </el-form>
      <el-descriptions v-if="taskId" :column="2" border style="margin-top: 12px">
        <el-descriptions-item label="任务 ID">{{ taskId }}</el-descriptions-item>
        <el-descriptions-item label="状态">{{ taskStatus || 'processing' }}</el-descriptions-item>
      </el-descriptions>
      <el-input v-if="resultText" v-model="resultText" type="textarea" :rows="6" readonly style="margin-top: 12px" />
      <details v-if="recognitionFailure" role="alert">
        <summary>{{ recognitionFailure.operation }}失败，查看原始错误</summary>
        <pre class="error-detail">{{ originalErrorText(recognitionFailure.error) }}</pre>
      </details>
    </el-card>

    <el-dialog v-model="dialogVisible" :title="editingId ? '编辑 ASR 配置' : '新增 ASR 配置'" width="560px" :close-on-click-modal="!saving" :close-on-press-escape="!saving" :show-close="!saving">
      <el-form label-width="120px" :disabled="saving">
        <el-form-item label="名称" required><el-input v-model="form.name" /></el-form-item>
        <el-form-item label="Provider" required>
          <el-select v-model="form.apiType" style="width: 100%" @change="applyProviderDefaults">
            <el-option v-for="p in providers" :key="p.id" :label="p.name" :value="p.id" />
          </el-select>
        </el-form-item>
        <el-form-item label="API Key" :required="!editingId">
          <el-input v-model="form.apiKey" type="password" show-password :placeholder="editingId ? '留空则保持现有 API Key' : '请输入 API Key'" />
        </el-form-item>
        <el-form-item label="Base URL"><el-input v-model="form.baseUrl" /></el-form-item>
        <el-form-item label="Resource ID"><el-input v-model="form.resourceId" /></el-form-item>
        <el-form-item label="保存并启用"><el-switch v-model="form.activateAfterSave" /></el-form-item>
      </el-form>
      <details v-if="configFailure" role="alert">
        <summary>{{ configFailure.operation }}失败，查看原始错误</summary>
        <pre class="error-detail">{{ originalErrorText(configFailure.error) }}</pre>
      </details>
      <template #footer>
        <el-button :disabled="saving" @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="save">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, reactive, ref, shallowRef } from "vue";
import { ElMessage, ElMessageBox } from "element-plus";
import { Plus } from "@element-plus/icons-vue";
import { apiClient, useApi } from "@/composables/useApi";
import { coreConfigurationRequestConfig, useCoreConfigurationAccess } from "@/composables/useCoreConfigurationAccess";
import { originalErrorText } from "@/runtime/original-error";

type AsrProvider = { id: string; name: string; defaultBaseUrl?: string; defaultModel?: string };
type AsrConfig = { id: number | string; name: string; apiType: string; baseUrl?: string; resourceId?: string; isActive?: number | boolean; hasApiKey?: boolean };
type OperationFailure = { operation: string; error: unknown };

const { get, post, put, del } = useApi();
const access = useCoreConfigurationAccess();
const configs = ref<AsrConfig[]>([]);
const providers = ref<AsrProvider[]>([]);
const loading = ref(false);
const testingId = ref("");
const configFailure = shallowRef<OperationFailure | null>(null);
const dialogVisible = ref(false);
const editingId = ref<number | string | null>(null);
const saving = ref(false);
const audioInput = ref<HTMLInputElement | null>(null);
const audioFile = ref<File | null>(null);
const language = ref("");
const recognizing = ref(false);
const taskId = ref("");
const taskStatus = ref("");
const resultText = ref("");
const recognitionFailure = shallowRef<OperationFailure | null>(null);
let pollTimer: number | null = null;
let collectionContext = "";
let editorContext = "";
let scopeRevision = 0;

const form = reactive({
  name: "",
  apiType: "volcengine",
  apiKey: "",
  baseUrl: "https://openspeech.bytedance.com",
  resourceId: "volc.seedasr.auc",
  activateAfterSave: true,
});

function isActive(row: AsrConfig) {
  return row.isActive === 1 || row.isActive === true;
}

async function loadAll() {
  if (loading.value) return;
  const revision = scopeRevision;
  loading.value = true;
  configFailure.value = null;
  try {
    const context = await access.requireAccess();
    if (revision !== scopeRevision) return;
    const requestConfig = coreConfigurationRequestConfig(context);
    const [configData, providerData] = await Promise.all([
      get<AsrConfig[]>("/api/asr/configs", undefined, requestConfig),
      get<AsrProvider[]>("/api/asr/providers", undefined, requestConfig),
    ]);
    if (revision !== scopeRevision) return;
    collectionContext = context;
    configs.value = Array.isArray(configData) ? configData : [];
    providers.value = Array.isArray(providerData) ? providerData : [];
  } catch (error) {
    if (revision === scopeRevision) configFailure.value = { operation: "读取 ASR 配置", error };
  } finally {
    if (revision === scopeRevision) loading.value = false;
  }
}

function resetForm() {
  Object.assign(form, {
    name: "",
    apiType: providers.value[0]?.id || "volcengine",
    apiKey: "",
    baseUrl: providers.value[0]?.defaultBaseUrl || "https://openspeech.bytedance.com",
    resourceId: providers.value[0]?.defaultModel || "volc.seedasr.auc",
    activateAfterSave: true,
  });
}

function openCreate() {
  configFailure.value = null;
  editorContext = collectionContext;
  editingId.value = null;
  resetForm();
  dialogVisible.value = true;
}

function openEdit(row: AsrConfig) {
  configFailure.value = null;
  editorContext = collectionContext;
  editingId.value = row.id;
  Object.assign(form, {
    name: row.name || "",
    apiType: row.apiType || "volcengine",
    apiKey: "",
    baseUrl: row.baseUrl || "",
    resourceId: row.resourceId || "",
    activateAfterSave: isActive(row),
  });
  dialogVisible.value = true;
}

function applyProviderDefaults(id: string) {
  const p = providers.value.find((item) => item.id === id);
  if (!p) return;
  form.baseUrl = p.defaultBaseUrl || form.baseUrl;
  form.resourceId = p.defaultModel || form.resourceId;
}

function save() {
  if (!form.name.trim() || !form.apiType.trim()) {
    ElMessage.warning("请填写名称和 Provider");
    return;
  }
  const id = editingId.value;
  const payload = {
    name: form.name.trim(),
    apiType: form.apiType,
    baseUrl: form.baseUrl.trim(),
    resourceId: form.resourceId.trim(),
    isActive: form.activateAfterSave ? 1 : 0,
    ...(form.apiKey.trim() ? { apiKey: form.apiKey.trim() } : {}),
  };
  return writeConfiguration(editorContext, "保存 ASR 配置", "ASR 配置已保存", (requestConfig) =>
    id == null ? post("/api/asr/configs", payload, requestConfig) : put(`/api/asr/configs/${id}`, payload, requestConfig),
  );
}

function activate(row: AsrConfig) {
  return writeConfiguration(collectionContext, "启用 ASR 配置", "ASR 配置已启用", (requestConfig) =>
    post(`/api/asr/configs/${row.id}/activate`, undefined, requestConfig),
  );
}

async function testConfig(row: AsrConfig) {
  if (testingId.value) return;
  const revision = scopeRevision;
  const context = collectionContext;
  testingId.value = String(row.id);
  configFailure.value = null;
  try {
    await access.requireAccess(context);
    if (revision !== scopeRevision) return;
    await post(`/api/asr/configs/${row.id}/test`, undefined, coreConfigurationRequestConfig(context));
    if (revision === scopeRevision) ElMessage.success("ASR 配置检查通过");
  } catch (error) {
    if (revision === scopeRevision) configFailure.value = { operation: "检查 ASR 配置", error };
  } finally {
    if (revision === scopeRevision) testingId.value = "";
  }
}

function remove(row: AsrConfig) {
  return writeConfiguration(collectionContext, "删除 ASR 配置", "ASR 配置已删除", (requestConfig) =>
    del(`/api/asr/configs/${row.id}`, requestConfig), `确定删除 ASR 配置“${row.name}”吗？`,
  );
}

async function confirmRemoval(message: string) {
  try {
    await ElMessageBox.confirm(message, "删除配置", { type: "warning" });
    return true;
  } catch (error) {
    if (error === "cancel" || error === "close") return false;
    throw error;
  }
}

async function writeConfiguration(
  context: string,
  operation: string,
  success: string,
  request: (config: ReturnType<typeof coreConfigurationRequestConfig>) => Promise<unknown>,
  confirmation?: string,
) {
  if (saving.value || loading.value) return;
  const revision = scopeRevision;
  saving.value = true;
  try {
    if (confirmation && !(await confirmRemoval(confirmation))) return;
    if (revision !== scopeRevision) return;
    configFailure.value = null;
    await access.requireAccess(context);
    if (revision !== scopeRevision) return;
    await request(coreConfigurationRequestConfig(context));
    if (revision !== scopeRevision) return;
    dialogVisible.value = false;
    form.apiKey = "";
    ElMessage.success(success);
    await loadAll();
  } catch (error) {
    if (revision === scopeRevision) configFailure.value = { operation, error };
  } finally {
    if (revision === scopeRevision) saving.value = false;
  }
}

function onAudioSelected(event: Event) {
  const target = event.target as HTMLInputElement;
  audioFile.value = target.files?.[0] || null;
}

async function recognize() {
  const audio = audioFile.value;
  if (!audio || recognizing.value) return;
  const selectedLanguage = language.value;
  const revision = scopeRevision;
  recognizing.value = true;
  taskId.value = "";
  taskStatus.value = "";
  resultText.value = "";
  recognitionFailure.value = null;
  let operation = "确认识别权限";
  try {
    const context = await access.requireAccess();
    if (revision !== scopeRevision) return;
    const requestConfig = coreConfigurationRequestConfig(context);
    const multipartConfig = { headers: { ...requestConfig.headers, "Content-Type": "multipart/form-data" } };

    operation = "上传音频";
    const uploadForm = new FormData();
    uploadForm.append("audio", audio);
    const upload = await apiClient.post("/api/asr/upload", uploadForm, multipartConfig);
    if (revision !== scopeRevision) return;
    const audioUrl = upload.data?.url;
    if (typeof audioUrl !== "string" || !audioUrl) throw new Error("后端未返回音频地址", { cause: upload.data });

    operation = "提交识别任务";
    await access.requireAccess(context);
    if (revision !== scopeRevision) return;
    const submitForm = new FormData();
    submitForm.append("audioUrl", audioUrl);
    if (selectedLanguage) submitForm.append("language", selectedLanguage);
    const submit = await apiClient.post("/api/asr/submit", submitForm, multipartConfig);
    if (revision !== scopeRevision) return;
    const submittedTaskId = submit.data?.taskId;
    if (typeof submittedTaskId !== "string" || !submittedTaskId) throw new Error("后端未返回 ASR 任务 ID", { cause: submit.data });
    taskId.value = submittedTaskId;
    taskStatus.value = "processing";
    await pollResult(revision, context);
  } catch (error) {
    if (revision === scopeRevision) {
      recognitionFailure.value = { operation, error };
      recognizing.value = false;
    }
  }
}

async function pollResult(revision: number, context: string) {
  if (revision !== scopeRevision) return;
  try {
    await access.requireAccess(context);
    if (revision !== scopeRevision) return;
    const data = await get<{ status: string; result?: string }>("/api/asr/query", { taskId: taskId.value }, coreConfigurationRequestConfig(context));
    if (revision !== scopeRevision) return;
    if (typeof data?.status !== "string" || !data.status) throw new Error("后端未返回识别任务状态", { cause: data });
    taskStatus.value = data.status;
    if (typeof data.result === "string") resultText.value = data.result;
    const status = data.status.toLowerCase();
    if (status === "success" || status === "completed") {
      recognizing.value = false;
      ElMessage.success("ASR 识别完成");
      return;
    }
    if (status === "failed" || status === "error") {
      recognitionFailure.value = { operation: "识别任务", error: data };
      recognizing.value = false;
      return;
    }
    pollTimer = window.setTimeout(() => {
      pollTimer = null;
      void pollResult(revision, context);
    }, 2000);
  } catch (error) {
    if (revision === scopeRevision) {
      recognitionFailure.value = { operation: "查询识别结果", error };
      recognizing.value = false;
    }
  }
}

function stopPolling() {
  if (pollTimer != null) {
    window.clearTimeout(pollTimer);
    pollTimer = null;
  }
}

function onScopeChange() {
  scopeRevision++;
  stopPolling();
  collectionContext = "";
  editorContext = "";
  configs.value = [];
  providers.value = [];
  loading.value = false;
  saving.value = false;
  testingId.value = "";
  recognizing.value = false;
  taskId.value = "";
  taskStatus.value = "";
  resultText.value = "";
  recognitionFailure.value = null;
  dialogVisible.value = false;
  form.apiKey = "";
  void loadAll();
}

onMounted(() => {
  window.addEventListener("amitia:runtime-connection-changed", onScopeChange);
  window.addEventListener("amitia:execution-scope-changed", onScopeChange);
  void loadAll();
});
onBeforeUnmount(() => {
  scopeRevision++;
  stopPolling();
  window.removeEventListener("amitia:runtime-connection-changed", onScopeChange);
  window.removeEventListener("amitia:execution-scope-changed", onScopeChange);
});
</script>

<style scoped>
.asr-config-view { padding-bottom: 24px; }
.toolbar { display: flex; gap: 8px; margin-bottom: 14px; }
.recognition-card { margin-top: 18px; }
.file-name { margin-left: 10px; color: var(--el-text-color-secondary); font-size: 13px; }
.error-detail { max-height: 240px; overflow: auto; white-space: pre-wrap; overflow-wrap: anywhere; user-select: text; }
</style>
