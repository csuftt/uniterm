<template>
  <div class="pnb-panel">
    <div class="pnb-toolbar">
      <el-button type="danger" size="small" :disabled="!!busy" @click="unloadAll">{{ t('pulsar.bundle.unloadAll') }}</el-button>
      <el-button type="danger" size="small" :disabled="!!busy" @click="clearAll">{{ t('pulsar.bundle.clearAll') }}</el-button>
      <span style="flex: 1" />
      <button class="btn btn-ghost btn-icon btn-sm" :title="t('common.refresh')" @click="load">
        <RefreshCw :size="'0.875rem'" :class="{ spinning: loading }" />
      </button>
    </div>
    <div v-if="error" class="pnb-error">{{ error }}</div>
    <div class="pnb-hint">{{ t('pulsar.bundle.info') }}</div>

    <el-table v-loading="loading" :data="bundles" size="small" height="100%">
      <el-table-column :label="t('pulsar.tabBundles')" min-width="240">
        <template #default="{ row }"><span class="mono">{{ row }}</span></template>
      </el-table-column>
      <el-table-column :label="t('common.actions')" width="230">
        <template #default="{ row }">
          <el-button size="small" link :disabled="!!busy" @click="split(row)">{{ t('pulsar.bundle.split') }}</el-button>
          <el-button size="small" link :disabled="!!busy" @click="unload(row)">{{ t('pulsar.bundle.unload') }}</el-button>
          <el-button size="small" link type="danger" :disabled="!!busy" @click="clear(row)">{{ t('pulsar.bundle.clear') }}</el-button>
        </template>
      </el-table-column>
    </el-table>
  </div>
</template>

<script setup lang="ts">
// Namespace bundles (the namespace tab's Bundles sub-tab): the ranges the
// namespace is split into, each unloadable, splittable or clearable on its
// own, plus the same for all of them at once. The backend applies an
// operation unconditionally; every one is confirmed here first.
import { ref, watch } from 'vue'
import { RefreshCw } from '@lucide/vue'
import { ElMessageBox } from 'element-plus'
import {
  PulsarGetNamespaceBundles,
  PulsarNamespaceBundleClearBacklog,
  PulsarNamespaceBundleSplit,
  PulsarNamespaceBundleUnload,
  PulsarNamespaceClearBacklog,
  PulsarNamespaceUnload,
} from '../../bindings/github.com/ys-ll/uniterm/app'
import { useI18n } from '../i18n'
import { msg } from '../services/message'

const props = defineProps<{ sessionId: string; tenant: string; namespace: string }>()

const { t } = useI18n()
const errText = (e: unknown) => String((e as any)?.message || e)

const bundles = ref<string[]>([])
const loading = ref(false)
const error = ref('')
// The operation in flight; it disables the others until it settles.
const busy = ref('')

async function load() {
  if (!props.sessionId || loading.value) return
  loading.value = true
  error.value = ''
  try {
    bundles.value = (await PulsarGetNamespaceBundles(props.sessionId, props.tenant, props.namespace)) ?? []
  } catch (e) {
    error.value = errText(e)
  } finally {
    loading.value = false
  }
}

async function confirm(message: string, danger: boolean): Promise<boolean> {
  try {
    await ElMessageBox.confirm(message, t('pulsar.ops.confirmTitle'), {
      type: 'warning',
      confirmButtonText: t('common.confirm'),
      cancelButtonText: t('common.cancel'),
      confirmButtonClass: danger ? 'el-button--danger' : '',
    })
    return true
  } catch (_) {
    return false
  }
}

async function run(key: string, message: string, danger: boolean, action: () => Promise<unknown>, reload = false) {
  if (busy.value) return
  if (!(await confirm(message, danger))) return
  busy.value = key
  try {
    await action()
    msg.success(t('pulsar.ops.done'))
    if (reload) await load()
  } catch (e) {
    msg.error(errText(e))
  } finally {
    busy.value = ''
  }
}

const name = () => `${props.tenant}/${props.namespace}`

function unloadAll() {
  return run('all', t('pulsar.bundle.unloadAllConfirm', { name: name() }), false, () => PulsarNamespaceUnload(props.sessionId, props.tenant, props.namespace))
}

function clearAll() {
  return run('all', t('pulsar.bundle.clearAllConfirm', { name: name() }), true, () => PulsarNamespaceClearBacklog(props.sessionId, props.tenant, props.namespace))
}

function split(bundle: string) {
  // A split changes the list; the halves stay put until unloaded.
  return run(`split:${bundle}`, t('pulsar.bundle.splitConfirm', { bundle }), false, () => PulsarNamespaceBundleSplit(props.sessionId, props.tenant, props.namespace, bundle), true)
}

function unload(bundle: string) {
  return run(`unload:${bundle}`, t('pulsar.bundle.unloadConfirm', { bundle }), false, () => PulsarNamespaceBundleUnload(props.sessionId, props.tenant, props.namespace, bundle))
}

function clear(bundle: string) {
  return run(`clear:${bundle}`, t('pulsar.bundle.clearConfirm', { bundle }), true, () => PulsarNamespaceBundleClearBacklog(props.sessionId, props.tenant, props.namespace, bundle))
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
.pnb-panel {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 8px;
  min-height: 0;
}

.pnb-toolbar {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}

.pnb-hint {
  font-size: 12px;
  color: var(--text-secondary);
  flex-shrink: 0;
}

.pnb-error {
  font-size: 12px;
  color: var(--error);
  padding: 4px 8px;
  border: 1px solid var(--error);
  border-radius: 4px;
  flex-shrink: 0;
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
