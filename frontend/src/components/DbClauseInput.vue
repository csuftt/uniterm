<script setup lang="ts">
// One clause input of the table-data tab (WHERE / ORDER BY) with a
// DataGrip-style suggestion popup: as the user types, the table's columns
// (and a few clause keywords) filter by the current word; ↑/↓ move, Enter or
// Tab accept, Esc closes, clicking accepts too. The value stays a plain
// string — the backend splices it into the browse statement verbatim.
import { computed, nextTick, ref, watch } from 'vue'
import { X } from '@lucide/vue'
import { useI18n } from '../i18n'
import { highlightSql } from '../utils/sqlHighlight'

export interface ClauseColumn {
  name: string
  type?: string
}

const props = defineProps<{
  modelValue: string
  label: string
  columns: ClauseColumn[]
  keywords: string[]
  placeholder?: string
}>()

const emit = defineEmits<{
  'update:modelValue': [value: string]
  enter: []
}>()

const inputEl = ref<HTMLInputElement | null>(null)
const { t } = useI18n()
const highlightInnerEl = ref<HTMLElement | null>(null)
const open = ref(false)
const activeIdx = ref(0)
const highlighted = computed(() => highlightSql(props.modelValue || ''))

function syncScroll() {
  const el = inputEl.value
  const layer = highlightInnerEl.value
  if (!el || !layer) return
  layer.style.transform = `translateX(${-el.scrollLeft}px)`
}

watch(() => props.modelValue, () => { void nextTick(syncScroll) })

interface Suggestion { name: string; detail?: string }
const suggestions = ref<Suggestion[]>([])

// The popup is positioned under the caret: the visible text is painted by the
// highlight layer, so measure the text before the caret with a canvas, apply
// the input's horizontal scroll, then clamp inside the input so a long value
// can't push the popup off-screen.
const suggestEl = ref<HTMLElement | null>(null)
const suggestLeft = ref(0)
const measureCanvas = document.createElement('canvas')

function updateSuggestPosition() {
  const el = inputEl.value
  const wrap = el?.parentElement
  if (!el || !wrap) return
  const cs = getComputedStyle(el)
  const caret = el.selectionStart ?? el.value.length
  const ctx = measureCanvas.getContext('2d')
  let textWidth = 0
  if (ctx) {
    ctx.font = `${cs.fontStyle} ${cs.fontWeight} ${cs.fontSize} ${cs.fontFamily}`
    textWidth = ctx.measureText(el.value.slice(0, caret)).width
  }
  const padLeft = parseFloat(cs.paddingLeft) || 0
  const popupWidth = suggestEl.value?.offsetWidth ?? 0
  const maxX = Math.max(0, wrap.clientWidth - popupWidth)
  suggestLeft.value = Math.min(Math.max(0, padLeft + textWidth - el.scrollLeft), maxX)
}

const MAX_SUGGESTIONS = 60

// The word being completed: everything from the last non-word char to the
// caret. Quoted identifiers aren't suggested — the popup inserts bare names.
function currentWord(value: string, caret: number): { start: number; word: string } {
  const before = value.slice(0, caret)
  const m = /[A-Za-z_][\w$]*$/.exec(before)
  return { start: m ? caret - m[0].length : caret, word: m ? m[0] : '' }
}

function buildSuggestions(value: string, caret: number) {
  const prefix = currentWord(value, caret).word.toLowerCase()
  const out: Suggestion[] = []
  const seen = new Set<string>()
  for (const c of props.columns) {
    if (prefix && !c.name.toLowerCase().startsWith(prefix)) continue
    const key = c.name.toLowerCase()
    if (seen.has(key)) continue
    seen.add(key)
    out.push({ name: c.name, detail: c.type })
    if (out.length >= MAX_SUGGESTIONS) break
  }
  for (const k of props.keywords) {
    if (prefix && !k.toLowerCase().startsWith(prefix)) continue
    const key = k.toLowerCase()
    if (seen.has(key)) continue
    seen.add(key)
    out.push({ name: k })
    if (out.length >= MAX_SUGGESTIONS) break
  }
  suggestions.value = out
  if (activeIdx.value >= out.length) activeIdx.value = 0
}

function onInput(e: Event) {
  const el = e.target as HTMLInputElement
  emit('update:modelValue', el.value)
  void nextTick(syncScroll)
  const caret = el.selectionStart ?? el.value.length
  // Only an identifier being typed opens the popup: a trailing space,
  // operator or a number (`... = 1`, `... AND `) means the user is between
  // tokens, not completing one.
  const { word } = currentWord(el.value, caret)
  if (!word) {
    suggestions.value = []
    open.value = false
    return
  }
  buildSuggestions(el.value, caret)
  open.value = suggestions.value.length > 0
  activeIdx.value = 0
  if (open.value) void nextTick(updateSuggestPosition)
}

function accept(viaTab: boolean, item?: Suggestion) {
  const el = inputEl.value
  if (!el) return
  const target = item ?? suggestions.value[activeIdx.value]
  if (!target) return
  const value = props.modelValue
  const caret = el.selectionStart ?? value.length
  const { start, word } = currentWord(value, caret)
  // The word is already complete: the popup just closes. Enter runs the
  // query then (Tab must never run it — Tab only ever completes/indents).
  if (!item && word.toLowerCase() === target.name.toLowerCase()) {
    open.value = false
    if (!viaTab) emit('enter')
    return
  }
  const next = value.slice(0, start) + target.name + ' ' + value.slice(caret)
  const caretPos = start + target.name.length + 1
  emit('update:modelValue', next)
  open.value = false
  void nextTick(() => {
    el.value = next
    el.setSelectionRange(caretPos, caretPos)
    el.focus()
    syncScroll()
  })
}

// Tab without a popup inserts indentation at the caret instead of moving
// focus — the same behaviour the query console's editor has (Tab accepts a
// completion, otherwise indents; 2-space stops).
function insertIndent() {
  const el = inputEl.value
  if (!el) return
  const value = props.modelValue
  const start = el.selectionStart ?? value.length
  const end = el.selectionEnd ?? start
  const next = value.slice(0, start) + '  ' + value.slice(end)
  emit('update:modelValue', next)
  void nextTick(() => {
    el.value = next
    el.setSelectionRange(start + 2, start + 2)
    syncScroll()
  })
}

// Auto-pair single quotes for string values: typing ' inserts '' with the
// caret between them, wraps a non-empty selection, and steps over an already
// following quote instead of inserting a duplicate.
function handleSingleQuote(e: KeyboardEvent) {
  const el = inputEl.value
  if (!el) return false
  const value = el.value
  const start = el.selectionStart ?? value.length
  const end = el.selectionEnd ?? start
  if (start === end && value[start] === "'") {
    e.preventDefault()
    el.setSelectionRange(start + 1, start + 1)
    return true
  }
  e.preventDefault()
  const selected = value.slice(start, end)
  const next = value.slice(0, start) + "'" + selected + "'" + value.slice(end)
  emit('update:modelValue', next)
  open.value = false
  void nextTick(() => {
    el.value = next
    el.setSelectionRange(start + 1, start + 1 + selected.length)
    el.focus()
    syncScroll()
  })
  return true
}

function clearInput() {
  emit('update:modelValue', '')
  open.value = false
  suggestions.value = []
  void nextTick(() => {
    const el = inputEl.value
    if (!el) return
    el.value = ''
    el.focus()
    syncScroll()
  })
}

function onKeydown(e: KeyboardEvent) {
  if (e.key === "'" && !e.ctrlKey && !e.metaKey && !e.altKey && !e.isComposing) {
    if (handleSingleQuote(e)) return
  }
  if (open.value && suggestions.value.length) {
    if (e.key === 'ArrowDown') {
      e.preventDefault()
      activeIdx.value = (activeIdx.value + 1) % suggestions.value.length
      return
    }
    if (e.key === 'ArrowUp') {
      e.preventDefault()
      activeIdx.value = (activeIdx.value - 1 + suggestions.value.length) % suggestions.value.length
      return
    }
    if (e.key === 'Enter' || e.key === 'Tab') {
      e.preventDefault()
      accept(e.key === 'Tab')
      return
    }
    if (e.key === 'Escape') {
      e.preventDefault()
      open.value = false
      return
    }
  }
  if (e.key === 'Tab') {
    e.preventDefault()
    insertIndent()
    return
  }
  if (e.key === 'Enter') {
    e.preventDefault()
    emit('enter')
  }
}

function onBlur() {
  // Delay so a mousedown on a suggestion lands before the popup closes.
  setTimeout(() => { open.value = false }, 120)
}
</script>

<template>
  <div class="clause-row">
    <span class="clause-label">{{ label }}</span>
    <div class="clause-input-wrap" :class="{ 'has-clear': !!modelValue }">
      <div class="clause-highlight" aria-hidden="true">
        <span ref="highlightInnerEl" class="clause-highlight-inner" v-html="highlighted" />
      </div>
      <input
        ref="inputEl"
        class="clause-input"
        :value="modelValue"
        :placeholder="placeholder"
        spellcheck="false"
        autocomplete="off"
        @input="onInput"
        @keydown="onKeydown"
        @scroll="syncScroll"
        @blur="onBlur"
      />
      <button
        v-if="modelValue"
        class="inline-clear-btn clause-clear-btn"
        type="button"
        :title="t('common.clear')"
        @mousedown.prevent
        @click="clearInput"
      ><X :size="'0.75rem'" /></button>
      <ul v-if="open" ref="suggestEl" class="clause-suggest" :style="{ left: `${suggestLeft}px` }">
        <li
          v-for="(s, i) in suggestions"
          :key="s.name + i"
          class="clause-suggest-item"
          :class="{ active: i === activeIdx }"
          @mousedown.prevent="accept(false, s)"
          @mouseenter="activeIdx = i"
        >
          <span class="clause-suggest-name">{{ s.name }}</span>
          <span v-if="s.detail" class="clause-suggest-detail">{{ s.detail }}</span>
        </li>
      </ul>
    </div>
  </div>
</template>

<style scoped>
.clause-row {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  flex: 1;
  min-width: 0;
  position: relative;
}
.clause-label {
  flex: none;
  font-family: var(--font-mono, monospace);
  font-size: 0.75rem;
  font-weight: 600;
  color: var(--text-secondary);
  letter-spacing: 0.02em;
}
.clause-input-wrap {
  flex: 1;
  min-width: 0;
  position: relative;
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-sm);
  background: var(--bg-base);
}
.clause-input-wrap:focus-within {
  border-color: var(--accent);
}
.clause-input-wrap.has-clear .clause-highlight {
  padding-right: 1.75rem;
}
.clause-clear-btn {
  position: absolute;
  z-index: 2;
  top: 50%;
  right: 0.3rem;
  transform: translateY(-50%);
}
.clause-highlight {
  position: absolute;
  inset: 0;
  padding: 0 0.45rem;
  overflow: hidden;
  pointer-events: none;
  color: var(--text-primary);
  font-family: var(--font-mono, monospace);
  font-size: 0.8rem;
  line-height: 1.75rem;
  white-space: pre;
  box-sizing: border-box;
}
.clause-highlight-inner {
  display: inline-block;
  white-space: pre;
  will-change: transform;
}
.clause-highlight :deep(.sql-num) {
  color: #6897bb;
}
[data-theme="light"] .clause-highlight :deep(.sql-num) {
  color: #1750eb;
}
.clause-input {
  position: relative;
  z-index: 1;
  width: 100%;
  height: 1.75rem;
  box-sizing: border-box;
  padding: 0 0.45rem;
  border: none;
  border-radius: var(--radius-sm);
  background: transparent;
  color: transparent;
  caret-color: var(--text-primary);
  font-family: var(--font-mono, monospace);
  font-size: 0.8rem;
  line-height: 1.75rem;
}
.clause-input:focus {
  outline: none;
}
.clause-input-wrap.has-clear .clause-input {
  padding-right: 1.75rem;
}
.clause-input::placeholder {
  color: var(--text-muted);
}
.clause-input::selection {
  background: rgba(45, 99, 207, 0.35);
}
/* Fixed dark panel like the SQL completion popup — readable in both themes. */
.clause-suggest {
  position: absolute;
  z-index: 40;
  top: calc(100% + 2px);
  left: 0;
  min-width: 12rem;
  max-height: 14rem;
  overflow: auto;
  margin: 0;
  padding: 0.15rem 0;
  list-style: none;
  border: 1px solid #454545;
  border-radius: 4px;
  background: #1e1e1e;
  box-shadow: 0 4px 16px rgba(0, 0, 0, 0.35);
}
.clause-suggest-item {
  display: flex;
  align-items: center;
  gap: 0.75rem;
  padding: 0.18rem 0.5rem;
  font-family: var(--font-mono, monospace);
  font-size: 0.8rem;
  color: #d4d4d4;
  cursor: pointer;
  white-space: nowrap;
}
.clause-suggest-item.active {
  background: #2d63cf;
  color: #fff;
}
.clause-suggest-name {
  flex: 1;
  overflow: hidden;
  text-overflow: ellipsis;
}
.clause-suggest-detail {
  flex: none;
  color: #9a9a9a;
  font-family: var(--font-ui, sans-serif);
  font-size: 0.72rem;
}
.clause-suggest-item.active .clause-suggest-detail {
  color: rgba(255, 255, 255, 0.85);
}
</style>