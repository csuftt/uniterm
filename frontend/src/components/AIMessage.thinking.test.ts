// @vitest-environment jsdom
// The thought-process block of an assistant message (AIMessage.vue): open
// while the thinking streams in and folded once it is over, a click on the
// header wins over both, and the newest lines of a live stream stay in view.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, nextTick, reactive } from 'vue'
import { createPinia, setActivePinia } from 'pinia'
import ElementPlus from 'element-plus'
import AIMessage from './AIMessage.vue'
import { useAIStore } from '../stores/aiStore'
import type { AIMessage as Message } from '../types/ai'

vi.mock('@wailsio/runtime', () => ({
  Events: { On: vi.fn(() => () => {}), Off: vi.fn() },
}))

// The stores the message reads import the Go bindings; only the loaders need
// a result, anything else resolves to nothing.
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
// Not exercised here; kept out to spare their own dependencies.
vi.mock('../services/mcpTools', () => ({ isManageTool: () => false }))
vi.mock('../services/manageAgent', () => ({
  describeManageCall: (_name: string, input: Record<string, unknown>) => JSON.stringify(input),
}))
vi.mock('../services/attachments', () => ({
  attachmentPreviewUrl: () => '',
  formatBytes: (n: number) => String(n),
}))
vi.mock('../i18n', () => ({
  t: (key: string) => key,
  useI18n: () => ({ t: (key: string) => key, locale: { value: 'zh-CN' } }),
}))

let app: ReturnType<typeof createApp> | undefined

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

function thinkingMessage(overrides: Partial<Message> = {}): Message {
  return { id: 'm1', role: 'assistant', content: '', thinking: '先看目录\n再看主机', ...overrides }
}

async function mountMessage(message: Message): Promise<Element> {
  const root = document.createElement('div')
  document.body.appendChild(root)
  app = createApp(AIMessage, { message })
  app.use(ElementPlus)
  app.mount(root)
  await nextTick()
  return root
}

function block(root: Element) {
  const body = () => root.querySelector('.thinking-content') as HTMLElement
  return {
    header: root.querySelector('.thinking-header') as HTMLElement,
    body,
    shown: () => body().style.display !== 'none',
    icon: () => root.querySelector('.toggle-icon')?.textContent?.trim(),
  }
}

// The store state of a turn that is streaming reasoning into `message`.
function startThinking(store: ReturnType<typeof useAIStore>, ...messages: Message[]) {
  if (!store.currentSession) store.createSession()
  store.currentSession!.messages = messages
  store.isRunning = true
  store.status = 'thinking'
  store.thinkingStartedAt = Date.now()
}

function endThinking(store: ReturnType<typeof useAIStore>, message: Message) {
  // What the agent does when the first visible token arrives: stamps the
  // duration and moves on from "thinking".
  message.thinkingDurationMs = 1200
  store.status = 'outputting'
  store.isRunning = false
}

describe('thought-process block', () => {
  it('is open while the thinking streams in and folds up once it is over', async () => {
    const store = useAIStore()
    const message = reactive(thinkingMessage())
    startThinking(store, message)
    const root = await mountMessage(message)
    expect(block(root).shown()).toBe(true)
    expect(block(root).icon()).toBe('▼')
    expect(block(root).body().textContent).toContain('先看目录')

    endThinking(store, message)
    await nextTick()
    expect(block(root).shown()).toBe(false)
    expect(block(root).icon()).toBe('▶')
  })

  it('is folded for a message whose thinking is already over', async () => {
    const store = useAIStore()
    const message = reactive(thinkingMessage({ thinkingDurationMs: 900 }))
    store.createSession()
    store.currentSession!.messages = [message]
    const root = await mountMessage(message)
    expect(block(root).shown()).toBe(false)
  })

  it('lets a click on the header win over both directions', async () => {
    const store = useAIStore()
    const message = reactive(thinkingMessage())
    startThinking(store, message)
    const root = await mountMessage(message)

    // Folded by hand while live: the end of the stream leaves it that way.
    block(root).header.click()
    await nextTick()
    expect(block(root).shown()).toBe(false)
    endThinking(store, message)
    await nextTick()
    expect(block(root).shown()).toBe(false)

    // Reopened by hand afterwards: it stays open.
    block(root).header.click()
    await nextTick()
    expect(block(root).shown()).toBe(true)
  })

  it('does not take an older block without a stored duration for a live one', async () => {
    const store = useAIStore()
    const older = reactive(thinkingMessage({ id: 'older' }))
    const live = reactive(thinkingMessage({ id: 'live' }))
    startThinking(store, older, live)
    const root = await mountMessage(older)
    expect(block(root).shown()).toBe(false)
  })

  it('follows the stream unless the reader has scrolled up', async () => {
    const store = useAIStore()
    const message = reactive(thinkingMessage())
    startThinking(store, message)
    const root = await mountMessage(message)
    const body = block(root).body()
    let scrollHeight = 300
    Object.defineProperty(body, 'scrollHeight', { get: () => scrollHeight, configurable: true })
    Object.defineProperty(body, 'clientHeight', { get: () => 128, configurable: true })

    scrollHeight = 500
    message.thinking += '\n新的一行'
    await nextTick()
    expect(body.scrollTop).toBe(500)

    // The reader scrolls up to read earlier lines: the box stops moving.
    body.scrollTop = 100
    body.dispatchEvent(new Event('scroll'))
    scrollHeight = 800
    message.thinking += '\n再一行'
    await nextTick()
    expect(body.scrollTop).toBe(100)
  })
})
