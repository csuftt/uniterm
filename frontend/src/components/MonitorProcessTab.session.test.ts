// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, h, nextTick } from 'vue'
import ElementPlus from 'element-plus'
import MonitorProcessTab from './MonitorProcessTab.vue'

type Handler = (ev: { data: unknown }) => void
const { handlers, setDialog, setActiveTab, setPaused, getDetail } = vi.hoisted(() => ({
  handlers: {} as Record<string, Handler>,
  setDialog: vi.fn(),
  setActiveTab: vi.fn(),
  setPaused: vi.fn(),
  getDetail: vi.fn().mockResolvedValue({}),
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
vi.mock('../services/message', () => ({ msg: { error: vi.fn(), success: vi.fn(), warning: vi.fn() } }))
vi.mock('../stores/companionStore', async () => {
  const { reactive } = await import('vue')
  const state = reactive({ byPanel: {} as Record<string, string | null> })
  ;(globalThis as any).__mptCompanion = state
  return {
    useCompanionStore: () => ({
      monitorSessionIdForPanel: (pid?: string) => (pid ? state.byPanel[pid] ?? null : null),
      ensureMonitor: async (pid: string) => {
        const next = ((globalThis as any).__mptNextMonitor?.[pid] as string | null | undefined) ?? state.byPanel[pid] ?? null
        if (next) state.byPanel[pid] = next
        return next
      },
    }),
  }
})
vi.mock('../stores/panelStore', async () => {
  const { reactive } = await import('vue')
  const state = reactive({ panels: {} as Record<string, any> })
  ;(globalThis as any).__mptPanelState = state
  return { usePanelStore: () => ({ getPanel: (pid: string) => state.panels[pid] }) }
})

beforeAll(() => {
  ;(globalThis as any).ResizeObserver = class { observe() {} unobserve() {} disconnect() {} }
  ;(globalThis as any).matchMedia = () => ({ matches: false, addEventListener() {}, removeEventListener() {} })
})

let app: ReturnType<typeof createApp> | undefined

beforeEach(() => {
  setDialog.mockReset().mockResolvedValue(undefined)
  setActiveTab.mockReset().mockResolvedValue(undefined)
  setPaused.mockReset().mockResolvedValue(undefined)
  getDetail.mockReset().mockResolvedValue({})
  for (const key of Object.keys(handlers)) delete handlers[key]
  ;(globalThis as any).__mptCompanion.byPanel = {}
  ;(globalThis as any).__mptPanelState.panels = { p1: { type: 'ssh', sessionId: 'ssh-a1' } }
  ;(globalThis as any).__mptNextMonitor = { p1: 'mon-a' }
})

afterEach(() => {
  app?.unmount()
  app = undefined
  document.body.innerHTML = ''
})

async function settle() {
  for (let i = 0; i < 8; i++) {
    await Promise.resolve()
    await nextTick()
    await new Promise(r => setTimeout(r, 0))
    await nextTick()
  }
}

function emit(sid: string, processes: unknown[]) {
  handlers['session:data']?.({
    data: {
      id: sid,
      data: JSON.stringify({
        type: 'processes',
        processes,
        timing: { seq: 1, sentAtMs: Date.now(), totalMs: 5, rowCount: processes.length, status: 'ok' },
      }),
    },
  })
}

const rows = () => [...document.body.querySelectorAll('.mpt-table .el-table__body tr')]
const rowText = (row: Element) => row.textContent?.replace(/\s+/g, ' ').trim() ?? ''

describe('MonitorProcessTab session binding', () => {
  it('follows the source SSH panel monitor session through reconnect without cross-talk', async () => {
    const root = document.createElement('div')
    document.body.appendChild(root)
    app = createApp({
      setup() {
        return () => h(MonitorProcessTab, { sessionId: 'stale-session', sourcePanelId: 'p1' })
      },
    })
    app.use(ElementPlus)
    app.mount(root)
    await settle()

    // Initial binding uses the source panel's ensured monitor session, not the
    // stale session id captured when the tab was created.
    expect(setActiveTab).toHaveBeenCalledWith('mon-a', 'overview')
    expect(setDialog).toHaveBeenCalledWith('mon-a', true)
    expect(setDialog).not.toHaveBeenCalledWith('stale-session', true)

    emit('stale-session', [{ pid: 1, name: 'wrong', cpu: 1, mem: 1, cmd: 'wrong' }])
    await settle()
    expect(rows()).toHaveLength(0)

    emit('mon-a', [{ pid: 1, name: 'right', cpu: 1, mem: 1, cmd: 'right' }])
    await settle()
    expect(rows()).toHaveLength(1)
    expect(rowText(rows()[0])).toContain('right')

    // Monitor session changes (old connection gone, new connection alive):
    // stop old listener, clear old host data, subscribe/bind the new one.
    ;(globalThis as any).__mptCompanion.byPanel.p1 = 'mon-a2'
    await settle()
    expect(setDialog).toHaveBeenCalledWith('mon-a', false)
    expect(setDialog).toHaveBeenCalledWith('mon-a2', true)
    expect(setActiveTab).toHaveBeenCalledWith('mon-a2', 'overview')
    expect(rows()).toHaveLength(0)

    emit('mon-a', [{ pid: 1, name: 'old-host', cpu: 1, mem: 1, cmd: 'old-host' }])
    emit('mon-a2', [{ pid: 2, name: 'new-host', cpu: 2, mem: 2, cmd: 'new-host' }])
    await settle()
    expect(rows()).toHaveLength(1)
    expect(rowText(rows()[0])).toContain('new-host')

    // SSH panel reconnect: panel session id changes and monitor session is
    // recreated for the new transport.
    ;(globalThis as any).__mptNextMonitor.p1 = 'mon-a3'
    ;(globalThis as any).__mptPanelState.panels = { p1: { type: 'ssh', sessionId: 'ssh-a2' } }
    await settle()
    expect(setDialog).toHaveBeenCalledWith('mon-a2', false)
    expect(setDialog).toHaveBeenCalledWith('mon-a3', true)
    emit('mon-a2', [{ pid: 2, name: 'old-transport', cpu: 2, mem: 2, cmd: 'old-transport' }])
    emit('mon-a3', [{ pid: 3, name: 'reconnected', cpu: 3, mem: 3, cmd: 'reconnected' }])
    await settle()
    expect(rows()).toHaveLength(1)
    expect(rowText(rows()[0])).toContain('reconnected')

    app.unmount()
    app = undefined
    await settle()
    expect(setDialog).toHaveBeenCalledWith('mon-a3', false)
  })
})
