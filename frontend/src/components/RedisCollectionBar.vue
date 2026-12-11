<script setup lang="ts">
// Toolbar above the hash / list / set / zset editors: the in-collection
// search (run on Enter, cleared on the clear button), how much of the
// collection is loaded, and "load more" for the rest.
import { useI18n } from '../i18n'

defineProps<{ total: number; loaded: number; done: boolean; loading: boolean; pattern: string }>()
const emit = defineEmits<{ 'update:pattern': [value: string]; search: []; 'load-more': [] }>()
const { t } = useI18n()
</script>

<template>
  <div class="col-bar">
    <el-input
      :model-value="pattern"
      size="small"
      clearable
      :placeholder="t('redis.colSearchPlaceholder')"
      style="width: 14rem"
      @update:model-value="(v: string) => emit('update:pattern', v)"
      @keyup.enter="emit('search')"
      @clear="emit('search')"
    />
    <span class="col-count">{{ t('redis.colCount', { loaded, total }) }}</span>
    <el-button v-if="!done" size="small" :loading="loading" @click="emit('load-more')">{{ t('redis.colLoadMore') }}</el-button>
  </div>
</template>

<style scoped>
.col-bar {
  display: flex;
  align-items: center;
  gap: 0.6rem;
  margin-bottom: 0.35rem;
}
.col-count {
  font-family: var(--font-ui);
  font-size: 0.72rem;
  color: var(--text-muted);
  white-space: nowrap;
}
</style>
