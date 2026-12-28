// @vitest-environment jsdom
// Mount the real monitor overview sidebar and drive the two new interactions:
// disk rows open the I/O dialog and start/stop targeted sampling; the Top
// processes panel sorts descending on CPU/memory and opens the full dialog.
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, nextTick } from 'vue'
import ElementPlus from 'element-plus'
import { createPinia, setActivePinia } from 'pinia'
import MonitorOverviewSidebar from './MonitorOverviewSidebar.vue'
import { useTabStore } from '../stores/tabStore'

type Handler = (ev: { data: unknown }) => void

const { listeners, setDiskTarget, setProcessDialog, getDisks, activeTab, paused } = vi.hoisted(() => ({
  listeners: {} as Record<string, Set<Handler>>,
  setDiskTarget: vi.fn(),
  setProcessDialog: vi.fn(),
  getDisks: vi.fn(),
  activeTab: vi.fn(),
  paused: vi.fn(),
}))

vi.mock('@wailsio/runtime', () => ({
  Events: {
    On: vi.fn((name: string, cb: Handler) => {
      if (!listeners[name]) listeners[name] = new Set()
      listeners[name].add(cb)
      return () => { listeners[name]?.delete(cb) }
    }),
  },
}))
vi.mock('../../bindings/github.com/ys-ll/uniterm/app', () => ({
  GetDisks: getDisks,
  SetMonitorActiveTab: activeTab,
  SetMonitorPaused: paused,
  SetMonitorDiskIOTarget: setDiskTarget,
  SetMonitorProcessDialog: setProcessDialog,
  GetProcessDetail: vi.fn().mockResolvedValue({}),
}))
vi.mock('../i18n', () => ({ t: (key: string) => key, useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('../services/message', () => ({ msg: { error: vi.fn(), success: vi.fn(), warning: vi.fn() } }))
vi.mock('../stores/companionStore', () => ({
  useCompanionStore: () => ({
    currentMonitorSessionId: 's1',
    activeSshPanelId: 'panel-1',
    monitorVisible: true,
    ensureMonitor: vi.fn().mockResolvedValue('s1'),
    getMonitorViewCache: () => null,
    setMonitorViewCache: vi.fn(),
  }),
}))
vi.mock('../stores/panelStore', () => ({ usePanelStore: () => ({ getPanel: () => null }) }))
vi.mock('../stores/settingsStore', () => ({
  useSettingsStore: () => ({ settings: { monitorSections: {} } }),
}))

beforeAll(() => {
  ;(globalThis as any).ResizeObserver = class { observe() {} unobserve() {} disconnect() {} }
  ;(globalThis as any).matchMedia = () => ({ matches: false, addEventListener() {}, removeEventListener() {} })
})

let app: ReturnType<typeof createApp> | undefined
let pinia: ReturnType<typeof createPinia> | undefined

beforeEach(() => {
  pinia = createPinia()
  setActivePinia(pinia)
  setDiskTarget.mockReset().mockResolvedValue(undefined)
  setProcessDialog.mockReset().mockResolvedValue(undefined)
  getDisks.mockReset().mockResolvedValue([
    { name: 'sda1', mountPoint: '/mnt/data', used: '10G', total: '100G', usage: 10, fsType: 'ext4' },
  ])
  activeTab.mockReset().mockResolvedValue(undefined)
  paused.mockReset().mockResolvedValue(undefined)
  for (const key of Object.keys(listeners)) delete listeners[key]
})

afterEach(() => {
  app?.unmount()
  app = undefined
  document.body.innerHTML = ''
})

async function settle() {
  for (let i = 0; i < 5; i++) {
    await new Promise(r => setTimeout(r, 0))
    await nextTick()
  }
}

async function mountSidebar() {
  const root = document.createElement('div')
  document.body.appendChild(root)
  app = createApp(MonitorOverviewSidebar)
  app.use(pinia!)
  app.use(ElementPlus)
  app.mount(root)
  await settle()
  return root
}

function emitSession(payload: unknown) {
  for (const handler of listeners['session:data'] ?? []) {
    handler({ data: { id: 's1', data: JSON.stringify(payload) } })
  }
}

const text = (el: Element | null | undefined) => el?.textContent?.replace(/\s+/g, ' ').trim() ?? ''
const topRows = () => [...document.querySelectorAll('.top-row')]
const topCells = (row: Element) => [...row.querySelectorAll(':scope > .top-cpu, :scope > .top-mem, :scope > .top-cmd')].map(cell => text(cell))

describe('MonitorOverviewSidebar disk I/O and Top processes', () => {
  it('sorts Top processes only descending on CPU/memory and opens/reuses the process tab', async () => {
    const root = await mountSidebar()
    emitSession({
      type: 'performance',
      cpu: { usage: 10, cores: 4, load1: 0.1, load5: 0.2, load15: 0.3 },
      memory: { total: 16, used: 8, free: 8, usage: 50 },
      disk: { total: '100 GB', used: '50 GB', usage: 50 },
      topProcesses: [
        { pid: 1, name: 'lowcpu-highmem', cpu: 1, mem: 40, cmd: 'lowcpu-highmem --flag' },
        { pid: 2, name: 'highcpu-lowmem', cpu: 35, mem: 2, cmd: 'highcpu-lowmem --run' },
        { pid: 3, name: 'mid', cpu: 10, mem: 10, cmd: 'mid --cmd' },
      ],
    })
    await settle()

    // Default CPU descending.
    expect(topRows().map(topCells)).toEqual([
      ['35.0%', '2.0%', 'highcpu-lowmem --run'],
      ['10.0%', '10.0%', 'mid --cmd'],
      ['1.0%', '40.0%', 'lowcpu-highmem --flag'],
    ])
    const sortHeads = [...document.querySelectorAll('.top-sort-head')] as HTMLButtonElement[]
    expect(sortHeads).toHaveLength(2)
    expect(document.querySelector('.top-cmd-head')?.tagName).not.toBe('BUTTON')
    // CPU starts selected (red active class); memory is unselected (blue base class).
    expect(sortHeads[0].classList.contains('active')).toBe(true)
    expect(sortHeads[1].classList.contains('active')).toBe(false)

    // Memory click sorts descending; clicking CPU returns to CPU descending.
    sortHeads[1].click()
    await settle()
    expect(sortHeads[1].classList.contains('active')).toBe(true)
    expect(sortHeads[0].classList.contains('active')).toBe(false)
    expect(topRows()[0].textContent).toContain('lowcpu-highmem')
    sortHeads[0].click()
    await settle()
    expect(sortHeads[0].classList.contains('active')).toBe(true)
    expect(sortHeads[1].classList.contains('active')).toBe(false)
    expect(topRows()[0].textContent).toContain('highcpu-lowmem')

    // Card click opens a monitor-processes workspace tab for this session...
    const card = root.querySelector('.process-top-card') as HTMLElement
    card.click()
    await settle()
    const tabStore = useTabStore()
    const tabs = tabStore.tabs.filter(t => t.type === 'monitor-processes')
    expect(tabs).toHaveLength(1)
    expect(tabs[0]).toMatchObject({ type: 'monitor-processes', sessionId: 's1' })
    expect(tabStore.activeTabId).toBe(tabs[0].id)
    expect(setProcessDialog).not.toHaveBeenCalled()
    // ...and a repeated click reuses the existing tab instead of duplicating it.
    card.click()
    await settle()
    expect(tabStore.tabs.filter(t => t.type === 'monitor-processes')).toHaveLength(1)
    expect(tabStore.activeTabId).toBe(tabs[0].id)
  })

  it('keeps performance and Top refresh timing independent', async () => {
    await mountSidebar()
    emitSession({
      type: 'performance',
      timing: {
        seq: 7, startedAtMs: 1700000000000, sentAtMs: 1700000000100,
        remoteMs: 18, parseMs: 4, totalMs: 22, rowCount: 1, status: 'ok',
      },
      cpu: { usage: 10, cores: 4, load1: 0.1, load5: 0.2, load15: 0.3 },
      memory: { total: 16, used: 8, free: 8, usage: 50 },
      disk: { total: '100 GB', used: '50 GB', usage: 50 },
      topProcesses: [{ pid: 1, name: 'first', cpu: 5, mem: 5, cmd: 'first --run' }],
    })
    await settle()
    expect(text(document.querySelector('.perf-refresh-info'))).toContain('monitor.statusOk')
    expect(text(document.querySelector('.perf-refresh-info'))).toContain('22 ms')
    expect(text(document.querySelector('.perf-refresh-info'))).toContain('7')

    // Standalone topProcesses frame updates Top only; performance timing stays.
    emitSession({
      type: 'topProcesses',
      timing: { seq: 8, sentAtMs: 1700000000200, totalMs: 41, rowCount: 2, status: 'ok' },
      topProcesses: [
        { pid: 2, name: 'second', cpu: 35, mem: 2, cmd: 'second --run' },
        { pid: 1, name: 'first', cpu: 5, mem: 5, cmd: 'first --run' },
      ],
    })
    await settle()
    expect(topRows()[0].textContent).toContain('second')
    expect(text(document.querySelector('.top-refresh-info'))).toContain('41 ms')
    expect(text(document.querySelector('.top-refresh-info'))).toContain('8')
    expect(text(document.querySelector('.perf-refresh-info'))).toContain('22 ms')
    expect(text(document.querySelector('.perf-refresh-info'))).toContain('7')

    // Full-process frames must not disturb either card group.
    emitSession({
      type: 'processes',
      timing: { seq: 9, sentAtMs: 1700000000300, totalMs: 99, rowCount: 1, status: 'ok' },
      processes: [{ pid: 1, name: 'first', cpu: 5, mem: 5, cmd: 'first --run' }],
    })
    await settle()
    expect(topRows()[0].textContent).toContain('second')
    expect(text(document.querySelector('.top-refresh-info'))).toContain('41 ms')
    expect(text(document.querySelector('.perf-refresh-info'))).toContain('22 ms')

    // A Top error timing is shown without clearing Top data or performance state.
    emitSession({
      type: 'topProcesses',
      timing: { seq: 10, sentAtMs: 1700000000400, totalMs: 120, status: 'error', error: 'top timeout' },
    })
    await settle()
    expect(topRows()[0].textContent).toContain('second')
    expect(text(document.querySelector('.top-refresh-info'))).toContain('monitor.statusError')
    expect(text(document.querySelector('.top-refresh-info'))).toContain('top timeout')
    expect(text(document.querySelector('.perf-refresh-info'))).toContain('monitor.statusOk')
  })

  it('opens a disk detail dialog, samples the target and stops it on close', async () => {
    await mountSidebar()
    const diskRow = document.querySelectorAll('.detail-row.disk.clickable')[0] as HTMLElement
    expect(diskRow).toBeTruthy()
    diskRow.click()
    await settle()
    expect(setDiskTarget).toHaveBeenCalledWith('s1', '/mnt/data')

    emitSession({
      type: 'performance',
      disk: { total: '100 GB', used: '50 GB', usage: 50 },
      diskIO: {
        mountPoint: '/mnt/data',
        source: '/dev/sda1',
        device: 'sda1',
        supported: true,
        readBytesPerSec: 1048576,
        writeBytesPerSec: 2097152,
        readOpsPerSec: 12,
        writeOpsPerSec: 8,
        awaitMs: 1.25,
        aquSz: 0.5,
        utilPct: 42.5,
        inFlight: 2,
        sampleSec: 3,
      },
    })
    await settle()

    const dialog = [...document.querySelectorAll('.el-dialog')].find(d => text(d).includes('monitor.diskIO.title'))
    expect(dialog).toBeTruthy()
    const body = text(dialog)
    expect(body).toContain('1 MB/s')
    expect(body).toContain('2 MB/s')
    expect(body).toContain('1.25 ms')
    expect(body).toContain('42.5%')
    expect(body).toContain('3.00 s')

    ;(dialog?.querySelector('.el-dialog__headerbtn') as HTMLElement).click()
    await settle()
    expect(setDiskTarget).toHaveBeenCalledWith('s1', '')
  })
})
