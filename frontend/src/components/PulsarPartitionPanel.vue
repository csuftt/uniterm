<template>
  <div class="pp-panel">
    <div class="pp-head">
      <template v-if="switchable">
        <span class="pp-head-label">{{ t('pulsar.partition') }}</span>
        <el-select :model-value="partition" size="small" class="pp-switch" @change="onSwitch">
          <el-option v-for="i in partitions" :key="i - 1" :label="t('pulsar.partitionLabel', { n: i - 1 })" :value="i - 1" />
        </el-select>
      </template>
      <span style="flex: 1" />
      <button class="btn btn-ghost btn-icon btn-sm" :title="t('common.refresh')" @click="load">
        <RefreshCw :size="'0.875rem'" :class="{ spinning: loading }" />
      </button>
    </div>
    <div v-if="error" class="pp-error">{{ error }}</div>

    <!-- INFO: where the partition lives, and unload -->
    <div class="pp-info">
      <div class="pp-info-grid">
        <span class="pp-info-label">bundle</span><span class="mono">{{ detail?.bundle || '—' }}</span>
        <span class="pp-info-label">broker</span><span class="mono">{{ detail?.brokerUrl || '—' }}</span>
        <span class="pp-info-label">httpUrl</span><span class="mono">{{ detail?.httpUrl || '—' }}</span>
      </div>
      <el-button
        v-if="props.persistent"
        size="small"
        type="danger"
        plain
        :loading="unloading"
        :disabled="!detail"
        @click="unload"
      >{{ t('pulsar.unload') }}</el-button>
    </div>

    <div class="pp-metrics">
      <div class="pp-metric">
        <span class="pp-metric-value">{{ fmtRate(detail?.msgRateIn) }}</span>
        <span class="pp-metric-label">{{ t('pulsar.msgRateIn') }}</span>
      </div>
      <div class="pp-metric">
        <span class="pp-metric-value">{{ fmtRate(detail?.msgRateOut) }}</span>
        <span class="pp-metric-label">{{ t('pulsar.msgRateOut') }}</span>
      </div>
      <div class="pp-metric">
        <span class="pp-metric-value">{{ fmtBytesRate(detail?.msgThroughputIn) }}</span>
        <span class="pp-metric-label">{{ t('pulsar.throughputIn') }}</span>
      </div>
      <div class="pp-metric">
        <span class="pp-metric-value">{{ fmtBytesRate(detail?.msgThroughputOut) }}</span>
        <span class="pp-metric-label">{{ t('pulsar.throughputOut') }}</span>
      </div>
      <div class="pp-metric">
        <span class="pp-metric-value">{{ fmtBytes(detail?.storageSize) }}</span>
        <span class="pp-metric-label">{{ t('pulsar.storageSize') }}</span>
      </div>
    </div>

    <div class="pp-section">
      <div class="pp-section-title">{{ t('pulsar.producers') }} ({{ detail?.producers.length ?? 0 }})</div>
      <el-table :data="detail?.producers ?? []" size="small" height="170">
        <el-table-column prop="producerName" :label="t('pulsar.producerName')" min-width="180" show-overflow-tooltip />
        <el-table-column :label="t('pulsar.msgRateIn')" width="100" align="right">
          <template #default="{ row }">{{ fmtRate(row.msgRateIn) }}</template>
        </el-table-column>
        <el-table-column :label="t('pulsar.throughputIn')" width="100" align="right">
          <template #default="{ row }">{{ fmtBytesRate(row.msgThroughputIn) }}</template>
        </el-table-column>
        <el-table-column :label="t('pulsar.avgMsgSize')" width="110" align="right">
          <template #default="{ row }">{{ fmtBytes(row.avgMsgSize) }}</template>
        </el-table-column>
        <el-table-column prop="address" :label="t('pulsar.address')" min-width="140" show-overflow-tooltip />
        <el-table-column :label="t('pulsar.connectedSince')" min-width="150" show-overflow-tooltip>
          <template #default="{ row }">{{ fmtBrokerTime(row.connectedSince) }}</template>
        </el-table-column>
      </el-table>
    </div>

    <!-- Subscriptions: expand a row for its consumers on this partition;
         right-click (or ⋯) for the backlog operations. -->
    <div class="pp-section pp-grow">
      <div class="pp-section-title">
        <span>{{ t('pulsar.subscriptions') }} ({{ detail?.subscriptions.length ?? 0 }})</span>
        <button class="btn btn-primary btn-sm" @click="ops?.createSubscription()">
          <Plus :size="'0.875rem'" style="margin-right: 4px" />{{ t('pulsar.newSubscription') }}
        </button>
      </div>
      <el-table
        :data="detail?.subscriptions ?? []"
        row-key="name"
        size="small"
        height="100%"
        :expand-row-keys="expandedKeys"
        @row-contextmenu="onRowCtx"
      >
        <el-table-column type="expand">
          <template #default="{ row }">
            <div class="pp-consumers">
              <el-table :data="row.consumers ?? []" size="small">
                <el-table-column prop="consumerName" :label="t('pulsar.consumerName')" min-width="140" show-overflow-tooltip />
                <el-table-column :label="t('pulsar.msgRateOut')" width="100" align="right">
                  <template #default="{ row: c }">{{ fmtRate(c.msgRateOut) }}</template>
                </el-table-column>
                <el-table-column :label="t('pulsar.ackRate')" width="100" align="right">
                  <template #default="{ row: c }">{{ fmtRate(c.messageAckRate) }}</template>
                </el-table-column>
                <el-table-column :label="t('pulsar.throughputOut')" width="100" align="right">
                  <template #default="{ row: c }">{{ fmtBytesRate(c.msgThroughputOut) }}</template>
                </el-table-column>
                <el-table-column :label="t('pulsar.avgMsgSize')" width="110" align="right">
                  <template #default="{ row: c }">{{ fmtBytes(c.avgMsgSize) }}</template>
                </el-table-column>
                <el-table-column prop="address" :label="t('pulsar.address')" min-width="140" show-overflow-tooltip />
                <el-table-column :label="t('pulsar.connectedSince')" min-width="150" show-overflow-tooltip>
                  <template #default="{ row: c }">{{ fmtBrokerTime(c.connectedSince) }}</template>
                </el-table-column>
                <el-table-column :label="t('pulsar.unacked')" width="90" align="right">
                  <template #default="{ row: c }">{{ fmtCount(c.unackedMessages) }}</template>
                </el-table-column>
              </el-table>
            </div>
          </template>
        </el-table-column>
        <el-table-column prop="name" :label="t('pulsar.subscriptionName')" min-width="160" show-overflow-tooltip />
        <el-table-column prop="type" :label="t('pulsar.subType')" width="110" />
        <el-table-column :label="t('pulsar.msgRateOut')" width="100" align="right">
          <template #default="{ row }">{{ fmtRate(row.msgRateOut) }}</template>
        </el-table-column>
        <el-table-column :label="t('pulsar.throughputOut')" width="100" align="right">
          <template #default="{ row }">{{ fmtBytesRate(row.msgThroughputOut) }}</template>
        </el-table-column>
        <el-table-column :label="t('pulsar.expired')" width="100" align="right">
          <template #default="{ row }">{{ fmtRate(row.msgRateExpired) }}</template>
        </el-table-column>
        <el-table-column :label="t('pulsar.unacked')" width="90" align="right">
          <template #default="{ row }">{{ fmtCount(row.unackedMessages) }}</template>
        </el-table-column>
        <el-table-column :label="t('pulsar.backlog')" width="100" align="right">
          <template #default="{ row }">{{ fmtCount(row.msgBacklog) }}</template>
        </el-table-column>
        <el-table-column :label="t('common.actions')" width="56" align="center">
          <template #default="{ row }">
            <button class="btn btn-ghost btn-icon btn-sm" :title="t('common.more')" @click="onMore($event, row)">
              <MoreHorizontal :size="'0.875rem'" />
            </button>
          </template>
        </el-table-column>
      </el-table>
    </div>

    <PulsarSubscriptionOps
      ref="ops"
      :session-id="props.sessionId"
      :tenant="props.tenant"
      :namespace="props.namespace"
      :topic="props.topic"
      :domain="domain"
      :partitioned="props.partitioned"
      @done="load"
    />
  </div>
</template>

<script setup lang="ts">
// One partition of a Pulsar topic (the partition tab), also the whole view
// of a non-partitioned topic (one implicit partition, no switcher). Loads
// the partition's placement, rates, producers and subscriptions; a
// subscription row expands to the consumers attached to it on this partition.
import { computed, ref, watch } from 'vue'
import { MoreHorizontal, Plus, RefreshCw } from '@lucide/vue'
import { ElMessageBox } from 'element-plus'
import { PulsarGetPartitionDetail, PulsarTopicUnload } from '../../bindings/github.com/ys-ll/uniterm/app'
import { useI18n } from '../i18n'
import { msg } from '../services/message'
import type { PulsarPartitionDetail, PulsarSubOpsCtx, PulsarSubscriptionDetail } from '../types/mq'
import { fmtBrokerTime, fmtBytes, fmtBytesRate, fmtCount, fmtRate } from '../utils/mqFormat'
import PulsarSubscriptionOps from './PulsarSubscriptionOps.vue'

const props = defineProps<{
  sessionId: string
  tenant: string
  namespace: string
  topic: string // base topic name
  persistent: boolean
  partitioned: boolean
  partitions: number
  partition: number
  // Show the partition switcher (partition tab); a non-partitioned topic
  // has nothing to switch between.
  switchable?: boolean
  // Subscription whose row starts expanded — set when the tab was opened
  // from that subscription's partition sub-row in the topic tab.
  focusSubscription?: string
}>()
const emit = defineEmits<{ (e: 'switch', partition: number): void }>()

const { t } = useI18n()
const domain = computed(() => (props.persistent ? 'persistent' : 'non-persistent'))

const detail = ref<PulsarPartitionDetail | null>(null)
const loading = ref(false)
const unloading = ref(false)
const error = ref('')
const expandedKeys = ref<string[]>([])
const ops = ref<InstanceType<typeof PulsarSubscriptionOps>>()

// A partition switch can land while a load is in flight; only the latest
// request may write state.
let loadSeq = 0

async function load() {
  if (!props.sessionId) return
  const seq = ++loadSeq
  loading.value = true
  error.value = ''
  try {
    const d = await PulsarGetPartitionDetail(props.sessionId, props.tenant, props.namespace, props.topic, props.persistent, props.partitioned, props.partition)
    if (seq !== loadSeq) return
    detail.value = d ?? null
    // Keep the focused subscription's row open — the tab was opened from it.
    if (props.focusSubscription) expandedKeys.value = [props.focusSubscription]
  } catch (e) {
    if (seq !== loadSeq) return
    error.value = String((e as any)?.message || e)
  } finally {
    if (seq === loadSeq) loading.value = false
  }
}

function onSwitch(n: number) {
  emit('switch', n)
}

function opsCtx(row: PulsarSubscriptionDetail): PulsarSubOpsCtx {
  return { topicName: detail.value?.name ?? props.topic, subscription: row.name, backlog: row.msgBacklog }
}

function onRowCtx(row: PulsarSubscriptionDetail, _column: unknown, e: MouseEvent) {
  ops.value?.openMenu(e, opsCtx(row))
}

function onMore(e: MouseEvent, row: PulsarSubscriptionDetail) {
  ops.value?.openMenu(e, opsCtx(row))
}

async function unload() {
  const name = detail.value?.name
  if (!name || unloading.value) return
  try {
    await ElMessageBox.confirm(t('pulsar.unloadConfirm', { name }), t('pulsar.unload'), {
      confirmButtonText: t('common.confirm'),
      cancelButtonText: t('common.cancel'),
    })
  } catch (_) {
    return
  }
  unloading.value = true
  try {
    await PulsarTopicUnload(props.sessionId, domain.value, props.tenant, props.namespace, name)
    msg.success(t('pulsar.unloadDone'))
    await load()
  } catch (e) {
    msg.error(String((e as any)?.message || e))
  } finally {
    unloading.value = false
  }
}

watch(() => props.partition, load)
// The tab mounts before the session exists: first load fires when the
// session id lands (Redis panel's deferred-start behavior).
watch(
  () => props.sessionId,
  (id, old) => {
    if (id && !old) load()
  },
  { immediate: true },
)
</script>

<style scoped>
.pp-panel {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 10px;
  min-height: 0;
}

.pp-head {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
}

.pp-head-label {
  font-size: 12px;
  color: var(--text-secondary);
}

.pp-switch {
  width: 180px;
}

.pp-error {
  font-size: 12px;
  color: var(--error);
  padding: 4px 8px;
  border: 1px solid var(--error);
  border-radius: 4px;
  flex-shrink: 0;
}

.pp-info {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  padding: 10px 12px;
  border: 1px solid var(--border-subtle);
  border-radius: 6px;
  flex-shrink: 0;
}

.pp-info-grid {
  display: grid;
  grid-template-columns: 70px 1fr;
  gap: 4px 12px;
  font-size: 12px;
  min-width: 0;
}

.pp-info-label {
  color: var(--text-secondary);
}

.pp-metrics {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
  flex-shrink: 0;
}

.pp-metric {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 8px 12px;
  border: 1px solid var(--border-subtle);
  border-radius: 6px;
  min-width: 90px;
}

.pp-metric-value {
  font-size: 16px;
  font-weight: 600;
}

.pp-metric-label {
  font-size: 11px;
  color: var(--text-secondary);
}

.pp-section {
  display: flex;
  flex-direction: column;
  gap: 6px;
  min-height: 0;
  flex-shrink: 0;
}

.pp-grow {
  flex: 1;
}

.pp-section-title {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 12px;
  font-weight: 600;
  color: var(--text-secondary);
}

.pp-consumers {
  padding: 4px 12px 4px 48px;
}

.mono {
  font-family: var(--font-mono, ui-monospace, monospace);
  overflow-wrap: anywhere;
}

@keyframes spin {
  to {
    transform: rotate(360deg);
  }
}

.spinning {
  animation: spin 1s linear infinite;
}
</style>
