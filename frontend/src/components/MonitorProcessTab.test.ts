// @vitest-environment jsdom
// Mount the standalone process workspace tab and drive its session:data path:
// activating start/stops collection, timing + refresh status render, search
// filters the full list, the bottom dock holds one detail tab per PID, and a
// process that disappears keeps its snapshot with an unavailable marker.
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, h, nextTick } from 'vue'
import ElementPlus from 'element-plus'
import MonitorProcessTab from './MonitorProcessTab.vue'
import { formatTimingTime } from '../utils/monitorTiming'

type Handler = (ev: { data: unknown }) => void

const { handlers } = vi.hoisted(() => ({ handlers: {} as Record<string, Handler> }))
const { setDialog, setActiveTab, setPaused, getDetail, showError } = vi.hoisted(() => ({
  setDialog: vi.fn(),
  setActiveTab: vi.fn(),
  setPaused: vi.fn(),
  getDetail: vi.fn(),
  showError: vi.fn(),
}))

vi.mock('@wailsio/runtime', () => ({
  Events: {
    On: vi.fn((name: string, cb: Handler) => {
      handlers[name] = cb
      return () => { delete handlers[name] }
    }),
  },
}))
vi.mock('../../bindings/github.com/ys-ll/uniterm/app', () => ({
  SetMonitorProcessDialog: setDialog,
  SetMonitorActiveTab: setActiveTab,
  SetMonitorPaused: setPaused,
  GetProcessDetail: getDetail,
}))
vi.mock('../i18n', () => ({ t: (key: string) => key, useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('../services/message', () => ({ msg: { error: showError, success: vi.fn(), warning: vi.fn() } }))
vi.mock('../stores/companionStore', () => ({
  useCompanionStore: () => ({
    monitorSessionIdForPanel: vi.fn(() => null),
    ensureMonitor: vi.fn().mockResolvedValue(null),
  }),
}))
vi.mock('../stores/panelStore', () => ({ usePanelStore: () => ({ getPanel: () => undefined }) }))

beforeAll(() => {
  ;(globalThis as any).ResizeObserver = class { observe() {} unobserve() {} disconnect() {} }
  ;(globalThis as any).matchMedia = () => ({ matches: false, addEventListener() {}, removeEventListener() {} })
})

let app: ReturnType<typeof createApp> | undefined

const FIXED_NOW = 1767323045000 // fixed fake clock for refresh-time display

beforeEach(() => {
  vi.useFakeTimers()
  vi.setSystemTime(FIXED_NOW)
  setDialog.mockReset().mockResolvedValue(undefined)
  setActiveTab.mockReset().mockResolvedValue(undefined)
  setPaused.mockReset().mockResolvedValue(undefined)
  showError.mockReset()
  getDetail.mockReset().mockImplementation(async (_sid: string, pid: number) => {
    if (pid === 20) {
      return {
        pid: 20, ppid: 1, name: 'nginx', state: 'S', threads: 4,
        exe: '/usr/sbin/nginx', cwd: '/', cmdline: '/usr/sbin/nginx -g daemon off;',
        startTime: '2026-01-01 00:00:00', vmRss: '12 MB', vmSize: '100 MB', cpuTicks: 123,
        fd: { total: 9, files: 4, sockets: 3, pipes: 1, anons: 1, devs: 0, others: 0 },
        io: { rchar: 1024, wchar: 2048, read_bytes: 512, write_bytes: 1024 },
      }
    }
    return {
      pid, ppid: 0, name: pid === 300 ? 'java' : 'systemd', state: 'S', threads: 1,
      exe: `/usr/bin/${pid}`, cwd: '/', cmdline: `process ${pid}`,
    }
  })
  for (const key of Object.keys(handlers)) delete handlers[key]
})

afterEach(() => {
  app?.unmount()
  app = undefined
  vi.clearAllTimers()
  vi.useRealTimers()
  document.body.innerHTML = ''
})

async function settle() {
  for (let i = 0; i < 6; i++) {
    await Promise.resolve()
    await nextTick()
    await vi.advanceTimersByTimeAsync(0)
    await nextTick()
  }
}

async function mountTab(sessionId = 's1') {
  const root = document.createElement('div')
  document.body.appendChild(root)
  app = createApp({
    setup() {
      return () => h(MonitorProcessTab, { sessionId })
    },
  })
  app.use(ElementPlus)
  app.mount(root)
  await settle()
  return root
}

function emitProcesses(processes: unknown[], timing?: Record<string, unknown>) {
  handlers['session:data']?.({
    data: {
      id: 's1',
      data: JSON.stringify({
        type: 'processes',
        processes,
        ...(timing ? { timing } : {}),
      }),
    },
  })
}

function emitOther(type: string, payload: Record<string, unknown>, timing?: Record<string, unknown>) {
  handlers['session:data']?.({
    data: {
      id: 's1',
      data: JSON.stringify({ type, ...payload, ...(timing ? { timing } : {}) }),
    },
  })
}

const bodyRows = () => [...document.body.querySelectorAll('.mpt-table .el-table__body tr')]
const rowText = (row: Element) => row.textContent?.replace(/\s+/g, ' ').trim() ?? ''
const dockTabs = () => [...document.body.querySelectorAll('.mpt-dock-tab')]
const settleText = (sel: string) => document.body.querySelector(sel)?.textContent?.replace(/\s+/g, ' ').trim() ?? ''

async function clickRow(index: number) {
  const row = bodyRows()[index]
  expect(row).toBeTruthy()
  row.dispatchEvent(new MouseEvent('click', { bubbles: true }))
  await settle()
}

const rows = [
  { pid: 1, name: 'systemd', user: 'root', state: 'Ss', cpu: 0.1, mem: 0.4, cmd: '/sbin/init' },
  { pid: 20, name: 'nginx', user: 'www-data', state: 'S', cpu: 4.5, mem: 12.0, cmd: 'nginx: worker --conf /etc/nginx.conf' },
  { pid: 300, name: 'java', user: 'app', state: 'Sl', cpu: 55.2, mem: 30.5, cmd: 'java -jar app.jar' },
]

describe('MonitorProcessTab', () => {
  it('starts full-process collection on activation and stops it on unmount', async () => {
    await mountTab()
    expect(setActiveTab).toHaveBeenCalledWith('s1', 'overview')
    expect(setPaused).toHaveBeenCalledWith('s1', false)
    expect(setDialog).toHaveBeenCalledWith('s1', true)

    app?.unmount()
    app = undefined
    await settle()
    expect(setDialog).toHaveBeenCalledWith('s1', false)
  })

  it('renders process rows, search and refresh timing status', async () => {
    await mountTab()
    const sentAtMs = FIXED_NOW - 100
    emitProcesses(rows, {
      seq: 5, startedAtMs: FIXED_NOW - 125, sentAtMs, remoteMs: 20, parseMs: 5,
      totalMs: 25, rowCount: 3, status: 'ok',
    })
    await settle()

    expect(bodyRows()).toHaveLength(3)
    expect(document.body.textContent).toContain('nginx: worker --conf /etc/nginx.conf')
    const status = settleText('.mpt-status')
    expect(status).toContain('monitor.statusOk')
    expect(status).toContain('25 ms')
    expect(status).toContain('5')
    expect(status).toContain(formatTimingTime(sentAtMs))

    const input = document.body.querySelector('.mpt-search input') as HTMLInputElement
    input.value = '/etc/nginx.conf'
    input.dispatchEvent(new Event('input', { bubbles: true }))
    await settle()
    expect(bodyRows()).toHaveLength(1)
    expect(rowText(bodyRows()[0])).toContain('nginx')
  })

  it('keeps the previous process list on a timed-out/error refresh frame', async () => {
    await mountTab()
    emitProcesses(rows, { seq: 1, sentAtMs: FIXED_NOW - 100, totalMs: 15, rowCount: 3, status: 'ok' })
    await settle()
    expect(bodyRows()).toHaveLength(3)

    emitProcesses([], { seq: 2, sentAtMs: FIXED_NOW, totalMs: 30, status: 'error', error: 'ps failed' })
    await settle()
    // An empty list on an error frame must not wipe the last good snapshot.
    expect(bodyRows()).toHaveLength(3)
    const status = settleText('.mpt-status')
    expect(status).toContain('monitor.statusError')
    expect(status).toContain('ps failed')
    expect(document.body.textContent).toContain('nginx: worker --conf /etc/nginx.conf')
  })

  it('ignores performance/topProcesses timing frames for the process status', async () => {
    await mountTab()
    emitProcesses(rows, { seq: 3, sentAtMs: FIXED_NOW - 50, totalMs: 18, rowCount: 3, status: 'ok' })
    await settle()

    emitOther('performance', { cpu: { usage: 99 } }, { seq: 99, sentAtMs: FIXED_NOW, totalMs: 777, status: 'error', error: 'perf boom' })
    emitOther('topProcesses', { topProcesses: [{ pid: 9, name: 'other' }] }, { seq: 100, sentAtMs: FIXED_NOW, totalMs: 888, status: 'ok' })
    await settle()

    const status = settleText('.mpt-status')
    expect(status).toContain('18 ms')
    expect(status).toContain('3')
    expect(status).not.toContain('perf boom')
    expect(bodyRows()).toHaveLength(3)
  })

  it('reuses one detail tab per PID, switches, closes and collapses the bottom dock', async () => {
    await mountTab()
    emitProcesses(rows, { seq: 1, sentAtMs: FIXED_NOW - 100, totalMs: 15, rowCount: 3, status: 'ok' })
    await settle()

    // Open PID 20 → one dock tab, detail loaded through GetProcessDetail.
    await clickRow(1)
    expect(getDetail).toHaveBeenCalledTimes(1)
    expect(getDetail).toHaveBeenCalledWith('s1', 20)
    expect(dockTabs()).toHaveLength(1)
    expect(settleText('.mpt-dock-tab.active')).toContain('20 nginx')
    expect(settleText('.mpt-dock-body')).toContain('/usr/sbin/nginx -g daemon off;')
    expect(settleText('.mpt-dock-body')).toContain('4.5%')
    expect(settleText('.mpt-dock-body')).toContain('12%')
    expect(settleText('.mpt-dock-body')).toContain(formatTimingTime(FIXED_NOW - 100))

    // Clicking the same PID again only activates the existing tab.
    await clickRow(1)
    expect(getDetail).toHaveBeenCalledTimes(1)
    expect(dockTabs()).toHaveLength(1)

    // A new PID appends and activates its own tab.
    await clickRow(2)
    expect(getDetail).toHaveBeenCalledTimes(2)
    expect(getDetail).toHaveBeenLastCalledWith('s1', 300)
    expect(dockTabs()).toHaveLength(2)
    expect(settleText('.mpt-dock-tab.active')).toContain('300 java')
    expect(settleText('.mpt-dock-body')).toContain('process 300')

    // Switch back to PID 20 by clicking its dock tab.
    ;(dockTabs()[0] as HTMLElement).click()
    await settle()
    expect(settleText('.mpt-dock-tab.active')).toContain('20 nginx')
    expect(settleText('.mpt-dock-body')).toContain('/usr/sbin/nginx -g daemon off;')

    // Collapse hides the detail body but keeps the dock header and table.
    ;(document.body.querySelector('.mpt-dock-collapse') as HTMLElement).click()
    await settle()
    expect(document.body.querySelector('.mpt-dock')?.classList.contains('collapsed')).toBe(true)
    expect((document.body.querySelector('.mpt-dock-body') as HTMLElement).style.display).toBe('none')
    expect(bodyRows()).toHaveLength(3)

    // Clicking a row expands the dock again.
    await clickRow(0)
    expect(document.body.querySelector('.mpt-dock')?.classList.contains('collapsed')).toBe(false)
    expect(dockTabs()).toHaveLength(3)

    // Close the active (PID 1) tab: neighbor becomes active.
    ;(dockTabs()[2].querySelector('.mpt-dock-tab-close') as HTMLElement).click()
    await settle()
    expect(dockTabs()).toHaveLength(2)
    expect(dockTabs().some(tab => tab.textContent?.includes('1 systemd'))).toBe(false)

    // Close remaining tabs one by one; no dock means the table fills the view.
    ;(dockTabs()[0].querySelector('.mpt-dock-tab-close') as HTMLElement).click()
    await settle()
    ;(dockTabs()[0].querySelector('.mpt-dock-tab-close') as HTMLElement).click()
    await settle()
    expect(dockTabs()).toHaveLength(0)
    expect(document.body.querySelector('.mpt-dock')).toBeNull()
  })

  it('marks a disappeared process unavailable while keeping its snapshot', async () => {
    await mountTab()
    emitProcesses(rows, { seq: 1, sentAtMs: FIXED_NOW - 100, totalMs: 15, rowCount: 3, status: 'ok' })
    await settle()
    await clickRow(1) // PID 20
    expect(settleText('.mpt-dock-body')).toContain('/usr/sbin/nginx -g daemon off;')

    // Next frame no longer contains PID 20.
    emitProcesses(rows.filter(r => r.pid !== 20), {
      seq: 2, sentAtMs: FIXED_NOW - 10, totalMs: 14, rowCount: 2, status: 'ok',
    })
    await settle()
    expect(bodyRows()).toHaveLength(2)
    // Detail tab and its snapshot survive, flagged as exited.
    expect(dockTabs()).toHaveLength(1)
    expect(settleText('.mpt-detail-missing')).toContain('monitor.processExited')
    expect(settleText('.mpt-dock-body')).toContain('/usr/sbin/nginx -g daemon off;')
    expect(settleText('.mpt-dock-body')).toContain('4.5%')

    // When the PID returns, the marker clears and live values update.
    emitProcesses([
      ...rows.filter(r => r.pid !== 20),
      { pid: 20, name: 'nginx', user: 'www-data', state: 'S', cpu: 9.9, mem: 15.0, cmd: 'nginx: worker' },
    ], { seq: 3, sentAtMs: FIXED_NOW, totalMs: 16, rowCount: 3, status: 'ok' })
    await settle()
    expect(document.body.querySelector('.mpt-detail-missing')).toBeNull()
    expect(settleText('.mpt-dock-body')).toContain('9.9%')
    expect(settleText('.mpt-dock-body')).toContain('15%')
    expect(settleText('.mpt-dock-body')).toContain(formatTimingTime(FIXED_NOW))
  })

  it('shows a single direction arrow only on the active sort column and keeps sorting after refresh', async () => {
    await mountTab()
    emitProcesses(rows, { seq: 1, sentAtMs: FIXED_NOW - 100, totalMs: 15, rowCount: 3, status: 'ok' })
    await settle()
    expect(document.body.querySelectorAll('.process-sort-arrow')).toHaveLength(0)

    const header = (label: string) => [...document.body.querySelectorAll('.process-sort-header')]
      .find(el => el.textContent?.includes(label)) as HTMLElement
    header('monitor.cpu').click()
    await settle()
    let arrows = [...document.body.querySelectorAll('.process-sort-header.active .process-sort-arrow')]
    expect(arrows).toHaveLength(1)
    expect(arrows[0].textContent).toBe('↓')
    expect(header('monitor.cpu').textContent).toContain('↓')
    expect(header('monitor.mem').querySelector('.process-sort-arrow')).toBeNull()
    expect(bodyRows()[0].textContent).toContain('java')

    // Second click keeps the current column active and flips descending -> ascending.
    header('monitor.cpu').click()
    await settle()
    arrows = [...document.body.querySelectorAll('.process-sort-header.active .process-sort-arrow')]
    expect(arrows).toHaveLength(1)
    expect(arrows[0].textContent).toBe('↑')
    expect(bodyRows()[0].textContent).toContain('systemd')

    // Refreshing data must not reset the chosen direction.
    emitProcesses([
      { pid: 1, name: 'systemd', user: 'root', state: 'Ss', cpu: 20, mem: 0.4, cmd: '/sbin/init' },
      { pid: 20, name: 'nginx', user: 'www-data', state: 'S', cpu: 1.5, mem: 12.0, cmd: 'nginx' },
      { pid: 300, name: 'java', user: 'app', state: 'Sl', cpu: 80, mem: 30.5, cmd: 'java -jar app.jar' },
    ], { seq: 2, sentAtMs: FIXED_NOW, totalMs: 12, rowCount: 3, status: 'ok' })
    await settle()
    expect(header('monitor.cpu').querySelector('.process-sort-arrow')?.textContent).toBe('↑')
    expect(bodyRows().map(rowText)).toEqual([
      expect.stringContaining('nginx'),
      expect.stringContaining('systemd'),
      expect.stringContaining('java'),
    ])
    expect(document.body.querySelectorAll('.process-sort-arrow')).toHaveLength(1)
  })

  it('keeps last success time on error frames and restores only on a real success', async () => {
    await mountTab()
    const successAt = FIXED_NOW - 500
    emitProcesses(rows, { seq: 1, sentAtMs: successAt, totalMs: 15, rowCount: 3, status: 'ok' })
    await settle()
    expect(settleText('.mpt-status')).toContain(formatTimingTime(successAt))

    emitProcesses([], { seq: 2, sentAtMs: FIXED_NOW, totalMs: 30, status: 'error', error: 'Process exited with status 2' })
    await settle()
    expect(bodyRows()).toHaveLength(3)
    const errorStatus = settleText('.mpt-status')
    expect(errorStatus).toContain('monitor.statusError')
    expect(errorStatus).toContain('monitor.lastSuccessTime')
    expect(errorStatus).toContain(formatTimingTime(successAt))
    expect(errorStatus).not.toContain(formatTimingTime(FIXED_NOW))
    expect(errorStatus).toContain('Process exited with status 2')

    emitProcesses(rows, { seq: 3, sentAtMs: FIXED_NOW + 200, totalMs: 10, rowCount: 3, status: 'ok' })
    await settle()
    const okStatus = settleText('.mpt-status')
    expect(okStatus).toContain('monitor.statusOk')
    expect(okStatus).toContain(formatTimingTime(FIXED_NOW + 200))
  })

  it('finds in the expanded detail without truncating long command lines', async () => {
    const longToken = 'A'.repeat(600)
    const longCmd = `java -jar app.jar --token=${longToken} --needle=one --needle=two`
    getDetail.mockImplementation(async (sid: string, pid: number) => {
      if (pid === 300) {
        return {
          pid: 300, ppid: 1, name: 'java', state: 'S', threads: 10,
          exe: '/usr/lib/jvm/java/bin/java', cwd: '/app', cmdline: longCmd, startTime: 'now',
        }
      }
      return { pid, ppid: 0, name: 'x', state: 'S', threads: 1, exe: '/bin/x', cwd: '/', cmdline: 'x' }
    })
    const root = await mountTab()
    emitProcesses(rows, { seq: 1, sentAtMs: FIXED_NOW - 100, totalMs: 15, rowCount: 3, status: 'ok' })
    await settle()
    await clickRow(2) // java
    expect(settleText('.mpt-dock-body')).toContain(longCmd)

    // Ctrl+F inside the list filter input must not open the detail finder.
    const listInput = document.body.querySelector('.mpt-search input') as HTMLInputElement
    listInput.dispatchEvent(new KeyboardEvent('keydown', { key: 'f', ctrlKey: true, bubbles: true }))
    await settle()
    expect(document.body.querySelector('.mpt-detail-search')).toBeNull()

    const dockBody = document.body.querySelector('.mpt-dock-body') as HTMLElement
    dockBody.dispatchEvent(new KeyboardEvent('keydown', { key: 'f', ctrlKey: true, bubbles: true }))
    await settle()
    expect(document.body.querySelector('.mpt-detail-search')).toBeTruthy()
    const findInput = document.body.querySelector('.mpt-detail-search input') as HTMLInputElement
    findInput.value = 'needle'
    findInput.dispatchEvent(new Event('input', { bubbles: true }))
    await settle()
    const hits = () => [...document.body.querySelectorAll('.mpt-detail-search, .mpt-dock-body .search-hit')]
      .filter(el => el.classList.contains('search-hit'))
    expect(hits()).toHaveLength(2)
    expect(hits()[0].classList.contains('is-active')).toBe(true)
    expect(settleText('.mpt-detail-search-count')).toBe('1 / 2')

    ;(document.body.querySelectorAll('.mpt-detail-search-btn')[1] as HTMLElement).click()
    await settle()
    expect(hits()[1].classList.contains('is-active')).toBe(true)
    expect(settleText('.mpt-detail-search-count')).toBe('2 / 2')

    findInput.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', shiftKey: true, bubbles: true }))
    await settle()
    expect(hits()[0].classList.contains('is-active')).toBe(true)

    findInput.value = 'does-not-exist'
    findInput.dispatchEvent(new Event('input', { bubbles: true }))
    await settle()
    expect(settleText('.mpt-detail-search-count')).toBe('monitor.detailFindNoResult')
    expect(document.body.querySelectorAll('.mpt-dock-body .search-hit')).toHaveLength(0)

    findInput.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    await settle()
    expect(document.body.querySelector('.mpt-detail-search')).toBeNull()
    expect(root.querySelector('.mpt-dock-body')?.textContent).toContain(longToken)
  })

  it('shows absolute memory only when a reliable backend field is present', async () => {
    await mountTab()
    emitProcesses([
      { pid: 1, name: 'a', user: 'root', state: 'S', cpu: 1, mem: 10, rssKB: 1024, cmd: 'a' },
      { pid: 2, name: 'b', user: 'root', state: 'S', cpu: 2, mem: 20, memBytes: 2 * 1024 * 1024, cmd: 'b' },
      { pid: 3, name: 'c', user: 'root', state: 'S', cpu: 3, mem: 30, cmd: 'c' },
    ], { seq: 1, sentAtMs: FIXED_NOW - 100, totalMs: 15, rowCount: 3, status: 'ok' })
    await settle()
    const abs = [...document.body.querySelectorAll('.mpt-mem-abs')].map(el => el.textContent?.trim())
    expect(abs).toEqual(['1 MB', '2 MB'])
  })
})
