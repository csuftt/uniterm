<template>
  <el-dialog v-model="visible" :title="t('kafka.create.title')" width="460px" append-to-body @closed="resetForm">
    <div class="kct-form">
      <div class="kct-field">
        <span class="kct-label">{{ t('kafka.create.name') }}</span>
        <el-input v-model="name" size="small" :placeholder="t('kafka.create.namePlaceholder')" :disabled="creating" />
        <span v-if="nameError" class="kct-error">{{ nameError }}</span>
      </div>
      <div class="kct-row">
        <div class="kct-field">
          <span class="kct-label">{{ t('kafka.partitions') }}</span>
          <el-input-number v-model="partitions" size="small" :min="1" :max="2000" controls-position="right" style="width: 100%" />
        </div>
        <div class="kct-field">
          <span class="kct-label">{{ t('kafka.create.replication') }}</span>
          <el-input-number v-model="replication" size="small" :min="1" :max="10" controls-position="right" style="width: 100%" />
        </div>
      </div>
      <div class="kct-field">
        <span class="kct-label">retention.ms</span>
        <el-input v-model="retentionMs" size="small" :placeholder="t('kafka.create.retentionPlaceholder')" clearable>
          <template #append>
            <span class="kct-append-hint">{{ t('kafka.create.retentionHint') }}</span>
          </template>
        </el-input>
        <span v-if="retentionError" class="kct-error">{{ retentionError }}</span>
      </div>
      <div class="kct-field">
        <span class="kct-label">cleanup.policy</span>
        <el-select v-model="cleanupPolicy" size="small" style="width: 100%">
          <el-option label="delete" value="delete" />
          <el-option label="compact" value="compact" />
          <el-option label="compact,delete" value="compact,delete" />
        </el-select>
      </div>
    </div>
    <template #footer>
      <div class="kct-footer">
        <span v-if="submitError" class="kct-error">{{ submitError }}</span>
        <span style="flex: 1" />
        <el-button size="small" :disabled="creating" @click="visible = false">{{ t('common.cancel') }}</el-button>
        <el-button size="small" type="primary" :loading="creating" @click="createTopic">{{ t('kafka.create.submit') }}</el-button>
      </div>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
// The "new topic" dialog behind the topic list toolbar's + button: name,
// partition count, replication factor and the two configs people set at
// create time (retention.ms, cleanup.policy). The frontend pre-checks the
// Kafka topic-name rules and numeric fields; the broker still has the final
// word (ACLs, cluster-wide limits) and its error lands in the footer.
import { computed, ref, watch } from 'vue'
import { KafkaCreateTopic } from '../../bindings/github.com/ys-ll/uniterm/app'
import { useI18n } from '../i18n'

const props = defineProps<{ sessionId: string }>()
const emit = defineEmits<{ (e: 'created', topic: string): void }>()
const { t } = useI18n()

const visible = defineModel<boolean>('visible', { default: false })
const name = ref('')
const partitions = ref(1)
const replication = ref(1)
const retentionMs = ref('')
const cleanupPolicy = ref('delete')
const creating = ref(false)
const submitError = ref('')

// Valid Kafka topic name: alphanumerics plus dot, underscore, dash; no
// "."/".."; at most 249 bytes (mirror of the backend's kafkaValidTopicName).
const nameError = computed(() => {
  const v = name.value
  if (!v) return ''
  if (v.length > 249 || v === '.' || v === '..') return t('kafka.create.nameInvalid')
  for (const ch of v) {
    if (!/[a-zA-Z0-9._-]/.test(ch)) return t('kafka.create.nameInvalid')
  }
  return ''
})
const retentionError = computed(() => {
  const v = retentionMs.value.trim()
  if (!v) return ''
  if (!/^-1$|^\d+$/.test(v)) return t('kafka.create.retentionInvalid')
  return ''
})

watch(visible, open => {
  if (open) submitError.value = ''
})

function resetForm() {
  name.value = ''
  partitions.value = 1
  replication.value = 1
  retentionMs.value = ''
  cleanupPolicy.value = 'delete'
  submitError.value = ''
}

async function createTopic() {
  if (!name.value.trim()) {
    submitError.value = t('kafka.create.nameRequired')
    return
  }
  if (nameError.value || retentionError.value) return
  const configs: Record<string, string> = {}
  if (retentionMs.value.trim()) configs['retention.ms'] = retentionMs.value.trim()
  if (cleanupPolicy.value && cleanupPolicy.value !== 'delete') configs['cleanup.policy'] = cleanupPolicy.value
  creating.value = true
  submitError.value = ''
  try {
    await KafkaCreateTopic(props.sessionId, name.value.trim(), partitions.value, replication.value, configs)
    visible.value = false
    emit('created', name.value.trim())
  } catch (e) {
    submitError.value = String((e as any)?.message || e)
  } finally {
    creating.value = false
  }
}
</script>

<style scoped>
.kct-form {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.kct-row {
  display: flex;
  gap: 12px;
}

.kct-row .kct-field {
  flex: 1;
}

.kct-field {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.kct-label {
  font-size: 12px;
  color: var(--text-secondary, var(--text-2, #999));
}

.kct-error {
  font-size: 12px;
  color: var(--error);
}

.kct-append-hint {
  font-size: 11px;
  color: var(--text-secondary, var(--text-2, #999));
}

.kct-footer {
  display: flex;
  align-items: center;
  gap: 8px;
}
</style>
