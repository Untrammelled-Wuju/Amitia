<script setup lang="ts">
import { computed, ref } from "vue";
import { useStyleCommandApprovalStore } from "@/stores/styleCommandApproval";
import { originalErrorText } from "@/runtime/original-error";

const store = useStyleCommandApprovalStore();
const failure = ref<unknown>(null);

const diff = computed(() => store.pending?.input.preview.diff ?? null);
const patchKeys = computed(() => Object.keys(store.pending?.input.preview.patch ?? {}));
const ruleCount = computed(() => store.pending?.input.preview.rules.length ?? 0);

async function approve(): Promise<void> {
  failure.value = null;
  const decision = await store.approve();
  if (!decision.approved) failure.value = decision.error ?? new Error("style commit failed");
}

function reject(): void {
  failure.value = null;
  store.reject();
}

</script>

<template>
  <div v-if="store.pending" class="style-approval" role="dialog" aria-label="样式变更预览">
    <div class="style-approval__title">样式变更待确认</div>
    <div class="style-approval__summary">
      revision {{ store.pending.input.expectedRevision }} → {{ store.pending.input.preview.expectedUiRevision + 1 }}
      · 补丁 {{ patchKeys.length }} 组 · 规则 {{ ruleCount }} 条
      <span v-if="store.queued > 0" class="style-approval__queued">· 另有 {{ store.queued }} 条待确认</span>
    </div>
    <ul v-if="diff" class="style-approval__diff">
      <li v-for="key in diff.changedFields" :key="`c-${key}`">修改 {{ key }}</li>
      <li v-for="key in diff.addedFields" :key="`a-${key}`">新增 {{ key }}</li>
      <li v-for="key in diff.removedFields" :key="`r-${key}`">移除 {{ key }}</li>
      <li v-for="id in diff.addedRules" :key="`ar-${id}`">新增规则 {{ id }}</li>
      <li v-for="id in diff.changedRules" :key="`cr-${id}`">修改规则 {{ id }}</li>
      <li v-for="id in diff.removedRules" :key="`rr-${id}`">移除规则 {{ id }}</li>
    </ul>
    <pre v-if="failure" class="style-approval__error" role="alert">{{ originalErrorText(failure) }}</pre>
    <div class="style-approval__actions">
      <button class="style-approval__reject" :disabled="store.busy" @click="reject">取消</button>
      <button class="style-approval__approve" :disabled="store.busy" @click="approve">
        {{ store.busy ? "应用中" : "应用变更" }}
      </button>
    </div>
  </div>
</template>

<style scoped>
.style-approval {
  position: fixed;
  right: 24px;
  bottom: 24px;
  z-index: 60;
  width: 360px;
  padding: 16px;
  border-radius: 12px;
  background: var(--ui-surface-raised, #ffffff);
  box-shadow: 0 12px 32px rgba(0, 0, 0, 0.18);
}
.style-approval__title {
  font-weight: 600;
  margin-bottom: 6px;
}
.style-approval__summary {
  font-size: 12px;
  opacity: 0.75;
  margin-bottom: 8px;
}
.style-approval__diff {
  margin: 0 0 12px;
  padding-left: 18px;
  font-size: 12px;
  max-height: 180px;
  overflow: auto;
}
.style-approval__error {
  max-height: 120px;
  overflow: auto;
  white-space: pre-wrap;
  word-break: break-word;
  font-size: 11px;
  opacity: 0.85;
}
.style-approval__actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}
</style>
