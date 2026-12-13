<template>
  <div class="active-tasks">
    <ExtensionPageHeader
      title="主动任务"
      description="管理系统定时提醒和角色主动消息。"
      parent-title="任务"
      parent-path="/tasks"
    >
      <template #actions>
        <el-radio-group
          v-if="sourceVisible"
          v-model="sourceTarget"
          size="small"
          @change="onSourceChange"
        >
          <el-radio-button value="local">本机</el-radio-button>
          <el-radio-button value="center">统筹中心</el-radio-button>
        </el-radio-group>
        <el-button size="small" @click="loadTasks">刷新</el-button>
        <el-button size="small" type="primary" @click="openCreate">新建任务</el-button>
      </template>
    </ExtensionPageHeader>

    <ExtensionSlot
      slot-id="tasks.page.section"
      :context="{ route: '/tasks' }"
      fallback="none"
      layout="stack"
      surface-role="main"
    />
    <el-alert v-if="error" :title="error" type="error" :closable="false" show-icon />
    <div class="task-grid" v-loading="loading">
      <article v-for="task in tasks" :key="task.id" class="task-card">
        <header>
          <div class="task-heading">
            <strong>{{ taskLabel(task.title) }}</strong>
            <el-tag size="small" effect="plain" :type="task.kind === 'proactive_task' ? 'warning' : 'info'">
              {{ task.kind === "proactive_task" ? "主动消息" : "定时提醒" }}
            </el-tag>
          </div>
          <el-tag size="small" :type="task.paused ? 'warning' : task.enabled === 1 ? 'success' : 'info'">
            {{ task.state === "expired" ? "已到期" : task.paused ? "已暂停" : task.enabled === 1 ? "已启用" : "已停用" }}
          </el-tag>
        </header>
        <p>{{ task.content || "无任务内容" }}</p>
        <dl>
          <div><dt>执行时间</dt><dd>{{ formatDate(task.localRemindAt || task.remindAt) }}</dd></div>
          <div><dt>触发规则</dt><dd>{{ repeatLabel(task) }}</dd></div>
          <div><dt>状态</dt><dd>{{ task.state === "expired" ? "已到期" : task.paused ? "已暂停" : task.enabled === 1 ? "已启用" : "已停用" }}</dd></div>
        </dl>
        <p v-if="unavailableReason(task)" role="status">{{ unavailableReason(task) }}</p>
        <footer>
          <el-button size="small" @click="openHistory(task)">执行历史</el-button>
          <el-button size="small" @click="openEdit(task)">编辑</el-button>
          <el-button size="small" @click="runAction(task, task.paused ? 'resume' : 'pause')">
            {{ task.paused ? "恢复" : "暂停" }}
          </el-button>
          <el-button size="small" type="primary" :disabled="!!unavailableReason(task)" :loading="triggering.has(task.id)" @click="trigger(task)">立即执行</el-button>
          <el-button size="small" type="danger" :loading="deleting.has(task.id)" @click="removeTask(task)">删除</el-button>
        </footer>
      </article>
      <el-empty v-if="!loading && tasks.length === 0" description="暂无任务" />
    </div>

    <el-dialog v-model="createOpen" title="新建主动任务" width="min(620px, 92vw)">
      <pre v-if="createError" class="task-create-error" role="alert">{{ createError }}</pre>
      <el-form label-position="top">
        <el-form-item label="执行内容">
          <el-select v-model="form.kind" style="width: 100%">
            <el-option label="提醒" value="user_reminder" />
            <el-option label="主动消息" value="proactive_task" />
          </el-select>
        </el-form-item>
        <el-form-item label="标题"><el-input v-model="form.title" maxlength="120" /></el-form-item>
        <el-form-item label="内容"><el-input v-model="form.content" type="textarea" :rows="4" maxlength="4000" /></el-form-item>
        <el-form-item label="执行时间"><el-input v-model="form.remindAt" type="datetime-local" /></el-form-item>
        <el-form-item label="触发规则">
          <el-select v-model="form.repeatRule" style="width: 100%">
            <el-option label="不重复" value="none" />
            <el-option label="每天" value="daily" />
            <el-option label="每周" value="weekly" />
            <el-option label="每月" value="monthly" />
            <el-option label="指定星期" value="weekdays" />
            <el-option label="自定义间隔" value="interval" />
            <el-option label="Cron 计划" value="cron" />
          </el-select>
        </el-form-item>
        <el-form-item v-if="form.repeatRule === 'weekdays'" label="星期">
          <el-select v-model="form.weekdays" multiple style="width: 100%">
            <el-option v-for="day in weekdayOptions" :key="day.value" :label="day.label" :value="day.value" />
          </el-select>
        </el-form-item>
        <el-form-item v-if="form.repeatRule === 'interval'" label="重复间隔（秒）">
          <el-input v-model.number="form.intervalSeconds" type="number" min="1" />
        </el-form-item>
        <el-form-item v-if="form.repeatRule === 'cron'" label="Cron 表达式">
          <el-input v-model="form.cron" placeholder="例如 0 9 * * *" />
        </el-form-item>
        <el-form-item label="时区"><el-input v-model="form.timezone" placeholder="IANA 时区，如 Asia/Shanghai" /></el-form-item>
        <el-form-item label="结束时间"><el-input v-model="form.endAt" type="datetime-local" /></el-form-item>
        <el-form-item label="最多执行次数"><el-input v-model.number="form.maxOccurrences" type="number" min="0" /></el-form-item>
        <el-form-item label="系统通知">
          <el-switch v-model="form.systemNotification" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="createOpen = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="createTask">创建</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="editOpen" title="编辑主动任务" width="min(620px, 92vw)">
      <pre v-if="editError" class="task-create-error" role="alert">{{ editError }}</pre>
      <el-form label-position="top">
        <el-form-item label="执行内容">
          <el-select v-model="form.kind" style="width: 100%">
            <el-option label="提醒" value="user_reminder" />
            <el-option label="主动消息" value="proactive_task" />
          </el-select>
        </el-form-item>
        <el-form-item label="标题"><el-input v-model="form.title" maxlength="120" /></el-form-item>
        <el-form-item label="内容"><el-input v-model="form.content" type="textarea" :rows="4" maxlength="4000" /></el-form-item>
        <el-form-item label="执行时间"><el-input v-model="form.remindAt" type="datetime-local" /></el-form-item>
        <el-form-item label="触发规则">
          <el-select v-model="form.repeatRule" style="width: 100%">
            <el-option label="不重复" value="none" />
            <el-option label="每天" value="daily" />
            <el-option label="每周" value="weekly" />
            <el-option label="每月" value="monthly" />
            <el-option label="指定星期" value="weekdays" />
            <el-option label="自定义间隔" value="interval" />
            <el-option label="Cron 计划" value="cron" />
          </el-select>
        </el-form-item>
        <el-form-item v-if="form.repeatRule === 'weekdays'" label="星期">
          <el-select v-model="form.weekdays" multiple style="width: 100%">
            <el-option v-for="day in weekdayOptions" :key="day.value" :label="day.label" :value="day.value" />
          </el-select>
        </el-form-item>
        <el-form-item v-if="form.repeatRule === 'interval'" label="重复间隔（秒）">
          <el-input v-model.number="form.intervalSeconds" type="number" min="1" />
        </el-form-item>
        <el-form-item v-if="form.repeatRule === 'cron'" label="Cron 表达式">
          <el-input v-model="form.cron" placeholder="例如 0 9 * * *" />
        </el-form-item>
        <el-form-item label="时区"><el-input v-model="form.timezone" placeholder="IANA 时区，如 Asia/Shanghai" /></el-form-item>
        <el-form-item label="结束时间"><el-input v-model="form.endAt" type="datetime-local" /></el-form-item>
        <el-form-item label="最多执行次数"><el-input v-model.number="form.maxOccurrences" type="number" min="0" /></el-form-item>
        <el-form-item label="系统通知">
          <el-switch v-model="form.systemNotification" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="editOpen = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="saveTask">保存</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="historyOpen" :title="historyTask ? `${historyTask.title} · 执行历史` : '执行历史'" width="min(680px, 92vw)">
      <div v-loading="historyLoading" class="task-history">
        <pre v-if="historyError" class="task-error" role="alert">{{ historyError }}</pre>
        <el-empty v-else-if="!historyLoading && !history.length" description="暂无执行记录" />
        <article v-for="entry in history" :key="entry.id">
          <strong>{{ formatDate(entry.createdAt) }} · {{ executionState(entry.state) }}</strong>
          <p v-if="entry.reason">{{ entry.reason }}</p>
          <RouterLink
            v-if="entry.result?.messageSaved && entry.result.conversationId && entry.result.ownerId"
            :to="{ path: '/chat', query: { conversationId: conversationReference({ id: entry.result.conversationId, ownerId: entry.result.ownerId }), characterId: historyTask?.characterId } }"
          >打开提醒对话</RouterLink>
          <pre v-if="entry.lastError" class="task-error">{{ entry.lastError }}</pre>
          <div v-for="target in entry.result?.targets" :key="`${target.kind}/${target.id}`">
            {{ target.kind === "notification" ? "系统通知" : target.kind === "conversation" ? "会话消息" : target.kind }} · {{ executionState(target.state) }}
            <p v-if="target.kind === 'notification' && target.error?.includes('UNErrorDomain')">请检查 macOS 通知授权和应用签名。系统通知失败的原始信息如下。</p>
            <pre v-if="target.error" class="task-error">{{ target.error }}</pre>
          </div>
        </article>
      </div>
      <template #footer>
        <el-button :loading="historyLoading" @click="loadHistory">刷新历史</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { onMounted, onUnmounted, reactive, ref, watch } from "vue";
import { ElMessage, ElMessageBox } from "element-plus";
import ExtensionSlot from "@/components/extension/ExtensionSlot.vue";
import ExtensionPageHeader from "@/views/extensions/components/ExtensionPageHeader.vue";
import { apiClient } from "@/composables/useApi";
import { useLocalDeviceName } from "@/composables/useLocalDeviceName";
import { coreOwnershipLabel, deviceOwnershipLabel } from "@/runtime/ownership-label";
import { getDeploymentConfig } from "@/runtime/runtime-adapter";
import {
  taskManagementTarget,
  type RoleManagementTarget,
} from "@/runtime/role-management-target";
import { originalErrorText } from "@/runtime/original-error";
import { conversationReference } from "@/runtime/device-owned-conversation-reference";

interface ReminderTask {
  id: string;
  title: string;
  kind?: string;
  content?: string;
  state?: string;
  paused?: boolean;
  enabled?: number;
  generation?: number;
  characterId?: string;
  remindAt?: string;
  localRemindAt?: string;
  repeatRule?: string;
  recurrence?: { type?: string; weekdays?: number[]; intervalSeconds?: number; cron?: string };
  timezone?: string;
  endAt?: string;
  maxOccurrences?: number;
  systemNotification?: boolean;
}

interface ReminderHistory {
  id: string;
  createdAt: string;
  state: string;
  lastError?: string;
  reason?: string;
  result?: {
    conversationId?: string;
    ownerId?: string;
    messageSaved?: boolean;
    targets?: Array<{ kind: string; id: string; state: string; error?: string }>;
  };
}

const sourceTarget = ref<RoleManagementTarget>("center");
const sourceVisible = ref(false);
const { localDeviceName } = useLocalDeviceName();
const tasks = ref<ReminderTask[]>([]);
const loading = ref(false);
const saving = ref(false);
const error = ref("");
const createOpen = ref(false);
const createError = ref("");
const editOpen = ref(false);
const editError = ref("");
const editingId = ref("");
const editingGeneration = ref(0);
const editingEnabled = ref(1);
const historyOpen = ref(false);
const historyTask = ref<ReminderTask>();
const history = ref<ReminderHistory[]>([]);
const historyLoading = ref(false);
const historyError = ref("");
let historyRequest = 0;
let historyTimer: ReturnType<typeof setTimeout> | undefined;
let followedTrigger = "";
let followUntil = 0;
const triggering = reactive(new Set<string>());
const deleting = reactive(new Set<string>());
let disposed = false;

const repeatLabels: Record<string, string> = {
  none: "不重复",
  daily: "每天",
  weekly: "每周",
  monthly: "每月",
  weekdays: "指定星期",
  interval: "自定义间隔",
  cron: "Cron 计划",
};

const weekdayOptions = [
  { value: 1, label: "周一" },
  { value: 2, label: "周二" },
  { value: 3, label: "周三" },
  { value: 4, label: "周四" },
  { value: 5, label: "周五" },
  { value: 6, label: "周六" },
  { value: 7, label: "周日" },
];

const defaultTimezone = () => Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";

function emptyForm() {
  return {
    kind: "user_reminder",
    title: "",
    content: "",
    remindAt: "",
    repeatRule: "none",
    weekdays: [] as number[],
    intervalSeconds: 3600,
    cron: "0 9 * * *",
    timezone: defaultTimezone(),
    endAt: "",
    maxOccurrences: 0,
    systemNotification: true,
  };
}

const form = reactive(emptyForm());

function taskLabel(title: string) {
  return sourceTarget.value === "center"
    ? coreOwnershipLabel("任务", title)
    : deviceOwnershipLabel(localDeviceName.value, "任务", title);
}

function repeatLabel(task: ReminderTask) {
  const rule = task.repeatRule || task.recurrence?.type || "none";
  return repeatLabels[rule] ?? rule;
}

function toLocalInput(value?: string) {
  if (!value) return "";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return "";
  const pad = (input: number) => String(input).padStart(2, "0");
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

function toIso(value: string) {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? "" : date.toISOString();
}

async function resolveSourceTarget() {
  try {
    const config = await getDeploymentConfig();
    if (config.mode !== "cloud") return;
    sourceVisible.value = true;
    const me = responseData<{
      coordinationAvailable?: boolean;
      policy?: { coordinated?: boolean };
    }>(await apiClient.get("/api/device-mesh/v1/coordination/me"));
    const coordinated =
      me?.coordinationAvailable === true && me?.policy?.coordinated === true;
    sourceTarget.value = coordinated ? "local" : "center";
    taskManagementTarget.value = sourceTarget.value;
  } catch (error) {
    console.error("[original-error]", error, (error as { stack?: string })?.stack);
  }
}

async function onSourceChange(value: string | number | boolean | undefined) {
  const target = (value === "local" ? "local" : "center") as RoleManagementTarget;
  taskManagementTarget.value = target;
  sourceTarget.value = target;
  await loadTasks();
}

function responseData<T>(response: { data?: { data?: T } } | T): T {
  const payload = response as { data?: { data?: T } };
  return (payload.data?.data ?? payload.data ?? response) as T;
}

async function loadTasks() {
  loading.value = true;
  error.value = "";
  try {
    const response = await apiClient.get("/api/reminders");
    tasks.value = responseData<ReminderTask[]>(response) ?? [];
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : "主动任务加载失败";
  } finally {
    loading.value = false;
  }
}

function applyForm(next: ReturnType<typeof emptyForm>) {
  form.kind = next.kind;
  form.title = next.title;
  form.content = next.content;
  form.remindAt = next.remindAt;
  form.repeatRule = next.repeatRule;
  form.weekdays = next.weekdays;
  form.intervalSeconds = next.intervalSeconds;
  form.cron = next.cron;
  form.timezone = next.timezone;
  form.endAt = next.endAt;
  form.maxOccurrences = next.maxOccurrences;
  form.systemNotification = next.systemNotification;
}

function openCreate() {
  if (saving.value) return;
  applyForm(emptyForm());
  createError.value = "";
  createOpen.value = true;
}

function openEdit(task: ReminderTask) {
  if (saving.value) return;
  const recurrence = task.recurrence ?? {};
  applyForm({
    kind: task.kind === "proactive_task" ? "proactive_task" : "user_reminder",
    title: task.title,
    content: task.content ?? "",
    remindAt: toLocalInput(task.localRemindAt || task.remindAt),
    repeatRule: task.repeatRule || recurrence.type || "none",
    weekdays: Array.isArray(recurrence.weekdays) ? [...recurrence.weekdays] : [],
    intervalSeconds: typeof recurrence.intervalSeconds === "number" ? recurrence.intervalSeconds : 3600,
    cron: typeof recurrence.cron === "string" ? recurrence.cron : "0 9 * * *",
    timezone: task.timezone || defaultTimezone(),
    endAt: toLocalInput(task.endAt),
    maxOccurrences: task.maxOccurrences ?? 0,
    systemNotification: task.systemNotification !== false,
  });
  editingId.value = task.id;
  editingGeneration.value = task.generation ?? 0;
  editingEnabled.value = task.enabled ?? 1;
  editError.value = "";
  editOpen.value = true;
}

function buildPayload() {
  const remindAt = toIso(form.remindAt);
  const endAt = form.endAt ? toIso(form.endAt) : "";
  return {
    kind: form.kind,
    title: form.title.trim(),
    content: form.content.trim(),
    remindAt,
    timezone: form.timezone.trim() || defaultTimezone(),
    repeatRule: form.repeatRule,
    recurrence: {
      type: form.repeatRule,
      ...(form.repeatRule === "weekdays"
        ? { weekdays: [...form.weekdays].sort((a, b) => a - b) }
        : {}),
      ...(form.repeatRule === "interval"
        ? { intervalSeconds: Number(form.intervalSeconds) || 0 }
        : {}),
      ...(form.repeatRule === "cron" ? { cron: form.cron.trim() } : {}),
    },
    endAt,
    maxOccurrences: Number(form.maxOccurrences) || 0,
    systemNotification: form.systemNotification,
    requestId: crypto.randomUUID(),
  };
}

async function createTask() {
  if (saving.value) return;
  if (!form.title.trim()) return ElMessage.warning("请输入任务标题");
  if (!form.remindAt) return ElMessage.warning("请选择执行时间");
  if (form.repeatRule === "cron" && !form.cron.trim())
    return ElMessage.warning("请输入 Cron 表达式");
  createError.value = "";
  saving.value = true;
  try {
    await apiClient.post("/api/reminders", {
      ...buildPayload(),
      enabled: true,
    });
    createOpen.value = false;
    ElMessage.success("任务已创建");
    await loadTasks();
  } catch (cause) {
    createError.value = originalErrorText(cause);
  } finally {
    saving.value = false;
  }
}

async function saveTask() {
  if (saving.value) return;
  if (!form.title.trim()) return ElMessage.warning("请输入任务标题");
  if (!form.remindAt) return ElMessage.warning("请选择执行时间");
  if (form.repeatRule === "cron" && !form.cron.trim())
    return ElMessage.warning("请输入 Cron 表达式");
  editError.value = "";
  saving.value = true;
  try {
    await apiClient.put(`/api/reminders/${encodeURIComponent(editingId.value)}`, {
      ...buildPayload(),
      generation: editingGeneration.value,
      enabled: editingEnabled.value,
    });
    editOpen.value = false;
    ElMessage.success("任务已保存");
    await loadTasks();
  } catch (cause) {
    editError.value = originalErrorText(cause);
  } finally {
    saving.value = false;
  }
}

async function removeTask(task: ReminderTask) {
  if (deleting.has(task.id)) return;
  try {
    await ElMessageBox.confirm(
      `确定删除“${task.title}”吗？删除后不可恢复。`,
      "删除任务",
      { type: "warning", confirmButtonText: "删除", cancelButtonText: "取消" },
    );
  } catch {
    return;
  }
  deleting.add(task.id);
  try {
    await apiClient.delete(`/api/reminders/${encodeURIComponent(task.id)}`, {
      data: { generation: task.generation ?? 0 },
    });
    ElMessage.success("任务已删除");
    await loadTasks();
  } catch (cause) {
    ElMessage.error(originalErrorText(cause));
  } finally {
    deleting.delete(task.id);
  }
}

async function runAction(task: ReminderTask, action: string) {
  try {
    await apiClient.post(`/api/reminders/${encodeURIComponent(task.id)}/action`, {
      action,
      generation: task.generation ?? 0,
    });
    ElMessage.success("任务状态已更新");
    await loadTasks();
  } catch (cause) {
    ElMessage.error(cause instanceof Error ? cause.message : "任务操作失败");
  }
}

function unavailableReason(task: ReminderTask) {
  if (task.state === "expired") return "任务已到期，无法立即执行。需要再次提醒时请新建任务。";
  if (task.paused) return "任务已暂停，恢复后可立即执行。";
  if (task.enabled !== 1) return "任务已停用，启用后可立即执行。";
  return "";
}

async function trigger(task: ReminderTask) {
  if (triggering.has(task.id) || unavailableReason(task)) return;
  triggering.add(task.id);
  try {
    const response = await apiClient.post(`/api/reminders/${encodeURIComponent(task.id)}/trigger`, {
      generation: task.generation ?? 0,
    });
    const { triggerId } = responseData<{ triggerId: string }>(response);
    if (disposed) return;
    openHistory(task, triggerId);
    void loadTasks();
  } catch (cause) {
    if (!disposed) {
      stopFollowing();
      historyTask.value = task;
      history.value = [];
      historyLoading.value = false;
      historyOpen.value = true;
      historyError.value = originalErrorText(cause);
    }
  } finally {
    triggering.delete(task.id);
  }
}

function stopFollowing() {
  clearTimeout(historyTimer);
  followedTrigger = "";
  historyRequest++;
}

function openHistory(task: ReminderTask, triggerId = "") {
  stopFollowing();
  followedTrigger = triggerId;
  followUntil = Date.now() + 45_000;
  historyTask.value = task;
  history.value = [];
  historyError.value = "";
  historyLoading.value = false;
  historyOpen.value = true;
  void loadHistory();
}

const pendingStates = new Set(["waiting", "due", "leased", "triggering", "running", "retry_wait", "retry", "queued", "pending", "accepted"]);

async function loadHistory() {
  const task = historyTask.value;
  if (!task || !historyOpen.value) return;
  clearTimeout(historyTimer);
  const request = ++historyRequest;
  historyError.value = "";
  historyLoading.value = !history.value.length;
  try {
    const response = await apiClient.get("/api/reminders/trigger-history", { params: { id: task.id, kind: task.kind } });
    if (request !== historyRequest) return;
    const items = responseData<{ items: ReminderHistory[] }>(response).items;
    const entry = items.find(item => item.id === followedTrigger);
    history.value = entry ? [entry, ...items.filter(item => item !== entry)] : items;
    if (followedTrigger && Date.now() < followUntil &&
        (!entry || pendingStates.has(entry.state) || entry.result?.targets?.some(target => pendingStates.has(target.state)))) {
      historyTimer = setTimeout(loadHistory, 1000);
    }
  } catch (cause) {
    if (request === historyRequest) historyError.value = originalErrorText(cause);
  } finally {
    if (request === historyRequest) historyLoading.value = false;
  }
}

function executionState(state: string) {
  const labels: Record<string, string> = {
    waiting: "待执行", due: "待执行", leased: "执行中", triggering: "执行中", running: "执行中",
    queued: "待投递", pending: "待投递", retry: "等待重试", retry_wait: "等待重试", accepted: "通知渠道已受理",
    completed: "已完成", partial: "部分完成", skipped: "已跳过",
    saved: "已保存", delivered: "已投递", displayed: "已显示", clicked: "已打开",
    cancelled: "已取消", expired: "已过期", blocked: "已阻断", failed: "失败", display_failed: "显示失败", suppressed: "未弹出",
  };
  return labels[state] ?? state;
}

watch(historyOpen, (open) => {
  if (!open) stopFollowing();
});

onUnmounted(() => {
  disposed = true;
  stopFollowing();
});

function formatDate(value?: string) {
  if (!value) return "-";
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
}

onMounted(async () => {
  await resolveSourceTarget();
  await loadTasks();
});
</script>

<style scoped>
.active-tasks { width: min(1180px, 100%); margin: 0 auto; padding: 24px; }
.task-create-error { white-space: pre-wrap; overflow-wrap: anywhere; color: var(--el-color-danger); }
.task-error { margin: 4px 0; white-space: pre-wrap; overflow-wrap: anywhere; color: var(--el-color-danger); }
.task-history { min-height: 48px; max-height: 50vh; overflow-y: auto; }
.task-history article { padding: 8px 0; border-bottom: 1px solid var(--surface-border); }
.task-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(280px, 1fr)); gap: 14px; margin-top: 18px; }
.task-card { display: grid; gap: 14px; padding: 18px; border: 1px solid var(--surface-border); border-radius: var(--ac-radius-md); background: var(--surface-bg); }
.task-card header { display: flex; align-items: center; justify-content: space-between; gap: 12px; }
.task-heading { display: flex; align-items: center; gap: 8px; min-width: 0; }
.task-card p { margin: 0; color: var(--text-secondary); line-height: 1.6; white-space: pre-wrap; }
.task-card dl { display: grid; gap: 8px; margin: 0; }
.task-card dl div { display: flex; justify-content: space-between; gap: 16px; font-size: 12px; }
.task-card dt { color: var(--text-muted); }
.task-card dd { margin: 0; color: var(--text-primary); text-align: right; overflow-wrap: anywhere; }
.task-card footer { display: flex; flex-wrap: wrap; justify-content: flex-end; gap: 8px; }
@media (max-width: 767px) { .active-tasks { padding: 16px; } }
</style>
