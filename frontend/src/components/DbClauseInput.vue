<script setup lang="ts">
// One clause input of the table-data tab (WHERE / ORDER BY) with a
// DataGrip-style suggestion popup: as the user types, the table's columns
// (and a few clause keywords) filter by the current word; ↑/↓ move, Enter or
// Tab accept, Esc closes, clicking accepts too. The value stays a plain
// string — the backend splices it into the browse statement verbatim.
import { nextTick, ref } from 'vue'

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
const open = ref(false)
const activeIdx = ref(0)

interface Suggestion { name: string; detail?: string }
const suggestions = ref<Suggestion[]>([])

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
  })
}

function onKeydown(e: KeyboardEvent) {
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
    <div class="clause-input-wrap">
      <input
        ref="inputEl"
        class="clause-input"
        :value="modelValue"
        :placeholder="placeholder"
        spellcheck="false"
        autocomplete="off"
        @input="onInput"
        @keydown="onKeydown"
        @blur="onBlur"
      />
      <ul v-if="open" class="clause-suggest">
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
}
.clause-input {
  width: 100%;
  padding: 0.3rem 0.45rem;
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-sm);
  background: var(--bg-base);
  color: var(--text-primary);
  font-family: var(--font-mono, monospace);
  font-size: 0.8rem;
}
.clause-input:focus {
  outline: none;
  border-color: var(--accent);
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