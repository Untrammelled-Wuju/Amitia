<template>
  <div class="char-basic-settings">
    <div class="section-header">
      <div>
        <h3>基础设定</h3>
        <p class="section-desc">管理角色名称、简介、默认状态与基础提示词</p>
      </div>
    </div>

    <div class="basic-card">
      <div class="info-row">
        <div class="info-item">
          <label>角色名称</label>
          <el-input
            v-model="form.name"
            placeholder="角色名称"
            style="width: 220px"
            maxlength="128"
          />
        </div>
        <div class="info-item info-item-wide">
          <label>角色描述</label>
          <el-input
            v-model="form.description"
            placeholder="简要描述"
            style="width: 320px"
          />
        </div>
        <div class="info-item">
          <label>默认角色</label>
          <el-switch v-model="form.isDefault" @change="setAsDefault" />
        </div>
        <div v-if="charId" class="info-item">
          <label>角色 ID</label>
          <span class="char-id">{{ charId }}</span>
        </div>
      </div>

      <div class="action-row">
        <el-button :loading="promptLoading" @click="editCharPrompt">
          <el-icon><View /></el-icon> 修改角色提示词
        </el-button>
        <el-button type="primary" :loading="saving" @click="saveConfig">
          保存
        </el-button>
      </div>
    </div>

    <PromptEditorDialog
      v-model="showPromptEditor"
      v-model:editing-prompt="editingPrompt"
      :char-id="charId"
      :role-authority="promptAuthority"
      @saved="emit('updated')"
    />
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, watch, inject } from "vue";
import { ElMessage } from "element-plus";
import { View } from "@element-plus/icons-vue";
import { useApi } from "@/composables/useApi";
import { useCachedApi } from "@/composables/useCachedApi";
import { roleAuthorityConfig } from "@/runtime/role-authority";
import PromptEditorDialog from "./PromptEditorDialog.vue";

const props = defineProps<{
  character: Record<string, any> | null;
}>();

const emit = defineEmits<{
  (e: "updated"): void;
}>();

const { get, put } = useApi();
const { invalidateCache } = useCachedApi();
const refreshHealth = inject<() => void>("refreshHealth", () => {});

const charId = ref("");
const roleAuthority = ref("");
const promptAuthority = ref("");
const saving = ref(false);
const promptLoading = ref(false);
const showPromptEditor = ref(false);
const editingPrompt = ref("");

const form = reactive({
  name: "",
  description: "",
  isDefault: false,
});

function applyCharacter(data: Record<string, any> | null) {
  if (!data) {
    charId.value = "";
    roleAuthority.value = "";
    form.name = "";
    form.description = "";
    form.isDefault = false;
    return;
  }
  charId.value = String(data.id || "");
  roleAuthority.value = String(data.roleAuthority || "");
  form.name = String(data.name || "");
  form.description = String(data.description || "");
  form.isDefault = !!data.isDefault;
}

watch(
  () => props.character,
  (val) => applyCharacter(val),
  { immediate: true },
);

async function saveConfig() {
  if (saving.value || !charId.value) return;
  if (!form.name.trim()) {
    ElMessage.warning("请输入角色名称");
    return;
  }
  saving.value = true;
  try {
    await put<any>(
      `/api/characters/${charId.value}`,
      {
        name: form.name.trim(),
        description: form.description.trim(),
        isDefault: form.isDefault,
      },
      roleAuthorityConfig(roleAuthority.value),
    );
    invalidateCache("_api_characters");
    window.dispatchEvent(new CustomEvent("character-updated", { detail: { id: charId.value } }));
    emit("updated");
    ElMessage.success("保存成功");
  } catch (error) {
    console.error("[original-error]", error);
    ElMessage.error(error instanceof Error ? error.message : String(error));
  } finally {
    saving.value = false;
  }
}

async function setAsDefault(val: string | number | boolean) {
  const nextDefault = Boolean(val);
  if (!charId.value) return;
  try {
    await put<any>(
      `/api/characters/${charId.value}`,
      { isDefault: nextDefault },
      roleAuthorityConfig(roleAuthority.value),
    );
    ElMessage.success(nextDefault ? "已设为默认角色" : "已取消默认角色");
    if (nextDefault) {
      localStorage.setItem(
        "uai-default-char",
        JSON.stringify({
          id: charId.value,
          name: form.name,
          identity: form.description || "",
          updatedAt: Date.now(),
        }),
      );
    } else {
      localStorage.removeItem("uai-default-char");
    }
    invalidateCache("_api_characters");
    localStorage.removeItem("webchat-char-id");
    window.dispatchEvent(new CustomEvent("default-char-changed"));
    refreshHealth();
    emit("updated");
  } catch (error) {
    console.error("[original-error]", error);
    form.isDefault = !nextDefault;
    ElMessage.error(error instanceof Error ? error.message : String(error));
  }
}

async function editCharPrompt() {
  if (!charId.value) return;
  promptLoading.value = true;
  try {
    const char = await get<any>(`/api/characters/${charId.value}`);
    if (char?.roleAuthority !== roleAuthority.value) {
      throw new Error("角色数据归属已变化，请重新加载角色");
    }
    promptAuthority.value = String(char.roleAuthority || "");
    editingPrompt.value = String(char?.characterBase || "");
    showPromptEditor.value = true;
  } catch (error) {
    console.error("[original-error]", error);
    ElMessage.error(error instanceof Error ? error.message : String(error));
  } finally {
    promptLoading.value = false;
  }
}
</script>

<style scoped>
.char-basic-settings {
  padding: 20px 24px;
  max-width: 900px;
}

.section-header h3 {
  font-size: 18px;
  font-weight: 600;
  margin: 0 0 4px;
}

.section-desc {
  font-size: 13px;
  color: var(--ac-color-text-muted);
  margin: 0;
}

.basic-card {
  background: var(--ac-color-surface);
  border: 1px solid var(--ac-color-border-light);
  border-radius: var(--ac-radius-md);
  padding: 16px 18px;
  margin-top: 16px;
}

.info-row {
  display: flex;
  align-items: center;
  gap: 20px;
  flex-wrap: wrap;
}

.info-item {
  display: flex;
  align-items: center;
  gap: 8px;
}

.info-item label {
  font-size: 13px;
  color: var(--ac-color-text-secondary);
  white-space: nowrap;
}

.char-id {
  font-size: 12px;
  font-family: monospace;
  color: var(--ac-color-text-muted);
}

.action-row {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
  margin-top: 16px;
  padding-top: 12px;
  border-top: 1px solid var(--ac-color-border-light);
}
</style>
