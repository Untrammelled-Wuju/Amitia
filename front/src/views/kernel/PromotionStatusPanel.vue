<template>
  <el-card class="promotion-status-panel" shadow="never">
    <template #header>
      <div class="promotion-header">
        <span>进化晋升状态（只读）</span>
        <div class="promotion-header-tags">
          <el-tag size="small" :type="phaseTagType">{{ view.phaseLabel }}</el-tag>
          <el-tag size="small" type="info">灰度 {{ view.percentage }}%</el-tag>
          <el-tag size="small" :type="view.pair.ready ? 'success' : 'warning'">
            {{ view.pair.ready ? "授权就绪" : "授权未就绪" }}
          </el-tag>
          <el-tag size="small" :type="view.rollback.verified ? 'success' : 'info'">
            {{ view.rollback.state }}
          </el-tag>
        </div>
      </div>
    </template>

    <el-descriptions :column="2" border size="small">
      <el-descriptions-item label="进化目标">{{ view.goal }}</el-descriptions-item>
      <el-descriptions-item label="目标入口">{{ view.entry }}</el-descriptions-item>
      <el-descriptions-item label="候选">{{ view.candidate }}</el-descriptions-item>
      <el-descriptions-item label="冠军">{{ view.champion }}</el-descriptions-item>
      <el-descriptions-item label="证据摘要">{{ view.evidence }}</el-descriptions-item>
      <el-descriptions-item label="收据数量">{{ view.receiptCount }}</el-descriptions-item>
      <el-descriptions-item label="提交主体">{{ view.pair.submitter }}</el-descriptions-item>
      <el-descriptions-item label="发布主体">{{ view.pair.publisher }}</el-descriptions-item>
      <el-descriptions-item label="审批主体">{{ view.pair.approver }}</el-descriptions-item>
      <el-descriptions-item label="提交/发布分离">
        {{ view.pair.separated ? "已分离" : "未分离" }}
      </el-descriptions-item>
      <el-descriptions-item label="回滚校验">{{ view.rollback.verified ? "通过" : "未通过" }}</el-descriptions-item>
      <el-descriptions-item label="回滚摘要">{{ view.rollback.digest }}</el-descriptions-item>
    </el-descriptions>

    <ul v-if="view.warnings.length" class="promotion-warnings">
      <li v-for="warning in view.warnings" :key="warning">{{ warning }}</li>
    </ul>

    <el-timeline v-if="view.timeline.length" class="promotion-timeline">
      <el-timeline-item
        v-for="item in view.timeline"
        :key="`${item.sequence}-${item.stage}-${item.state}`"
        :timestamp="`#${item.sequence}`"
      >
        <div class="promotion-step">
          <span>{{ item.label }}</span>
          <el-tag size="small" type="info" v-if="item.percentage > 0">{{ item.percentage }}%</el-tag>
        </div>
      </el-timeline-item>
    </el-timeline>

    <el-empty v-if="!view.timeline.length && view.phase === 'idle'" description="暂无晋升状态" />
  </el-card>
</template>

<script setup lang="ts">
import { computed } from "vue";
import {
  projectPromotionStatus,
  type PromotionPhase,
  type PromotionSnapshotInput,
  type PromotionStatusView,
} from "./promotion-status";

const props = defineProps<{ status?: PromotionSnapshotInput | null }>();

const view = computed<PromotionStatusView>(() => projectPromotionStatus(props.status));

const phaseTagType = computed<"success" | "info" | "warning" | "danger">(() => {
  const phase: PromotionPhase = view.value.phase;
  if (phase === "full") return "success";
  if (phase === "rolled_back" || phase === "rejected") return "danger";
  if (phase === "canary" || phase === "limited" || phase === "expanded") return "warning";
  return "info";
});
</script>

<style scoped>
.promotion-status-panel {
  margin-bottom: 16px;
}

.promotion-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.promotion-header-tags {
  display: flex;
  gap: 8px;
}

.promotion-warnings {
  margin: 12px 0 0;
  padding-left: 18px;
  color: var(--el-color-warning);
  font-size: 12px;
}

.promotion-timeline {
  margin-top: 16px;
  padding-left: 4px;
}

.promotion-step {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 13px;
}
</style>
