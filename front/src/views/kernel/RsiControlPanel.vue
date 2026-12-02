<template>
  <el-card class="rsi-control-panel" shadow="never">
    <template #header>
      <div class="rsi-header">
        <span>RSI 自主进化与自我控制实时控制台</span>
        <div class="rsi-header-actions">
          <el-tag size="small" type="success" v-if="status?.ready">运行中 · Rev {{ status.championRevision }}</el-tag>
          <el-tag size="small" :type="(status?.openBreakerCount || 0) > 0 ? 'danger' : 'info'">
            熔断 {{ status?.openBreakerCount || 0 }}
          </el-tag>
          <el-button size="small" :loading="loading" @click="refresh">刷新状态</el-button>
        </div>
      </div>
    </template>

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

    <el-descriptions :column="3" border size="small" class="rsi-summary">
      <el-descriptions-item label="当前冠军">
        {{ primaryChampion ? `${primaryChampion.ID} · v${primaryChampion.Version} (${primaryChampion.Generation})` : "无" }}
      </el-descriptions-item>
      <el-descriptions-item label="进化候选总数">{{ status?.evolutionCount ?? 0 }}</el-descriptions-item>
      <el-descriptions-item label="持久化修订号">Rev {{ status?.stateRevision ?? 0 }}</el-descriptions-item>
    </el-descriptions>

    <div class="rsi-sections">
      <div class="rsi-box">
        <h4>自我进化闭环（Reflection → HiddenSet → CAS Promotion → Auto-Rollback）</h4>
        <div class="rsi-row">
          <el-input v-model="cycleObjective" placeholder="进化目标说明" style="flex: 1" />
          <el-button type="primary" :loading="busy" @click="handleReflect">触发经验反思</el-button>
          <el-button type="success" :loading="busy" @click="handleRunCycle">执行安全进化周期</el-button>
          <el-button type="warning" :loading="busy" @click="handleSimulateRegression">模拟回归并自动回滚</el-button>
          <el-button :loading="busy" @click="handleResetBreaker">重置熔断</el-button>
        </div>
      </div>

      <div class="rsi-box">
        <h4>100% 自我控制与可逆撤销（Theme / Settings / Feature Gates）</h4>
        <div class="rsi-row">
          <el-select v-model="selfKey" filterable allow-create placeholder="选择或输入配置键" style="width: 240px">
            <el-option v-for="item in status?.selfSettings || []" :key="item.key" :label="`${item.key} = ${item.value || '(空)'}`" :value="item.key" />
          </el-select>
          <el-input v-model="selfValue" placeholder="目标值（如 light / #3b82f6 / true）" style="width: 220px" />
          <el-input v-model="selfUtterance" placeholder="自然语言指令" style="flex: 1" />
          <el-checkbox v-model="selfConfirmed">高风险确认</el-checkbox>
          <el-button type="primary" :loading="busy" @click="handleExecuteSelfControl">执行自控变更</el-button>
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
          <el-table-column prop="value" label="当前值" min-width="160">
            <template #default="{ row }">{{ row.value || "(未设置)" }}</template>
          </el-table-column>
          <el-table-column prop="revision" label="CAS 版本" width="100" />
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
  executeSelfControl,
  extractRawError,
  fetchRSIStatus,
  observeRSIRuntime,
  resetRSIBreaker,
  runRSIEvolutionCycle,
  triggerRSIReflection,
  undoSelfControl,
  type RSIStatusResponse,
} from "./rsi-api";

const emit = defineEmits<{ (e: "updated", status: RSIStatusResponse): void }>();

const loading = ref(false);
const busy = ref(false);
const lastRawError = ref("");
const status = ref<RSIStatusResponse | null>(null);

const cycleObjective = ref("提升检索Groundedness与策略稳定性");
const selfKey = ref("theme_mode");
const selfValue = ref("light");
const selfUtterance = ref("请修改界面改样式，将 theme_mode 修改为 light");
const selfConfirmed = ref(true);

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

async function refresh() {
  loading.value = true;
  try {
    const next = await fetchRSIStatus();
    status.value = next;
    emit("updated", next);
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
    await triggerRSIReflection({
      summary: "用户发起经验反思触发",
      toolId: "rsi.console",
      outcome: "succeeded",
      force: true,
    });
    ElMessage.success("经验反思执行完成");
    await refresh();
  } catch (err) {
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
      approverId: "ui-operator",
      approverType: "user",
    });
    ElMessage.success(`进化成功：已晋升 ${res.champion?.Version}（Rev ${res.championRevision}）`);
    await refresh();
  } catch (err) {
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
    ElMessage.warning(`回归触发熔断，自动回滚=${String(res.autoRolledBack)}，当前Rev=${String(res.championRevision)}`);
    await refresh();
  } catch (err) {
    lastRawError.value = extractRawError(err);
    await refresh();
  } finally {
    busy.value = false;
  }
}

async function handleResetBreaker() {
  busy.value = true;
  lastRawError.value = "";
  try {
    await resetRSIBreaker({ providerId: "core.strategy" });
    ElMessage.success("熔断状态已重置");
    await refresh();
  } catch (err) {
    lastRawError.value = extractRawError(err);
    await refresh();
  } finally {
    busy.value = false;
  }
}

async function handleExecuteSelfControl() {
  busy.value = true;
  lastRawError.value = "";
  try {
    const res = await executeSelfControl({
      utterance: selfUtterance.value,
      key: selfKey.value,
      value: selfValue.value,
      explicit: true,
      source: "direct_user",
      confirmed: selfConfirmed.value,
    });
    ElMessage.success(`已修改 ${res.record.key} -> ${res.record.newValue} (Rev ${res.record.newRevision})`);
    await refresh();
  } catch (err) {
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
    ElMessage.success(`已撤销快照 ${res.snapshotId}`);
    await refresh();
  } catch (err) {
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
    ElMessage.success(`只读能力已通过创建链发布：${String(res.pluginKey)}`);
    await refresh();
  } catch (err) {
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
