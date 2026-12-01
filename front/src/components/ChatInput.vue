<!--
SPDX-FileCopyrightText: 2026 彭旭
SPDX-License-Identifier: AGPL-3.0-only
-->
<template>
  <div class="chat-input-bar">
    <input
      ref="genericFileInputRef"
      type="file"
      multiple
      class="hidden-input"
      @change="handleGenericFileInput"
    />

        <div class="composer-stack" data-amitia-ui="chat.composer" data-amitia-surface="chat.composer">
      <div v-if="preferenceError != null" class="chat-input-preference-error" role="alert">
        <p>无法确认回车发送设置，请使用发送按钮，或重新加载设置。</p>
        <details><summary>查看原始错误</summary><pre>{{ originalErrorText(preferenceError) }}</pre></details>
        <button type="button" @click="reloadPreference">重新加载设置</button>
      </div>
      <ComposerCommandPalette
        v-if="!voiceMode && slashMenuOpen"
        :mode="pickerMode"
        :query="slashQuery"
        :skills="filteredSlashSkills"
        :members="filteredMentionMembers"
        :selected-skill-names="selectedSkillNames"
        :active-index="slashActiveIndex"
        :loading="skillsLoading"
        :loading-more="skillsLoadingMore"
        :has-more="skillsHasMore"
        @update:active-index="slashActiveIndex = $event"
        @upload="openGenericFilePicker"
        @select-skill="choosePickerSkill"
        @select-mention="selectMention"
        @load-more="loadAgentSkills(true)"
      />
      <ExtensionSlot
        slot-id="chat.composer.dock.top"
        :context="composerSlotContext"
        fallback="none"
        layout="stack"
        surface-role="composer"
      />
      <ExtensionSlot
        slot-id="chat.composer.bar"
        :context="composerSlotContext"
        fallback="default"
        layout="stack"
        surface-role="composer"
        bare
        render-fallback-while-scope-pending
      >
      <div ref="inputWrapperRef" class="input-wrapper" data-amitia-ui="chat.composer.surface">
        <ComposerExtensionHost
          v-if="characterId"
          :character-id="characterId"
          :conversation-id="conversationId"
          :channel="channel"
          :platform="env.platform"
          :host="env.host"
          :os="env.os"
          :conversation-state="generating ? 'generating' : 'idle'"
          :capabilities="hostCapabilities"
          :available-skills="agentSkillNames"
          :draft="text"
        />
        <div v-if="replyTarget" class="reply-preview-bar">
            <div class="reply-preview-content">
              <span class="reply-preview-label"
                >正在引用{{
                  replyTarget.role === "assistant" ? "" : "自己"
                }}：</span
              >
              <span class="reply-preview-excerpt" :class="{ 'is-expanded': replyPreviewExpanded }">{{ replyTargetExcerpt }}</span>
              <button v-if="replyTargetExcerpt.length > 30 || replyTargetExcerpt.includes('\n')" type="button" class="reply-preview-toggle" @click="replyPreviewExpanded = !replyPreviewExpanded">{{ replyPreviewExpanded ? '收起' : '展开' }}</button>
            </div>
            <el-button
              :icon="CloseBold"
              circle
              size="small"
              class="preview-remove"
              aria-label="取消引用"
              title="取消引用"
              @click="$emit('cancelReply')"
            />
          </div>

          <ExtensionSlot
            v-if="hasComposerContext"
            slot-id="chat.composer.attachments"
            :context="composerSlotContext"
            fallback="default"
            layout="stack"
            surface-role="composer"
            bare
            render-fallback-while-scope-pending
          >
          <div class="composer-context">
            <div
              v-for="attachment in pendingAttachments"
              :key="attachment.id"
              class="attachment-card"
              :class="`${attachment.kind}-attachment`"
              :data-amitia-ui="`chat.composer.attachment.${attachment.kind}`"
            >
              <span
                v-if="attachment.kind === 'image'"
                class="attachment-thumb"
                :style="{
                  backgroundImage: attachment.previewUrl
                    ? `url(${attachment.previewUrl})`
                    : undefined,
                }"
              ></span>
              <span v-else class="attachment-icon"
                ><el-icon
                  ><VideoCamera v-if="attachment.kind === 'video'" /><Document
                    v-else /></el-icon
              ></span>
              <span class="attachment-copy">
                <strong>{{ attachment.name }}</strong>
                <small>{{ attachmentSizeLabel(attachment.size) }}</small>
              </span>
              <button
                type="button"
                class="context-remove"
                :aria-label="`移除附件 ${attachment.name}`"
                @click="removePendingAttachment(attachment.id)"
              >
                <el-icon><CloseBold /></el-icon>
              </button>
            </div>

            <div
              v-for="name in selectedSkillNames"
              :key="name"
              class="skill-context-chip"
            >
              <el-icon><MagicStick /></el-icon>
              <span>${{ name }}</span>
              <button
                type="button"
                :aria-label="`移除技能 ${name}`"
                @click="removeSkill(name)"
              >
                <el-icon><CloseBold /></el-icon>
              </button>
            </div>
          </div>
          </ExtensionSlot>

          <div class="input-row">
          <div class="input-left-actions">
            <ExtensionSlot
              v-if="characterId"
              slot-id="chat.composer.left"
              :context="composerSlotContext"
              fallback="none"
              layout="inline"
              surface-role="composer"
            />
            <ComposerActionExtensionHost
              v-if="characterId"
              :character-id="characterId"
              :conversation-id="conversationId"
              :channel="channel"
              :platform="env.platform"
              :host="env.host"
              :os="env.os"
              :conversation-state="generating ? 'generating' : 'idle'"
              :capabilities="hostCapabilities"
              :draft="text"
            />
            <el-button :icon="Plus" circle size="small" class="add-btn" data-amitia-ui="chat.composer.add" :aria-disabled="isInputDisabled" title="上传文件或选择技能" aria-label="上传文件或选择技能" @click="isInputDisabled ? showInputUnavailable() : openComposerMenu()" />
            <ExtensionSlot
              slot-id="chat.composer.permission"
              :context="composerSlotContext"
              fallback="default"
              layout="inline"
              surface-role="composer"
            >
              <el-popover
                v-model:visible="permissionMenuOpen"
                placement="top-start"
                :width="280"
                trigger="click"
                :hide-after="0"
                :teleported="true"
                append-to="#amitia-overlay-root"
                popper-class="permission-picker-popper"
              >
              <template #reference>
                <button
                  type="button"
                  class="permission-trigger"
                  data-amitia-ui="chat.composer.permission"
                  :class="{ 'is-full-access': permissionMode === 'full_access' }"
                  :aria-disabled="isInputDisabled"
                  @click.capture="guardUnavailableInput($event)"
                  :aria-expanded="permissionMenuOpen"
                  aria-haspopup="menu"
                  :title="permissionLabel"
                >
                  <el-icon>
                    <Unlock v-if="permissionMode === 'full_access'" />
                    <Lock v-else />
                  </el-icon>
                  <span>{{ permissionLabel }}</span>
                </button>
              </template>
              <div class="permission-picker" role="menu">
                <div class="permission-picker-header">
                  <strong>工具权限</strong>
                  <small>权限模式仅影响从下一条消息开始的工具执行</small>
                </div>
                <button
                  type="button"
                  class="permission-option"
                  :class="{ 'is-selected': permissionMode !== 'full_access' }"
                  role="menuitemradio"
                  :aria-checked="permissionMode !== 'full_access'"
                  @click="selectPermissionMode('request_approval')"
                >
                  <span class="permission-option-icon"><el-icon><Lock /></el-icon></span>
                  <span class="permission-option-copy">
                    <strong>请求批准</strong>
                    <small>敏感工具执行前需要你批准</small>
                  </span>
                  <el-icon v-if="permissionMode !== 'full_access'" class="permission-check"><Check /></el-icon>
                </button>
                <button
                  type="button"
                  class="permission-option"
                  :class="{ 'is-selected': permissionMode === 'full_access' }"
                  role="menuitemradio"
                  :aria-checked="permissionMode === 'full_access'"
                  @click="selectPermissionMode('full_access')"
                >
                  <span class="permission-option-icon"><el-icon><Unlock /></el-icon></span>
                  <span class="permission-option-copy">
                    <strong>完全访问</strong>
                    <small>自动放行当前会话中可批准的工具操作</small>
                  </span>
                  <el-icon v-if="permissionMode === 'full_access'" class="permission-check"><Check /></el-icon>
                </button>
              </div>
              </el-popover>
            </ExtensionSlot>
            <el-popover
              v-if="supportsWorkspaceDirectory"
              v-model:visible="workspaceMenuOpen"
              placement="top-start"
              :width="320"
              trigger="click"
              :hide-after="0"
              :teleported="true"
              append-to="#amitia-overlay-root"
              popper-class="workspace-picker-popper"
              @show="refreshRecentWorkspaces"
            >
              <template #reference>
                <button
                  type="button"
                  class="workspace-trigger"
                  :class="{ 'has-workspace': !!currentWorkspace }"
                  :aria-disabled="workspaceLoading || isInputDisabled"
                  @click.capture="guardUnavailableInput($event, workspaceLoading ? '正在加载工作区，请稍后重试。' : '')"
                  title="选择项目"
                >
                  <el-icon><FolderOpened /></el-icon>
                  <span>{{ workspaceLabel }}</span>
                </button>
              </template>
              <div class="workspace-picker">
                <div class="workspace-picker-header">
                  <div>
                    <strong>项目</strong>
                    <small>项目内的全部工作区同时可用，相对路径使用主工作区</small>
                  </div>
                </div>
                <div v-if="recentWorkspaces.length" class="workspace-recent-list">
                  <button
                    v-for="workspace in recentWorkspaces"
                    :key="workspace.id"
                    type="button"
                    class="workspace-option"
                    :class="{
                      'is-selected': currentWorkspace?.workspaceId === workspace.id,
                      'is-unavailable': !workspace.available,
                    }"
                    :aria-disabled="workspaceLoading || !workspace.available || !!activeConversationId"
                    @click="handleWorkspaceSelect(workspace)"
                  >
                    <el-icon class="workspace-option-icon"><FolderOpened /></el-icon>
                    <span class="workspace-option-copy">
                      <strong>{{ workspace.name }}</strong>
                      <small>{{ workspace.available ? (workspace.rootUri ? '项目工作区' : '未添加文件夹') : (workspace.statusReason || '工作区不可用') }}</small>
                    </span>
                    <el-icon
                      v-if="currentWorkspace?.workspaceId === workspace.id"
                      class="workspace-selected-icon"
                    ><Check /></el-icon>
                  </button>
                </div>
                <div v-else class="workspace-empty">暂无项目</div>
                <div class="workspace-picker-divider"></div>
                <button
                  type="button"
                  class="workspace-action"
                  :disabled="workspaceLoading"
                  @click="handleChooseWorkspaceDirectory"
                >
                  <el-icon><FolderOpened /></el-icon>
                  <span>从文件夹新建项目…</span>
                </button>
                <button
                  v-if="currentWorkspace && !activeConversationId"
                  type="button"
                  class="workspace-action is-clear"
                  :disabled="workspaceLoading"
                  @click="handleClearWorkspace"
                >
                  <el-icon><CloseBold /></el-icon>
                  <span>取消项目选择</span>
                </button>
              </div>
            </el-popover>
          </div>

          <div class="input-body">
            <textarea
              v-show="!voiceMode"
              ref="inputRef"
              v-model="text"
              class="input-field"
              data-amitia-ui="chat.composer.input"
              placeholder="输入消息..."
              :readonly="isInputDisabled"
              :aria-disabled="isInputDisabled"
              @click="isInputDisabled && showInputUnavailable()"
              rows="1"
              :aria-expanded="slashMenuOpen"
              aria-haspopup="listbox"
              :aria-controls="slashMenuOpen ? 'composer-picker-list' : undefined"
              :aria-activedescendant="pickerActiveOptionId"
              @keydown="handleComposerKeydown"
              @input="handleComposerInput"
            />
            <button
              v-show="voiceMode"
              type="button"
              class="hold-voice-btn"
              :class="{ 'is-recording': holding }"
              :aria-disabled="isInputDisabled"
              @pointerdown.capture="guardUnavailableInput($event)"
              @keydown.capture="guardUnavailableInput($event)"
              @pointerdown.prevent="startHold"
              @pointerup.prevent="endHold"
              @pointercancel.prevent="cancelHold"
              @keydown.space.prevent="startHold"
              @keyup.space.prevent="endHold"
              @keydown.enter.prevent="startHold"
              @keyup.enter.prevent="endHold"
              @contextmenu.prevent
            >
              <span v-if="holding" class="hold-voice-label"
                ><span class="hold-voice-dot"></span>松开发送</span
              >
              <span v-else>按住说话</span>
            </button>

          </div>

                    <div class="input-actions">
            <ExtensionSlot
              slot-id="chat.composer.right"
              :context="composerSlotContext"
              fallback="none"
              layout="inline"
              surface-role="composer"
            />
            <ExtensionSlot
              slot-id="chat.composer.model"
              :context="composerSlotContext"
              fallback="default"
              layout="inline"
              surface-role="composer"
            >
              <el-popover
                v-model:visible="modelMenuOpen"
                placement="top-end"
                :width="260"
                trigger="click"
                :hide-after="0"
                :teleported="true"
                append-to="#amitia-overlay-root"
                popper-class="composer-model-popper"
                @hide="resetModelMenu"
              >
              <template #reference>
                <span
                  class="model-effort-trigger"
                  data-amitia-ui="chat.composer.model"
                  role="button"
                  tabindex="0"
                  aria-haspopup="dialog"
                  :aria-disabled="isInputDisabled"
                  @click.capture="guardUnavailableInput($event)"
                  @keydown.enter.prevent="modelMenuOpen = !modelMenuOpen"
                  @keydown.space.prevent="modelMenuOpen = !modelMenuOpen"
                >
                  <span v-if="isGroup && activeModelRole">{{ activeModelRole.name }} · </span>
                  <ExtensionSlot
                    slot-id="chat.composer.model.label"
                    :context="composerSlotContext"
                    fallback="default"
                    layout="inline"
                    surface-role="composer"
                    bare
                  >
                    <span>{{ selectedModelLabel }}</span>
                  </ExtensionSlot>
                  <span> · </span>
                  <span>{{ reasoningLabel }}</span>
                </span>
              </template>
              <div class="model-menu-viewport">
              <Transition name="model-menu-fade" mode="out-in">
                <div :key="modelMenuView" class="model-menu-page">
              <div v-if="modelMenuView === 'main'" class="model-effort-menu">
                <div v-if="modelRoles.length > 1" class="model-role-selector">
                  <div class="model-role-selector__label">选择角色</div>
                  <div class="model-role-selector__items">
                    <button
                      v-for="role in modelRoles"
                      :key="role.roleId"
                      type="button"
                      class="model-role-option"
                      :class="{ active: role.roleId === activeModelRoleId }"
                      @click="selectModelRole(role.roleId)"
                    >
                      <el-avatar :size="22" :src="role.avatar || undefined">
                        {{ role.name.slice(0, 1) }}
                      </el-avatar>
                      <span>{{ role.name }}</span>
                      <el-icon v-if="role.roleId === activeModelRoleId"><Check /></el-icon>
                    </button>
                  </div>
                </div>
                <div class="model-effort-row">
                  <span>强度</span>
                  <strong>{{ draftReasoningLabel }}</strong>
                </div>
                <button
                  type="button"
                  class="model-effort-row model-effort-row--button"
                  @click="openModelMenuPage('reasoning')"
                >
                  <span>思考</span>
                  <span class="model-effort-model">
                    {{ draftReasoningEnabled ? "支持" : "不支持" }}
                    <el-icon><ArrowRight /></el-icon>
                  </span>
                </button>
                <button
                  type="button"
                  class="model-effort-row model-effort-row--button"
                  @click="openModelMenuPage('models')"
                >
                  <span>模型</span>
                  <span class="model-effort-model">
                    {{ selectedModelLabel }}
                    <el-icon><ArrowRight /></el-icon>
                  </span>
                </button>
                <div class="model-effort-slider">
                  <div
                    class="model-effort-slider-track"
                    :class="{ disabled: !draftReasoningEnabled }"
                    :tabindex="draftReasoningEnabled ? undefined : 0"
                    :role="draftReasoningEnabled ? undefined : 'button'"
                    :aria-label="draftReasoningEnabled ? undefined : '思考强度不可用，请先开启思考模式'"
                    @click.capture="explainReasoningUnavailable"
                    @keydown.enter="explainReasoningUnavailable"
                    @keydown.space="explainReasoningUnavailable"
                  >
                    <div class="model-effort-track-range">
                      <div class="model-effort-track-base"></div>
                      <div
                        class="model-effort-track-active"
                        :class="{ 'is-empty': draftReasoningLevel === 0 }"
                        :style="{ width: reasoningActiveWidth }"
                      ></div>
                    </div>
                    <div class="model-effort-markers" aria-hidden="true">
                      <span
                        v-for="index in 4"
                        :key="index"
                        :class="{ active: draftReasoningValue >= index - 1 }"
                        :style="{
                          left: reasoningMarkerOffsets[index - 1],
                        }"
                      ></span>
                    </div>
                    <el-slider
                      class="model-effort-range"
                      v-model="draftReasoningValue"
                      :min="0"
                      :max="3"
                      :step="1"
                      :show-tooltip="false"
                      :disabled="!draftReasoningEnabled"
                      @input="previewReasoningIndex"
                      @change="applyReasoningIndex"
                    />
                  </div>
                  <div class="model-effort-labels">
                    <span>低</span><span>中</span><span>高</span><span>极高</span>
                  </div>
                  <div v-if="!draftReasoningEnabled" class="model-effort-hint">
                    请先在思考模式中选择“支持”
                  </div>
                </div>
                <ExtensionSlot
                  slot-id="chat.composer.model.options"
                  :context="composerSlotContext"
                  fallback="none"
                  layout="stack"
                  surface-role="composer"
                />
              </div>
              <div
                v-else-if="modelMenuView === 'reasoning'"
                class="model-list-panel"
              >
                <div class="model-list-header">
                  <button
                    type="button"
                    aria-label="返回"
                    @click="backModelMenuPage"
                  >
                    <el-icon><ArrowLeft /></el-icon>
                  </button>
                  <strong>选择思考模式</strong>
                </div>
                <button
                  v-for="option in reasoningModeOptions"
                  :key="String(option.value)"
                  type="button"
                  class="model-list-item"
                  :class="{ active: draftReasoningEnabled === option.value }"
                  @click="selectReasoningEnabled(option.value)"
                >
                  <span>
                    <strong>{{ option.label }}</strong>
                    <small>{{ option.description }}</small>
                  </span>
                  <el-icon
                    v-if="draftReasoningEnabled === option.value"
                  >
                    <Check />
                  </el-icon>
                </button>
              </div>
              <div v-else class="model-list-panel">
                <div class="model-list-header">
                  <button type="button" aria-label="返回" @click="backModelMenuPage">
                    <el-icon><ArrowLeft /></el-icon>
                  </button>
                  <strong>选择模型</strong>
                </div>
                <button
                  v-for="model in llmModels"
                  :key="model.id"
                  type="button"
                  class="model-list-item"
                  :class="{ active: model.id === selectedModelId }"
                  @click="selectModel(model)"
                >
                  <span>
                    <strong>{{ model.name || model.modelName }}</strong>
                    <small>{{ model.modelName }} · {{ providerLabel(model) }}</small>
                  </span>
                  <el-icon v-if="model.id === selectedModelId"><Check /></el-icon>
                </button>
              </div>
                </div>
              </Transition>
              </div>
              </el-popover>
            </ExtensionSlot>
            <el-button
              v-if="generating && hasSendableContent"
              type="danger" circle size="small" title="停止生成" aria-label="停止生成" @click="$emit('stop')"
            ><span class="composer-stop-square"></span></el-button>
            <el-button
              v-if="!generating && (voiceMode || !hasSendableContent)"
              circle
              size="small"
              class="voice-mode-toggle"
              :class="{ 'is-voice-mode': voiceMode }"
              :aria-disabled="isInputDisabled"
              @click="isInputDisabled ? showInputUnavailable() : toggleVoiceMode()"
              :title="voiceMode ? '切换到文字输入' : '切换到语音输入'"
              :aria-label="voiceMode ? '切换到文字输入' : '切换到语音输入'"
            >
              <el-icon v-if="voiceMode">
                <Keyboard />
              </el-icon>
              <el-icon v-else><Microphone /></el-icon>
            </el-button>
            <el-button
              v-else
              :type="generating && !hasSendableContent ? 'danger' : 'primary'"
              circle
              size="small"
              :aria-disabled="
                !(generating && !hasSendableContent) &&
                (isInputDisabled ||
                  !hasSendableContent ||
                  (isSubmitting && !generating))
              "
              @click="generating && !hasSendableContent ? $emit('stop') : handleSendClick()"
              data-amitia-ui="chat.composer.send"
              :title="generating && !hasSendableContent ? '停止生成' : (generating ? '加入队列' : (preferenceError == null && sendOnEnter ? '发送 (Enter)' : '发送'))"
              :aria-label="generating && !hasSendableContent ? '停止生成' : (generating ? '加入队列' : '发送消息')"
            >
              <span v-if="generating && !hasSendableContent" class="composer-stop-square"></span>
              <el-icon v-else class="composer-send-arrow"><Top /></el-icon>
            </el-button>
          </div>
          </div>
          <ExtensionSlot
            slot-id="chat.composer.overlay"
            :context="composerSlotContext"
            fallback="none"
            layout="stack"
            surface-role="composer"
          />

      </div>
      </ExtensionSlot>
      <ExtensionSlot
        slot-id="chat.composer.dock.bottom"
        :context="composerSlotContext"
        fallback="none"
        layout="stack"
        surface-role="composer"
      />
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from "vue";
import { ElMessage } from "element-plus";
import {
  ArrowDown,
  ArrowLeft,
  ArrowRight,
  Check,
  CloseBold,
  Document,
  MagicStick,
  Keyboard,
  Microphone,
  Plus,
  Top,
  VideoCamera,
  FolderOpened,
  Lock,
  Unlock,
} from "@element-plus/icons-vue";
import { useTextInput } from "../composables/useTextInput";
import { useChatInputPreference, shouldEnterSend } from "../composables/useChatInputPreference";
import { originalErrorText } from "../runtime/original-error";
import { convertImageToPng, isVisionImageTypeSupported } from "../composables/useMediaUpload";
import { ownedAttachmentKindOf } from "@/runtime/device-owned-attachments";
import { useVoiceInput } from "../composables/useVoiceInput";
import { fetchAgentSkills } from "../views/extensions/api";
import type { AgentSkillDefinition } from "../views/extensions/types";
import type { OwnedGroupMember } from "@/runtime/device-owned-chat";
import { resolveHostEnvironment } from "@/composables/useHostEnvironment";
import ComposerExtensionHost from "./extension/chat/ComposerExtensionHost.vue";
import ComposerActionExtensionHost from "./extension/chat/ComposerActionExtensionHost.vue";
import ComposerCommandPalette from "./ComposerCommandPalette.vue";
import ExtensionSlot from "./extension/ExtensionSlot.vue";
import {
  useConversationWorkspace,
  type WorkspaceMountSummary,
} from "../composables/useConversationWorkspace";

const env = resolveHostEnvironment();
const { sendOnEnter, preferenceError, reloadPreference } = useChatInputPreference();
const props = withDefaults(defineProps<{
  disabled?: boolean;
  disabledReason?: string;
  sending?: boolean;
  generating?: boolean;
  isSubmitting?: boolean;
  callActive?: boolean;
  replyTarget?: any;
  characterId?: string;
  conversationId?: string;
  channel?: string;
  isGroup?: boolean;
  groupMembers?: OwnedGroupMember[];
  roleModelConfigs?: Array<{
    roleId: string;
    memberId?: string;
    name: string;
    avatar?: string;
    modelConfigId?: number;
    reasoningEffort?: string;
    reasoningEnabled?: number;
  }>;
  models?: any[];
  selectedModelId?: number;
  reasoningEffort?: string;
  supportsReasoning?: boolean;
  reasoningEnabled?: boolean;
  permissionMode?: string;
  modelPreviewChange?: (
    modelId: number,
    reasoningEffort: string,
    reasoningEnabled: boolean,
  ) => void;
  modelCommitChange?: (
    modelId: number,
    reasoningEffort: string,
    reasoningEnabled: boolean,
  ) => void;
  roleModelPreviewChange?: (
    roleId: string,
    modelId: number,
    reasoningEffort: string,
    reasoningEnabled: boolean,
  ) => void;
  roleModelCommitChange?: (
    roleId: string,
    modelId: number,
    reasoningEffort: string,
    reasoningEnabled: boolean,
  ) => void;
}>(), {
  characterId: "",
  conversationId: "",
  channel: "web",
  isGroup: false,
  groupMembers: () => [],
  roleModelConfigs: () => [],
  models: () => [],
  selectedModelId: 0,
  reasoningEffort: "high",
  supportsReasoning: false,
  reasoningEnabled: true,
  permissionMode: "request_approval",
});

const emit = defineEmits<{
  send: [text: string, imageBase64?: string, videoBase64?: string];
  stop: [];
  toggleCall: [];
  voiceText: [text: string];
  voiceAudio: [blob: Blob, transcript?: string, duration?: number];
  sendFiles: [text: string, files: File[]];
  cancelReply: [];
  "preview-model": [
    modelId: number,
    reasoningEffort: string,
    reasoningEnabled: boolean,
  ];
  "update:model": [
    modelId: number,
    reasoningEffort: string,
    reasoningEnabled: boolean,
  ];
  "update:role-model": [
    roleId: string,
    modelId: number,
    reasoningEffort: string,
    reasoningEnabled: boolean,
  ];
  "update:permission": [mode: string];
}>();

const isDisabled = () => !!props.disabled;
const isInputDisabled = computed(isDisabled);
function showInputUnavailable() {
  ElMessage.warning(props.disabledReason || "当前会话暂时无法输入，请检查连接和会话状态。");
}
function guardUnavailableInput(event: Event, reason = "") {
  if (!isInputDisabled.value && !reason) return;
  if (event instanceof KeyboardEvent && event.key !== "Enter" && event.key !== " ") return;
  event.preventDefault();
  event.stopImmediatePropagation();
  if (reason) ElMessage.warning(reason);
  else showInputUnavailable();
}
interface PendingAttachment {
  id: string;
  file: File;
  kind: "image" | "video" | "file";
  name: string;
  size: number;
  previewUrl?: string;
}

const pendingAttachments = ref<PendingAttachment[]>([]);
let pendingAttachmentSequence = 0;

function attachmentSizeLabel(size: number) {
  if (!Number.isFinite(size) || size <= 0) return "0 B";
  if (size < 1024) return `${size} B`;
  if (size < 1024 * 1024) return `${(size / 1024).toFixed(1)} KB`;
  return `${(size / (1024 * 1024)).toFixed(1)} MB`;
}

function releasePendingAttachment(item?: PendingAttachment) {
  if (item?.previewUrl?.startsWith("blob:")) URL.revokeObjectURL(item.previewUrl);
}

function removePendingAttachment(id: string) {
  const index = pendingAttachments.value.findIndex((item) => item.id === id);
  if (index < 0) return;
  releasePendingAttachment(pendingAttachments.value[index]);
  pendingAttachments.value.splice(index, 1);
}

function clearPendingAttachments() {
  pendingAttachments.value.forEach(releasePendingAttachment);
  pendingAttachments.value = [];
}

async function addPendingAttachment(file: File) {
  const kind = ownedAttachmentKindOf(file) as PendingAttachment["kind"];
  const normalized = kind === "image" && !isVisionImageTypeSupported(file.type)
    ? await convertImageToPng(file)
    : file;
  pendingAttachments.value.push({
    id: `pending-attachment-${++pendingAttachmentSequence}`,
    file: normalized,
    kind,
    name: normalized.name || file.name || "附件",
    size: normalized.size,
    previewUrl: kind === "image" ? URL.createObjectURL(normalized) : undefined,
  });
}

const genericFileInputRef = ref<HTMLInputElement | null>(null);
const inputWrapperRef = ref<HTMLElement>();
const agentSkills = ref<AgentSkillDefinition[]>([]);
const selectedSkillNames = ref<string[]>([]);
const slashMenuOpen = ref(false);
const slashQuery = ref("");
const slashRange = ref<{ start: number; end: number } | null>(null);
const slashActiveIndex = ref(0);
const pickerMode = ref<"menu" | "skills" | "mentions">("skills");
const skillsPage = ref(0);
const skillsTotal = ref(0);
const skillsLoadingMore = ref(false);
let skillsQuery = "";
let skillsRequest = 0;
let skillsSearchTimer: ReturnType<typeof setTimeout> | undefined;
const skillsLoading = ref(false);
const SKILLS_PAGE_SIZE = 50;
const voiceMode = ref(false);
const modelMenuOpen = ref(false);
const modelMenuView = ref<"main" | "models" | "reasoning">("main");
const activeModelRoleId = ref(props.characterId || "");
const draftReasoningValue = ref(1);
const draftReasoningEnabled = ref(false);
const modelSliderDragging = ref(false);
const workspaceMenuOpen = ref(false);
const permissionMenuOpen = ref(false);
const supportsWorkspaceDirectory = computed(() => true);
const permissionLabel = computed(() =>
  props.permissionMode === "full_access" ? "完全访问" : "请求批准",
);

function selectPermissionMode(mode: string) {
  const next = mode === "full_access" ? "full_access" : "request_approval";
  emit("update:permission", next);
  permissionMenuOpen.value = false;
}
const {
  activeConversationId,
  currentWorkspace,
  ownedProjects,
  recentWorkspaces,
  workspaceLoading,
  refreshRecentWorkspaces,
  loadConversationWorkspace,
  chooseWorkspaceDirectory,
  selectWorkspaceMount,
  clearWorkspace,
} = useConversationWorkspace();
const workspaceLabel = computed(
  () => currentWorkspace.value?.workspaceName || "选择项目",
);

const reasoningOptions = ["low", "medium", "high", "xhigh"];
const reasoningMarkerOffsets = [
  "32px",
  "calc(33.333% + 10.667px)",
  "calc(66.667% - 10.667px)",
  "calc(100% - 32px)",
];
const reasoningTrackWidths = [
  "16px",
  "calc(16px + (100% - 32px) * 0.333333)",
  "calc(16px + (100% - 32px) * 0.666667)",
  "calc(100% - 16px)",
];
const reasoningLabels: Record<string, string> = {
  low: "低",
  medium: "中",
  high: "高",
  xhigh: "极高",
};
const reasoningModeOptions = [
  {
    value: true,
    label: "支持",
    description: "允许模型按所选强度进行思考",
  },
  {
    value: false,
    label: "不支持",
    description: "关闭模型的思考过程",
  },
];
const llmModels = computed(() =>
  (props.models || []).filter((model: any) => {
    const type = String(model.apiType || model.provider || "").toLowerCase();
    return !["voice", "asr", "embedding", "vector", "vision", "imagegen"].includes(type);
  }),
);
const modelRoles = computed(() =>
  props.roleModelConfigs.filter((role) => String(role.roleId || "").trim()),
);
const activeModelRole = computed(() =>
  modelRoles.value.find((role) => role.roleId === activeModelRoleId.value),
);
const effectiveSelectedModelId = computed(() => {
  const roleModelId = Number(activeModelRole.value?.modelConfigId || 0);
  return roleModelId > 0 ? roleModelId : Number(props.selectedModelId || 0);
});
const effectiveReasoningEffort = computed(() =>
  activeModelRole.value?.reasoningEffort || props.reasoningEffort || "high",
);
const effectiveReasoningEnabled = computed(() => {
  const value = Number(activeModelRole.value?.reasoningEnabled ?? -1);
  if (value === 0) return false;
  if (value === 1) return true;
  return props.reasoningEnabled === true;
});
const selectedModel = computed(() =>
  llmModels.value.find((model: any) => Number(model.id) === effectiveSelectedModelId.value),
);
const selectedModelLabel = computed(
  () => selectedModel.value?.modelName || selectedModel.value?.name || "选择模型",
);
const reasoningLabel = computed(
  () => reasoningLabels[effectiveReasoningEffort.value] || "中",
);
const draftReasoningLevel = computed(() =>
  Math.min(Math.max(Math.round(draftReasoningValue.value), 0), 3),
);
const draftReasoningLabel = computed(
  () => reasoningLabels[reasoningOptions[draftReasoningLevel.value]] || "中",
);
const reasoningActiveWidth = computed(
  () => reasoningTrackWidths[draftReasoningLevel.value],
);
watch(
  () => props.characterId,
  (characterId) => {
    if (modelRoles.value.some((role) => role.roleId === characterId)) {
      activeModelRoleId.value = characterId;
    }
  },
  { immediate: true },
);
watch(
  () => modelRoles.value.map((role) => role.roleId).join("|"),
  () => {
    if (modelRoles.value.some((role) => role.roleId === activeModelRoleId.value)) return;
    activeModelRoleId.value = modelRoles.value.some((role) => role.roleId === props.characterId)
      ? props.characterId
      : modelRoles.value[0]?.roleId || props.characterId || "";
  },
  { immediate: true },
);
watch(
  () => effectiveReasoningEffort.value,
  (value) => {
    if (modelSliderDragging.value) return;
    draftReasoningValue.value = Math.max(
      0,
      reasoningOptions.indexOf(String(value || "high")),
    );
  },
  { immediate: true },
);

watch(
  () => effectiveReasoningEnabled.value,
  (value) => {
    draftReasoningEnabled.value = value === true;
  },
  { immediate: true },
);

function reasoningValueFromInput(value: number | number[]) {
  const index = Array.isArray(value) ? Number(value[0]) : Number(value);
  return Math.min(Math.max(Number.isFinite(index) ? index : 1, 0), 3);
}

function reasoningEffortFromIndex(index: number) {
  return reasoningOptions[index] || "high";
}

function notifyModelPreview(
  modelId: number,
  reasoningEffort: string,
  reasoningEnabled: boolean,
) {
  const roleId = activeModelRole.value?.roleId || props.characterId;
  if (roleId && props.roleModelPreviewChange) {
    props.roleModelPreviewChange(roleId, modelId, reasoningEffort, reasoningEnabled);
    emit("preview-model", modelId, reasoningEffort, reasoningEnabled);
    return;
  }
  props.modelPreviewChange?.(
    modelId,
    reasoningEffort,
    reasoningEnabled,
  );
  emit(
    "preview-model",
    modelId,
    reasoningEffort,
    reasoningEnabled,
  );
}

function notifyModelCommit(
  modelId: number,
  reasoningEffort: string,
  reasoningEnabled: boolean,
) {
  const roleId = activeModelRole.value?.roleId || props.characterId;
  if (roleId && props.roleModelCommitChange) {
    props.roleModelCommitChange(roleId, modelId, reasoningEffort, reasoningEnabled);
    emit("update:role-model", roleId, modelId, reasoningEffort, reasoningEnabled);
    return;
  }
  props.modelCommitChange?.(
    modelId,
    reasoningEffort,
    reasoningEnabled,
  );
  emit(
    "update:model",
    modelId,
    reasoningEffort,
    reasoningEnabled,
  );
}

function explainReasoningUnavailable(event: Event) {
  if (draftReasoningEnabled.value) return;
  event.preventDefault();
  event.stopPropagation();
  ElMessage.warning("请先在思考模式中选择“支持”。");
}

function previewReasoningIndex(value: number | number[]) {
  const index = Math.round(reasoningValueFromInput(value));
  modelSliderDragging.value = true;
  draftReasoningValue.value = index;
  notifyModelPreview(
    effectiveSelectedModelId.value,
    reasoningEffortFromIndex(index),
    draftReasoningEnabled.value,
  );
}

function applyReasoningIndex(value: number | number[]) {
  const index = Math.round(reasoningValueFromInput(value));
  const effort = reasoningEffortFromIndex(index);
  modelSliderDragging.value = false;
  draftReasoningValue.value = index;
  notifyModelCommit(
    effectiveSelectedModelId.value,
    effort,
    draftReasoningEnabled.value,
  );
}

function openModelMenuPage(view: "models" | "reasoning") {
  modelMenuView.value = view;
}

function backModelMenuPage() {
  modelMenuView.value = "main";
}

function resetModelMenu() {
  modelMenuView.value = "main";
}

function selectModel(model: any) {
  modelSliderDragging.value = false;
  draftReasoningEnabled.value = model.supportsReasoning === true;
  const effort =
    model.defaultReasoningEffort || effectiveReasoningEffort.value || "high";
  draftReasoningValue.value = Math.max(0, reasoningOptions.indexOf(effort));
  notifyModelCommit(
    Number(model.id),
    effort,
    draftReasoningEnabled.value,
  );
  backModelMenuPage();
}

function selectReasoningEnabled(value: boolean) {
  modelSliderDragging.value = false;
  draftReasoningEnabled.value = value;
  notifyModelCommit(
    effectiveSelectedModelId.value,
    effectiveReasoningEffort.value || "high",
    value,
  );
  backModelMenuPage();
}

function selectModelRole(roleId: string) {
  activeModelRoleId.value = roleId;
  const role = modelRoles.value.find((item) => item.roleId === roleId);
  draftReasoningEnabled.value = Number(role?.reasoningEnabled ?? -1) === 0
    ? false
    : Number(role?.reasoningEnabled ?? -1) === 1
      ? true
      : props.reasoningEnabled === true;
  draftReasoningValue.value = Math.max(
    0,
    reasoningOptions.indexOf(role?.reasoningEffort || props.reasoningEffort || "high"),
  );
}

function providerLabel(model: any) {
  return String(model.apiType || model.provider || "");
}
const draftKey = computed(() => {
  const conversationId = String(props.conversationId || "").trim();
  if (conversationId) return `conversation:${conversationId}`;
  const projectId = String(currentWorkspace.value?.projectId || "").trim();
  return projectId ? `new:project:${projectId}` : "new:recent";
});
const textInput = useTextInput(emit as any, isDisabled, draftKey);
const {
  text,
  inputRef,
  autoResize,
  focus,
  setText,
  clear: clearText,
} = textInput;
const agentSkillNames = computed(() =>
  agentSkills.value.map((s) => s.name).filter(Boolean),
);

const hostCapabilities = computed(() => {
  const caps = ["text", "browser"];
  if (env.host === "desktop") {
    caps.push("desktop", "clipboard-host");
  }
  return caps;
});

const composerRevision = ref(0);
watch(
  () => text.value,
  () => {
    composerRevision.value += 1;
  },
);

const composerInputActions = Object.freeze({
  insertQuote(value: string, summary?: unknown) {
    const quote = String(value || "").trim();
    if (!quote) return false;
    const label = String((summary as { label?: unknown } | undefined)?.label || "").trim();
    const block = quote.split("\n").map((line) => `> ${line}`).join("\n");
    const insertion = label ? `${block}\n<!-- ${label} -->\n` : `${block}\n`;
    const element = inputRef.value;
    const start = element?.selectionStart ?? text.value.length;
    const end = element?.selectionEnd ?? start;
    setText(`${text.value.slice(0, start)}${insertion}${text.value.slice(end)}`);
    autoResize();
    focus();
    return true;
  },
  captureInsertion() {
    const element = inputRef.value;
    const start = element?.selectionStart ?? text.value.length;
    const end = element?.selectionEnd ?? start;
    return { start, end, draftRev: composerRevision.value };
  },
  insertText(value: string, span: { start?: number; end?: number; draftRev?: number }) {
    if (Number(span?.draftRev) !== composerRevision.value || isInputDisabled.value) return false;
    const start = Math.max(0, Math.min(Number(span?.start) || 0, text.value.length));
    const end = Math.max(start, Math.min(Number(span?.end) || start, text.value.length));
    setText(`${text.value.slice(0, start)}${String(value || "")}${text.value.slice(end)}`);
    autoResize();
    focus();
    return true;
  },
  setDraft(value: string) {
    setText(String(value || ""));
    autoResize();
  },
  persistDraft() {},
  addAttachments() {
    return false;
  },
  removeAttachment(id: string) {
    const value = String(id);
    if (pendingAttachments.value.some((item) => item.id === value)) {
      removePendingAttachment(value);
      return;
    }
    throw new Error(`DSH draft attachment ${id} is not owned by the Amitia composer`);
  },
  pruneAttachments() {},
  submit() {
    void submitComposer();
  },
});

const composerAttachmentIds = computed(() =>
  pendingAttachments.value.map((item) => item.id),
);

const composerSlotContext = computed(() => ({
  characterId: props.characterId,
  conversationId: props.conversationId,
  sessionId: props.conversationId,
  channel: props.channel,
  platform: env.platform,
  host: env.host,
  os: env.os,
  conversationState: props.generating ? "generating" : "idle",
  capabilities: hostCapabilities.value,
  locked: isInputDisabled.value,
  permissionMode: props.permissionMode,
  session: {
    id: props.conversationId,
    sessionId: props.conversationId,
    characterId: props.characterId,
    channel: props.channel,
    state: props.generating ? "running" : "idle",
    status: props.generating ? "running" : "idle",
    workspace: currentWorkspace.value,
  },
  input: {
    draft: text.value,
    attachmentIds: composerAttachmentIds.value,
    draftRev: composerRevision.value,
    phase: props.generating ? "sending" : props.isSubmitting ? "submitting" : "plain",
    occurrences: [],
    queue: [],
  },
  inputActions: composerInputActions,
  model: {
    id: effectiveSelectedModelId.value,
    name: selectedModelLabel.value,
    modelName: selectedModel.value?.modelName || selectedModel.value?.name || "",
    provider: selectedModel.value ? providerLabel(selectedModel.value) : "",
    reasoningEffort: effectiveReasoningEffort.value,
    reasoningEnabled: effectiveReasoningEnabled.value,
    options: llmModels.value.map((model: any) => ({
      id: model.id,
      name: model.name || model.modelName || "",
      modelName: model.modelName || "",
      provider: providerLabel(model),
      supportsReasoning: model.supportsReasoning === true,
    })),
  },
}));

const { holding, startHold, endHold, cancelHold } = useVoiceInput(
  (blob: Blob, duration?: number) =>
    emit("voiceAudio", blob, undefined, duration),
  isDisabled,
  () => !!props.generating || !!props.isSubmitting,
  () => ElMessage.warning("无法使用麦克风，请检查录音权限"),
);

const replyPreviewExpanded = ref(false);
watch(() => props.replyTarget?.id, () => { replyPreviewExpanded.value = false; });
const replyTargetExcerpt = computed(() => {
  const target = props.replyTarget;
  if (!target) return "";
  return target.content || target.fullContent || "原消息内容不可用";
});

const hasComposerContext = computed(
  () =>
    pendingAttachments.value.length > 0 ||
    selectedSkillNames.value.length > 0,
);
const hasSendableContent = computed(
  () => !!text.value.trim() || hasComposerContext.value,
);

const filteredSlashSkills = computed(() => {
  const query = slashQuery.value.trim().toLowerCase();
  return agentSkills.value.filter((skill) => {
    if (!query) return true;
    return [
      skill.name,
      skill.displayName,
      skill.description,
      skill.shortDescription,
    ]
      .filter(Boolean)
      .some((value) => String(value).toLowerCase().includes(query));
  });
});

const filteredMentionMembers = computed(() => {
  const query = slashQuery.value.trim().toLowerCase();
  return props.groupMembers.filter(
    (member) =>
      member.status === "active" &&
      member.characterName.toLowerCase().includes(query),
  );
});
const mentionAllVisible = computed(
  () => !slashQuery.value || "所有成员".includes(slashQuery.value),
);
const pickerOptionCount = computed(() => {
  if (pickerMode.value === "menu") return filteredSlashSkills.value.length + 1;
  if (pickerMode.value === "mentions") {
    return filteredMentionMembers.value.length + (mentionAllVisible.value ? 1 : 0);
  }
  return filteredSlashSkills.value.length;
});
const skillsHasMore = computed(
  () => skillsPage.value * SKILLS_PAGE_SIZE < skillsTotal.value,
);
const pickerActiveOptionId = computed(() => {
  if (!slashMenuOpen.value || pickerOptionCount.value === 0) return undefined;
  if (pickerMode.value === "menu") {
    return slashActiveIndex.value === 0
      ? "composer-picker-upload"
      : `composer-picker-skill-${Math.max(0, slashActiveIndex.value - 1)}`;
  }
  if (pickerMode.value === "mentions") {
    return `composer-picker-mention-${slashActiveIndex.value}`;
  }
  return `composer-picker-skill-${slashActiveIndex.value}`;
});

function openComposerMenu() {
  if (slashMenuOpen.value && pickerMode.value === "menu") {
    closeSlashMenu();
    return;
  }
  closeSlashMenu();
  pickerMode.value = "menu";
  slashActiveIndex.value = 0;
  slashMenuOpen.value = true;
  if (!agentSkills.value.length || skillsQuery) void loadAgentSkills();
  nextTick(() => inputRef.value?.focus());
}

function choosePickerSkill(name: string) {
  if (pickerMode.value === "skills" && slashRange.value) {
    selectSlashSkill(name);
    return;
  }
  toggleSkill(name);
  closeSlashMenu();
  nextTick(() => inputRef.value?.focus());
}

function selectMention(member: OwnedGroupMember | null) {
  const range = slashRange.value;
  if (!range) return;
  const value = member ? `@${member.characterName} ` : "@所有成员 ";
  setText(`${text.value.slice(0, range.start)}${value}${text.value.slice(range.end)}`);
  closeSlashMenu();
  nextTick(() => {
    inputRef.value?.focus();
    inputRef.value?.setSelectionRange(
      range.start + value.length,
      range.start + value.length,
    );
  });
}

async function loadAgentSkills(more = false, query = "") {
  if (more && (skillsLoading.value || skillsLoadingMore.value || !skillsHasMore.value)) return;
  const request = more ? skillsRequest : ++skillsRequest;
  if (more) {
    skillsLoadingMore.value = true;
  } else {
    skillsQuery = query;
    skillsPage.value = 0;
    skillsTotal.value = 0;
    skillsLoadingMore.value = false;
    skillsLoading.value = true;
  }
  try {
    const nextPage = more ? skillsPage.value + 1 : 1;
    const page = await fetchAgentSkills({
      page: nextPage,
      pageSize: SKILLS_PAGE_SIZE,
      query: skillsQuery,
      characterId: props.characterId,
      conversationId: props.conversationId,
    });
    if (request !== skillsRequest) return;
    const items = (page.items || []).filter(
      (skill) => skill.enabled && skill.compatibilityStatus !== "blocked",
    );
    const nextSkills = more ? [...agentSkills.value] : [];
    const seen = new Set(
      nextSkills.map((skill) => `${skill.extensionId}:${skill.name}`),
    );
    for (const skill of items) {
      const key = `${skill.extensionId}:${skill.name}`;
      if (seen.has(key)) continue;
      seen.add(key);
      nextSkills.push(skill);
    }
    agentSkills.value = nextSkills;
    skillsPage.value = nextPage;
    skillsTotal.value = page.total;
    if (!agentSkills.value.length && skillsHasMore.value) {
      setTimeout(() => {
        if (request === skillsRequest) void loadAgentSkills(true);
      }, 0);
    }
  } catch (error) {
  console.error("[original-error]", error);
} finally {
    if (request === skillsRequest) {
      skillsLoading.value = false;
      skillsLoadingMore.value = false;
    }
  }
}

async function handleWorkspaceSelect(workspace: WorkspaceMountSummary) {
  if (workspaceLoading.value) { ElMessage.warning("正在加载工作区，请稍后重试。"); return; }
  if (!workspace.available) { ElMessage.warning(workspace.statusReason || "工作区不可用。"); return; }
  if (activeConversationId.value) { ElMessage.warning("当前对话已绑定工作区，无法在此切换。"); return; }
  try {
    await selectWorkspaceMount(workspace);
    workspaceMenuOpen.value = false;
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "切换工作目录失败");
  }
}

async function handleChooseWorkspaceDirectory() {
  try {
    await chooseWorkspaceDirectory();
    workspaceMenuOpen.value = false;
  } catch (error) {
  console.error("[original-error]", error);
// chooseWorkspaceDirectory already reports a user-facing error.
  }
}

async function handleClearWorkspace() {
  try {
    await clearWorkspace();
    workspaceMenuOpen.value = false;
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "清除工作目录失败");
  }
}

function openGenericFilePicker() {
  closeSlashMenu();
  genericFileInputRef.value?.click();
}

async function handleGenericFileInput(event: Event) {
  const input = event.target as HTMLInputElement;
  const files = Array.from(input.files || []);
  input.value = "";
  for (const file of files) {
    try {
      await addPendingAttachment(file);
    } catch (error) {
      ElMessage.error(error instanceof Error ? error.message : String(error));
    }
  }
}

function toggleSkill(name: string) {
  if (selectedSkillNames.value.includes(name)) {
    removeSkill(name);
  } else {
    selectedSkillNames.value.push(name);
  }
}

function removeSkill(name: string) {
  selectedSkillNames.value = selectedSkillNames.value.filter(
    (item) => item !== name,
  );
}

function closeSlashMenu() {
  clearTimeout(skillsSearchTimer);
  slashMenuOpen.value = false;
  slashQuery.value = "";
  slashRange.value = null;
  slashActiveIndex.value = 0;
}

function handleComposerInput(event: Event) {
  autoResize();
  const target = event.target as HTMLTextAreaElement;
  const caret = target.selectionStart ?? text.value.length;
  const beforeCaret = text.value.slice(0, caret);
  const match = beforeCaret.match(/(?:^|\s)([\/@])([^\n\/@]*)$/);
  if (!match) {
    closeSlashMenu();
    return;
  }
  if (match[1] === "@" && !props.isGroup) { closeSlashMenu(); return; }
  pickerMode.value = match[1] === "@" ? "mentions" : "skills";
  slashQuery.value = match[2] || "";
  if (pickerMode.value === "skills") {
    clearTimeout(skillsSearchTimer);
    const query = slashQuery.value.trim();
    skillsSearchTimer = setTimeout(() => {
      void loadAgentSkills(false, query);
    }, 180);
  }
  slashRange.value = { start: caret - slashQuery.value.length - 1, end: caret };
  slashActiveIndex.value = 0;
  slashMenuOpen.value = true;
}

function handleComposerKeydown(event: KeyboardEvent) {
  if (slashMenuOpen.value) {
    const count = pickerOptionCount.value;
    if (event.key === "ArrowDown" && count) {
      event.preventDefault();
      slashActiveIndex.value = (slashActiveIndex.value + 1) % count;
      return;
    }
    if (event.key === "ArrowUp" && count) {
      event.preventDefault();
      slashActiveIndex.value = (slashActiveIndex.value - 1 + count) % count;
      return;
    }
    if (
      (event.key === "Enter" || event.key === "Tab") &&
      !event.shiftKey &&
      !event.isComposing
    ) {
      event.preventDefault();
      if (pickerMode.value === "menu") {
        if (slashActiveIndex.value === 0) {
          openGenericFilePicker();
        } else {
          const skill = filteredSlashSkills.value[slashActiveIndex.value - 1];
          if (skill) choosePickerSkill(skill.name);
        }
      } else if (pickerMode.value === "mentions") {
        const memberIndex = mentionAllVisible.value
          ? slashActiveIndex.value - 1
          : slashActiveIndex.value;
        if (memberIndex < 0) selectMention(null);
        else {
          const member = filteredMentionMembers.value[memberIndex];
          if (member) selectMention(member);
        }
      } else {
        const skill = filteredSlashSkills.value[slashActiveIndex.value];
        if (skill) choosePickerSkill(skill.name);
      }
      return;
    }
    if (event.key === "Escape") {
      event.preventDefault();
      closeSlashMenu();
      return;
    }
  }
  if (preferenceError.value == null && shouldEnterSend(event, sendOnEnter.value)) {
    handleEnterSend(event);
  }
}

function isEditableTarget(target: Element | null): boolean {
  if (!target) return false;
  if (target instanceof HTMLInputElement || target instanceof HTMLTextAreaElement) return true;
  return target instanceof HTMLElement && target.isContentEditable;
}

function isModalInteractionTarget(target: Element | null): boolean {
  return Boolean(target?.closest('.el-overlay, [role="dialog"], [aria-modal="true"], [data-amitia-context-menu]'));
}

async function readClipboardText(): Promise<string> {
  if (window.amitiaDesktop?.readClipboardText) {
    return window.amitiaDesktop.readClipboardText();
  }
  if (navigator.clipboard?.readText) {
    return navigator.clipboard.readText();
  }
  return "";
}

async function insertComposerText(content: string) {
  const input = inputRef.value;
  if (!input || !content) return;
  input.focus();
  const start = input.selectionStart ?? text.value.length;
  const end = input.selectionEnd ?? start;
  setText(`${text.value.slice(0, start)}${content}${text.value.slice(end)}`);
  await nextTick();
  input.focus();
  const caret = start + content.length;
  input.setSelectionRange(caret, caret);
}

async function handleGlobalChatPaste(event: KeyboardEvent) {
  if (event.defaultPrevented || (!event.ctrlKey && !event.metaKey) || event.altKey || event.key.toLowerCase() !== "v") return;
  const active = document.activeElement;
  if (active === inputRef.value || isEditableTarget(active) || isModalInteractionTarget(active)) return;
  if (isInputDisabled.value || voiceMode.value) return;
  event.preventDefault();
  const pasted = await readClipboardText();
  await insertComposerText(pasted);
}

function handleGlobalComposerKey(event: KeyboardEvent) {
  if (
    event.defaultPrevented ||
    event.isComposing ||
    event.ctrlKey ||
    event.metaKey ||
    event.altKey ||
    event.key.length !== 1
  ) {
    return;
  }
  const active = document.activeElement;
  if (active === inputRef.value || isEditableTarget(active) || isModalInteractionTarget(active)) return;
  if (isInputDisabled.value || voiceMode.value) return;
  event.preventDefault();
  void insertComposerText(event.key);
}

function selectSlashSkill(name: string) {
  const range = slashRange.value;
  if (!range) return;
  if (!selectedSkillNames.value.includes(name))
    selectedSkillNames.value.push(name);
  const before = text.value.slice(0, range.start);
  const after = text.value.slice(range.end);
  setText(`${before}${after}`);
  closeSlashMenu();
  nextTick(() => inputRef.value?.focus());
}

function handleComposerOutsidePointer(event: PointerEvent) {
  if (!(event.target as Element)?.closest?.(".composer-stack")) closeSlashMenu();
}

function buildOutgoingText(content: string) {
  const skillPrefix = selectedSkillNames.value
    .map((name) => `$${name}`)
    .join(" ");
  return [skillPrefix, content.trim()].filter(Boolean).join(" ");
}

function finishSubmit() {
  selectedSkillNames.value = [];
  closeSlashMenu();
}

async function submitComposer(event?: KeyboardEvent) {
  if (event) event.preventDefault();
  if (isInputDisabled.value) {
    showInputUnavailable();
    return;
  }
  if ((!props.generating && props.isSubmitting)) {
    ElMessage.warning("正在处理消息或附件，请稍后重试。");
    return;
  }
  const outgoingText = buildOutgoingText(text.value);

  if (pendingAttachments.value.length) {
    const files = pendingAttachments.value.map((item) => item.file);
    clearPendingAttachments();
    emit("sendFiles", outgoingText, files);
    clearText();
    finishSubmit();
    nextTick(autoResize);
    return;
  }

  if (!outgoingText) {
    ElMessage.warning("请输入消息或添加附件。");
    return;
  }
  emit("send", outgoingText);
  clearText();
  finishSubmit();
  nextTick(autoResize);
}

function handleEnterSend(event: KeyboardEvent) {
  submitComposer(event);
}

function handleSendClick() {
  submitComposer();
}

function toggleVoiceMode() {
  if (holding.value) cancelHold();
  voiceMode.value = !voiceMode.value;
  closeSlashMenu();
  if (!voiceMode.value) nextTick(() => inputRef.value?.focus());
}

watch(
  () => props.conversationId,
  (conversationId) => {
    clearPendingAttachments();
    loadConversationWorkspace(conversationId || "");
  },
  { immediate: true },
);

watch(
  () => props.disabled,
  (value) => {
    if (!value) loadAgentSkills();
  },
);

watch(
  () => props.characterId,
  () => { loadAgentSkills(); },
);

onMounted(() => {
  loadAgentSkills();
  refreshRecentWorkspaces();
  document.addEventListener("pointerdown", handleComposerOutsidePointer);
  window.addEventListener("keydown", handleGlobalChatPaste, true);
  window.addEventListener("keydown", handleGlobalComposerKey, true);
});
onUnmounted(() => {
  clearPendingAttachments();
  clearTimeout(skillsSearchTimer);
  document.removeEventListener("pointerdown", handleComposerOutsidePointer);
  window.removeEventListener("keydown", handleGlobalChatPaste, true);
  window.removeEventListener("keydown", handleGlobalComposerKey, true);
});

defineExpose({ focus, setText, getText: () => text.value, insertText: insertComposerText, clear: clearText });
</script>

<style scoped>
.chat-input-preference-error { width: 100%; color: var(--text-secondary); font-size: 13px; }
.chat-input-preference-error pre { white-space: pre-wrap; overflow-wrap: anywhere; user-select: text; }
.chat-input-bar {
  display: flex;
  align-items: flex-end;
  justify-content: center;
  padding: 12px 24px 16px;
  border-top: 1px solid var(--surface-border);
  background: var(--chat-surface-bg);
}

.hidden-input {
  display: none;
}

.composer-stack {
  position: relative;
  min-width: 0;
  flex: 0 1 820px;
  width: min(100%, 820px);
}

.input-wrapper {
  display: flex;
  flex-direction: column;
  min-width: 0;
  gap: 2px;
  padding: 8px 9px;
  border: 1px solid var(--composer-border);
  border-radius: var(--radius-composer);
  background: var(--composer-bg);
  box-shadow: var(--composer-shadow);
  transition:
    border-color 0.18s ease,
    box-shadow 0.18s ease;
}

.input-wrapper button[aria-disabled="true"] {
  opacity: 0.5;
}

.permission-trigger {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 30px;
  padding: 0 8px;
  border: 1px solid transparent;
  border-radius: 8px;
  background: transparent;
  color: var(--ac-color-text-muted);
  font: inherit;
  font-size: 11px;
  cursor: pointer;
  transition:
    border-color 0.18s ease,
    background-color 0.18s ease,
    color 0.18s ease;
}

.permission-trigger:hover,
.permission-trigger:focus-visible {
  border-color: var(--ac-color-border);
  background: var(--ac-color-bg-secondary);
  color: var(--ac-color-text);
}

.permission-trigger.is-full-access {
  color: var(--ac-color-warning, #b7791f);
}

.permission-trigger:disabled,
.permission-trigger[aria-disabled="true"] {
  cursor: not-allowed;
  opacity: 0.55;
}

.permission-trigger > span {
  max-width: 72px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.permission-picker-header {
  padding: 4px 6px 9px;
}

.permission-picker-header strong,
.permission-picker-header small {
  display: block;
}

.permission-picker-header strong {
  font-size: 13px;
  font-weight: 600;
}

.permission-picker-header small {
  margin-top: 3px;
  color: var(--ac-color-text-muted);
  font-size: 10px;
  line-height: 1.4;
}

.permission-option {
  display: flex;
  width: 100%;
  min-height: 50px;
  align-items: center;
  gap: 9px;
  border: 0;
  border-radius: 8px;
  padding: 7px 8px;
  background: transparent;
  color: var(--ac-color-text);
  text-align: left;
  cursor: pointer;
}

.permission-option:hover,
.permission-option.is-selected {
  background: var(--ac-color-bg-secondary);
}

.permission-option-icon {
  display: grid;
  width: 28px;
  height: 28px;
  flex: 0 0 auto;
  place-items: center;
  border-radius: 8px;
  background: var(--ac-color-bg-secondary);
  color: var(--ac-color-text-secondary);
}

.permission-option-copy {
  min-width: 0;
  flex: 1;
}

.permission-option-copy strong,
.permission-option-copy small {
  display: block;
}

.permission-option-copy strong {
  font-size: 12px;
  font-weight: 600;
}

.permission-option-copy small {
  margin-top: 2px;
  color: var(--ac-color-text-muted);
  font-size: 10px;
  line-height: 1.35;
}

.permission-check {
  flex: 0 0 auto;
  color: var(--ac-color-primary);
}

.workspace-trigger {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  max-width: min(180px, 42vw);
  height: 30px;
  padding: 0 8px;
  border: 1px solid transparent;
  border-radius: 8px;
  background: transparent;
  color: var(--ac-color-text-muted);
  font: inherit;
  font-size: 11px;
  cursor: pointer;
}

.workspace-trigger:hover,
.workspace-trigger:focus-visible,
.workspace-trigger.has-workspace {
  border-color: var(--ac-color-border);
  background: var(--ac-color-bg-secondary);
  color: var(--ac-color-text);
}

.workspace-trigger:disabled,
.workspace-trigger[aria-disabled="true"] {
  cursor: not-allowed;
  opacity: 0.55;
}

.workspace-trigger > span {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.workspace-picker {
  color: var(--ac-color-text);
}

.workspace-picker-header {
  padding: 4px 6px 9px;
}

.workspace-picker-header strong,
.workspace-picker-header small {
  display: block;
}

.workspace-picker-header strong {
  font-size: 13px;
  font-weight: 600;
}

.workspace-picker-header small {
  margin-top: 3px;
  color: var(--ac-color-text-muted);
  font-size: 10px;
  line-height: 1.4;
}

.workspace-recent-list {
  display: grid;
  gap: 2px;
  max-height: 250px;
  overflow-y: auto;
}

.workspace-option,
.workspace-action {
  display: flex;
  align-items: center;
  width: 100%;
  border: 0;
  background: transparent;
  color: var(--ac-color-text);
  cursor: pointer;
}

.workspace-option {
  gap: 9px;
  min-height: 46px;
  padding: 6px 8px;
  border-radius: 8px;
  text-align: left;
}

.workspace-option:hover,
.workspace-option.is-selected,
.workspace-action:hover {
  background: var(--ac-color-bg-secondary);
}

.workspace-option:disabled,
.workspace-option[aria-disabled="true"],
.workspace-action:disabled {
  cursor: not-allowed;
  opacity: 0.5;
}

.workspace-option-icon {
  flex: 0 0 auto;
  color: var(--ac-color-text-secondary);
}

.workspace-option-copy {
  min-width: 0;
  flex: 1;
}

.workspace-option-copy strong,
.workspace-option-copy small {
  display: block;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.workspace-option-copy strong {
  font-size: 12px;
  font-weight: 550;
}

.workspace-option-copy small {
  margin-top: 2px;
  color: var(--ac-color-text-muted);
  font-size: 10px;
}

.workspace-selected-icon {
  flex: 0 0 auto;
  color: var(--ac-color-primary);
}

.workspace-empty {
  padding: 14px 8px;
  color: var(--ac-color-text-muted);
  font-size: 11px;
  text-align: center;
}

.workspace-picker-divider {
  height: 1px;
  margin: 6px 2px;
  background: var(--ac-color-border-light);
}

.workspace-action {
  gap: 9px;
  min-height: 36px;
  padding: 6px 8px;
  border-radius: 8px;
  font-size: 12px;
}

.workspace-action.is-clear {
  color: var(--ac-color-text-muted);
}

.input-row {
  display: flex;
  align-items: flex-end;
  min-width: 0;
  flex: 1;
  gap: 6px;
}

.input-left-actions,
.input-actions {
  display: flex;
  align-items: center;
  flex-shrink: 0;
  min-height: 34px;
}

.input-left-actions { gap: 4px; }
.input-actions { gap: 4px; }

.input-left-actions :deep(.el-button + .el-button) {
  margin-left: 0;
}

.add-btn {
  width: 32px;
  height: 32px;
  border-color: transparent;
  background: transparent;
  color: var(--ac-color-text-secondary);
  font-size: 16px;
}

.add-btn:hover,
.add-btn:focus-visible {
  border-color: var(--ac-color-border);
  background: var(--ac-color-bg-secondary);
  color: var(--ac-color-text);
}

.input-body {
  display: flex;
  position: relative;
  align-items: center;
  min-width: 0;
  min-height: 34px;
  flex: 1;
}

.input-field {
  display: block;
  box-sizing: border-box;
  width: 100%;
  min-height: 30px;
  max-height: 144px;
  padding: 5px 2px;
  border: 0;
  outline: 0;
  resize: none;
  overflow-y: auto;
  background: transparent;
  color: var(--ac-color-text);
  font-family: var(--ac-font-family);
  font-size: var(--ac-font-size-sm);
  line-height: 1.5;
}

.input-field::placeholder {
  color: var(--ac-color-text-placeholder);
}

.input-field:disabled,
.input-field[aria-disabled="true"] {
  opacity: 0.7;
}

.voice-mode-toggle {
  transition:
    border-color 0.18s ease,
    background 0.18s ease,
    color 0.18s ease;
}

.voice-mode-toggle.is-voice-mode {
  border-color: var(--ac-color-border-strong);
  background: var(--ac-color-bg-secondary);
  color: var(--ac-color-text);
}

.model-effort-trigger {
  display: inline-flex;
  align-items: center;
  max-width: 200px;
  height: 28px;
  overflow: hidden;
  border: 1px solid transparent;
  border-radius: 8px;
  padding: 0 9px;
  background: transparent;
  color: var(--ac-color-text-muted);
  font: inherit;
  font-size: 11px;
  text-overflow: ellipsis;
  white-space: nowrap;
  cursor: pointer;
  transition:
    border-color 160ms ease,
    background-color 160ms ease;
}

.model-effort-trigger:hover,
.model-effort-trigger:focus-visible {
  border-color: var(--composer-border);
  background: var(--ac-color-bg-secondary);
}

.model-effort-menu,
.model-list-panel {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.model-role-selector {
  display: grid;
  gap: 6px;
  padding: 4px 8px 8px;
  border-bottom: 1px solid var(--ac-color-border-light);
}

.model-role-selector__label {
  color: var(--ac-color-text-muted);
  font-size: 11px;
}

.model-role-selector__items {
  display: flex;
  gap: 6px;
  overflow-x: auto;
  padding-bottom: 2px;
}

.model-role-option {
  display: inline-flex;
  flex: 0 0 auto;
  align-items: center;
  gap: 6px;
  min-height: 30px;
  border: 1px solid var(--ac-color-border);
  border-radius: 999px;
  padding: 3px 9px 3px 4px;
  background: var(--ac-color-surface);
  color: var(--ac-color-text);
  font: inherit;
  font-size: 12px;
  cursor: pointer;
}

.model-role-option.active {
  border-color: var(--ac-color-primary);
  background: var(--ac-color-primary-bg);
}

.model-menu-viewport {
  position: relative;
  min-width: 0;
  overflow: hidden;
}

.model-menu-page {
  min-width: 0;
}

.model-menu-fade-enter-active {
  transition: opacity 220ms cubic-bezier(0.22, 1, 0.36, 1);
  will-change: opacity;
}

.model-menu-fade-leave-active {
  transition: opacity 150ms ease-in;
  pointer-events: none;
}

.model-menu-fade-enter-from,
.model-menu-fade-leave-to {
  opacity: 0;
}

:global(.composer-model-popper.el-popover.el-popper) {
  --el-popper-border-radius: 16px;
  border-radius: 16px;
}

.model-effort-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  min-height: 34px;
  padding: 0 8px;
  color: var(--ac-color-text-muted);
  font-size: 12px;
}

.model-effort-row--button {
  width: 100%;
  border: 0;
  border-radius: 7px;
  background: transparent;
  font: inherit;
  cursor: pointer;
}

.model-effort-row--button:hover {
  background: var(--ac-color-primary-bg);
}

.model-effort-model {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  max-width: 170px;
  overflow: hidden;
  color: var(--ac-color-text);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.model-effort-slider {
  padding: 7px 8px 4px;
}

.model-effort-slider-track {
  --model-effort-cap-inset: 16px;
  position: relative;
  display: flex;
  align-items: center;
  height: 48px;
}

.model-effort-track-range {
  position: absolute;
  top: 9px;
  right: var(--model-effort-cap-inset);
  left: var(--model-effort-cap-inset);
  height: 30px;
}

.model-effort-track-base,
.model-effort-track-active {
  position: absolute;
  top: 0;
  left: 0;
  height: 100%;
  border-radius: 999px;
}

.model-effort-track-base {
  right: 0;
  border: 1px solid var(--ac-color-border);
  background: var(--ac-color-bg-secondary);
}

.model-effort-track-active {
  background: var(--ac-color-primary);
  transition:
    width 180ms cubic-bezier(0.2, 0.8, 0.2, 1),
    background-color 180ms ease;
}

.model-effort-track-active.is-empty {
  background: transparent;
}

.model-effort-markers {
  position: absolute;
  top: 50%;
  right: 0;
  left: 0;
  z-index: 1;
  height: 6px;
  transform: translateY(-50%);
  pointer-events: none;
}

.model-effort-markers span {
  position: absolute;
  top: 0;
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--ac-color-text-muted);
  opacity: 0.62;
  transform: translateX(-50%);
  transition:
    background-color 180ms ease,
    opacity 180ms ease;
}

.model-effort-markers span.active {
  background: #fff;
  opacity: 0.78;
}

.model-effort-slider :deep(.el-slider) {
  position: relative;
  z-index: 2;
  --el-slider-height: 30px;
  --el-slider-button-size: 32px;
  --el-slider-button-wrapper-size: 48px;
  --el-slider-button-wrapper-offset: -9px;
  height: 48px;
}

.model-effort-slider :deep(.el-slider__button-wrapper) {
  transition: left 180ms cubic-bezier(0.2, 0.8, 0.2, 1);
}

.model-effort-slider :deep(.el-slider__runway) {
  background: transparent;
  margin: 0 32px;
}

.model-effort-slider :deep(.el-slider__bar) {
  background: transparent;
}

.model-effort-slider :deep(.el-slider__button) {
  border: 0;
  background: #fff;
  box-shadow:
    0 2px 7px rgba(0, 0, 0, 0.24),
    0 0 0 1px rgba(0, 0, 0, 0.05);
}

.model-effort-slider :deep(.el-slider__button:hover),
.model-effort-slider :deep(.el-slider__button.hover),
.model-effort-slider :deep(.el-slider__button.dragging) {
  transform: scale(1.04);
}

.model-effort-slider :deep(.el-slider.is-disabled .el-slider__button) {
  opacity: 0.72;
}

.model-effort-slider-track.disabled .model-effort-track-base,
.model-effort-slider-track.disabled .model-effort-track-active {
  opacity: 0.45;
}

.model-effort-slider-track.disabled .model-effort-markers {
  opacity: 0.5;
}
.model-effort-slider-track.disabled :deep(.el-slider) { pointer-events: none; }

.model-effort-labels {
  display: flex;
  justify-content: space-between;
  margin-top: -3px;
  color: var(--ac-color-text-muted);
  font-size: 10px;
}

.model-effort-hint {
  margin-top: 6px;
  color: var(--ac-color-danger);
  font-size: 11px;
}

.model-list-header {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 2px 4px 8px;
}

.model-list-header button {
  display: grid;
  width: 26px;
  height: 26px;
  place-items: center;
  border: 0;
  border-radius: 6px;
  background: transparent;
  color: var(--ac-color-text-muted);
  cursor: pointer;
}

.model-list-header button:hover {
  background: var(--control-hover-bg);
}

.model-list-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  width: 100%;
  min-height: 48px;
  border: 0;
  border-radius: 8px;
  padding: 6px 8px;
  background: transparent;
  color: var(--ac-color-text);
  font: inherit;
  text-align: left;
  cursor: pointer;
}

.model-list-item:hover,
.model-list-item.active {
  background: var(--control-active-bg);
}

.model-list-item span {
  min-width: 0;
}

.model-list-item strong,
.model-list-item small {
  display: block;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.model-list-item small {
  margin-top: 2px;
  color: var(--ac-color-text-muted);
  font-size: 10px;
}

.hold-voice-btn {
  display: flex;
  align-items: center;
  justify-content: center;
  box-sizing: border-box;
  width: 100%;
  min-height: 34px;
  padding: 0 14px;
  border: 1px solid var(--ac-color-border);
  border-radius: 10px;
  background: var(--ac-color-bg-primary);
  color: var(--ac-color-text-secondary);
  font-family: var(--ac-font-family);
  font-size: var(--ac-font-size-sm);
  cursor: pointer;
  touch-action: none;
  user-select: none;
  -webkit-user-select: none;
  transition:
    border-color 0.18s ease,
    background 0.18s ease,
    color 0.18s ease;
}

.hold-voice-btn.is-recording {
  border-color: var(--ac-color-danger);
  background: var(--ac-color-danger-bg);
  color: var(--ac-color-danger);
  animation: voiceRecordPulse 1.4s ease-in-out infinite;
}

.hold-voice-btn:disabled,
.hold-voice-btn[aria-disabled="true"] {
  cursor: not-allowed;
  opacity: 0.5;
}

.hold-voice-label {
  display: inline-flex;
  align-items: center;
  gap: 8px;
}

.hold-voice-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: currentColor;
}

@keyframes voiceRecordPulse {
  0%,
  100% {
    box-shadow: 0 0 0 0
      color-mix(in srgb, var(--ac-color-danger) 24%, transparent);
  }
  50% {
    box-shadow: 0 0 0 5px transparent;
  }
}

.composer-context {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 7px;
  padding: 0 2px 6px;
}

.attachment-card {
  display: flex;
  align-items: center;
  gap: 9px;
  min-width: 0;
  max-width: 280px;
  height: 48px;
  padding: 5px 7px;
  border: 1px solid var(--ac-color-border-light);
  border-radius: 11px;
  background: var(--ac-color-surface);
}

.attachment-thumb,
.attachment-icon {
  width: 36px;
  height: 36px;
  flex: 0 0 auto;
  border-radius: 8px;
}

.attachment-thumb {
  border: 1px solid var(--ac-color-border-light);
  background-position: center;
  background-size: cover;
}

.attachment-icon {
  display: grid;
  place-items: center;
  background: var(--ac-color-bg-secondary);
  color: var(--ac-color-primary);
  font-size: 17px;
}

.attachment-copy {
  min-width: 0;
  flex: 1;
}

.attachment-copy strong,
.attachment-copy small {
  display: block;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.attachment-copy strong {
  color: var(--ac-color-text);
  font-size: 12px;
  font-weight: 550;
}

.attachment-copy small {
  margin-top: 3px;
  color: var(--ac-color-text-muted);
  font-size: 10px;
}

.attachment-copy small.is-ready {
  color: var(--ac-color-success);
}

.context-remove,
.skill-context-chip button {
  display: grid;
  place-items: center;
  padding: 0;
  border: 0;
  background: transparent;
  color: var(--ac-color-text-muted);
  cursor: pointer;
}

.context-remove {
  width: 26px;
  height: 26px;
  flex: 0 0 auto;
  border-radius: 7px;
}

.context-remove:hover,
.skill-context-chip button:hover {
  background: var(--ac-color-bg-secondary);
  color: var(--ac-color-text);
}

.context-remove:disabled {
  cursor: not-allowed;
  opacity: 0.45;
}

.skill-context-chip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 34px;
  padding: 0 7px 0 10px;
  border: 1px solid var(--ac-color-border-light);
  border-radius: 9px;
  background: var(--ac-color-surface);
  color: var(--ac-color-text-secondary);
  font-size: 12px;
}

.skill-context-chip > .el-icon {
  color: var(--ac-color-primary);
}

.skill-context-chip button {
  width: 22px;
  height: 22px;
  border-radius: 6px;
}

.reply-preview-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  margin: 0 0 4px;
  padding: 7px 9px 7px 11px;
  border-left: 3px solid var(--ac-color-primary);
  border-radius: 8px;
  background: var(--ac-color-primary-bg);
  font-size: 12px;
}

.reply-preview-content {
  display: flex;
  min-width: 0;
  flex: 1;
  flex-direction: column;
  gap: 2px;
}
.reply-preview-bar .preview-remove { flex: 0 0 24px; width: 24px; height: 24px; min-width: 24px; padding: 0; }

.reply-preview-label {
  color: var(--ac-color-primary);
  font-weight: 500;
}

.reply-preview-excerpt {
  overflow: hidden;
  color: var(--ac-color-text-muted);
  text-overflow: ellipsis;
  white-space: nowrap;
}
.reply-preview-excerpt.is-expanded { max-height: 120px; overflow-y: auto; white-space: pre-wrap; overflow-wrap: anywhere; }
.reply-preview-toggle { align-self: flex-start; border: 0; padding: 0; background: transparent; color: var(--ac-color-primary); cursor: pointer; font-size: 11px; }

@media (max-width: 768px) {
  .chat-input-bar {
    padding: 8px 10px;
    padding-bottom: calc(8px + env(safe-area-inset-bottom, 0px));
  }

  .input-wrapper {
    min-height: 50px;
    padding: 7px;
    border-radius: 17px;
  }

  .input-field {
    font-size: 16px;
  }

  .attachment-card {
    max-width: 100%;
  }
}

@media (prefers-reduced-motion: reduce) {
  .hold-voice-btn.is-recording {
    animation: none;
  }
}

/* Codex-like composer shell: floating, two-level, while retaining Amitia actions. */
.chat-input-bar {
  padding: 8px 24px 22px;
  border-top: 0;
  background: transparent;
}
.composer-stack {
  flex-basis: 760px;
  width: min(100%, 760px);
}
.input-wrapper {
  gap: 4px;
  padding: 8px 10px 9px;
  border-color: var(--composer-border);
  border-radius: var(--radius-composer);
  background: var(--composer-bg);
  box-shadow: var(--composer-shadow);
}
.input-wrapper:focus-within {
  border-color: var(--composer-border-focus);
}
.input-row {
  display: grid;
  grid-template-columns: max-content 1fr max-content;
  grid-template-rows: auto 34px;
  align-items: center;
  gap: 2px 6px;
}
.input-body {
  grid-column: 1 / -1;
  grid-row: 1;
  min-height: 44px;
  align-items: flex-start;
}
.input-left-actions {
  grid-column: 1;
  grid-row: 2;
  min-height: 32px;
  align-self: end;
}
.input-actions {
  grid-column: 3;
  grid-row: 2;
  min-height: 32px;
  align-self: end;
}
.input-field {
  min-height: 44px;
  max-height: 180px;
  padding: 10px 4px 9px;
  font-size: var(--ac-font-size-base);
  line-height: 1.6;
}
.add-btn, .voice-mode-toggle {
  width: 30px;
  height: 30px;
}
.composer-stop-square {
  width: 12px;
  height: 12px;
  display: block;
  border-radius: 2px;
  background: currentColor;
}
.composer-send-arrow {
  font-size: 18px;
}
.input-left-actions > .el-button,
.input-actions > .el-button {
  min-width: 32px !important;
  width: 32px !important;
}
.composer-context { padding-bottom: 4px; }
.reply-preview-bar { margin-bottom: 2px; }
@media (max-width: 768px) {
  .chat-input-bar { padding: 6px 8px calc(10px + var(--ac-safe-area-bottom)); }
  .composer-stack { flex-basis: 100%; width: 100%; }
  .input-wrapper { border-radius: 13px; }
  .input-actions { position: relative; right: -3px; }
  .input-field { max-height: 132px; }
}


.attachment-card .is-error {
  color: var(--el-color-danger);
}
</style>
