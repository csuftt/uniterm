<script setup lang="ts">
// Server info dashboard for the Redis tab (Another-Redis-Desktop style):
// summary cards from the node's INFO, a per-node keyspace stats table for
// clusters, and the full key/value INFO list with a text filter.
import { ref, computed, watch, onUnmounted } from 'vue'
import { RefreshCw } from '@lucide/vue'
import { RedisServerInfo } from '../../bindings/github.com/ys-ll/uniterm/app'
import { useI18n } from '../i18n'
import { msg } from '../services/message'

interface RedisDBStat { db: string; keys: number; expires: number; avgTtl: number }
interface RedisNodeInfo { addr: string; info: Record<string, string>; dbs: RedisDBStat[] }

const props = defineProps<{ sessionId: string }>()
const { t } = useI18n()

const nodes = ref<RedisNodeInfo[]>([])
const loading = ref(false)
const autoRefresh = ref(false)
const infoFilter = ref('')
let timer: ReturnType<typeof setInterval> | null = null

async function load() {
  if (loading.value) return
  loading.value = true
  try {
    const result = await RedisServerInfo(props.sessionId)
    nodes.value = result || []
  } catch (e: any) {
    msg.error(`${e?.message || e}`)
  } finally {
    loading.value = false
  }
}

// The build fields are identical across cluster nodes; the status counters
// (clients / total connections / commands) are summed cluster-wide.
const summary = computed(() => nodes.value[0]?.info ?? {})
const summed = (key: string): string => {
  let total = 0
  for (const n of nodes.value) {
    const v = parseInt(n.info[key] ?? '0', 10)
    if (!Number.isNaN(v)) total += v
  }
  return String(total)
}
const first = (key: string): string => summary.value[key] ?? ''

const kvRows = computed(() => {
  const rows: { addr: string; db: string; keys: number; expires: number; avgTtl: number }[] = []
  for (const n of nodes.value) {
    for (const d of n.dbs) rows.push({ addr: n.addr, db: d.db, keys: d.keys, expires: d.expires, avgTtl: d.avgTtl })
  }
  return rows
})

const infoRows = computed(() => {
  const filter = infoFilter.value.trim().toLowerCase()
  const entries = Object.entries(summary.value)
  const rows = entries.map(([key, value]) => ({ key, value }))
  if (!filter) return rows
  return rows.filter(r => r.key.toLowerCase().includes(filter) || r.value.toLowerCase().includes(filter))
})

watch(() => props.sessionId, () => {
  nodes.value = []
  void load()
}, { immediate: true })

watch(autoRefresh, (on) => {
  if (timer) {
    clearInterval(timer)
    timer = null
  }
  if (on) timer = setInterval(load, 10000)
})

onUnmounted(() => {
  if (timer) clearInterval(timer)
})
</script>

<template>
  <div class="redis-info-panel" v-loading="loading">
    <div class="info-toolbar">
      <button class="btn btn-ghost btn-icon btn-sm" :title="t('common.refresh')" @click="load"><RefreshCw :size="'0.875rem'" /></button>
      <span class="auto-label">{{ t('redis.infoAutoRefresh') }}</span>
      <el-switch v-model="autoRefresh" size="small" />
    </div>

    <div class="info-cards">
      <div class="info-card">
        <div class="info-card-title">{{ t('redis.infoServer') }}</div>
        <div class="info-row"><span class="info-k">{{ t('redis.infoVersion') }}</span><span class="info-v">{{ first('redis_version') || '—' }}</span></div>
        <div class="info-row"><span class="info-k">{{ t('redis.infoOs') }}</span><span class="info-v">{{ first('os') || '—' }}</span></div>
        <div class="info-row"><span class="info-k">{{ t('redis.infoPid') }}</span><span class="info-v">{{ first('process_id') || '—' }}</span></div>
      </div>
      <div class="info-card">
        <div class="info-card-title">{{ t('redis.infoMemory') }}</div>
        <div class="info-row"><span class="info-k">{{ t('redis.infoUsedMem') }}</span><span class="info-v">{{ first('used_memory_human') || '—' }}</span></div>
        <div class="info-row"><span class="info-k">{{ t('redis.infoPeakMem') }}</span><span class="info-v">{{ first('used_memory_peak_human') || '—' }}</span></div>
        <div class="info-row"><span class="info-k">{{ t('redis.infoLuaMem') }}</span><span class="info-v">{{ first('used_memory_lua_human') || first('used_memory_lua') || '—' }}</span></div>
      </div>
      <div class="info-card">
        <div class="info-card-title">{{ t('redis.infoStatus') }}</div>
        <div class="info-row"><span class="info-k">{{ t('redis.infoClients') }}</span><span class="info-v">{{ summed('connected_clients') }}</span></div>
        <div class="info-row"><span class="info-k">{{ t('redis.infoTotalConns') }}</span><span class="info-v">{{ summed('total_connections_received') }}</span></div>
        <div class="info-row"><span class="info-k">{{ t('redis.infoTotalCmds') }}</span><span class="info-v">{{ summed('total_commands_processed') }}</span></div>
      </div>
    </div>

    <div class="info-section">
      <div class="info-card-title">{{ t('redis.infoKvStats') }}</div>
      <el-table :data="kvRows" size="small" class="info-table">
        <el-table-column prop="addr" :label="t('redis.infoNode')" sortable min-width="150" />
        <el-table-column prop="db" :label="t('redis.infoDb')" sortable min-width="70" />
        <el-table-column prop="keys" :label="t('redis.infoKeys')" sortable min-width="110" />
        <el-table-column prop="expires" :label="t('redis.infoExpires')" sortable min-width="100" />
        <el-table-column prop="avgTtl" :label="t('redis.infoAvgTtl')" sortable min-width="120" />
      </el-table>
    </div>

    <div class="info-section">
      <div class="info-section-head">
        <div class="info-card-title">{{ t('redis.infoAll') }}</div>
        <el-input v-model="infoFilter" size="small" :placeholder="t('common.search')" style="width: 11rem" clearable />
      </div>
      <el-table :data="infoRows" size="small" class="info-table info-table-grow" height="100%">
        <el-table-column prop="key" :label="t('redis.infoKey')" sortable min-width="180" />
        <el-table-column prop="value" :label="t('redis.infoValue')" min-width="260" show-overflow-tooltip />
      </el-table>
    </div>
  </div>
</template>

<style scoped>
.redis-info-panel {
  flex: 1;
  min-height: 0;
  overflow: auto;
  padding: 0.75rem;
  display: flex;
  flex-direction: column;
  gap: 0.9rem;
}
.info-toolbar {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 0.4rem;
}
.auto-label {
  font-size: 0.75rem;
  color: var(--text-secondary);
}
.info-cards {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 0.75rem;
}
@media (max-width: 900px) {
  .info-cards { grid-template-columns: 1fr; }
}
.info-card {
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-sm);
  background: var(--bg-elevated);
  padding: 0.7rem 0.85rem;
  display: flex;
  flex-direction: column;
  gap: 0.45rem;
}
.info-card-title {
  font-family: var(--font-ui);
  font-size: 0.8125rem;
  font-weight: 600;
  color: var(--text-primary);
}
.info-row {
  display: flex;
  align-items: center;
  gap: 0.4rem;
  background: var(--bg-base);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-sm);
  padding: 0.28rem 0.55rem;
  font-size: 0.75rem;
  min-width: 0;
}
.info-k {
  color: var(--text-secondary);
  flex-shrink: 0;
}
.info-v {
  color: var(--success);
  font-family: var(--font-mono, monospace);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.info-section {
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-sm);
  background: var(--bg-elevated);
  padding: 0.7rem 0.85rem;
  display: flex;
  flex-direction: column;
  gap: 0.55rem;
}
.info-section-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 0.5rem;
}
/* The full-INFO table fills the remaining panel height (its own scroll). */
.info-section:last-of-type {
  flex: 1;
  min-height: 10rem;
}
.info-table {
  width: 100%;
}
.info-table-grow {
  flex: 1;
  min-height: 0;
}
</style>
