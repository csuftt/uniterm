<script setup lang="ts">
// Slow query log (SLOWLOG GET): what ran long on the server. SLOWLOG is
// node-local, so cluster mode tags every row with the master that logged it.
import { ref, computed, onMounted } from 'vue'
import { RefreshCw } from '@lucide/vue'
import { RedisSlowLogGet } from '../../bindings/github.com/ys-ll/uniterm/app'
import { useI18n } from '../i18n'
import { msg } from '../services/message'

interface SlowLogEntry {
  node?: string
  id: number
  timestamp: number
  execUs: number
  command: string[]
  client: string
  name: string
}
interface Row extends SlowLogEntry {
  msText: string
  cmdText: string
  slow: boolean
}

const props = defineProps<{ sessionId: string }>()
const { t } = useI18n()

const entries = ref<SlowLogEntry[]>([])
const loading = ref(false)

const isCluster = computed(() => entries.value.some(e => !!e.node))
const rows = computed<Row[]>(() => entries.value.map(e => ({
  ...e,
  msText: (e.execUs / 1000).toFixed(e.execUs < 10000 ? 2 : 0),
  cmdText: (e.command || []).join(' '),
  slow: e.execUs >= 100000,
})))

const formatTime = (_row: unknown, _col: unknown, val: number) => (val ? new Date(val * 1000).toLocaleString() : '')

async function load() {
  loading.value = true
  try {
    entries.value = (await RedisSlowLogGet(props.sessionId, 256)) || []
  } catch (e: any) {
    msg.error(`${e?.message || e}`)
  } finally {
    loading.value = false
  }
}
onMounted(load)
</script>

<template>
  <div class="redis-slowlog">
    <div class="slowlog-toolbar">
      <span class="slowlog-title">{{ t('redis.slowLog') }}</span>
      <span class="slowlog-count">{{ t('redis.slowLogCount', { n: rows.length }) }}</span>
      <span style="flex: 1" />
      <button class="btn btn-ghost btn-icon btn-sm" :title="t('common.refresh')" :disabled="loading" @click="load">
        <RefreshCw :size="'0.875rem'" />
      </button>
    </div>

    <div v-if="rows.length" class="slowlog-body">
      <el-table :data="rows" size="small" height="100%">
        <el-table-column v-if="isCluster" prop="node" :label="t('redis.infoNode')" min-width="150" />
        <el-table-column prop="timestamp" :label="t('redis.slowLogTime')" :formatter="formatTime" sortable min-width="165" />
        <el-table-column :label="t('redis.slowLogDuration')" sortable width="125" :sort-method="(a: Row, b: Row) => a.execUs - b.execUs">
          <template #default="{ row }">
            <span :class="{ slow: row.slow }">{{ row.msText }} ms</span>
          </template>
        </el-table-column>
        <el-table-column :label="t('redis.slowLogCommand')" min-width="320">
          <template #default="{ row }">
            <code class="slowlog-cmd">{{ row.cmdText }}</code>
          </template>
        </el-table-column>
        <el-table-column prop="client" :label="t('redis.slowLogClient')" min-width="150" />
        <el-table-column prop="name" :label="t('redis.slowLogName')" min-width="120" />
      </el-table>
    </div>
    <div v-else-if="!loading" class="slowlog-empty">{{ t('redis.slowLogEmpty') }}</div>
  </div>
</template>

<style scoped>
.redis-slowlog {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  padding: 0.75rem;
  gap: 0.5rem;
}
.slowlog-toolbar {
  display: flex;
  align-items: center;
  gap: 0.5rem;
}
.slowlog-title {
  font-family: var(--font-ui);
  font-size: 0.9375rem;
  font-weight: 600;
  color: var(--text-primary);
}
.slowlog-count {
  font-family: var(--font-ui);
  font-size: 0.72rem;
  color: var(--text-secondary);
  background: var(--bg-surface);
  border-radius: var(--radius-sm);
  padding: 0.12rem 0.45rem;
}
.slowlog-body {
  flex: 1;
  min-height: 0;
}
.slowlog-cmd {
  font-family: var(--font-mono, monospace);
  font-size: 0.75rem;
  color: var(--text-primary);
  word-break: break-all;
  white-space: pre-wrap;
  user-select: text;
}
.slow {
  color: var(--error);
  font-family: var(--font-mono, monospace);
}
.slowlog-empty {
  padding: 0.75rem;
  color: var(--text-muted);
  font-family: var(--font-ui);
  font-size: 0.78rem;
  line-height: 1.5;
}
</style>
