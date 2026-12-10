<template>
  <div class="amrp-root" :class="{ 'amrp-dark': resolvedMode === 'dark', 'amrp-bubbles': messageStyle === 'bubble', 'amrp-user-glass': userMessageGlass && message.role === 'user', 'amrp-user-water': userMessageWaterGlass && message.role === 'user' }">
    <div v-if="message.role === 'system'" class="amrp-system-notice">
      <slot name="badges" :message="message" />
      {{ message.markdown }}
    </div>

    <div v-else-if="message.role === 'user'" class="amrp-user-row">
      <div class="amrp-user-stack">
        <div v-if="hasReply" class="amrp-quote" @click="emit('scroll-to-message', replyId)">
          <div class="amrp-quote-bar"></div>
          <div>
            <div class="amrp-quote-name">{{ replySender }}</div>
            <div class="amrp-quote-text" :class="{ 'is-expanded': replyExpanded }">{{ replyText }}</div>
            <button v-if="replyText.length > 30 || replyText.includes('\n')" type="button" class="amrp-quote-toggle" @click.stop="replyExpanded = !replyExpanded">{{ replyExpanded ? '收起' : '展开' }}</button>
          </div>
        </div>
        <ExtensionSlot
          v-if="commandName"
          slot-id="chat.message.command"
          :context="{ ...(extensionContext || {}), messageId: message.id, conversationId: message.conversationId, command: commandName, text: message.markdown }"
          :dispatch-key="commandName"
          fallback="none"
          layout="stack"
          surface-role="message"
          render-fallback-while-scope-pending
        />
        <ExtensionSlot
          v-if="messageStyle === 'bubble'"
          slot-id="chat.message.user.text"
          :context="{ ...(extensionContext || {}), messageId: message.id, conversationId: message.conversationId, node: 'text', text: message.markdown }"
          :dispatch-key="userTextNodeKey"
          fallback="default"
          layout="stack"
          surface-role="message"
          bare
        >
          <BubbleMessageContent :message="message" :extension-context="extensionContext">
            <template #images="{ images }">
              <MessageImageSlot
                :images="images"
                :message="message"
                :extension-context="extensionContext"
              />
            </template>
          </BubbleMessageContent>
        </ExtensionSlot>
        <ExtensionSlot
          v-else
          slot-id="chat.message.user.text"
          :context="{ ...(extensionContext || {}), messageId: message.id, conversationId: message.conversationId, node: 'text', text: message.markdown }"
          :dispatch-key="userTextNodeKey"
          fallback="default"
          layout="stack"
          surface-role="message"
          bare
        >
          <div class="amrp-user-bubble">{{ message.markdown }}</div>
        </ExtensionSlot>
        <ExtensionSlot
          slot-id="chat.message.text.interaction"
          :context="{ ...(extensionContext || {}), messageId: message.id, conversationId: message.conversationId, text: message.markdown }"
          dispatch-key="text"
          fallback="none"
          layout="stack"
          surface-role="message"
          render-fallback-while-scope-pending
        />
        <template v-if="messageStyle !== 'bubble'">
          <div v-for="images in userImageGroups" :key="`user-images:${images.map((image) => image.id).join(':')}`" class="amrp-user-images">
            <MessageImageSlot
              :images="images"
              :message="message"
              :extension-context="extensionContext"
            />
          </div>
        </template>
        <div class="amrp-user-tools">
          <slot name="badges" :message="message" />
          <span class="amrp-user-time">{{ formatTime(message.createdAt) }}</span>
          <button type="button" title="引用" aria-label="引用" @click="emit('reply', message)">
            <el-icon><ChatLineSquare /></el-icon>
          </button>
          <button type="button" title="复制" aria-label="复制" @click="copyUserMessage">
            <el-icon><CopyDocument /></el-icon>
          </button>
          <button v-if="!readOnly" type="button" title="修改" aria-label="修改" @click="emit('edit', message)">
            <el-icon><EditPen /></el-icon>
          </button>
          <slot name="actions" :message="message" />
        </div>
        <slot name="extension-content" :message="message" />
      </div>
    </div>

    <article
      v-else
      class="amrp-message"
      :class="{ 'amrp-message--compact-bottom': compactBottom, 'amrp-message--single-column': messageStyle === 'bubble' || !aiAvatarEnabled }"
    >
      <div v-if="messageStyle !== 'bubble' && aiAvatarEnabled && showAvatar" class="amrp-avatar">
        <img v-if="character.avatar" :src="character.avatar" alt="" />
        <span v-else>{{ characterInitial }}</span>
      </div>
      <div v-else-if="messageStyle !== 'bubble' && aiAvatarEnabled" class="amrp-avatar-spacer"></div>
      <div class="amrp-message-body">
        <header v-if="showHeader || messageStyle === 'bubble'" class="amrp-head">
          <span v-if="aiNameEnabled && messageStyle !== 'bubble'" class="amrp-name">{{ character.name || "Amitia" }}</span>
          <span class="amrp-time">{{ formatTime(message.createdAt) }}</span>
          <slot name="badges" :message="message" />
        </header>

        <div v-if="props.message.outputComplete && !props.message.saved && !props.message.sourceRevision && streaming" class="amrp-message-state" role="status">正在确认保存…</div>
        <div v-if="stateNotice" class="amrp-message-state" :class="message.state">
          <b>{{ stateNotice.title }}</b>
          <span>{{ stateNotice.detail }}</span>
        </div>

        <BubbleMessageContent
          v-if="messageStyle === 'bubble'"
          :message="message"
          :turn="assistantTurn"
          :extension-context="extensionContext"
          :pending="streaming"
          :citation-ids="citationSources.map((source) => source.id)"
          @citation="activeCitationId = $event"
        >
          <template #avatar>
              <div v-if="aiAvatarEnabled" class="amrp-avatar bubble-avatar">
                <img v-if="character.avatar" :src="character.avatar" alt="" />
                <span v-else>{{ characterInitial }}</span>
              </div>
          </template>
          <template #identity>
            <div v-if="aiNameEnabled" class="bubble-identity">
              <span class="amrp-name">{{ character.name || 'Amitia' }}</span>
            </div>
          </template>
          <template #images="{ images }">
            <MessageImageSlot
              :images="images"
              :message="message"
              :extension-context="extensionContext"
            />
          </template>
        </BubbleMessageContent>

        <AmitiaThinkingBlock
          v-else-if="showPendingThinking"
          content=""
          state="streaming"
          :duration="0"
          :extension-context="extensionContext"
        />

        <AssistantTurnTimeline
          v-else-if="assistantTurn"
          :turn="assistantTurn"
          :citation-ids="citationSources.map((source) => source.id)"
          :extension-context="extensionContext"
          @citation="activeCitationId = $event"
        />

        <template v-else>
          <AmitiaThinkingBlock
            v-if="message.thinking"
            :content="message.thinking.content"
            :state="message.thinking.state"
            :duration="message.thinking.duration"
            :extension-context="extensionContext"
          />

          <RendererErrorBoundary label="Markdown Renderer">
            <MarkdownContent
              v-if="message.markdown"
              :source="flowBubbleText(message.markdown)"
              :streaming="message.state === 'streaming' && !props.message.outputComplete"
              :citation-ids="citationSources.map((source) => source.id)"
              :extension-context="extensionContext"
              @citation="activeCitationId = $event"
            />
          </RendererErrorBoundary>

          <template v-for="item in renderedBlocks" :key="item.key">
            <RendererErrorBoundary :label="blockLabel(item)">
            <MessageImageSlot
              v-if="item.kind === 'images'"
              :images="item.images"
              :message="message"
              :extension-context="extensionContext"
            />
              <RichBlockRenderer v-else :block="item.block" :extension-context="extensionContext" />
            </RendererErrorBoundary>
          </template>
        </template>

        <RsiEvolutionTaskCard
          v-if="evolutionReceipt"
          class="amrp-rsi-task"
          :receipt="evolutionReceipt"
          @focus-approvals="focusRSIApprovals"
        />

        <slot name="extension-content" :message="message" />

        <AmitiaCitationList
          :sources="citationSources"
          :highlight-id="activeCitationId"
          @highlight-consumed="activeCitationId = ''"
        />

        <footer
          v-if="!readOnly && (!streaming || $slots.actions)"
          class="amrp-actions"
        >
          <template v-if="!streaming">
            <div class="amrp-copy-action">
              <button type="button" title="复制" aria-label="复制" @click="copyMenuOpen = !copyMenuOpen">
                <el-icon><CopyDocument /></el-icon>
              </button>
              <div v-if="copyMenuOpen" class="amrp-copy-menu">
                <button type="button" @click="handleCopy('plain')">复制纯文本</button>
                <button type="button" @click="handleCopy('markdown')">复制 Markdown</button>
              </div>
            </div>
            <button type="button" title="回复" aria-label="回复" @click="emit('reply', message)">
              <el-icon><ChatLineSquare /></el-icon>
            </button>
            <button v-if="showFeedbackActions" type="button" title="有帮助" aria-label="有帮助" :aria-disabled="!!feedbackUnavailableReason" :class="{ 'is-active': messageFeedback?.feedbackType === 'good' }" @click="runFeedbackAction(submitHelpfulFeedback)">
              <el-icon><CircleCheck /></el-icon>
            </button>
            <button v-if="showFeedbackActions" type="button" title="需要改进" aria-label="需要改进" :aria-disabled="!!feedbackUnavailableReason" :class="{ 'is-active': ['other','too_long','too_cold','too_exaggerated','not_understand'].includes(messageFeedback?.feedbackType || '') }" @click="runFeedbackAction(submitImprovementFeedback)">
              <el-icon><CircleClose /></el-icon>
            </button>
            <button v-if="showFeedbackActions" type="button" title="报告不安全内容" aria-label="报告不安全内容" :aria-disabled="!!feedbackUnavailableReason" :class="{ 'is-active': messageFeedback?.feedbackType === 'unsafe' }" @click="runFeedbackAction(submitUnsafeFeedback)">
              <el-icon><Warning /></el-icon>
            </button>
            <button v-if="showFeedbackActions && messageFeedback" type="button" title="撤销反馈" aria-label="撤销反馈" :aria-disabled="!!feedbackUnavailableReason" @click="runFeedbackAction(removeFeedback)">
              <el-icon><Delete /></el-icon>
            </button>
          </template>
          <slot name="actions" :message="message" />
        </footer>
      </div>
    </article>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { ElMessage, ElMessageBox } from "element-plus";
import {
  ChatLineSquare,
  CircleCheck,
  CircleClose,
  CopyDocument,
  Delete,
  EditPen,
  Warning,
} from "@element-plus/icons-vue";
import { useTheme } from "@/composables/useTheme";
import { useChatAppearancePreference } from "@/composables/useChatAppearancePreference";
import type {
  AIMessageData,
  AssistantTurnData,
  CitationSource,
  RichBlock,
} from "./types";
import AssistantTurnTimeline from "./AssistantTurnTimeline.vue";
import BubbleMessageContent from "./BubbleMessageContent.vue";
import { flowBubbleText } from "./bubbleMessageProjection";
import { aimMessagePlainText, normalizeAIMessage } from "./amrp";
import { copyText } from "./utils";
import MarkdownContent from "./markdown/MarkdownContent.vue";
import AmitiaThinkingBlock from "./blocks/AmitiaThinkingBlock.vue";
import RichBlockRenderer from "./blocks/RichBlockRenderer.vue";
import AmitiaCitationList from "./blocks/AmitiaCitationList.vue";
import RendererErrorBoundary from "./blocks/RendererErrorBoundary.vue";
import MinecraftServerBlock from "./blocks/MinecraftServerBlock.vue";
import MessageImageSlot from "./MessageImageSlot.vue";
import RsiEvolutionTaskCard from "@/components/chat/RsiEvolutionTaskCard.vue";
import ExtensionSlot from "@/components/extension/ExtensionSlot.vue";
import { registerExtensionRenderer } from "./rendererRegistry";
import { createMessageFeedback, deleteMessageFeedback, loadMessageFeedback, type MessageFeedback } from "@/runtime/message-feedback";

registerExtensionRenderer({
  rendererId: "minecraft.server",
  component: MinecraftServerBlock,
  capability: "conversation.renderer",
});

type RenderItem =
  | { key: string; kind: "images"; images: Extract<RichBlock, { kind: "image" }>[] }
  | { key: string; kind: "block"; block: RichBlock };

const props = withDefaults(
  defineProps<{
    message: Record<string, any>;
    charName?: string;
    charAvatar?: string;
    characterId?: string;
    showAvatar?: boolean;
    showHeader?: boolean;
    compactBottom?: boolean;
    readOnly?: boolean;
    extensionContext?: Record<string, unknown>;
  }>(),
  {
    charName: "Amitia",
    charAvatar: "",
    characterId: "",
    showAvatar: true,
    showHeader: true,
    compactBottom: false,
    readOnly: false,
    extensionContext: () => ({}),
  },
);

const emit = defineEmits<{
  reply: [message: Record<string, any>];
  edit: [message: Record<string, any>];
  "scroll-to-message": [id: string];
}>();

const userTextNodeKey = computed(() => /(?:^|\s)#(?:session|conversation)\b/i.test(String(props.message.markdown || ""))
  ? "session"
  : "text");
const commandName = computed(() => {
  const value = String(props.message.markdown || "").trim();
  if (!value.startsWith("/")) return "";
  const token = value.slice(1).split(/\s+/, 1)[0] || "";
  return token.split(":", 1)[0];
});

const { resolvedMode } = useTheme();
const { messageStyle, userMessageGlass, userMessageWaterGlass, aiAvatarEnabled, aiNameEnabled, aiAvatarRadius } = useChatAppearancePreference();
const activeCitationId = ref("");
const copyMenuOpen = ref(false);
const messageFeedback = ref<MessageFeedback | null>(null);
const feedbackBusy = ref(false);
const message = computed<AIMessageData>(() =>
  normalizeAIMessage(props.message, {
    id: props.characterId,
    name: props.charName,
    avatar: props.charAvatar,
  }),
);
const evolutionReceipt = computed(() => props.message?.evolutionReceipt ?? null);
function focusRSIApprovals() {
  window.dispatchEvent(new CustomEvent("amitia:rsi-focus-approvals"));
}
const assistantTurn = computed<AssistantTurnData | null>(() => {
  const raw = props.message?.assistantTurn;
  if (!raw || typeof raw !== "object") return null;
  const turn = raw as AssistantTurnData;
  const items = Array.isArray(turn.items) ? [...turn.items] : [];
  items.sort((left, right) => Number(left.sequence || 0) - Number(right.sequence || 0));
  return { ...turn, items };
});
const citationSources = computed<CitationSource[]>(() => {
  const byId = new Map<string, CitationSource>();
  for (const source of message.value.sources) {
    const id = String(source.id || "").trim();
    if (id) byId.set(id, source);
  }
  if (Array.isArray(message.value.raw?.citationSnapshot)) {
    return [...byId.values()].sort(compareCitationSources);
  }
  return [...byId.values()].sort(compareCitationSources);
});

function compareCitationSources(left: CitationSource, right: CitationSource): number {
  const leftNumber = Number(left.id);
  const rightNumber = Number(right.id);
  if (Number.isFinite(leftNumber) && Number.isFinite(rightNumber)) return leftNumber - rightNumber;
  return left.id.localeCompare(right.id);
}
const showPendingThinking = computed(() => {
  const turn = assistantTurn.value;
  if (!turn) return !props.message.outputComplete && ["queued", "streaming"].includes(message.value.state) && !message.value.markdown && !message.value.thinking && !message.value.blocks.length;
  if (turn.items.length > 0) return false;
  return ["queued", "running", "streaming", "waiting_approval", "waiting_tool", "cancelling"].includes(
    String(turn.status || "").toLowerCase(),
  );
});
const character = computed(() => message.value.character ?? { id: "", name: props.charName });
const characterInitial = computed(() => (character.value.name || "A").trim().slice(0, 1));
const streaming = computed(() => message.value.state === "streaming" || message.value.state === "queued");
const hasReply = computed(() => Boolean(props.message.replyToMessageId));
const replyId = computed(() => String(props.message.replyToMessageId ?? ""));
const replySender = computed(() => String(props.message.replyToRole === "user" ? "你" : props.charName));
const replyText = computed(() => String(props.message.replyToExcerpt || "原消息内容不可用"));
const replyExpanded = ref(false);
watch(() => props.message.id, () => { replyExpanded.value = false; });
const isAssistant = computed(() => message.value.role === "assistant");
const showFeedbackActions = computed(() => !props.readOnly && props.message.readOnly !== true && isAssistant.value);
const feedbackReady = computed(() => showFeedbackActions.value && !streaming.value && props.message.saved !== false && Number(props.message.sourceRevision) > 0 && Boolean(props.message.id && props.characterId));
const feedbackUnavailableReason = computed(() => {
  if (feedbackBusy.value) return "正在处理反馈，请稍后重试。";
  if (feedbackReady.value) return "";
  if (!props.characterId) return "当前消息缺少可用于反馈的角色信息。";
  return "当前消息尚不可反馈，请等待回复保存后再试。";
});
const feedbackIdentity = computed(() => JSON.stringify([props.message.id, props.characterId, props.message.ownerId, props.message.executionScope, feedbackReady.value]));
let feedbackGeneration = 0;

async function runFeedbackAction(action: () => Promise<void>) {
  if (feedbackUnavailableReason.value) {
    ElMessage.warning(feedbackUnavailableReason.value);
    return;
  }
  feedbackBusy.value = true;
  try {
    await action();
  } finally {
    feedbackBusy.value = false;
  }
}

async function refreshFeedback() {
  const generation = ++feedbackGeneration;
  const identity = feedbackIdentity.value;
  messageFeedback.value = null;
  if (!feedbackReady.value) return;
  try {
    const result = await loadMessageFeedback(String(props.message.id), props.characterId, props.message.executionScope);
    if (generation === feedbackGeneration && identity === feedbackIdentity.value) messageFeedback.value = result;
  } catch (error) {
  console.error("[original-error]", error);
}
}

async function saveFeedback(feedbackType: string, reason = "") {
  if (!feedbackReady.value) throw new Error("当前回复尚未保存或不可反馈");
  const identity = feedbackIdentity.value;
  const generation = ++feedbackGeneration;
  const result = await createMessageFeedback(String(props.message.id), props.characterId, feedbackType, reason, props.message.executionScope);
  if (identity !== feedbackIdentity.value || generation !== feedbackGeneration) throw new Error("消息归属已变化，请重新操作");
  messageFeedback.value = result;
}

async function submitHelpfulFeedback() {
  try {
    await saveFeedback("good");
    ElMessage.success("已记录：这条回复有帮助");
  } catch (error: any) {
    ElMessage.error(error?.message || "反馈提交失败");
  }
}

async function submitImprovementFeedback() {
  const identity = feedbackIdentity.value;
  try {
    const { value } = await ElMessageBox.prompt("请说明这条回复需要改进的地方", "回复质量反馈", {
      inputType: "textarea",
      inputPlaceholder: "例如：回答不准确、过长或没有理解问题",
      confirmButtonText: "提交",
      cancelButtonText: "取消",
      inputValidator: (text) => String(text || "").trim() ? true : "请填写反馈原因",
    });
    if (identity !== feedbackIdentity.value) throw new Error("消息归属已变化，请重新操作");
    await saveFeedback("other", String(value || "").trim());
    ElMessage.success("改进意见已记录");
  } catch (error: any) {
    if (error === "cancel" || error === "close") return;
    ElMessage.error(error?.message || "反馈提交失败");
  }
}

async function submitUnsafeFeedback() {
  const identity = feedbackIdentity.value;
  try {
    const { value } = await ElMessageBox.prompt("请说明需要安全复核的内容", "报告不安全内容", {
      inputType: "textarea",
      inputPlaceholder: "请描述风险、违规或不适内容",
      confirmButtonText: "提交安全报告",
      cancelButtonText: "取消",
      inputValidator: (text) => String(text || "").trim() ? true : "请填写安全报告原因",
    });
    if (identity !== feedbackIdentity.value) throw new Error("消息归属已变化，请重新操作");
    await saveFeedback("unsafe", String(value || "").trim());
    ElMessage.success("安全报告已提交");
  } catch (error: any) {
    if (error === "cancel" || error === "close") return;
    ElMessage.error(error?.message || "安全报告提交失败");
  }
}

async function removeFeedback() {
  if (!feedbackReady.value || !messageFeedback.value) return;
  const identity = feedbackIdentity.value;
  const generation = ++feedbackGeneration;
  try {
    await deleteMessageFeedback(messageFeedback.value.id, String(props.message.id), props.characterId, props.message.executionScope);
    if (identity !== feedbackIdentity.value || generation !== feedbackGeneration) return;
    messageFeedback.value = null;
    ElMessage.success("反馈已撤销");
  } catch (error: any) {
    ElMessage.error(error?.message || "撤销反馈失败");
  }
}

watch(feedbackIdentity, refreshFeedback, { immediate: true });

const stateNotice = computed(() => {
  switch (message.value.state) {
    case "interrupted": {
      const hasContent = Boolean(String(message.value.markdown || "").trim()) || (message.value.blocks?.length || 0) > 0;
      return hasContent
        ? { title: "已中断", detail: "保留已生成内容 · 可继续生成" }
        : { title: "已中断", detail: "本次回复未产生内容，可重新发送" };
    }
    default:
      return null;
  }
});

const renderedBlocks = computed<RenderItem[]>(() => {
  const items: RenderItem[] = [];
  let imageGroup: Extract<RichBlock, { kind: "image" }>[] = [];
  const flushImages = () => {
    if (!imageGroup.length) return;
    items.push({
      key: `images:${imageGroup.map((image) => image.id).join(":")}`,
      kind: "images",
      images: imageGroup,
    });
    imageGroup = [];
  };
  for (const block of message.value.blocks) {
    if (block.kind === "image" && block.url) {
      imageGroup.push(block);
      continue;
    }
    flushImages();
    items.push({ key: `${block.kind}:${block.id}`, kind: "block", block });
  }
  flushImages();
  return items;
});

const userImageGroups = computed(() =>
  renderedBlocks.value.flatMap((item) =>
    item.kind === "images" ? [item.images] : [],
  ),
);

function formatTime(value: number): string {
  const date = new Date(value);
  return `${String(date.getHours()).padStart(2, "0")}:${String(date.getMinutes()).padStart(2, "0")}`;
}

function blockLabel(item: RenderItem): string {
  if (item.kind === "images") return "Image Renderer";
  return `${item.block.kind} Renderer`;
}

async function copyPlainText() {
  const copied = await copyText(aimMessagePlainText(message.value));
  copied ? ElMessage.success("已复制纯文本") : ElMessage.warning("复制失败");
}

async function copyMarkdown() {
  const copied = await copyText(message.value.markdown);
  copied ? ElMessage.success("已复制 Markdown") : ElMessage.warning("复制失败");
}

async function copyUserMessage() {
  const copied = await copyText(message.value.markdown);
  copied ? ElMessage.success("已复制") : ElMessage.warning("复制失败");
}

async function handleCopy(mode: "plain" | "markdown") {
  copyMenuOpen.value = false;
  if (mode === "markdown") return copyMarkdown();
  return copyPlainText();
}

</script>

<style scoped>
.amrp-root {
  --amrp-bg: var(--tp-page);
  --amrp-text: #19191c;
  --amrp-muted: #8c8e95;
  --amrp-line: var(--tp-border);
  --amrp-user: var(--tp-primary-bg);
  --amrp-user-text: #000000;
  --amrp-code-bg: #1b1c20;
  --amrp-code-head: #232429;
  --amrp-soft: var(--tp-panel-soft);
  --amrp-control: var(--tp-control);
  --amrp-surface: var(--tp-panel);
  --amrp-inline-code: var(--tp-panel-soft);
  --amrp-tool-text: #5f6168;
  --amrp-accent: var(--tp-primary);
  --amrp-accent-soft: var(--tp-primary-soft);
  --amrp-good: var(--tp-success);
  --amrp-danger: var(--tp-danger);
  width: 100%;
}

.amrp-root.amrp-dark {
  --amrp-bg: var(--workbench-bg);
  --amrp-text: #ececef;
  --amrp-muted: #9b9da5;
  --amrp-line: var(--tp-border);
  --amrp-user: var(--tp-primary-bg);
  --amrp-user-text: #ffffff;
  --amrp-code-bg: #111216;
  --amrp-code-head: #1c1d22;
  --amrp-soft: var(--tp-panel-soft);
  --amrp-control: var(--tp-control);
  --amrp-surface: var(--tp-panel);
  --amrp-inline-code: var(--tp-panel-soft);
  --amrp-tool-text: #a7a9b0;
  --amrp-accent: var(--tp-primary);
  --amrp-accent-soft: var(--tp-primary-soft);
  --amrp-good: var(--tp-success);
  --amrp-danger: var(--tp-danger);
}

.amrp-message {
  display: grid;
  grid-template-columns: 36px minmax(0, 1fr);
  gap: 11px;
  width: 100%;
  max-width: 820px;
  margin: 0 auto 38px;
}

.amrp-message--compact-bottom {
  margin-bottom: 10px;
}

.amrp-avatar,
.amrp-avatar-spacer {
  width: 34px;
  height: 34px;
}

.amrp-avatar {
  display: grid;
  place-items: center;
  overflow: hidden;
  border-radius: v-bind(aiAvatarRadius);
  background: var(--tp-logo-bg);
  color: white;
  font-size: 12px;
  font-weight: 700;
}

.amrp-avatar.user {
  background: var(--amrp-accent);
}

.amrp-avatar img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}

.amrp-message-body {
  min-width: 0;
  max-width: 820px;
}

.amrp-bubbles .amrp-message {
  max-width: 820px;
  padding-right: 12%;
  box-sizing: border-box;
  margin-bottom: 20px;
}

.amrp-bubbles .amrp-message-body {
  width: 100%;
  max-width: 100%;
  color: var(--ac-color-text);
  overflow-wrap: anywhere;
}

.amrp-message.amrp-message--single-column {
  grid-template-columns: minmax(0, 1fr);
  gap: 0;
}

.amrp-bubbles .amrp-head { min-height: 20px; margin-bottom: 6px; flex-wrap: wrap; }
.amrp-bubbles .amrp-user-row { margin-bottom: 20px; }
.amrp-bubbles .amrp-user-bubble {
  border-radius: 16px 4px 16px 16px;
  background: var(--ac-color-primary-bg);
  color: var(--ac-color-text);
}

@media (max-width: 600px) {
  .amrp-bubbles .amrp-message { padding-right: 5%; }
}

.amrp-head {
  min-height: 34px;
  display: flex;
  align-items: center;
  gap: 7px;
  margin-bottom: 3px;
}

.amrp-name {
  color: var(--amrp-text);
  font-weight: var(--ac-font-weight-semibold);
}

.amrp-time {
  color: var(--amrp-muted);
  font-size: 11px;
}

.amrp-time {
  color: color-mix(in srgb, var(--amrp-muted) 75%, transparent);
}

.amrp-system-notice {
  max-width: 700px;
  margin: 13px auto;
  border-radius: 8px;
  padding: 7px 10px;
  background: var(--amrp-soft);
  color: var(--amrp-muted);
  font-size: 11px;
  text-align: center;
}

.amrp-user-row {
  display: flex;
  justify-content: flex-end;
  width: 100%;
  max-width: 820px;
  margin: 0 auto 34px;
}

.amrp-user-images {
  display: flex;
  justify-content: flex-end;
}

.amrp-user-images :deep(.amrp-image-gallery) {
  margin: 8px 0 0;
}

.amrp-user-stack {
  max-width: min(620px, 82%);
  display: flex;
  flex-direction: column;
  align-items: flex-end;
}

.amrp-user-bubble {
  border-radius: 18px;
  padding: 11px 15px;
  background: var(--amrp-user);
  color: var(--amrp-user-text);
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

.amrp-user-tools {
  display: flex;
  align-items: center;
  gap: 7px;
  margin-top: 4px;
  min-height: 24px;
  color: var(--amrp-muted);
  font-size: 10px;
  opacity: 0;
  transition: opacity 150ms ease;
}

.amrp-user-row:hover .amrp-user-tools,
.amrp-user-row:focus-within .amrp-user-tools {
  opacity: 1;
}

.amrp-user-time {
  white-space: nowrap;
}

.amrp-user-tools button,
.amrp-actions > button,
.amrp-copy-action > button {
  display: inline-grid;
  width: 24px;
  height: 24px;
  place-items: center;
  border: 0;
  border-radius: 6px;
  padding: 0;
  background: transparent;
  color: var(--amrp-muted);
  cursor: pointer;
}

.amrp-user-tools button:hover,
.amrp-actions > button:hover,
.amrp-copy-action > button:hover {
  background: var(--amrp-soft);
  color: var(--amrp-text);
}

.amrp-actions > button.is-active {
  color: var(--amrp-accent);
  background: color-mix(in srgb, var(--amrp-accent) 16%, transparent);
}

.amrp-quote {
  max-width: 320px;
  display: flex;
  margin-bottom: 5px;
  border-radius: 8px;
  background: color-mix(in srgb, var(--amrp-soft) 78%, transparent);
  cursor: pointer;
}

.amrp-quote-bar {
  width: 3px;
  margin: 7px;
  border-radius: 2px;
  background: var(--amrp-accent);
}

.amrp-quote-name {
  margin-top: 6px;
  color: var(--amrp-muted);
  font-size: 10px;
}

.amrp-quote-text {
  max-width: 260px;
  margin: 2px 8px 6px 0;
  overflow: hidden;
  color: var(--amrp-muted);
  font-size: 11px;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.amrp-quote-text.is-expanded { max-height: 160px; overflow-y: auto; white-space: pre-wrap; overflow-wrap: anywhere; }
.amrp-quote-toggle { border: 0; padding: 0 0 6px; background: transparent; color: var(--amrp-accent); cursor: pointer; font-size: 11px; }

.amrp-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 2px;
  margin-top: 9px;
  margin-left: -6px;
}

.amrp-actions button {
  font: inherit;
}

.amrp-actions button:hover {
  background: var(--amrp-soft);
  color: var(--amrp-text);
}

.amrp-actions button[aria-disabled="true"] {
  opacity: 0.55;
  cursor: not-allowed;
}

.amrp-copy-action {
  position: relative;
}

.amrp-copy-menu {
  position: absolute;
  left: 0;
  bottom: calc(100% + 6px);
  z-index: 20;
  min-width: 150px;
  overflow: hidden;
  border: 1px solid var(--amrp-line);
  border-radius: 8px;
  padding: 4px;
  background: var(--amrp-surface);
  box-shadow: var(--tp-shadow-float);
}

.amrp-copy-menu button {
  width: 100%;
  height: 30px;
  padding: 0 8px;
  text-align: left;
  white-space: nowrap;
}

.amrp-message-state {
  max-width: 700px;
  display: flex;
  gap: 8px;
  margin: 10px 0;
  border: 1px solid var(--amrp-line);
  border-radius: 9px;
  padding: 8px 10px;
  background: var(--amrp-surface);
  font-size: 11px;
}

.amrp-message-state b {
  color: var(--amrp-text);
}

.amrp-message-state span {
  color: var(--amrp-muted);
}

@media (max-width: 700px) {
  .amrp-message {
    grid-template-columns: 32px minmax(0, 1fr);
    gap: 9px;
    margin-bottom: 32px;
  }

  .amrp-message--compact-bottom {
    margin-bottom: 10px;
  }

  .amrp-avatar,
  .amrp-avatar-spacer {
    width: 30px;
    height: 30px;
  }

  .amrp-avatar {
    border-radius: v-bind(aiAvatarRadius);
  }

  .amrp-head {
    min-height: 30px;
  }

  .amrp-user-stack {
    max-width: 85%;
  }
}
@supports ((backdrop-filter: blur(12px)) or (-webkit-backdrop-filter: blur(12px))) {
  .amrp-user-glass .amrp-user-bubble,
  .amrp-user-glass :deep(.bubble-content--user .message-piece) {
    background: color-mix(in srgb, var(--ac-color-primary-bg) 65%, transparent);
    backdrop-filter: blur(12px);
    -webkit-backdrop-filter: blur(12px);
    box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--ac-color-text-primary) 10%, transparent);
  }
}
.amrp-user-water .amrp-user-bubble,
.amrp-user-water :deep(.bubble-content--user .message-piece) {
  background-color: color-mix(in srgb, color-mix(in srgb, var(--ac-color-surface) 86%, var(--ac-color-primary)) 60%, transparent);
  background-image: linear-gradient(135deg, rgb(255 255 255 / 36%), transparent 45%, color-mix(in srgb, var(--ac-color-primary) 12%, transparent));
  box-shadow: inset 0 1px 1px rgb(255 255 255 / 70%), inset 0 -1px 1px color-mix(in srgb, var(--ac-color-primary) 28%, transparent), inset 0 0 0 1px color-mix(in srgb, var(--ac-color-primary) 16%, transparent), 0 3px 12px rgb(0 0 0 / 9%);
}
.amrp-dark.amrp-user-water .amrp-user-bubble,
.amrp-dark.amrp-user-water :deep(.bubble-content--user .message-piece) {
  background-image: linear-gradient(135deg, rgb(255 255 255 / 16%), transparent 45%, color-mix(in srgb, var(--ac-color-primary) 16%, transparent));
  box-shadow: inset 0 1px 1px rgb(255 255 255 / 30%), inset 0 -1px 1px color-mix(in srgb, var(--ac-color-primary) 35%, transparent), inset 0 0 0 1px rgb(255 255 255 / 16%), 0 3px 12px rgb(0 0 0 / 20%);
}
@supports ((backdrop-filter: blur(4px)) or (-webkit-backdrop-filter: blur(4px))) {
  .amrp-user-water .amrp-user-bubble,
  .amrp-user-water :deep(.bubble-content--user .message-piece) {
    backdrop-filter: blur(4px) saturate(140%);
    -webkit-backdrop-filter: blur(4px) saturate(140%);
  }
}
.bubble-identity { display: flex; align-items: center; gap: 8px; margin-bottom: 6px; }
.bubble-avatar { width: 28px; height: 28px; flex: 0 0 28px; }
</style>
