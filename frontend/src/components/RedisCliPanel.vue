<script setup lang="ts">
// Redis console (ARDM-style): run any command against the session, with
// completion, input history and typed reply rendering. The second tab shows
// the session's command log — what the GUI and the console issued.
import { ref, reactive, computed, watch, onMounted, onUnmounted, nextTick } from 'vue'
import { ElMessageBox } from 'element-plus'
import { OpenFileDialog, ReadFileBase64, RedisCommandCatalog, RedisCommandLog, RedisExecute } from '../../bindings/github.com/ys-ll/uniterm/app'
import { useI18n } from '../i18n'
import { msg } from '../services/message'
import { parseCommandLines, splitRedisCommand } from '../utils/redisCommand'
import { isJsonText, prettyJson } from '../utils/redisValue'
import { highlightJSON } from '../utils/jsonHighlight'
import RedisLivePanel from './RedisLivePanel.vue'

interface Reply { type: string; value?: string; items?: Reply[]; truncated?: boolean; total?: number }
interface Entry { cmd: string; pending: boolean; ms: number; reply?: Reply; error?: string }
interface CatalogItem { name: string; kind: string; hint?: string }
interface LogRow {
  time: string; node: string; command: string; ms: string
  repeat: number; error: string; console: boolean
}
interface Grid { columns: number; rows: { cells: string[]; full: string[] }[]; truncated: boolean; total: number }

const props = defineProps<{ sessionId: string }>()
const { t } = useI18n()

// Console history outlives the panel: switching to a key view unmounts this
// component, coming back must not wipe what was run.
const consoles = new Map<string, { entries: Entry[]; history: string[] }>()
function consoleState(id: string) {
  let st = consoles.get(id)
  if (!st) {
    st = reactive({ entries: [], history: [] })
    consoles.set(id, st)
  }
  return st
}
const state = consoleState(props.sessionId)
const entries = computed(() => state.entries)

const tab = ref<'console' | 'log' | 'pubsub' | 'monitor'>('console')
const input = ref('')
const running = ref(false)
const outputEl = ref<HTMLElement | null>(null)
const inputEl = ref<HTMLInputElement | null>(null)
const catalog = ref<CatalogItem[]>([])

// ── completion ───────────────────────────────────────────────────────────
const dismissedFor = ref('')
const typedWord = computed(() => input.value.trimStart().toUpperCase())
const completions = computed(() => {
  const typed = typedWord.value
  if (!typed || /\s/.test(input.value) || dismissedFor.value === input.value) return []
  return catalog.value.filter(c => c.name.startsWith(typed) && c.name !== typed).slice(0, 12)
})
const completionIndex = ref(0)
watch(completions, () => { completionIndex.value = 0 })

// Once the command word is followed by a space, show how its arguments look.
const hint = computed(() => {
  const text = input.value.trimStart()
  if (!text.endsWith(' ')) return ''
  const words = text.trim().split(/\s+/)
  const byName = (n: string) => catalog.value.find(c => c.name === n)?.hint
  if (words.length === 1) return byName(words[0].toUpperCase()) ?? ''
  return byName(words.slice(0, 2).join(' ').toUpperCase()) ?? ''
})

function acceptCompletion(name: string) {
  input.value = name + ' '
  dismissedFor.value = ''
  inputEl.value?.focus()
}

// ── running ──────────────────────────────────────────────────────────────
function scrollToEnd() {
  nextTick(() => {
    if (outputEl.value) outputEl.value.scrollTop = outputEl.value.scrollHeight
  })
}

function clear() {
  state.entries = []
}

async function run() {
  const line = input.value
  if (!line.trim() || running.value) return
  let args: string[]
  try {
    args = splitRedisCommand(line)
  } catch (e: any) {
    msg.error(e?.message || String(e))
    return
  }
  if (args[0].toLowerCase() === 'clear') {
    clear()
    input.value = ''
    return
  }
  if (state.history[state.history.length - 1] !== line) state.history.push(line)
  historyPos.value = -1
  input.value = ''
  await execute(args, line)
}

// execute runs one command through the same checks as typed input (blocked
// commands, read-only policy, dangerous-command confirmation) and appends
// its result to the output. True when the command did not fail.
async function execute(args: string[], line: string): Promise<boolean> {
  const entry = reactive<Entry>({ cmd: line, pending: true, ms: 0 })
  state.entries.push(entry)
  scrollToEnd()
  running.value = true
  try {
    if (['FLUSHALL', 'FLUSHDB', 'SHUTDOWN', 'DEBUG', 'REPLICAOF', 'SLAVEOF', 'FAILOVER', 'SWAPDB'].includes(args[0].toUpperCase())) {
      await ElMessageBox.confirm(t('redis.cliDangerConfirm', { cmd: args[0].toUpperCase() }), t('redis.cliDangerTitle'), {
        confirmButtonText: t('common.confirm'), cancelButtonText: t('common.cancel'), type: 'warning',
      })
    }
    const start = performance.now()
    const reply = await RedisExecute(props.sessionId, args)
    entry.reply = (reply || undefined) as Reply | undefined
    entry.ms = performance.now() - start
  } catch (e: any) {
    if (e === 'cancel' || e === 'close') entry.error = t('redis.cliCancelled')
    else entry.error = e?.message || String(e)
    return false
  } finally {
    entry.pending = false
    running.value = false
    scrollToEnd()
  }
  return true
}

// ── Import a file of commands (a redis-cli dump: one command per line) ──

function decodeBase64(b64: string): string {
  const binary = atob(b64)
  const bytes = new Uint8Array(binary.length)
  for (let i = 0; i < binary.length; i++) bytes[i] = binary.charCodeAt(i)
  return new TextDecoder().decode(bytes)
}

async function importCommandFile() {
  if (running.value) return
  let commands: string[][] = []
  let name = ''
  try {
    const path = await OpenFileDialog()
    if (!path) return
    name = path.replace(/[\\/]+/g, '/').split('/').pop() || path
    commands = parseCommandLines(decodeBase64(await ReadFileBase64(path)))
  } catch (e: any) {
    msg.error(e?.message || String(e))
    return
  }
  if (commands.length === 0) {
    msg.warning(t('redis.cliImportEmpty'))
    return
  }
  try {
    await ElMessageBox.confirm(t('redis.cliImportConfirm', { n: commands.length, name }), t('redis.cliImport'), {
      confirmButtonText: t('common.confirm'), cancelButtonText: t('common.cancel'), type: 'warning',
    })
  } catch { return }
  // One after another, each with the usual checks and its own result line;
  // a failure does not stop the rest.
  let ok = 0
  let failed = 0
  for (const args of commands) {
    if (await execute(args, args.join(' '))) ok++
    else failed++
  }
  msg.success(t('redis.cliImportDone', { ok, failed }))
}

// ── input history (↑ / ↓) ────────────────────────────────────────────────
const historyPos = ref(-1) // -1 = editing a new line
let draft = ''
function historyMove(dir: 1 | -1) {
  const h = state.history
  if (h.length === 0) return
  if (historyPos.value === -1) {
    draft = input.value
    historyPos.value = h.length
  }
  historyPos.value = Math.min(h.length, Math.max(0, historyPos.value + dir))
  input.value = historyPos.value === h.length ? draft : h[historyPos.value]
}

function onKeydown(e: KeyboardEvent) {
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'l') {
    e.preventDefault()
    clear()
    return
  }
  if (completions.value.length > 0) {
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault()
      const n = completions.value.length
      completionIndex.value = (completionIndex.value + (e.key === 'ArrowDown' ? 1 : n - 1)) % n
      return
    }
    // Only Tab accepts a completion: Enter always runs what was typed, so a
    // finished "GET" is not rewritten to "GETEX".
    if (e.key === 'Tab') {
      e.preventDefault()
      acceptCompletion(completions.value[completionIndex.value].name)
      return
    }
    if (e.key === 'Escape') {
      dismissedFor.value = input.value
      return
    }
  }
  if (e.key === 'Enter') {
    e.preventDefault()
    void run()
  } else if (e.key === 'ArrowUp') {
    e.preventDefault()
    historyMove(-1)
  } else if (e.key === 'ArrowDown') {
    e.preventDefault()
    historyMove(1)
  }
}

// ── reply rendering ──────────────────────────────────────────────────────
const MAX_ROWS = 2000
const NIL = '(nil)'
const scalarOf = (r: Reply) => (r.type === 'null' ? NIL : r.value ?? '')
const cellText = (r: Reply) => {
  const v = scalarOf(r)
  return v.length > 200 ? v.slice(0, 200) + '…' : v
}
const cellFull = (r: Reply) => scalarOf(r)

// An array becomes a grid: one row per element, nested arrays spread over
// the columns (SLOWLOG GET, CLUSTER SLOTS …); scalars form a single column.
function replyGrid(reply: Reply): Grid {
  const items = reply.items || []
  let columns = 1
  for (const it of items) {
    if (it.type === 'array') columns = Math.max(columns, it.items?.length ?? 0)
  }
  const rows = items.slice(0, MAX_ROWS).map(it => (it.type === 'array'
    ? { cells: (it.items || []).map(cellText), full: (it.items || []).map(cellFull) }
    : { cells: [cellText(it)], full: [cellFull(it)] }))
  return { columns, rows, truncated: (items.length > MAX_ROWS) || !!reply.truncated, total: reply.total || items.length }
}

const views = computed(() => entries.value.map(e => {
  if (!e.reply) return { grid: null, json: '' }
  const r = e.reply
  if (r.type === 'string' && isJsonText(r.value ?? '')) {
    return { grid: null, json: highlightJSON(prettyJson(r.value ?? '') ?? '') }
  }
  return { grid: r.type === 'array' ? replyGrid(r) : null, json: '' }
}))

// ── command log tab ──────────────────────────────────────────────────────
const log = ref<any[]>([])
let timer: ReturnType<typeof setInterval> | null = null
async function loadLog() {
  try {
    log.value = (await RedisCommandLog(props.sessionId)) || []
  } catch { /* session gone */ }
}
const logRows = computed<LogRow[]>(() => log.value.slice().reverse().map((e: any) => ({
  time: new Date(e.time).toLocaleTimeString(),
  node: e.node || '',
  command: e.command,
  ms: (Number(e.durationUs || 0) / 1000).toFixed(Number(e.durationUs || 0) < 10000 ? 2 : 0),
  repeat: Number(e.repeat || 0),
  error: e.error || '',
  console: !!e.console,
})))
function stopTimer() {
  if (timer) {
    clearInterval(timer)
    timer = null
  }
}
watch(tab, (v) => {
  stopTimer()
  if (v === 'log') {
    void loadLog()
    timer = setInterval(loadLog, 2000)
  }
}, { immediate: true })
onUnmounted(stopTimer)

onMounted(async () => {
  inputEl.value?.focus()
  try {
    catalog.value = (await RedisCommandCatalog()) || []
  } catch { /* completion is optional */ }
})
</script>

<template>
  <div class="redis-cli">
    <div class="cli-tabs">
      <button class="cli-tab" :class="{ active: tab === 'console' }" @click="tab = 'console'; inputEl?.focus()">{{ t('redis.cliConsole') }}</button>
      <button class="cli-tab" :class="{ active: tab === 'log' }" @click="tab = 'log'">{{ t('redis.cliLog') }}</button>
      <button class="cli-tab" :class="{ active: tab === 'pubsub' }" @click="tab = 'pubsub'">{{ t('redis.cliPubsub') }}</button>
      <button class="cli-tab" :class="{ active: tab === 'monitor' }" @click="tab = 'monitor'">Monitor</button>
      <span v-if="tab === 'log'" class="cli-tabs-hint">{{ t('redis.cliLogHint') }}</span>
      <span style="flex: 1" />
      <button v-if="tab === 'console'" class="btn btn-ghost btn-sm" :disabled="running" @click="importCommandFile">{{ t('redis.cliImport') }}</button>
      <button v-if="tab === 'console'" class="btn btn-ghost btn-sm" :disabled="entries.length === 0" @click="clear">{{ t('redis.cliClear') }}</button>
    </div>

    <template v-if="tab === 'console'">
      <div ref="outputEl" class="cli-output">
        <div v-if="entries.length === 0" class="cli-empty">{{ t('redis.cliEmptyHint') }}</div>
        <div v-for="(e, i) in entries" :key="i" class="cli-entry">
          <div class="cli-cmd">
            <span class="cli-prompt">›</span>
            <span class="cli-cmd-text">{{ e.cmd }}</span>
            <span class="cli-meta">{{ e.pending ? t('redis.cliRunning') : `${e.ms.toFixed(e.ms < 10 ? 2 : 0)} ms` }}</span>
          </div>
          <div v-if="e.error" class="cli-error">{{ e.error }}</div>
          <div v-else-if="e.reply && views[i]" class="cli-reply">
            <template v-if="views[i]!.grid">
              <div v-if="views[i]!.grid!.rows.length === 0" class="cli-scalar">(empty array)</div>
              <template v-else>
                <div v-if="views[i]!.grid!.truncated" class="cli-truncated">{{ t('redis.cliTruncatedRows', { n: views[i]!.grid!.total }) }}</div>
                <table class="cli-grid">
                  <tbody>
                    <tr v-for="(row, ri) in views[i]!.grid!.rows" :key="ri">
                      <td class="cli-rowno">{{ ri + 1 }}</td>
                      <td v-for="(c, ci) in row.cells" :key="ci" :title="row.full[ci]">{{ c }}</td>
                    </tr>
                  </tbody>
                </table>
              </template>
            </template>
            <pre v-else-if="views[i]!.json" class="cli-scalar redis-value-preview" v-html="views[i]!.json" />
            <pre v-else class="cli-scalar">{{ e.reply.type === 'null' ? NIL : e.reply.value }}<span v-if="e.reply.truncated" class="cli-truncated">  {{ t('redis.cliTruncatedText', { n: e.reply.total ?? 0 }) }}</span></pre>
          </div>
        </div>
      </div>

      <div class="cli-input-row">
        <span class="cli-prompt">›</span>
        <div class="cli-input-wrap">
          <input
            ref="inputEl"
            v-model="input"
            class="cli-input"
            spellcheck="false"
            autocomplete="off"
            :placeholder="t('redis.cliPlaceholder')"
            @keydown="onKeydown"
          />
          <div v-if="completions.length" class="cli-completions">
            <div
              v-for="(c, ci) in completions"
              :key="c.name"
              class="cli-completion"
              :class="{ active: ci === completionIndex }"
              @mousedown.prevent="acceptCompletion(c.name)"
            >
              <span>{{ c.name }}</span>
              <span v-if="c.hint" class="cli-completion-hint">{{ c.hint }}</span>
            </div>
          </div>
          <div v-else-if="hint" class="cli-hint">{{ hint }}</div>
        </div>
        <button class="btn btn-primary btn-sm" :disabled="!input.trim() || running" @click="run">{{ t('redis.cliRun') }}</button>
      </div>
    </template>

    <RedisLivePanel v-else-if="tab === 'pubsub'" :session-id="props.sessionId" mode="pubsub" />
    <RedisLivePanel v-else-if="tab === 'monitor'" :session-id="props.sessionId" mode="monitor" />

    <div v-else class="cli-log">
      <el-table :data="logRows" size="small" height="100%">
        <el-table-column prop="time" :label="t('redis.cliLogTime')" width="110" />
        <el-table-column prop="node" :label="t('redis.infoNode')" width="150" show-overflow-tooltip />
        <el-table-column :label="t('redis.cliLogCommand')" min-width="260">
          <template #default="{ row }">
            <code class="cli-log-cmd" :class="{ 'from-console': row.console }">{{ row.command }}</code>
          </template>
        </el-table-column>
        <el-table-column prop="ms" :label="t('redis.cliLogDuration')" width="100" />
        <el-table-column :label="t('redis.cliLogRepeat')" width="90">
          <template #default="{ row }">{{ row.repeat > 0 ? `×${row.repeat + 1}` : '' }}</template>
        </el-table-column>
        <el-table-column :label="t('redis.cliLogResult')" min-width="220">
          <template #default="{ row }">
            <span v-if="row.error" class="cli-error-inline" :title="row.error">{{ row.error }}</span>
            <span v-else class="cli-ok">{{ t('redis.cliLogOk') }}</span>
          </template>
        </el-table-column>
      </el-table>
    </div>
  </div>
</template>

<style scoped>
.redis-cli {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  padding: 0.5rem 0.75rem 0.75rem;
  gap: 0.4rem;
}
.cli-tabs {
  display: flex;
  align-items: center;
  gap: 0.9rem;
}
.cli-tab {
  border: none;
  background: transparent;
  padding: 0.2rem 0;
  font-family: var(--font-ui);
  font-size: 0.8125rem;
  color: var(--text-secondary);
  cursor: pointer;
  border-bottom: 2px solid transparent;
}
.cli-tab.active {
  color: var(--text-primary);
  border-bottom-color: var(--accent);
}
.cli-tabs-hint {
  font-family: var(--font-ui);
  font-size: 0.6875rem;
  color: var(--text-muted);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.cli-output {
  flex: 1;
  min-height: 0;
  overflow: auto;
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-sm);
  background: var(--bg-base);
  padding: 0.4rem 0.6rem;
  font-family: var(--font-mono, monospace);
  font-size: 0.75rem;
  line-height: 1.45;
}
.cli-empty {
  color: var(--text-muted);
  font-family: var(--font-ui);
  font-size: 0.75rem;
  line-height: 1.6;
  padding: 0.4rem 0;
  white-space: pre-line;
}
.cli-entry {
  margin-bottom: 0.55rem;
}
.cli-cmd {
  display: flex;
  align-items: baseline;
  gap: 0.4rem;
  color: var(--text-primary);
}
.cli-cmd-text {
  white-space: pre-wrap;
  word-break: break-all;
  user-select: text;
}
.cli-prompt {
  color: var(--accent);
  flex-shrink: 0;
}
.cli-meta {
  color: var(--text-muted);
  font-size: 0.6875rem;
  flex-shrink: 0;
}
.cli-reply {
  margin: 0.1rem 0 0 0.9rem;
}
.cli-error {
  color: var(--error);
  white-space: pre-wrap;
  word-break: break-all;
  margin: 0.1rem 0 0 0.9rem;
  user-select: text;
}
.cli-error-inline {
  color: var(--error);
}
.cli-ok {
  color: var(--success);
}
.cli-scalar {
  margin: 0;
  color: var(--text-primary);
  white-space: pre-wrap;
  word-break: break-all;
  user-select: text;
}
.cli-truncated {
  color: var(--text-muted);
  font-size: 0.6875rem;
}
.cli-grid {
  border-collapse: collapse;
  max-width: 100%;
}
.cli-grid td {
  border-top: 1px solid var(--border-subtle);
  padding: 0.1rem 0.6rem 0.1rem 0;
  vertical-align: top;
  white-space: pre-wrap;
  word-break: break-all;
  user-select: text;
}
.cli-grid td:not(:first-child) {
  padding-left: 0.6rem;
}
.cli-rowno {
  color: var(--text-muted);
  text-align: right;
  width: 1px;
  white-space: nowrap;
}
.cli-input-row {
  display: flex;
  align-items: flex-start;
  gap: 0.4rem;
}
.cli-input-row .cli-prompt {
  line-height: 1.75rem;
}
.cli-input-wrap {
  position: relative;
  flex: 1;
  min-width: 0;
}
.cli-input {
  width: 100%;
  height: 1.75rem;
  box-sizing: border-box;
  padding: 0 0.5rem;
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-sm);
  background: var(--bg-base);
  color: var(--text-primary);
  font-family: var(--font-mono, monospace);
  font-size: 0.78rem;
  outline: none;
}
.cli-input:focus {
  border-color: var(--accent);
}
.cli-hint {
  position: absolute;
  right: 0.5rem;
  top: 0.3rem;
  color: var(--text-muted);
  font-family: var(--font-mono, monospace);
  font-size: 0.7rem;
  pointer-events: none;
  max-width: 60%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.cli-completions {
  position: absolute;
  left: 0;
  right: 0;
  top: 1.85rem;
  z-index: 5;
  background: var(--bg-overlay);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-sm);
  box-shadow: 0 0.35rem 1rem rgba(0, 0, 0, 0.35);
  max-height: 18rem;
  overflow: auto;
}
.cli-completion {
  display: flex;
  justify-content: space-between;
  gap: 1rem;
  padding: 0.15rem 0.6rem;
  font-family: var(--font-mono, monospace);
  font-size: 0.75rem;
  color: var(--text-primary);
  cursor: pointer;
}
.cli-completion.active,
.cli-completion:hover {
  background: var(--bg-hover);
}
.cli-completion-hint {
  color: var(--text-muted);
}
.cli-log {
  flex: 1;
  min-height: 0;
}
.cli-log-cmd {
  font-family: var(--font-mono, monospace);
  font-size: 0.72rem;
  color: var(--text-primary);
}
.cli-log-cmd.from-console {
  color: var(--accent);
}
</style>
