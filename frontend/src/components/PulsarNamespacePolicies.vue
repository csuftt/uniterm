<template>
  <div class="pn-pol">
    <div v-if="error" class="pn-pol-error">{{ error }}</div>
    <div v-if="!draft && loading" class="pn-pol-hint">{{ t('pulsar.pol.loading') }}</div>

    <template v-if="draft && saved">
      <div v-for="section in SECTIONS" :key="section.titleKey" class="pn-pol-section">
        <div class="pn-pol-section-title">{{ t(section.titleKey) }}</div>
        <div v-for="def in section.keys" :key="def.key" class="pn-pol-row">
          <span class="pn-pol-label">{{ t(def.labelKey) }}</span>
          <div class="pn-pol-control">
            <template v-if="def.key === 'retention'">
              <el-input-number v-model="draft.retentionTimeMinutes" size="small" :min="0" controls-position="right" class="pn-num" />
              <span class="pn-unit">{{ t('pulsar.pol.unitMinutes') }}</span>
              <el-input-number v-model="draft.retentionSizeMb" size="small" :min="0" controls-position="right" class="pn-num" />
              <span class="pn-unit">MB</span>
            </template>
            <template v-else-if="def.key === 'messageTtl'">
              <el-input-number v-model="draft.messageTtlSeconds" size="small" :min="0" controls-position="right" class="pn-num" />
              <span class="pn-unit">{{ t('pulsar.pol.unitSeconds') }}</span>
              <span class="pn-hint">{{ t('pulsar.pol.hint.zeroOff') }}</span>
            </template>
            <template v-else-if="def.key === 'backlogQuota'">
              <el-input-number v-model="draft.backlogQuotaLimitMb" size="small" :min="0" controls-position="right" class="pn-num" />
              <span class="pn-unit">MB</span>
              <el-select v-model="draft.backlogQuotaPolicy" size="small" class="pn-select">
                <el-option v-for="p in BACKLOG_POLICIES" :key="p" :label="t(`pulsar.pol.policy.${p}`)" :value="p" />
              </el-select>
              <span class="pn-hint">{{ t('pulsar.pol.hint.zeroOff') }}</span>
            </template>
            <template v-else-if="def.key === 'deduplication'">
              <el-switch v-model="draft.deduplication" size="small" />
            </template>
            <template v-else-if="def.key === 'maxProducersPerTopic'">
              <el-input-number v-model="draft.maxProducersPerTopic" size="small" :min="0" controls-position="right" class="pn-num" />
              <span class="pn-hint">{{ t('pulsar.pol.hint.zeroUnlimited') }}</span>
            </template>
            <template v-else-if="def.key === 'maxConsumersPerTopic'">
              <el-input-number v-model="draft.maxConsumersPerTopic" size="small" :min="0" controls-position="right" class="pn-num" />
              <span class="pn-hint">{{ t('pulsar.pol.hint.zeroUnlimited') }}</span>
            </template>
            <template v-else-if="def.key === 'maxConsumersPerSubscription'">
              <el-input-number v-model="draft.maxConsumersPerSubscription" size="small" :min="0" controls-position="right" class="pn-num" />
              <span class="pn-hint">{{ t('pulsar.pol.hint.zeroUnlimited') }}</span>
            </template>
            <template v-else-if="def.key === 'dispatchRate'">
              <el-input-number v-model="draft.dispatchMsgRate" size="small" :min="-1" controls-position="right" class="pn-num" />
              <span class="pn-unit">{{ t('pulsar.pol.unitMsgPerPeriod') }}</span>
              <el-input-number v-model="draft.dispatchByteRate" size="small" :min="-1" controls-position="right" class="pn-num" />
              <span class="pn-unit">{{ t('pulsar.pol.unitBytesPerPeriod') }}</span>
              <el-input-number v-model="draft.dispatchPeriodSeconds" size="small" :min="1" controls-position="right" class="pn-num pn-num-sm" />
              <span class="pn-unit">{{ t('pulsar.pol.unitSeconds') }}</span>
              <span class="pn-hint">{{ t('pulsar.pol.hint.minusOneOff') }}</span>
            </template>
            <template v-else-if="def.key === 'schemaCompatibility'">
              <el-select v-model="draft.schemaCompatibility" size="small" class="pn-select">
                <el-option v-for="s in SCHEMA_STRATEGIES" :key="s" :label="s" :value="s" />
              </el-select>
            </template>
            <template v-else-if="def.key === 'schemaValidationEnforced'">
              <el-switch v-model="draft.schemaValidationEnforced" size="small" />
            </template>
            <template v-else-if="def.key === 'replicationClusters'">
              <el-select v-model="draft.replicationClusters" size="small" multiple class="pn-select-wide">
                <el-option v-for="c in clusters" :key="c" :label="c" :value="c" />
              </el-select>
            </template>
            <template v-else-if="def.key === 'subscriptionAuthMode'">
              <el-select v-model="draft.subscriptionAuthMode" size="small" class="pn-select">
                <el-option label="None" value="None" />
                <el-option label="Prefix" value="Prefix" />
              </el-select>
            </template>
          </div>
          <button
            class="btn btn-primary btn-sm"
            :disabled="!dirty(def.key) || applying !== null"
            @click="apply(def.key)"
          >{{ applying === def.key ? t('pulsar.pol.applying') : t('pulsar.pol.apply') }}</button>
        </div>
      </div>
    </template>

    <!-- The danger zone does not depend on the policies being loaded -->
    <div class="pn-pol-danger">
      <div class="pn-pol-danger-title">{{ t('pulsar.dangerZone') }}</div>
      <el-button type="danger" size="small" :disabled="deleting" @click="removeNamespace">{{ t('pulsar.deleteNamespace') }}</el-button>
    </div>
  </div>
</template>

<script setup lang="ts">
// Namespace policies form (the core set the reference admin UI exposes).
// Every row is one policy stored under its own broker endpoint, so a row's
// "apply" sends exactly that policy; nothing else on the form is touched.
// The danger zone deletes the namespace itself.
import { onMounted, ref } from 'vue'
import { ElMessageBox } from 'element-plus'
import { PulsarDeleteNamespace, PulsarGetNamespacePolicies, PulsarListClusters, PulsarSetNamespacePolicy } from '../../bindings/github.com/ys-ll/uniterm/app'
import { useI18n } from '../i18n'
import { msg } from '../services/message'
import type { PulsarNamespacePolicies } from '../types/mq'

const props = defineProps<{ sessionId: string; tenant: string; namespace: string }>()
const emit = defineEmits<{ (e: 'deleted'): void }>()

const { t } = useI18n()

type PolKey =
  | 'retention'
  | 'messageTtl'
  | 'backlogQuota'
  | 'deduplication'
  | 'maxProducersPerTopic'
  | 'maxConsumersPerTopic'
  | 'maxConsumersPerSubscription'
  | 'dispatchRate'
  | 'schemaCompatibility'
  | 'schemaValidationEnforced'
  | 'replicationClusters'
  | 'subscriptionAuthMode'

// The backlog quota is stored in bytes and edited in MB.
type PolicyDraft = Omit<PulsarNamespacePolicies, 'backlogQuotaLimitBytes'> & { backlogQuotaLimitMb: number }

const SECTIONS: { titleKey: string; keys: { key: PolKey; labelKey: string }[] }[] = [
  {
    titleKey: 'pulsar.pol.section.retention',
    keys: [
      { key: 'retention', labelKey: 'pulsar.pol.retention' },
      { key: 'messageTtl', labelKey: 'pulsar.pol.messageTtl' },
    ],
  },
  { titleKey: 'pulsar.pol.section.backlog', keys: [{ key: 'backlogQuota', labelKey: 'pulsar.pol.backlogQuota' }] },
  {
    titleKey: 'pulsar.pol.section.throttle',
    keys: [
      { key: 'deduplication', labelKey: 'pulsar.pol.deduplication' },
      { key: 'maxProducersPerTopic', labelKey: 'pulsar.pol.maxProducersPerTopic' },
      { key: 'maxConsumersPerTopic', labelKey: 'pulsar.pol.maxConsumersPerTopic' },
      { key: 'maxConsumersPerSubscription', labelKey: 'pulsar.pol.maxConsumersPerSubscription' },
      { key: 'dispatchRate', labelKey: 'pulsar.pol.dispatchRate' },
    ],
  },
  {
    titleKey: 'pulsar.pol.section.schema',
    keys: [
      { key: 'schemaCompatibility', labelKey: 'pulsar.pol.schemaCompatibility' },
      { key: 'schemaValidationEnforced', labelKey: 'pulsar.pol.schemaValidationEnforced' },
    ],
  },
  {
    titleKey: 'pulsar.pol.section.cluster',
    keys: [
      { key: 'replicationClusters', labelKey: 'pulsar.pol.replicationClusters' },
      { key: 'subscriptionAuthMode', labelKey: 'pulsar.pol.subscriptionAuthMode' },
    ],
  },
]

const BACKLOG_POLICIES = ['producer_request_hold', 'producer_exception', 'consumer_backlog_eviction']
const SCHEMA_STRATEGIES = [
  'ALWAYS_COMPATIBLE',
  'BACKWARD',
  'FORWARD',
  'FULL',
  'BACKWARD_TRANSITIVE',
  'FORWARD_TRANSITIVE',
  'FULL_TRANSITIVE',
  'AUTO_UPDATE_DISABLED',
]

const saved = ref<PolicyDraft | null>(null)
const draft = ref<PolicyDraft | null>(null)
const loading = ref(false)
const error = ref('')
const applying = ref<PolKey | null>(null)
const clusters = ref<string[]>([])
const deleting = ref(false)

function toDraft(p: PulsarNamespacePolicies): PolicyDraft {
  const { backlogQuotaLimitBytes, ...rest } = p
  return { ...rest, backlogQuotaLimitMb: backlogQuotaLimitBytes / 1048576 }
}

async function load() {
  if (!props.sessionId || loading.value) return
  loading.value = true
  error.value = ''
  try {
    const p = await PulsarGetNamespacePolicies(props.sessionId, props.tenant, props.namespace)
    saved.value = p ? toDraft(p) : null
    draft.value = p ? toDraft(p) : null
  } catch (e) {
    error.value = String((e as any)?.message || e)
  } finally {
    loading.value = false
  }
}

// The value one policy sends to the broker.
function valueOf(key: PolKey, d: PolicyDraft): string {
  switch (key) {
    case 'retention':
      return JSON.stringify({ retentionTimeMinutes: d.retentionTimeMinutes ?? 0, retentionSizeMb: d.retentionSizeMb ?? 0 })
    case 'messageTtl':
      return JSON.stringify(d.messageTtlSeconds ?? 0)
    case 'backlogQuota':
      return JSON.stringify({ limitBytes: Math.round((d.backlogQuotaLimitMb ?? 0) * 1048576), policy: d.backlogQuotaPolicy })
    case 'deduplication':
      return JSON.stringify(!!d.deduplication)
    case 'maxProducersPerTopic':
      return JSON.stringify(d.maxProducersPerTopic ?? 0)
    case 'maxConsumersPerTopic':
      return JSON.stringify(d.maxConsumersPerTopic ?? 0)
    case 'maxConsumersPerSubscription':
      return JSON.stringify(d.maxConsumersPerSubscription ?? 0)
    case 'dispatchRate':
      return JSON.stringify({
        dispatchMsgRate: d.dispatchMsgRate ?? -1,
        dispatchByteRate: d.dispatchByteRate ?? -1,
        dispatchPeriodSeconds: d.dispatchPeriodSeconds ?? 1,
      })
    case 'schemaCompatibility':
      return JSON.stringify(d.schemaCompatibility ?? 'ALWAYS_COMPATIBLE')
    case 'schemaValidationEnforced':
      return JSON.stringify(!!d.schemaValidationEnforced)
    case 'replicationClusters':
      return JSON.stringify(d.replicationClusters ?? [])
    case 'subscriptionAuthMode':
      return JSON.stringify(d.subscriptionAuthMode || 'None')
  }
}

// The form fields one policy owns.
function fieldsOf(key: PolKey, d: PolicyDraft): Partial<PolicyDraft> {
  switch (key) {
    case 'retention':
      return { retentionTimeMinutes: d.retentionTimeMinutes, retentionSizeMb: d.retentionSizeMb }
    case 'messageTtl':
      return { messageTtlSeconds: d.messageTtlSeconds }
    case 'backlogQuota':
      return { backlogQuotaLimitMb: d.backlogQuotaLimitMb, backlogQuotaPolicy: d.backlogQuotaPolicy }
    case 'deduplication':
      return { deduplication: d.deduplication }
    case 'maxProducersPerTopic':
      return { maxProducersPerTopic: d.maxProducersPerTopic }
    case 'maxConsumersPerTopic':
      return { maxConsumersPerTopic: d.maxConsumersPerTopic }
    case 'maxConsumersPerSubscription':
      return { maxConsumersPerSubscription: d.maxConsumersPerSubscription }
    case 'dispatchRate':
      return { dispatchMsgRate: d.dispatchMsgRate, dispatchByteRate: d.dispatchByteRate, dispatchPeriodSeconds: d.dispatchPeriodSeconds }
    case 'schemaCompatibility':
      return { schemaCompatibility: d.schemaCompatibility }
    case 'schemaValidationEnforced':
      return { schemaValidationEnforced: d.schemaValidationEnforced }
    case 'replicationClusters':
      return { replicationClusters: [...(d.replicationClusters ?? [])] }
    case 'subscriptionAuthMode':
      return { subscriptionAuthMode: d.subscriptionAuthMode }
  }
}

function dirty(key: PolKey): boolean {
  if (!draft.value || !saved.value) return false
  return valueOf(key, draft.value) !== valueOf(key, saved.value)
}

async function apply(key: PolKey) {
  if (!draft.value || !saved.value || applying.value) return
  applying.value = key
  try {
    await PulsarSetNamespacePolicy(props.sessionId, props.tenant, props.namespace, key, valueOf(key, draft.value))
    // Only the applied policy becomes "saved"; edits pending on other rows
    // are kept.
    saved.value = { ...saved.value, ...fieldsOf(key, draft.value) } as PolicyDraft
    msg.success(t('pulsar.pol.applied'))
  } catch (e) {
    msg.error(String((e as any)?.message || e))
  } finally {
    applying.value = null
  }
}

// Only an empty namespace can be deleted; the broker refuses one that still
// has topics.
async function removeNamespace() {
  try {
    await ElMessageBox.confirm(
      t('pulsar.deleteNamespaceConfirm', { name: `${props.tenant}/${props.namespace}` }),
      t('pulsar.deleteNamespace'),
      {
        type: 'warning',
        confirmButtonText: t('common.confirm'),
        cancelButtonText: t('common.cancel'),
        confirmButtonClass: 'el-button--danger',
      },
    )
  } catch (_) {
    return
  }
  deleting.value = true
  try {
    await PulsarDeleteNamespace(props.sessionId, props.tenant, props.namespace)
    msg.success(t('pulsar.deleteNamespaceDone'))
    emit('deleted')
  } catch (e) {
    msg.error(String((e as any)?.message || e))
  } finally {
    deleting.value = false
  }
}

onMounted(async () => {
  await load()
  try {
    clusters.value = (await PulsarListClusters(props.sessionId)) ?? []
  } catch (_) {
    clusters.value = []
  }
})

defineExpose({ load })
</script>

<style scoped>
.pn-pol {
  flex: 1;
  overflow-y: auto;
  padding-right: 4px;
}

.pn-pol-error {
  font-size: 12px;
  color: var(--error);
  padding: 4px 8px;
  border: 1px solid var(--error);
  border-radius: 4px;
}

.pn-pol-hint {
  font-size: 12px;
  color: var(--text-secondary);
  padding: 12px 0;
}

.pn-pol-section {
  margin-bottom: 14px;
}

.pn-pol-section-title {
  font-size: 12px;
  font-weight: 600;
  padding: 6px 0;
  border-bottom: 1px solid var(--border-subtle);
}

.pn-pol-row {
  display: grid;
  grid-template-columns: 180px 1fr auto;
  align-items: center;
  gap: 12px;
  padding: 8px 0;
  border-bottom: 1px solid var(--border-subtle);
}

.pn-pol-label {
  font-size: 12px;
  overflow-wrap: anywhere;
}

.pn-pol-control {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.pn-num {
  width: 120px;
}

.pn-num-sm {
  width: 90px;
}

.pn-select {
  width: 200px;
}

.pn-select-wide {
  width: 100%;
  min-width: 220px;
}

.pn-unit,
.pn-hint {
  font-size: 12px;
  color: var(--text-secondary);
}

.pn-pol-danger {
  margin-top: 14px;
  padding-top: 10px;
  border-top: 1px solid var(--error);
}

.pn-pol-danger-title {
  margin-bottom: 8px;
  font-size: 12px;
  font-weight: 600;
  color: var(--error);
}
</style>
