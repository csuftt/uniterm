<template>
  <span class="searchable-text"><template v-for="(part, i) in parts" :key="i"><mark
        v-if="part.hit"
        class="search-hit"
        :class="{ 'is-active': part.index === activeIndex }"
        :data-match-index="part.index"
      >{{ part.text }}</mark><span v-else>{{ part.text }}</span></template></span>
</template>

<script setup lang="ts">
import { computed } from 'vue'

const props = defineProps<{
  text: string
  query?: string
  startIndex?: number
  activeIndex?: number
}>()

interface Part {
  text: string
  hit: boolean
  index?: number
}

const parts = computed<Part[]>(() => {
  const text = props.text ?? ''
  const query = (props.query ?? '').trim()
  if (!query) return [{ text, hit: false }]
  const lower = text.toLowerCase()
  const needle = query.toLowerCase()
  if (!needle) return [{ text, hit: false }]
  const out: Part[] = []
  const start = props.startIndex ?? 0
  let pos = 0
  let matchNo = 0
  while (pos <= lower.length) {
    const idx = lower.indexOf(needle, pos)
    if (idx === -1) {
      if (pos < text.length) out.push({ text: text.slice(pos), hit: false })
      break
    }
    if (idx > pos) out.push({ text: text.slice(pos, idx), hit: false })
    out.push({ text: text.slice(idx, idx + needle.length), hit: true, index: start + matchNo })
    matchNo++
    pos = idx + needle.length
  }
  return out.length ? out : [{ text, hit: false }]
})
</script>

<style scoped>
.searchable-text {
  white-space: inherit;
  overflow-wrap: inherit;
  word-break: inherit;
}

.search-hit {
  background: color-mix(in srgb, var(--warning) 32%, transparent);
  color: inherit;
  border-radius: 2px;
  padding: 0;
}

.search-hit.is-active {
  background: var(--warning);
  color: var(--bg-base);
}
</style>
