<template>
  <div class="ptn-panel">
    <div class="ptn-head">
      <span class="ptn-title mono">{{ props.tenant }}</span>
      <el-radio-group v-model="subTab" size="small" class="ptn-subtabs">
        <el-radio-button value="namespaces">{{ t('pulsar.tabNamespaces') }}</el-radio-button>
        <el-radio-button value="config">{{ t('pulsar.tabConfig') }}</el-radio-button>
      </el-radio-group>
      <span style="flex: 1" />
      <template v-if="subTab === 'namespaces'">
        <button class="btn btn-primary btn-sm" @click="emit('create-namespace')">
          <Plus :size="'0.875rem'" style="margin-right: 4px" />{{ t('pulsar.newNamespace') }}
        </button>
        <button class="btn btn-ghost btn-icon btn-sm" :title="t('common.refresh')" @click="load">
          <RefreshCw :size="'0.875rem'" :class="{ spinning: loading }" />
        </button>
      </template>
    </div>

    <template v-if="subTab === 'namespaces'">
      <el-input v-model="keyword" size="small" clearable :placeholder="t('pulsar.searchNamespaces')" class="ptn-search" />
      <div v-if="error" class="ptn-error">{{ error }}</div>
      <!-- Names and topic counts come from the preloaded resource tree; the
           stats are summed over each namespace's topics on load. -->
      <el-table :data="visible" size="small" height="100%" row-key="namespace">
        <el-table-column :label="t('pulsar.namespaceColumn')" min-width="200">
          <template #default="{ row }">
            <a class="ptn-link mono" @click="emit('open-namespace', row.namespace)">{{ row.namespace }}</a>
          </template>
        </el-table-column>
        <el-table-column :label="t('pulsar.topicCount')" width="90" align="right" prop="topics" />
        <el-table-column :label="t('pulsar.msgRateIn')" width="90" align="right">
          <template #default="{ row }">{{ row.rateIn }}</template>
        </el-table-column>
        <el-table-column :label="t('pulsar.msgRateOut')" width="90" align="right">
          <template #default="{ row }">{{ row.rateOut }}</template>
        </el-table-column>
        <el-table-column :label="t('pulsar.throughputIn')" width="100" align="right">
          <template #default="{ row }">{{ row.throughputIn }}</template>
        </el-table-column>
        <el-table-column :label="t('pulsar.throughputOut')" width="100" align="right">
          <template #default="{ row }">{{ row.throughputOut }}</template>
        </el-table-column>
        <el-table-column :label="t('pulsar.storageSize')" min-width="100" align="right">
          <template #default="{ row }">{{ row.storage }}</template>
        </el-table-column>
        <el-table-column :label="t('common.actions')" width="150" align="center">
          <template #default="{ row }">
            <span class="ptn-actions">
              <el-button size="small" link @click="emit('open-namespace', row.namespace)">{{ t('common.edit') }}</el-button>
              <el-button size="small" link type="danger" :loading="deleting === row.namespace" @click="remove(row.namespace)">
                {{ t('common.delete') }}
              </el-button>
            </span>
          </template>
        </el-table-column>
      </el-table>
    </template>

    <PulsarTenantConfig
      v-else
      :session-id="props.sessionId"
      :tenant="props.tenant"
      @deleted="emit('deleted')"
    />
  </div>
</template>

<script setup lang="ts">
// Pulsar tenant tab. Namespaces: every namespace of the tenant with its topic
// count and the stats summed over its topics — a row opens the namespace
// tab, and an empty one can be deleted in place. Configuration: the tenant's
// allowed clusters and admin roles, plus deleting the tenant.
import { computed, ref, watch } from 'vue'
import { Plus, RefreshCw } from '@lucide/vue'
import { ElMessageBox } from 'element-plus'
import { PulsarDeleteNamespace, PulsarGetTenantNamespaces } from '../../bindings/github.com/ys-ll/uniterm/app'
import { useI18n } from '../i18n'
import { msg } from '../services/message'
import type { PulsarNamespaceRow } from '../types/mq'
import { fmtBytes, fmtBytesRate, fmtRate } from '../utils/mqFormat'
import PulsarTenantConfig from './PulsarTenantConfig.vue'

const props = defineProps<{ sessionId: string; tenant: string; namespaces: { ns: string; topicCount: number }[] }>()
const emit = defineEmits<{
  (e: 'open-namespace', ns: string): void
  (e: 'create-namespace'): void
  // A namespace was deleted: the tree has to be reloaded.
  (e: 'namespace-deleted', ns: string): void
  // The tenant itself was deleted.
  (e: 'deleted'): void
}>()

const { t } = useI18n()
const errText = (e: unknown) => String((e as any)?.message || e)

const subTab = ref<'namespaces' | 'config'>('namespaces')
const keyword = ref('')
// Per-namespace stats, keyed by name. The tree (props.namespaces) stays the
// authority on which namespaces exist.
const stats = ref<Record<string, PulsarNamespaceRow>>({})
const loading = ref(false)
const error = ref('')
const deleting = ref('')

let loadSeq = 0

async function load() {
  if (!props.sessionId || loading.value) return
  const seq = ++loadSeq
  loading.value = true
  error.value = ''
  try {
    const list: PulsarNamespaceRow[] = (await PulsarGetTenantNamespaces(props.sessionId, props.tenant)) ?? []
    if (seq !== loadSeq) return
    stats.value = Object.fromEntries(list.map((r) => [r.namespace, r]))
  } catch (e) {
    if (seq !== loadSeq) return
    error.value = errText(e)
  } finally {
    if (seq === loadSeq) loading.value = false
  }
}

// A namespace whose stats have not arrived, or could not be read, shows a
// marker instead of misleading zeros.
function cell(s: PulsarNamespaceRow | undefined, pick: (s: PulsarNamespaceRow) => number, format: (n: number) => string): string {
  return s && !s.statsError ? format(pick(s)) : '—'
}

const visible = computed(() => {
  const kw = keyword.value.trim().toLowerCase()
  return props.namespaces
    .map(({ ns, topicCount }) => {
      const s = stats.value[ns]
      return {
        namespace: ns,
        topics: topicCount,
        rateIn: cell(s, (x) => x.msgRateIn, fmtRate),
        rateOut: cell(s, (x) => x.msgRateOut, fmtRate),
        throughputIn: cell(s, (x) => x.msgThroughputIn, fmtBytesRate),
        throughputOut: cell(s, (x) => x.msgThroughputOut, fmtBytesRate),
        storage: cell(s, (x) => x.storageSize, fmtBytes),
      }
    })
    .filter((row) => !kw || row.namespace.toLowerCase().includes(kw))
})

async function remove(ns: string) {
  if (deleting.value) return
  try {
    await ElMessageBox.confirm(t('pulsar.deleteNamespaceConfirm', { name: `${props.tenant}/${ns}` }), t('pulsar.deleteNamespace'), {
      type: 'warning',
      confirmButtonText: t('common.confirm'),
      cancelButtonText: t('common.cancel'),
      confirmButtonClass: 'el-button--danger',
    })
  } catch (_) {
    return
  }
  deleting.value = ns
  try {
    await PulsarDeleteNamespace(props.sessionId, props.tenant, ns)
    msg.success(t('pulsar.deleteNamespaceDone'))
    emit('namespace-deleted', ns)
  } catch (e) {
    msg.error(errText(e))
  } finally {
    deleting.value = ''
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
</script>

<style scoped>
.ptn-panel {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 8px;
  min-height: 0;
}

.ptn-head {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
}

.ptn-title {
  font-size: 13px;
  font-weight: 600;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.ptn-subtabs {
  margin-left: 8px;
  flex-shrink: 0;
}

.ptn-search {
  width: 240px;
  flex-shrink: 0;
}

.ptn-error {
  font-size: 12px;
  color: var(--error);
  padding: 4px 8px;
  border: 1px solid var(--error);
  border-radius: 4px;
  flex-shrink: 0;
}

.ptn-link {
  color: var(--accent, #409eff);
  cursor: pointer;
}

.ptn-link:hover {
  text-decoration: underline;
}

/* Keep "edit" and "delete" on one line inside the actions cell. */
.ptn-actions {
  white-space: nowrap;
}

.ptn-actions :deep(.el-button + .el-button) {
  margin-left: 6px;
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
