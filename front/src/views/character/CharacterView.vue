<!--
SPDX-FileCopyrightText: 2026 彭旭
SPDX-License-Identifier: AGPL-3.0-only
-->
<template>
  <div class="character-page">
    <ExtensionPageHeader
      title="角色管理"
      description="创建、编辑、导入与导出角色，维护角色的基础设定。"
      parent-title="角色"
      parent-path="/characters"
      breadcrumb-label="角色页面层级"
      class="character-breadcrumb"
    />
    <div class="char-layout">
    <div class="char-sidebar">
      <div class="sidebar-header">
        <div class="sidebar-actions">
          <el-button size="small" @click="openTemplates">模板</el-button>
          <el-button size="small" @click="showImportDialog = true">导入</el-button>
          <el-button size="small" type="primary" @click="openCreate">+</el-button>
        </div>
        <el-radio-group
          v-if="roleScopeVisible"
          v-model="roleScope"
          size="small"
          class="role-scope-switch"
          @change="onRoleScopeChange"
        >
          <el-radio-button value="local">本机</el-radio-button>
          <el-radio-button value="center">统筹中心</el-radio-button>
        </el-radio-group>
      </div>
      <div class="char-list">
        <div
          v-for="c in characters"
          :key="c.id"
          class="char-item"
          :class="{ active: selectedId === String(c.id) }"
          @click="selectChar(c)"
        >
          <el-avatar
            :size="28"
            :src="c.avatar || undefined"
            style="flex-shrink: 0; margin-right: 6px"
            >{{ c.name?.charAt(0) }}</el-avatar
          >
          <div style="flex: 1; min-width: 0">
            <span class="char-name">{{ coreOwnershipLabel("角色", c.name) }}</span>
          </div>
        </div>
        <el-empty
          v-if="!characters.length"
          description="暂无角色"
          :image-size="40"
        />
      </div>
      <ExtensionSlot
        slot-id="character.sidebar.card"
        :context="characterExtensionContext"
        fallback="none"
        layout="stack"
        surface-role="sidebar"
      />
    </div>

    <div class="char-main">
      <template v-if="selectedId">
        <div class="detail-top">
          <h2>{{ selectedChar?.name }}</h2>
          <el-button size="small" @click="editCurrent">编辑</el-button>
          <el-button size="small" @click="copyCurrentCharacter">复制</el-button>
          <el-button size="small" @click="goToChatLogs">聊天记录</el-button>
          <el-button size="small" :loading="exportingPack" @click="exportCurrentCharacter">导出角色卡</el-button>
          <el-button size="small" type="danger" @click="deleteCurrent"
            >删除</el-button
          >
          <ExtensionSlot
            slot-id="character.detail.action"
            :context="characterExtensionContext"
            fallback="none"
            layout="inline"
            surface-role="header"
          />
        </div>
        <el-tabs
          :model-value="activeTab"
          @tab-change="onTabChange"
          type="border-card"
        >
          <el-tab-pane label="生活规则" name="life-rules">
            <AiCharacterSettingsView
              v-if="activeTab === 'life-rules'"
              :key="`life-${selectedId}`"
            />
          </el-tab-pane>
          <el-tab-pane label="拟态语音" name="voice">
            <CharacterVoiceView
              v-if="activeTab === 'voice'"
              :key="`voice-${selectedId}`"
            />
          </el-tab-pane>
          <el-tab-pane
            v-for="tab in characterExtensionTabs"
            :key="tab.contributionId"
            :label="tab.title"
            :name="tab.entryKey || tab.contributionId"
          >
            <ExtensionContributionRenderer
              v-if="activeTab === (tab.entryKey || tab.contributionId)"
              :key="selectedId + tab.contributionId"
              :contribution="tab"
              :context="characterExtensionContext"
              slot-id="character.detail.tab"
            />
          </el-tab-pane>
        </el-tabs>
      </template>
      <el-empty
        v-else
        description="左侧选择一个角色"
        :image-size="60"
        style="margin-top: 80px"
      />
    </div>

    <el-dialog
      v-model="showDialog"
      :title="editingId ? '编辑角色' : '创建角色'"
      width="640px"
    >
      <el-form :model="form" label-width="80px">
        <el-form-item v-if="!editingId" label="创建位置">
          <el-radio-group v-model="createTarget">
            <el-radio value="local">在本机创建角色</el-radio>
            <el-radio value="center">在统筹中心创建角色</el-radio>
          </el-radio-group>
          <div class="role-scope-hint">
            {{
              createTarget === "local"
                ? "角色与聊天数据只保存在本机，其他设备无法管理"
                : "角色与聊天数据保存在统筹中心，其他设备登录后可继续管理"
            }}
          </div>
        </el-form-item>
        <el-form-item label="头像">
          <div class="avatar-upload-row">
            <div
              class="avatar-preview"
              @click="triggerAvatarUpload"
              :title="form.avatar ? '点击更换头像' : '点击上传头像'"
            >
              <img
                v-if="form.avatar"
                :src="form.avatar"
                class="avatar-img"
                @error="onAvatarImgError"
              />
              <span v-else class="avatar-placeholder">+</span>
            </div>
            <input
              ref="avatarInputRef"
              type="file"
              accept="image/*"
              hidden
              @change="onAvatarFileChange"
            />
            <el-input
              v-model="form.avatar"
              placeholder="或输入URL"
              size="small"
              style="flex: 1"
            />
          </div>
        </el-form-item>
        <el-form-item label="名称"
          ><el-input v-model="form.name" maxlength="128" show-word-limit
        /></el-form-item>
        <el-form-item label="描述"
          ><el-input v-model="form.description" type="textarea" :rows="2"
        /></el-form-item>
        <el-form-item label="性格"
          ><el-input v-model="form.personality" type="textarea" :rows="3"
        /></el-form-item>
        <el-form-item label="身份设定">
          <el-input v-model="form.identity" type="textarea" :rows="2" />
        </el-form-item>
        <el-form-item label="说话风格">
          <el-input v-model="form.speakingStyle" type="textarea" :rows="2" />
        </el-form-item>
        <el-form-item label="关系风格">
          <el-input v-model="form.relationshipStyle" type="textarea" :rows="2" />
        </el-form-item>
        <el-form-item label="提示词">
          <el-input v-model="form.characterBase" type="textarea" :rows="4" />
        </el-form-item>
        <el-form-item label="边界规则">
          <el-input v-model="form.boundaryRules" type="textarea" :rows="3" />
        </el-form-item>
        <el-form-item label="基础 Prompt">
          <el-input v-model="form.basePrompt" type="textarea" :rows="3" />
        </el-form-item>

        <el-divider content-position="left">高级配置</el-divider>
        <el-form-item label="性格 JSON">
          <el-input v-model="form.personalityConfig" type="textarea" :rows="4" placeholder='{"openness": 50}' />
        </el-form-item>
        <el-form-item label="聊天风格">
          <el-input v-model="form.chatStyleConfig" type="textarea" :rows="4" placeholder="JSON 对象" />
        </el-form-item>
        <el-form-item label="场景规则">
          <el-input v-model="form.sceneRules" type="textarea" :rows="4" placeholder="JSON 对象" />
        </el-form-item>

        <el-divider content-position="left">语音配置</el-divider>

        <el-form-item label="TTS 配置">
          <el-select
            v-model="form.voiceConfigId"
            clearable
            placeholder="跟随当前全局配置"
            style="width: 100%"
          >
            <el-option label="跟随当前全局配置" value="" />
            <el-option
              v-for="cfg in voiceConfigs"
              :key="cfg.id"
              :label="cfg.isActive ? `${cfg.name}（当前默认）` : cfg.name"
              :value="String(cfg.id)"
            />
          </el-select>
        </el-form-item>

        <el-form-item label="音色模式">
          <el-radio-group v-model="form.voiceMode">
            <el-radio value="preset">预设音色</el-radio>
            <el-radio value="clone">复刻音色</el-radio>
          </el-radio-group>
        </el-form-item>

        <el-form-item v-if="form.voiceMode === 'preset'" label="音色">
          <el-select
            v-model="form.voiceType"
            style="width: 100%"
            filterable
            placeholder="选择音色"
            @change="onVoiceTypeChange"
          >
            <el-option
              v-for="v in voicePresets"
              :key="v.name"
              :label="v.label"
              :value="v.name"
            />
          </el-select>
        </el-form-item>

        <el-form-item v-else label="复刻音色">
          <el-select
            v-model="form.customVoiceId"
            filterable
            clearable
            placeholder="选择已复刻音色"
            style="width: 100%"
          >
            <el-option
              v-for="v in clonedVoices"
              :key="v.speakerId"
              :label="`${v.name} · ${v.speakerId}`"
              :value="v.speakerId"
            />
          </el-select>
          <div v-if="!clonedVoices.length" class="voice-inline-hint">
            暂无复刻音色。请先在角色语音页或语音模型配置页完成声音复刻。
          </div>
        </el-form-item>

        <el-form-item label="语速">
          <el-slider
            v-model="form.voiceSpeed"
            :min="0.5"
            :max="2.0"
            :step="0.1"
            show-input
            :format-tooltip="(v: number) => v.toFixed(1) + 'x'"
            style="width: 70%"
          />
        </el-form-item>
        <el-form-item label="音调">
          <el-slider
            v-model="form.voicePitch"
            :min="0.5"
            :max="2.0"
            :step="0.05"
            show-input
            :format-tooltip="(v: number) => v.toFixed(2) + 'x'"
            style="width: 70%"
          />
        </el-form-item>
        <el-form-item label="音量">
          <el-slider
            v-model="form.voiceVolume"
            :min="0.5"
            :max="2.0"
            :step="0.1"
            show-input
            style="width: 70%"
          />
        </el-form-item>
        <el-form-item label="情感">
          <el-select
            v-model="form.emotion"
            clearable
            placeholder="默认"
            :disabled="form.voiceMode !== 'preset' || !currentVoiceSupportsEmotion"
            style="width: 240px"
          >
            <el-option v-for="item in emotionOptions" :key="item.value" :label="item.label" :value="item.value" />
          </el-select>
        </el-form-item>
        <el-form-item label="情感强度" v-if="form.emotion">
          <el-slider v-model="form.emotionScale" :min="1" :max="5" :step="1" style="width: 70%" />
        </el-form-item>
        <el-form-item label="句尾静音">
          <el-slider
            v-model="form.silenceDuration"
            :min="0"
            :max="5000"
            :step="100"
            show-input
            style="width: 70%"
          />
        </el-form-item>
        <el-form-item label="试听">
          <el-button size="small" @click="testVoice" :loading="testingVoice">试听当前表单参数</el-button>
          <audio
            v-if="testAudioUrl"
            :src="testAudioUrl"
            controls
            autoplay
            style="width: 260px; margin-left: 10px; height: 30px"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="showDialog = false">取消</el-button>
        <el-button type="primary" @click="saveCharacter" :loading="saving"
          >保存</el-button
        >
      </template>
    </el-dialog>

    <TemplatePickerDialog
      v-model="showTemplateDialog"
      :templates="templates"
      :loading="templateLoading"
      @select="createFromTemplate"
    />

    <ImportPackDialog
      v-model="showImportDialog"
      v-model:pack-name="importPackName"
      v-model:confirm-text="importConfirmText"
      :preview="importPreview"
      :previewing="importPreviewing"
      :importing="importing"
      :history="packHistory"
      @preview="previewImport"
      @cancel-preview="cancelImportPreview"
      @confirm="confirmImportAndReload"
      @file-selected="setSelectedFile"
    />
    </div>
  </div>
</template>

<script setup lang="ts">
import { coreOwnershipLabel } from "@/runtime/ownership-label";
import { ref, reactive, computed, onMounted, watch, provide } from "vue";
import { useRouter, useRoute } from "vue-router";
import { ElMessage, ElMessageBox } from "element-plus";
import { apiClient } from "@/composables/useApi";
import {
  AiCharacterSettingsView,
  CharacterVoiceView,
} from "../../ui-index";
import ImportPackDialog from "@/views/character-config/components/ImportPackDialog.vue";
import TemplatePickerDialog from "@/views/character-config/components/TemplatePickerDialog.vue";
import ExtensionSlot from "@/components/extension/ExtensionSlot.vue";
import ExtensionContributionRenderer from "@/components/extension/ExtensionContributionRenderer.vue";
import ExtensionPageHeader from "@/views/extensions/components/ExtensionPageHeader.vue";
import type { TemplateItem } from "@/views/character-config/composables/types";
import { normalizeVoicePitchRatio } from "@/utils/voicePitch";
import { roleAuthorityConfig } from "@/runtime/role-authority";
import { getDeploymentConfig } from "@/runtime/runtime-adapter";
import {
  roleManagementTarget,
  withRoleTarget,
  type RoleManagementTarget,
} from "@/runtime/role-management-target";
import { useOwnedSpeech } from "@/composables/useOwnedSpeech";
import { useCharacterImportExport } from "@/views/character-config/composables/useCharacterImportExport";
import { useCharacterExtensionTabs } from "./composables/useCharacterExtensionTabs";

const router = useRouter();
const route = useRoute();
const selectedId = ref<string | null>(null);
const selectedChar = ref<any>(null);
const {
  exportingPack,
  showImportDialog,
  importPackName,
  importPreview,
  importPreviewing,
  importConfirmText,
  importing,
  packHistory,
  exportPack,
  previewImport,
  confirmImport,
  loadPackHistory,
  cancelImportPreview,
  setSelectedFile,
} = useCharacterImportExport();

const currentCharacterId = computed(() => selectedId.value);
provide("currentCharacterId", currentCharacterId);

function goToChatLogs() {
  if (!selectedId.value) return;
  router.push({ path: "/logs", query: { characterId: selectedId.value } });
}

async function exportCurrentCharacter() {
  if (!selectedId.value) return;
  await exportPack(selectedId.value, selectedChar.value?.name || "character");
}

async function confirmImportAndReload() {
  const result = await confirmImport();
  if (!result) return;
  await loadCharacters();
  const importedId = String(
    result?.characterId || result?.id || result?.character?.id || "",
  );
  const imported = importedId
    ? characters.value.find((item: any) => String(item.id) === importedId)
    : characters.value.at(-1);
  if (imported) selectChar(imported);
}

const characters = ref<any[]>([]);
const createTarget = ref<RoleManagementTarget>("local");
const roleScope = ref<RoleManagementTarget>("center");
const roleScopeVisible = ref(false);
const templates = ref<TemplateItem[]>([]);
const showTemplateDialog = ref(false);
const templateLoading = ref(false);
const showDialog = ref(false);
const editingId = ref<string | null>(null);
const editorAuthority = ref("");
const collectionAuthority = ref("");
const saving = ref(false);
const voicePresets = ref<any[]>([]);
const voiceConfigs = ref<any[]>([]);
const clonedVoices = ref<any[]>([]);
const emotionOptions = [
  { value: "happy", label: "开心" },
  { value: "sad", label: "悲伤" },
  { value: "angry", label: "愤怒" },
  { value: "fearful", label: "恐惧" },
  { value: "surprised", label: "惊讶" },
  { value: "neutral", label: "中性" },
];
const avatarInputRef = ref<HTMLInputElement>();

function triggerAvatarUpload() {
  avatarInputRef.value?.click();
}
function onAvatarFileChange(e: Event) {
  const input = e.target as HTMLInputElement;
  const file = input.files?.[0];
  if (!file) return;
  if (!file.type.startsWith("image/")) {
    ElMessage.warning("请选择图片文件");
    return;
  }
  const reader = new FileReader();
  reader.onload = () => {
    form.avatar = reader.result as string;
  };
  reader.readAsDataURL(file);
  input.value = "";
}
function onAvatarImgError(e: Event) {
  const img = e.target as HTMLImageElement;
  img.style.display = "none";
}
const currentVoiceSupportsEmotion = computed(() => {
  const v = voicePresets.value.find((p: any) => p.name === form.voiceType);
  return v?.supportsEmotion ?? false;
});

const form = reactive({
  name: "",
  description: "",
  personality: "",
  avatar: "",
  identity: "",
  speakingStyle: "",
  relationshipStyle: "",
  characterBase: "",
  boundaryRules: "",
  basePrompt: "",
  personalityConfig: "{}",
  chatStyleConfig: "{}",
  sceneRules: "{}",
  voiceMode: "preset",
  voiceConfigId: "",
  voiceType: "zh_female_vv_uranus_bigtts",
  voiceSpeed: 1.0,
  voicePitch: 1.0,
  voiceVolume: 1.0,
  customVoiceId: "",
  emotion: "",
  emotionScale: 0,
  silenceDuration: 0,
});

const testingVoice = ref(false);
const testAudioUrl = ref("");

const activeTab = computed(() => {
  const p = route.path;
  if (p.endsWith("/voice")) return "voice";
  if (route.name === "characterExtensionTab") return String(route.params.extensionTab);
  return "life-rules";
});

const characterExtensionContext = computed(() => ({
  characterId: selectedId.value,
  characterName: selectedChar.value?.name ?? "",
  activeTab: activeTab.value,
  surface: "character-detail",
}));
const { tabs: characterExtensionTabs } = useCharacterExtensionTabs(characterExtensionContext);

async function authorityFor(target: RoleManagementTarget): Promise<string> {
  const response = await apiClient.get("/api/characters/authority", {
    headers: withRoleTarget(undefined, target),
  });
  const value = String(response.data?.roleAuthority || "");
  roleAuthorityConfig(value);
  return value;
}

async function onRoleScopeChange(value: string | number | boolean | undefined) {
  const target = (value === "center" ? "center" : "local") as RoleManagementTarget;
  roleManagementTarget.value = target;
  roleScope.value = target;
  await loadCharacters();
}

onMounted(async () => {
  try {
    roleScopeVisible.value = (await getDeploymentConfig()).mode === "cloud";
  } catch (error) {
    console.error("[original-error]", error);
  }
  roleScope.value = roleManagementTarget.value || (roleScopeVisible.value ? "center" : "local");
  const settled = await Promise.allSettled([loadPackHistory(), loadTemplates()]);
  for (const result of settled) {
    if (result.status === "rejected") console.error("[original-error]", result.reason);
  }
  await loadVoices();
  await loadCharacters();
  const id = route.params.id as string;
  if (id) {
    selectedId.value = id;
    const c = characters.value.find((x: any) => String(x.id) === id);
    if (c) selectedChar.value = c;
  }
});

watch(
  () => characters.value,
  () => {
    const id = route.params.id as string;
    if (id) {
      const c = characters.value.find((x: any) => String(x.id) === id);
      if (c) selectedChar.value = c;
    }
  },
);


async function loadTemplates() {
  templateLoading.value = true;
  try {
    const r = await apiClient.get("/api/character-templates");
    const data = r.data?.data || r.data || [];
    templates.value = Array.isArray(data) ? data : [];
  } catch (error) {
  console.error("[original-error]", error);
templates.value = [];
  } finally {
    templateLoading.value = false;
  }
}

async function openTemplates() {
  if (!templates.value.length) await loadTemplates();
  showTemplateDialog.value = true;
}

async function createFromTemplate(tpl: TemplateItem) {
  try {
    const r = await apiClient.post(`/api/character-templates/${tpl.id}/create-character`, { name: tpl.name }, roleAuthorityConfig((tpl as any).roleAuthority));
    const created = r.data?.data || r.data;
    showTemplateDialog.value = false;
    await loadCharacters();
    const id = String(created?.id || created?.characterId || "");
    const target = characters.value.find((c: any) => String(c.id) === id) || created;
    if (target?.id) selectChar(target);
    ElMessage.success("已从模板创建角色");
  } catch (err: any) {
    ElMessage.error(err?.message || "从模板创建失败");
  }
}

async function loadVoices() {
  const [presetsResult, configsResult, clonesResult] = await Promise.allSettled([
    apiClient.get("/api/tts/voices"),
    apiClient.get("/api/tts/config-summaries"),
    apiClient.get("/api/tts/voice-clones"),
  ]);
  if (presetsResult.status === "fulfilled") {
    const data = presetsResult.value.data?.data || presetsResult.value.data;
    voicePresets.value = Array.isArray(data) ? data : [];
  } else {
    voicePresets.value = [];
    ElMessage.error(presetsResult.reason instanceof Error ? presetsResult.reason.message : String(presetsResult.reason));
  }
  if (configsResult.status === "fulfilled") {
    const data = configsResult.value.data?.data || configsResult.value.data;
    voiceConfigs.value = Array.isArray(data) ? data : [];
  } else {
    voiceConfigs.value = [];
    ElMessage.error(configsResult.reason instanceof Error ? configsResult.reason.message : String(configsResult.reason));
  }
  if (clonesResult.status === "fulfilled") {
    const data = clonesResult.value.data?.data || clonesResult.value.data;
    clonedVoices.value = Array.isArray(data) ? data : [];
  } else {
    clonedVoices.value = [];
    ElMessage.error(clonesResult.reason instanceof Error ? clonesResult.reason.message : String(clonesResult.reason));
  }
}

async function loadCharacters() {
  try {
    const authorityResponse = await apiClient.get("/api/characters/authority");
    const authority = authorityResponse.data?.roleAuthority || "";
    roleAuthorityConfig(authority);
    const r = await apiClient.get("/api/characters");
    const rows = r.data?.data || r.data || [];
    if (!Array.isArray(rows) || rows.some((row: any) => row.roleAuthority !== authority)) throw new Error("角色数据归属已变化，请重新加载");
    collectionAuthority.value = authority;
    characters.value = rows;
  } catch (error) {
  console.error("[original-error]", error);
collectionAuthority.value = "";
  }
}

function selectChar(c: any) {
  selectedId.value = String(c.id);
  selectedChar.value = c;
  router.push(`/character/${c.id}/life-rules`);
}

function onTabChange(tab: string) {
  if (!selectedId.value) return;
  if (tab === "voice" || tab === "life-rules") {
    router.push({ name: "characterTab", params: { id: selectedId.value, tab } });
    return;
  }
  router.push({ name: "characterExtensionTab", params: { id: selectedId.value, extensionTab: tab } });
}

function openCreate() {
  if (saving.value) return;
  editorAuthority.value = collectionAuthority.value;
  editingId.value = null;
  createTarget.value = "local";
  form.name = "";
  form.description = "";
  form.personality = "";
  form.avatar = "";
  form.identity = "";
  form.speakingStyle = "";
  form.relationshipStyle = "";
  form.characterBase = "";
  form.boundaryRules = "";
  form.basePrompt = "";
  form.personalityConfig = "{}";
  form.chatStyleConfig = "{}";
  form.sceneRules = "{}";
  form.voiceMode = "preset";
  form.voiceConfigId = "";
  form.voiceType = "zh_female_vv_uranus_bigtts";
  form.voiceSpeed = 1.0;
  form.voicePitch = 1.0;
  form.voiceVolume = 1.0;
  form.customVoiceId = "";
  form.emotion = "";
  form.emotionScale = 0;
  form.silenceDuration = 0;
  showDialog.value = true;
}

function editCurrent() {
  if (saving.value) return;
  if (!selectedChar.value) return;
  editingId.value = selectedChar.value.id;
  editorAuthority.value = selectedChar.value.roleAuthority || "";
  form.name = selectedChar.value.name || "";
  form.description = selectedChar.value.description || "";
  form.avatar = selectedChar.value.avatar || "";
  form.personality = selectedChar.value.personality || "";
  form.identity = selectedChar.value.identity || "";
  form.speakingStyle = selectedChar.value.speakingStyle || "";
  form.relationshipStyle = selectedChar.value.relationshipStyle || "";
  form.characterBase = selectedChar.value.characterBase || "";
  form.boundaryRules = selectedChar.value.boundaryRules || "";
  form.basePrompt = selectedChar.value.basePrompt || "";
  form.personalityConfig = prettyJson(selectedChar.value.personalityConfig);
  form.chatStyleConfig = prettyJson(selectedChar.value.chatStyleConfig);
  form.sceneRules = prettyJson(selectedChar.value.sceneRules);
  form.voiceMode = selectedChar.value.voiceMode || (selectedChar.value.customVoiceId ? "clone" : "preset");
  form.voiceConfigId = selectedChar.value.voiceConfigId ? String(selectedChar.value.voiceConfigId) : "";
  form.voiceType = selectedChar.value.voiceType || "zh_female_vv_uranus_bigtts";
  form.voiceSpeed = selectedChar.value.voiceSpeed ?? 1.0;
  form.voicePitch = normalizeVoicePitchRatio(selectedChar.value.voicePitch);
  form.voiceVolume = selectedChar.value.voiceVolume ?? 1.0;
  form.customVoiceId = selectedChar.value.customVoiceId || "";
  form.emotion = selectedChar.value.emotion || "";
  form.emotionScale = selectedChar.value.emotionScale ?? 0;
  form.silenceDuration = selectedChar.value.silenceDuration ?? 0;
  showDialog.value = true;
}


function prettyJson(value: unknown): string {
  if (value == null || value === "") return "{}";
  try {
    const parsed = typeof value === "string" ? JSON.parse(value) : value;
    return JSON.stringify(parsed ?? {}, null, 2);
  } catch (error) {
  console.error("[original-error]", error);
return String(value);
  }
}

function parseJsonObject(value: string, label: string): Record<string, unknown> {
  try {
    const parsed = JSON.parse(value || "{}");
    if (!parsed || Array.isArray(parsed) || typeof parsed !== "object") {
      throw new Error(`${label} 必须是 JSON 对象`);
    }
    return parsed as Record<string, unknown>;
  } catch (err: any) {
    throw new Error(err?.message?.includes(label) ? err.message : `${label} JSON 格式错误`);
  }
}

function copyCurrentCharacter() {
  if (saving.value) return;
  if (!selectedChar.value) return;
  const source = selectedChar.value;
  openCreate();
  editorAuthority.value = source.roleAuthority || "";
  form.name = `${source.name || "角色"} (副本)`;
  form.avatar = source.avatar || "";
  form.description = source.description || "";
  form.identity = source.identity || "";
  form.personality = source.personality || "";
  form.speakingStyle = source.speakingStyle || "";
  form.relationshipStyle = source.relationshipStyle || "";
  form.characterBase = source.characterBase || "";
  form.boundaryRules = source.boundaryRules || "";
  form.basePrompt = source.basePrompt || "";
  form.personalityConfig = prettyJson(source.personalityConfig);
  form.chatStyleConfig = prettyJson(source.chatStyleConfig);
  form.sceneRules = prettyJson(source.sceneRules);
  form.voiceMode = source.voiceMode || (source.customVoiceId ? "clone" : "preset");
  form.voiceConfigId = source.voiceConfigId ? String(source.voiceConfigId) : "";
  form.voiceType = source.voiceType || "zh_female_vv_uranus_bigtts";
  form.voiceSpeed = source.voiceSpeed ?? 1.0;
  form.voicePitch = normalizeVoicePitchRatio(source.voicePitch);
  form.voiceVolume = source.voiceVolume ?? 1.0;
  form.customVoiceId = source.customVoiceId || "";
  form.emotion = source.emotion || "";
  form.emotionScale = source.emotionScale ?? 0;
  form.silenceDuration = source.silenceDuration ?? 0;
  ElMessage.success("已复制角色配置，请保存为新角色");
}

function onVoiceTypeChange() {
  const v = voicePresets.value.find((p: any) => p.name === form.voiceType);
  if (v) {
    if (v.supportsEmotion) {
      if (!form.emotion) form.emotion = "happy";
    } else {
      form.emotion = "";
    }
  }
}

async function testVoice() {
  testingVoice.value = true;
  testAudioUrl.value = "";
  try {
    const characterId = editingId.value || selectedId.value || undefined;
    const ownedUrl = await ownedSpeech.synthesizeIfBound("你好，我是你的AI伙伴", characterId, form.voiceMode === "clone" ? form.customVoiceId : undefined);
    if (ownedUrl) {
      testAudioUrl.value = ownedUrl;
      ElMessage.info("当前试听使用已保存角色的音色设置，修改后请先保存角色");
      return;
    }
    const payload = form.voiceMode === "clone"
      ? { text: "你好，我是你的AI伙伴" }
      : {
          voiceConfigId: form.voiceConfigId || "",
          voiceType: form.voiceType,
          text: "你好，我是你的AI伙伴",
          speed: form.voiceSpeed,
          pitch: normalizeVoicePitchRatio(form.voicePitch),
          volume: form.voiceVolume,
          emotion: form.emotion || "",
          emotionScale: form.emotionScale || 0,
          silenceDuration: form.silenceDuration || 0,
        };
    if (form.voiceMode === "clone" && !form.customVoiceId) {
      ElMessage.warning("请先选择复刻音色");
      return;
    }
    const res = await apiClient.post(
      form.voiceMode === "clone"
        ? `/api/tts/voice-clones/${encodeURIComponent(form.customVoiceId)}/preview`
        : "/api/tts/preview",
      payload,
    );
    const json: any = res.data;
    testAudioUrl.value = json?.audioUrl || json?.data?.audioUrl || "";
    if (!testAudioUrl.value) ElMessage.warning("未获取到试听音频");
  } catch (err: any) {
    ElMessage.error(err?.message || "试听失败");
  } finally {
    testingVoice.value = false;
  }
}

const ownedSpeech = useOwnedSpeech(() => { testAudioUrl.value = ""; });

async function saveCharacter() {
  if (saving.value) return;
  saving.value = true;
  try {
    if (!form.name.trim()) {
      ElMessage.warning("请输入角色名称");
      return;
    }
    if (form.voiceMode === "clone" && !form.customVoiceId.trim()) {
      ElMessage.warning("请选择复刻音色");
      return;
    }
    const personalityConfig = parseJsonObject(form.personalityConfig, "性格配置");
    parseJsonObject(form.chatStyleConfig, "聊天风格配置");
    parseJsonObject(form.sceneRules, "场景规则");
    const payload: any = {
      name: form.name,
      avatar: form.avatar,
      description: form.description,
      personality: form.personality,
      identity: form.identity,
      speakingStyle: form.speakingStyle,
      relationshipStyle: form.relationshipStyle,
      characterBase: form.characterBase,
      boundaryRules: form.boundaryRules,
      basePrompt: form.basePrompt,
      personalityConfig,
      chatStyleConfig: form.chatStyleConfig || "{}",
      sceneRules: form.sceneRules || "{}",
      voiceMode: form.voiceMode,
      voiceConfigId: form.voiceConfigId || "",
      voiceType: form.voiceType,
      voiceSpeed: form.voiceSpeed,
      voicePitch: normalizeVoicePitchRatio(form.voicePitch),
      voiceVolume: form.voiceVolume,
      customVoiceId: form.customVoiceId,
      emotion: form.emotion || "",
      emotionScale: form.emotionScale || 0,
      silenceDuration: form.silenceDuration || 0,
    };

    if (editingId.value) {
      await apiClient.put(`/api/characters/${editingId.value}`, payload, roleAuthorityConfig(editorAuthority.value));
    } else {
      const target = createTarget.value;
      roleManagementTarget.value = target;
      roleScope.value = target;
      const authority = await authorityFor(target);
      const r = await apiClient.post("/api/characters", payload, {
        headers: withRoleTarget(roleAuthorityConfig(authority).headers, target),
      });
      const created = r.data?.data || r.data;
      if (created) {
        selectedId.value = String(created.id);
        selectedChar.value = created;
        router.push(`/character/${created.id}/life-rules`);
      }
    }
    ElMessage.success("已保存");
    showDialog.value = false;
    await loadCharacters();
    window.dispatchEvent(
      new CustomEvent("character-updated", {
        detail: {
          id: editingId.value || selectedId.value,
          avatar: form.avatar,
        },
      }),
    );
  } catch (err: any) {
    ElMessage.error(err?.message || "保存失败");
  } finally {
    saving.value = false;
  }
}

async function deleteCurrent() {
  if (!selectedChar.value) return;
  const target = { ...selectedChar.value };
  try {
    await ElMessageBox.confirm(
      "确定删除「" + selectedChar.value.name + "」？",
      "确认",
      { type: "warning" },
    );
    await apiClient.delete(`/api/characters/${target.id}`, roleAuthorityConfig(target.roleAuthority));
    ElMessage.success("已删除");
    selectedId.value = null;
    selectedChar.value = null;
    router.push("/character");
    await loadCharacters();
  } catch (err: any) {
    if (err !== "cancel" && err !== "close") ElMessage.error(err?.response?.data?.message || err?.message || "角色删除失败，请重新加载后重试");
  }
}
</script>

<style scoped>
.memory-scope-setting { display: flex; flex-wrap: wrap; align-items: center; gap: 12px; }
.memory-scope-setting span { color: var(--ac-color-text-secondary); font-size: var(--ac-font-size-sm); line-height: 1.6; }
.avatar-upload-row {
  display: flex;
  align-items: center;
  gap: 8px;
}
.avatar-preview {
  width: 64px;
  height: 64px;
  border-radius: 50%;
  border: 2px dashed var(--ac-color-border);
  display: flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  overflow: hidden;
  flex-shrink: 0;
  background: var(--ac-color-surface);
  transition: border-color 0.2s;
}
.avatar-preview:hover {
  border-color: var(--ac-color-primary);
}
.avatar-img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}
.avatar-placeholder {
  font-size: 28px;
  color: var(--ac-color-text-muted);
}
.character-page {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
}
.character-breadcrumb {
  flex-shrink: 0;
  padding: 20px 24px 16px;
}
.char-layout {
  display: flex;
  flex: 1;
  min-height: 0;
  gap: 0;
}
.char-sidebar {
  width: 200px;
  flex-shrink: 0;
  border-right: 1px solid var(--el-border-color-light);
  background: var(--el-bg-color);
  display: flex;
  flex-direction: column;
}
.sidebar-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 8px;
  padding: 12px;
  border-bottom: 1px solid var(--el-border-color-lighter);
}
.sidebar-actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  width: 100%;
}
.role-scope-switch { width: 100%; }
.role-scope-switch :deep(.el-radio-button) { flex: 1; }
.role-scope-switch :deep(.el-radio-button__inner) { width: 100%; }
.role-scope-hint {
  width: 100%;
  margin-top: 4px;
  font-size: 12px;
  line-height: 1.5;
  color: var(--el-text-color-secondary);
}
.sidebar-actions :deep(.el-button + .el-button) {
  margin-left: 0;
}

.char-list {
  flex: 1;
  overflow-y: auto;
  padding: 4px;
}
.char-item {
  padding: 10px 12px;
  cursor: pointer;
  border-radius: 6px;
  margin: 2px 0;
  display: flex;
  align-items: center;
  gap: 8px;
  transition: background 0.15s;
}
.char-item:hover {
  background: var(--el-fill-color-light);
}
.char-item.active {
  background: var(--el-color-primary-light-9);
}
.char-name {
  font-size: 14px;
  font-weight: 500;
}
.char-main {
  flex: 1;
  overflow-y: auto;
  padding: 16px 20px;
}
.detail-top {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-bottom: 12px;
}
.detail-top h2 {
  font-size: 18px;
  font-weight: 600;
  margin: 0;
  flex: 1;
}

.voice-inline-hint {
  margin-top: 6px;
  font-size: 11px;
  color: var(--ac-color-text-muted);
}
</style>
