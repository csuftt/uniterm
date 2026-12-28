<template>
  <div class="mpt-root" tabindex="-1" @keydown="onRootKeydown">
    <div class="mpt-toolbar">
      <el-input
        v-model="search"
        :placeholder="t('monitor.filterProcessList')"
        clearable
        class="mpt-search"
      />
      <div class="mpt-status" :class="{ 'is-error': isTimingError }">
        <span class="mpt-status-state">{{ t('monitor.refreshStatus') }}: {{ timingStatus }}</span>
        <span v-if="timing && !isTimingError">{{ t('monitor.refreshTime') }}: {{ timingTime }}</span>
        <span v-else-if="isTimingError && listRefreshedAt">{{ t('monitor.lastSuccessTime') }}: {{ lastSuccessTimeText }}</span>
        <span v-else-if="isTimingError">{{ t('monitor.noSuccessfulRefresh') }}</span>
        <span v-if="timingDuration != null">{{ t('monitor.refreshDuration') }}: {{ formatTimingMs(timingDuration) }}</span>
        <span v-if="timing?.seq != null">{{ t('monitor.refreshSeq') }}: {{ timing.seq }}</span>
        <span v-if="timing?.error" class="mpt-status-error" :title="timing.error">{{ t('monitor.refreshError') }}: {{ timing.error }}</span>
      </div>
      <span class="mpt-count">{{ t('monitor.processCount') }}: {{ filteredProcesses.length }} / {{ processes.length }}</span>
    </div>

    <div class="mpt-body" :class="{ 'has-dock': detailTabs.length > 0 }">
      <div class="mpt-table-wrap">
        <el-table
          ref="tableRef"
          :data="visibleProcesses"
          row-key="pid"
          size="small"
          border
          height="100%"
          class="mpt-table"
          v-loading="loading"
          @row-click="openProcessDetail"
        >
          <el-table-column prop="pid" :width="uiPx(80)">
            <template #header>
              <ProcessSortHeader prop="pid" label="PID" :sort="sortState" @toggle="toggleSort" />
            </template>
          </el-table-column>
          <el-table-column prop="name" :min-width="uiPx(130)" show-overflow-tooltip>
            <template #header>
              <ProcessSortHeader prop="name" :label="t('monitor.processName')" :sort="sortState" @toggle="toggleSort" />
            </template>
            <template #default="{ row }">{{ row.name || '-' }}</template>
          </el-table-column>
          <el-table-column prop="user" :width="uiPx(100)">
            <template #header>
              <ProcessSortHeader prop="user" :label="t('monitor.user')" :sort="sortState" @toggle="toggleSort" />
            </template>
          </el-table-column>
          <el-table-column prop="state" :width="uiPx(80)">
            <template #header>
              <ProcessSortHeader prop="state" :label="t('monitor.state')" :sort="sortState" @toggle="toggleSort" />
            </template>
            <template #default="{ row }">{{ row.state ? String(row.state)[0] : '-' }}</template>
          </el-table-column>
          <el-table-column prop="cpu" :width="uiPx(88)">
            <template #header>
              <ProcessSortHeader prop="cpu" :label="t('monitor.cpu')" :sort="sortState" @toggle="toggleSort" />
            </template>
            <template #default="{ row }">{{ row.cpu }}%</template>
          </el-table-column>
          <el-table-column prop="mem" :width="uiPx(118)">
            <template #header>
              <ProcessSortHeader prop="mem" :label="t('monitor.mem')" :sort="sortState" @toggle="toggleSort" />
            </template>
            <template #default="{ row }">
              <span class="mpt-mem-pct">{{ row.mem }}%</span>
              <span v-if="absoluteMem(row)" class="mpt-mem-abs">{{ absoluteMem(row) }}</span>
            </template>
          </el-table-column>
          <el-table-column prop="cmd" :min-width="uiPx(260)">
            <template #header>
              <ProcessSortHeader prop="cmd" :label="t('monitor.cmd')" :sort="sortState" @toggle="toggleSort" />
            </template>
            <template #default="{ row }">
              <ProcessCommandCell :text="row.cmd || '-'" :row="row" @open-detail="openProcessDetail" />
            </template>
          </el-table-column>
          <el-table-column :label="''" :width="uiPx(86)" align="center" class-name="mpt-act-cell">
            <template #default="{ row }">
              <el-button size="small" @click.stop="openProcessDetail(row)">
                {{ t('monitor.viewDetail') }}
              </el-button>
            </template>
          </el-table-column>
        </el-table>
      </div>

      <div v-if="detailTabs.length" class="mpt-dock" :class="{ collapsed: dockCollapsed }">
        <div class="mpt-dock-header">
          <div class="mpt-dock-tabs">
            <div
              v-for="tab in detailTabs"
              :key="tab.pid"
              class="mpt-dock-tab"
              :class="{ active: tab.pid === activeDetailPid, missing: tab.missing }"
              @click="activateDetailTab(tab.pid)"
            >
              <span class="mpt-dock-tab-label" :title="detailTabLabel(tab)">{{ detailTabLabel(tab) }}</span>
              <button
                class="mpt-dock-tab-close"
                :aria-label="t('monitor.closeDetailTab')"
                :title="t('monitor.closeDetailTab')"
                @click.stop="closeDetailTab(tab.pid)"
              >
                <Close />
              </button>
            </div>
          </div>
          <button
            class="mpt-dock-collapse"
            :aria-label="dockCollapsed ? t('monitor.expandDetailDock') : t('monitor.collapseDetailDock')"
            :title="dockCollapsed ? t('monitor.expandDetailDock') : t('monitor.collapseDetailDock')"
            @click="dockCollapsed = !dockCollapsed"
          >
            <ChevronUp v-if="dockCollapsed" />
            <ChevronDown v-else />
          </button>
        </div>

        <div v-if="activeDetail" v-show="!dockCollapsed" ref="detailDockBodyRef" class="mpt-dock-body" tabindex="-1">
          <div class="mpt-detail-head">
            <span class="mpt-detail-title">{{ t('monitor.processDetail') }} · {{ activeDetail.name || activeDetail.pid }}</span>
            <span v-if="activeDetail.missing" class="mpt-detail-missing">{{ t('monitor.processExited') }}</span>
            <span v-if="activeDetail.detailLoading && !activeDetail.detail" class="mpt-detail-hint">{{ t('monitor.loading') }}</span>
          </div>
          <div v-if="detailSearchOpen" class="mpt-detail-search" @click.stop>
            <el-input
              ref="detailSearchInputRef"
              v-model="detailSearch"
              size="small"
              clearable
              :placeholder="t('monitor.detailFindPlaceholder')"
              class="mpt-detail-search-input"
              @keydown.enter.prevent="onDetailSearchEnter"
              @keydown.esc.prevent.stop="closeDetailSearch"
            />
            <span
              class="mpt-detail-search-count"
              :class="{ 'is-empty': detailSearchQuery && detailMatchTotal === 0 }"
            >{{ detailSearchCountText }}</span>
            <button
              type="button"
              class="mpt-detail-search-btn"
              :title="t('monitor.findPrev')"
              :aria-label="t('monitor.findPrev')"
              :disabled="!detailMatchTotal"
              @click="gotoDetailMatch(-1)"
            >↑</button>
            <button
              type="button"
              class="mpt-detail-search-btn"
              :title="t('monitor.findNext')"
              :aria-label="t('monitor.findNext')"
              :disabled="!detailMatchTotal"
              @click="gotoDetailMatch(1)"
            >↓</button>
            <button
              type="button"
              class="mpt-detail-search-btn"
              :title="t('monitor.closeDetailFind')"
              :aria-label="t('monitor.closeDetailFind')"
              @click="closeDetailSearch"
            >×</button>
          </div>
          <div class="mpt-detail-body">
            <div class="mpt-live-box">
              <div class="mpt-detail-row">
                <span class="mpt-detail-label">{{ t('monitor.liveCpu') }}</span>
                <span class="mpt-detail-value">{{ formatPercent(activeDetail.row?.cpu) }}</span>
              </div>
              <div class="mpt-detail-row">
                <span class="mpt-detail-label">{{ t('monitor.liveMem') }}</span>
                <span class="mpt-detail-value">
                  {{ formatPercent(activeDetail.row?.mem) }}
                  <span v-if="activeDetail.row && absoluteMem(activeDetail.row)" class="mpt-mem-abs">{{ absoluteMem(activeDetail.row) }}</span>
                </span>
              </div>
              <div class="mpt-detail-row">
                <span class="mpt-detail-label">{{ t('monitor.lastSuccessTime') }}</span>
                <span class="mpt-detail-value">{{ lastSuccessTimeText }}</span>
              </div>
            </div>

            <div v-if="activeDetail.detailUnavailable" class="mpt-detail-warn">
              {{ t('monitor.detailUnavailable') }}
              <span v-if="activeDetail.detailError">: {{ activeDetail.detailError }}</span>
            </div>

            <div v-if="activeDetail.detail" class="mpt-detail-rows">
              <div v-for="row in detailDisplayRows" :key="row.key" class="mpt-detail-row">
                <span class="mpt-detail-label">{{ row.label }}</span>
                <span
                  class="mpt-detail-value"
                  :class="{ cmdline: row.key === 'cmdline', multiline: row.key === 'fd' || row.key === 'io' }"
                ><SearchHighlight
                  :text="row.text"
                  :query="detailSearchQuery"
                  :start-index="detailSearchStart(row.key)"
                  :active-index="activeDetailMatch"
                /></span>
              </div>
            </div>
            <div v-else-if="!activeDetail.detailLoading" class="mpt-detail-empty">{{ t('monitor.detailUnavailable') }}</div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onActivated, onDeactivated, onMounted, onUnmounted, ref, watch } from 'vue'
import { Close } from '@element-plus/icons-vue'
import { ChevronDown, ChevronUp } from '@lucide/vue'
import { Events } from '@wailsio/runtime'
import { GetProcessDetail, SetMonitorActiveTab, SetMonitorPaused, SetMonitorProcessDialog } from '../../bindings/github.com/ys-ll/uniterm/app'
import { useI18n } from '../i18n'
import { msg } from '../services/message'
import { useCompanionStore } from '../stores/companionStore'
import { usePanelStore } from '../stores/panelStore'
import { uiPx } from '../utils/uiScale'
import { formatBytes } from '../utils/monitorDisk'
import {
  filterProcesses,
  mergeProcessList,
  sortProcessList,
  type MonitorProcess,
  type ProcessSortState,
} from '../utils/monitorProcesses'
import {
  extractTiming,
  fallbackTiming,
  formatTimingMs,
  formatTimingTime,
  timingDurationMs,
  timingStatusLabel,
  timingTimestamp,
  type MonitorTiming,
} from '../utils/monitorTiming'
import ProcessSortHeader from './ProcessSortHeader.vue'
import ProcessCommandCell from './ProcessCommandCell.vue'
import SearchHighlight from './SearchHighlight.vue'

const props = defineProps<{
  sessionId: string
  sourcePanelId?: string
}>()

defineOptions({ name: 'MonitorProcessTab' })

interface ProcessDetailTab {
  pid: number
  name: string
  // Last known row from the full process list; kept as a snapshot when the
  // process disappears from later frames.
  row: MonitorProcess | null
  missing: boolean
  detail: Record<string, any> | null
  detailLoading: boolean
  detailError: string
  detailUnavailable: boolean
}

interface DetailDisplayRow {
  key: string
  label: string
  text: string
}

const { t } = useI18n()
const companionStore = useCompanionStore()
const panelStore = usePanelStore()
const search = ref('')
const processes = ref<MonitorProcess[]>([])
const loading = ref(false)
const sortState = ref<ProcessSortState | null>(null)
const tableRef = ref<any>(null)
const visiblePages = ref(1)
const timing = ref<MonitorTiming | null>(null)
const listRefreshedAt = ref(0)
const detailTabs = ref<ProcessDetailTab[]>([])
const activeDetailPid = ref<number | null>(null)
const dockCollapsed = ref(false)
const detailDockBodyRef = ref<HTMLElement | null>(null)
const detailSearchOpen = ref(false)
const detailSearch = ref('')
const detailSearchIndex = ref(0)
const detailSearchInputRef = ref<any>(null)

const PAGE_SIZE = 200
const NEAR_BOTTOM_PX = 300
let scrollWrap: HTMLElement | null = null
let unsub: (() => void) | null = null
let liveStarted = false
let liveSessionId = ''
let componentActive = false
let ensureToken = 0
let lastPanelSessionId = ''

const resolvedSessionId = computed(() =>
  props.sourcePanelId ? companionStore.monitorSessionIdForPanel(props.sourcePanelId) : props.sessionId
)
const filteredProcesses = computed(() => filterProcesses(processes.value, search.value))
const sortedProcesses = computed(() => sortProcessList(filteredProcesses.value, sortState.value))
const visibleProcesses = computed(() => sortedProcesses.value.slice(0, visiblePages.value * PAGE_SIZE))
const activeDetail = computed(() => detailTabs.value.find(tab => tab.pid === activeDetailPid.value) ?? null)
const timingDuration = computed(() => timingDurationMs(timing.value))
const timingTime = computed(() => formatTimingTime(timingTimestamp(timing.value) ?? (listRefreshedAt.value || null)))
const timingStatus = computed(() => timingStatusLabel(t, timing.value))
const isTimingError = computed(() => timing.value?.status === 'error')
const lastSuccessTimeText = computed(() => formatTimingTime(listRefreshedAt.value || null))
const detailSearchQuery = computed(() => detailSearch.value.trim())

function formatPercent(value: unknown): string {
  if (value == null || value === '') return '-'
  const n = Number(value)
  return Number.isFinite(n) ? `${n}%` : '-'
}

function formatIo(value: number | undefined): string {
  if (value == null) return '-'
  return formatBytes(value)
}

function detailValue(value: unknown): string {
  if (value == null || value === '') return '-'
  return String(value)
}

function absoluteMem(row: MonitorProcess | null | undefined): string {
  if (!row) return ''
  const bytes = Number(row.memBytes ?? row.rssBytes)
  if (Number.isFinite(bytes) && bytes > 0) return formatBytes(bytes)
  const kb = Number(row.rssKB ?? row.rssKb ?? row.rssKBytes)
  if (Number.isFinite(kb) && kb > 0) return formatBytes(kb * 1024)
  return ''
}

function formatFdBlock(fd: any): string {
  return [
    `${t('monitor.detail.fdTotal')}: ${fd.total ?? 0}`,
    `${t('monitor.detail.fdFiles')}: ${fd.files ?? 0}`,
    `${t('monitor.detail.fdSockets')}: ${fd.sockets ?? 0}`,
    `${t('monitor.detail.fdPipes')}: ${fd.pipes ?? 0}`,
    `${t('monitor.detail.fdAnons')}: ${fd.anons ?? 0}`,
    `${t('monitor.detail.fdDevs')}: ${fd.devs ?? 0}`,
    `${t('monitor.detail.fdOthers')}: ${fd.others ?? 0}`,
  ].join('\n')
}

function formatIoBlock(io: any): string {
  return [
    `rchar: ${formatIo(io.rchar)}`,
    `wchar: ${formatIo(io.wchar)}`,
    `read_bytes: ${formatIo(io.read_bytes)}`,
    `write_bytes: ${formatIo(io.write_bytes)}`,
  ].join('\n')
}

const detailDisplayRows = computed<DetailDisplayRow[]>(() => {
  const d = activeDetail.value?.detail
  if (!d) return []
  const rows: DetailDisplayRow[] = [
    { key: 'pid', label: t('monitor.detail.pid'), text: detailValue(d.pid ?? activeDetail.value?.pid) },
    { key: 'ppid', label: t('monitor.detail.ppid'), text: detailValue(d.ppid) },
    { key: 'name', label: t('monitor.processName'), text: detailValue(d.name ?? activeDetail.value?.name) },
    { key: 'state', label: t('monitor.detail.state'), text: detailValue(d.state) },
    { key: 'threads', label: t('monitor.detail.threads'), text: detailValue(d.threads) },
    { key: 'exe', label: t('monitor.detail.exe'), text: detailValue(d.exe) },
    { key: 'cwd', label: t('monitor.detail.cwd'), text: detailValue(d.cwd) },
    { key: 'cmdline', label: t('monitor.detail.cmdline'), text: detailValue(d.cmdline) },
    { key: 'startTime', label: t('monitor.detail.startTime'), text: detailValue(d.startTime) },
    { key: 'fd', label: t('monitor.detail.fd'), text: d.fd ? formatFdBlock(d.fd) : '-' },
    { key: 'vmRss', label: t('monitor.detail.vmRss'), text: detailValue(d.vmRss) },
    { key: 'vmSize', label: t('monitor.detail.vmSize'), text: detailValue(d.vmSize) },
    { key: 'cpuTicks', label: t('monitor.detail.cpuTicks'), text: detailValue(d.cpuTicks) },
  ]
  if (d.voluntaryCtxSwitches != null || d.nonvoluntaryCtxSwitches != null) {
    rows.push({
      key: 'ctxSwitches',
      label: t('monitor.detail.ctxSwitches'),
      text: `vol: ${d.voluntaryCtxSwitches ?? 0} / nonvol: ${d.nonvoluntaryCtxSwitches ?? 0}`,
    })
  }
  if (d.io) {
    rows.push({ key: 'io', label: t('monitor.detail.io'), text: formatIoBlock(d.io) })
  }
  return rows
})

function countMatches(text: string, query: string): number {
  if (!query) return 0
  const lower = text.toLowerCase()
  const needle = query.toLowerCase()
  let count = 0
  let pos = 0
  while (pos <= lower.length) {
    const idx = lower.indexOf(needle, pos)
    if (idx === -1) break
    count++
    pos = idx + needle.length
  }
  return count
}

const detailMatchLayout = computed(() => {
  const query = detailSearchQuery.value
  const starts: Record<string, number> = {}
  let total = 0
  for (const row of detailDisplayRows.value) {
    starts[row.key] = total
    total += countMatches(row.text, query)
  }
  return { starts, total }
})
const detailMatchTotal = computed(() => detailMatchLayout.value.total)
const activeDetailMatch = computed(() => {
  const total = detailMatchTotal.value
  if (!total) return 0
  return ((detailSearchIndex.value % total) + total) % total
})
const detailSearchCountText = computed(() => {
  if (!detailSearchQuery.value) return ''
  if (!detailMatchTotal.value) return t('monitor.detailFindNoResult')
  return `${activeDetailMatch.value + 1} / ${detailMatchTotal.value}`
})

function detailSearchStart(key: string): number {
  return detailMatchLayout.value.starts[key] ?? 0
}

function scrollActiveMatch() {
  void nextTick(() => {
    const hit = detailDockBodyRef.value?.querySelector?.('.search-hit.is-active') as HTMLElement | null
    hit?.scrollIntoView?.({ block: 'center', inline: 'nearest' })
  })
}

watch(detailSearch, () => {
  detailSearchIndex.value = 0
  scrollActiveMatch()
})

watch(activeDetailPid, () => {
  detailSearchOpen.value = false
  detailSearch.value = ''
  detailSearchIndex.value = 0
})

function isEditableTarget(target: EventTarget | null): boolean {
  const el = target as HTMLElement | null
  if (!el) return false
  if (el.isContentEditable) return true
  const tag = el.tagName?.toUpperCase()
  return tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT'
}

async function openDetailSearch() {
  if (!activeDetail.value) return
  detailSearchOpen.value = true
  await nextTick()
  const input = detailSearchInputRef.value?.input
    ?? detailSearchInputRef.value?.$el?.querySelector?.('input')
    ?? detailSearchInputRef.value
  input?.focus?.()
  input?.select?.()
  scrollActiveMatch()
}

function closeDetailSearch() {
  detailSearchOpen.value = false
  detailSearch.value = ''
  detailSearchIndex.value = 0
}

function gotoDetailMatch(delta: number) {
  const total = detailMatchTotal.value
  if (!total) return
  detailSearchIndex.value = (activeDetailMatch.value + delta + total) % total
  scrollActiveMatch()
}

function onDetailSearchEnter(e: KeyboardEvent) {
  gotoDetailMatch(e.shiftKey ? -1 : 1)
}

function onRootKeydown(e: KeyboardEvent) {
  if (!activeDetail.value) return
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'f') {
    const target = e.target as HTMLElement | null
    if (isEditableTarget(target) && !target?.closest?.('.mpt-detail-search')) return
    e.preventDefault()
    e.stopPropagation()
    void openDetailSearch()
    return
  }
  if (e.key === 'Escape' && detailSearchOpen.value) {
    e.preventDefault()
    e.stopPropagation()
    closeDetailSearch()
  }
}

function detailTabLabel(tab: ProcessDetailTab): string {
  return tab.name ? `${tab.pid} ${tab.name}` : `PID ${tab.pid}`
}

function toggleSort(prop: string) {
  const current = sortState.value
  if (current?.prop === prop) {
    sortState.value = { prop, order: current.order === 'desc' ? 'asc' : 'desc' }
  } else {
    sortState.value = { prop, order: 'desc' }
  }
  visiblePages.value = 1
}

watch(search, () => { visiblePages.value = 1 })

function onTableScroll() {
  if (!scrollWrap) return
  requestAnimationFrame(() => {
    if (!scrollWrap) return
    const { scrollTop, clientHeight, scrollHeight } = scrollWrap
    if (scrollHeight - scrollTop - clientHeight < NEAR_BOTTOM_PX) {
      visiblePages.value += 1
    }
  })
}

function bindTableScroll() {
  const el = (tableRef.value?.$el ?? null) as HTMLElement | null
  const wrap = el?.querySelector('.el-scrollbar__wrap') as HTMLElement | null
  if (wrap && !wrap.dataset.lazyBinded) {
    wrap.dataset.lazyBinded = '1'
    wrap.addEventListener('scroll', onTableScroll, { passive: true })
  }
  scrollWrap = wrap
}

function updateDetailRows(rows: MonitorProcess[]) {
  const byPid = new Map<number, MonitorProcess>()
  for (const row of rows) byPid.set(Number(row.pid), row)
  for (const tab of detailTabs.value) {
    const found = byPid.get(tab.pid)
    if (found) {
      tab.row = found
      tab.missing = false
      if (found.name) tab.name = String(found.name)
    } else {
      // Keep the previous row/detail snapshot and flag it as gone instead of
      // dropping the tab or crashing on undefined fields.
      tab.missing = true
    }
  }
}

function handleProcessesPayload(payload: any) {
  const now = Date.now()
  const frameTiming = extractTiming(payload)
  const rows = Array.isArray(payload.processes) ? payload.processes as MonitorProcess[] : null
  const isError = frameTiming?.status === 'error'
  // Error frames keep both the last good rows and the last success timestamp:
  // a failed attempt must never look like a successful live refresh.
  if (rows && !isError) {
    processes.value = mergeProcessList(processes.value, rows)
    updateDetailRows(processes.value)
    listRefreshedAt.value = timingTimestamp(frameTiming) ?? now
  }
  const nextTiming = frameTiming ?? fallbackTiming({
    rowCount: rows?.length ?? processes.value.length,
    now,
  })
  timing.value = nextTiming
  if (!isError && !frameTiming) {
    listRefreshedAt.value = timingTimestamp(nextTiming) ?? now
  }
  loading.value = false
  void nextTick(() => bindTableScroll())
}

function bindDataListener(sid: string) {
  unsub?.()
  unsub = null
  if (!sid) return
  unsub = Events.On('session:data', (ev) => {
    const data: any = ev.data
    if (data?.id !== sid) return
    if (typeof data.data === 'string' && data.data.includes('[Connection failed:')) return
    try {
      const payload = typeof data.data === 'string' ? JSON.parse(data.data) : data.data
      // Only full-process frames feed this tab. Performance/topProcesses frames
      // (and their timing) are ignored so out-of-order delivery cannot disturb
      // the process list or its refresh status.
      if (payload?.type !== 'processes') return
      handleProcessesPayload(payload)
    } catch { /* ignore non-JSON frames */ }
  })
}

function clearSessionData() {
  processes.value = []
  detailTabs.value = []
  activeDetailPid.value = null
  timing.value = null
  listRefreshedAt.value = 0
  detailSearchOpen.value = false
  detailSearch.value = ''
  detailSearchIndex.value = 0
}

function bindSession(sid: string) {
  if (!sid) return
  if (liveSessionId === sid && unsub) return
  if (liveSessionId && liveSessionId !== sid) {
    const old = liveSessionId
    SetMonitorProcessDialog(old, false).catch(() => {})
    unsub?.()
    unsub = null
    clearSessionData()
  }
  liveSessionId = sid
  loading.value = true
  bindDataListener(sid)
  SetMonitorActiveTab(sid, 'overview').catch(() => {})
  SetMonitorPaused(sid, false).catch(() => {})
  SetMonitorProcessDialog(sid, true).catch(() => { loading.value = false })
  void nextTick(() => bindTableScroll())
}

async function ensureAndBind() {
  const token = ++ensureToken
  let sid = ''
  if (props.sourcePanelId) {
    loading.value = true
    try {
      sid = (await companionStore.ensureMonitor(props.sourcePanelId)) || ''
    } catch {
      sid = ''
    }
    if (token !== ensureToken || !componentActive || !liveStarted) return
  } else {
    sid = props.sessionId
  }
  if (!sid) {
    loading.value = false
    return
  }
  bindSession(sid)
}

async function startLive() {
  if (liveStarted || !componentActive) return
  if (props.sourcePanelId) {
    liveStarted = true
    await ensureAndBind()
  } else if (props.sessionId) {
    liveStarted = true
    bindSession(props.sessionId)
  }
}

function stopLive() {
  liveStarted = false
  ensureToken++
  const sid = liveSessionId || resolvedSessionId.value || (props.sourcePanelId ? '' : props.sessionId)
  liveSessionId = ''
  unsub?.()
  unsub = null
  if (sid) SetMonitorProcessDialog(sid, false).catch(() => {})
  loading.value = false
}

function currentDetailSessionId(): string {
  return liveSessionId || resolvedSessionId.value || (props.sourcePanelId ? '' : props.sessionId)
}

async function fetchDetail(pid: number) {
  const sid = currentDetailSessionId()
  const current = detailTabs.value.find(tab => tab.pid === pid)
  if (!current) return
  if (!sid) {
    current.detailLoading = false
    current.detailUnavailable = true
    return
  }
  current.detailLoading = true
  current.detailError = ''
  try {
    const result = await GetProcessDetail(sid, pid)
    const item = detailTabs.value.find(tab => tab.pid === pid)
    if (!item) return
    item.detail = result ?? null
    item.detailUnavailable = !result
  } catch (e: any) {
    const item = detailTabs.value.find(tab => tab.pid === pid)
    if (!item) return
    item.detailUnavailable = true
    item.detailError = e?.message || String(e || '')
    msg.error(e?.message || t('monitor.detailUnavailable'))
  } finally {
    const item = detailTabs.value.find(tab => tab.pid === pid)
    if (item) item.detailLoading = false
  }
}

function focusDetailDock() {
  void nextTick(() => detailDockBodyRef.value?.focus?.())
}

function openProcessDetail(row: MonitorProcess) {
  const sid = currentDetailSessionId()
  if (!sid) return
  const pid = Number(row.pid)
  dockCollapsed.value = false
  const existing = detailTabs.value.find(tab => tab.pid === pid)
  if (existing) {
    activeDetailPid.value = pid
    existing.row = row
    existing.missing = false
    if (row.name) existing.name = String(row.name)
    focusDetailDock()
    return
  }
  detailTabs.value.push({
    pid,
    name: String(row.name ?? ''),
    row,
    missing: false,
    detail: null,
    detailLoading: true,
    detailError: '',
    detailUnavailable: false,
  })
  activeDetailPid.value = pid
  void fetchDetail(pid)
  focusDetailDock()
}

function activateDetailTab(pid: number) {
  if (!detailTabs.value.some(tab => tab.pid === pid)) return
  activeDetailPid.value = pid
  dockCollapsed.value = false
  focusDetailDock()
}

function closeDetailTab(pid: number) {
  const idx = detailTabs.value.findIndex(tab => tab.pid === pid)
  if (idx === -1) return
  detailTabs.value.splice(idx, 1)
  if (activeDetailPid.value === pid) {
    const next = detailTabs.value[idx] ?? detailTabs.value[idx - 1] ?? null
    activeDetailPid.value = next ? next.pid : null
  }
  if (detailTabs.value.length === 0) dockCollapsed.value = false
}

onMounted(() => {
  componentActive = true
  startLive()
})

onActivated(() => {
  componentActive = true
  startLive()
})

onDeactivated(() => {
  componentActive = false
  stopLive()
})

onUnmounted(() => {
  componentActive = false
  stopLive()
})

watch(resolvedSessionId, (sid, oldSid) => {
  if (!componentActive || !liveStarted || sid === oldSid) return
  if (!sid) {
    if (liveSessionId) {
      const old = liveSessionId
      liveSessionId = ''
      unsub?.()
      unsub = null
      SetMonitorProcessDialog(old, false).catch(() => {})
      loading.value = false
    }
    return
  }
  if (sid !== liveSessionId) bindSession(sid)
})

watch(
  () => props.sourcePanelId ? panelStore.getPanel(props.sourcePanelId)?.sessionId : '',
  (panelSid) => {
    if (!props.sourcePanelId || !panelSid) return
    const changed = !!lastPanelSessionId && lastPanelSessionId !== panelSid
    lastPanelSessionId = panelSid
    if (changed && componentActive && liveStarted) void ensureAndBind()
  },
  { immediate: true },
)

watch(() => props.sourcePanelId, () => {
  if (!componentActive || !liveStarted) return
  stopLive()
  void startLive()
})
</script>

<style scoped>
.mpt-root {
  display: flex;
  flex-direction: column;
  gap: 0.625rem;
  height: 100%;
  min-height: 0;
  padding: 0.75rem;
  background: var(--bg-base);
  box-sizing: border-box;
}

.mpt-toolbar {
  display: flex;
  align-items: center;
  gap: 0.75rem;
  flex-shrink: 0;
  flex-wrap: wrap;
}

.mpt-search {
  width: min(22rem, 55%);
}

.mpt-status {
  display: flex;
  align-items: center;
  gap: 0.625rem;
  flex-wrap: wrap;
  flex: 1;
  min-width: 0;
  font-size: 0.75rem;
  color: var(--text-muted);
  font-variant-numeric: tabular-nums;
}

.mpt-status.is-error .mpt-status-state {
  color: var(--error);
}

.mpt-status-error {
  color: var(--error);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 100%;
}

.mpt-count {
  font-size: 0.75rem;
  color: var(--text-muted);
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}

.mpt-body {
  display: flex;
  flex-direction: column;
  flex: 1;
  min-height: 0;
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-sm);
  overflow: hidden;
}

.mpt-table-wrap {
  flex: 1;
  min-width: 0;
  min-height: 0;
}

.mpt-table {
  height: 100%;
}

.mpt-table :deep(.el-table__row) {
  cursor: pointer;
}

.mpt-table :deep(.cell) {
  user-select: text;
}

.mpt-table :deep(.el-table--border .el-table__cell) {
  border-right: none;
}

.mpt-dock {
  display: flex;
  flex-direction: column;
  flex: 0 0 42%;
  min-width: 0;
  max-width: 100%;
  border-top: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  min-height: 0;
}

.mpt-dock.collapsed {
  flex: 0 0 auto;
}

.mpt-dock-header {
  display: flex;
  align-items: center;
  gap: 0.375rem;
  padding: 0.25rem 0.375rem;
  border-bottom: 1px solid var(--border-subtle);
  background: var(--bg-surface);
  flex-shrink: 0;
  min-width: 0;
}

.mpt-dock-tabs {
  display: flex;
  align-items: center;
  gap: 0.25rem;
  flex: 1;
  min-width: 0;
  overflow-x: auto;
  scrollbar-width: none;
}

.mpt-dock-tabs::-webkit-scrollbar {
  display: none;
}

.mpt-dock-tab {
  display: inline-flex;
  align-items: center;
  gap: 0.25rem;
  max-width: 13rem;
  padding: 0.25rem 0.375rem 0.25rem 0.5rem;
  border-radius: var(--radius-sm);
  border: 1px solid transparent;
  background: transparent;
  color: var(--text-secondary);
  font-size: 0.75rem;
  cursor: pointer;
  flex-shrink: 0;
  user-select: none;
}

.mpt-dock-tab:hover {
  background: var(--bg-hover);
  color: var(--text-primary);
}

.mpt-dock-tab.active {
  background: var(--accent-subtle);
  border-color: var(--accent-subtle);
  color: var(--accent);
}

.mpt-dock-tab.missing .mpt-dock-tab-label {
  color: var(--warning);
}

.mpt-dock-tab-label {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.mpt-dock-tab-close {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 1rem;
  height: 1rem;
  padding: 0;
  border: none;
  border-radius: var(--radius-sm);
  background: transparent;
  color: var(--text-muted);
  cursor: pointer;
  flex-shrink: 0;
}

.mpt-dock-tab-close:hover {
  color: var(--text-primary);
  background: var(--bg-active);
}

.mpt-dock-tab-close :deep(svg) {
  width: 0.75rem;
  height: 0.75rem;
}

.mpt-dock-collapse {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 1.5rem;
  height: 1.5rem;
  padding: 0;
  border: none;
  border-radius: var(--radius-sm);
  background: transparent;
  color: var(--text-secondary);
  cursor: pointer;
  flex-shrink: 0;
}

.mpt-dock-collapse:hover {
  background: var(--bg-hover);
  color: var(--text-primary);
}

.mpt-dock-collapse :deep(svg) {
  width: 0.875rem;
  height: 0.875rem;
}

.mpt-dock-body {
  display: flex;
  flex-direction: column;
  flex: 1;
  min-height: 0;
}

.mpt-detail-head {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  padding: 0.5rem 0.75rem;
  border-bottom: 1px solid var(--border-subtle);
  flex-shrink: 0;
  min-width: 0;
}

.mpt-detail-title {
  font-size: 0.8125rem;
  font-weight: 600;
  color: var(--text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.mpt-detail-missing {
  font-size: 0.6875rem;
  color: var(--warning);
  background: var(--warning-subtle);
  border-radius: var(--radius-sm);
  padding: 0.0625rem 0.375rem;
  flex-shrink: 0;
}

.mpt-detail-hint {
  font-size: 0.6875rem;
  color: var(--text-muted);
  margin-left: auto;
  flex-shrink: 0;
}

.mpt-dock-body:focus {
  outline: none;
}

.mpt-detail-search {
  display: flex;
  align-items: center;
  gap: 0.375rem;
  padding: 0.375rem 0.75rem;
  border-bottom: 1px solid var(--border-subtle);
  background: var(--bg-surface);
  flex-shrink: 0;
  min-width: 0;
}

.mpt-detail-search-input {
  width: min(20rem, 48%);
}

.mpt-detail-search-count {
  font-size: 0.6875rem;
  color: var(--text-muted);
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}

.mpt-detail-search-count.is-empty {
  color: var(--error);
}

.mpt-detail-search-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 1.5rem;
  height: 1.5rem;
  padding: 0;
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-sm);
  background: transparent;
  color: var(--text-secondary);
  cursor: pointer;
  flex-shrink: 0;
}

.mpt-detail-search-btn:hover:not(:disabled) {
  color: var(--text-primary);
  border-color: var(--accent);
}

.mpt-detail-search-btn:disabled {
  opacity: 0.45;
  cursor: default;
}

.mpt-mem-pct {
  display: block;
}

.mpt-mem-abs {
  display: inline-block;
  margin-left: 0.25rem;
  color: var(--text-muted);
  font-size: 0.6875rem;
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}

.mpt-detail-body {
  flex: 1;
  min-height: 0;
  overflow: auto;
  padding: 0 0.75rem 0.75rem;
}

.mpt-live-box {
  border-bottom: 1px solid var(--border-subtle);
  margin-bottom: 0.25rem;
}

.mpt-detail-warn {
  margin: 0.5rem 0;
  padding: 0.375rem 0.5rem;
  border-radius: var(--radius-sm);
  background: var(--warning-subtle);
  color: var(--warning);
  font-size: 0.75rem;
  word-break: break-word;
}

.mpt-detail-rows {
  display: flex;
  flex-direction: column;
}

.mpt-detail-row {
  display: flex;
  gap: 0.75rem;
  padding: 0.5rem 0;
  border-bottom: 1px solid var(--border-subtle);
}

.mpt-detail-row:last-child {
  border-bottom: none;
}

.mpt-detail-label {
  width: 6.5rem;
  min-width: 6.5rem;
  flex-shrink: 0;
  font-size: 0.75rem;
  color: var(--text-muted);
}

.mpt-detail-value {
  flex: 1;
  min-width: 0;
  font-size: 0.75rem;
  color: var(--text-primary);
  font-family: var(--font-mono);
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  word-break: break-word;
  user-select: text;
}

.mpt-detail-value.cmdline,
.mpt-detail-value.multiline {
  white-space: pre-wrap;
  line-height: 1.5;
}

.mpt-io-stats {
  display: flex;
  flex-direction: column;
  gap: 0.125rem;
}

.mpt-detail-empty {
  display: flex;
  align-items: center;
  justify-content: center;
  min-height: 6rem;
  padding: 1rem;
  color: var(--text-muted);
  font-size: 0.75rem;
  text-align: center;
}

@media (max-width: 56rem) {
  .mpt-dock {
    flex: 0 0 45%;
  }
}
</style>
