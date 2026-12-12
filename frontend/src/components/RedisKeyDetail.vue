<script setup lang="ts">
// Value editor of one Redis key (ARDM's KeyDetail): one instance per value
// tab, so every open key keeps its own edits, paging state and TTL form.
// Deleting the key is the parent's job — it owns the key list and the tabs.
import { ref, computed, watch, onMounted, onUnmounted } from 'vue'
import { ElMessageBox } from 'element-plus'
import { Trash2, Plus, GripVertical, Copy } from '@lucide/vue'
import { normalizeRedisPattern } from '../utils/redisPattern'
import { diffCollection, hasCollectionChanges, isCollectionKind, snapshotOf, type ListRow } from '../utils/redisCollection'
import { highlightJSON } from '../utils/jsonHighlight'
import { bufToHex, bytesToBase64, formatByteSize, isJsonText, prettyJson, utf8Bytes } from '../utils/redisValue'
import {
  RedisScanCollection,
  RedisHashSetMany,
  RedisHashFieldTTL,
  RedisHashFieldExpire,
  RedisApplyListEdits,
  RedisGetKeyInfo,
  RedisGetString,
  RedisSetString,
  RedisHashDel,
  RedisSetAdd,
  RedisSetRemove,
  RedisZSetAdd,
  RedisZSetRemove,
  RedisSetKeyTTL,
} from '../../bindings/github.com/ys-ll/uniterm/app'
import RedisCollectionBar from './RedisCollectionBar.vue'
import RedisStreamEditor from './RedisStreamEditor.vue'
import { useI18n } from '../i18n'
import { msg } from '../services/message'
import { uiPx } from '../utils/uiScale'
import type { RedisKeyInfo, FieldEntry, ScoredMember } from '../types/redis'

const props = defineProps<{
  sessionId: string
  keyName: string
  // The type the key list reported; only used when the key cannot be read.
  fallbackType?: RedisKeyInfo['type']
  // A delete runs through the parent (confirm, key list refresh, tab close).
  deleting?: boolean
}>()
const emit = defineEmits<{ delete: [] }>()
const { t } = useI18n()

// A closed tab must not write into itself from a request still in flight.
let alive = true
onUnmounted(() => { alive = false })

const keyInfo = ref<RedisKeyInfo | null>(null)
const keyLoading = ref(false)
const saving = ref(false)
const editTTL = ref(-1)
const stringValue = ref('')
// Display formats for string values (ARDM's viewer set, minus the decoders
// that need extra native libs — msgpack/php/java/pickle stay out).
const valueFormats = ['Text', 'Hex', 'Json', 'Base64'] as const
const valueFormat = ref('Text')

const valueIsJson = computed(() => isJsonText(stringValue.value))
const formattedValue = computed(() => {
  const raw = stringValue.value
  switch (valueFormat.value) {
    case 'Hex': return bufToHex(utf8Bytes(raw))
    case 'Json': return prettyJson(raw) ?? raw
    case 'Base64': return bytesToBase64(utf8Bytes(raw))
    default: return raw
  }
})
const valueSizeText = computed(() => formatByteSize(utf8Bytes(stringValue.value).length))
// Json view renders ARDM-colored syntax highlighting (styles in style.css).
const jsonPreviewHtml = computed(() => highlightJSON(stringValue.value))

// Dirty tracking: 撤销 (and its button) only exist once the value differs
// from what was loaded/saved.
const loadedValue = ref('')
// Strings: the text differs from what was loaded/saved. Collections: the
// loaded rows differ from their snapshot (collectionDiff).
const valueDirty = computed(() => keyInfo.value?.type === 'string'
  ? stringValue.value !== loadedValue.value
  : collectionDirty.value)

// Entering the Json view pretty-prints the value in place when valid, so the
// editable highlighted layer and the raw value stay the same text.
watch(valueFormat, (f) => {
  if (f === 'Json' && isJsonText(stringValue.value)) {
    stringValue.value = prettyJson(stringValue.value) ?? stringValue.value
  }
})

const highlightLayer = ref<HTMLElement | null>(null)
function syncEditorScroll(e: Event) {
  const src = e.target as HTMLTextAreaElement
  if (highlightLayer.value) {
    highlightLayer.value.scrollTop = src.scrollTop
    highlightLayer.value.scrollLeft = src.scrollLeft
  }
}

async function copyValue() {
  try {
    await navigator.clipboard.writeText(stringValue.value)
    msg.success(t('common.copied'))
  } catch { /* clipboard unavailable */ }
}
const hashEntries = ref<FieldEntry[]>([])
const listEntries = ref<ListRow[]>([])
const setEntries = ref<string[]>([])
const zsetEntries = ref<ScoredMember[]>([])

// ── Collections: paged loading, in-collection search, diff-based save ────
// A collection is never loaded whole: the editor shows pages of COL_PAGE
// rows (hash / set / zset through their SCAN, list through LRANGE windows)
// and col.pattern narrows them server-side. Only the loaded part is
// editable; saving sends just its differences against the loaded snapshot
// (utils/redisCollection), so a million-element hash costs like a small one.
const COL_PAGE = 200
const col = ref({ total: 0, cursor: 0, done: false, pattern: '*', loading: false })
const colSearch = ref('') // text in the search box (applied on Enter)
let colOrig = new Map<string, string>() // loaded rows as they were: identity → value
const colRev = ref(0) // bumped whenever colOrig changes, so the dirty check re-evaluates

async function loadCollectionPage(reset: boolean) {
  const kind = keyInfo.value?.type
  if (!isCollectionKind(kind)) return
  if (reset) {
    hashEntries.value = []
    listEntries.value = []
    setEntries.value = []
    zsetEntries.value = []
    colOrig = new Map()
    hashFieldTTL.value = new Map()
    col.value.cursor = 0
    col.value.done = false
    col.value.pattern = normalizeRedisPattern(colSearch.value)
  }
  col.value.loading = true
  try {
    const page = await RedisScanCollection(props.sessionId, kind, props.keyName, col.value.pattern, col.value.cursor, COL_PAGE)
    if (!alive) return // the tab was closed or replaced meanwhile
    col.value.total = Number(page.total || 0)
    col.value.cursor = Number(page.nextCursor || 0)
    col.value.done = !!page.done
    for (const r of page.rows || []) {
      switch (kind) {
        case 'hash': hashEntries.value.push({ field: r.member, value: r.value }); break
        case 'list': listEntries.value.push({ idx: Number(r.index), value: r.value }); break
        case 'set': setEntries.value.push(r.member); break
        case 'zset': zsetEntries.value.push({ member: r.member, score: Number(r.score) }); break
      }
      const [id, value] = snapshotOf(kind, r)
      colOrig.set(id, value)
    }
    if (kind === 'hash') await loadFieldTTLs(hashEntries.value.map(e => e.field).filter(Boolean))
    colRev.value++
  } catch (e: any) {
    msg.error(`Load failed: ${e?.message || e}`)
  } finally {
    col.value.loading = false
  }
}

// ── Hash field TTL (Redis 7.4+): remaining seconds per loaded field ─────
// -1 = no expiry, -2 = the field no longer exists. Servers without HTTL
// (pre 7.4) simply hide the column.
const hashFieldTTL = ref(new Map<string, number>())
const hashTTLSupported = ref(true)

async function loadFieldTTLs(fields: string[]) {
  if (!hashTTLSupported.value || fields.length === 0) return
  try {
    const ttls = await RedisHashFieldTTL(props.sessionId, props.keyName, fields)
    if (!alive) return
    const next = new Map(hashFieldTTL.value)
    ;(ttls || []).forEach((v: number, i: number) => {
      if (fields[i] !== undefined) next.set(fields[i], Number(v))
    })
    hashFieldTTL.value = next
  } catch (e: any) {
    if (/unknown command|wrong number of arguments|no such/i.test(String(e?.message))) hashTTLSupported.value = false
  }
}

function fieldTTLText(field: string): string {
  if (!field) return '—'
  const ttl = hashFieldTTL.value.get(field)
  if (ttl === undefined) return '…'
  if (ttl === -1) return t('redis.hashFieldTtlNone')
  if (ttl === -2) return t('redis.hashFieldTtlMissing')
  return `${ttl}s`
}

async function onEditFieldTTL(index: number) {
  const field = hashEntries.value[index]?.field
  if (!field) return
  const current = hashFieldTTL.value.get(field) ?? -1
  let seconds: number
  try {
    const { value } = await ElMessageBox.prompt(t('redis.hashFieldTtlPrompt', { field }), t('redis.hashFieldTtl'), {
      confirmButtonText: t('common.confirm'),
      cancelButtonText: t('common.cancel'),
      inputValue: current > 0 ? String(current) : '',
      inputPattern: /^-?\d+$/,
      inputErrorMessage: t('redis.hashFieldTtlInvalid'),
    })
    seconds = Number(value)
  } catch { return }
  if (!Number.isInteger(seconds) || seconds < -1) {
    msg.warning(t('redis.hashFieldTtlInvalid'))
    return
  }
  try {
    await RedisHashFieldExpire(props.sessionId, props.keyName, [field], seconds)
    await loadFieldTTLs([field])
    msg.success(t('redis.hashFieldTtlUpdated'))
  } catch (e: any) {
    msg.error(`${e?.message || e}`)
  }
}

function onColLoadMore() {
  if (!col.value.done && !col.value.loading) void loadCollectionPage(false)
}

function collectionDiff() {
  return diffCollection(keyInfo.value?.type, {
    hash: hashEntries.value,
    list: listEntries.value,
    set: setEntries.value,
    zset: zsetEntries.value,
  }, colOrig, col.value.pattern === '*')
}

const collectionDirty = computed(() => {
  void colRev.value
  return hasCollectionChanges(collectionDiff())
})

// A new search reloads from the first page, which drops unsaved edits.
async function onColSearch() {
  if (collectionDirty.value) {
    try {
      await ElMessageBox.confirm(t('redis.colDiscardChanges'), t('redis.revert'), {
        confirmButtonText: t('common.confirm'), cancelButtonText: t('common.cancel'), type: 'warning',
      })
    } catch { return }
  }
  void loadCollectionPage(true)
}

// ── Load ─────────────────────────────────────────────────────────────────
async function load() {
  keyLoading.value = true
  try {
    let fresh: RedisKeyInfo | null = null
    try {
      fresh = await RedisGetKeyInfo(props.sessionId, props.keyName)
    } catch (_) { /* fall back to what the key list knows */ }
    if (!alive) return
    // The key list already knows the type: it stands in when the key
    // vanished between scan and click, or the lookup was refused.
    keyInfo.value = fresh || { name: props.keyName, type: props.fallbackType || 'string', ttl: -1 }
    editTTL.value = keyInfo.value.ttl
    try {
      if (keyInfo.value.type === 'string') {
        const val = await RedisGetString(props.sessionId, props.keyName)
        if (!alive) return
        stringValue.value = val || ''
        loadedValue.value = stringValue.value
        // Auto-suggest the Json view for JSON payloads (ARDM behaviour).
        valueFormat.value = isJsonText(stringValue.value) ? 'Json' : 'Text'
      } else {
        // hash / list / set / zset: the first page only (loadCollectionPage).
        colSearch.value = ''
        hashTTLSupported.value = true
        await loadCollectionPage(true)
      }
    } catch (e: any) { msg.error(`Load key failed: ${e?.message || e}`) }
  } finally {
    keyLoading.value = false
  }
}
onMounted(load)

// ── Save ─────────────────────────────────────────────────────────────────
async function onSave() {
  saving.value = true
  try {
    const key = props.keyName
    const keyType = keyInfo.value?.type
    switch (keyType) {
      case 'string': await RedisSetString(props.sessionId, key, stringValue.value); break
      case 'hash': {
        const { hashUpsert, hashDel } = collectionDiff()
        if (hashDel.length > 0) await RedisHashDel(props.sessionId, key, hashDel)
        if (hashUpsert.length > 0) await RedisHashSetMany(props.sessionId, key, hashUpsert)
        break
      }
      case 'list': {
        const { listSets, listRemoved, listAppend } = collectionDiff()
        await RedisApplyListEdits(props.sessionId, key, listSets, listRemoved, listAppend)
        break
      }
      case 'set': {
        const { setAdd, setDel } = collectionDiff()
        if (setDel.length > 0) await RedisSetRemove(props.sessionId, key, setDel)
        if (setAdd.length > 0) await RedisSetAdd(props.sessionId, key, setAdd)
        break
      }
      case 'zset': {
        const { zsetUpsert, zsetDel } = collectionDiff()
        if (zsetDel.length > 0) await RedisZSetRemove(props.sessionId, key, zsetDel)
        if (zsetUpsert.length > 0) await RedisZSetAdd(props.sessionId, key, zsetUpsert)
        break
      }
    }
    msg.success(t('redis.saved'))
    if (keyType === 'string') loadedValue.value = stringValue.value
    else await loadCollectionPage(true) // a fresh snapshot of what was saved
    const info = await RedisGetKeyInfo(props.sessionId, key)
    if (info && alive) { keyInfo.value = info; editTTL.value = info.ttl }
  } catch (e: any) { msg.error(`Save failed: ${e?.message || e}`) }
  finally { saving.value = false }
}

// ── TTL ──────────────────────────────────────────────────────────────────
async function onSetTTL() {
  try {
    await RedisSetKeyTTL(props.sessionId, props.keyName, editTTL.value)
    msg.success(t('redis.ttlUpdated'))
    const info = await RedisGetKeyInfo(props.sessionId, props.keyName)
    if (info && alive) keyInfo.value = info
  } catch (e: any) { msg.error(`Set TTL failed: ${e?.message || e}`) }
}

// ── Revert ───────────────────────────────────────────────────────────────
async function onRevert() {
  if (!keyInfo.value) return
  await load()
}

// ── List drag reorder ────────────────────────────────────────────────────
let dragIdx = -1
function onListDragStart(idx: number) { dragIdx = idx }
function onListDragOver(idx: number) {
  if (dragIdx === -1 || dragIdx === idx) return
  const item = listEntries.value.splice(dragIdx, 1)[0]
  listEntries.value.splice(idx, 0, item)
  dragIdx = idx
}
function onListDrop(_idx: number) { dragIdx = -1 }
function addListItem() { dragIdx = -1; listEntries.value.push({ idx: -1, value: '' }) }
</script>

<template>
  <div class="redis-key-detail">
    <div class="key-meta">
      <div class="meta-row"><span class="meta-label">{{ t('redis.keyName') }}</span><span class="meta-value">{{ keyName === '' ? t('redis.blankKey') : keyName }}</span></div>
      <div class="meta-row"><span class="meta-label">{{ t('redis.type') }}</span><span class="meta-value">{{ keyInfo?.type || '-' }}</span></div>
      <div class="meta-row">
        <span class="meta-label">{{ t('redis.ttl') }}</span>
        <span class="meta-value ttl-row">
          <el-input-number v-model="editTTL" size="small" style="width: 6.25rem" :min="-1" controls-position="right" />
          <el-button size="small" @click="onSetTTL">{{ t('redis.setTTL') }}</el-button>
          <span style="font-size:0.6875rem;color:var(--text-muted)">{{ t('redis.ttlHint') }}</span>
        </span>
      </div>
    </div>

    <div v-loading="keyLoading" class="redis-right-content">
      <!-- String Editor -->
      <template v-if="keyInfo?.type === 'string'">
        <div class="value-format-bar">
          <el-select v-model="valueFormat" size="small" style="width: 7rem">
            <el-option v-for="f in valueFormats" :key="f" :label="f" :value="f" />
          </el-select>
          <span class="value-size">{{ valueSizeText }}</span>
          <span v-if="valueFormat === 'Json' && !valueIsJson" class="format-warn">{{ t('redis.notJson') }}</span>
          <span style="flex: 1" />
          <button class="btn btn-ghost btn-icon btn-sm" :title="t('common.copy')" @click="copyValue">
            <Copy :size="'0.875rem'" />
          </button>
        </div>
        <el-input v-if="valueFormat === 'Text'" v-model="stringValue" type="textarea" :rows="10" />
        <!-- Json view: editable code editor — transparent textarea over a
             live-highlighted mirror (ARDM-style), saved as pretty JSON. -->
        <div v-else-if="valueFormat === 'Json'" class="code-editor-stack redis-value-preview">
          <pre ref="highlightLayer" class="code-highlight-layer" aria-hidden="true"><code v-html="jsonPreviewHtml + '\n'" /></pre>
          <textarea v-model="stringValue" class="code-input-layer" spellcheck="false" wrap="off" @scroll="syncEditorScroll" />
        </div>
        <pre v-else class="value-preview">{{ formattedValue }}</pre>
      </template>

      <!-- Hash Editor -->
      <template v-else-if="keyInfo?.type === 'hash'">
        <RedisCollectionBar v-model:pattern="colSearch" :total="col.total" :loaded="hashEntries.length" :done="col.done" :loading="col.loading" @search="onColSearch" @load-more="onColLoadMore" />
        <el-table :data="hashEntries" border size="small">
          <el-table-column type="index" label="#" :width="uiPx(40)" />
          <el-table-column prop="field" :label="t('redis.field')">
            <template #default="{ $index }">
              <el-input v-model="hashEntries[$index].field" size="small" type="textarea" :rows="1" autosize />
            </template>
          </el-table-column>
          <el-table-column prop="value" :label="t('redis.value')">
            <template #default="{ $index }">
              <el-input v-model="hashEntries[$index].value" size="small" type="textarea" :rows="1" autosize />
            </template>
          </el-table-column>
          <el-table-column v-if="hashTTLSupported" :label="t('redis.hashFieldTtl')" :width="uiPx(110)">
            <template #default="{ $index }">
              <button class="hash-ttl" :title="t('redis.hashFieldTtlSet')" :disabled="!hashEntries[$index].field" @click="onEditFieldTTL($index)">
                {{ fieldTTLText(hashEntries[$index].field) }}
              </button>
            </template>
          </el-table-column>
          <el-table-column :width="uiPx(50)">
            <template #default="{ $index }">
              <button class="btn btn-ghost btn-icon btn-sm danger" title="Delete" @click="hashEntries.splice($index, 1)"><Trash2 :size="'0.875rem'" /></button>
            </template>
          </el-table-column>
        </el-table>
        <el-button size="small" style="margin-top: 0.25rem" @click="hashEntries.push({ field: '', value: '' })"><Plus :size="'0.875rem'" /></el-button>
      </template>

      <!-- List Editor -->
      <template v-else-if="keyInfo?.type === 'list'">
        <RedisCollectionBar v-model:pattern="colSearch" :total="col.total" :loaded="listEntries.length" :done="col.done" :loading="col.loading" @search="onColSearch" @load-more="onColLoadMore" />
        <el-table :data="listEntries" border size="small">
          <el-table-column :width="uiPx(26)" class-name="drag-col">
            <template #default="{ $index }">
              <span class="drag-handle" draggable="true" @dragstart="onListDragStart($index)" @dragover.prevent="onListDragOver($index)" @drop="onListDrop($index)"><GripVertical :size="'0.875rem'" /></span>
            </template>
          </el-table-column>
          <el-table-column label="#" :width="uiPx(60)">
            <template #default="{ $index }">{{ listEntries[$index].idx >= 0 ? listEntries[$index].idx : '+' }}</template>
          </el-table-column>
          <el-table-column :label="t('redis.value')">
            <template #default="{ $index }">
              <el-input v-model="listEntries[$index].value" size="small" type="textarea" :rows="1" autosize />
            </template>
          </el-table-column>
          <el-table-column :width="uiPx(50)">
            <template #default="{ $index }">
              <button class="btn btn-ghost btn-icon btn-sm danger" title="Delete" @click="listEntries.splice($index, 1)"><Trash2 :size="'0.875rem'" /></button>
            </template>
          </el-table-column>
        </el-table>
        <el-button size="small" style="margin-top: 0.25rem" @click="addListItem"><Plus :size="'0.875rem'" /></el-button>
      </template>

      <!-- Set Editor -->
      <template v-else-if="keyInfo?.type === 'set'">
        <RedisCollectionBar v-model:pattern="colSearch" :total="col.total" :loaded="setEntries.length" :done="col.done" :loading="col.loading" @search="onColSearch" @load-more="onColLoadMore" />
        <el-table :data="setEntries" border size="small">
          <el-table-column type="index" label="#" :width="uiPx(40)" />
          <el-table-column :label="t('redis.member')">
            <template #default="{ $index }">
              <el-input v-model="setEntries[$index]" size="small" type="textarea" :rows="1" autosize />
            </template>
          </el-table-column>
          <el-table-column :width="uiPx(50)">
            <template #default="{ $index }">
              <button class="btn btn-ghost btn-icon btn-sm danger" title="Delete" @click="setEntries.splice($index, 1)"><Trash2 :size="'0.875rem'" /></button>
            </template>
          </el-table-column>
        </el-table>
        <el-button size="small" style="margin-top: 0.25rem" @click="setEntries.push('')"><Plus :size="'0.875rem'" /></el-button>
      </template>

      <!-- ZSet Editor -->
      <template v-else-if="keyInfo?.type === 'zset'">
        <RedisCollectionBar v-model:pattern="colSearch" :total="col.total" :loaded="zsetEntries.length" :done="col.done" :loading="col.loading" @search="onColSearch" @load-more="onColLoadMore" />
        <el-table :data="zsetEntries" border size="small">
          <el-table-column type="index" label="#" :width="uiPx(40)" />
          <el-table-column :label="t('redis.member')">
            <template #default="{ $index }">
              <el-input v-model="zsetEntries[$index].member" size="small" type="textarea" :rows="1" autosize />
            </template>
          </el-table-column>
          <el-table-column :label="t('redis.score')" :width="uiPx(100)">
            <template #default="{ $index }">
              <el-input-number v-model="zsetEntries[$index].score" size="small" controls-position="right" style="width: 100%" />
            </template>
          </el-table-column>
          <el-table-column :width="uiPx(50)">
            <template #default="{ $index }">
              <button class="btn btn-ghost btn-icon btn-sm danger" title="Delete" @click="zsetEntries.splice($index, 1)"><Trash2 :size="'0.875rem'" /></button>
            </template>
          </el-table-column>
        </el-table>
        <el-button size="small" style="margin-top: 0.25rem" @click="zsetEntries.push({ member: '', score: 0 })"><Plus :size="'0.875rem'" /></el-button>
      </template>

      <!-- Stream Editor: entries and consumer groups; changes apply
           immediately, so there is no save / revert for streams. -->
      <template v-else-if="keyInfo?.type === 'stream'">
        <RedisStreamEditor :session-id="props.sessionId" :key-name="props.keyName" />
      </template>

      <!-- Action buttons -->
      <div class="value-actions">
        <el-button v-if="keyInfo?.type !== 'stream'" type="primary" size="small" @click="onSave" :loading="saving">{{ t('common.save') }}</el-button>
        <el-button type="danger" size="small" @click="emit('delete')" :loading="deleting">{{ t('common.delete') }}</el-button>
        <el-button v-if="valueDirty && keyInfo?.type !== 'stream'" size="small" @click="onRevert">{{ t('redis.revert') }}</el-button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.redis-key-detail {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
}
.key-meta {
  padding: 0.5rem 0.75rem 0.75rem;
  border-bottom: 1px solid var(--border-subtle);
  flex-shrink: 0;
  font-family: var(--font-ui);
  font-size: 0.75rem;
}
.meta-row {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  padding: 0.5rem 0;
}
.meta-label {
  color: var(--text-muted);
  min-width: 2rem;
}
.meta-value {
  color: var(--text-primary);
  font-family: var(--font-mono);
  user-select: text;
  word-break: break-all;
  overflow-wrap: break-word;
}
.ttl-row {
  display: flex;
  align-items: center;
  gap: 0.375rem;
}
.redis-right-content {
  flex: 1;
  overflow-y: auto;
  padding: 0.5rem;
}
/* String value format bar (ARDM-style viewer switcher). */
.value-format-bar {
  display: flex;
  align-items: center;
  gap: 0.6rem;
  margin-bottom: 0.4rem;
}
.value-size {
  font-family: var(--font-ui);
  font-size: 0.72rem;
  color: var(--text-muted);
}
.format-warn {
  font-family: var(--font-ui);
  font-size: 0.72rem;
  color: var(--text-muted);
}
/* Read-only formatted preview (Hex/Json/Base64): monospace, wrapping so the
   hex escapes flow like ARDM's viewer. */
.value-preview {
  margin: 0;
  padding: 0.5rem 0.6rem;
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-sm);
  background: var(--bg-base);
  font-family: var(--font-mono, monospace);
  font-size: 0.78rem;
  line-height: 1.5;
  color: var(--text-primary);
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  min-height: 12rem;
  max-height: 60vh;
  overflow: auto;
  user-select: text;
  cursor: text;
}
/* Json editable code editor: transparent textarea stacked over a live
   highlighted mirror. Both layers share font/padding/whitespace EXACTLY so
   glyphs align; the textarea carries the caret, the pre carries the colors. */
.code-editor-stack {
  position: relative;
  height: 26rem;
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-sm);
  background: var(--bg-base);
  overflow: hidden;
}
.code-highlight-layer,
.code-input-layer {
  position: absolute;
  inset: 0;
  margin: 0;
  padding: 0.5rem 0.6rem;
  font-family: var(--font-mono, monospace);
  font-size: 0.78rem;
  line-height: 1.5;
  tab-size: 2;
  white-space: pre;
  overflow: auto;
  border: none;
}
.code-highlight-layer {
  color: var(--text-primary);
  pointer-events: none;
  user-select: none;
  z-index: 0;
}
.code-input-layer {
  z-index: 1;
  width: 100%;
  height: 100%;
  color: transparent;
  caret-color: var(--text-primary);
  background: transparent;
  resize: none;
  outline: none;
}
.value-actions {
  display: flex;
  gap: 0.5rem;
  margin-top: 0.5rem;
}
/* el-button adds its own 12px sibling margin — gap alone is enough. */
.value-actions .el-button + .el-button {
  margin-left: 0;
}
/* Hash field TTL cell: looks like text, acts as a button. */
.hash-ttl {
  border: none;
  background: transparent;
  padding: 0;
  font-family: var(--font-ui);
  font-size: 0.72rem;
  color: var(--text-secondary);
  cursor: pointer;
}
.hash-ttl:hover:not(:disabled) {
  color: var(--accent);
  text-decoration: underline;
}
.hash-ttl:disabled {
  cursor: default;
}
/* .btn.btn-ghost.btn-icon(.danger) supplies the base look of the row
   buttons; keep only the Redis-specific overrides here. */
.btn-icon.is-disabled,
.btn-icon:disabled { opacity: 0.3; }
.btn-icon:disabled:hover { color: var(--text-secondary); background: none; }
:deep(.el-table .btn-icon) { background: none; }
.drag-handle {
  cursor: grab;
  color: var(--text-muted);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 100%;
  height: 100%;
}
.drag-handle:active { cursor: grabbing; }
.drag-handle:hover { color: var(--text-primary); }
:deep(.drag-col) { overflow: visible !important; text-align: center !important; vertical-align: middle !important; }
:deep(.drag-col .cell) { overflow: visible !important; padding: 0 !important; }
</style>
