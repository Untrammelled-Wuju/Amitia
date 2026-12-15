<template>
  <aside class="section-sidebar" data-amitia-ui="app.section-sidebar">
    <header class="section-sidebar-header">
      <h1>{{ title }}</h1>
    </header>

    <div class="section-sidebar-scroll">
      <nav v-if="sectionEntries.length" class="section-entry-list" :aria-label="`${title}功能`">
        <RouterLink
          v-for="entry in sectionEntries"
          :key="entry.route"
          :to="entry.route"
          class="section-entry"
          :class="{ active: isEntryActive(entry.route) }"
          :aria-current="isEntryActive(entry.route) ? 'page' : undefined"
        >
          <strong>{{ entry.label }}</strong>
        </RouterLink>
      </nav>
    </div>
  </aside>
</template>

<script setup lang="ts">
import { computed } from "vue";
import { useRoute } from "vue-router";
import { appSection, type AppSectionId } from "@/navigation/appSections";
import { useExtensionUIStore } from "@/stores/extensionUI";
import { collectExtensionSectionEntries } from "@/ui-runtime/providerRoutes";

const props = defineProps<{ sectionId: AppSectionId }>();
const route = useRoute();
const extensionUIStore = useExtensionUIStore();
const section = computed(() => appSection(props.sectionId as Exclude<AppSectionId, "home" | "channels" | "account" | "settings">));
const title = computed(() => section.value?.label ?? "");
const sectionEntries = computed(() => [
  ...(section.value?.entries ?? []),
  ...collectExtensionSectionEntries(extensionUIStore, props.sectionId)
    .map((item) => ({ route: item.route, label: item.label })),
]);

function isEntryActive(path: string) {
  return route.path === path || route.path.startsWith(`${path}/`);
}
</script>

<style scoped>
.section-sidebar {
  width: var(--ac-workspace-sidebar-width);
  flex: 0 0 var(--ac-workspace-sidebar-width);
  min-width: 0;
  min-height: 0;
  display: flex;
  flex-direction: column;
  background: var(--workbench-bg);
  border-right: 1px solid var(--surface-border);
}
.section-sidebar-header { flex: 0 0 auto; padding: 18px 18px 12px; }
.section-sidebar-header h1 { margin: 0; color: var(--text-primary); font-size: var(--ac-font-size-xl); font-weight: 650; }
.section-sidebar-scroll { min-height: 0; flex: 1; overflow-y: auto; padding: 0 8px 18px; }
.section-entry-list { display: grid; align-content: start; gap: 4px; }
.section-entry {
  border: 0;
  border-radius: 9px;
  background: transparent;
  color: var(--text-secondary);
  cursor: pointer;
  font: inherit;
  text-align: left;
  display: flex;
  align-items: center;
  min-height: 38px;
  padding: 8px 12px;
  text-decoration: none;
}
.section-entry strong { color: inherit; font-size: var(--ac-font-size-sm); font-weight: 560; }
.section-entry:hover, .section-entry.active {
  background: var(--workbench-sidebar-hover);
  color: var(--text-primary);
}
</style>
