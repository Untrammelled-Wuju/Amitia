<template>
  <section v-if="visible" class="rsi-task-tray" data-amitia-ui="chat.rsi.tray">
    <header class="rsi-tray-head">
      <strong>进化任务</strong>
      <span class="rsi-tray-hint">普通聊天发起的真实任务；状态来自服务端，刷新页面后仍可恢复。</span>
      <button type="button" :disabled="busy" @click="load(true)">{{ busy ? "刷新中" : "刷新" }}</button>
    </header>

    <p v-if="loadError" class="rsi-tray-error" role="alert">{{ loadError }}</p>

    <div v-if="approvals.length" class="rsi-tray-approvals">
      <article v-for="approval in approvals" :key="approval.id" class="rsi-tray-approval">
        <div>
          <strong>待审批：{{ approval.action }}</strong>
          <span>{{ approval.summary || approval.target || "高风险操作" }}</span>
          <small>审批 {{ approval.id }}</small>
        </div>
        <div class="rsi-tray-approval-actions">
          <button type="button" :disabled="busy" @click="resolve(approval, true)">批准</button>
          <button type="button" :disabled="busy" @click="resolve(approval, false)">拒绝</button>
        </div>
      </article>
    </div>

    <p v-if="!busy && !loadError && !tasks.length && !approvals.length" class="rsi-tray-empty">当前没有进行中的进化任务。</p>

    <RsiEvolutionTaskCard
      v-for="task in tasks"
      :key="task.id"
      :campaign="task.campaign"
      @changed="(campaign) => replaceCampaign(campaign)"
      @updated="(campaign) => applyUpdate(campaign, task.id)"
      @missing="removeTask(task.id)"
      @error="(raw) => { loadError = raw; }"
      @focus-approvals="expandApprovals"
      @inspect="(model) => focusInspect(model)"
    />

    <p v-if="inspected" class="rsi-tray-inspect">
      <strong>任务详情 {{ inspected.goalId }}<template v-if="inspected.campaignId"> / {{ inspected.campaignId }}</template></strong>
      <span>真实状态 {{ inspected.rawStatus }} · {{ inspected.phase.label }}</span>
      <span v-if="inspected.lastError">原始错误：{{ inspected.lastError }}</span>
    </p>
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import { ElMessage } from "element-plus";
import {
  extractRawError,
  fetchRSICampaigns,
  fetchRSIStatus,
  resolveRSIApproval,
  type RSIApprovalRecord,
  type RSICampaignRecord,
} from "@/views/kernel/rsi-api";
import { presentRSIPhase } from "@/views/kernel/rsi-status-phase";
import { buildRSITaskCardModel, type RSITaskCardModel } from "@/views/kernel/rsi-task-model";
import RsiEvolutionTaskCard from "./RsiEvolutionTaskCard.vue";

const emit = defineEmits<{ changed: [] }>();

const busy = ref(false);
const loadError = ref("");
const campaigns = ref<RSICampaignRecord[]>([]);
const approvals = ref<RSIApprovalRecord[]>([]);
const inspected = ref<RSITaskCardModel | null>(null);
let timer: number | undefined;

const HIDDEN_STATUSES = new Set(["verified", "completed", "promoted", "cancelled"]);

const tasks = computed(() => campaigns.value
  .filter((campaign) => !HIDDEN_STATUSES.has(presentRSIPhase(campaign.status).status))
  .map((campaign) => ({ id: campaign.id, campaign, model: buildRSITaskCardModel({ campaign }) }))
  .filter((item): item is { id: string; campaign: RSICampaignRecord; model: RSITaskCardModel } => !!item.model)
  .sort((left, right) => String(right.campaign.updatedAt || "").localeCompare(String(left.campaign.updatedAt || "")))
  .slice(0, 12));

const visible = computed(() => tasks.value.length > 0 || approvals.value.length > 0 || !!loadError.value);

function expandApprovals() {
  if (!approvals.value.length) load(true);
}

function handleFocusApprovals() {
  void load(true);
}

function focusInspect(model: RSITaskCardModel) {
  inspected.value = model;
}

function applyUpdate(campaign: RSICampaignRecord | null, id: string) {
  if (campaign) replaceCampaign(campaign);
  else removeTask(id);
}

function replaceCampaign(next: RSICampaignRecord) {
  const index = campaigns.value.findIndex((item) => item.id === next.id);
  if (index >= 0) campaigns.value[index] = next;
  else campaigns.value.push(next);
  emit("changed");
}

function removeTask(id: string) {
  campaigns.value = campaigns.value.filter((item) => item.id !== id);
}

async function resolve(approval: RSIApprovalRecord, approved: boolean) {
  busy.value = true;
  loadError.value = "";
  try {
    await resolveRSIApproval(approval.id, approved);
    approvals.value = approvals.value.filter((item) => item.id !== approval.id);
    ElMessage({ type: approved ? "success" : "info", message: `审批 ${approval.id} 已${approved ? "批准" : "拒绝"}` });
    await load();
  } catch (cause) {
    loadError.value = extractRawError(cause);
  } finally {
    busy.value = false;
  }
}

async function load(force = false) {
  if (busy.value && !force) return;
  busy.value = true;
  loadError.value = "";
  try {
    const [status, campaignPage] = await Promise.all([
      fetchRSIStatus(),
      fetchRSICampaigns(100, 0),
    ]);
    approvals.value = Array.isArray(status.pendingApprovals) ? status.pendingApprovals : [];
    campaigns.value = Array.isArray(campaignPage.campaigns) ? campaignPage.campaigns : [];
  } catch (cause) {
    loadError.value = extractRawError(cause);
  } finally {
    busy.value = false;
  }
}

function scheduleLoad() {
  if (timer !== undefined) window.clearInterval(timer);
  timer = window.setInterval(() => {
    if (!document.hidden) void load();
  }, 15000);
}

onMounted(() => {
  window.addEventListener("amitia:rsi-focus-approvals", handleFocusApprovals);
  void load(true);
  scheduleLoad();
});

onBeforeUnmount(() => {
  window.removeEventListener("amitia:rsi-focus-approvals", handleFocusApprovals);
  if (timer !== undefined) window.clearInterval(timer);
  timer = undefined;
});
</script>

<style scoped>
.rsi-task-tray {
  width: min(760px, calc(100% - 32px));
  margin: 0 auto 8px;
  border: 1px solid var(--surface-border);
  border-radius: 10px;
  background: var(--bg-surface, var(--chat-surface-bg));
  padding: 8px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.rsi-tray-head {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 12px;
}

.rsi-tray-hint {
  flex: 1;
  color: var(--text-secondary);
  font-size: 10.5px;
}

.rsi-tray-head button, .rsi-tray-approval-actions button {
  border: 1px solid var(--surface-border);
  border-radius: 7px;
  background: transparent;
  color: inherit;
  padding: 4px 10px;
  cursor: pointer;
  font: inherit;
  font-size: 11px;
}

.rsi-tray-error {
  color: var(--el-color-danger);
  font-size: 11px;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

.rsi-tray-approvals {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.rsi-tray-approval {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  border: 1px dashed var(--surface-border);
  border-radius: 8px;
  padding: 7px 9px;
}

.rsi-tray-approval > div:first-child {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
  font-size: 11px;
}

.rsi-tray-approval span,
.rsi-tray-approval small {
  color: var(--text-secondary);
  font-size: 10.5px;
}

.rsi-tray-approval-actions {
  display: flex;
  gap: 6px;
  flex: 0 0 auto;
}

.rsi-tray-empty,
.rsi-tray-inspect {
  color: var(--text-secondary);
  font-size: 11px;
}

.rsi-task-card {
  max-width: none;
  margin: 0;
}
</style>
