<template>
  <span
    ref="triggerRef"
    class="process-cmd-trigger"
    tabindex="0"
    :aria-label="text"
    @mouseenter="scheduleShow"
    @mouseleave="onMouseLeave"
    @focus="showTip"
    @blur="scheduleHide"
    @keydown.enter.prevent="emit('open-detail', row)"
    @keydown.esc="hideNow"
  >
    <span class="process-cmd-text">{{ text }}</span>
  </span>

  <Teleport to="body">
    <div
      v-if="visible"
      ref="tipRef"
      class="process-cmd-tip"
      role="tooltip"
      :style="tipStyle"
      @mouseenter="cancelHide"
      @mouseleave="scheduleHide"
      @keydown.esc="hideNow"
    >
      <div class="process-cmd-tip-body">{{ text }}</div>
      <div class="process-cmd-tip-actions">
        <button type="button" class="process-cmd-tip-btn" @click.stop="copyText">{{ t('common.copy') }}</button>
        <button type="button" class="process-cmd-tip-btn" @click.stop="openDetail">{{ t('monitor.viewDetail') }}</button>
      </div>
    </div>
  </Teleport>
</template>

<script setup lang="ts">
import { nextTick, onUnmounted, ref } from 'vue'
import { useI18n } from '../i18n'
import { msg } from '../services/message'

const props = defineProps<{
  text: string
  row?: any
}>()

const emit = defineEmits<{
  (e: 'open-detail', row: any): void
}>()

const { t } = useI18n()
const triggerRef = ref<HTMLElement | null>(null)
const tipRef = ref<HTMLElement | null>(null)
const visible = ref(false)
const tipStyle = ref<Record<string, string>>({})

const MARGIN = 8
const GAP = 6
const MAX_WIDTH = 672
const MAX_HEIGHT = 448
const SHOW_DELAY = 1000
let showTimer: ReturnType<typeof setTimeout> | null = null
let hideTimer: ReturnType<typeof setTimeout> | null = null
let anchorRect: DOMRect | null = null
let listenersBound = false

function cancelShow() {
  if (showTimer) {
    clearTimeout(showTimer)
    showTimer = null
  }
}

function cancelHide() {
  if (hideTimer) {
    clearTimeout(hideTimer)
    hideTimer = null
  }
}

function scheduleShow() {
  if (!props.text || visible.value) return
  cancelHide()
  cancelShow()
  showTimer = setTimeout(() => {
    showTimer = null
    void showTip()
  }, SHOW_DELAY)
}

function onMouseLeave() {
  cancelShow()
  scheduleHide()
}

function scheduleHide() {
  cancelHide()
  hideTimer = setTimeout(() => {
    hideTimer = null
    hideNow()
  }, 160)
}

function viewportSize() {
  const vw = window.innerWidth || document.documentElement?.clientWidth || 1024
  const vh = window.innerHeight || document.documentElement?.clientHeight || 768
  return { vw: Math.max(vw, 200), vh: Math.max(vh, 120) }
}

function positionTip() {
  if (!visible.value || !anchorRect) return
  const { vw, vh } = viewportSize()
  const maxWidth = Math.max(120, Math.min(MAX_WIDTH, vw - MARGIN * 2))
  const maxHeight = Math.max(80, Math.min(MAX_HEIGHT, vh - MARGIN * 2))
  let left = anchorRect.left
  if (left + maxWidth > vw - MARGIN) left = vw - MARGIN - maxWidth
  left = Math.max(MARGIN, left)

  const tipHeight = tipRef.value?.getBoundingClientRect().height || 0
  let top = anchorRect.bottom + GAP
  if (tipHeight > 0 && top + tipHeight > vh - MARGIN) {
    const above = anchorRect.top - GAP - tipHeight
    top = above >= MARGIN ? above : Math.max(MARGIN, vh - MARGIN - tipHeight)
  }
  top = Math.max(MARGIN, Math.min(top, vh - MARGIN))

  tipStyle.value = {
    left: `${left}px`,
    top: `${top}px`,
    width: `${maxWidth}px`,
    maxWidth: `${maxWidth}px`,
    maxHeight: `${maxHeight}px`,
  }
}

function bindGlobalListeners() {
  if (listenersBound) return
  listenersBound = true
  window.addEventListener('resize', positionTip)
  window.addEventListener('scroll', positionTip, true)
}

function unbindGlobalListeners() {
  if (!listenersBound) return
  listenersBound = false
  window.removeEventListener('resize', positionTip)
  window.removeEventListener('scroll', positionTip, true)
}

async function showTip() {
  if (!props.text) return
  cancelShow()
  cancelHide()
  const rect = triggerRef.value?.getBoundingClientRect?.() ?? null
  anchorRect = rect
  if (!visible.value) {
    visible.value = true
    bindGlobalListeners()
  }
  await nextTick()
  positionTip()
  // Tooltip height can change after wrapping/measuring; position once more.
  await nextTick()
  positionTip()
}

function hideNow() {
  cancelShow()
  cancelHide()
  visible.value = false
  anchorRect = null
  unbindGlobalListeners()
}

function openDetail() {
  emit('open-detail', props.row)
  hideNow()
}

async function copyText() {
  try {
    await navigator.clipboard.writeText(props.text)
    msg.success(t('common.copied'))
  } catch {
    msg.error(t('monitor.copyFailed'))
  }
}

onUnmounted(hideNow)
</script>

<style scoped>
.process-cmd-trigger {
  display: block;
  min-width: 0;
  max-width: 100%;
  cursor: pointer;
}

.process-cmd-trigger:focus-visible {
  outline: 1px solid var(--accent);
  outline-offset: 1px;
  border-radius: var(--radius-sm);
}

.process-cmd-text {
  display: block;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.process-cmd-tip {
  position: fixed;
  z-index: 4000;
  box-sizing: border-box;
  display: flex;
  flex-direction: column;
  gap: 0.375rem;
  padding: 0.5rem 0.625rem;
  border: 1px solid var(--border);
  border-radius: var(--radius-sm);
  background: var(--bg-elevated);
  color: var(--text-primary);
  box-shadow: 0 8px 24px rgba(0, 0, 0, 0.32);
  font-family: var(--font-mono);
  font-size: 0.75rem;
  line-height: 1.5;
  overflow: hidden;
}

.process-cmd-tip-body {
  flex: 1;
  min-height: 0;
  overflow: auto;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  word-break: break-word;
  user-select: text;
}

.process-cmd-tip-actions {
  display: flex;
  justify-content: flex-end;
  gap: 0.375rem;
  flex-shrink: 0;
}

.process-cmd-tip-btn {
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-sm);
  background: var(--bg-surface);
  color: var(--text-secondary);
  padding: 0.125rem 0.5rem;
  font: inherit;
  font-family: var(--font-ui);
  cursor: pointer;
}

.process-cmd-tip-btn:hover,
.process-cmd-tip-btn:focus-visible {
  color: var(--text-primary);
  border-color: var(--accent);
}
</style>
