<template>
  <!-- Backlog operation menu: opened by right-clicking a subscription row (a
       partition's, or a whole topic's), or by the row's ⋮ button. -->
  <div
    v-if="menu.visible"
    ref="menuEl"
    class="pulsar-ops-menu"
    :style="{ left: menu.x + 'px', top: menu.y + 'px' }"
  >
    <div class="ops-item" @click="choose('inspect')">{{ t('pulsar.ops.inspect') }}</div>
    <div class="ops-sep" />
    <div class="ops-item" @click="choose('skip')">{{ t('pulsar.ops.skip') }}</div>
    <div class="ops-item" @click="choose('expire')">{{ t('pulsar.ops.expire') }}</div>
    <div class="ops-item" @click="choose('clear')">{{ t('pulsar.ops.clear') }}</div>
    <div class="ops-item" @click="choose('reset')">{{ t('pulsar.ops.reset') }}</div>
    <div class="ops-sep" />
    <div class="ops-item danger" @click="choose('unsubscribe')">{{ t('pulsar.ops.unsubscribe') }}</div>
  </div>

  <!-- Reset cursor -->
  <el-dialog v-model="reset.visible" :title="t('pulsar.ops.reset')" width="440px" append-to-body>
    <div class="ops-target mono">{{ opsTarget(reset.ctx) }}</div>
    <el-radio-group v-model="reset.mode" class="ops-reset-modes">
      <el-radio-button value="time">{{ t('pulsar.ops.byTime') }}</el-radio-button>
      <el-radio-button value="position">{{ t('pulsar.ops.byPosition') }}</el-radio-button>
    </el-radio-group>
    <div class="ops-field">
      <template v-if="reset.mode === 'time'">
        <div class="ops-field-label">{{ t('pulsar.ops.resetToTime') }}</div>
        <el-date-picker v-model="reset.time" type="datetime" value-format="x" style="width: 100%" />
      </template>
      <template v-else>
        <div class="ops-field-label">{{ t('pulsar.ops.position') }}</div>
        <el-input v-model="reset.position" :placeholder="t('pulsar.ops.positionPlaceholder')" />
      </template>
    </div>
    <div v-if="reset.ctx?.wholeTopic" class="ops-hint">{{ t('pulsar.ops.resetHintAll', { partitions: reset.ctx.partitions ?? 0 }) }}</div>
    <div v-else class="ops-hint">{{ t('pulsar.ops.resetHint') }}</div>
    <template #footer>
      <el-button @click="reset.visible = false">{{ t('common.cancel') }}</el-button>
      <el-button type="primary" :loading="reset.submitting" @click="submitReset">{{ t('common.confirm') }}</el-button>
    </template>
  </el-dialog>

  <!-- New subscription -->
  <el-dialog v-model="create.visible" :title="t('pulsar.newSubscription')" width="440px" append-to-body>
    <div class="ops-target mono">{{ props.tenant }}/{{ props.namespace }}/{{ props.topic }}</div>
    <div class="ops-field">
      <div class="ops-field-label">{{ t('pulsar.sub.name') }}</div>
      <el-input v-model="create.name" :placeholder="t('pulsar.sub.namePlaceholder')" @keyup.enter="submitCreate" />
    </div>
    <div class="ops-field">
      <div class="ops-field-label">{{ t('pulsar.sub.initialPosition') }}</div>
      <el-radio-group v-model="create.position">
        <el-radio value="latest">{{ t('pulsar.sub.fromLatest') }}</el-radio>
        <el-radio value="earliest">{{ t('pulsar.sub.fromEarliest') }}</el-radio>
      </el-radio-group>
    </div>
    <div v-if="props.partitioned" class="ops-hint">{{ t('pulsar.sub.createPartitionedHint') }}</div>
    <template #footer>
      <el-button @click="create.visible = false">{{ t('common.cancel') }}</el-button>
      <el-button type="primary" :loading="create.submitting" @click="submitCreate">{{ t('common.confirm') }}</el-button>
    </template>
  </el-dialog>

  <!-- Inspect result -->
  <el-dialog
    v-model="inspect.visible"
    :title="t('pulsar.ops.inspectTitle', { sub: inspect.ctx?.subscription ?? '' })"
    width="780px"
    append-to-body
  >
    <div class="ops-inspect-bar">
      <el-input-number v-model="inspect.count" size="small" :min="1" :max="100" controls-position="right" style="width: 110px" />
      <el-button size="small" :loading="inspect.loading" @click="loadInspect">{{ t('common.refresh') }}</el-button>
    </div>
    <div v-if="inspect.error" class="ops-error">{{ inspect.error }}</div>
    <el-table v-loading="inspect.loading" :data="inspect.rows" size="small" max-height="440">
      <el-table-column type="expand">
        <template #default="{ row }">
          <div class="ops-inspect-detail">
            <div v-if="row.batchSize > 1" class="ops-hint">{{ t('pulsar.ops.batchNote', { n: row.batchSize }) }}</div>
            <pre class="ops-payload">{{ payloadText(row.payload) }}</pre>
            <div v-if="row.properties && Object.keys(row.properties).length" class="ops-props">
              <div v-for="(v, k) in row.properties" :key="k">
                <span class="mono">{{ k }}</span> = <span class="mono">{{ v }}</span>
              </div>
            </div>
          </div>
        </template>
      </el-table-column>
      <el-table-column v-if="inspect.wholeTopic" :label="t('pulsar.partition')" width="80">
        <template #default="{ row }">{{ row.partition }}</template>
      </el-table-column>
      <el-table-column :label="'#'" width="56" prop="position" />
      <el-table-column :label="t('pulsar.ops.messageId')" width="150">
        <template #default="{ row }"><span class="mono">{{ row.messageId }}</span></template>
      </el-table-column>
      <el-table-column :label="t('pulsar.timestampCol')" width="170">
        <template #default="{ row }">{{ fmtTime(row.publishTime) }}</template>
      </el-table-column>
      <el-table-column :label="t('pulsar.producerName')" min-width="120" show-overflow-tooltip>
        <template #default="{ row }">{{ row.producerName || '—' }}</template>
      </el-table-column>
      <el-table-column :label="t('pulsar.ops.payload')" min-width="240" show-overflow-tooltip>
        <template #default="{ row }">{{ base64ToText(row.payload) }}</template>
      </el-table-column>
    </el-table>
    <div v-if="inspect.loaded && !inspect.loading && !inspect.rows.length" class="ops-hint">
      {{ t('pulsar.ops.inspectEmpty') }}
    </div>
  </el-dialog>
</template>

<script setup lang="ts">
// Subscription backlog operations for the Pulsar panels, shared by the topic
// tab (a subscription row — the whole topic — and its per-partition sub-rows)
// and the partition tab. The host calls openMenu() from a row's right-click
// or ⋮ button and createSubscription() for a new subscription; every
// successful operation emits `done` so the host reloads. The backend applies
// an operation unconditionally — every destructive one is confirmed here
// first, naming the partitions it hits.
import { onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { ElMessageBox } from 'element-plus'
import {
  PulsarSubscriptionClearBacklog,
  PulsarSubscriptionCreate,
  PulsarSubscriptionExpire,
  PulsarSubscriptionPeek,
  PulsarSubscriptionPeekTopic,
  PulsarSubscriptionResetCursorByPosition,
  PulsarSubscriptionResetCursorByTime,
  PulsarSubscriptionSkip,
  PulsarSubscriptionUnsubscribe,
} from '../../bindings/github.com/ys-ll/uniterm/app'
import { useI18n } from '../i18n'
import { msg } from '../services/message'
import type { PulsarPartitionPeek, PulsarPeekedMessage, PulsarSubOpsAction, PulsarSubOpsCtx } from '../types/mq'
import { base64ToText, fmtCount, fmtTime } from '../utils/mqFormat'
import { prettyJson } from '../utils/redisValue'

const props = defineProps<{
  sessionId: string
  tenant: string
  namespace: string
  topic: string // base topic name (without a -partition-N suffix)
  domain: string
  partitioned: boolean
}>()
const emit = defineEmits<{ (e: 'done'): void }>()

const { t } = useI18n()
const errText = (e: unknown) => String((e as any)?.message || e)

// ---------- menu ----------

const menuEl = ref<HTMLElement>()
const menu = reactive({ visible: false, x: 0, y: 0, ctx: null as PulsarSubOpsCtx | null })

// Opens the menu at a click position (a right-click or the ⋮ button), kept
// inside the viewport.
function openMenu(e: MouseEvent, ctx: PulsarSubOpsCtx) {
  e.preventDefault()
  e.stopPropagation()
  menu.ctx = ctx
  menu.x = Math.max(8, Math.min(e.clientX, window.innerWidth - 190))
  menu.y = Math.max(8, Math.min(e.clientY, window.innerHeight - 240))
  menu.visible = true
}

function hideMenu() {
  menu.visible = false
}

function onDocDown(e: MouseEvent) {
  if (!menu.visible) return
  if (menuEl.value && e.target instanceof Node && menuEl.value.contains(e.target)) return
  hideMenu()
}

onMounted(() => {
  document.addEventListener('mousedown', onDocDown, true)
  // Scroll does not bubble; the capture listener catches it from the tables.
  window.addEventListener('scroll', hideMenu, true)
  window.addEventListener('blur', hideMenu)
  window.addEventListener('resize', hideMenu)
})

onBeforeUnmount(() => {
  document.removeEventListener('mousedown', onDocDown, true)
  window.removeEventListener('scroll', hideMenu, true)
  window.removeEventListener('blur', hideMenu)
  window.removeEventListener('resize', hideMenu)
})

async function choose(action: PulsarSubOpsAction) {
  const ctx = menu.ctx
  hideMenu()
  if (ctx) await run(action, ctx)
}

// ---------- prompts ----------

// The scope the prompts name: "subscription @ topic", plus the partition
// count when the target is the partitioned topic itself.
function opsTarget(ctx: PulsarSubOpsCtx | null): string {
  if (!ctx) return ''
  const target = `${ctx.subscription} @ ${ctx.topicName}`
  return ctx.wholeTopic ? `${target} · ${t('pulsar.ops.allPartitions', { partitions: ctx.partitions ?? 0 })}` : target
}

// The message of an operation on one partition, or its "...All" twin when the
// target is the partitioned topic: there the broker applies it to every
// partition, which the confirmation has to say.
function scopeText(base: string, ctx: PulsarSubOpsCtx, args: Record<string, unknown>): string {
  return t(ctx.wholeTopic ? `${base}All` : base, { ...args, partitions: ctx.partitions ?? 0 })
}

// A positive whole number up to max; null when the prompt was cancelled.
async function askCount(title: string, message: string, initial: number, max: number): Promise<number | null> {
  try {
    const { value } = await ElMessageBox.prompt(message, title, {
      inputValue: String(initial),
      inputValidator: (v: string) => (/^[1-9]\d{0,8}$/.test(v) && Number(v) <= max) || t('pulsar.ops.posIntMax', { max }),
      confirmButtonText: t('common.confirm'),
      cancelButtonText: t('common.cancel'),
    })
    return Number(value)
  } catch (_) {
    return null
  }
}

async function confirm(message: string, danger = false): Promise<boolean> {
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

function payloadText(b64: string): string {
  const text = base64ToText(b64)
  return prettyJson(text) ?? text
}

// ---------- actions ----------

async function run(action: PulsarSubOpsAction, ctx: PulsarSubOpsCtx) {
  const name = t(`pulsar.ops.${action}`)
  const target = { sub: ctx.subscription, topic: ctx.topicName }
  const backlog = fmtCount(ctx.backlog ?? 0)
  try {
    switch (action) {
      case 'inspect': {
        const n = await askCount(name, t('pulsar.ops.inspectPrompt'), 10, 100)
        if (n == null) return
        inspect.ctx = ctx
        inspect.wholeTopic = !!ctx.wholeTopic
        inspect.count = n
        inspect.visible = true
        await loadInspect()
        return
      }
      case 'skip': {
        const n = await askCount(name, scopeText('pulsar.ops.skipPrompt', ctx, { n: backlog }), ctx.backlog || 1, 1e9)
        if (n == null) return
        if (!(await confirm(scopeText('pulsar.ops.skipConfirm', ctx, { ...target, n: fmtCount(n) })))) return
        await PulsarSubscriptionSkip(props.sessionId, props.domain, props.tenant, props.namespace, ctx.topicName, ctx.subscription, n)
        break
      }
      case 'expire': {
        const minutes = await askCount(name, t('pulsar.ops.expirePrompt'), 5, 525600)
        if (minutes == null) return
        if (!(await confirm(scopeText('pulsar.ops.expireConfirm', ctx, { ...target, n: minutes })))) return
        await PulsarSubscriptionExpire(props.sessionId, props.domain, props.tenant, props.namespace, ctx.topicName, ctx.subscription, minutes)
        break
      }
      case 'clear': {
        if (!(await confirm(scopeText('pulsar.ops.clearConfirm', ctx, { ...target, n: backlog }), true))) return
        await PulsarSubscriptionClearBacklog(props.sessionId, props.domain, props.tenant, props.namespace, ctx.topicName, ctx.subscription)
        break
      }
      case 'reset': {
        reset.ctx = ctx
        reset.mode = 'time'
        reset.time = Date.now()
        reset.position = ''
        reset.visible = true
        return
      }
      case 'unsubscribe': {
        if (!(await confirm(scopeText('pulsar.ops.unsubscribeConfirm', ctx, target), true))) return
        await PulsarSubscriptionUnsubscribe(props.sessionId, props.domain, props.tenant, props.namespace, ctx.topicName, ctx.subscription)
        break
      }
    }
    msg.success(t('pulsar.ops.done'))
    emit('done')
  } catch (e) {
    msg.error(errText(e))
  }
}

// ---------- reset cursor dialog ----------

const reset = reactive({
  visible: false,
  submitting: false,
  mode: 'time' as 'time' | 'position',
  time: null as number | null,
  position: '',
  ctx: null as PulsarSubOpsCtx | null,
})

async function submitReset() {
  const ctx = reset.ctx
  if (!ctx || reset.submitting) return
  let ledger = 0
  let entry = 0
  if (reset.mode === 'position') {
    const m = /^(\d+):(\d+)$/.exec(reset.position.trim())
    if (!m) {
      msg.error(t('pulsar.ops.positionInvalid'))
      return
    }
    ledger = Number(m[1])
    entry = Number(m[2])
  } else if (!reset.time) {
    msg.error(t('pulsar.ops.timeRequired'))
    return
  }
  reset.submitting = true
  try {
    if (reset.mode === 'position') {
      await PulsarSubscriptionResetCursorByPosition(props.sessionId, props.domain, props.tenant, props.namespace, ctx.topicName, ctx.subscription, ledger, entry)
    } else {
      await PulsarSubscriptionResetCursorByTime(props.sessionId, props.domain, props.tenant, props.namespace, ctx.topicName, ctx.subscription, reset.time ?? 0)
    }
    reset.visible = false
    msg.success(t('pulsar.ops.done'))
    emit('done')
  } catch (e) {
    msg.error(errText(e))
  } finally {
    reset.submitting = false
  }
}

// ---------- new subscription dialog ----------

const create = reactive({
  visible: false,
  submitting: false,
  name: '',
  position: 'latest' as 'latest' | 'earliest',
})

function createSubscription() {
  create.name = ''
  create.position = 'latest'
  create.visible = true
}

async function submitCreate() {
  const name = create.name.trim()
  if (create.submitting) return
  if (!name) {
    msg.error(t('pulsar.sub.nameRequired'))
    return
  }
  create.submitting = true
  try {
    await PulsarSubscriptionCreate(props.sessionId, props.domain, props.tenant, props.namespace, props.topic, name, create.position === 'latest')
    create.visible = false
    msg.success(t('pulsar.sub.created'))
    emit('done')
  } catch (e) {
    msg.error(errText(e))
  } finally {
    create.submitting = false
  }
}

// ---------- inspect dialog ----------

// An inspected entry, with the partition it came from when a whole
// subscription was inspected.
type InspectRow = PulsarPeekedMessage & { partition?: number }

const inspect = reactive({
  visible: false,
  loading: false,
  loaded: false,
  error: '',
  count: 10,
  // Set when the inspected subscription spans a partitioned topic: the rows
  // then carry (and the table shows) their partition.
  wholeTopic: false,
  ctx: null as PulsarSubOpsCtx | null,
  rows: [] as InspectRow[],
})

async function loadInspect() {
  const ctx = inspect.ctx
  if (!ctx || inspect.loading) return
  inspect.loading = true
  inspect.error = ''
  try {
    if (ctx.wholeTopic) {
      // The broker refuses to peek a partitioned topic as a whole, so every
      // partition's backlog head is read on its own.
      const groups: PulsarPartitionPeek[] =
        (await PulsarSubscriptionPeekTopic(
          props.sessionId, props.domain, props.tenant, props.namespace, ctx.topicName, ctx.subscription, ctx.partitions ?? 0, inspect.count,
        )) ?? []
      inspect.rows = groups.flatMap((g) => (g.messages ?? []).map((m: PulsarPeekedMessage) => ({ ...m, partition: g.partition })))
    } else {
      inspect.rows =
        (await PulsarSubscriptionPeek(props.sessionId, props.domain, props.tenant, props.namespace, ctx.topicName, ctx.subscription, inspect.count)) ?? []
    }
  } catch (e) {
    inspect.error = errText(e)
  } finally {
    inspect.loading = false
    inspect.loaded = true
  }
}

defineExpose({ openMenu, run, createSubscription })
</script>

<style scoped>
.pulsar-ops-menu {
  position: fixed;
  z-index: 3000;
  min-width: 160px;
  padding: 4px;
  background: var(--bg-elevated);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-md, 6px);
  box-shadow: 0 6px 20px rgba(0, 0, 0, 0.3);
}

.ops-item {
  padding: 6px 10px;
  font-size: 12px;
  border-radius: 4px;
  cursor: pointer;
  white-space: nowrap;
}

.ops-item:hover {
  background: var(--border-subtle);
}

.ops-item.danger {
  color: var(--error);
}

.ops-sep {
  height: 1px;
  margin: 4px 0;
  background: var(--border-subtle);
}

.ops-target {
  font-size: 12px;
  color: var(--text-secondary);
  margin-bottom: 12px;
}

.ops-reset-modes {
  margin-bottom: 14px;
}

.ops-field {
  margin-bottom: 14px;
}

.ops-field-label {
  font-size: 12px;
  color: var(--text-secondary);
  margin-bottom: 6px;
}

.ops-hint {
  font-size: 12px;
  color: var(--text-secondary);
}

.ops-error {
  font-size: 12px;
  color: var(--error);
  margin-bottom: 8px;
}

.ops-inspect-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 8px;
}

.ops-inspect-detail {
  padding: 6px 12px;
}

.ops-payload {
  margin: 0;
  font-family: var(--font-mono, ui-monospace, monospace);
  font-size: 12px;
  white-space: pre-wrap;
  word-break: break-all;
  background: var(--border-subtle);
  border-radius: 4px;
  padding: 6px 8px;
  max-height: 280px;
  overflow: auto;
}

.ops-props {
  margin-top: 6px;
  font-size: 12px;
}

.mono {
  font-family: var(--font-mono, ui-monospace, monospace);
}
</style>
