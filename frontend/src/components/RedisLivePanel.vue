<script setup lang="ts">
// Live streams of the console panel: a Pub/Sub subscription or MONITOR. The
// backend runs each on a dedicated connection and forwards what it receives
// as batched events; this component only keeps the newest items.
import { ref, computed, onUnmounted } from 'vue'
import { Events } from '@wailsio/runtime'
import { RedisSubscribe, RedisUnsubscribe, RedisMonitor, RedisMonitorStop } from '../../bindings/github.com/ys-ll/uniterm/app'
import { useI18n } from '../i18n'
import { msg } from '../services/message'

interface Incoming { time: string; channel: string; payload: string }
interface Item extends Incoming { seq: number }

const props = defineProps<{ sessionId: string; mode: 'pubsub' | 'monitor' }>()
const { t } = useI18n()

const KEEP = 500
const running = ref(false)
const paused = ref(false) // keep counting, stop rendering
const items = ref<Item[]>([])
const received = ref(0)
const filter = ref('')
const channels = ref('')
const patternMode = ref(false)
const lastError = ref('')
let requestId = ''
let seq = 0
let offs: (() => void)[] = []

// Newest first, like a tail; the filter only narrows what is shown.
const shown = computed(() => {
  const f = filter.value.trim().toLowerCase()
  const list = f
    ? items.value.filter(i => i.channel.toLowerCase().includes(f) || i.payload.toLowerCase().includes(f))
    : items.value
  return list.slice().reverse()
})

function push(list: Incoming[]) {
  received.value += list.length
  if (paused.value) return
  for (const it of list) items.value.push({ ...it, seq: ++seq })
  if (items.value.length > KEEP) items.value.splice(0, items.value.length - KEEP)
}

function cleanup() {
  offs.forEach(off => off())
  offs = []
}

function onDone(ev: any) {
  const d = ev?.data
  if (!d || d.requestId !== requestId) return
  running.value = false
  lastError.value = d.error ? String(d.error) : ''
}

async function start() {
  if (running.value) return
  lastError.value = ''
  const list = channels.value.split(/[\s,]+/).map(s => s.trim()).filter(Boolean)
  if (props.mode === 'pubsub' && list.length === 0) {
    msg.warning(t('redis.liveNeedChannel'))
    return
  }
  cleanup()
  requestId = `${props.sessionId}#${props.mode}#${Date.now()}`
  const failed = (e: any) => {
    lastError.value = e?.message || String(e)
    running.value = false
  }
  if (props.mode === 'pubsub') {
    offs.push(Events.On('redis:pubsub', (ev: any) => {
      const d = ev?.data
      if (!d || d.requestId !== requestId) return
      push((d.messages || []).map((m: any) => ({
        time: new Date().toLocaleTimeString(), channel: m.channel || '', payload: m.payload ?? '',
      })))
    }))
    offs.push(Events.On('redis:pubsubDone', onDone))
    running.value = true
    await RedisSubscribe(props.sessionId, list, patternMode.value, requestId).catch(failed)
  } else {
    offs.push(Events.On('redis:monitor', (ev: any) => {
      const d = ev?.data
      if (!d || d.requestId !== requestId) return
      push((d.lines || []).map((l: any) => ({
        time: l.time || '', channel: l.db !== undefined ? `[${l.db}] ${l.client || ''}` : l.client || '', payload: l.command ?? '',
      })))
    }))
    offs.push(Events.On('redis:monitorDone', onDone))
    running.value = true
    await RedisMonitor(props.sessionId, requestId).catch(failed)
  }
}

// stop asks the backend to close the stream; the matching done event then
// flips `running` back.
function stop() {
  if (!running.value) return
  if (props.mode === 'pubsub') RedisUnsubscribe(props.sessionId, requestId).catch(() => {})
  else RedisMonitorStop(props.sessionId, requestId).catch(() => {})
}

onUnmounted(() => {
  stop()
  cleanup()
})
</script>

<template>
  <div class="live-panel">
    <div class="live-toolbar">
      <template v-if="mode === 'pubsub'">
        <el-input
          v-model="channels"
          size="small"
          :disabled="running"
          :placeholder="t('redis.liveChannelsPlaceholder')"
          style="width: 16rem"
          @keyup.enter="start"
        />
        <el-checkbox v-model="patternMode" :disabled="running">{{ t('redis.livePatternMode') }}</el-checkbox>
      </template>
      <el-button v-if="!running" type="primary" size="small" @click="start">{{ t('redis.liveStart') }}</el-button>
      <template v-else>
        <el-button type="danger" size="small" @click="stop">{{ t('redis.liveStop') }}</el-button>
        <el-button size="small" @click="paused = !paused">{{ paused ? t('redis.liveResume') : t('redis.livePause') }}</el-button>
      </template>
      <el-button size="small" :disabled="items.length === 0" @click="items = []">{{ t('redis.cliClear') }}</el-button>
      <el-input v-model="filter" size="small" clearable :placeholder="t('common.search')" style="width: 11rem" />
      <span class="live-count">{{ t('redis.liveCount', { n: received }) }}</span>
    </div>
    <div v-if="mode === 'monitor'" class="live-warn">{{ t('redis.liveMonitorWarn') }}</div>
    <div v-if="mode === 'pubsub' && running" class="live-note">{{ t('redis.liveClusterNote') }}</div>
    <div v-if="lastError" class="live-error">{{ lastError }}</div>

    <div class="live-list">
      <div v-for="it in shown" :key="it.seq" class="live-row">
        <span class="live-time">{{ it.time }}</span>
        <span class="live-channel" :title="it.channel">{{ it.channel }}</span>
        <span class="live-payload" :title="it.payload">{{ it.payload }}</span>
      </div>
      <div v-if="shown.length === 0" class="live-empty">{{ t('redis.liveEmpty', { n: KEEP }) }}</div>
    </div>
  </div>
</template>

<style scoped>
.live-panel {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  gap: 0.35rem;
}
.live-toolbar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 0.4rem;
}
.live-count {
  margin-left: auto;
  color: var(--text-muted);
  font-family: var(--font-ui);
  font-size: 0.72rem;
  white-space: nowrap;
}
.live-warn,
.live-note {
  color: var(--text-muted);
  font-family: var(--font-ui);
  font-size: 0.7rem;
  line-height: 1.4;
}
.live-error {
  color: var(--error);
  font-family: var(--font-ui);
  font-size: 0.75rem;
  white-space: pre-wrap;
  word-break: break-all;
}
.live-list {
  flex: 1;
  min-height: 0;
  overflow: auto;
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-sm);
  background: var(--bg-base);
  padding: 0.3rem 0.6rem;
  font-family: var(--font-mono, monospace);
  font-size: 0.72rem;
  line-height: 1.45;
}
.live-row {
  display: flex;
  gap: 0.6rem;
  padding: 0.06rem 0;
}
.live-time {
  color: var(--text-muted);
  flex-shrink: 0;
}
.live-channel {
  color: var(--accent);
  flex-shrink: 0;
  max-width: 14rem;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.live-payload {
  color: var(--text-primary);
  white-space: pre-wrap;
  word-break: break-all;
  user-select: text;
  display: -webkit-box;
  -webkit-line-clamp: 3;
  -webkit-box-orient: vertical;
  overflow: hidden;
}
.live-empty {
  color: var(--text-muted);
  font-family: var(--font-ui);
  font-size: 0.75rem;
  padding: 0.3rem 0;
}
</style>
