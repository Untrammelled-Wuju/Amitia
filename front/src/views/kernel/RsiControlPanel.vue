<template>
  <el-card class="rsi-control-panel" shadow="never">
    <template #header>
      <div class="rsi-header">
        <span>RSI 自主进化与自我控制实时控制台</span>
        <div class="rsi-header-actions">
          <el-tag size="small" type="success" v-if="status?.ready">运行中 · Rev {{ status.championRevision }}</el-tag>
          <el-tag size="small" :type="status?.autoReflectEnabled ? 'success' : 'info'">
            自动反思: {{ status?.autoReflectEnabled ? "开启" : "关闭" }}
          </el-tag>
          <el-tag size="small" :type="status?.autoEvolveEnabled ? 'success' : 'info'">
            自主进化: {{ status?.autoEvolveEnabled ? "开启" : "关闭" }}
          </el-tag>
          <el-tag size="small" :type="(status?.openBreakerCount ?? 0) > 0 ? 'danger' : 'info'">
            熔断 {{ status?.openBreakerCount ?? "不可确认" }}
          </el-tag>
          <el-button size="small" :loading="loading" @click="refresh">刷新状态</el-button>
        </div>
      </div>
    </template>

    <el-alert
      v-if="status?.scopeLimitations?.length"
      type="info"
      show-icon
      :closable="false"
      class="rsi-alert"
      title="部分状态缺少空间归属，暂时无法确认"
    />

    <el-alert
      v-if="lastPhase && !lastPhase.isTerminalSuccess"
      :type="lastPhase.tagType === 'danger' ? 'error' : lastPhase.tagType === 'warning' ? 'warning' : 'info'"
      show-icon
      class="rsi-alert"
      :title="`当前阶段：${lastPhase.label}（${lastPhase.status}）`"
      :description="lastPhaseDetail"
    >
      <template #default>
        <div>{{ lastPhaseDetail }}</div>
        <div class="rsi-row" style="margin-top: 8px" v-if="pendingApprovalId || lastPhase.canRetry">
          <el-button
            v-if="pendingApprovalId"
            size="small"
            type="primary"
            :loading="busy"
            @click="handleApproveAndRetrySelfControl(true)"
          >
            批准并重试执行
          </el-button>
          <el-button
            v-if="pendingApprovalId"
            size="small"
            type="danger"
            :loading="busy"
            @click="handleApproveAndRetrySelfControl(false)"
          >
            拒绝审批
          </el-button>
          <el-button
            v-else-if="lastPhase.canRetry"
            size="small"
            :loading="busy"
            @click="handleExecuteSelfControl()"
          >
            重试
          </el-button>
        </div>
      </template>
    </el-alert>

    <el-alert
      v-if="lastRawError"
      type="error"
      show-icon
      closable
      class="rsi-alert"
      title="原始错误信息"
      :description="lastRawError"
      @close="lastRawError = ''"
    />

    <el-descriptions :column="4" border size="small" class="rsi-summary">
      <el-descriptions-item label="当前冠军">
        {{ primaryChampion ? `${primaryChampion.ID} · v${primaryChampion.Version} (${primaryChampion.Generation})` : "不可确认" }}
      </el-descriptions-item>
      <el-descriptions-item label="进化目标数">{{ status?.goals?.length ?? 0 }}</el-descriptions-item>
      <el-descriptions-item label="进化候选总数">{{ status?.evolutionCount ?? 0 }}</el-descriptions-item>
      <el-descriptions-item label="持久化修订号">Rev {{ status?.stateRevision ?? 0 }}</el-descriptions-item>
    </el-descriptions>

    <div class="rsi-sections">
      <div class="rsi-box" v-if="status?.pendingApprovals?.length">
        <h4>待审批高风险操作</h4>
        <el-table :data="status.pendingApprovals" size="small" class="rsi-table">
          <el-table-column prop="id" label="审批 ID" min-width="180" />
          <el-table-column prop="action" label="操作" min-width="140" />
          <el-table-column prop="summary" label="说明" min-width="180" />
          <el-table-column label="状态" width="120">
            <template #default="{ row }">
              <el-tag size="small" :type="presentRSIPhase(row.status === 'pending' ? 'waiting_approval' : row.status).tagType">
                {{ presentRSIPhase(row.status === "pending" ? "waiting_approval" : row.status).label }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column label="操作" width="160">
            <template #default="{ row }">
              <el-button size="small" type="primary" :loading="busy" @click="handleApprovalDecision(row.id, true)">批准</el-button>
              <el-button size="small" type="danger" :loading="busy" @click="handleApprovalDecision(row.id, false)">拒绝</el-button>
            </template>
          </el-table-column>
        </el-table>
      </div>

      <div class="rsi-box" v-if="status?.goals?.length">
        <h4>持久化进化目标</h4>
        <el-table :data="status.goals" size="small" class="rsi-table">
          <el-table-column prop="id" label="目标 ID" min-width="160" />
          <el-table-column prop="objective" label="目标内容" min-width="220" />
          <el-table-column prop="originType" label="来源" width="110" />
          <el-table-column label="阶段状态" width="140">
            <template #default="{ row }">
              <el-tag size="small" :type="presentRSIPhase(row.status).tagType">
                {{ presentRSIPhase(row.status).label }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column prop="revision" label="版本" width="80" />
        </el-table>
      </div>

      <div class="rsi-box" v-if="campaigns.length || campaignsTotal > 0">
        <div class="rsi-header" style="margin-bottom: 8px">
          <h4>进化任务（共 {{ campaignsTotal }} 条）</h4>
          <div class="rsi-header-actions">
            <el-button size="small" :disabled="campaignsOffset <= 0 || loading" @click="loadCampaigns(Math.max(0, campaignsOffset - campaignsLimit))">上一页</el-button>
            <span>{{ campaignsOffset + 1 }}-{{ Math.min(campaignsOffset + campaigns.length, campaignsTotal) }} / {{ campaignsTotal }}</span>
            <el-button size="small" :disabled="campaignsOffset + campaigns.length >= campaignsTotal || loading" @click="loadCampaigns(campaignsOffset + campaignsLimit)">下一页</el-button>
          </div>
        </div>
        <el-table :data="campaigns" size="small" class="rsi-table">
          <el-table-column prop="objective" label="目标" min-width="180" />
          <el-table-column prop="phase" label="阶段" width="100" />
          <el-table-column label="状态" width="180">
            <template #default="{ row }">{{ presentRSIPhase(row.status).label }}</template>
          </el-table-column>
          <el-table-column label="尝试" width="90">
            <template #default="{ row }">{{ row.attempt }} / {{ row.maxAttempts }}</template>
          </el-table-column>
          <el-table-column prop="lastError" label="原始错误" min-width="180" />
          <el-table-column label="操作" width="200">
            <template #default="{ row }">
              <el-button v-if="row.status === 'queued' || row.status === 'running'" size="small" :loading="busy" @click="handleCampaignControl(row.id, 'pause')">暂停</el-button>
              <el-button v-if="row.status === 'paused'" size="small" :loading="busy" @click="handleCampaignControl(row.id, 'resume')">继续</el-button>
              <el-button v-if="['queued', 'paused', 'running', 'waiting_approval'].includes(row.status)" size="small" type="danger" :loading="busy" @click="handleCampaignControl(row.id, 'cancel')">取消</el-button>
              <el-button v-if="shouldShowRetryAction(row.status)" size="small" type="warning" :loading="busy" @click="handleCampaignControl(row.id, 'retry')">重试</el-button>
            </template>
          </el-table-column>
        </el-table>
      </div>

      <div class="rsi-box">
        <h4>自我进化闭环（Reflection → Evaluator → CAS Promotion → Auto-Rollback）</h4>
        <div class="rsi-row">
          <el-input v-model="cycleObjective" placeholder="进化目标说明" style="flex: 1" />
          <el-button type="primary" :loading="busy" @click="handleReflect">触发经验反思</el-button>
          <el-button type="success" :loading="busy" @click="handleRunCycle">执行安全进化周期</el-button>
          <el-button type="warning" :loading="busy" @click="handleSimulateRegression">模拟回归并自动回滚</el-button>
          <el-button :loading="busy" @click="handleRollbackChampion">回滚至上一冠军</el-button>
          <el-button :loading="busy" @click="handleResetBreaker">重置熔断</el-button>
        </div>
      </div>

      <div class="rsi-box" v-if="trials.length || trialsTotal > 0">
        <div class="rsi-header" style="margin-bottom: 8px">
          <h4>进化试验历史轨迹（共 {{ trialsTotal }} 条）</h4>
          <div class="rsi-header-actions">
            <el-button size="small" :disabled="trialsOffset <= 0 || loading" @click="loadTrials(Math.max(0, trialsOffset - trialsLimit))">上一页</el-button>
            <span>{{ trialsOffset + 1 }}-{{ Math.min(trialsOffset + trials.length, trialsTotal) }} / {{ trialsTotal }}</span>
            <el-button size="small" :disabled="trialsOffset + trials.length >= trialsTotal || loading" @click="loadTrials(trialsOffset + trialsLimit)">下一页</el-button>
          </div>
        </div>
        <el-table :data="trials" size="small" class="rsi-table">
          <el-table-column prop="cycleId" label="周期 ID" min-width="160" />
          <el-table-column prop="targetKind" label="领域" width="90" />
          <el-table-column prop="targetId" label="目标" min-width="130" />
          <el-table-column label="状态" width="110">
            <template #default="{ row }">
              <el-tag size="small" :type="row.promoted ? 'success' : row.error ? 'danger' : 'info'">
                {{ row.promoted ? "已晋升" : row.error ? "失败" : "已评估" }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column prop="error" label="错误信息" min-width="180" />
        </el-table>
      </div>

      <div class="rsi-box">
        <h4>动态设置目录、消费方验证与撤销</h4>
        <div class="rsi-row">
          <el-select v-model="selfKey" filterable allow-create placeholder="选择或输入配置键" style="width: 240px">
            <el-option v-for="item in status?.selfSettings || []" :key="item.key" :label="`${item.key} = ${item.value || '(空)'}`" :value="item.key" />
          </el-select>
          <el-input v-model="selfValue" placeholder="目标值（如 light / #3b82f6 / true）" style="width: 220px" />
          <el-input v-model="selfUtterance" placeholder="自然语言指令" style="flex: 1" />
          <el-button type="primary" :loading="busy" @click="handleExecuteSelfControl()">执行自控变更</el-button>
          <el-button
            :disabled="!latestUndoSnapshotId"
            :loading="busy"
            @click="handleUndoSelfControl"
          >
            撤销上次变更
          </el-button>
        </div>

        <el-table v-if="status?.selfSettings?.length" :data="status.selfSettings" size="small" class="rsi-table">
          <el-table-column prop="key" label="配置键" min-width="180" />
          <el-table-column prop="value" label="当前值" min-width="120">
            <template #default="{ row }">{{ row.value || "(未设置)" }}</template>
          </el-table-column>
          <el-table-column prop="consumerState" label="消费方状态" min-width="110">
            <template #default="{ row }">{{ row.consumerState || (row.hasConsumer ? "已绑定" : "未接入") }}</template>
          </el-table-column>
          <el-table-column prop="risk" label="风险" width="80" />
          <el-table-column label="可写" width="90">
            <template #default="{ row }">
              <el-tag size="small" :type="row.writable ? 'success' : 'info'">{{ row.writable ? "可写" : "受限" }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column prop="revision" label="CAS 版本" width="90" />
        </el-table>
      </div>

      <div class="rsi-box">
        <h4>扩展能力闭环验证（CreationChain + Replay）</h4>
        <div class="rsi-row">
          <el-input v-model="capName" placeholder="能力名称" style="width: 180px" />
          <el-input v-model="capId" placeholder="能力标识" style="width: 220px" />
          <el-button :loading="busy" @click="handleAcquireCapability">注册并验证只读能力</el-button>
        </div>
      </div>
    </div>
  </el-card>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import { ElMessage } from "element-plus";
import {
  acquireRSICapability,
  controlRSICampaign,
  executeSelfControl,
  extractRawError,
  fetchRSIStatus,
  fetchRSICampaigns,
  fetchRSITrials,
  observeRSIRuntime,
  resetRSIBreaker,
  resolveRSIApproval,
  rollbackRSIChampion,
  runRSIEvolutionCycle,
  triggerRSIReflection,
  undoSelfControl,
  type RSIStatusResponse,
  type RSICampaignRecord,
  type RSITrialTrace,
} from "./rsi-api";
import {
  campaignControlDecision,
  presentRSIPhase,
  shouldShowRetryAction,
  type RSIPhasePresentation,
} from "./rsi-status-phase";

const emit = defineEmits<{ (e: "updated", status: RSIStatusResponse): void }>();

const loading = ref(false);
const busy = ref(false);
const lastRawError = ref("");
const status = ref<RSIStatusResponse | null>(null);
const campaigns = ref<RSICampaignRecord[]>([]);
const campaignsTotal = ref(0);
const campaignsLimit = 20;
const campaignsOffset = ref(0);
const trials = ref<RSITrialTrace[]>([]);
const trialsTotal = ref(0);
const trialsLimit = 40;
const trialsOffset = ref(0);
const lastPhase = ref<RSIPhasePresentation | null>(null);
const lastPhaseDetail = ref("");
const pendingApprovalId = ref("");

const cycleObjective = ref("提升检索Groundedness与策略稳定性");
const selfKey = ref("language");
const selfValue = ref("zh-CN");
const selfUtterance = ref("请开启设置 language=zh-CN");

const capName = ref("self-diag-reader");
const capId = ref("cap.rsi.self_diag");

const primaryChampion = computed(() => status.value?.champions?.[0] ?? null);
const latestUndoSnapshotId = computed(() => {
  const items = status.value?.selfControlHistory || [];
  for (let i = items.length - 1; i >= 0; i -= 1) {
    if (!items[i].reverted && items[i].snapshotId) {
      return items[i].snapshotId;
    }
  }
  return "";
});

function reportPhase(rawStatus: string, detail: string) {
  const phase = presentRSIPhase(rawStatus);
  lastPhase.value = phase;
  lastPhaseDetail.value = detail;
  if (phase.isTerminalSuccess) {
    ElMessage.success(`${phase.label}：${detail}`);
  } else if (phase.tagType === "danger") {
    ElMessage.error(`${phase.label}：${detail}`);
  } else {
    ElMessage.warning(`${phase.label}：${detail}`);
  }
}

async function loadTrials(nextOffset = 0) {
  try {
    const res = await fetchRSITrials({ limit: trialsLimit, offset: nextOffset });
    trials.value = res.trials || [];
    trialsTotal.value = res.total || 0;
    trialsOffset.value = res.offset || 0;
  } catch (err) {
    lastRawError.value = extractRawError(err);
  }
}

async function loadCampaigns(nextOffset = 0) {
  try {
    const res = await fetchRSICampaigns(campaignsLimit, nextOffset);
    campaigns.value = res.campaigns;
    campaignsTotal.value = res.total;
    campaignsOffset.value = res.offset;
  } catch (err) {
    lastRawError.value = extractRawError(err);
  }
}

async function handleCampaignControl(id: string, action: "pause" | "resume" | "cancel" | "retry") {
  busy.value = true;
  lastRawError.value = "";
  try {
    const res = await controlRSICampaign(id, action);
    const decision = campaignControlDecision(action, res.campaign.status);
    if (!decision.silent && decision.notice) {
      ElMessage({ type: decision.notice.type, message: decision.notice.message });
    }
    await refresh();
  } catch (err) {
    lastRawError.value = extractRawError(err);
  } finally {
    busy.value = false;
  }
}

async function refresh() {
  loading.value = true;
  try {
    const next = await fetchRSIStatus();
    status.value = next;
    emit("updated", next);
    await loadTrials(trialsOffset.value);
    await loadCampaigns(campaignsOffset.value);
  } catch (err) {
    lastRawError.value = extractRawError(err);
  } finally {
    loading.value = false;
  }
}

async function handleReflect() {
  busy.value = true;
  lastRawError.value = "";
  try {
    const rec = await triggerRSIReflection({
      summary: "用户发起经验反思触发",
      toolId: "rsi.console",
      outcome: "succeeded",
      force: true,
    });
    if (rec.suppressed) {
      reportPhase("cancelled", rec.triggerReason || "反思被抑制");
    } else if (rec.triggered) {
      reportPhase("evaluated", `反思已触发 candidateId=${rec.candidateId || "-"}`);
    } else {
      reportPhase("queued", "已记录观察，等待触发条件");
    }
    await refresh();
  } catch (err) {
    reportPhase("failed", "经验反思执行失败");
    lastRawError.value = extractRawError(err);
    await refresh();
  } finally {
    busy.value = false;
  }
}

async function handleRunCycle() {
  busy.value = true;
  lastRawError.value = "";
  try {
    const res = await runRSIEvolutionCycle({
      targetKind: "strategy",
      targetId: "core.strategy",
      objective: cycleObjective.value,
      explicit: true,
    });
    if (res.promoted) {
      reportPhase("verified", `已晋升 ${res.champion?.Version}（Rev ${res.championRevision}）`);
    } else if (res.waitingApproval && res.approvalId) {
      pendingApprovalId.value = res.approvalId;
      reportPhase("waiting_approval", `评估通过等待审批，approvalId=${res.approvalId}`);
    } else {
      reportPhase("evaluated", `进化周期完成但未晋升 candidateId=${res.candidateId}`);
    }
    await refresh();
  } catch (err) {
    reportPhase("failed", "安全进化周期执行失败");
    lastRawError.value = extractRawError(err);
    await refresh();
  } finally {
    busy.value = false;
  }
}

async function handleSimulateRegression() {
  busy.value = true;
  lastRawError.value = "";
  try {
    const res = await observeRSIRuntime({
      providerId: "core.strategy",
      hasFallback: true,
      samples: [
        { ScopeKey: "global:strategy", Variant: "champion", Success: false, Errored: true, Crashed: true, LatencyMs: 920 },
        { ScopeKey: "global:strategy", Variant: "champion", Success: false, Errored: true, Crashed: false, LatencyMs: 850 },
        { ScopeKey: "global:strategy", Variant: "champion", Success: false, Errored: true, Crashed: false, LatencyMs: 880 },
      ],
    });
    reportPhase(res.autoRolledBack ? "rolled_back" : "evaluated", `回归观测完成，自动回滚=${String(res.autoRolledBack)}，当前Rev=${String(res.championRevision)}`);
    await refresh();
  } catch (err) {
    reportPhase("failed", "回归观测失败");
    lastRawError.value = extractRawError(err);
    await refresh();
  } finally {
    busy.value = false;
  }
}

async function handleRollbackChampion() {
  busy.value = true;
  lastRawError.value = "";
  try {
    const res = await rollbackRSIChampion({ targetId: primaryChampion.value?.ID || "core.strategy", reason: "operator requested rollback" });
    reportPhase("rolled_back", `已回滚至 Rev ${String(res.championRevision ?? "")}`);
    await refresh();
  } catch (err) {
    reportPhase("failed", "回滚操作失败");
    lastRawError.value = extractRawError(err);
  } finally {
    busy.value = false;
  }
}

async function handleResetBreaker() {
  busy.value = true;
  lastRawError.value = "";
  try {
    await resetRSIBreaker({ providerId: "core.strategy" });
    reportPhase("verified", "熔断状态已重置");
    await refresh();
  } catch (err) {
    reportPhase("failed", "熔断重置失败");
    lastRawError.value = extractRawError(err);
    await refresh();
  } finally {
    busy.value = false;
  }
}

async function handleExecuteSelfControl(approvalId?: string) {
  busy.value = true;
  lastRawError.value = "";
  pendingApprovalId.value = "";
  try {
    const res = await executeSelfControl({
      utterance: selfUtterance.value,
      key: selfKey.value,
      value: selfValue.value,
      explicit: true,
      approvalId,
    });
    reportPhase(
      res.writeStatus,
      `${res.record.key} -> ${res.record.newValue} (Rev ${res.record.newRevision}${res.consumerState ? `, 消费方=${res.consumerState}` : ""})`,
    );
    await refresh();
  } catch (err) {
    const responseResult = (err as { response?: { data?: { result?: { writeStatus?: string; approvalId?: string } } } })?.response?.data?.result;
    if (responseResult?.writeStatus === "waiting_approval" && responseResult.approvalId) {
      pendingApprovalId.value = responseResult.approvalId;
      reportPhase("waiting_approval", `高风险设置等待审批，approvalId=${responseResult.approvalId}`);
    } else if (responseResult?.writeStatus) {
      reportPhase(responseResult.writeStatus, `${selfKey.value} 操作状态=${responseResult.writeStatus}`);
    } else {
      reportPhase("failed", `${selfKey.value} 自控变更失败`);
    }
    lastRawError.value = extractRawError(err);
    await refresh();
  } finally {
    busy.value = false;
  }
}

async function handleApproveAndRetrySelfControl(approved: boolean) {
  const id = pendingApprovalId.value;
  if (!id) return;
  busy.value = true;
  lastRawError.value = "";
  try {
    await resolveRSIApproval(id, approved);
    if (!approved) {
      pendingApprovalId.value = "";
      reportPhase("cancelled", `审批 ${id} 已拒绝`);
      await refresh();
      return;
    }
    pendingApprovalId.value = "";
    await handleExecuteSelfControl(id);
  } catch (err) {
    reportPhase("failed", `审批 ${id} 处理失败`);
    lastRawError.value = extractRawError(err);
    busy.value = false;
  }
}

async function handleApprovalDecision(id: string, approved: boolean) {
  busy.value = true;
  lastRawError.value = "";
  try {
    await resolveRSIApproval(id, approved);
    reportPhase(approved ? "applied" : "cancelled", `审批 ${id} 已${approved ? "批准" : "拒绝"}`);
    await refresh();
  } catch (err) {
    reportPhase("failed", `审批 ${id} 处理失败`);
    lastRawError.value = extractRawError(err);
  } finally {
    busy.value = false;
  }
}

async function handleUndoSelfControl() {
  if (!latestUndoSnapshotId.value) return;
  busy.value = true;
  lastRawError.value = "";
  try {
    const res = await undoSelfControl({ snapshotId: latestUndoSnapshotId.value });
    reportPhase(res.writeStatus, `已撤销快照 ${res.snapshotId}`);
    await refresh();
  } catch (err) {
    const responseResult = (err as { response?: { data?: { result?: { writeStatus?: string } } } })?.response?.data?.result;
    reportPhase(responseResult?.writeStatus || "failed", "撤销操作失败");
    lastRawError.value = extractRawError(err);
  } finally {
    busy.value = false;
  }
}

async function handleAcquireCapability() {
  busy.value = true;
  lastRawError.value = "";
  try {
    const res = await acquireRSICapability({
      name: capName.value,
      capability: capId.value,
      description: "readonly RSI self diagnostic capability",
    });
    const releaseStatus = typeof res.releaseStatus === "string" ? res.releaseStatus : "evaluated";
    reportPhase(releaseStatus === "published" ? "verified" : releaseStatus, `能力=${String(res.pluginKey)}`);
    await refresh();
  } catch (err) {
    reportPhase("failed", "能力获取执行失败");
    lastRawError.value = extractRawError(err);
  } finally {
    busy.value = false;
  }
}

onMounted(refresh);
</script>

<style scoped>
.rsi-control-panel {
  margin-bottom: 16px;
}

.rsi-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
}

.rsi-header-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}

.rsi-alert {
  margin-bottom: 12px;
}

.rsi-summary {
  margin-bottom: 14px;
}

.rsi-sections {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.rsi-box h4 {
  margin: 0 0 8px 0;
  font-size: 13px;
  font-weight: 600;
}

.rsi-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}

.rsi-table {
  margin-top: 10px;
}
</style>
