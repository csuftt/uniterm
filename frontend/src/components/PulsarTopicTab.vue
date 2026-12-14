<template>
  <div class="pt-panel">
    <div class="pt-head">
      <span class="pt-title mono">{{ props.topic }}</span>
      <span class="pt-meta">
        {{ props.persistent ? 'persistent' : 'non-persistent' }}<template v-if="props.partitioned"> · {{ props.partitions }} {{ t('pulsar.partitions') }}</template>
      </span>
      <el-radio-group v-model="subTab" size="small" class="pt-subtabs">
        <el-radio-button value="overview">{{ t('pulsar.tabOverview') }}</el-radio-button>
        <el-radio-button value="messages">{{ t('pulsar.tabMessages') }}</el-radio-button>
        <el-radio-button value="policies">{{ t('pulsar.tabPolicies') }}</el-radio-button>
      </el-radio-group>
      <span style="flex: 1" />
      <button v-if="subTab === 'overview'" class="btn btn-ghost btn-icon btn-sm" :title="t('common.refresh')" @click="load">
        <RefreshCw :size="'0.875rem'" :class="{ spinning: loading }" />
      </button>
    </div>
    <div v-if="error" class="pt-error">{{ error }}</div>

    <template v-if="subTab === 'overview'">
      <!-- A non-partitioned topic is one implicit partition: its overview is
           the partition view (producers + subscriptions with their ops). -->
      <PulsarPartitionPanel
        v-if="!props.partitioned"
        :session-id="props.sessionId"
        :tenant="props.tenant"
        :namespace="props.namespace"
        :topic="props.topic"
        :persistent="props.persistent"
        :partitioned="false"
        :partitions="1"
        :partition="0"
      />
      <template v-else>
        <div class="pt-metrics">
          <div class="pt-metric">
            <span class="pt-metric-value">{{ fmtRate(detail?.msgRateIn) }}</span>
            <span class="pt-metric-label">{{ t('pulsar.msgRateIn') }}</span>
          </div>
          <div class="pt-metric">
            <span class="pt-metric-value">{{ fmtRate(detail?.msgRateOut) }}</span>
            <span class="pt-metric-label">{{ t('pulsar.msgRateOut') }}</span>
          </div>
          <div class="pt-metric">
            <span class="pt-metric-value">{{ fmtBytesRate(detail?.msgThroughputIn) }}</span>
            <span class="pt-metric-label">{{ t('pulsar.throughputIn') }}</span>
          </div>
          <div class="pt-metric">
            <span class="pt-metric-value">{{ fmtBytesRate(detail?.msgThroughputOut) }}</span>
            <span class="pt-metric-label">{{ t('pulsar.throughputOut') }}</span>
          </div>
          <div class="pt-metric">
            <span class="pt-metric-value">{{ fmtBytes(detail?.storageSize) }}</span>
            <span class="pt-metric-label">{{ t('pulsar.storageSize') }}</span>
          </div>
        </div>

        <div class="pt-sections">
          <!-- Subscriptions: a row's menu acts on the whole subscription
               (every partition); its per-partition breakdown, collapsed by
               default, expands for the per-partition operations — right-click
               a partition sub-row (or its ⋯ button), click its name for the
               partition tab. -->
          <div class="pt-section">
            <div class="pt-section-title">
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
              @row-contextmenu="(sub: any, _c: any, e: MouseEvent) => onSubCtx(e, sub)"
            >
              <el-table-column type="expand">
                <template #default="{ row: sub }">
                  <div class="pt-sub-parts">
                    <el-table :data="sub.perPartition ?? []" size="small" @row-contextmenu="(p: any, _c: any, e: MouseEvent) => onPartCtx(e, p, sub.name)">
                      <el-table-column :label="t('pulsar.partition')" min-width="220">
                        <template #default="{ row: p }">
                          <a class="pt-link mono" :title="t('pulsar.openPartitionHint')" @click="openPartition(p.partition, sub.name)">{{ p.name }}</a>
                        </template>
                      </el-table-column>
                      <el-table-column prop="type" :label="t('pulsar.subType')" width="110" />
                      <el-table-column :label="t('pulsar.msgRateOut')" width="100" align="right">
                        <template #default="{ row: p }">{{ fmtRate(p.msgRateOut) }}</template>
                      </el-table-column>
                      <el-table-column :label="t('pulsar.throughputOut')" width="100" align="right">
                        <template #default="{ row: p }">{{ fmtBytesRate(p.msgThroughputOut) }}</template>
                      </el-table-column>
                      <el-table-column :label="t('pulsar.expired')" width="100" align="right">
                        <template #default="{ row: p }">{{ fmtRate(p.msgRateExpired) }}</template>
                      </el-table-column>
                      <el-table-column :label="t('pulsar.backlog')" width="100" align="right">
                        <template #default="{ row: p }">{{ fmtCount(p.msgBacklog) }}</template>
                      </el-table-column>
                      <el-table-column :label="t('common.actions')" width="56" align="center">
                        <template #default="{ row: p }">
                          <button class="btn btn-ghost btn-icon btn-sm" :title="t('common.more')" @click="onMore($event, p, sub.name)">
                            <MoreHorizontal :size="'0.875rem'" />
                          </button>
                        </template>
                      </el-table-column>
                    </el-table>
                  </div>
                </template>
              </el-table-column>
              <el-table-column prop="name" :label="t('pulsar.subscriptionName')" min-width="220" show-overflow-tooltip />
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
              <el-table-column :label="t('pulsar.consumers')" width="90" align="right">
                <template #default="{ row }">{{ fmtCount(row.consumers) }}</template>
              </el-table-column>
              <el-table-column :label="t('pulsar.backlog')" width="100" align="right">
                <template #default="{ row }">{{ fmtCount(row.msgBacklog) }}</template>
              </el-table-column>
              <el-table-column :label="t('common.actions')" width="56" align="center">
                <template #default="{ row }">
                  <button class="btn btn-ghost btn-icon btn-sm" :title="t('common.more')" @click="onSubMore($event, row)">
                    <MoreHorizontal :size="'0.875rem'" />
                  </button>
                </template>
              </el-table-column>
            </el-table>
          </div>

          <!-- Partitions: click a row for the partition tab. -->
          <div class="pt-section">
            <div class="pt-section-title">{{ t('pulsar.partitions') }} ({{ detail?.partitionList.length ?? 0 }})</div>
            <el-table
              :data="detail?.partitionList ?? []"
              size="small"
              height="100%"
              row-class-name="pt-clickable"
              @row-click="(p: any) => openPartition(p.partition)"
            >
              <el-table-column :label="t('pulsar.partition')" min-width="220">
                <template #default="{ row: p }"><a class="pt-link mono">{{ p.name }}</a></template>
              </el-table-column>
              <el-table-column :label="t('pulsar.producers')" width="90" align="right" prop="producers" />
              <el-table-column :label="t('pulsar.subscriptions')" width="90" align="right" prop="subscriptions" />
              <el-table-column :label="t('pulsar.msgRateIn')" width="100" align="right">
                <template #default="{ row: p }">{{ fmtRate(p.msgRateIn) }}</template>
              </el-table-column>
              <el-table-column :label="t('pulsar.msgRateOut')" width="100" align="right">
                <template #default="{ row: p }">{{ fmtRate(p.msgRateOut) }}</template>
              </el-table-column>
              <el-table-column :label="t('pulsar.throughputIn')" width="100" align="right">
                <template #default="{ row: p }">{{ fmtBytesRate(p.msgThroughputIn) }}</template>
              </el-table-column>
              <el-table-column :label="t('pulsar.throughputOut')" width="100" align="right">
                <template #default="{ row: p }">{{ fmtBytesRate(p.msgThroughputOut) }}</template>
              </el-table-column>
              <el-table-column :label="t('pulsar.storageSize')" width="110" align="right">
                <template #default="{ row: p }">{{ fmtBytes(p.storageSize) }}</template>
              </el-table-column>
            </el-table>
          </div>
        </div>
      </template>
    </template>

    <!-- Policies: the topic's authorization and its deletion -->
    <PulsarTopicPolicies
      v-else-if="subTab === 'policies'"
      :session-id="props.sessionId"
      :tenant="props.tenant"
      :namespace="props.namespace"
      :topic="props.topic"
      :persistent="props.persistent"
      :partitioned="props.partitioned"
      :partitions="props.partitions"
      @deleted="emit('deleted')"
    />

    <!-- Messages browse + send -->
    <div v-else class="messages-wrap">
      <div class="msg-toolbar">
        <el-select v-model="msgPartition" size="small" class="msg-partition-select">
          <el-option v-for="p in partitionChoices" :key="p.value" :label="p.label" :value="p.value" />
        </el-select>
        <el-select v-model="msgMode" size="small" class="msg-mode-select">
          <el-option :label="t('pulsar.modeEarliest')" value="earliest" />
          <el-option :label="t('pulsar.modeLatest')" value="latest" />
        </el-select>
        <el-input-number v-model="msgLimit" size="small" :min="1" :max="5000" controls-position="right" class="msg-limit-input" />
        <button class="btn btn-ghost btn-icon btn-sm" :title="t('common.refresh')" @click="fetchMessages">
          <RefreshCw :size="'0.875rem'" :class="{ spinning: msgLoading }" />
        </button>
        <span class="msg-hint">{{ props.partitioned ? t('pulsar.readerHint') : '' }}</span>
        <span style="flex: 1" />
        <el-button size="small" type="primary" @click="sendOpen = true">
          <Plus :size="'0.875rem'" style="margin-right: 4px" />{{ t('pulsar.sendMessage') }}
        </el-button>
      </div>
      <div v-if="msgError" class="pt-error">{{ msgError }}</div>
      <el-table :data="messages ?? []" size="small" class="msg-table" height="100%">
        <el-table-column type="expand">
          <template #default="{ row }">
            <div class="msg-detail">
              <div class="msg-detail-row">
                <span class="msg-detail-label">
                  Key
                  <Copy class="msg-copy-icon" :size="'0.75rem'" :title="t('common.copy')" @click.stop="copyText(row.key || '')" />
                </span>
                <pre class="msg-payload">{{ row.key || '—' }}</pre>
              </div>
              <div class="msg-detail-row">
                <span class="msg-detail-label">
                  Payload
                  <Copy class="msg-copy-icon" :size="'0.75rem'" :title="t('common.copy')" @click.stop="copyText(renderPayload(row))" />
                </span>
                <pre class="msg-payload">{{ renderPayload(row) }}</pre>
              </div>
              <div v-if="row.properties && Object.keys(row.properties).length" class="msg-detail-row">
                <span class="msg-detail-label">{{ t('pulsar.properties') }}</span>
                <div class="msg-props">
                  <div v-for="(v, k) in row.properties" :key="k">
                    <span class="mono">{{ k }}</span> = <span class="mono">{{ v }}</span>
                  </div>
                </div>
              </div>
            </div>
          </template>
        </el-table-column>
        <el-table-column prop="partition" :label="t('pulsar.partition')" width="80" />
        <el-table-column :label="t('pulsar.timestampCol')" width="170">
          <template #default="{ row }">{{ fmtTime(row.publishTime) }}</template>
        </el-table-column>
        <el-table-column prop="key" :label="t('pulsar.keyCol')" min-width="120" show-overflow-tooltip />
        <el-table-column :label="t('pulsar.valueCol')" min-width="300" show-overflow-tooltip>
          <template #default="{ row }"><span class="mono">{{ previewPayload(row) }}</span></template>
        </el-table-column>
        <el-table-column :label="t('pulsar.sizeCol')" width="90" align="right">
          <template #default="{ row }">{{ fmtBytes(payloadBytes(row).length) }}</template>
        </el-table-column>
      </el-table>
    </div>

    <PulsarSubscriptionOps
      v-if="props.partitioned"
      ref="ops"
      :session-id="props.sessionId"
      :tenant="props.tenant"
      :namespace="props.namespace"
      :topic="props.topic"
      :domain="domain"
      :partitioned="true"
      @done="load"
    />

    <!-- Send message drawer -->
    <el-drawer v-model="sendOpen" :title="t('pulsar.sendMessage') + ' — ' + props.topic" size="420px">
      <div class="send-form">
        <el-form label-position="top" size="small">
          <el-form-item :label="t('pulsar.partition')">
            <el-select v-model="sendPartition">
              <el-option :label="t('pulsar.autoPartition')" :value="-1" />
              <el-option v-for="p in partitionChoices" :key="p.value" :label="p.label" :value="p.value" />
            </el-select>
          </el-form-item>
          <el-form-item label="Key">
            <el-input v-model="sendKey" :placeholder="t('pulsar.keyPlaceholder')" />
          </el-form-item>
          <el-form-item :label="t('pulsar.valueCol')" required>
            <el-input v-model="sendValue" type="textarea" :rows="10" :placeholder="t('pulsar.valuePlaceholder')" />
          </el-form-item>
          <el-form-item :label="t('pulsar.properties')">
            <el-input v-model="sendProperties" type="textarea" :rows="3" :placeholder="t('pulsar.propertiesPlaceholder')" />
          </el-form-item>
        </el-form>
        <div class="send-actions">
          <el-button size="small" :loading="sending" type="primary" @click="sendMessage">{{ t('pulsar.sendNow') }}</el-button>
          <span v-if="sendResult" class="send-result">{{ t('pulsar.sentOk', { id: sendResult.messageId }) }}</span>
        </div>
      </div>
    </el-drawer>
  </div>
</template>

<script setup lang="ts">
// Pulsar topic tab. Overview: a partitioned topic shows its summed rates,
// the subscriptions (a row's menu acts on the whole subscription; its
// per-partition breakdown, collapsed by default, carries the per-partition
// operations) and the partition list — producers and the per-partition
// subscriptions live one click away on the partition tab; a non-partitioned
// topic is shown as the single partition it is. The Messages sub-tab browses
// and sends over the data plane; the Policies sub-tab holds the topic's
// authorization and its deletion.
import { computed, ref, watch } from 'vue'
import { Copy, MoreHorizontal, Plus, RefreshCw } from '@lucide/vue'
import {
  PulsarFetchMessages,
  PulsarGetTopicDetail,
  PulsarProduceMessage,
} from '../../bindings/github.com/ys-ll/uniterm/app'
import { useI18n } from '../i18n'
import { msg } from '../services/message'
import type {
  PulsarMessageView,
  PulsarOpenPartition,
  PulsarProduceResult,
  PulsarSubOpsCtx,
  PulsarSubPartition,
  PulsarSubscriptionAgg,
  PulsarTopicDetail,
} from '../types/mq'
import { fmtBytes, fmtBytesRate, fmtCount, fmtRate, fmtTime } from '../utils/mqFormat'
import { base64ToBytes, bytesToBase64, utf8Bytes } from '../utils/redisValue'
import PulsarPartitionPanel from './PulsarPartitionPanel.vue'
import PulsarSubscriptionOps from './PulsarSubscriptionOps.vue'
import PulsarTopicPolicies from './PulsarTopicPolicies.vue'

const props = defineProps<{
  sessionId: string
  tenant: string
  namespace: string
  topic: string
  persistent: boolean
  partitioned: boolean
  partitions: number
}>()
const emit = defineEmits<{
  (e: 'open-partition', target: PulsarOpenPartition): void
  // The topic was deleted from its policies sub-tab.
  (e: 'deleted'): void
}>()

const { t } = useI18n()
const errText = (e: unknown) => String((e as any)?.message || e)
const domain = computed(() => (props.persistent ? 'persistent' : 'non-persistent'))

const subTab = ref<'overview' | 'messages' | 'policies'>('overview')
const detail = ref<PulsarTopicDetail | null>(null)
const loading = ref(false)
const error = ref('')
// Expanded subscriptions (their per-partition breakdown). None by default:
// the subscription row's own menu covers the whole subscription.
const expandedKeys = ref<string[]>([])
const ops = ref<InstanceType<typeof PulsarSubscriptionOps>>()

let loadSeq = 0

async function load() {
  // Only a partitioned topic renders the overview itself; a non-partitioned
  // one delegates to the partition panel, which loads on its own.
  if (!props.sessionId || !props.partitioned) return
  const seq = ++loadSeq
  loading.value = true
  error.value = ''
  try {
    const d = await PulsarGetTopicDetail(props.sessionId, props.tenant, props.namespace, props.topic, props.persistent, props.partitioned)
    if (seq !== loadSeq) return
    detail.value = d ?? null
  } catch (e) {
    if (seq !== loadSeq) return
    error.value = errText(e)
  } finally {
    if (seq === loadSeq) loading.value = false
  }
}

function openPartition(partition: number, subscription?: string) {
  emit('open-partition', { partition, subscription })
}

// A subscription row: the target is the partitioned topic itself, and the
// broker applies the operation to every partition.
function wholeTopicCtx(sub: PulsarSubscriptionAgg): PulsarSubOpsCtx {
  return { topicName: props.topic, subscription: sub.name, backlog: sub.msgBacklog, wholeTopic: true, partitions: props.partitions }
}

function onSubCtx(e: MouseEvent, sub: PulsarSubscriptionAgg) {
  ops.value?.openMenu(e, wholeTopicCtx(sub))
}

function onSubMore(e: MouseEvent, sub: PulsarSubscriptionAgg) {
  ops.value?.openMenu(e, wholeTopicCtx(sub))
}

function partCtx(p: PulsarSubPartition, subscription: string): PulsarSubOpsCtx {
  return { topicName: p.name, subscription, backlog: p.msgBacklog }
}

function onPartCtx(e: MouseEvent, p: PulsarSubPartition, subscription: string) {
  ops.value?.openMenu(e, partCtx(p, subscription))
}

function onMore(e: MouseEvent, p: PulsarSubPartition, subscription: string) {
  ops.value?.openMenu(e, partCtx(p, subscription))
}

watch(
  () => props.sessionId,
  (id, old) => {
    if (id && !old) load()
  },
  { immediate: true },
)

// ---------- messages ----------

// Browsing target: -1 = every partition of a partitioned topic (the backend
// reads each partition and merges by publish time), or one partition index.
// A partitioned topic starts on "all"; a plain topic only has partition 0.
const msgPartition = ref(props.partitioned ? -1 : 0)
const msgMode = ref<'earliest' | 'latest'>('earliest')
const msgLimit = ref(100)
const msgLoading = ref(false)
const msgError = ref('')
const messages = ref<PulsarMessageView[]>()
const sendOpen = ref(false)
const sendPartition = ref(-1)
const sendKey = ref('')
const sendValue = ref('')
const sendProperties = ref('')
const sending = ref(false)
const sendResult = ref<PulsarProduceResult>()

// Partition choices for browse: plain topics have exactly one implicit
// partition; partitioned topics offer "all" first, then 0..N-1.
const partitionChoices = computed(() => {
  const n = props.partitioned ? props.partitions : 1
  const all = props.partitioned ? [{ label: t('pulsar.partitionAll'), value: -1 }] : []
  return [...all, ...Array.from({ length: n }, (_, i) => ({ label: t('pulsar.partitionLabel', { n: i }), value: i }))]
})

async function fetchMessages() {
  if (msgLoading.value) return
  msgLoading.value = true
  msgError.value = ''
  try {
    const list = await PulsarFetchMessages(props.sessionId, props.tenant, props.namespace, props.topic, props.persistent, props.partitioned ? msgPartition.value : 0, msgMode.value, msgLimit.value)
    messages.value = list ?? []
  } catch (e) {
    msgError.value = errText(e)
  } finally {
    msgLoading.value = false
  }
}

function renderPayload(row: PulsarMessageView): string {
  return new TextDecoder('utf-8', { fatal: false }).decode(payloadBytes(row))
}

async function copyText(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    msg.success(t('common.copied'))
  } catch (e) {
    msg.error(String((e as any)?.message || e))
  }
}

function previewPayload(row: PulsarMessageView): string {
  const text = renderPayload(row)
  return text.length > 160 ? text.slice(0, 160) + '…' : text
}

function payloadBytes(row: PulsarMessageView): Uint8Array {
  return base64ToBytes(row.payload || '')
}

function parseSendProperties(raw: string): { ok: true; props: Record<string, string> } | { ok: false; error: string } {
  const trimmed = (raw || '').trim()
  if (!trimmed) return { ok: true, props: {} }
  try {
    const parsed = JSON.parse(trimmed)
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      return { ok: false, error: t('pulsar.propertiesInvalid') }
    }
    const props: Record<string, string> = {}
    for (const [k, v] of Object.entries(parsed)) props[k] = String(v)
    return { ok: true, props }
  } catch (_) {
    return { ok: false, error: t('pulsar.propertiesInvalid') }
  }
}

async function sendMessage() {
  if (sending.value) return
  if (!sendValue.value) {
    msg.error(t('pulsar.valueRequired'))
    return
  }
  const parsed = parseSendProperties(sendProperties.value)
  if (!parsed.ok) {
    msg.error(parsed.error)
    return
  }
  sending.value = true
  try {
    const result = await PulsarProduceMessage(
      props.sessionId,
      props.tenant,
      props.namespace,
      props.topic,
      props.persistent,
      props.partitioned ? sendPartition.value : -1,
      bytesToBase64(utf8Bytes(sendValue.value)),
      sendKey.value || '',
      parsed.props,
    )
    sendResult.value = result ?? undefined
    msg.success(t('pulsar.sentOk', { id: result?.messageId ?? '' }))
  } catch (e) {
    msg.error(errText(e))
  } finally {
    sending.value = false
  }
}
</script>

<style scoped>
.pt-panel {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 10px;
  min-height: 0;
}

.pt-head {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
}

.pt-title {
  font-size: 13px;
  font-weight: 600;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  max-width: 40%;
}

.pt-meta {
  font-size: 12px;
  color: var(--text-secondary);
  white-space: nowrap;
}

.pt-subtabs {
  margin-left: 8px;
  flex-shrink: 0;
}

.pt-error {
  font-size: 12px;
  color: var(--error);
  padding: 4px 8px;
  border: 1px solid var(--error);
  border-radius: 4px;
  flex-shrink: 0;
}

.pt-metrics {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
  flex-shrink: 0;
}

.pt-metric {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 8px 12px;
  border: 1px solid var(--border-subtle);
  border-radius: 6px;
  min-width: 90px;
}

.pt-metric-value {
  font-size: 16px;
  font-weight: 600;
}

.pt-metric-label {
  font-size: 11px;
  color: var(--text-secondary);
}

.pt-sections {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 10px;
  min-height: 0;
}

.pt-section {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 6px;
  min-height: 0;
}

.pt-section-title {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 12px;
  font-weight: 600;
  color: var(--text-secondary);
}

.pt-sub-parts {
  padding: 4px 12px 4px 48px;
}

.pt-link {
  color: var(--accent, #409eff);
  cursor: pointer;
  text-decoration: none;
}

.pt-link:hover {
  text-decoration: underline;
}

.pt-clickable {
  cursor: pointer;
}

.messages-wrap {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 6px;
  min-height: 0;
}

.msg-toolbar {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  flex-shrink: 0;
}

.msg-partition-select {
  width: 130px;
}

.msg-mode-select {
  width: 130px;
}

.msg-limit-input {
  width: 110px;
}

.msg-hint {
  font-size: 11px;
  color: var(--text-secondary);
}

.msg-table {
  flex: 1;
  min-height: 0;
}

/* The frameless shell disables text selection globally (body user-select:
   none) — the expanded message payload must stay freely copyable. */
.msg-detail {
  user-select: text;
  -webkit-user-select: text;
  cursor: text;
  padding: 6px 12px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.msg-copy-icon {
  cursor: pointer;
  opacity: 0.55;
  vertical-align: -2px;
  margin-left: 4px;
}

.msg-copy-icon:hover {
  opacity: 1;
}

.msg-detail-row {
  display: flex;
  gap: 10px;
  min-width: 0;
}

.msg-detail-label {
  flex-shrink: 0;
  width: 70px;
  font-size: 12px;
  font-weight: 600;
  color: var(--text-secondary);
  padding-top: 2px;
}

.msg-payload {
  flex: 1;
  margin: 0;
  font-family: var(--font-mono, ui-monospace, monospace);
  font-size: 12px;
  white-space: pre-wrap;
  word-break: break-all;
  background: var(--border-subtle);
  border-radius: 4px;
  padding: 6px 8px;
  max-height: 260px;
  overflow: auto;
}

.msg-props {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 2px;
  font-size: 12px;
}

.mono {
  font-family: var(--font-mono, ui-monospace, monospace);
}

@keyframes spin {
  to {
    transform: rotate(360deg);
  }
}

.spinning {
  animation: spin 1s linear infinite;
}

/* The global .el-form-item rule (style.css) forces a row layout with
   !important, which fights Element Plus' label-position="top" and leaves the
   labels beside their controls. Re-stack the send form: label above control,
   both full width. Scoped :deep selectors out-rank the global rules. */
.send-form :deep(.el-form-item) {
  display: block !important;
  margin-bottom: 10px !important;
}

.send-form :deep(.el-form-item__label) {
  display: flex !important;
  justify-content: flex-start;
  width: 100%;
  height: auto !important;
  line-height: 1.3 !important;
  padding: 0 !important;
  margin-bottom: 4px;
  text-align: left;
}

.send-form :deep(.el-form-item__content) {
  display: block !important;
  line-height: normal;
}

.send-form :deep(.el-select) {
  width: 100%;
}

.send-form {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.send-actions {
  display: flex;
  align-items: center;
  gap: 10px;
}

.send-result {
  font-size: 12px;
  color: var(--success, #67c23a);
}
</style>
