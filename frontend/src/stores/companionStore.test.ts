import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { usePanelStore } from './panelStore'
import { useTabStore } from './tabStore'
import { useCompanionStore } from './companionStore'

const { createSession, closeSession, listSessions, setSections } = vi.hoisted(() => ({
  createSession: vi.fn(),
  closeSession: vi.fn(),
  listSessions: vi.fn(),
  setSections: vi.fn(),
}))

vi.mock('../../bindings/github.com/ys-ll/uniterm/app', () => ({
  CreateSession: createSession,
  CloseSession: closeSession,
  ListSessions: listSessions,
  SetMonitorSections: setSections,
  DisableSessionOutputLog: vi.fn().mockResolvedValue(undefined),
  RegisterSessionForPanel: vi.fn().mockResolvedValue(undefined),
  UnregisterSession: vi.fn().mockResolvedValue(undefined),
}))
vi.mock('./settingsStore', () => ({
  useSettingsStore: () => ({ settings: { monitorSections: {} } }),
}))
vi.mock('./sessionStore', () => ({
  useSessionStore: () => ({
    initSession: vi.fn(),
    getStatus: () => 'connected',
  }),
}))
vi.mock('./connectionStore', () => ({
  useConnectionStore: () => ({ connections: [] }),
}))
vi.mock('./uiLayoutStore', () => ({
  useUiLayoutStore: () => ({ isViewActive: () => true }),
}))

function sshConfig(id: string, name: string, host: string) {
  return { id, name, type: 'ssh', host, user: 'root', port: 22, authType: 'password' } as any
}

describe('companion monitor session binding', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    createSession.mockReset()
    closeSession.mockReset().mockResolvedValue(undefined)
    listSessions.mockReset().mockResolvedValue([])
    setSections.mockReset().mockResolvedValue(undefined)
  })

  afterEach(() => {
    const tabStore = useTabStore()
    for (const tab of [...tabStore.tabs]) tabStore.closeTab(tab.id)
  })

  it('resolves the originating SSH panel while its process tab is active', () => {
    const panelStore = usePanelStore()
    const tabStore = useTabStore()
    const companion = useCompanionStore()

    const panelA = panelStore.createPanel(sshConfig('c-a', 'Host A', '10.0.0.1'), 'ssh')
    const panelB = panelStore.createPanel(sshConfig('c-b', 'Host B', '10.0.0.2'), 'ssh')
    panelStore.bindSession(panelA.id, 'ssh-a1')
    panelStore.bindSession(panelB.id, 'ssh-b1')

    const procA = tabStore.openMonitorProcessesTab('mon-a', 'Processes A', panelA.id)
    expect(companion.activeSshPanelId).toBe(panelA.id)

    const procB = tabStore.openMonitorProcessesTab('mon-b', 'Processes B', panelB.id)
    expect(companion.activeSshPanelId).toBe(panelB.id)

    tabStore.setActiveTab(procA.id)
    expect(companion.activeSshPanelId).toBe(panelA.id)

    const termA = tabStore.createTerminalTab('A', panelA.id)
    expect(companion.activeSshPanelId).toBe(panelA.id)
    tabStore.closeTab(termA.id)

    tabStore.setActiveTab(procB.id)
    expect(companion.activeSshPanelId).toBe(panelB.id)

    // Closing the process tab owns no panel: shared panel/session stays alive.
    closeSession.mockClear()
    expect(tabStore.closeTab(procB.id)).toEqual([])
    expect(panelStore.getPanel(panelB.id)).toBeTruthy()
    expect(closeSession).not.toHaveBeenCalledWith('mon-b')
  })

  it('recreates the monitor session after the source SSH panel reconnects', async () => {
    const panelStore = usePanelStore()
    const tabStore = useTabStore()
    const companion = useCompanionStore()

    const panelA = panelStore.createPanel(sshConfig('c-a', 'Host A', '10.0.0.1'), 'ssh')
    panelStore.bindSession(panelA.id, 'ssh-a1')
    const procA = tabStore.openMonitorProcessesTab('mon-a', 'Processes A', panelA.id)
    expect(companion.activeSshPanelId).toBe(panelA.id)

    listSessions.mockResolvedValue([{ id: 'mon-a', status: 'connected' }])
    createSession.mockResolvedValueOnce({ id: 'mon-a' })
    await expect(companion.ensureMonitor(panelA.id)).resolves.toBe('mon-a')
    expect(companion.monitorSessionIdForPanel(panelA.id)).toBe('mon-a')
    expect(companion.currentMonitorSessionId).toBe('mon-a')
    expect(createSession).toHaveBeenCalledWith('monitor', expect.objectContaining({ host: '10.0.0.1' }))

    // Reconnect: same panel id, new SSH session -> stale monitor is closed and
    // a fresh monitor session is created for the new transport.
    panelStore.bindSession(panelA.id, 'ssh-a2')
    listSessions.mockResolvedValue([{ id: 'mon-a', status: 'connected' }])
    createSession.mockResolvedValueOnce({ id: 'mon-a2' })
    await expect(companion.ensureMonitor(panelA.id)).resolves.toBe('mon-a2')
    expect(closeSession).toHaveBeenCalledWith('mon-a')
    expect(companion.monitorSessionIdForPanel(panelA.id)).toBe('mon-a2')
    expect(companion.currentMonitorSessionId).toBe('mon-a2')
    expect(tabStore.activeTabId).toBe(procA.id)
  })
})
