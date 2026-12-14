<template>
  <div class="ptp-panel">
    <div v-if="error" class="ptp-error">{{ error }}</div>
    <div v-if="!loaded && loading" class="ptp-hint">{{ t('pulsar.pol.loading') }}</div>

    <div v-if="loaded" class="ptp-section">
      <div class="ptp-section-title">{{ t('pulsar.topic.auth') }}</div>
      <div class="ptp-hint">{{ t('pulsar.topic.authHint') }}</div>
      <!-- One row per role: what it may do on this topic, and revoke -->
      <div v-for="role in roles" :key="role" class="ptp-role">
        <span class="ptp-role-name mono">{{ role }}</span>
        <el-select
          :model-value="perms[role] ?? []"
          multiple
          size="small"
          class="ptp-actions"
          :placeholder="t('pulsar.topic.actionsPlaceholder')"
          :disabled="saving !== ''"
          @change="(actions: string[]) => saveActions(role, actions)"
        >
          <el-option v-for="a in ACTIONS" :key="a" :label="t(`pulsar.topic.action.${a}`)" :value="a" />
        </el-select>
        <el-button size="small" link type="danger" :disabled="saving !== ''" @click="revoke(role)">{{ t('pulsar.topic.revoke') }}</el-button>
      </div>
      <div class="ptp-role">
        <el-input
          v-if="roleInput"
          ref="roleInputRef"
          v-model="newRole"
          size="small"
          class="ptp-new-role"
          :placeholder="t('pulsar.topic.rolePlaceholder')"
          @keyup.enter="addRole"
          @blur="addRole"
        />
        <button v-else class="btn btn-default btn-sm" :disabled="saving !== ''" @click="showRoleInput">
          <Plus :size="'0.875rem'" style="margin-right: 4px" />{{ t('pulsar.topic.addRole') }}
        </button>
      </div>
    </div>

    <div class="ptp-danger">
      <div class="ptp-danger-title">{{ t('pulsar.dangerZone') }}</div>
      <el-button type="danger" size="small" :disabled="deleting" @click="removeTopic">{{ t('pulsar.topic.deleteTopic') }}</el-button>
    </div>
  </div>
</template>

<script setup lang="ts">
// Topic policies (the topic tab's Policies sub-tab): which roles may do what
// on the topic, and deleting the topic. A role is added with no access and
// takes its actions from the row's select; every change goes to the broker at
// once. The broker lists the namespace-level roles next to the topic's own —
// those can only be revoked on the namespace.
import { computed, nextTick, ref, watch } from 'vue'
import { Plus } from '@lucide/vue'
import { ElMessageBox, type InputInstance } from 'element-plus'
import {
  PulsarDeleteTopic,
  PulsarGetTopicPermissions,
  PulsarGrantTopicPermission,
  PulsarRevokeTopicPermission,
} from '../../bindings/github.com/ys-ll/uniterm/app'
import { useI18n } from '../i18n'
import { msg } from '../services/message'

const props = defineProps<{
  sessionId: string
  tenant: string
  namespace: string
  topic: string
  persistent: boolean
  partitioned: boolean
  partitions: number
}>()
const emit = defineEmits<{ (e: 'deleted'): void }>()

const { t } = useI18n()
const errText = (e: unknown) => String((e as any)?.message || e)

const ACTIONS = ['produce', 'consume', 'functions']

const perms = ref<Record<string, string[]>>({})
const loaded = ref(false)
const loading = ref(false)
const error = ref('')
// The role whose change is in flight; it disables the rows until it settles.
const saving = ref('')
const deleting = ref(false)
const roleInput = ref(false)
const newRole = ref('')
const roleInputRef = ref<InputInstance>()

const domain = computed(() => (props.persistent ? 'persistent' : 'non-persistent'))
const roles = computed(() => Object.keys(perms.value).sort((a, b) => a.localeCompare(b)))

async function load() {
  if (!props.sessionId || loading.value) return
  loading.value = true
  error.value = ''
  try {
    perms.value = (await PulsarGetTopicPermissions(props.sessionId, domain.value, props.tenant, props.namespace, props.topic)) ?? {}
    loaded.value = true
  } catch (e) {
    error.value = errText(e)
  } finally {
    loading.value = false
  }
}

// Sends a role's whole set of actions; the row only takes them once the
// broker accepted, so a refused change leaves the saved ones on screen.
async function grant(role: string, actions: string[], done: string): Promise<void> {
  if (saving.value) return
  saving.value = role
  try {
    await PulsarGrantTopicPermission(props.sessionId, domain.value, props.tenant, props.namespace, props.topic, role, actions)
    perms.value = { ...perms.value, [role]: actions }
    msg.success(done)
  } catch (e) {
    msg.error(errText(e))
  } finally {
    saving.value = ''
  }
}

function saveActions(role: string, actions: string[]) {
  void grant(role, actions, t('pulsar.topic.saved'))
}

function showRoleInput() {
  roleInput.value = true
  nextTick(() => roleInputRef.value?.focus())
}

// Enter and blur both land here; the second call finds the input already
// closed and does nothing.
function addRole() {
  const role = newRole.value.trim()
  roleInput.value = false
  newRole.value = ''
  if (!role) return
  if (perms.value[role]) {
    msg.error(t('pulsar.topic.roleExists'))
    return
  }
  void grant(role, [], t('pulsar.topic.saved'))
}

// Revoking cuts producers and consumers using the role off at once.
async function revoke(role: string) {
  if (saving.value) return
  try {
    await ElMessageBox.confirm(t('pulsar.topic.revokeConfirm', { role, name: props.topic }), t('pulsar.topic.revoke'), {
      type: 'warning',
      confirmButtonText: t('common.confirm'),
      cancelButtonText: t('common.cancel'),
      confirmButtonClass: 'el-button--danger',
    })
  } catch (_) {
    return
  }
  saving.value = role
  try {
    await PulsarRevokeTopicPermission(props.sessionId, domain.value, props.tenant, props.namespace, props.topic, role)
    const next = { ...perms.value }
    delete next[role]
    perms.value = next
    msg.success(t('pulsar.topic.revoked'))
  } catch (e) {
    msg.error(errText(e))
  } finally {
    saving.value = ''
  }
}

async function removeTopic() {
  const name = props.topic
  const message = props.partitioned
    ? t('pulsar.topic.deleteConfirmPartitioned', { name, partitions: props.partitions })
    : t('pulsar.topic.deleteConfirm', { name })
  try {
    await ElMessageBox.confirm(message, t('pulsar.topic.deleteTopic'), {
      type: 'warning',
      confirmButtonText: t('common.confirm'),
      cancelButtonText: t('common.cancel'),
      confirmButtonClass: 'el-button--danger',
    })
  } catch (_) {
    return
  }
  deleting.value = true
  try {
    await PulsarDeleteTopic(props.sessionId, domain.value, props.tenant, props.namespace, name, props.partitioned)
    msg.success(t('pulsar.topic.deleted'))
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
</script>

<style scoped>
.ptp-panel {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 10px;
  min-height: 0;
  overflow-y: auto;
}

.ptp-error {
  font-size: 12px;
  color: var(--error);
  padding: 4px 8px;
  border: 1px solid var(--error);
  border-radius: 4px;
  flex-shrink: 0;
}

.ptp-hint {
  font-size: 12px;
  color: var(--text-secondary);
}

.ptp-section {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.ptp-section-title {
  font-size: 12px;
  font-weight: 600;
  padding-bottom: 6px;
  border-bottom: 1px solid var(--border-subtle);
}

.ptp-role {
  display: flex;
  align-items: center;
  gap: 8px;
}

.ptp-role-name {
  width: 180px;
  font-size: 12px;
  overflow-wrap: anywhere;
}

.ptp-actions {
  width: 280px;
}

.ptp-new-role {
  width: 200px;
}

.ptp-danger {
  margin-top: 4px;
  padding-top: 10px;
  border-top: 1px solid var(--error);
}

.ptp-danger-title {
  margin-bottom: 8px;
  font-size: 12px;
  font-weight: 600;
  color: var(--error);
}

.mono {
  font-family: var(--font-mono, ui-monospace, monospace);
}
</style>
