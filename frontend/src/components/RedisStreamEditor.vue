<script setup lang="ts">
// Stream editor (ARDM-style): the stream's entries oldest first in pages,
// each entry showing its fields; add / delete entries; the consumer groups
// with their consumers. Edits apply immediately — there is no "save".
import { ref, computed, watch, onMounted } from 'vue'
import { ElMessageBox } from 'element-plus'
import { Plus, Trash2, Users } from '@lucide/vue'
import {
  RedisStreamRange, RedisStreamGroups, RedisStreamConsumers,
  RedisStreamAdd, RedisStreamDeleteEntry, RedisStreamGroupCreate, RedisStreamGroupDestroy,
} from '../../bindings/github.com/ys-ll/uniterm/app'
import { useI18n } from '../i18n'
import { msg } from '../services/message'
import RedisCollectionBar from './RedisCollectionBar.vue'

interface FieldEntry { field: string; value: string }
interface StreamEntry { id: string; fields: FieldEntry[] }
interface StreamGroup { name: string; consumers: number; pending: number; lastDeliveredId: string; lag: number }
interface StreamConsumer { name: string; pending: number; idleMs: number }

const props = defineProps<{ sessionId: string; keyName: string }>()
const { t } = useI18n()

const PAGE = 100
const entries = ref<StreamEntry[]>([])
const total = ref(0)
const next = ref('')
const done = ref(false)
const loading = ref(false)
const search = ref('')
const filter = ref('') // applied filter; a stream cannot be filtered server-side

// The filter narrows the loaded entries only.
const shown = computed(() => {
  const f = filter.value.trim().toLowerCase()
  if (!f) return entries.value
  return entries.value.filter(e =>
    e.id.toLowerCase().includes(f) ||
    e.fields.some(x => x.field.toLowerCase().includes(f) || x.value.toLowerCase().includes(f)))
})

const clip = (v: string) => (v.length > 160 ? v.slice(0, 160) + '…' : v)
const idleText = (ms: number) => (ms < 1000 ? `${ms} ms` : ms < 3600000 ? `${Math.round(ms / 1000)} s` : `${Math.round(ms / 3600000)} h`)

async function loadPage(reset: boolean) {
  if (reset) {
    entries.value = []
    next.value = ''
    done.value = false
  }
  if (loading.value) return
  loading.value = true
  try {
    const page = await RedisStreamRange(props.sessionId, props.keyName, next.value, PAGE)
    entries.value.push(...(page.entries || []))
    total.value = Number(page.total || 0)
    next.value = page.next || ''
    done.value = !!page.done
  } catch (e: any) {
    msg.error(`${e?.message || e}`)
  } finally {
    loading.value = false
  }
}

// ── add / delete entries ─────────────────────────────────────────────────
const addOpen = ref(false)
const addId = ref('')
const addFields = ref('{\n  "field": "value"\n}')

function openAdd() {
  addId.value = ''
  addFields.value = '{\n  "field": "value"\n}'
  addOpen.value = true
}

async function onAdd() {
  let parsed: unknown
  try {
    parsed = JSON.parse(addFields.value)
  } catch {
    msg.warning(t('redis.streamBadJson'))
    return
  }
  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed) || Object.keys(parsed as object).length === 0) {
    msg.warning(t('redis.streamBadJson'))
    return
  }
  const fields = Object.entries(parsed as Record<string, unknown>).map(([field, value]) => ({
    field,
    value: typeof value === 'string' ? value : JSON.stringify(value),
  }))
  try {
    await RedisStreamAdd(props.sessionId, props.keyName, addId.value.trim(), fields)
    addOpen.value = false
    msg.success(t('redis.saved'))
    await loadPage(true)
  } catch (e: any) {
    msg.error(`${e?.message || e}`)
  }
}

async function removeEntry(id: string) {
  try {
    await ElMessageBox.confirm(t('redis.streamDeleteConfirm', { id }), t('common.delete'), {
      confirmButtonText: t('common.delete'), cancelButtonText: t('common.cancel'), type: 'warning',
    })
  } catch { return }
  try {
    await RedisStreamDeleteEntry(props.sessionId, props.keyName, id)
    entries.value = entries.value.filter(e => e.id !== id)
    total.value = Math.max(0, total.value - 1)
  } catch (e: any) {
    msg.error(`${e?.message || e}`)
  }
}

// ── consumer groups ──────────────────────────────────────────────────────
const groupsOpen = ref(false)
const groups = ref<StreamGroup[]>([])
const expandedGroup = ref('')
const consumers = ref<StreamConsumer[]>([])
const groupCreateOpen = ref(false)
const groupName = ref('')
const groupStart = ref('$')

async function loadGroups() {
  try {
    groups.value = (await RedisStreamGroups(props.sessionId, props.keyName)) || []
  } catch (e: any) {
    msg.error(`${e?.message || e}`)
  }
}

async function toggleGroups() {
  groupsOpen.value = !groupsOpen.value
  if (groupsOpen.value) await loadGroups()
}

async function toggleConsumers(name: string) {
  if (expandedGroup.value === name) {
    expandedGroup.value = ''
    return
  }
  try {
    consumers.value = (await RedisStreamConsumers(props.sessionId, props.keyName, name)) || []
    expandedGroup.value = name
  } catch (e: any) {
    msg.error(`${e?.message || e}`)
  }
}

function openCreateGroup() {
  groupName.value = ''
  groupStart.value = '$'
  groupCreateOpen.value = true
}

async function onCreateGroup() {
  const name = groupName.value.trim()
  if (!name) return
  try {
    await RedisStreamGroupCreate(props.sessionId, props.keyName, name, groupStart.value)
    groupCreateOpen.value = false
    msg.success(t('redis.saved'))
    await loadGroups()
  } catch (e: any) {
    msg.error(`${e?.message || e}`)
  }
}

async function onDestroyGroup(name: string) {
  try {
    await ElMessageBox.confirm(t('redis.streamDestroyConfirm', { name }), t('redis.streamDestroyGroup'), {
      confirmButtonText: t('common.delete'), cancelButtonText: t('common.cancel'), type: 'warning',
    })
  } catch { return }
  try {
    await RedisStreamGroupDestroy(props.sessionId, props.keyName, name)
    if (expandedGroup.value === name) expandedGroup.value = ''
    await loadGroups()
  } catch (e: any) {
    msg.error(`${e?.message || e}`)
  }
}

watch(() => props.keyName, () => {
  filter.value = ''
  search.value = ''
  groupsOpen.value = false
  expandedGroup.value = ''
  void loadPage(true)
  // The group count on the button must be right away, not only after the
  // panel was opened once (and not the previous key's count).
  void loadGroups()
})
onMounted(() => {
  void loadPage(true)
  void loadGroups()
})
</script>

<template>
  <div class="stream-editor">
    <RedisCollectionBar
      v-model:pattern="search"
      :total="total"
      :loaded="entries.length"
      :done="done"
      :loading="loading"
      @search="filter = search"
      @load-more="loadPage(false)"
    />

    <div class="stream-actions">
      <el-button size="small" @click="openAdd"><Plus :size="'0.875rem'" /> {{ t('redis.streamAdd') }}</el-button>
      <el-button size="small" :class="{ active: groupsOpen }" @click="toggleGroups">
        <Users :size="'0.875rem'" /> {{ t('redis.streamGroups') }} ({{ groups.length }})
      </el-button>
    </div>

    <div v-if="groupsOpen" class="stream-groups">
      <div class="stream-groups-head">
        <span class="stream-section-title">{{ t('redis.streamGroups') }}</span>
        <span style="flex: 1" />
        <el-button size="small" @click="openCreateGroup">{{ t('redis.streamCreateGroup') }}</el-button>
      </div>
      <div v-if="groups.length === 0" class="stream-muted stream-pad">{{ t('redis.streamNoGroups') }}</div>
      <table v-else class="stream-table">
        <thead>
          <tr>
            <th>{{ t('redis.streamGroupName') }}</th>
            <th>{{ t('redis.streamGroupConsumers') }}</th>
            <th>{{ t('redis.streamGroupPending') }}</th>
            <th>{{ t('redis.streamGroupLastId') }}</th>
            <th>{{ t('redis.streamGroupLag') }}</th>
            <th />
          </tr>
        </thead>
        <tbody>
          <template v-for="g in groups" :key="g.name">
            <tr>
              <td>{{ g.name }}</td>
              <td>{{ g.consumers }}</td>
              <td>{{ g.pending }}</td>
              <td><code>{{ g.lastDeliveredId }}</code></td>
              <td>{{ g.lag }}</td>
              <td class="stream-cell-actions">
                <button class="btn btn-ghost btn-sm" @click="toggleConsumers(g.name)">{{ t('redis.streamConsumers') }}</button>
                <button class="btn btn-ghost btn-sm danger" @click="onDestroyGroup(g.name)">{{ t('common.delete') }}</button>
              </td>
            </tr>
            <tr v-if="expandedGroup === g.name" class="stream-consumers-row">
              <td colspan="6">
                <div v-if="consumers.length === 0" class="stream-muted">{{ t('redis.streamNoGroups') }}</div>
                <table v-else class="stream-table stream-nested">
                  <thead>
                    <tr>
                      <th>{{ t('redis.streamConsumers') }}</th>
                      <th>{{ t('redis.streamGroupPending') }}</th>
                      <th>{{ t('redis.streamIdle') }}</th>
                    </tr>
                  </thead>
                  <tbody>
                    <tr v-for="c in consumers" :key="c.name">
                      <td>{{ c.name }}</td>
                      <td>{{ c.pending }}</td>
                      <td>{{ idleText(c.idleMs) }}</td>
                    </tr>
                  </tbody>
                </table>
              </td>
            </tr>
          </template>
        </tbody>
      </table>
    </div>

    <div class="stream-body">
      <el-table :data="shown" size="small" max-height="58vh">
        <el-table-column :label="t('redis.streamId')" width="175">
          <template #default="{ row }"><code class="stream-id">{{ row.id }}</code></template>
        </el-table-column>
        <el-table-column :label="t('redis.streamFields')" min-width="300">
          <template #default="{ row }">
            <div v-for="f in row.fields" :key="f.field" class="stream-field">
              <span class="stream-field-name">{{ f.field }}</span>
              <span class="stream-field-value" :title="f.value">{{ clip(f.value) }}</span>
            </div>
            <span v-if="row.fields.length === 0" class="stream-muted">—</span>
          </template>
        </el-table-column>
        <el-table-column :width="50">
          <template #default="{ row }">
            <button class="btn btn-ghost btn-icon btn-sm danger" :title="t('common.delete')" @click="removeEntry(row.id)">
              <Trash2 :size="'0.875rem'" />
            </button>
          </template>
        </el-table-column>
      </el-table>
    </div>

    <el-dialog v-model="addOpen" :title="t('redis.streamAdd')" width="32rem" append-to-body>
      <el-form label-width="6rem">
        <el-form-item :label="t('redis.streamAddId')">
          <el-input v-model="addId" :placeholder="t('redis.streamAddIdHint')" />
        </el-form-item>
        <el-form-item :label="t('redis.streamAddFields')">
          <el-input v-model="addFields" type="textarea" :rows="6" class="stream-mono" />
        </el-form-item>
      </el-form>
      <template #footer>
        <button class="btn btn-default btn-sm" @click="addOpen = false">{{ t('common.cancel') }}</button>
        <button class="btn btn-primary btn-sm" @click="onAdd">{{ t('common.confirm') }}</button>
      </template>
    </el-dialog>

    <el-dialog v-model="groupCreateOpen" :title="t('redis.streamCreateGroup')" width="28rem" append-to-body>
      <el-form label-width="6rem">
        <el-form-item :label="t('redis.streamGroupName')">
          <el-input v-model="groupName" />
        </el-form-item>
        <el-form-item :label="t('redis.streamGroupStart')">
          <el-radio-group v-model="groupStart">
            <el-radio value="$">{{ t('redis.streamGroupStartNew') }}</el-radio>
            <el-radio value="0">{{ t('redis.streamGroupStartAll') }}</el-radio>
          </el-radio-group>
        </el-form-item>
      </el-form>
      <template #footer>
        <button class="btn btn-default btn-sm" @click="groupCreateOpen = false">{{ t('common.cancel') }}</button>
        <button class="btn btn-primary btn-sm" :disabled="!groupName.trim()" @click="onCreateGroup">{{ t('common.confirm') }}</button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.stream-editor {
  display: flex;
  flex-direction: column;
  gap: 0.4rem;
  min-height: 0;
}
.stream-actions {
  display: flex;
  gap: 0.5rem;
}
.stream-groups {
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-sm);
  background: var(--bg-elevated);
  padding: 0.5rem 0.65rem;
  max-height: 16rem;
  overflow: auto;
}
.stream-groups-head {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  margin-bottom: 0.35rem;
}
.stream-section-title {
  font-family: var(--font-ui);
  font-size: 0.8125rem;
  font-weight: 600;
  color: var(--text-primary);
}
.stream-table {
  width: 100%;
  border-collapse: collapse;
  font-family: var(--font-ui);
  font-size: 0.75rem;
  color: var(--text-primary);
}
.stream-table th {
  text-align: left;
  color: var(--text-muted);
  font-weight: 500;
  padding: 0.15rem 0.6rem 0.15rem 0;
  white-space: nowrap;
}
.stream-table td {
  border-top: 1px solid var(--border-subtle);
  padding: 0.22rem 0.6rem 0.22rem 0;
  vertical-align: top;
}
.stream-table code {
  font-family: var(--font-mono, monospace);
}
.stream-nested {
  margin-top: 0.2rem;
}
.stream-nested td,
.stream-nested th {
  padding-left: 0.75rem;
}
.stream-cell-actions {
  white-space: nowrap;
  text-align: right;
}
.stream-consumers-row td {
  background: var(--bg-base);
}
.stream-body {
  min-height: 8rem;
}
.stream-id {
  font-family: var(--font-mono, monospace);
  font-size: 0.72rem;
}
.stream-field {
  display: flex;
  gap: 0.4rem;
  font-family: var(--font-mono, monospace);
  font-size: 0.72rem;
  line-height: 1.45;
}
.stream-field-name {
  color: var(--text-secondary);
  flex-shrink: 0;
}
.stream-field-name::after {
  content: ":";
}
.stream-field-value {
  color: var(--text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  user-select: text;
}
.stream-muted {
  color: var(--text-muted);
  font-family: var(--font-ui);
  font-size: 0.75rem;
}
.stream-pad {
  padding: 0.3rem 0;
}
.stream-mono :deep(textarea) {
  font-family: var(--font-mono, monospace);
  font-size: 0.75rem;
}
</style>
