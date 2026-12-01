<template>
  <div class="advanced-page" data-amitia-ui="settings.section">
    <div class="head">
      <span v-if="actionPending" role="status">正在处理高级设置操作</span>
      <el-button :loading="loading" :disabled="actionPending" data-amitia-ui="settings.button" @click="refresh">刷新</el-button>
    </div>

    <div v-if="loadErrors.length" role="alert">
      <p>部分高级设置读取失败，请查看原始错误后刷新。</p>
      <details v-for="failure in loadErrors" :key="failure.path"><summary>{{ failure.path }}：查看原始错误</summary><pre class="json">{{ originalErrorText(failure.error) }}</pre></details>
    </div>
    <div v-if="actionError" role="alert">
      <p>高级设置操作失败。若请求可能已生效，请先刷新核对状态。</p>
      <details>
        <summary>{{ actionError.operation }}：查看原始错误</summary>
        <pre class="json">{{ originalErrorText(actionError.error) }}</pre>
      </details>
    </div>
    <el-tabs v-if="loaded" v-model="tab" :inert="actionPending" data-amitia-ui="settings.tab">
      <el-tab-pane label="Space 与设备安全" name="security">
        <el-card shadow="never" data-amitia-ui="settings.card">
          <template #header>访问安全</template>
          <el-form label-width="130px">
            <el-form-item label="要求认证"><el-switch v-model="accessConfig.requireAuth" data-amitia-ui="component.switch" /></el-form-item>
            <el-form-item label="允许 Origin"><el-input v-model="accessConfig.allowedOrigins" data-amitia-ui="component.input" /></el-form-item>
            <el-form-item label="限流"><el-switch v-model="accessConfig.rateLimit" data-amitia-ui="component.switch" /></el-form-item>
            <el-button type="primary" data-amitia-ui="settings.button" @click="saveAccess">保存</el-button>
          </el-form>
        </el-card>
        <el-card shadow="never" data-amitia-ui="settings.card"><template #header>设备身份状态</template><pre class="json">{{ pretty(identityCheck) }}</pre></el-card>
        <el-card shadow="never" data-amitia-ui="settings.card"><template #header>访问状态</template><pre class="json">{{ pretty(accessStatus) }}</pre></el-card>
      </el-tab-pane>

      <el-tab-pane label="审计" name="audit">
        <el-card shadow="never" data-amitia-ui="settings.card">
          <template #header>
            <div class="card-head">
              <span>系统审计</span>
              <div><el-button size="small" data-amitia-ui="settings.button" @click="saveAuditSettings">保存设置</el-button><el-button size="small" type="danger" plain data-amitia-ui="settings.button" @click="clearAudit">清空日志</el-button></div>
            </div>
          </template>
          <el-form inline>
            <el-form-item label="启用"><el-switch v-model="auditSettings.enabled" data-amitia-ui="component.switch" /></el-form-item>
            <el-form-item label="记录动作"><el-switch v-model="auditSettings.logActions" data-amitia-ui="component.switch" /></el-form-item>
            <el-form-item label="保留天数"><el-input-number v-model="auditSettings.retentionDays" :min="1" :max="3650" /></el-form-item>
          </el-form>
          <p>日志总数：{{ auditStats.total ?? 0 }} · 可审计动作：{{ auditActions.join('、') || '—' }}</p>
          <el-table :data="auditLogs"><el-table-column prop="time" label="时间" min-width="170"/><el-table-column prop="ruleId" label="规则" min-width="150"/><el-table-column prop="action" label="动作" min-width="180"/></el-table>
        </el-card>
      </el-tab-pane>

      <el-tab-pane label="运行观测" name="observability">
        <el-card shadow="never">
          <template #header>情绪历史记录</template>
          <el-space wrap>
            <el-switch v-model="mood.enabled" @change="saveMood" />
            <span>记录阈值</span>
            <el-input-number v-model="mood.threshold" :min="0" :max="1" :step="0.05" :precision="2" @change="saveMood" />
            <span class="muted">仅在情绪变化强度达到阈值时写入 Owner 情绪历史</span>
          </el-space>
        </el-card>
        <el-card shadow="never">
          <template #header><div class="card-head"><span>Shadow Mode</span><div><el-button size="small" type="primary" @click="shadowStart">启动</el-button><el-button size="small" @click="shadowAdvance">推进阶段</el-button><el-button size="small" type="danger" plain @click="shadowStop">停止</el-button></div></div></template>
          <pre class="json">{{ pretty(shadowStatus) }}</pre><h4>阈值</h4><pre class="json">{{ pretty(shadowThresholds) }}</pre><h4>回滚</h4><pre class="json">{{ pretty(shadowRollbacks) }}</pre><el-button size="small" @click="shadowLoadSim">运行短负载模拟</el-button>
        </el-card>
        <el-card shadow="never"><template #header>Runtime 模块健康</template><pre class="json">{{ pretty(runtimeModules) }}</pre></el-card>
        <el-card shadow="never"><template #header>Runtime 健康历史</template><pre class="json">{{ pretty(healthHistory) }}</pre></el-card>
        <el-card shadow="never"><template #header><div class="card-head"><span>模型错误</span><el-button size="small" type="danger" plain @click="clearModelErrors">清空</el-button></div></template><pre class="json">{{ pretty(modelErrors) }}</pre></el-card>
        <el-card shadow="never">
          <template #header>日志文件</template>
          <el-table :data="logFiles"><el-table-column prop="name" label="文件" min-width="220"/><el-table-column prop="size" label="大小" width="120"/><el-table-column label="操作" width="100"><template #default="{row}"><el-button link type="primary" @click="openLog(row.name)">查看</el-button></template></el-table-column></el-table>
          <el-dialog v-model="logOpen" data-amitia-ui="settings.dialog" :title="logName" width="70%"><pre class="json log-content">{{ logContent }}</pre></el-dialog>
        </el-card>
        <el-card shadow="never"><template #header><div class="card-head"><span>Usage 分析</span><el-button size="small" type="danger" plain @click="clearUsage">清空统计</el-button></div></template><h4>按天</h4><pre class="json">{{ pretty(usageDaily) }}</pre><h4>按模型</h4><pre class="json">{{ pretty(usageModels) }}</pre><h4>按来源</h4><pre class="json">{{ pretty(usageSources) }}</pre></el-card>
      </el-tab-pane>

    </el-tabs>
  </div>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref, shallowRef } from "vue";
import { ElMessage, ElMessageBox } from "element-plus";
import { apiClient } from "@/composables/useApi";
import { originalErrorText } from "@/runtime/original-error";

const tab = ref("security");
const loading = ref(false);
const loaded = ref(false);
const loadErrors = shallowRef<Array<{ path: string; error: unknown }>>([]);
const actionPending = ref(false);
const actionError = shallowRef<{ operation: string; error: unknown } | null>(null);
const auditActions = ref<string[]>([]);
const auditLogs = ref<any[]>([]);
const auditStats = ref<any>({});
const auditSettings = reactive<any>({ enabled: true, logActions: true, retentionDays: 90 });
const mood = reactive<any>({ enabled: false, threshold: 0.5 });
const runtimeModules = ref<any>({});
const healthHistory = ref<any>({});
const modelErrors = ref<any>({});
const logFiles = ref<any[]>([]);
const usageDaily = ref<any>({});
const usageModels = ref<any>({});
const usageSources = ref<any>({});
const shadowStatus = ref<any>({});
const shadowThresholds = ref<any>({});
const shadowRollbacks = ref<any>({});
const accessConfig = reactive<any>({ requireAuth: true, allowedOrigins: "*", rateLimit: true });
const accessStatus = ref<any>({});
const identityCheck = ref<any>({});
const logOpen = ref(false);
const logName = ref("");
const logContent = ref("");

const pretty = (value: any) => JSON.stringify(value ?? {}, null, 2);
async function loadAll() {
  if (loading.value) return;
  loading.value = true;
  loaded.value = false;
  loadErrors.value = [];
  try {
    const paths = [
      "/api/audit/actions", "/api/audit/logs", "/api/audit/settings", "/api/audit/stats",
      "/api/config/mood-detection", "/api/runtime/modules/health", "/api/runtime/health-history",
      "/api/logs/model-errors", "/api/logs/files", "/api/usage/daily", "/api/usage/models", "/api/usage/sources",
      "/api/shadow/status", "/api/shadow/thresholds", "/api/shadow/rollbacks",
      "/api/security/access-config", "/api/security/access-status", "/api/security/identity-check",
    ];
    const results = await Promise.allSettled(paths.map(async (path) => {
      const response = await apiClient.get(path, path === "/api/audit/logs" ? { params: { limit: 200 } } : undefined);
      return response.data;
    }));
    loadErrors.value = results.flatMap((result, index) => result.status === "rejected" ? [{ path: paths[index], error: result.reason }] : []);
    if (loadErrors.value.length) return;
    const [aa, al, aset, ast, md, rm, hh, me, lf, ud, um, us, shs, sht, shr, ac, acs, identity] = results.map((result) => {
      if (result.status === "rejected") throw result.reason;
      return result.value;
    });
    auditActions.value = Array.isArray(aa) ? aa : [];
    auditLogs.value = Array.isArray(al) ? al : [];
    Object.assign(auditSettings, aset);
    auditStats.value = ast;
    Object.assign(mood, md);
    runtimeModules.value = rm; healthHistory.value = hh; modelErrors.value = me;
    logFiles.value = Array.isArray((lf as any)?.files) ? (lf as any).files : Array.isArray(lf) ? lf : [];
    usageDaily.value = ud; usageModels.value = um; usageSources.value = us;
    shadowStatus.value = shs; shadowThresholds.value = sht; shadowRollbacks.value = shr;
    Object.assign(accessConfig, ac); accessStatus.value = acs; identityCheck.value = identity;
    loaded.value = true;
  } finally { loading.value = false; }
}

function refresh() {
  if (actionPending.value || loading.value) return;
  actionError.value = null;
  return loadAll();
}

async function confirmAction(message: string) {
  try {
    await ElMessageBox.confirm(message, "确认");
    return true;
  } catch (error) {
    if (error === "cancel" || error === "close") return false;
    throw error;
  }
}

async function runAction(
  operation: string,
  request: () => Promise<unknown>,
  options: { confirmation?: string; refresh?: boolean; success?: string } = {},
) {
  if (!loaded.value || actionPending.value) return;
  actionPending.value = true;
  try {
    if (options.confirmation && !(await confirmAction(options.confirmation))) return;
    await request();
    actionError.value = null;
    if (options.success) ElMessage.success(options.success);
    if (options.refresh) await loadAll();
  } catch (error) {
    actionError.value = { operation, error };
  } finally {
    actionPending.value = false;
  }
}

function saveAuditSettings() {
  const path = "/api/audit/settings";
  return runAction(`PUT ${path}`, () => apiClient.put(path, { ...auditSettings }), { success: "审计设置已保存" });
}

function clearAudit() {
  const path = "/api/audit/logs";
  return runAction(`DELETE ${path}`, () => apiClient.delete(path), { confirmation: "确定清空系统审计日志？", refresh: true });
}

function saveMood() {
  const path = "/api/config/mood-detection";
  return runAction(`PUT ${path}`, () => apiClient.put(path, { enabled: mood.enabled, threshold: mood.threshold }), { success: "情绪检测设置已保存" });
}

function clearModelErrors() {
  const path = "/api/logs/model-errors";
  return runAction(`DELETE ${path}`, () => apiClient.delete(path), { confirmation: "确定清空模型错误日志？", refresh: true });
}

function clearUsage() {
  const path = "/api/usage/clear";
  return runAction(`DELETE ${path}`, async () => {
    const scope = usageDaily.value?.scope;
    if (!scope?.coreId) throw new Error("请先重新加载统计范围");
    await apiClient.delete(path, { params: { scope: scope.deviceId ? "device" : "core", expectedCoreId: scope.coreId, expectedDeviceId: scope.deviceId || "" } });
  }, { confirmation: "重置当前范围的统计起点？历史调用和聊天记录将保留。", refresh: true });
}

function openLog(name: string) {
  const path = `/api/logs/files/${encodeURIComponent(name)}`;
  return runAction(`GET ${path}`, async () => {
    const { data } = await apiClient.get(path);
    logName.value = name;
    logContent.value = typeof data === "string" ? data : pretty(data);
    logOpen.value = true;
  });
}

function saveAccess() {
  const path = "/api/security/access-config";
  return runAction(`PUT ${path}`, () => apiClient.put(path, { ...accessConfig }), { success: "访问安全设置已保存", refresh: true });
}

function shadowStart() {
  return runShadowAction("start", { phase: "interaction" }, "Shadow Mode 已启动");
}

function shadowStop() {
  return runShadowAction("stop", {}, "Shadow Mode 已停止");
}

function shadowAdvance() {
  return runShadowAction("phase/advance", {});
}

function shadowLoadSim() {
  return runShadowAction("load-sim", { profile: "burst", durationSeconds: 10, burstRate: 50, sustainedRps: 20 }, "负载模拟完成");
}

function runShadowAction(action: string, payload: Record<string, unknown>, success?: string) {
  const path = `/api/shadow/${action}`;
  return runAction(`POST ${path}`, () => apiClient.post(path, payload), { refresh: true, success });
}

onMounted(loadAll);
</script>

<style scoped>
.advanced-page{display:grid;gap:16px}.head,.card-head{display:flex;justify-content:space-between;align-items:flex-start;gap:12px}.head{justify-content:flex-end}.el-card{margin-bottom:14px}.json{max-height:360px;overflow:auto;background:var(--el-fill-color-light);padding:12px;border-radius:8px;white-space:pre-wrap;word-break:break-word}.log-content{max-height:65vh}.muted{color:var(--el-text-color-secondary);margin-left:10px}
</style>
