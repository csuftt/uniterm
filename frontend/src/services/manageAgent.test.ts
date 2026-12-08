// Management-session helpers (services/manageAgent.ts): which conversation a
// message from the management tab belongs to, the risk a management tool
// carries, and the masked, name-resolved rendering of its input that the
// approval card and the tool-call box show.

import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'

vi.mock('@wailsio/runtime', () => ({
  Events: { On: vi.fn(() => () => {}), Off: vi.fn() },
}))

// The stores read here import the Go bindings. Only the loaders need a real
// result; anything else resolves to nothing.
vi.mock('../../bindings/github.com/ys-ll/uniterm/app', () => {
  const loaders: Record<string, unknown> = {
    LoadConnections: vi.fn().mockResolvedValue({ groups: [], connections: [] }),
    LoadQuickCommands: vi.fn().mockResolvedValue({ groups: [], commands: [] }),
    LoadIdentities: vi.fn().mockResolvedValue({ identities: [] }),
    LoadProxies: vi.fn().mockResolvedValue({ proxies: [] }),
    LoadTunnels: vi.fn().mockResolvedValue({ groups: [], tunnels: [] }),
    LoadAISessions: vi.fn().mockResolvedValue({ sessions: [], currentSessionId: '' }),
    LoadLocalState: vi.fn().mockResolvedValue({}),
  }
  return new Proxy(loaders, {
    get: (target, key) => {
      if (typeof key === 'string' && key !== 'then' && !(key in target)) {
        target[key] = vi.fn().mockResolvedValue(undefined)
      }
      return target[key as string]
    },
  })
})

import {
  bindManageSession,
  describeManageCall,
  describeManageTargets,
  formatManageInput,
  isManageSession,
  manageToolRisk,
  maskSecrets,
} from './manageAgent'
import type { RemoteMCPTool } from './mcpTools'
import { useAIStore } from '../stores/aiStore'
import { useConnectionStore } from '../stores/connectionStore'
import { useIdentityStore } from '../stores/identityStore'
import { useProxyStore } from '../stores/proxyStore'
import { useQuickCommandStore } from '../stores/quickCommandStore'
import { useTabStore } from '../stores/tabStore'
import { useTunnelStore } from '../stores/tunnelStore'
import type { AIMessage } from '../types/ai'

const MASK = '••••••'
const MANAGE_PREFIX = 'mcp__uniterm_manage__'

// One entry of every kind a management tool call can point at.
function seedConfig() {
  const put = (store: unknown, values: Record<string, unknown>) =>
    Object.assign(store as Record<string, unknown>, values)
  put(useConnectionStore(), {
    groups: [
      { id: 'grp-prod', name: 'Production' },
      { id: 'grp-db', name: 'Databases', parentId: 'grp-prod' },
    ],
    connections: [
      { id: 'conn-web', name: 'web-1' },
      { id: 'conn-db', name: 'mysql-main', groupId: 'grp-db' },
    ],
  })
  put(useQuickCommandStore(), {
    groups: [{ id: 'qcg-redis', name: 'Redis' }],
    commands: [
      { id: 'qcc-1', name: 'slow log', command: 'redis-cli slowlog get', groupId: 'qcg-redis' },
      { id: 'qcc-2', name: '', command: 'kubectl top nodes', groupId: 'qcg-redis' },
    ],
  })
  put(useIdentityStore(), { identities: [{ id: 'id-1', name: 'ops key' }] })
  put(useProxyStore(), { proxies: [{ id: 'px-1', name: 'corp' }] })
  put(useTunnelStore(), { tunnels: [{ id: 'tun-1', name: 'db forward' }] })
}

describe('maskSecrets', () => {
  it('hides credentials wherever they sit and keeps names and references', () => {
    const input = {
      name: 'web-1',
      auth: { type: 'password', username: 'root', password: 'hunter2', identity: 'id-1' },
      options: [{ keyContent: '-----BEGIN OPENSSH PRIVATE KEY-----' }],
    }
    expect(maskSecrets(input)).toEqual({
      name: 'web-1',
      auth: { type: 'password', username: 'root', password: MASK, identity: 'id-1' },
      options: [{ keyContent: MASK }],
    })
  })

  it('leaves empty and non-string values as they are', () => {
    expect(maskSecrets({ password: '', token: null, secret: 0 })).toEqual({ password: '', token: null, secret: 0 })
  })

  it('returns a copy and never masks the input itself', () => {
    const input = { auth: { password: 'hunter2' } }
    const masked = maskSecrets(input)
    expect(masked.auth.password).toBe(MASK)
    expect(input.auth.password).toBe('hunter2')
  })

  it('keeps a credential out of the rendered input', () => {
    const text = formatManageInput({ name: 'db', auth: { password: 'hunter2' } })
    expect(text).toContain('"name": "db"')
    expect(text).not.toContain('hunter2')
  })
})

describe('manageToolRisk', () => {
  const tool = (annotations?: { readOnlyHint?: boolean; destructiveHint?: boolean }) =>
    ({ annotations }) as RemoteMCPTool

  it('maps the server annotations onto the approval levels', () => {
    expect(manageToolRisk(tool({ readOnlyHint: true }))).toBe('read')
    expect(manageToolRisk(tool({}))).toBe('write')
    expect(manageToolRisk(tool({ destructiveHint: false }))).toBe('write')
    expect(manageToolRisk(tool({ destructiveHint: true }))).toBe('dangerous')
  })

  it('treats a tool without annotations as dangerous', () => {
    expect(manageToolRisk(undefined)).toBe('dangerous')
    expect(manageToolRisk({} as RemoteMCPTool)).toBe('dangerous')
  })
})

describe('describeManageTargets', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    seedConfig()
  })

  it('names the connections and folders behind the ids and skips unknown ones', () => {
    expect(describeManageTargets({ ids: ['conn-db', 'conn-gone', 'grp-prod'] })).toEqual(['mysql-main', 'Production'])
  })

  it('shows a nested folder as its path', () => {
    expect(describeManageTargets({ id: 'grp-db' })).toEqual(['Production/Databases'])
  })

  it('covers quick commands, identities, proxies and tunnels', () => {
    expect(describeManageTargets({ group_id: 'qcg-redis' })).toEqual(['Redis'])
    expect(describeManageTargets({ ids: ['qcc-1', 'qcc-2'] })).toEqual(['slow log', 'kubectl top nodes'])
    expect(describeManageTargets({ ids: ['id-1', 'px-1', 'tun-1'] })).toEqual(['ops key', 'corp', 'db forward'])
  })

  it('names each target once and nothing when the input carries no ids', () => {
    expect(describeManageTargets({ ids: ['conn-web', 'conn-web'] })).toEqual(['web-1'])
    expect(describeManageTargets({ type: 'ssh', name: 'new host' })).toEqual([])
  })

  it('appends the names to a management call but not to another server\'s tool', () => {
    const move = describeManageCall(`${MANAGE_PREFIX}move_connections`, { ids: ['conn-db'], folder: 'Staging' })
    expect(move).toContain('"ids"')
    expect(move.endsWith('→ mysql-main')).toBe(true)
    expect(describeManageCall('mcp__fs__read_file', { ids: ['conn-db'] })).not.toContain('mysql-main')
  })
})

describe('binding a message to a management session', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
  })

  // Mirrors what the AI store does for every message it adds.
  function say(text: string) {
    const ai = useAIStore()
    if (!ai.currentSession) ai.createSession()
    ai.currentSession!.messages.push({ id: `m-${text}`, role: 'user', content: text } satisfies AIMessage)
  }

  it('leaves the conversation alone while no management tab is active', () => {
    useTabStore().createStartTab()
    say('show me the tree')
    expect(bindManageSession()).toBe(false)
    expect(isManageSession()).toBe(false)
  })

  it('adopts the empty session waiting on the management tab', () => {
    useTabStore().createManageTab()
    useAIStore().createSession()
    expect(bindManageSession()).toBe(true)
    expect(isManageSession()).toBe(true)
  })

  it('stays a management session after the user switches tabs', () => {
    const tabs = useTabStore()
    tabs.createManageTab()
    useAIStore().createSession()
    expect(bindManageSession()).toBe(true)
    tabs.createStartTab()
    expect(bindManageSession()).toBe(true)
  })

  it('starts a fresh management session instead of continuing a terminal conversation', () => {
    const tabs = useTabStore()
    tabs.createStartTab()
    say('cat app.log')
    const ai = useAIStore()
    const terminalSession = ai.currentSession!

    tabs.createManageTab()
    expect(bindManageSession()).toBe(true)
    const manage = ai.currentSession!
    expect(manage).not.toBe(terminalSession)
    expect(manage.kind).toBe('manage')
    expect(manage.messages).toEqual([])
    expect(terminalSession.kind).toBeUndefined()
    expect(terminalSession.messages).toHaveLength(1)
  })
})
