<template>
  <div class="pns-panel">
    <div class="pns-head">
      <span class="pns-title mono">{{ props.tenant }}/{{ props.namespace }}</span>
      <el-radio-group v-model="subTab" size="small" class="pns-subtabs">
        <el-radio-button value="topics">{{ t('pulsar.tabTopics') }}</el-radio-button>
        <el-radio-button value="bundles">{{ t('pulsar.tabBundles') }}</el-radio-button>
        <el-radio-button value="policies">{{ t('pulsar.tabPolicies') }}</el-radio-button>
      </el-radio-group>
      <span style="flex: 1" />
      <template v-if="subTab === 'topics'">
        <button class="btn btn-primary btn-sm" @click="emit('create-topic')">
          <Plus :size="'0.875rem'" style="margin-right: 4px" />{{ t('pulsar.newTopic') }}
        </button>
        <button class="btn btn-ghost btn-icon btn-sm" :title="t('common.refresh')" @click="load">
          <RefreshCw :size="'0.875rem'" :class="{ spinning: loading }" />
        </button>
      </template>
    </div>
    <div v-if="error" class="pns-error">{{ error }}</div>

    <!-- Topics: every topic with its summed stats and storage size -->
    <el-table v-if="subTab === 'topics'" v-loading="loading" :data="rows" size="small" height="100%" row-key="name">
      <el-table-column :label="t('pulsar.topicName')" min-width="240">
        <template #default="{ row }">
          <a class="pns-link mono" @click="openTopic(row)">{{ row.name }}</a>
        </template>
      </el-table-column>
      <el-table-column :label="t('pulsar.partitions')" width="90" align="right">
        <template #default="{ row }">{{ row.partitioned ? row.partitions : '—' }}</template>
      </el-table-column>
      <el-table-column :label="t('pulsar.domain')" width="125" show-overflow-tooltip>
        <template #default="{ row }">{{ row.domain === 'persistent' ? 'persistent' : 'non-persistent' }}</template>
      </el-table-column>
      <el-table-column :label="t('pulsar.producers')" width="80" align="right">
        <template #default="{ row }">{{ stat(row, row.producers) }}</template>
      </el-table-column>
      <el-table-column :label="t('pulsar.subscriptions')" width="80" align="right">
        <template #default="{ row }">{{ stat(row, row.subscriptions) }}</template>
      </el-table-column>
      <el-table-column :label="t('pulsar.msgRateIn')" width="90" align="right">
        <template #default="{ row }">{{ stat(row, fmtRate(row.msgRateIn)) }}</template>
      </el-table-column>
      <el-table-column :label="t('pulsar.msgRateOut')" width="90" align="right">
        <template #default="{ row }">{{ stat(row, fmtRate(row.msgRateOut)) }}</template>
      </el-table-column>
      <el-table-column :label="t('pulsar.throughputIn')" width="100" align="right">
        <template #default="{ row }">{{ stat(row, fmtBytesRate(row.msgThroughputIn)) }}</template>
      </el-table-column>
      <el-table-column :label="t('pulsar.throughputOut')" width="100" align="right">
        <template #default="{ row }">{{ stat(row, fmtBytesRate(row.msgThroughputOut)) }}</template>
      </el-table-column>
      <el-table-column :label="t('pulsar.storageSize')" min-width="100" align="right">
        <template #default="{ row }">{{ stat(row, fmtBytes(row.storageSize)) }}</template>
      </el-table-column>
      <el-table-column :label="t('common.actions')" width="90" align="center">
        <template #default="{ row }">
          <el-button
            v-if="row.domain === 'persistent'"
            size="small"
            type="danger"
            link
            :loading="unloading === row.name"
            @click="unload(row)"
          >{{ t('pulsar.unload') }}</el-button>
        </template>
      </el-table-column>
    </el-table>

    <!-- Bundles: unload / split / clear backlog, per bundle or all at once -->
    <PulsarNamespaceBundles
      v-else-if="subTab === 'bundles'"
      :session-id="props.sessionId"
      :tenant="props.tenant"
      :namespace="props.namespace"
    />

    <PulsarNamespacePolicies
      v-else
      :session-id="props.sessionId"
      :tenant="props.tenant"
      :namespace="props.namespace"
      @deleted="emit('deleted')"
    />
  </div>
</template>

<script setup lang="ts">
// Pulsar namespace tab: the namespace's topics with their stats (each row
// opens the topic tab, unloadable in place), its bundles and the namespace
// policies — from where the namespace itself can be deleted.
import { ref, watch } from 'vue'
import { Plus, RefreshCw } from '@lucide/vue'
import { ElMessageBox } from 'element-plus'
import { PulsarGetNamespaceTopics, PulsarTopicUnload } from '../../bindings/github.com/ys-ll/uniterm/app'
import { useI18n } from '../i18n'
import { msg } from '../services/message'
import type { PulsarTopicRow } from '../types/mq'
import { fmtBytes, fmtBytesRate, fmtRate } from '../utils/mqFormat'
import PulsarNamespaceBundles from './PulsarNamespaceBundles.vue'
import PulsarNamespacePolicies from './PulsarNamespacePolicies.vue'

const props = defineProps<{ sessionId: string; tenant: string; namespace: string }>()
const emit = defineEmits<{
  (e: 'open-topic', topic: { name: string; persistent: boolean; partitioned: boolean; partitions: number }): void
  (e: 'create-topic'): void
  // The namespace was deleted from its policies sub-tab.
  (e: 'deleted'): void
}>()

const { t } = useI18n()

const subTab = ref<'topics' | 'bundles' | 'policies'>('topics')
const rows = ref<PulsarTopicRow[]>([])
const loading = ref(false)
const error = ref('')
const unloading = ref('')

async function load() {
  if (!props.sessionId || loading.value) return
  loading.value = true
  error.value = ''
  try {
    rows.value = (await PulsarGetNamespaceTopics(props.sessionId, props.tenant, props.namespace)) ?? []
  } catch (e) {
    error.value = String((e as any)?.message || e)
  } finally {
    loading.value = false
  }
}

// A topic whose stats could not be read keeps its row but shows a marker
// instead of misleading zeros.
function stat(row: PulsarTopicRow, value: string | number): string {
  return row.statsError ? '—' : String(value)
}

function openTopic(row: PulsarTopicRow) {
  emit('open-topic', { name: row.name, persistent: row.domain === 'persistent', partitioned: row.partitioned, partitions: row.partitions })
}

async function unload(row: PulsarTopicRow) {
  if (unloading.value) return
  try {
    await ElMessageBox.confirm(t('pulsar.unloadConfirm', { name: row.name }), t('pulsar.unload'), {
      confirmButtonText: t('common.confirm'),
      cancelButtonText: t('common.cancel'),
    })
  } catch (_) {
    return
  }
  unloading.value = row.name
  try {
    await PulsarTopicUnload(props.sessionId, row.domain, props.tenant, props.namespace, row.name)
    msg.success(t('pulsar.unloadDone'))
    await load()
  } catch (e) {
    msg.error(String((e as any)?.message || e))
  } finally {
    unloading.value = ''
  }
}

watch(
  () => props.sessionId,
  (id, old) => {
    if (id && !old) load()
  },
  { immediate: true },
)
</script>

<style scoped>
.pns-panel {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 8px;
  min-height: 0;
}

.pns-head {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
}

.pns-title {
  font-size: 13px;
  font-weight: 600;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.pns-subtabs {
  margin-left: 8px;
  flex-shrink: 0;
}

.pns-error {
  font-size: 12px;
  color: var(--error);
  padding: 4px 8px;
  border: 1px solid var(--error);
  border-radius: 4px;
  flex-shrink: 0;
}

.pns-link {
  color: var(--accent, #409eff);
  cursor: pointer;
}

.pns-link:hover {
  text-decoration: underline;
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
</style>
