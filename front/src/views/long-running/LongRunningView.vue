<!--
SPDX-FileCopyrightText: 2026 彭旭
SPDX-License-Identifier: AGPL-3.0-only
-->
<template>
  <div class="lr-page">
    <h2 class="page-title">长期运行维护</h2>
    <StatusPanel ref="statusPanelRef" />
    <ManualActionsPanel @action-completed="onActionCompleted" />
    <ConfigPanel />

    <el-card shadow="never" class="timing-card">
      <template #header><span>回复时机判断</span></template>
      <el-descriptions :column="2" border size="small">
        <el-descriptions-item label="调度器状态">
          <el-tag :type="timingOverview.schedulerRunning ? 'success' : 'danger'" size="small">
            {{ timingOverview.schedulerRunning ? "运行中" : "已停止" }}
          </el-tag>
        </el-descriptions-item>
        <el-descriptions-item label="已启用规则">{{ timingOverview.enabledRuleCount ?? 0 }}</el-descriptions-item>
        <el-descriptions-item label="规则总数">{{ timingOverview.totalRuleCount ?? 0 }}</el-descriptions-item>
      </el-descriptions>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from "vue";
import { apiClient } from "@/composables/useApi";
import StatusPanel from "./components/StatusPanel.vue";
import ManualActionsPanel from "./components/ManualActionsPanel.vue";
import ConfigPanel from "./components/ConfigPanel.vue";

const statusPanelRef = ref<InstanceType<typeof StatusPanel> | null>(null);
const timingOverview = ref({
  schedulerRunning: false,
  enabledRuleCount: 0,
  totalRuleCount: 0,
});

async function loadTimingOverview() {
  try {
    const { data } = await apiClient.get("/api/reminders/status", {
      params: { kind: "proactive_task" },
    });
    const value = data?.data ?? data;
    if (value) {
      timingOverview.value = {
        schedulerRunning: value.schedulerRunning === true,
        enabledRuleCount: value.enabled ?? 0,
        totalRuleCount: value.total ?? 0,
      };
    }
  } catch (error) {
    console.error("[original-error]", error);
  }
}

function onActionCompleted() {
  statusPanelRef.value?.refresh();
  void loadTimingOverview();
}

onMounted(() => {
  void loadTimingOverview();
});
</script>

<style scoped>
.lr-page {
  padding: 20px 24px;
  max-width: 900px;
  margin: 0 auto;
}
.page-title {
  font-size: 20px;
  font-weight: 600;
  color: var(--ac-color-text);
  margin: 0 0 16px 0;
}
.timing-card {
  margin-top: 12px;
  border: 1px solid var(--ac-color-border-light);
}
</style>
