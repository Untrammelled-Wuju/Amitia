<template>
  <section v-if="model" class="rsi-task-card" :class="[`is-${model.phase.status}`, { 'is-verified': model.verified }]" :data-amitia-ui="'chat.rsi.task.' + model.phase.status">
    <header class="rsi-task-head">
      <span class="rsi-task-title">{{ model.objective || model.goalId }}</span>
      <span class="rsi-task-status" :class="`tag-${model.phase.tagType}`">{{ model.phase.label }}</span>
      <span v-if="model.verified" class="rsi-task-verified">已核验</span>
      <button v-if="model.campaignId" type="button" class="rsi-task-icon" :disabled="busy" :title="'刷新任务状态'" @click="refresh">刷新</button>
    </header>

    <div class="rsi-task-meta">
      <span>目标 {{ model.goalId }}<template v-if="model.targetKind"> · {{ model.targetKind }}</template></span>
      <span v-if="model.campaignId">任务 {{ model.campaignId }}</span>
      <span>尝试 {{ model.attempt }} / {{ model.maxAttempts || "—" }}</span>
    </div>

    <div class="rsi-task-progress" role="progressbar" :aria-valuenow="model.progress" aria-valuemin="0" aria-valuemax="100">
      <span class="rsi-task-progress-track"><i :style="{ width: `${progressPercent}%` }"></i></span>
      <span>阶段进度（粗粒度）{{ model.progress }}%</span>
    </div>

    <p v-if="model.pendingApproval" class="rsi-task-notice" role="status">任务正在等待审批；批准或拒绝后才会继续。</p>

    <div v-if="model.unknown" class="rsi-task-unknown">
      <strong>待核实：{{ describeUnknownVerdict(model.unknown.verdict) }}</strong>
      <span v-if="model.unknown.reason">{{ model.unknown.reason }}</span>
      <span v-if="model.unknown.allowedActions.length">允许动作：{{ model.unknown.allowedActions.join("、") }}</span>
      <span v-if="model.unknown.checkedAt">核实时间 {{ formatTime(model.unknown.checkedAt) }}</span>
    </div>

    <div v-if="model.lastError || actionError" class="rsi-task-error" role="alert">
      <button type="button" class="rsi-task-error-toggle" :aria-expanded="errorExpanded" @click="errorExpanded = !errorExpanded">
        {{ errorExpanded ? "收起原始错误" : "查看原始错误" }}
      </button>
      <pre v-if="errorExpanded" class="rsi-task-error-text">{{ actionError || model.lastError }}</pre>
    </div>

    <p v-if="model.retryDisabledReason" class="rsi-task-retry-note">{{ model.retryDisabledReason }}</p>

    <footer class="rsi-task-actions">
      <button
        v-if="model.retryMode !== 'none'"
        type="button"
        class="rsi-task-action rsi-task-action--retry"
        :disabled="busy"
        @click="control('retry')"
      >{{ model.retryMode === "reconcile" ? "核实并重试" : "重试" }}</button>
      <button
        v-if="model.pendingApproval"
        type="button"
        class="rsi-task-action"
        :disabled="busy"
        @click="$emit('focus-approvals', model)"
      >前往审批</button>
      <button
        v-if="model.canCancel"
        type="button"
        class="rsi-task-action rsi-task-action--danger"
        :disabled="busy"
        @click="control('cancel')"
      >取消任务</button>
      <button type="button" class="rsi-task-action" :disabled="busy" @click="$emit('inspect', model)">查看详情</button>
    </footer>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import { ElMessage } from "element-plus";
import {
  controlRSICampaign,
  extractRawError,
  fetchRSICampaigns,
  type RSICampaignRecord,
  type RSIEvolutionReceipt,
} from "@/views/kernel/rsi-api";
import { campaignControlDecision } from "@/views/kernel/rsi-status-phase";
import { buildRSITaskCardModel, describeUnknownVerdict, type RSITaskCardModel } from "@/views/kernel/rsi-task-model";

const props = defineProps<{
  receipt?: RSIEvolutionReceipt | null;
  campaign?: RSICampaignRecord | null;
}>();

const emit = defineEmits<{
  changed: [campaign: RSICampaignRecord];
  updated: [campaign: RSICampaignRecord | null];
  missing: [];
  inspect: [model: RSITaskCardModel];
  "focus-approvals": [model: RSITaskCardModel];
  error: [rawError: string];
}>();

const busy = ref(false);
const actionError = ref("");
const errorExpanded = ref(false);

const model = computed<RSITaskCardModel | null>(() => buildRSITaskCardModel({
  receipt: props.receipt ?? null,
  campaign: props.campaign ?? null,
}));

const progressPercent = computed(() => Math.max(0, Math.min(100, model.value?.progress ?? 0)));

function formatTime(value: string): string {
  const time = Date.parse(value);
  return Number.isFinite(time) ? new Date(time).toLocaleString() : value;
}

async function refresh() {
  if (!model.value?.campaignId) return;
  busy.value = true;
  try {
    const result = await fetchRSICampaigns(100, 0);
    const found = (result.campaigns || []).find((item) => item.id === model.value?.campaignId) || null;
    emit("updated", found);
    if (!found) emit("missing");
  } catch (cause) {
    const raw = extractRawError(cause);
    actionError.value = raw;
    emit("error", raw);
  } finally {
    busy.value = false;
  }
}

async function control(action: "cancel" | "retry") {
  if (!model.value?.campaignId) return;
  busy.value = true;
  actionError.value = "";
  try {
    const result = await controlRSICampaign(model.value.campaignId, action);
    const decision = campaignControlDecision(action, result.campaign.status);
    if (!decision.silent && decision.notice) {
      ElMessage({ type: decision.notice.type, message: decision.notice.message });
    }
    emit("changed", result.campaign);
  } catch (cause) {
    const raw = extractRawError(cause);
    actionError.value = raw;
    emit("error", raw);
  } finally {
    busy.value = false;
  }
}

onMounted(() => {
  if (model.value?.campaignId && !props.campaign) void refresh();
});
</script>

<style scoped>
.rsi-task-card {
  width: 100%;
  max-width: 700px;
  margin: 10px 0 12px;
  overflow: hidden;
  border: 1px solid var(--amrp-line);
  border-radius: 10px;
  background: var(--amrp-surface);
  font-size: 12px;
}

.rsi-task-head {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 10px;
  border-bottom: 1px solid var(--amrp-line);
  background: var(--amrp-soft);
}

.rsi-task-title {
  min-width: 0;
  flex: 1;
  overflow: hidden;
  font-weight: 680;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.rsi-task-status {
  flex: 0 0 auto;
  border-radius: 6px;
  padding: 2px 7px;
  font-size: 10.5px;
}

.rsi-task-status.tag-success { color: var(--amrp-good); background: color-mix(in srgb, var(--amrp-good) 14%, transparent); }
.rsi-task-status.tag-warning { color: var(--amrp-warn, #b8860b); background: color-mix(in srgb, var(--amrp-warn, #b8860b) 16%, transparent); }
.rsi-task-status.tag-danger { color: var(--amrp-danger); background: color-mix(in srgb, var(--amrp-danger) 14%, transparent); }
.rsi-task-status.tag-info { color: var(--amrp-muted); background: var(--amrp-soft); }
.rsi-task-status.tag-primary { color: var(--amrp-accent); background: var(--amrp-accent-soft); }

.rsi-task-verified {
  flex: 0 0 auto;
  color: var(--amrp-good);
  font-size: 10.5px;
}

.rsi-task-icon,
.rsi-task-action,
.rsi-task-error-toggle {
  border: 0;
  border-radius: 6px;
  background: var(--amrp-control);
  color: var(--amrp-text);
  font: inherit;
  font-size: 10.5px;
  cursor: pointer;
}

.rsi-task-icon { padding: 3px 7px; }

.rsi-task-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 12px;
  padding: 8px 10px 0;
  color: var(--amrp-muted);
  font-size: 10.5px;
}

.rsi-task-progress {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 10px 0;
  color: var(--amrp-muted);
  font-size: 10px;
}

.rsi-task-progress-track {
  flex: 1;
  display: block;
  height: 4px;
  overflow: hidden;
  border-radius: 99px;
  background: var(--amrp-soft);
}

.rsi-task-progress-track i {
  display: block;
  height: 100%;
  border-radius: inherit;
  background: var(--amrp-accent);
}

.rsi-task-notice,
.rsi-task-retry-note {
  margin: 8px 10px 0;
  color: var(--amrp-warn, #b8860b);
  font-size: 11px;
}

.rsi-task-unknown {
  display: flex;
  flex-direction: column;
  gap: 3px;
  margin: 8px 10px 0;
  padding: 8px;
  border: 1px dashed var(--amrp-line);
  border-radius: 8px;
  color: var(--amrp-text);
  font-size: 11px;
}

.rsi-task-unknown span {
  color: var(--amrp-muted);
}

.rsi-task-error {
  margin: 8px 10px 0;
}

.rsi-task-error-toggle {
  padding: 4px 8px;
}

.rsi-task-error-text {
  max-height: 180px;
  overflow: auto;
  margin: 6px 0 0;
  padding: 8px;
  border-radius: 8px;
  background: var(--amrp-soft);
  color: var(--amrp-danger);
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  font: inherit;
  font-size: 10.5px;
}

.rsi-task-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  padding: 10px;
}

.rsi-task-action {
  padding: 5px 10px;
}

.rsi-task-action--retry {
  color: var(--amrp-accent);
}

.rsi-task-action--danger {
  color: var(--amrp-danger);
}

.rsi-task-action:disabled,
.rsi-task-icon:disabled {
  cursor: not-allowed;
  opacity: 0.55;
}
</style>
