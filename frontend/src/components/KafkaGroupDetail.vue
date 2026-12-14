<template>
  <div class="kgd-panel">
    <div class="panel-head">
      <span class="panel-title mono">{{ detail?.group ?? group }}</span>
      <span v-if="detail" class="head-meta">{{ t('kafka.state') }}: {{ detail.state }}</span>
      <span style="flex: 1" />
      <el-button size="small" type="primary" :disabled="!detail || detail.offsets.length === 0" @click="openReset">
        <RotateCcw :size="'0.875rem'" style="margin-right: 4px" />{{ t('kafka.group.reset') }}
      </el-button>
      <el-button size="small" type="danger" @click="deleteGroup">{{ t('kafka.group.delete') }}</el-button>
      <button class="btn btn-ghost btn-icon btn-sm" :title="t('common.refresh')" @click="load">
        <RefreshCw :size="'0.875rem'" :class="{ spinning: loading }" />
      </button>
    </div>
    <div v-if="error" class="kgd-error">{{ error }}</div>

    <div v-if="detail" class="metrics-row">
      <div class="metric-card">
        <span class="metric-value">{{ detail.state }}</span>
        <span class="metric-label">{{ t('kafka.state') }}</span>
      </div>
      <div class="metric-card">
        <span class="metric-value">{{ detail.members.length }}</span>
        <span class="metric-label">{{ t('kafka.members') }}</span>
      </div>
      <div class="metric-card">
        <span class="metric-value">{{ offsetRows.length }}</span>
        <span class="metric-label">{{ t('kafka.group.assignedTopics') }}</span>
      </div>
      <div class="metric-card">
        <span class="metric-value">{{ detail.offsets.length }}</span>
        <span class="metric-label">{{ t('kafka.group.assignedPartitions') }}</span>
      </div>
      <div class="metric-card">
        <span class="metric-value">{{ Number(detail.totalLag).toLocaleString() }}</span>
        <span class="metric-label">{{ t('kafka.totalLag') }}</span>
      </div>
      <div class="metric-card">
        <span class="metric-value mono">{{ detail.assignor || '—' }}</span>
        <span class="metric-label">{{ t('kafka.group.assignor') }}</span>
      </div>
      <div class="metric-card">
        <span class="metric-value">{{ detail.coordinator }}</span>
        <span class="metric-label">{{ t('kafka.group.coordinator') }}</span>
      </div>
    </div>

    <div v-if="detail" class="kgd-sections">
      <!-- Members -->
      <div class="kgd-section">
        <div class="section-title">{{ t('kafka.group.membersTitle') }}</div>
        <el-table :data="memberRows" size="small" class="panel-table">
          <el-table-column prop="memberId" label="Member ID" min-width="150" show-overflow-tooltip>
            <template #default="{ row }"><span class="mono">{{ row.memberId }}</span></template>
          </el-table-column>
          <el-table-column prop="instanceId" label="Instance ID" min-width="130" show-overflow-tooltip>
            <template #default="{ row }"><span class="mono">{{ row.instanceId || '—' }}</span></template>
          </el-table-column>
          <el-table-column prop="clientId" label="Client ID" min-width="130" show-overflow-tooltip>
            <template #default="{ row }"><span class="mono">{{ row.clientId }}</span></template>
          </el-table-column>
          <el-table-column prop="clientHost" label="Host" min-width="120" show-overflow-tooltip>
            <template #default="{ row }"><span class="mono">{{ row.clientHost }}</span></template>
          </el-table-column>
          <el-table-column :label="t('kafka.group.assignment')" min-width="200" show-overflow-tooltip>
            <template #default="{ row }">
              <span class="mono">{{ row.assignment }}</span>
            </template>
          </el-table-column>
        </el-table>
      </div>

      <!-- Committed offsets / lag, grouped by topic (the reference UI's
           tree: topic row carries the summed lag, children are partitions) -->
      <div class="kgd-section">
        <div class="section-title">{{ t('kafka.group.offsetsTitle') }}</div>
        <el-table
          :data="offsetRows"
          size="small"
          class="panel-table"
          row-key="id"
          default-expand-all
          :tree-props="{ children: 'children' }"
          @selection-change="(rows: OffsetTopicRow[]) => (checkedOffsets = rows)"
        >
          <el-table-column type="selection" width="40" />
          <el-table-column min-width="200" show-overflow-tooltip>
            <template #header><span class="mono">{{ t('kafka.topic') }}</span></template>
            <template #default="{ row }">
              <span v-if="row.partition == null" class="mono">{{ row.topic }}</span>
              <span v-else class="mono">{{ t('kafka.partition') }} {{ row.partition }}</span>
            </template>
          </el-table-column>
          <el-table-column :label="t('kafka.group.committed')" width="120" align="right">
            <template #default="{ row }">
              <span class="mono">{{ row.committed == null ? '' : row.committed < 0 ? '—' : Number(row.committed).toLocaleString() }}</span>
            </template>
          </el-table-column>
          <el-table-column :label="t('kafka.group.logEnd')" width="120" align="right">
            <template #default="{ row }">
              <span class="mono">{{ row.logEnd == null ? '' : row.logEnd < 0 ? '—' : Number(row.logEnd).toLocaleString() }}</span>
            </template>
          </el-table-column>
          <el-table-column :label="t('kafka.totalLag')" width="110" align="right">
            <template #default="{ row }">
              <span :class="{ 'kgd-lag-hot': row.lag > 0 }">{{ row.lag < 0 ? '—' : Number(row.lag).toLocaleString() }}</span>
            </template>
          </el-table-column>
          <el-table-column label="Host" min-width="110" show-overflow-tooltip>
            <template #default="{ row }"><span class="mono">{{ row.host || '—' }}</span></template>
          </el-table-column>
          <el-table-column label="Member" min-width="130" show-overflow-tooltip>
            <template #default="{ row }"><span class="mono">{{ row.memberId || '—' }}</span></template>
          </el-table-column>
        </el-table>
        <div class="kgd-hint">{{ t('kafka.group.resetSelectionHint', { n: checkedTopics.length }) }}</div>
      </div>
    </div>

    <!-- Reset offsets dialog: scope (whole group / checked topics) + strategy -->
    <el-dialog v-model="resetOpen" :title="t('kafka.group.reset')" width="440px" append-to-body>
      <div class="kgd-reset">
        <!-- Brokers reject offset commits for a group that still has members. -->
        <div v-if="resetBlocked" class="kgd-blocked">{{ t('kafka.group.resetBlockedHint', { state: detail?.state ?? '' }) }}</div>
        <div class="kgd-field">
          <span class="kgd-label">{{ t('kafka.group.resetScope') }}</span>
          <el-radio-group v-model="resetScope" size="small">
            <el-radio-button value="all">{{ t('kafka.group.resetWholeGroup') }}</el-radio-button>
            <el-radio-button value="topics" :disabled="resetTopics.length === 0">{{ t('kafka.group.resetByTopic') }}</el-radio-button>
          </el-radio-group>
          <div v-if="resetScope === 'topics'" class="kgd-topics">
            <span v-for="tp in resetTopics" :key="tp" class="mono kgd-topic-tag">{{ tp }}</span>
            <span v-if="resetTopics.length === 0" class="kgd-hint">{{ t('kafka.group.noTopicSelection') }}</span>
          </div>
        </div>
        <div class="kgd-field">
          <span class="kgd-label">{{ t('kafka.group.resetStrategy') }}</span>
          <el-select v-model="resetStrategy" size="small" style="width: 100%">
            <el-option :label="t('kafka.group.strategyEarliest')" value="earliest" />
            <el-option :label="t('kafka.group.strategyLatest')" value="latest" />
            <el-option :label="t('kafka.group.strategyTimestamp')" value="timestamp" />
            <el-option :label="t('kafka.group.strategyOffset')" value="offset" />
          </el-select>
        </div>
        <div v-if="resetStrategy === 'timestamp'" class="kgd-field">
          <span class="kgd-label">{{ t('kafka.group.resetToTime') }}</span>
          <el-date-picker v-model="resetTimestamp" size="small" type="datetime" style="width: 100%" :placeholder="t('kafka.timestampPlaceholder')" />
        </div>
        <div v-if="resetStrategy === 'offset'" class="kgd-field">
          <span class="kgd-label">{{ t('kafka.group.resetToOffset') }}</span>
          <el-input-number v-model="resetOffset" size="small" :min="0" controls-position="right" style="width: 100%" />
        </div>
        <div class="kgd-hint">{{ t('kafka.group.resetHint') }}</div>
      </div>
      <template #footer>
        <div class="kgd-footer">
          <span v-if="resetError" class="kgd-error-inline">{{ resetError }}</span>
          <span style="flex: 1" />
          <el-button size="small" :disabled="resetting" @click="resetOpen = false">{{ t('common.cancel') }}</el-button>
          <el-button size="small" type="danger" :loading="resetting" :disabled="resetBlocked" @click="submitReset">{{ t('kafka.group.reset') }}</el-button>
        </div>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
// Consumer group detail tab: members with assignments, the per-partition
// committed/log-end/lag table, offset reset (whole group or per-topic, by
// earliest / latest / timestamp / explicit offset) and group deletion.
// Resetting commits new offsets on the broker at once — members get them on
// their next poll; deletion only succeeds once the group has no members.
import { computed, ref, watch } from 'vue'
import { RefreshCw, RotateCcw } from '@lucide/vue'
import { ElMessageBox, ElMessage } from 'element-plus'
import {
  KafkaDeleteConsumerGroups,
  KafkaGetConsumerGroupDetail,
  KafkaResetConsumerGroupOffsets,
} from '../../bindings/github.com/ys-ll/uniterm/app'
import type { KafkaGroupDetail, KafkaGroupMember } from '../types/mq'
import { useI18n } from '../i18n'
import { msg } from '../services/message'

const props = defineProps<{ sessionId: string; group: string }>()
const emit = defineEmits<{ (e: 'deleted'): void }>()

const { t } = useI18n()
const errText = (e: unknown) => String((e as any)?.message || e)

const detail = ref<KafkaGroupDetail>()
const loading = ref(false)
const error = ref('')

// Reset dialog state
const resetOpen = ref(false)
const resetScope = ref<'all' | 'topics'>('all')
const resetStrategy = ref<'earliest' | 'latest' | 'timestamp' | 'offset'>('earliest')
const resetTimestamp = ref<number | null>(null)
const resetOffset = ref(0)
const resetting = ref(false)
const resetError = ref('')
const checkedOffsets = ref<OffsetTopicRow[]>([])

// One tree row of the offsets table: a topic row (partition undefined,
// `lag` summed over its partitions) or a partition leaf row.
interface OffsetTopicRow {
  id: string
  topic: string
  partition?: number
  committed?: number
  logEnd?: number
  lag: number // -1: not computable
  host?: string
  memberId?: string
  children?: OffsetTopicRow[]
}

// Offsets grouped by topic — the flat partition rows become a two-level tree
// mirroring the reference UI (topic row → partition children).
const offsetRows = computed<OffsetTopicRow[]>(() => {
  const byTopic = new Map<string, OffsetTopicRow>()
  for (const row of detail.value?.offsets ?? []) {
    let parent = byTopic.get(row.topic)
    if (!parent) {
      parent = { id: `t:${row.topic}`, topic: row.topic, lag: 0, children: [] }
      byTopic.set(row.topic, parent)
    }
    parent.lag += Math.max(row.lag, 0)
    parent.children!.push({
      id: `${row.topic}:${row.partition}`,
      topic: row.topic,
      partition: row.partition,
      committed: row.committed,
      logEnd: row.logEnd,
      lag: row.lag,
      host: row.host,
      memberId: row.memberId,
    })
  }
  return [...byTopic.values()].sort((a, b) => a.topic.localeCompare(b.topic))
})

// Topics the user ticked in the tree (only leaf rows carry a partition).
const checkedTopics = computed(() => {
  const topics = new Set<string>()
  for (const row of checkedOffsets.value) {
    if (row.partition != null) topics.add(row.topic)
  }
  return [...topics].sort()
})

// Topics present among the checked partition rows — the reset-by-topic scope
// is offered from what the user actually ticked.
const resetTopics = computed(() => checkedTopics.value)

// A group with active members cannot be reset: the broker refuses admin
// offset commits for it (UNKNOWN_MEMBER_ID), so the dialog blocks the submit
// up front instead of surfacing a protocol error after the fact.
const resetBlocked = computed(() => {
  const state = detail.value?.state ?? ''
  return state !== '' && state !== 'Empty' && state !== 'Dead'
})

interface MemberRow extends KafkaGroupMember {
  assignment: string
}

const memberRows = computed<MemberRow[]>(() =>
  (detail.value?.members ?? []).map(m => ({
    ...m,
    assignment: (m.assigned ?? []).map(a => `${a.topic}-${a.partition}`).join(', ') || '—',
  })),
)

async function load() {
  if (!props.sessionId || !props.group || loading.value) return
  loading.value = true
  error.value = ''
  try {
    detail.value = (await KafkaGetConsumerGroupDetail(props.sessionId, props.group)) ?? undefined
    checkedOffsets.value = []
  } catch (e) {
    error.value = errText(e)
  } finally {
    loading.value = false
  }
}

function openReset() {
  resetError.value = ''
  resetScope.value = 'all'
  resetStrategy.value = 'earliest'
  resetTimestamp.value = Date.now()
  resetOffset.value = 0
  resetOpen.value = true
}

async function submitReset() {
  if (resetting.value) return
  if (resetStrategy.value === 'timestamp' && resetTimestamp.value == null) {
    resetError.value = t('kafka.group.timeRequired')
    return
  }
  const topics = resetScope.value === 'topics' ? resetTopics.value : []
  if (resetScope.value === 'topics' && topics.length === 0) {
    resetError.value = t('kafka.group.noTopicSelection')
    return
  }
  resetting.value = true
  resetError.value = ''
  try {
    detail.value =
      (await KafkaResetConsumerGroupOffsets(
        props.sessionId,
        props.group,
        topics,
        resetStrategy.value,
        resetStrategy.value === 'timestamp' ? resetTimestamp.value ?? Date.now() : 0,
        resetStrategy.value === 'offset' ? resetOffset.value : 0,
      )) ?? undefined
    checkedOffsets.value = []
    resetOpen.value = false
    msg.success(t('kafka.group.resetDone'))
  } catch (e) {
    resetError.value = errText(e)
  } finally {
    resetting.value = false
  }
}

async function deleteGroup() {
  const name = props.group
  try {
    await ElMessageBox.confirm(t('kafka.group.deleteConfirm', { name }), t('kafka.group.delete'), {
      type: 'warning',
      confirmButtonText: t('common.confirm'),
      cancelButtonText: t('common.cancel'),
      confirmButtonClass: 'el-button--danger',
    })
  } catch (_) {
    return
  }
  try {
    await KafkaDeleteConsumerGroups(props.sessionId, [name])
    msg.success(t('kafka.group.deleteDone'))
    emit('deleted')
  } catch (e) {
    // Brokers refuse groups that still have members or committed offsets in
    // newer setups; surface the broker's own reason.
    ElMessage.error(errText(e))
  }
}

// The tab mounts before the session exists: first load fires on the session
// id landing (Redis panel's deferred-start behavior).
watch(
  () => props.sessionId,
  (id, old) => {
    if (id && !old) load()
  },
  { immediate: true },
)
defineExpose({ load })
</script>

<style scoped>
.kgd-panel {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 8px;
  min-height: 0;
  overflow: hidden;
}

.kgd-error {
  font-size: 12px;
  color: var(--error);
  padding: 4px 8px;
  border: 1px solid var(--error);
  border-radius: 4px;
  flex-shrink: 0;
}

.kgd-error-inline {
  font-size: 12px;
  color: var(--error);
}

.kgd-blocked {
  font-size: 12px;
  color: var(--error);
  padding: 6px 8px;
  border: 1px solid var(--error);
  border-radius: 4px;
}

.metrics-row {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
  flex-shrink: 0;
}

.metric-card {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 8px 12px;
  border: 1px solid var(--border-subtle);
  border-radius: 6px;
  min-width: 90px;
}

.metric-value {
  font-size: 16px;
  font-weight: 600;
}

.metric-value.mono {
  font-family: var(--font-mono, ui-monospace, monospace);
  font-size: 13px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.metric-label {
  font-size: 11px;
  color: var(--text-secondary, var(--text-2, #999));
}

.kgd-sections {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 10px;
  min-height: 0;
}

.kgd-section {
  flex: 1;
  display: flex;
  flex-direction: column;
  min-height: 0;
  gap: 6px;
}

.section-title {
  font-size: 12px;
  font-weight: 600;
  color: var(--text-secondary, var(--text-2, #999));
}

.kgd-lag-hot {
  color: var(--error);
  font-weight: 600;
}

.kgd-hint {
  font-size: 12px;
  color: var(--text-secondary, var(--text-2, #999));
}

.kgd-reset {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.kgd-field {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.kgd-label {
  font-size: 12px;
  color: var(--text-secondary, var(--text-2, #999));
}

.kgd-topics {
  display: flex;
  flex-direction: column;
  gap: 4px;
  max-height: 180px;
  overflow-y: auto;
  border: 1px solid var(--border-subtle);
  border-radius: 4px;
  padding: 6px 8px;
}

.kgd-topic-tag {
  font-size: 12px;
  padding: 2px 8px;
  border-radius: 3px;
  background: var(--border-subtle);
}

.kgd-footer {
  display: flex;
  align-items: center;
  gap: 8px;
}

.mono {
  font-family: var(--font-mono, ui-monospace, monospace);
}

.head-meta {
  font-size: 12px;
  color: var(--text-secondary, var(--text-2, #999));
}

.panel-head {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
}

.panel-title {
  font-size: 13px;
  font-weight: 600;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.panel-table {
  flex: 1;
  min-height: 0;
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
