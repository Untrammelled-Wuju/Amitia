<template>
  <div class="my-observability">
    <header class="obs-header">
      <div>
        <h2>我的运行状态</h2>
        <p>仅展示当前空间归属的运行快照，字段经过脱敏，不含全局进程数据。</p>
      </div>
      <el-button :loading="loading" @click="loadAll">刷新</el-button>
    </header>

    <el-alert v-if="error" :title="error" type="error" :closable="false" show-icon />

    <section class="obs-summary">
      <el-card v-for="card in summaryCards" :key="card.label" shadow="never">
        <div class="obs-summary-label">{{ card.label }}</div>
        <div class="obs-summary-value" :class="card.tone">{{ card.value }}</div>
      </el-card>
    </section>

    <section class="obs-block">
      <h3>队列深度</h3>
      <el-table :data="queues" size="small" empty-text="当前没有排队任务">
        <el-table-column prop="name" label="队列" />
        <el-table-column prop="priority" label="优先级" width="120" />
        <el-table-column prop="depth" label="深度" width="100" />
        <el-table-column prop="oldestAgeMs" label="最旧等待（毫秒）" width="160" />
        <el-table-column prop="status" label="状态" width="100" />
      </el-table>
    </section>

    <section class="obs-block">
      <div class="obs-block-head">
        <h3>交互记录</h3>
        <el-checkbox v-model="includeDeliveries" @change="loadInteractions">附带投递状态</el-checkbox>
      </div>
      <el-table :data="interactions" size="small" empty-text="当前空间没有交互记录">
        <el-table-column prop="id" label="ID" width="180" />
        <el-table-column prop="status" label="状态" width="140" />
        <el-table-column prop="path" label="路径" width="140" />
        <el-table-column prop="priority" label="优先级" width="90" />
        <el-table-column prop="stateVersion" label="状态版本" width="90" />
        <el-table-column prop="updatedAt" label="更新时间" min-width="180" />
      </el-table>
      <el-pagination
        class="obs-pagination"
        layout="prev, pager, next"
        :total="interactionTotal"
        :page-size="interactionLimit"
        :current-page="interactionPage"
        @current-change="onInteractionPage"
      />
      <el-table
        v-if="includeDeliveries && deliveries.length"
        :data="deliveries"
        size="small"
        empty-text="没有投递记录"
      >
        <el-table-column prop="channel" label="渠道" width="140" />
        <el-table-column prop="deliveryState" label="投递状态" width="140" />
        <el-table-column prop="leaseState" label="租约" width="120" />
        <el-table-column prop="attempt" label="尝试次数" width="110" />
        <el-table-column prop="updatedAt" label="更新时间" min-width="180" />
      </el-table>
    </section>

    <section class="obs-block">
      <h3>安全审计</h3>
      <el-table :data="auditItems" size="small" empty-text="当前空间没有审计事件">
        <el-table-column prop="eventType" label="事件" width="180" />
        <el-table-column prop="severity" label="级别" width="100" />
        <el-table-column prop="outcome" label="结果" width="100" />
        <el-table-column prop="reasonCode" label="原因码" width="140" />
        <el-table-column prop="principalType" label="主体类型" width="120" />
        <el-table-column prop="occurredAt" label="发生时间" min-width="180" />
      </el-table>
      <el-pagination
        class="obs-pagination"
        layout="prev, pager, next"
        :total="auditTotal"
        :page-size="auditLimit"
        :current-page="auditPage"
        @current-change="onAuditPage"
      />
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import {
  fetchMyObservabilityAudit,
  fetchMyObservabilityInteractions,
  fetchMyObservabilityOverview,
} from "@/views/observability/api";
import type {
  MyObservabilityAuditEvent,
  MyObservabilityDelivery,
  MyObservabilityInteraction,
  MyObservabilityOverview,
} from "@/types";

const loading = ref(false);
const error = ref("");
const overview = ref<MyObservabilityOverview | null>(null);
const queues = ref<MyObservabilityOverview["queues"]>([]);
const interactions = ref<MyObservabilityInteraction[]>([]);
const deliveries = ref<MyObservabilityDelivery[]>([]);
const interactionPage = ref(1);
const interactionLimit = 20;
const interactionTotal = ref(0);
const includeDeliveries = ref(false);
const auditItems = ref<MyObservabilityAuditEvent[]>([]);
const auditPage = ref(1);
const auditLimit = 20;
const auditTotal = ref(0);

const summaryCards = computed(() => {
  const summary = overview.value?.summary;
  return [
    { label: "活跃交互", value: summary?.activeInteractions ?? 0, tone: "ok" },
    { label: "排队任务", value: summary?.queuedTasks ?? 0, tone: summary?.queuedTasks ? "warn" : "ok" },
    { label: "本空间交互", value: summary?.interactions ?? 0, tone: "plain" },
    { label: "本空间投递", value: summary?.deliveries ?? 0, tone: "plain" },
  ];
});

async function loadOverview() {
  overview.value = await fetchMyObservabilityOverview();
  queues.value = overview.value.queues ?? [];
}

async function loadInteractions() {
  const data = await fetchMyObservabilityInteractions({
    page: interactionPage.value,
    limit: interactionLimit,
    includeDeliveries: includeDeliveries.value,
  });
  interactions.value = data.items ?? [];
  interactionTotal.value = data.total ?? 0;
  deliveries.value = data.deliveries ?? [];
}

function onInteractionPage(page: number) {
  interactionPage.value = page;
  void loadInteractions();
}

async function loadAudit() {
  const data = await fetchMyObservabilityAudit({ page: auditPage.value, limit: auditLimit });
  auditItems.value = data.items ?? [];
  auditTotal.value = data.total ?? 0;
}

function onAuditPage(page: number) {
  auditPage.value = page;
  void loadAudit();
}

async function loadAll() {
  loading.value = true;
  error.value = "";
  try {
    await Promise.all([loadOverview(), loadInteractions(), loadAudit()]);
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : String(cause);
  } finally {
    loading.value = false;
  }
}

onMounted(loadAll);
</script>

<style scoped>
.my-observability {
  display: flex;
  flex-direction: column;
  gap: 16px;
  padding: 20px;
}
.obs-header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
}
.obs-header h2 {
  margin: 0 0 4px;
}
.obs-header p {
  margin: 0;
  color: var(--el-text-color-secondary);
  font-size: 13px;
}
.obs-summary {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(160px, 1fr));
  gap: 12px;
}
.obs-summary-label {
  font-size: 13px;
  color: var(--el-text-color-secondary);
}
.obs-summary-value {
  font-size: 24px;
  font-weight: 600;
  margin-top: 6px;
}
.obs-summary-value.warn {
  color: var(--el-color-warning);
}
.obs-summary-value.ok {
  color: var(--el-color-success);
}
.obs-block {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.obs-block-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
}
.obs-block h3 {
  margin: 0;
}
.obs-pagination {
  justify-content: flex-end;
}
</style>
