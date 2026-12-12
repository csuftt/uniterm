<script setup lang="ts">
// Folder tools panel (ARDM-style): two modes sharing the same layout —
//  - delete: streams the keys matched by a folder pattern as "keys about to
//    be deleted"; nothing is removed until 全部删除 is pressed.
//  - memory: streams the folder's keys with their MEMORY USAGE size, sorted
//    by size, for a quick "what's eating memory here" view.
// Both stream progressively, show a live total chip, support pause and a
// client-side filter.
import { ref, computed, watch, onUnmounted } from 'vue'
import { Events } from '@wailsio/runtime'
import { ElMessageBox } from 'element-plus'
import { X } from '@lucide/vue'
import { RedisScanAllKeysStream, RedisMemoryScanStream, RedisStopScan, RedisDeleteKeys } from '../../bindings/github.com/ys-ll/uniterm/app'
import { useI18n } from '../i18n'
import { msg } from '../services/message'
import { formatByteSize } from '../utils/redisValue'

interface Row { name: string; size: number }

const props = defineProps<{
  sessionId: string
  mode: 'delete' | 'memory'
  pattern: string
  maxKeys: number
}>()
const emit = defineEmits<{ close: []; deleted: [n: number, names: string[]] }>()
const { t } = useI18n()

const rows = ref<Row[]>([])
const scanning = ref(true)
const deleting = ref(false)
const totalSize = ref(0)
const truncated = ref(false)
const filter = ref('')
let requestId = ''
let unsubBatch: (() => void) | null = null
let unsubDone: (() => void) | null = null

const displayRows = computed(() => {
  const f = filter.value.trim().toLowerCase()
  const list = f ? rows.value.filter(r => r.name.toLowerCase().includes(f)) : rows.value
  if (props.mode === 'memory') return [...list].sort((a, b) => b.size - a.size)
  return list
})
const totalText = computed(() => t('redis.toolsTotal', { n: rows.value.length }) + (props.mode === 'memory' ? ` · ${t('redis.toolsSize')}: ${formatByteSize(totalSize.value)}` : ''))

function start() {
  unsubBatch?.()
  unsubDone?.()
  rows.value = []
  totalSize.value = 0
  truncated.value = false
  scanning.value = true
  requestId = `${props.sessionId}#${props.mode}#${Date.now()}`

  if (props.mode === 'delete') {
    unsubBatch = Events.On('redis:scanBatch', (ev: any) => {
      const d = ev?.data
      if (!d || d.requestId !== requestId) return
      for (const n of d.names || []) rows.value.push({ name: n, size: -1 })
    })
    unsubDone = Events.On('redis:scanDone', (ev: any) => {
      const d = ev?.data
      if (!d || d.requestId !== requestId) return
      scanning.value = false
      truncated.value = !!d.truncated
      if (d.err) msg.error(`Scan failed: ${d.err}`)
    })
    void RedisScanAllKeysStream(props.sessionId, props.pattern, props.maxKeys, requestId)
  } else {
    unsubBatch = Events.On('redis:memBatch', (ev: any) => {
      const d = ev?.data
      if (!d || d.requestId !== requestId) return
      for (const r of d.rows || []) {
        rows.value.push({ name: r.name, size: r.size })
        totalSize.value += r.size
      }
    })
    unsubDone = Events.On('redis:memDone', (ev: any) => {
      const d = ev?.data
      if (!d || d.requestId !== requestId) return
      scanning.value = false
      truncated.value = !!d.truncated
      if (d.err) msg.error(`Scan failed: ${d.err}`)
    })
    void RedisMemoryScanStream(props.sessionId, props.pattern, props.maxKeys, requestId)
  }
}

function stop() {
  RedisStopScan(props.sessionId).catch(() => {})
}

async function deleteAll() {
  if (rows.value.length === 0 || deleting.value) return
  if (scanning.value) {
    // Stop the walk first so the list stops growing mid-delete.
    await RedisStopScan(props.sessionId).catch(() => {})
  }
  try {
    await ElMessageBox.confirm(t('redis.toolsDeleteConfirm', { n: rows.value.length }), t('redis.toolsAllDelete'), {
      confirmButtonText: t('common.delete'),
      cancelButtonText: t('common.cancel'),
      type: 'warning',
    })
  } catch (_) { return }
  deleting.value = true
  try {
    const names = rows.value.map(r => r.name)
    const deleted = await RedisDeleteKeys(props.sessionId, names)
    msg.success(t('redis.ctxDeleteFolderDone', { n: Number(deleted) }))
    rows.value = rows.value.filter(r => !names.includes(r.name))
    totalSize.value = rows.value.reduce((a, r) => a + (r.size > 0 ? r.size : 0), 0)
    // The names go with the event so the tabs showing them can be closed.
    emit('deleted', Number(deleted), names)
  } catch (e: any) {
    msg.error(`Delete failed: ${e?.message || e}`)
  } finally {
    deleting.value = false
  }
}

watch(() => [props.sessionId, props.pattern, props.mode], () => start(), { immediate: true })
onUnmounted(() => {
  unsubBatch?.()
  unsubDone?.()
})
</script>

<template>
  <div class="redis-folder-tools">
    <div class="tools-head">
      <span class="tools-title" :class="{ danger: mode === 'delete' }">
        {{ mode === 'delete' ? t('redis.toolsDeleteTitle') : t('redis.toolsMemoryTitle') }}
      </span>
      <span class="tools-status">
        <span v-if="scanning" class="tools-badge">{{ t('redis.toolsScanning') }}</span>
        <span class="tools-badge">{{ totalText }}</span>
        <span v-if="truncated" class="tools-badge">{{ t('redis.scanTruncated', { n: maxKeys }) }}</span>
      </span>
      <span style="flex: 1" />
      <button v-if="scanning" class="btn btn-ghost btn-sm" @click="stop">{{ t('redis.toolsPause') }}</button>
      <button
        v-if="mode === 'delete'"
        class="btn btn-danger btn-sm"
        :disabled="rows.length === 0 || deleting"
        @click="deleteAll"
      >
        {{ t('redis.toolsAllDelete') }}
      </button>
      <button class="btn btn-ghost btn-icon btn-sm" :title="t('common.close')" @click="emit('close')"><X :size="'0.875rem'" /></button>
    </div>

    <div class="tools-filter">
      <el-input v-model="filter" size="small" :placeholder="t('common.search')" clearable style="width: 16rem" />
    </div>

    <div class="tools-list">
      <div v-for="(r, i) in displayRows" :key="r.name" class="tools-row">
        <span class="tools-idx">{{ i + 1 }}.</span>
        <span class="tools-name" :title="r.name">{{ r.name }}</span>
        <span v-if="mode === 'memory'" class="tools-size">{{ formatByteSize(r.size) }}</span>
      </div>
      <div v-if="displayRows.length === 0 && !scanning" class="tools-empty">{{ t('redis.noKeys') }}</div>
    </div>
  </div>
</template>

<style scoped>
.redis-folder-tools {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  padding: 0.75rem;
  gap: 0.5rem;
  overflow: hidden;
}
.tools-head {
  display: flex;
  align-items: center;
  gap: 0.6rem;
}
.tools-title {
  font-family: var(--font-ui);
  font-size: 0.9375rem;
  font-weight: 600;
  color: var(--text-primary);
  white-space: nowrap;
}
.tools-title.danger { color: var(--error); }
.tools-status {
  display: flex;
  align-items: center;
  gap: 0.35rem;
  min-width: 0;
}
.tools-badge {
  font-family: var(--font-ui);
  font-size: 0.72rem;
  color: var(--text-secondary);
  background: var(--bg-surface);
  border-radius: var(--radius-sm);
  padding: 0.12rem 0.45rem;
  white-space: nowrap;
}
.tools-filter {
  display: flex;
}
.tools-list {
  flex: 1;
  min-height: 0;
  overflow: auto;
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-sm);
  background: var(--bg-base);
  padding: 0.3rem 0;
}
.tools-row {
  display: flex;
  align-items: center;
  gap: 0.6rem;
  padding: 0.22rem 0.75rem;
  font-family: var(--font-mono, monospace);
  font-size: 0.78rem;
  color: var(--text-primary);
}
.tools-row:hover { background: var(--bg-hover); }
.tools-idx {
  color: var(--text-muted);
  min-width: 2.2rem;
  text-align: right;
  flex-shrink: 0;
}
.tools-name {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.tools-size {
  color: var(--text-secondary);
  flex-shrink: 0;
}
.tools-empty {
  padding: 0.75rem;
  color: var(--text-muted);
  font-family: var(--font-ui);
  font-size: 0.78rem;
}
</style>
