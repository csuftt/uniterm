// @vitest-environment jsdom
// The transcript has to show the thought process while the model is thinking.
// An assistant message starts out with neither text nor tool calls and only
// gains thinking, so the sidebar must list it for that alone: at the start of
// a turn, and again in the round after a tool call.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, nextTick } from 'vue'
import { createPinia, setActivePinia } from 'pinia'
import ElementPlus from 'element-plus'
import AISidebar from './AISidebar.vue'
import { useAIStore } from '../stores/aiStore'

const { settings } = vi.hoisted(() => ({ settings: { ai: { models: [], sendKey: 'enter' } } }))

// The stores import the Go bindings; only the loaders need a result, anything
// else resolves to nothing.
vi.mock('../../bindings/github.com/ys-ll/uniterm/app', () => {
  const loaders: Record<string, unknown> = {
    LoadAISessions: vi.fn().mockResolvedValue({ sessions: [], currentSessionId: '' }),
    LoadLocalState: vi.fn().mockResolvedValue({}),
    LoadSettings: vi.fn().mockResolvedValue({}),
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
vi.mock('@wailsio/runtime', () => ({ Clipboard: { Text: vi.fn() } }))
vi.mock('../services/agent', () => ({
  runAgent: vi.fn(), approveTool: vi.fn(), rejectTool: vi.fn(), continueAgent: vi.fn(),
  answerQuestion: vi.fn(), dismissQuestion: vi.fn(),
}))
vi.mock('../stores/settingsStore', () => ({ useSettingsStore: () => ({ settings }) }))
vi.mock('../stores/uiLayoutStore', () => ({ useUiLayoutStore: () => ({ showView: vi.fn() }) }))
vi.mock('../stores/tabStore', () => ({ useTabStore: () => ({
  aiLockedPanelIds: [], activeTab: { type: 'terminal', panelId: 'p' },
  tabs: [{ type: 'terminal', panelId: 'p' }], clearAILockedPanels: vi.fn(),
  getAILockedPanel: () => null, getActivePanelId: () => 'p',
}) }))
vi.mock('../stores/panelStore', () => ({ usePanelStore: () => ({
  getPanel: () => ({ id: 'p', title: 'Terminal', type: 'local' }),
}) }))
vi.mock('../stores/skillStore', () => ({ useSkillStore: () => ({
  load: vi.fn(), enabledSkills: [{ name: 'review', description: 'Review' }],
}) }))
vi.mock('../stores/commandStore', () => ({ useCommandStore: () => ({ load: vi.fn(), enabledCommands: [] }) }))
vi.mock('../i18n', () => ({
  t: (key: string) => key,
  useI18n: () => ({ t: (key: string) => key, locale: { value: 'zh-CN' } }),
}))
vi.mock('../composables/useFilePanel', () => ({ useNativeFileDrop: () => ({ bind() {}, unbind() {} }) }))
vi.mock('../composables/useClipboardWrite', () => ({ writeClipboard: vi.fn() }))
vi.mock('../utils/androidSave', () => ({ tryAndroidSave: vi.fn() }))
vi.mock('../services/webSftpBridge', () => ({ saveBase64InWebServerMode: vi.fn() }))
// Not exercised here; kept out to spare their own dependencies.
vi.mock('../services/mcpTools', () => ({ isManageTool: () => false }))
vi.mock('../services/manageAgent', () => ({ describeManageCall: vi.fn() }))
vi.mock('./Menu.vue', () => ({ default: { render: () => null } }))
vi.mock('./MenuItem.vue', () => ({ default: { render: () => null } }))
vi.mock('./MenuSubmenu.vue', () => ({ default: { render: () => null } }))
vi.mock('./MenuDivider.vue', () => ({ default: { render: () => null } }))

let app: ReturnType<typeof createApp> | undefined
let root: HTMLElement

beforeEach(() => {
  setActivePinia(createPinia())
  // jsdom has no media queries and no ResizeObserver; Element Plus wants both.
  vi.stubGlobal('matchMedia', (query: string) => ({
    matches: false, media: query, onchange: null,
    addListener: vi.fn(), removeListener: vi.fn(),
    addEventListener: vi.fn(), removeEventListener: vi.fn(), dispatchEvent: vi.fn(),
  }))
  vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} })
})

afterEach(() => {
  app?.unmount()
  app = undefined
  document.body.innerHTML = ''
})

function mountSidebar() {
  const store = useAIStore()
  if (!store.currentSession) store.createSession()
  root = document.createElement('div')
  document.body.appendChild(root)
  app = createApp(AISidebar)
  app.use(ElementPlus)
  app.mount(root)
}

// What the agent loop does while the model reasons: the newest assistant
// message holds thinking and nothing else yet.
function startThinking(id: string, thinking: string) {
  const store = useAIStore()
  if (!store.currentSession) store.createSession()
  store.isRunning = true
  store.status = 'thinking'
  const message = store.addMessage({ id, role: 'assistant', content: '' })
  message.thinking = thinking
}

function blocks() {
  return Array.from(root.querySelectorAll<HTMLElement>('.ai-message.assistant .thinking-block')).map(block => {
    const body = block.querySelector<HTMLElement>('.thinking-content')!
    return { text: body.textContent ?? '', open: body.style.display !== 'none' }
  })
}

describe('thought process in the transcript', () => {
  it('lists the message that is still only thinking, its thought process open', async () => {
    mountSidebar()
    expect(blocks()).toEqual([])

    startThinking('live', '先看目录\n再看主机')
    await nextTick()
    expect(blocks()).toEqual([{ text: '先看目录\n再看主机', open: true }])
  })

  it('lists the round after a tool call the same way', async () => {
    const store = useAIStore()
    store.createSession()
    store.currentSession!.messages = [
      { id: 'ask', role: 'user', content: '帮我看下容器连接有哪些', createdAt: 1 },
      {
        id: 'first', role: 'assistant', content: '', createdAt: 2,
        thinking: '先查一遍', thinkingDurationMs: 6000,
        tool_calls: [{
          id: 'call', type: 'function',
          function: { name: 'mcp__uniterm_manage__list_connections', arguments: '{}' },
        }],
      },
      { id: 'result', role: 'tool', content: '{"connections": []}', tool_call_id: 'call', createdAt: 3 },
    ]
    mountSidebar()
    // The finished one is listed, folded up.
    expect(blocks()).toEqual([{ text: '先查一遍', open: false }])

    startThinking('second', '看到了，再挑出容器连接')
    await nextTick()
    expect(blocks()).toEqual([
      { text: '先查一遍', open: false },
      { text: '看到了，再挑出容器连接', open: true },
    ])
  })
})

// The bubble header (pulsing dot, ticking duration) already says "thinking";
// a "思考中..." row at the bottom of the same screen would say it twice.
function statusRow() {
  return root.querySelector<HTMLElement>('.ai-thinking .thinking-text')?.textContent ?? null
}

describe('bottom status row vs the live bubble', () => {
  it('hides the row while the newest bubble streams its thought process', async () => {
    mountSidebar()
    startThinking('live', '先看目录')
    await nextTick()
    expect(statusRow()).toBeNull()
  })

  it('keeps the row before the first thinking delta arrives', async () => {
    mountSidebar()
    const store = useAIStore()
    store.isRunning = true
    store.status = 'thinking'
    store.addMessage({ id: 'live', role: 'assistant', content: '' })
    await nextTick()
    expect(statusRow()).toBe('ai.thinking')
  })

  it('brings the row back for the other running states', async () => {
    mountSidebar()
    startThinking('live', '先看目录')
    await nextTick()
    expect(statusRow()).toBeNull()

    const store = useAIStore()
    store.status = 'outputting'
    await nextTick()
    expect(statusRow()).toBe('ai.outputting')
  })
})
