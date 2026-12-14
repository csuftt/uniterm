<template>
  <div class="ptc-panel">
    <div v-if="error" class="ptc-error">{{ error }}</div>
    <div v-if="!info && loading" class="ptc-hint">{{ t('pulsar.pol.loading') }}</div>

    <template v-if="info">
      <div class="ptc-section">
        <div class="ptc-section-title">{{ t('pulsar.tenant.clusters') }}</div>
        <div class="ptc-label">{{ t('pulsar.create.allowedClusters') }}</div>
        <div class="ptc-hint">{{ t('pulsar.tenant.allowedClustersHint') }}</div>
        <el-select
          :model-value="info.allowedClusters"
          multiple
          filterable
          :loading="saving"
          :disabled="saving"
          class="ptc-select"
          @change="saveClusters"
        >
          <el-option v-for="c in clusters" :key="c" :label="c" :value="c" />
        </el-select>
      </div>

      <div class="ptc-section">
        <div class="ptc-section-title">{{ t('pulsar.tenant.permissions') }}</div>
        <div class="ptc-label">{{ t('pulsar.create.adminRoles') }}</div>
        <div class="ptc-hint">{{ t('pulsar.tenant.adminRolesHint') }}</div>
        <div class="ptc-tags">
          <el-tag v-for="role in info.adminRoles" :key="role" closable :disable-transitions="true" @close="removeRole(role)">
            {{ role }}
          </el-tag>
          <el-input
            v-if="roleInput"
            ref="roleInputRef"
            v-model="newRole"
            size="small"
            class="ptc-role-input"
            :placeholder="t('pulsar.tenant.rolePlaceholder')"
            @keyup.enter="addRole"
            @blur="addRole"
          />
          <button v-else class="btn btn-default btn-sm" :disabled="saving" @click="showRoleInput">
            <Plus :size="'0.875rem'" style="margin-right: 4px" />{{ t('pulsar.tenant.newRole') }}
          </button>
        </div>
      </div>

      <div class="ptc-section ptc-danger">
        <div class="ptc-section-title danger">{{ t('pulsar.tenant.dangerZone') }}</div>
        <el-button type="danger" size="small" :disabled="deleting" @click="removeTenant">{{ t('pulsar.tenant.deleteTenant') }}</el-button>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
// Tenant configuration (the tenant tab's Configuration sub-tab): the
// clusters the tenant may use, its admin roles, and deleting the tenant.
// The broker stores roles and clusters as one TenantInfo, so every change
// resends both.
import { nextTick, ref, watch } from 'vue'
import { Plus } from '@lucide/vue'
import { ElMessageBox, type InputInstance } from 'element-plus'
import { PulsarDeleteTenant, PulsarGetTenantInfo, PulsarListClusters, PulsarUpdateTenant } from '../../bindings/github.com/ys-ll/uniterm/app'
import { useI18n } from '../i18n'
import { msg } from '../services/message'
import type { PulsarTenantInfo } from '../types/mq'

const props = defineProps<{ sessionId: string; tenant: string }>()
const emit = defineEmits<{ (e: 'deleted'): void }>()

const { t } = useI18n()
const errText = (e: unknown) => String((e as any)?.message || e)

const info = ref<PulsarTenantInfo | null>(null)
const clusters = ref<string[]>([])
const loading = ref(false)
const saving = ref(false)
const error = ref('')
const deleting = ref(false)
const roleInput = ref(false)
const newRole = ref('')
const roleInputRef = ref<InputInstance>()

async function load() {
  if (!props.sessionId || loading.value) return
  loading.value = true
  error.value = ''
  try {
    info.value = (await PulsarGetTenantInfo(props.sessionId, props.tenant)) ?? null
  } catch (e) {
    error.value = errText(e)
  } finally {
    loading.value = false
  }
}

// Sends the whole configuration; the form only takes the new value once the
// broker accepted it, so a refused change leaves the saved one on screen.
async function save(next: PulsarTenantInfo): Promise<void> {
  if (saving.value) return
  saving.value = true
  try {
    await PulsarUpdateTenant(props.sessionId, props.tenant, next.adminRoles, next.allowedClusters)
    info.value = next
    msg.success(t('pulsar.tenant.updated'))
  } catch (e) {
    msg.error(errText(e))
  } finally {
    saving.value = false
  }
}

function saveClusters(allowedClusters: string[]) {
  if (info.value) void save({ ...info.value, allowedClusters })
}

function removeRole(role: string) {
  if (info.value) void save({ ...info.value, adminRoles: info.value.adminRoles.filter((r) => r !== role) })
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
  if (!role || !info.value) return
  if (info.value.adminRoles.includes(role)) {
    msg.error(t('pulsar.tenant.roleExists'))
    return
  }
  void save({ ...info.value, adminRoles: [...info.value.adminRoles, role] })
}

async function removeTenant() {
  try {
    await ElMessageBox.confirm(t('pulsar.tenant.deleteTenantConfirm', { name: props.tenant }), t('pulsar.tenant.deleteTenant'), {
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
    await PulsarDeleteTenant(props.sessionId, props.tenant)
    msg.success(t('pulsar.tenant.deleted'))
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
  async (id, old) => {
    if (id && !old) {
      await load()
      try {
        clusters.value = (await PulsarListClusters(props.sessionId)) ?? []
      } catch (_) {
        clusters.value = []
      }
    }
  },
  { immediate: true },
)
</script>

<style scoped>
.ptc-panel {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 10px;
  min-height: 0;
  overflow-y: auto;
}

.ptc-error {
  font-size: 12px;
  color: var(--error);
  padding: 4px 8px;
  border: 1px solid var(--error);
  border-radius: 4px;
  flex-shrink: 0;
}

.ptc-hint {
  font-size: 12px;
  color: var(--text-secondary);
}

.ptc-section {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.ptc-danger {
  margin-top: 4px;
  padding-top: 10px;
  border-top: 1px solid var(--error);
}

/* The section is a flex column: without this the button stretches to its
   full width and its label ends up mid-panel. */
.ptc-danger .el-button {
  align-self: flex-start;
}

.ptc-section-title {
  font-size: 12px;
  font-weight: 600;
  padding-bottom: 4px;
  border-bottom: 1px solid var(--border-subtle);
}

.ptc-danger .ptc-section-title {
  border-bottom: none;
}

.ptc-section-title.danger {
  color: var(--error);
}

.ptc-label {
  font-size: 12px;
  margin-top: 4px;
}

.ptc-select {
  width: 420px;
  max-width: 100%;
}

.ptc-tags {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: 4px;
}

.ptc-role-input {
  width: 180px;
}
</style>
