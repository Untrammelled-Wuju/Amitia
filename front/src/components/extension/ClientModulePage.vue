<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef, watch, type Component } from "vue";
import { PageModuleLoader } from "@/ui-runtime/pageProviderLoader";
import type { PageModuleDescriptor } from "@/ui-runtime/pageModuleRuntime";

const props = defineProps<{
  extensionId: string;
  pageId: string;
  generation: number;
  entryPath: string;
  entryHash?: string;
  moduleToken?: string;
  context: Record<string, unknown>;
  actions?: Record<string, (input?: unknown) => Promise<unknown> | unknown>;
  navigate?: (target: string, type?: string) => unknown;
}>();

const loader = new PageModuleLoader({ cacheLimit: 1 });
const component = shallowRef<Component | null>(null);
const failure = ref<unknown>(null);
const degraded = ref(false);
const loading = ref(true);
let request = 0;

function descriptor(): PageModuleDescriptor {
  return {
    extensionId: props.extensionId,
    pageId: props.pageId,
    generation: props.generation,
    entryPath: props.entryPath,
    entryHash: props.entryHash,
    moduleToken: props.moduleToken,
  };
}

async function load(): Promise<void> {
  const current = ++request;
  loading.value = true;
  const result = await loader.load(descriptor());
  if (current !== request) return;
  component.value = result.component;
  failure.value = result.error ?? null;
  degraded.value = result.degraded;
  loading.value = false;
}

function retry(): void {
  void load();
}

const errorDetail = computed(() => {
  if (failure.value instanceof Error) return failure.value.stack ?? failure.value.message;
  return failure.value ? String(failure.value) : "";
});

const moduleContext = computed(() => ({
  ...props.context,
  extensionId: props.extensionId,
  pageId: props.pageId,
  generation: props.generation,
}));

watch(
  () => `${props.extensionId}:${props.pageId}:${props.generation}:${props.entryPath}:${props.entryHash ?? ""}:${props.moduleToken ?? ""}`,
  () => {
    void load();
  },
  { immediate: true }
);

onBeforeUnmount(() => {
  request += 1;
});
</script>

<template>
  <div class="client-module-page">
    <component
      :is="component"
      v-if="component"
      :ui-context="moduleContext"
      :ui-actions="actions"
      :ui-navigate="navigate"
    />
    <div v-if="degraded && component" class="client-module-page__degraded" role="status">
      插件已降级到上一份可用版本
      <pre v-if="errorDetail">{{ errorDetail }}</pre>
    </div>
    <div v-else-if="failure" class="client-module-page__error" role="alert">
      <div class="client-module-page__error-title">插件页面加载失败</div>
      <pre class="client-module-page__error-detail">{{ errorDetail }}</pre>
      <button class="client-module-page__retry" @click="retry">重试</button>
    </div>
    <div v-else-if="loading" class="client-module-page__loading">正在加载插件页面</div>
  </div>
</template>

<style scoped>
.client-module-page {
  width: 100%;
  min-width: 0;
  min-height: 0;
}
.client-module-page__error,
.client-module-page__degraded,
.client-module-page__loading {
  padding: 16px;
  font-size: 13px;
}
.client-module-page__error-detail,
.client-module-page__degraded pre {
  max-height: 160px;
  overflow: auto;
  white-space: pre-wrap;
  word-break: break-word;
  font-size: 11px;
  opacity: 0.8;
}
.client-module-page__retry {
  margin-top: 8px;
}
:deep(.ui-provider-module) {
  width: 100%;
  min-width: 0;
  min-height: 0;
}
</style>
