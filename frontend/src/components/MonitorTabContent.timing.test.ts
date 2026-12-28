// @vitest-environment jsdom
// MonitorTabContent keeps performance, standalone topProcesses and full
// processes frames (and their timing/refresh state) independent.
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, h, nextTick } from 'vue'
import ElementPlus from 'element-plus'
import MonitorTabContent from './MonitorTabContent.vue'

type Handler = (ev: { data: unknown }) => void

const { listeners } = vi.hoisted(() => ({ listeners: {} as Record<string, Set<Handler>> }))
const { setActive, setPaused, showError } = vi.hoisted(() => ({
  setActive: vi.fn(),
  setPaused: vi.fn(),
  showError: vi.fn(),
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
  SetMonitorActiveTab: setActive,
  SetMonitorPaused: setPaused,
  GetProcessDetail: vi.fn().mockResolvedValue({}),
  KillProcess: vi.fn().mockResolvedValue(undefined),
  GetPorts: vi.fn().mockResolvedValue([]),
  GetDisks: vi.fn().mockResolvedValue([]),
  GetNetworkCards: vi.fn().mockResolvedValue([]),
  GetServices: vi.fn().mockResolvedValue([]),
  GetServiceDetail: vi.fn().mockResolvedValue({}),
  GetServiceLogs: vi.fn().mockResolvedValue(''),
  ServiceAction: vi.fn().mockResolvedValue(undefined),
  GetDevices: vi.fn().mockResolvedValue([]),
  GetHardwareFru: vi.fn().mockResolvedValue(null),
  GetHardwareLan: vi.fn().mockResolvedValue([]),
  GetHardwareSensors: vi.fn().mockResolvedValue(null),
}))
vi.mock('../i18n', () => ({ t: (key: string) => key, useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('../services/message', () => ({ msg: { error: showError, success: vi.fn(), warning: vi.fn(), info: vi.fn() } }))
vi.mock('../stores/settingsStore', () => ({
  useSettingsStore: () => ({ settings: { monitorSections: {} } }),
}))

beforeAll(() => {
  ;(globalThis as any).ResizeObserver = class { observe() {} unobserve() {} disconnect() {} }
  ;(globalThis as any).matchMedia = () => ({ matches: false, addEventListener() {}, removeEventListener() {} })
  vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(null)
})

let app: ReturnType<typeof createApp> | undefined
const FIXED_NOW = 1767323045000

beforeEach(() => {
  vi.useFakeTimers()
  vi.setSystemTime(FIXED_NOW)
  setActive.mockReset().mockResolvedValue(undefined)
  setPaused.mockReset().mockResolvedValue(undefined)
  showError.mockReset()
  for (const key of Object.keys(listeners)) delete listeners[key]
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

async function mount() {
  const root = document.createElement('div')
  document.body.appendChild(root)
  app = createApp({ setup: () => () => h(MonitorTabContent, { sessionId: 's1' }) })
  app.use(ElementPlus)
  app.mount(root)
  await settle()
  return root
}

function emit(payload: unknown) {
  for (const handler of listeners['session:data'] ?? []) {
    handler({ data: { id: 's1', data: JSON.stringify(payload) } })
  }
}

const text = (sel: string) => document.querySelector(sel)?.textContent?.replace(/\s+/g, ' ').trim() ?? ''

describe('MonitorTabContent timing independence', () => {
  it('keeps performance, topProcesses and processes refresh states separate', async () => {
    const root = await mount()
    expect(setActive).toHaveBeenCalledWith('s1', 'performance')

    emit({
      type: 'performance',
      timing: { seq: 1, startedAtMs: FIXED_NOW - 50, sentAtMs: FIXED_NOW - 20, totalMs: 20, rowCount: 1, status: 'ok' },
      cpu: { usage: 12, cores: 4, load1: 0.1, load5: 0.2, load15: 0.3 },
      memory: { total: 16, used: 8, free: 8, usage: 50 },
      disk: { total: '100 GB', used: '50 GB', usage: 50 },
    })
    await settle()
    expect(text('.perf-refresh-info')).toContain('monitor.statusOk')
    expect(text('.perf-refresh-info')).toContain('20 ms')
    expect(text('.perf-refresh-info')).toContain('1')
    expect(text('.perf-big-value')).toContain('12%')
    expect(document.querySelector('.top-refresh-info')).toBeNull()

    // Standalone Top frame updates Top state only.
    emit({
      type: 'topProcesses',
      timing: { seq: 2, sentAtMs: FIXED_NOW - 10, totalMs: 33, rowCount: 2, status: 'ok' },
      topProcesses: [
        { pid: 2, name: 'top-a', cpu: 30, mem: 2, cmd: 'top-a' },
        { pid: 1, name: 'top-b', cpu: 5, mem: 5, cmd: 'top-b' },
      ],
    })
    await settle()
    expect(text('.top-refresh-info')).toContain('33 ms')
    expect(text('.top-refresh-info')).toContain('2')
    expect(text('.perf-refresh-info')).toContain('20 ms')
    expect(text('.perf-refresh-info')).toContain('1')
    expect(text('.perf-big-value')).toContain('12%')

    // Full-process frame updates the process status/table only.
    ;([...root.querySelectorAll('.tab-item')].find(el => el.textContent?.includes('monitor.processes')) as HTMLElement).click()
    await settle()
    emit({
      type: 'processes',
      timing: { seq: 3, sentAtMs: FIXED_NOW, totalMs: 44, rowCount: 2, status: 'ok' },
      summary: {
        cpu: { usage: 12, cores: 4, processes: 2, load1: '-', load5: '-', load15: '-' },
        memory: { total: 16, used: 8, free: 8, usage: 50, cached: 0, buffers: 0 },
      },
      processes: [
        { pid: 1, name: 'init', user: 'root', state: 'S', cpu: 0.1, mem: 0.5, cmd: '/sbin/init' },
        { pid: 2, name: 'top-a', user: 'app', state: 'S', cpu: 30, mem: 2, cmd: 'top-a --run' },
      ],
    })
    await settle()
    expect(text('.process-refresh-info')).toContain('monitor.statusOk')
    expect(text('.process-refresh-info')).toContain('44 ms')
    expect(text('.process-refresh-info')).toContain('3')
    expect(document.querySelectorAll('.process-table .el-table__body tr')).toHaveLength(2)
    // Performance and Top state did not change.
    expect(text('.perf-refresh-info')).toContain('20 ms')
    expect(text('.top-refresh-info')).toContain('33 ms')

    // A failed performance frame shows error timing but keeps the last values.
    emit({
      type: 'performance',
      timing: { seq: 4, sentAtMs: FIXED_NOW, totalMs: 70, status: 'error', error: 'stat timeout' },
    })
    await settle()
    expect(text('.perf-refresh-info')).toContain('monitor.statusError')
    expect(text('.perf-refresh-info')).toContain('stat timeout')
    expect(text('.perf-big-value')).toContain('12%')
    expect(text('.top-refresh-info')).toContain('33 ms')
  })

  it('uses the same single-arrow sort headers and last-success error handling in the built-in process tab', async () => {
    const root = await mount()
    ;([...root.querySelectorAll('.tab-item')].find(el => el.textContent?.includes('monitor.processes')) as HTMLElement).click()
    await settle()
    const successAt = FIXED_NOW - 300
    emit({
      type: 'processes',
      timing: { seq: 1, sentAtMs: successAt, totalMs: 20, rowCount: 2, status: 'ok' },
      processes: [
        { pid: 1, name: 'init', user: 'root', state: 'S', cpu: 0.1, mem: 0.5, cmd: '/sbin/init' },
        { pid: 2, name: 'top-a', user: 'app', state: 'S', cpu: 30, mem: 2, cmd: 'top-a --run' },
      ],
    })
    await settle()
    const processRows = () => [...document.querySelectorAll('.process-table .el-table__body tr')]
    const header = (label: string) => [...document.querySelectorAll('.process-table .process-sort-header')]
      .find(el => el.textContent?.includes(label)) as HTMLElement
    header('monitor.cpu').click()
    await settle()
    expect(header('monitor.cpu').querySelector('.process-sort-arrow')?.textContent).toBe('↓')
    expect(processRows()[0].textContent).toContain('top-a')
    expect(document.querySelectorAll('.process-table .process-sort-arrow')).toHaveLength(1)
    header('monitor.cpu').click()
    await settle()
    expect(header('monitor.cpu').querySelector('.process-sort-arrow')?.textContent).toBe('↑')
    expect(processRows()[0].textContent).toContain('init')

    emit({
      type: 'processes',
      timing: { seq: 2, sentAtMs: FIXED_NOW, totalMs: 30, status: 'error', error: 'Process exited with status 2' },
    })
    await settle()
    expect(processRows()).toHaveLength(2)
    expect(text('.process-refresh-info')).toContain('monitor.statusError')
    expect(text('.process-refresh-info')).toContain('monitor.lastSuccessTime')
    expect(text('.process-refresh-info')).toContain('Process exited with status 2')
  })
})
