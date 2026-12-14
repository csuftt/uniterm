<template>
  <el-dialog v-model="visible" :title="title" width="440px" append-to-body>
    <div class="pc-form">
      <template v-if="mode === 'tenant'">
        <div class="pc-field">
          <div class="pc-label">{{ t('pulsar.create.tenantName') }}</div>
          <el-input v-model="form.name" @keyup.enter="submit" />
        </div>
        <div class="pc-field">
          <div class="pc-label">{{ t('pulsar.create.allowedClusters') }}</div>
          <el-select v-model="form.clusters" multiple style="width: 100%">
            <el-option v-for="c in clusters" :key="c" :label="c" :value="c" />
          </el-select>
        </div>
        <div class="pc-field">
          <div class="pc-label">{{ t('pulsar.create.adminRoles') }}</div>
          <el-input v-model="form.roles" :placeholder="t('pulsar.create.adminRolesPlaceholder')" />
        </div>
      </template>

      <template v-else-if="mode === 'namespace'">
        <div class="pc-field">
          <div class="pc-label">{{ t('pulsar.create.tenant') }}</div>
          <el-select v-model="form.tenant" filterable style="width: 100%">
            <el-option v-for="tn in props.tenants" :key="tn" :label="tn" :value="tn" />
          </el-select>
        </div>
        <div class="pc-field">
          <div class="pc-label">{{ t('pulsar.create.namespaceName') }}</div>
          <el-input v-model="form.name" @keyup.enter="submit" />
        </div>
      </template>

      <template v-else>
        <div class="pc-field">
          <div class="pc-label">{{ t('pulsar.create.tenant') }}</div>
          <el-select v-model="form.tenant" filterable style="width: 100%" @change="form.namespace = ''">
            <el-option v-for="tn in props.tenants" :key="tn" :label="tn" :value="tn" />
          </el-select>
        </div>
        <div class="pc-field">
          <div class="pc-label">{{ t('pulsar.create.namespace') }}</div>
          <el-select v-model="form.namespace" filterable style="width: 100%">
            <el-option v-for="ns in namespaceOptions" :key="ns" :label="ns" :value="ns" />
          </el-select>
        </div>
        <div class="pc-field">
          <div class="pc-label">{{ t('pulsar.create.domain') }}</div>
          <el-radio-group v-model="form.domain">
            <el-radio value="persistent">{{ t('pulsar.create.persistent') }}</el-radio>
            <el-radio value="non-persistent">{{ t('pulsar.create.nonPersistent') }}</el-radio>
          </el-radio-group>
        </div>
        <div class="pc-field">
          <div class="pc-label">{{ t('pulsar.create.topicName') }}</div>
          <el-input v-model="form.name" @keyup.enter="submit" />
        </div>
        <div class="pc-field">
          <div class="pc-label">{{ t('pulsar.create.partitions') }}</div>
          <el-input-number v-model="form.partitions" :min="0" :max="10000" controls-position="right" style="width: 160px" />
          <div class="pc-hint">{{ t('pulsar.create.partitionsHint') }}</div>
        </div>
      </template>
    </div>
    <template #footer>
      <el-button @click="visible = false">{{ t('common.cancel') }}</el-button>
      <el-button type="primary" :loading="submitting" @click="submit">{{ t('pulsar.create.submit') }}</el-button>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
// Create tenant / namespace / topic. One dialog, three shapes; the host
// opens it with open(mode, preset) and reloads its tree on `created`.
import { computed, reactive, ref } from 'vue'
import {
  PulsarCreateNamespace,
  PulsarCreateTenant,
  PulsarCreateTopic,
  PulsarListClusters,
} from '../../bindings/github.com/ys-ll/uniterm/app'
import { useI18n } from '../i18n'
import { msg } from '../services/message'
import type { PulsarCreatedResource } from '../types/mq'

const props = defineProps<{ sessionId: string; tenants: string[]; namespaceMap: Record<string, string[]> }>()
const emit = defineEmits<{ (e: 'created', resource: PulsarCreatedResource): void }>()

const { t } = useI18n()

type Mode = PulsarCreatedResource['mode']

const mode = ref<Mode>('tenant')
const visible = ref(false)
const submitting = ref(false)
const clusters = ref<string[]>([])
const form = reactive({
  name: '',
  tenant: '',
  namespace: '',
  domain: 'persistent' as 'persistent' | 'non-persistent',
  partitions: 3,
  clusters: [] as string[],
  roles: '',
})

const TITLES: Record<Mode, string> = {
  tenant: 'pulsar.newTenant',
  namespace: 'pulsar.newNamespace',
  topic: 'pulsar.newTopic',
}
const title = computed(() => t(TITLES[mode.value]))
const namespaceOptions = computed(() => props.namespaceMap[form.tenant] ?? [])

function open(next: Mode, preset?: { tenant?: string; namespace?: string }) {
  mode.value = next
  form.name = ''
  form.tenant = preset?.tenant ?? ''
  form.namespace = preset?.namespace ?? ''
  form.partitions = 3
  visible.value = true
  if (next === 'tenant') {
    form.clusters = []
    form.roles = ''
    PulsarListClusters(props.sessionId)
      .then((list: string[]) => { clusters.value = list ?? [] })
      .catch(() => { clusters.value = [] })
  }
}

async function submit() {
  if (submitting.value) return
  const name = form.name.trim()
  if (!name) {
    msg.error(t('pulsar.create.nameRequired'))
    return
  }
  if (!/^[A-Za-z0-9][A-Za-z0-9_.-]*$/.test(name)) {
    msg.error(t('pulsar.create.nameInvalid'))
    return
  }
  if (mode.value === 'tenant' && form.clusters.length === 0) {
    msg.error(t('pulsar.create.clustersRequired'))
    return
  }
  if (mode.value !== 'tenant' && !form.tenant) {
    msg.error(t('pulsar.create.tenantRequired'))
    return
  }
  if (mode.value === 'topic' && !form.namespace) {
    msg.error(t('pulsar.create.namespaceRequired'))
    return
  }

  submitting.value = true
  try {
    let resource: PulsarCreatedResource
    if (mode.value === 'tenant') {
      const roles = form.roles.split(',').map((s: string) => s.trim()).filter(Boolean)
      await PulsarCreateTenant(props.sessionId, name, roles, form.clusters)
      resource = { mode: 'tenant', tenant: name }
    } else if (mode.value === 'namespace') {
      await PulsarCreateNamespace(props.sessionId, form.tenant, name)
      resource = { mode: 'namespace', tenant: form.tenant, namespace: name }
    } else {
      await PulsarCreateTopic(props.sessionId, form.domain, form.tenant, form.namespace, name, form.partitions)
      resource = {
        mode: 'topic',
        tenant: form.tenant,
        namespace: form.namespace,
        topic: { name, persistent: form.domain === 'persistent', partitioned: form.partitions > 0, partitions: form.partitions },
      }
    }
    visible.value = false
    msg.success(t('pulsar.create.done'))
    emit('created', resource)
  } catch (e) {
    msg.error(String((e as any)?.message || e))
  } finally {
    submitting.value = false
  }
}

defineExpose({ open })
</script>

<style scoped>
.pc-form {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.pc-field {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.pc-label {
  font-size: 12px;
  color: var(--text-secondary);
}

.pc-hint {
  font-size: 12px;
  color: var(--text-secondary);
}
</style>
