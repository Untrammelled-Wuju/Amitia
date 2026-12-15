<!--
SPDX-FileCopyrightText: 2026 彭旭
SPDX-License-Identifier: AGPL-3.0-only
-->
<template>
  <div class="messages-area-host">
    <div
      ref="rootEl"
      v-bind="$attrs"
      class="messages-area"
      data-amitia-ui="chat.messages"
      @scroll="$emit('scroll')"
      @wheel="$emit('wheel', $event)"
      @touchstart="$emit('touchStart', $event)"
      @touchmove="$emit('touchMove', $event)"
      @touchend="$emit('touchEnd')"
    >
    <div class="pull-indicator" :class="{ pulling: isPulling, ready: pullReady }">
      <el-icon :size="18" class="pull-icon" :class="{ spin: pullLoading }">
        <Loading v-if="pullLoading" />
        <ArrowDown v-else />
      </el-icon>
      <span>{{ pullText }}</span>
    </div>

    <ExtensionSlot
      v-if="visibleMessages.length === 0 && !sending"
      class="empty-chat-frame"
      slot-id="chat.empty.frame"
      :context="extensionContext || {}"
      fallback="default"
      layout="stack"
      surface-role="main"
    >
      <div class="empty-chat">
        <ExtensionSlot
          slot-id="chat.empty.brand_mark"
          :context="extensionContext || {}"
          fallback="default"
          layout="inline"
          surface-role="status"
          bare
        >
          <div class="empty-icon"><el-icon :size="48"><ChatDotRound /></el-icon></div>
        </ExtensionSlot>
        <template v-if="workspaceName">
          <p class="empty-text empty-text--project">你好，我是 {{ charName || "Amitia" }}</p>
          <p class="empty-hint">你想在 {{ workspaceName }} 中构建什么？</p>
        </template>
        <template v-else-if="noCharacters">
          <p class="empty-text">还没有可以对话的角色</p>
          <p class="empty-hint">请先在「角色」中创建角色，然后回到这里开始对话。</p>
        </template>
        <template v-else>
          <p class="empty-text">你好，我是 {{ charName || "AI 陪伴角色" }}</p>
          <p class="empty-hint">随时可以和我聊聊天，或者做你想做的事。</p>
        </template>
        <ExtensionSlot
          slot-id="chat.empty.workspace"
          :context="{ ...(extensionContext || {}), workspaceName }"
          fallback="none"
          layout="stack"
          surface-role="main"
          bare
        />
        <ExtensionSlot
          slot-id="chat.empty.workspace.directory_flow"
          :context="{ ...(extensionContext || {}), workspaceName }"
          fallback="none"
          layout="stack"
          surface-role="main"
        />
        <ExtensionSlot
          slot-id="chat.empty.agent_preset"
          :context="extensionContext || {}"
          fallback="none"
          layout="inline"
          surface-role="main"
          render-fallback-while-scope-pending
        />
        <ExtensionSlot
          slot-id="chat.empty.options"
          :context="extensionContext || {}"
          fallback="none"
          layout="inline"
          surface-role="main"
          render-fallback-while-scope-pending
        />
        <ChatEmptyStateExtensionHost :context="extensionContext || {}" />
      </div>
    </ExtensionSlot>

    <ExtensionSlot
      slot-id="chat.conversation.flow"
      :context="extensionContext || {}"
      fallback="default"
      layout="stack"
      surface-role="main"
      bare
    >
    <div class="conversation-flow-content">
    <template v-for="item in flowItems" :key="item.key">
      <div
        v-if="item.kind === 'message'"
        :data-message-id="item.message.id"
        :data-amitia-ui="messageSemanticTarget(item.message)"
        class="conversation-flow-item conversation-flow-item--message"
        :class="{
          'conversation-flow-item--assistant': item.message.role === 'assistant',
          'conversation-flow-item--continuation': item.isAssistantContinuation === true,
        }"
      >
        <ConversationDividerLine
          v-if="item.showRoleSwitchDivider"
          class="conversation-role-switch"
          :text="`当前对话角色已切换为 ${roleSwitchName(item.roleSwitchCharacterId)}`"
        />
        <ExtensionSlot
          v-if="hasMessageSlotRenderer(item.message)"
          slot-id="chat.message.renderer"
          :context="messageSlotContext(item.message, item)"
          fallback="default"
          layout="stack"
          surface-role="message"
        />
        <UIProviderHost
          v-else
          capability="conversation.message_renderer"
          :provider-id="messageRendererId(item.message)"
          :fallback="ChatBubble"
          :context="{ ...(extensionContext || {}), message: messageContext(item.message, item) }"
          :actions="messageActions(item.message)"
          :message="item.message"
          :char-name="messageCharacterName(item.message)"
          :char-avatar="messageCharacterAvatar(item.message)"
          :character-id="messageCharacterId(item.message)"
          :status="item.message.status"
          :show-avatar="item.showAssistantIdentity !== false"
          :show-header="item.showAssistantIdentity !== false"
          :compact-bottom="item.compactAfter === true"
          :extension-context="extensionContext || {}"
          @retry="$emit('retry', $event)"
          @reply="$emit('reply', $event)"
          @edit="$emit('edit', $event)"
          @scroll-to-message="(id) => scrollToMessage(id)"
        >
          <template #badges>
            <MessageBadgeExtensionHost
              :message-id="item.message.id"
              :message-type="item.message.type || 'text'"
              :direction="item.message.role === 'user' ? 'outgoing' : item.message.role === 'assistant' ? 'incoming' : 'system'"
              :sender-type="item.message.role === 'user' ? 'user' : item.message.role === 'assistant' ? 'character' : 'system'"
              :character-id="messageCharacterId(item.message)"
              :conversation-id="item.message.conversationId || conversationId"
            />
          </template>
          <template #extension-content>
            <MessageExtensionHost
              :message="messageExtensionSummary(item.message)"
              :character-id="messageCharacterId(item.message)"
              :conversation-id="item.message.conversationId || conversationId"
            />
          </template>
          <template #actions>
            <MessageActionExtensionHost
              :message-id="item.message.id"
              :message-type="item.message.type || 'text'"
              :direction="item.message.role === 'user' ? 'outgoing' : item.message.role === 'assistant' ? 'incoming' : 'system'"
              :sender-type="item.message.role === 'user' ? 'user' : item.message.role === 'assistant' ? 'character' : 'system'"
              :character-id="messageCharacterId(item.message)"
              :conversation-id="item.message.conversationId || conversationId"
            />
          </template>
        </UIProviderHost>
      </div>

      <ConversationProjectionHost
        v-else-if="item.kind === 'node'"
        class="conversation-flow-item conversation-flow-item--node"
        :node="item.node"
        :context="extensionContext"
      />

      <div
        v-else
        class="conversation-flow-item conversation-flow-item--error"
        data-amitia-ui="chat.error.notice"
      >
        <div class="conversation-error-card">
          <p class="conversation-error-summary">{{ item.notice.summary }}</p>
          <div v-if="item.notice.metadata.length" class="conversation-error-meta">
            <span
              v-for="entry in item.notice.metadata"
              :key="entry.key"
              class="conversation-error-tag"
            >
              {{ entry.key }}: {{ entry.value }}
            </span>
          </div>
          <div class="conversation-error-actions">
            <button
              v-if="item.message"
              type="button"
              class="conversation-error-retry"
              data-amitia-ui="chat.error.retry"
              @click="$emit('retry', item.message)"
            >
              重试
            </button>
            <button
              v-if="item.notice.hasDetails"
              type="button"
              class="conversation-error-action"
              data-amitia-ui="chat.error.toggle-detail"
              @click="toggleErrorDetail(item.key)"
            >
              {{ expandedErrorKeys.has(item.key) ? "收起原始报错" : "查看原始报错" }}
            </button>
            <button
              type="button"
              class="conversation-error-action"
              data-amitia-ui="chat.error.copy"
              @click="copyErrorDetail(item.notice.rawDetail)"
            >
              复制原始报错
            </button>
          </div>
          <pre
            v-if="item.notice.hasDetails && expandedErrorKeys.has(item.key)"
            class="conversation-error-raw"
            data-amitia-ui="chat.error.raw"
          >{{ item.notice.rawDetail }}</pre>
        </div>
      </div>
    </template>
    </div>
    </ExtensionSlot>

    <ConversationDividerLine
      v-if="pendingRoleSwitchName"
      class="conversation-role-switch conversation-role-switch--pending"
      :text="`当前对话角色已切换为 ${pendingRoleSwitchName}`"
    />

    <ChatBanners
      :model-missing="modelMissing === true"
      :is-offline="isOffline === true"
      :import-context="importContext ?? null"
      :show-import-detail="showImportDetail === true"
      @close-import="$emit('closeImport')"
      @toggle-import-detail="$emit('toggleImportDetail')"
    />

    <ConversationDividerLine v-if="noticeText" class="conversation-notice-line" :text="noticeText" />

    <transition name="fade">
      <div v-if="showScrollBtn" class="scroll-btn-anchor">
        <el-button
          :icon="ArrowDown"
          circle
          size="small"
          class="scroll-btn"
          @click="$emit('scrollToBottom')"
        />
      </div>
    </transition>
    </div>
    <OverlayScrollbar :target="rootEl" />
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from "vue";
import { ElMessage } from "element-plus";
import { ChatDotRound, ArrowDown, Loading } from "@element-plus/icons-vue";
import ChatBubble from "./ChatBubble.vue";
import ChatBanners from "./ChatBanners.vue";
import ConversationDividerLine from "./ConversationDividerLine.vue";
import MessageExtensionHost from "./extension/chat/MessageExtensionHost.vue";
import ChatEmptyStateExtensionHost from "./extension/chat/ChatEmptyStateExtensionHost.vue";
import MessageActionExtensionHost from "./extension/chat/MessageActionExtensionHost.vue";
import MessageBadgeExtensionHost from "./extension/chat/MessageBadgeExtensionHost.vue";
import ConversationProjectionHost from "./extension/chat/ConversationProjectionHost.vue";
import ExtensionSlot from "./extension/ExtensionSlot.vue";
import UIProviderHost from "./ui-runtime/UIProviderHost.vue";
import OverlayScrollbar from "./OverlayScrollbar.vue";
import { useExtensionUIStore } from "@/stores/extensionUI";
import { browserClientPluginRuntime } from "@/ui-runtime/clientPluginRuntime";
import { hasUnifiedSlotItem } from "@/ui-runtime/slotLedger";
import { acknowledgeClientRuntimeSessionState, fetchClientRuntimeSessionState, fetchConversationUIEventsBeforeSequence } from "@/api/extension";
import { createConversationUIEventStream } from "@/composables/useConversationUIEventStream";
import { resolveMessageRenderer } from "@/ui-runtime/messageRendererRegistry";
import {
projectTurnErrorNotice,
shouldShowTurnErrorNotice,
type TurnErrorNotice,
} from "@/conversation/rendering/errorNoticeProjection";
import {
  getMessageCharacterId,
  getMessageUIKey,
  shouldShowRoleSwitch,
  shouldShowAssistantIdentity,
} from "@/utils/message-order";
import {
  ConversationNodeAssembler,
  compareTimeline,
  durableConversationEvents,
  listProgrammaticConversationNodeDefinitions,
  loadConversationEventJournal,
  mergeConversationEvents,
  messageHistoryEvents,
  subscribeProgrammaticConversationNodeDefinitions,
  subscribeConversationRuntimeEvents,
  type ConversationNode,
  type DurableConversationUIEventRecord,
  type RuntimeConversationEvent,
} from "@/ui-runtime/conversationProjection";

defineOptions({ inheritAttrs: false });

const props = defineProps<{
  messages: any[];
  historyMessages?: any[];
  charName: string;
  charAvatar: string;
  characterId: string;
  sending: boolean;
  showScrollBtn: boolean;
  isPulling: boolean;
  pullReady: boolean;
  noCharacters?: boolean;
  pullLoading: boolean;
  pullText: string;
  characters?: any[];
  notice?: string;
  modelMissing?: boolean;
  isOffline?: boolean;
  importContext?: Record<string, unknown> | null;
  showImportDetail?: boolean;
  modelError?: string;
  deviceOwned?: boolean;
  isGroup?: boolean;
  extensionContext?: Record<string, unknown>;
  providerActions?: Record<string, (input?: unknown) => unknown | Promise<unknown>>;
}>();

const emit = defineEmits<{
  scroll: [];
  wheel: [e: WheelEvent];
  touchStart: [e: TouchEvent];
  touchMove: [e: TouchEvent];
  touchEnd: [];
  retry: [msg: any];
  reply: [msg: any];
  edit: [msg: any];
  closeImport: [];
  toggleImportDetail: [];
  scrollToBottom: [];
  contentLoading: [conversationId: string];
  contentReady: [conversationId: string];
}>();

const store = useExtensionUIStore();
const rootEl = ref<HTMLElement>();
const runtimeEvents = ref<RuntimeConversationEvent[]>([]);
const durableEvents = ref<RuntimeConversationEvent[]>([]);
const conversationNodes = ref<ConversationNode[]>([]);
const expandedErrorKeys = reactive(new Set<string>());
const conversationAssembler = new ConversationNodeAssembler();
let unsubscribeConversationEvents: (() => void) | null = null;
let unsubscribeConversationDefinitions: (() => void) | null = null;
let stopCanonicalConversationStream: (() => void) | null = null;
let durableRequestGeneration = 0;

const visibleMessages = computed(() => props.messages);
const historyMessages = computed(() => props.historyMessages ?? props.messages);
const noticeText = computed(() => String(props.notice ?? "").trim());
const conversationId = computed(() => String(
  props.extensionContext?.conversationId ?? historyMessages.value[0]?.conversationId ?? visibleMessages.value[0]?.conversationId ?? "",
));
const workspaceName = computed(() => {
  const workspace = props.extensionContext?.workspace as
    | Record<string, unknown>
    | null
    | undefined;
  return String(workspace?.workspaceName ?? workspace?.name ?? "").trim();
});
const projectionContributions = computed(() => store.getVisibleContributions("chat.conversation.node", {
  ...(props.extensionContext ?? {}),
  conversationId: conversationId.value,
}));

type FlowItem =
  | {
      kind: "message";
      key: string;
      message: any;
      sequence?: number;
      timestamp: string;
      showAssistantIdentity?: boolean;
      isAssistantContinuation?: boolean;
      compactAfter?: boolean;
      showRoleSwitchDivider?: boolean;
      roleSwitchCharacterId?: string;
    }
  | { kind: "node"; key: string; node: ConversationNode; sequence?: number; timestamp: string }
  | { kind: "error"; key: string; notice: TurnErrorNotice; message?: any; sequence?: number; timestamp: string };

const flowItems = computed<FlowItem[]>(() => {
  const items: FlowItem[] = visibleMessages.value.map((message, index) => ({
      kind: "message",
      key: `message:${getMessageUIKey(message, index)}`,
      message,
      sequence: finiteNumber(message?.seq ?? message?.sequence),
      timestamp: String(message?.createdAt ?? message?.timestamp ?? ""),
    }));
  for (const node of conversationNodes.value) {
    items.push({
      kind: "node",
      key: `node:${node.nodeId}`,
      node,
      sequence: node.anchorSeq,
      timestamp: node.anchorTimestamp,
    });
  }
  const ordered = items.sort((a, b) => {
    const anchorOrder = compareAnchorOrder(a, b);
    if (anchorOrder !== 0) return anchorOrder;
    const order = compareTimeline(a.sequence, a.timestamp, b.sequence, b.timestamp);
    if (order !== 0) return order;
    if (a.kind !== b.kind) return a.kind === "message" ? -1 : 1;
    return a.key.localeCompare(b.key);
  });
  let previousMessage: any = null;
  for (const item of ordered) {
    if (item.kind !== "message") {
      previousMessage = null;
      continue;
    }
    item.showAssistantIdentity = shouldShowAssistantIdentity(
      item.message,
      previousMessage,
    );
    item.isAssistantContinuation =
      item.message?.role === "assistant" &&
      item.showAssistantIdentity === false;
    item.showRoleSwitchDivider = !props.isGroup && shouldShowRoleSwitch(
      previousMessage,
      item.message,
    );
    item.roleSwitchCharacterId = getMessageCharacterId(item.message);
    previousMessage = item.message;
  }
  for (let index = 0; index < ordered.length; index += 1) {
    const item = ordered[index];
    const next = ordered[index + 1];
    if (item.kind !== "message") continue;
    item.compactAfter =
      item.message?.role === "assistant" &&
      next?.kind === "message" &&
      next.isAssistantContinuation === true;
  }
  const lastMessage = visibleMessages.value[visibleMessages.value.length - 1];
  if (shouldShowTurnErrorNotice(lastMessage, props.modelError)) {
    const messageIndex = ordered.findIndex(
      (candidate) => candidate.kind === "message" && candidate.message?.id === lastMessage.id,
    );
    if (messageIndex >= 0) {
      const assistantFailed = lastMessage.role === "assistant";
      ordered.splice(messageIndex + 1, 0, {
        kind: "error",
        key: assistantFailed
          ? `error:${lastMessage.assistantTurn?.id || lastMessage.id}`
          : `error:send:${lastMessage.id}`,
        notice: assistantFailed
          ? projectTurnErrorNotice(lastMessage.assistantTurn, props.modelError)
          : projectTurnErrorNotice(undefined, props.modelError?.trim() || "发送失败"),
        message: retrySourceFor(lastMessage, visibleMessages.value),
        sequence: finiteNumber(lastMessage?.seq ?? lastMessage?.sequence),
        timestamp: String(lastMessage?.createdAt ?? lastMessage?.timestamp ?? ""),
      });
    }
  }
  return ordered;
});

function toggleErrorDetail(key: string) {
  if (expandedErrorKeys.has(key)) {
    expandedErrorKeys.delete(key);
  } else {
    expandedErrorKeys.add(key);
  }
}

async function copyErrorDetail(detail: string) {
  try {
    if (!navigator.clipboard?.writeText) {
      throw new Error("当前环境不支持剪贴板写入");
    }
    await navigator.clipboard.writeText(detail);
    ElMessage.success("已复制完整原始报错");
  } catch (error) {
    console.error("[original-error]", error);
    ElMessage.error(error instanceof Error ? error.message : String(error));
  }
}

function resolveCharacter(characterId: unknown) {
  const id = String(characterId || "").trim();
  const character = props.characters?.find(
    (item: any) => String(item?.id || "") === id,
  );
  if (character) {
    return {
      id,
      name: String(character.name || "未知角色"),
      avatar: String(character.avatar || ""),
    };
  }
  if (!id) {
    return {
      id: props.characterId,
      name: props.charName || "未知角色",
      avatar: props.charAvatar,
    };
  }
  if (id === props.characterId) {
    return {
      id,
      name: props.charName || "未知角色",
      avatar: props.charAvatar,
    };
  }
  return { id, name: "未知角色", avatar: "" };
}

function messageCharacterId(msg: any) {
  return resolveCharacter(getMessageCharacterId(msg)).id;
}

function messageCharacterName(msg: any) {
  return String(msg?.characterName || "").trim() || resolveCharacter(getMessageCharacterId(msg)).name;
}

function messageCharacterAvatar(msg: any) {
  return String(msg?.characterAvatar || "").trim() || resolveCharacter(getMessageCharacterId(msg)).avatar;
}

function roleSwitchName(characterId: unknown) {
  return resolveCharacter(characterId).name;
}

const pendingRoleSwitchName = computed(() => {
  if (props.isGroup) return "";
  const lastMessage = visibleMessages.value[visibleMessages.value.length - 1];
  if (!lastMessage || !props.characterId) return "";
  if (!shouldShowRoleSwitch(lastMessage, { characterId: props.characterId })) {
    return "";
  }
  return resolveCharacter(props.characterId).name;
});

function compareAnchorOrder(a: FlowItem, b: FlowItem): number {
  if (a.kind !== "message" || b.kind !== "message") return 0;
  const aId = String(a.message?.id || "");
  const bId = String(b.message?.id || "");
  const aAnchor = String(a.message?.anchorMessageId || "");
  const bAnchor = String(b.message?.anchorMessageId || "");
  if (aAnchor && aAnchor === bId) return 1;
  if (bAnchor && bAnchor === aId) return -1;
  return 0;
}

function rebuildConversationEventLog() {
  const id = conversationId.value;
  if (!id) {
    runtimeEvents.value = [];
    conversationAssembler.setContributions([]);
    conversationAssembler.replaceEvents([]);
    conversationNodes.value = [];
    return;
  }
  runtimeEvents.value = mergeConversationEvents(
    messageHistoryEvents(historyMessages.value, id),
    durableEvents.value.filter((event) => event.conversationId === id),
    loadConversationEventJournal(id),
    runtimeEvents.value.filter((event) => event.conversationId === id && event.source !== "history" && event.source !== "durable"),
  );
  conversationAssembler.setContributions(projectionContributions.value);
  conversationAssembler.setProgrammaticDefinitions(listProgrammaticConversationNodeDefinitions());
  conversationAssembler.replaceEvents(runtimeEvents.value);
  conversationNodes.value = conversationAssembler.nodes();
}

async function loadDurableConversationEventWindow(id: string) {
  const generation = ++durableRequestGeneration;
  if (!id) {
    stopCanonicalConversationStream?.();
    stopCanonicalConversationStream = null;
    durableEvents.value = [];
    rebuildConversationEventLog();
    return;
  }
  const records: DurableConversationUIEventRecord[] = [];
  const pageSize = 2000;
  let beforeSequence = 0;
  try {
    while (true) {
      const page = await fetchConversationUIEventsBeforeSequence(id, beforeSequence, pageSize);
      if (generation !== durableRequestGeneration || id !== conversationId.value) return;
      const items = page.items ?? [];
      if (items.length > 0) {
        records.unshift(...items);
        const firstSequence = finiteNumber(items[0]?.sequence) ?? 0;
        if (firstSequence <= 0 || firstSequence === beforeSequence) break;
        beforeSequence = firstSequence;
      }
      if (items.length < pageSize) break;
    }
    durableEvents.value = durableConversationEvents(records, id);
  } catch (error) {
  console.error("[original-error]", error);
if (generation !== durableRequestGeneration || id !== conversationId.value) return;
    durableEvents.value = [];
  }
  rebuildConversationEventLog();
  if (generation !== durableRequestGeneration || id !== conversationId.value) return;
  startCanonicalConversationStream(id);
}

function startCanonicalConversationStream(id: string) {
  stopCanonicalConversationStream?.();
  stopCanonicalConversationStream = null;
  if (!id) return;
  const afterSequence = durableEvents.value.reduce((max, event) => Math.max(max, finiteNumber(event.sequence) ?? 0), 0);
  stopCanonicalConversationStream = createConversationUIEventStream({
    conversationId: id,
    afterSequence,
    onEvent: (record) => {
      if (id !== conversationId.value) return;
      const event = durableConversationEvents([record], id)[0];
      if (!event) return;
      durableEvents.value = mergeConversationEvents(durableEvents.value, [event]);
      runtimeEvents.value = mergeConversationEvents(runtimeEvents.value, [event]);
      conversationAssembler.append(event);
      conversationNodes.value = conversationAssembler.nodes();
    },
  });
}

function consumeConversationEvent(event: RuntimeConversationEvent) {
  if (!event.conversationId || event.conversationId !== conversationId.value) return;
  runtimeEvents.value = mergeConversationEvents(runtimeEvents.value, [event]);
  conversationAssembler.append(event);
  conversationNodes.value = conversationAssembler.nodes();
}

let clientRuntimeSessionGeneration = 0;
async function loadClientRuntimeSession(id: string) {
  const generation = ++clientRuntimeSessionGeneration;
  const scopeGeneration = await browserClientPluginRuntime.activateConversationScope(id);
  if (!id || props.deviceOwned) return;
  try {
    const state = await fetchClientRuntimeSessionState(id);
    if (generation !== clientRuntimeSessionGeneration || id !== conversationId.value) return;
    const applied = await browserClientPluginRuntime.synchronizeSession(state as any, {
      expectedScopeGeneration: scopeGeneration,
    });
    if (!applied || generation !== clientRuntimeSessionGeneration || id !== conversationId.value) return;

    const hasPendingActivation = (state.packages ?? []).some((item) => {
      const transition = String(item.transitionState ?? "").toLowerCase();
      return !!item.running && !!item.targetVersion && (transition === "starting" || transition === "awaiting_client");
    });
    if (hasPendingActivation) {
      const committed = await acknowledgeClientRuntimeSessionState(id, Number(state.revision ?? 0));
      if (generation !== clientRuntimeSessionGeneration || id !== conversationId.value) return;
      await browserClientPluginRuntime.synchronizeSession(committed as any, {
        expectedScopeGeneration: scopeGeneration,
      });
    }
  } catch (error) {
  console.error("[original-error]", error);
}
}

watch(() => [conversationId.value, historyMessages.value, projectionContributions.value] as const, rebuildConversationEventLog, { deep: true });
watch(conversationId, (id, previousId) => {
  const adoptingDraft = !previousId && Boolean(id) && props.sending && props.messages.length > 0;
  if (!adoptingDraft) emit("contentLoading", id);
  void Promise.allSettled([
    loadDurableConversationEventWindow(id),
    loadClientRuntimeSession(id),
  ]).then((results) => {
    for (const result of results) {
      if (result.status === "rejected") console.error("[original-error]", result.reason);
    }
    if (id === conversationId.value) emit("contentReady", id);
  });
}, { immediate: true });

function messageContext(
  msg: any,
  presentation?: {
    showAssistantIdentity?: boolean;
    isAssistantContinuation?: boolean;
    compactAfter?: boolean;
  },
) {
  const messageType = msg.msgType || msg.type || "text";
  return {
    messageId: msg.id,
    type: messageType,
    messageType,
    extensionType: msg.extensionType || "",
    role: msg.role,
    status: msg.status,
    content: msg.content || msg.text || "",
    altText: msg.altText || "",
    imageUrl: msg.imageUrl || "",
    videoUrl: msg.videoUrl || "",
    audioUrl: msg.audioUrl || "",
    originalAssetReference: msg.originalAssetReference || "",
    fallbackAssetReference: msg.fallbackAssetReference || "",
    isAnimated: !!msg.isAnimated,
    width: msg.width || 0,
    height: msg.height || 0,
    attachments: msg.attachments || [],
    metadata: msg.metadata || {},
    characterId: messageCharacterId(msg),
    characterName: messageCharacterName(msg),
    characterAvatar: messageCharacterAvatar(msg),
    showAssistantIdentity: presentation?.showAssistantIdentity !== false,
    isAssistantContinuation: presentation?.isAssistantContinuation === true,
    compactBottom: presentation?.compactAfter === true,
  };
}

function messageSemanticTarget(msg: any) {
  const messageType = String(msg?.msgType || msg?.type || "").toLowerCase();
  if (messageType.includes("tool") || msg?.assistantTurn?.items?.some((item: any) => String(item?.type || "").toLowerCase().includes("tool"))) {
    return "chat.message.tool";
  }
  if (messageType.includes("code")) return "chat.message.code";
  if (Array.isArray(msg?.attachments) && msg.attachments.length > 0) return "chat.attachment";
  return msg?.role === "user" ? "chat.message.user" : "chat.message.assistant";
}

function messageSlotContext(
  msg: any,
  presentation?: {
    showAssistantIdentity?: boolean;
    isAssistantContinuation?: boolean;
    compactAfter?: boolean;
  },
) {
  const messageType = msg.msgType || msg.type || "text";
  return {
    ...(props.extensionContext ?? {}),
    messageId: msg.id,
    messageType,
    direction: msg.role === "user" ? "outgoing" : msg.role === "assistant" ? "incoming" : "system",
    senderType: msg.role === "user" ? "user" : msg.role === "assistant" ? "character" : "system",
    characterId: messageCharacterId(msg),
    conversationId: msg.conversationId || conversationId.value,
    message: messageContext(msg, presentation),
    showAssistantIdentity: presentation?.showAssistantIdentity !== false,
    isAssistantContinuation: presentation?.isAssistantContinuation === true,
    compactBottom: presentation?.compactAfter === true,
  };
}

function hasMessageSlotRenderer(msg: any): boolean {
  browserClientPluginRuntime.slots.revision.value;
  const slotId = "chat.message.renderer";
  const contract = store.slotsById.get(slotId) ?? browserClientPluginRuntime.slots.getDefinition(slotId);
  return hasUnifiedSlotItem(
    contract,
    store.getVisibleContributions(slotId, messageSlotContext(msg)),
    browserClientPluginRuntime.slots.listContributions(slotId),
  );
}

function messageRendererId(msg: any): string | undefined {
  return resolveMessageRenderer(
    store.getProviders("conversation.message_renderer"),
    store.getResolvedProvider("conversation.message_renderer"),
    msg,
    store.snapshot?.providerContext,
  )?.providerId;
}

function messageActions(msg: any) {
  return {
    ...(props.providerActions ?? {}),
    "conversation.retry": async () => emit("retry", msg),
    "conversation.reply": async () => emit("reply", msg),
    "conversation.edit": async () => emit("edit", msg),
    "conversation.scrollToMessage": async (input?: unknown) => scrollToMessage(String((input as any)?.messageId ?? input ?? msg.id)),
  };
}

function messageExtensionSummary(msg: any) {
  const messageType = msg.msgType || msg.type || "text";
  return {
    messageId: msg.id,
    type: messageType,
    messageType,
    direction: msg.role === "user" ? "outgoing" : msg.role === "assistant" ? "incoming" : "system",
    senderType: msg.role === "user" ? "user" : msg.role === "assistant" ? "character" : "system",
    createdAt: msg.createdAt || "",
    status: msg.status || "sent",
    hasText: !!(msg.content || msg.text),
    attachmentTypes: msg.attachments?.map((a: any) => a.type) || [],
    extensionType: msg.extensionType || "",
    content: msg.content || msg.text || "",
    metadata: msg.metadata || {},
  } as const;
}

function retrySourceFor(message: any, list: any[]) {
  if (!message) return undefined;
  if (message.role === "user") return message;
  return [...list].reverse().find((item) => item?.role === "user" && item.status === "failed");
}

function finiteNumber(value: unknown): number | undefined {
  const number = Number(value);
  return Number.isFinite(number) ? number : undefined;
}

function scrollToMessage(messageId: string) {
  if (!rootEl.value) return;
  const el = rootEl.value.querySelector(`[data-message-id="${messageId}"]`);
  if (el) {
    el.scrollIntoView({ behavior: "smooth", block: "center" });
    el.classList.add("highlight-flash");
    setTimeout(() => el.classList.remove("highlight-flash"), 2000);
  }
}

onMounted(() => {
  if (!store.snapshot) void store.refreshSnapshot();
  rebuildConversationEventLog();
  unsubscribeConversationEvents = subscribeConversationRuntimeEvents(consumeConversationEvent);
  unsubscribeConversationDefinitions = subscribeProgrammaticConversationNodeDefinitions(rebuildConversationEventLog);
});

onBeforeUnmount(() => {
  unsubscribeConversationEvents?.();
  unsubscribeConversationDefinitions?.();
  stopCanonicalConversationStream?.();
  stopCanonicalConversationStream = null;
});
defineExpose({ rootEl });
</script>

<style scoped>
.messages-area-host {
  position: relative;
  width: 100%;
  flex: 1 1 0;
  min-height: 0;
  display: flex;
  flex-direction: column;
}

.messages-area {
  width: 100%;
  margin: 0 auto;
  flex: 1 1 0;
  min-height: 0;
  overflow-y: auto;
  scrollbar-width: none;
  overscroll-behavior-y: contain;
  padding: calc(var(--chat-header-h, 0px) + 24px) 32px calc(var(--chat-composer-h, 0px) + 32px);
  position: relative;
}

.messages-area::-webkit-scrollbar {
  display: none;
}

.conversation-flow-content {
  display: contents;
}

.empty-chat-frame > :deep(.extension-slot__default) {
  display: flex;
  flex: 1 0 auto;
  flex-direction: column;
}

.empty-chat {
  display: flex;
  flex: 1 0 auto;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  text-align: center;
  padding: 40px 20px;
}

.empty-icon {
  color: var(--ac-color-text-muted);
  margin-bottom: 14px;
  opacity: 0.58;
}

.empty-text {
  margin-bottom: 7px;
  color: var(--text-primary);
  font-size: 18px;
  font-weight: var(--ac-font-weight-medium);
  letter-spacing: -0.2px;
}
.empty-text--project {
  font-weight: var(--ac-font-weight-semibold);
}

.empty-hint {
  max-width: 360px;
  color: var(--text-muted);
  font-size: 12px;
}

.empty-chat :deep(.extension-slot) { width: min(100%, 680px); margin-top: 20px; }



.messages-area > [data-message-id] { width: min(100%, 820px); margin: 0 auto; }

.conversation-flow-item--assistant {
  margin-bottom: 0;
}

.conversation-flow-item--error {
  width: min(100%, 820px);
  margin: 0 auto 38px;
}

.conversation-error-card {
  padding: 12px 14px;
  border: 1px solid color-mix(in srgb, var(--ac-color-danger, #e5484d) 35%, transparent);
  border-radius: 10px;
  background: color-mix(in srgb, var(--ac-color-danger, #e5484d) 6%, transparent);
  color: var(--ac-color-danger, #e5484d);
  font-size: 12px;
  line-height: 1.5;
}

.conversation-error-summary {
  margin: 0;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

.conversation-error-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: 8px;
}

.conversation-error-tag {
  padding: 1px 8px;
  border-radius: 999px;
  border: 1px solid color-mix(in srgb, var(--ac-color-danger, #e5484d) 28%, transparent);
  font-size: 11px;
  line-height: 18px;
}

.conversation-error-actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  margin-top: 10px;
}

.conversation-error-retry,
.conversation-error-action {
  padding: 2px 12px;
  border: 1px solid var(--ac-color-danger, #e5484d);
  border-radius: 999px;
  background: transparent;
  color: var(--ac-color-danger, #e5484d);
  font-size: 12px;
  line-height: 18px;
  cursor: pointer;
}

.conversation-error-action {
  border-color: color-mix(in srgb, var(--ac-color-danger, #e5484d) 40%, transparent);
}

.conversation-error-retry:hover,
.conversation-error-action:hover {
  background: color-mix(in srgb, var(--ac-color-danger, #e5484d) 12%, transparent);
}

.conversation-error-raw {
  margin: 10px 0 0;
  padding: 10px 12px;
  max-height: 280px;
  overflow: auto;
  border-radius: 8px;
  border: 1px solid var(--ac-color-border);
  background: var(--bg-secondary, rgba(0, 0, 0, 0.04));
  color: var(--text-primary);
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  font-size: 11px;
  line-height: 1.45;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

.conversation-role-switch {
  margin-top: 2px;
  margin-bottom: 20px;
}

.conversation-role-switch--pending {
  margin-top: 12px;
}

.conversation-notice-line {
  margin-bottom: 20px;
}

@media (max-width: 768px) { .messages-area { padding: 12px 8px; } }

.scroll-btn-anchor {
  position: sticky;
  bottom: calc(var(--chat-composer-h, 0px) + 12px);
  height: 0;
  display: flex;
  justify-content: center;
  pointer-events: none;
  z-index: 10;
}

.scroll-btn {
  position: relative;
  bottom: 8px;
  width: 32px !important;
  height: 32px !important;
  min-width: 32px;
  padding: 0 !important;
  border-radius: 50% !important;
  background-color: var(--tp-control) !important;
  border-color: var(--tp-border) !important;
  overflow: hidden;
  pointer-events: auto;
  box-shadow: var(--ac-shadow-md);
}

.scroll-btn:hover,
.scroll-btn:focus-visible {
  background-color: var(--tp-control-hover) !important;
  border-color: var(--tp-border-strong) !important;
}

.fade-enter-active,
.fade-leave-active {
  transition: opacity var(--ac-transition-fast);
}

.fade-enter-from,
.fade-leave-to {
  opacity: 0;
}

.pull-indicator {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 0;
  font-size: var(--ac-font-size-xs);
  color: var(--ac-color-text-muted);
  transition: opacity var(--ac-transition-fast);
  opacity: 0;
  height: 0;
  overflow: hidden;
}

.pull-indicator.pulling {
  opacity: 0.6;
  height: 36px;
  padding: 8px 0;
}
.pull-indicator.ready {
  opacity: 1;
  color: var(--ac-color-primary);
  height: 36px;
  padding: 8px 0;
}

.pull-icon.spin {
  animation: spin 0.8s linear infinite;
}

@keyframes spin {
  from {
    transform: rotate(0deg);
  }
  to {
    transform: rotate(360deg);
  }
}

@media (max-width: 768px) {
  .messages-area {
    padding: 12px 12px;
  }
}

.highlight-flash {
  animation: highlight-fade 2s ease-out;
}

@keyframes highlight-fade {
  0% {
    background-color: var(--tp-primary-light-9);
  }
  100% {
    background-color: transparent;
  }
}
</style>
