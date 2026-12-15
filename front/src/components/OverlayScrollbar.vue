<template>
  <div
    v-if="scrollable"
    class="overlay-scrollbar"
    :class="{ 'is-visible': visible || dragging || hovered, 'is-dragging': dragging }"
    aria-hidden="true"
  >
    <div
      class="overlay-scrollbar-thumb"
      :style="{ height: `${thumbHeight}px`, transform: `translateY(${thumbTop}px)` }"
      @mouseenter="handleMouseEnter"
      @mouseleave="handleMouseLeave"
      @pointerdown="handlePointerDown"
    />
  </div>
</template>

<script setup lang="ts">
import { onUnmounted, ref, watch } from "vue";

const props = defineProps<{
  target?: HTMLElement | null;
}>();

const scrollable = ref(false);
const visible = ref(false);
const dragging = ref(false);
const hovered = ref(false);
const thumbTop = ref(0);
const thumbHeight = ref(0);

let hideTimer: number | null = null;
let rafId: number | null = null;
let resizeObserver: ResizeObserver | null = null;
let mutationObserver: MutationObserver | null = null;
let observedTarget: HTMLElement | null = null;
let dragStartY = 0;
let dragStartScrollTop = 0;

function clearHideTimer() {
  if (hideTimer !== null) {
    window.clearTimeout(hideTimer);
    hideTimer = null;
  }
}

function scheduleHide() {
  clearHideTimer();
  if (dragging.value || hovered.value) return;
  hideTimer = window.setTimeout(() => {
    visible.value = false;
    hideTimer = null;
  }, 900);
}

function syncMetrics() {
  const el = props.target;
  if (!el) {
    scrollable.value = false;
    visible.value = false;
    return;
  }
  const { scrollTop, scrollHeight, clientHeight } = el;
  const maxScroll = scrollHeight - clientHeight;
  if (maxScroll <= 1 || clientHeight <= 0) {
    scrollable.value = false;
    visible.value = false;
    return;
  }
  scrollable.value = true;
  const trackHeight = Math.max(clientHeight - 4, 0);
  const minThumb = Math.min(28, trackHeight);
  const nextHeight = Math.max(minThumb, Math.round((clientHeight / scrollHeight) * trackHeight));
  const maxThumbTop = Math.max(trackHeight - nextHeight, 0);
  const ratio = Math.min(Math.max(scrollTop / maxScroll, 0), 1);
  thumbHeight.value = nextHeight;
  thumbTop.value = 2 + Math.round(ratio * maxThumbTop);
}

function requestMetricsSync() {
  if (rafId !== null) return;
  rafId = window.requestAnimationFrame(() => {
    rafId = null;
    syncMetrics();
  });
}

function handleScroll() {
  syncMetrics();
  if (!scrollable.value) return;
  visible.value = true;
  scheduleHide();
}

function handleMouseEnter() {
  hovered.value = true;
  clearHideTimer();
}

function handleMouseLeave() {
  hovered.value = false;
  if (visible.value) scheduleHide();
}

function handlePointerMove(event: PointerEvent) {
  if (!dragging.value) return;
  const el = props.target;
  if (!el) return;
  const trackHeight = Math.max(el.clientHeight - 4, 0);
  const maxThumbTop = Math.max(trackHeight - thumbHeight.value, 1);
  const maxScroll = Math.max(el.scrollHeight - el.clientHeight, 0);
  const deltaY = event.clientY - dragStartY;
  el.scrollTop = dragStartScrollTop + (deltaY / maxThumbTop) * maxScroll;
}

function stopDragging() {
  if (!dragging.value) return;
  dragging.value = false;
  window.removeEventListener("pointermove", handlePointerMove);
  window.removeEventListener("pointerup", stopDragging);
  window.removeEventListener("pointercancel", stopDragging);
  scheduleHide();
}

function handlePointerDown(event: PointerEvent) {
  const el = props.target;
  if (!el || !scrollable.value) return;
  event.preventDefault();
  event.stopPropagation();
  dragging.value = true;
  visible.value = true;
  clearHideTimer();
  dragStartY = event.clientY;
  dragStartScrollTop = el.scrollTop;
  window.addEventListener("pointermove", handlePointerMove);
  window.addEventListener("pointerup", stopDragging);
  window.addEventListener("pointercancel", stopDragging);
}

function detachTarget() {
  if (observedTarget) {
    observedTarget.removeEventListener("scroll", handleScroll);
    observedTarget = null;
  }
  resizeObserver?.disconnect();
  resizeObserver = null;
  mutationObserver?.disconnect();
  mutationObserver = null;
}

function attachTarget(el: HTMLElement | null | undefined) {
  detachTarget();
  if (!el) {
    scrollable.value = false;
    visible.value = false;
    return;
  }
  observedTarget = el;
  el.addEventListener("scroll", handleScroll, { passive: true });
  if (typeof ResizeObserver !== "undefined") {
    resizeObserver = new ResizeObserver(() => requestMetricsSync());
    resizeObserver.observe(el);
    for (const child of Array.from(el.children)) {
      resizeObserver.observe(child);
    }
  }
  if (typeof MutationObserver !== "undefined") {
    mutationObserver = new MutationObserver(() => {
      if (resizeObserver) {
        for (const child of Array.from(el.children)) {
          resizeObserver.observe(child);
        }
      }
      requestMetricsSync();
    });
    mutationObserver.observe(el, { childList: true });
  }
  syncMetrics();
}

watch(() => props.target, (el) => {
  attachTarget(el);
}, { immediate: true });

onUnmounted(() => {
  clearHideTimer();
  stopDragging();
  if (rafId !== null) {
    window.cancelAnimationFrame(rafId);
    rafId = null;
  }
  detachTarget();
});
</script>

<style scoped>
.overlay-scrollbar {
  position: absolute;
  top: 0;
  right: 2px;
  bottom: 0;
  width: 10px;
  pointer-events: none;
  z-index: 5;
  opacity: 0;
  transition: opacity 0.35s ease;
}

.overlay-scrollbar.is-visible {
  opacity: 1;
  transition: opacity 0.12s ease;
}

.overlay-scrollbar-thumb {
  position: absolute;
  top: 0;
  right: 0;
  width: 4px;
  border-radius: 999px;
  background: color-mix(in srgb, var(--ac-color-text-muted, var(--text-muted, #64748b)) 42%, transparent);
  pointer-events: auto;
  touch-action: none;
  user-select: none;
  transition: width 0.15s ease, background-color 0.15s ease;
}

.overlay-scrollbar:hover .overlay-scrollbar-thumb,
.overlay-scrollbar.is-dragging .overlay-scrollbar-thumb {
  width: 6px;
  background: color-mix(in srgb, var(--ac-color-text-muted, var(--text-muted, #64748b)) 68%, transparent);
}

@media (hover: none) {
  .overlay-scrollbar-thumb {
    pointer-events: none;
  }
}
</style>
