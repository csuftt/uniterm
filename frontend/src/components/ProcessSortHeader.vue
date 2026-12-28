<template>
  <span
    class="process-sort-header"
    :class="{ active: isActive }"
    role="button"
    tabindex="0"
    :aria-sort="isActive ? (sort?.order === 'desc' ? 'descending' : 'ascending') : 'none'"
    @click="emit('toggle', prop)"
    @keydown.enter.prevent="emit('toggle', prop)"
    @keydown.space.prevent="emit('toggle', prop)"
  >
    <span class="process-sort-label">{{ label }}</span>
    <span
      v-if="isActive"
      class="process-sort-arrow"
      :class="sort?.order === 'desc' ? 'is-desc' : 'is-asc'"
      aria-hidden="true"
    >{{ sort?.order === 'desc' ? '↓' : '↑' }}</span>
  </span>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { ProcessSortState } from '../utils/monitorProcesses'

const props = defineProps<{
  prop: string
  label: string
  sort: ProcessSortState | null
}>()

const emit = defineEmits<{
  (e: 'toggle', prop: string): void
}>()

const isActive = computed(() => props.sort?.prop === props.prop)
</script>

<style scoped>
.process-sort-header {
  display: inline-flex;
  align-items: center;
  gap: 0.25rem;
  max-width: 100%;
  cursor: pointer;
  user-select: none;
  color: var(--text-secondary);
  font-weight: 600;
  line-height: 1.2;
}

.process-sort-header:hover,
.process-sort-header:focus-visible {
  color: var(--text-primary);
}

.process-sort-header.active {
  color: var(--accent);
}

.process-sort-label {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.process-sort-arrow {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
  width: 0.75rem;
  height: 0.75rem;
  font-size: 0.75rem;
  line-height: 1;
  color: var(--accent);
}

.process-sort-arrow.is-desc,
.process-sort-arrow.is-asc {
  color: inherit;
}
</style>
