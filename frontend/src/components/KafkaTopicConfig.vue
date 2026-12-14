<template>
  <div class="ktc-panel">
    <div v-if="error" class="ktc-error">{{ error }}</div>
    <div v-if="!loaded && loading" class="ktc-hint">{{ t('kafka.cfg.loading') }}</div>

    <template v-if="loaded">
      <!-- Overridden configs: edit inline or revert to the inherited default -->
      <div class="ktc-section">
        <div class="ktc-section-title">{{ t('kafka.cfg.overrides') }}</div>
        <div v-if="overrides.length === 0" class="ktc-hint">{{ t('kafka.cfg.noOverrides') }}</div>
        <el-table v-else :data="overrides" size="small" class="panel-table">
          <el-table-column prop="name" min-width="180" show-overflow-tooltip>
            <template #header><span class="mono">{{ t('kafka.configName') }}</span></template>
          </el-table-column>
          <el-table-column min-width="180">
            <template #header><span class="mono">{{ t('kafka.configValue') }}</span></template>
            <template #default="{ row }">
              <!-- Save/cancel sit next to the input, NOT in its append slot:
                   the global .el-button padding rule crushes buttons inside
                   el-input-group__append and they stop lining up. -->
              <div v-if="editing === row.name" class="ktc-edit">
                <el-input v-model="editValue" size="small" class="mono" @keyup.enter="saveEdit(row.name)" @keyup.esc="cancelEdit" />
                <button class="btn btn-primary btn-sm" :disabled="busy !== ''" @click="saveEdit(row.name)">{{ t('common.save') }}</button>
                <button class="btn btn-default btn-sm" @click="cancelEdit">{{ t('common.cancel') }}</button>
              </div>
              <span v-else class="mono">{{ row.value }}</span>
            </template>
          </el-table-column>
          <el-table-column width="160" :label="t('kafka.cfg.actions')">
            <template #default="{ row }">
              <el-button size="small" link :disabled="busy !== ''" @click="startEdit(row.name, row.value)">{{ t('common.edit') }}</el-button>
              <el-button size="small" link type="danger" :disabled="busy !== ''" @click="revert(row.name)">{{ t('kafka.cfg.revert') }}</el-button>
            </template>
          </el-table-column>
        </el-table>
        <!-- Add an override for a config that still uses its default -->
        <div class="ktc-add">
          <el-input v-model="newName" size="small" class="mono ktc-add-name" :placeholder="t('kafka.cfg.newName')" :disabled="busy !== ''" />
          <el-input v-model="newValue" size="small" class="mono ktc-add-value" :placeholder="t('kafka.cfg.newValue')" :disabled="busy !== ''" />
          <button class="btn btn-default btn-sm" :disabled="busy !== '' || !newName.trim()" @click="addOverride">
            <Plus :size="'0.875rem'" style="margin-right: 4px" />{{ t('kafka.cfg.add') }}
          </button>
        </div>
      </div>

      <!-- Partition growth (Kafka can only add partitions, never remove) -->
      <div class="ktc-section">
        <div class="ktc-section-title">{{ t('kafka.cfg.partitions') }}</div>
        <div class="ktc-inline">
          <span class="ktc-hint">{{ t('kafka.cfg.currentPartitions', { n: partitions }) }}</span>
          <el-input-number v-model="targetPartitions" size="small" :min="partitions" :max="2000" controls-position="right" class="ktc-partitions-input" />
          <button class="btn btn-default btn-sm" :disabled="busy !== '' || targetPartitions <= partitions" @click="growPartitions">
            {{ t('kafka.cfg.addPartitions') }}
          </button>
        </div>
      </div>

      <!-- Danger zone -->
      <div class="ktc-danger">
        <div class="ktc-danger-title">{{ t('kafka.dangerZone') }}</div>
        <div class="ktc-danger-row">
          <el-button type="danger" size="small" :disabled="busy !== ''" @click="purgeRecords">{{ t('kafka.cfg.purge') }}</el-button>
          <span class="ktc-hint">{{ t('kafka.cfg.purgeHint') }}</span>
        </div>
        <div class="ktc-danger-row">
          <el-button type="danger" size="small" :disabled="busy !== ''" @click="recreateTopic">{{ t('kafka.cfg.recreate') }}</el-button>
          <span class="ktc-hint">{{ t('kafka.cfg.recreateHint') }}</span>
        </div>
        <div class="ktc-danger-row">
          <el-button type="danger" size="small" :disabled="deleting" @click="deleteTopic">{{ t('kafka.cfg.delete') }}</el-button>
          <span class="ktc-hint">{{ t('kafka.cfg.deleteHint') }}</span>
        </div>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
// The topic tab's Config sub-tab (the Kafka counterpart of the Pulsar
// policies tab): edit the topic's own config overrides, grow partitions and
// the danger zone — purge records, delete+recreate, delete. The backend
// applies each operation unconditionally; every destructive action here asks
// for confirmation first.
import { computed, ref, watch } from 'vue'
import { Plus } from '@lucide/vue'
import { ElMessageBox } from 'element-plus'
import {
  KafkaAlterTopicConfig,
  KafkaCreatePartitions,
  KafkaDeleteTopic,
  KafkaGetTopicConfig,
  KafkaPurgeRecords,
  KafkaRecreateTopic,
} from '../../bindings/github.com/ys-ll/uniterm/app'
import type { KafkaConfigEntry } from '../types/mq'
import { useI18n } from '../i18n'
import { msg } from '../services/message'

const props = defineProps<{
  sessionId: string
  topic: string
  partitions: number
}>()
const emit = defineEmits<{
  (e: 'deleted'): void
  (e: 'recreated'): void
}>()

const { t } = useI18n()
const errText = (e: unknown) => String((e as any)?.message || e)

const configs = ref<KafkaConfigEntry[]>([])
const loaded = ref(false)
const loading = ref(false)
const error = ref('')
const busy = ref('')
const deleting = ref(false)

const editing = ref('')
const editValue = ref('')
const newName = ref('')
const newValue = ref('')
const targetPartitions = ref(props.partitions)

// Only topic-level overrides are editable here; defaults keep their row out
// of the table (the read-only overview lists the full effective set).
const overrides = computed(() => configs.value.filter(c => !c.isDefault && !c.sensitive))

watch(
  () => props.partitions,
  n => {
    if (targetPartitions.value < n) targetPartitions.value = n
  },
)

async function load() {
  if (!props.sessionId || !props.topic || loading.value) return
  loading.value = true
  error.value = ''
  try {
    configs.value = (await KafkaGetTopicConfig(props.sessionId, props.topic)) ?? []
    loaded.value = true
  } catch (e) {
    error.value = errText(e)
  } finally {
    loading.value = false
  }
}

function startEdit(name: string, value: string) {
  editing.value = name
  editValue.value = value
}

function cancelEdit() {
  editing.value = ''
  editValue.value = ''
}

async function saveEdit(name: string) {
  if (!editing.value) return
  busy.value = name
  try {
    await KafkaAlterTopicConfig(props.sessionId, props.topic, { [name]: editValue.value }, [])
    configs.value = configs.value.map(c => (c.name === name ? { ...c, value: editValue.value } : c))
    cancelEdit()
    msg.success(t('kafka.cfg.saved'))
  } catch (e) {
    msg.error(errText(e))
  } finally {
    busy.value = ''
  }
}

async function revert(name: string) {
  try {
    await ElMessageBox.confirm(t('kafka.cfg.revertConfirm', { name, topic: props.topic }), t('kafka.cfg.revert'), {
      type: 'warning',
      confirmButtonText: t('common.confirm'),
      cancelButtonText: t('common.cancel'),
    })
  } catch (_) {
    return
  }
  busy.value = name
  try {
    await KafkaAlterTopicConfig(props.sessionId, props.topic, {}, [name])
    configs.value = configs.value.map(c => (c.name === name ? { ...c, isDefault: true } : c))
    msg.success(t('kafka.cfg.saved'))
  } catch (e) {
    msg.error(errText(e))
  } finally {
    busy.value = ''
  }
}

async function addOverride() {
  const name = newName.value.trim()
  if (!name) return
  if (overrides.value.some(c => c.name === name)) {
    msg.error(t('kafka.cfg.exists'))
    return
  }
  busy.value = name
  try {
    await KafkaAlterTopicConfig(props.sessionId, props.topic, { [name]: newValue.value }, [])
    configs.value = configs.value.map(c => (c.name === name ? { ...c, value: newValue.value, isDefault: false } : c))
    if (!configs.value.some(c => c.name === name)) {
      configs.value = [...configs.value, { name, value: newValue.value, isDefault: false, sensitive: false }]
    }
    newName.value = ''
    newValue.value = ''
    msg.success(t('kafka.cfg.saved'))
  } catch (e) {
    msg.error(errText(e))
  } finally {
    busy.value = ''
  }
}

async function growPartitions() {
  const target = targetPartitions.value
  try {
    await ElMessageBox.confirm(t('kafka.cfg.partitionsConfirm', { topic: props.topic, from: props.partitions, to: target }), t('kafka.cfg.addPartitions'), {
      type: 'warning',
      confirmButtonText: t('common.confirm'),
      cancelButtonText: t('common.cancel'),
    })
  } catch (_) {
    return
  }
  busy.value = 'partitions'
  try {
    await KafkaCreatePartitions(props.sessionId, props.topic, target)
    msg.success(t('kafka.cfg.partitionsDone', { n: target }))
  } catch (e) {
    msg.error(errText(e))
  } finally {
    busy.value = ''
  }
}

async function confirmDanger(message: string, title: string): Promise<boolean> {
  try {
    await ElMessageBox.confirm(message, title, {
      type: 'warning',
      confirmButtonText: t('common.confirm'),
      cancelButtonText: t('common.cancel'),
      confirmButtonClass: 'el-button--danger',
    })
    return true
  } catch (_) {
    return false
  }
}

async function purgeRecords() {
  const ok = await confirmDanger(t('kafka.cfg.purgeConfirm', { topic: props.topic }), t('kafka.cfg.purge'))
  if (!ok) return
  busy.value = 'purge'
  try {
    await KafkaPurgeRecords(props.sessionId, props.topic)
    msg.success(t('kafka.cfg.purgeDone'))
  } catch (e) {
    msg.error(errText(e))
  } finally {
    busy.value = ''
  }
}

async function recreateTopic() {
  const ok = await confirmDanger(t('kafka.cfg.recreateConfirm', { topic: props.topic }), t('kafka.cfg.recreate'))
  if (!ok) return
  busy.value = 'recreate'
  try {
    await KafkaRecreateTopic(props.sessionId, props.topic)
    msg.success(t('kafka.cfg.recreateDone'))
    emit('recreated')
    await load()
  } catch (e) {
    msg.error(errText(e))
  } finally {
    busy.value = ''
  }
}

async function deleteTopic() {
  const ok = await confirmDanger(t('kafka.cfg.deleteConfirm', { topic: props.topic }), t('kafka.cfg.delete'))
  if (!ok) return
  deleting.value = true
  try {
    await KafkaDeleteTopic(props.sessionId, props.topic)
    msg.success(t('kafka.cfg.deleteDone'))
    emit('deleted')
  } catch (e) {
    msg.error(errText(e))
  } finally {
    deleting.value = false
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
.ktc-panel {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 10px;
  min-height: 0;
  overflow-y: auto;
}

.ktc-error {
  font-size: 12px;
  color: var(--error);
  padding: 4px 8px;
  border: 1px solid var(--error);
  border-radius: 4px;
  flex-shrink: 0;
}

.ktc-hint {
  font-size: 12px;
  color: var(--text-secondary, var(--text-2, #999));
}

.ktc-section {
  display: flex;
  flex-direction: column;
  gap: 8px;
  flex-shrink: 0;
}

.ktc-section-title {
  font-size: 12px;
  font-weight: 600;
  padding-bottom: 6px;
  border-bottom: 1px solid var(--border-subtle);
}

.ktc-add {
  display: flex;
  align-items: center;
  gap: 8px;
}

.ktc-add-name {
  width: 200px;
}

.ktc-add-value {
  flex: 1;
}

.ktc-inline {
  display: flex;
  align-items: center;
  gap: 10px;
}

.ktc-partitions-input {
  width: 130px;
}

.ktc-danger {
  margin-top: 4px;
  padding-top: 10px;
  border-top: 1px solid var(--error);
  display: flex;
  flex-direction: column;
  gap: 8px;
  flex-shrink: 0;
}

.ktc-danger-title {
  font-size: 12px;
  font-weight: 600;
  color: var(--error);
}

.ktc-danger-row {
  display: flex;
  align-items: center;
  gap: 10px;
}

.ktc-edit {
  display: flex;
  align-items: center;
  gap: 6px;
}

.ktc-edit .el-input {
  flex: 1;
  min-width: 0;
}

.ktc-edit .btn {
  flex-shrink: 0;
}

.ktc-danger-row .ktc-hint {
  flex: 1;
  min-width: 0;
}

.mono {
  font-family: var(--font-mono, ui-monospace, monospace);
}
</style>
