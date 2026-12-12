// @vitest-environment jsdom
// The stream editor's group count must be real right after mount — the
// button reads the loaded groups, so they have to load up front (and again
// when another key is shown), not only when the panel is opened.
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, h, nextTick, ref } from 'vue'
import ElementPlus from 'element-plus'
import RedisStreamEditor from './RedisStreamEditor.vue'

const { mocks } = vi.hoisted(() => {
  const mocks: Record<string, ReturnType<typeof vi.fn>> = {}
  for (const name of [
    'RedisStreamRange', 'RedisStreamGroups', 'RedisStreamConsumers',
    'RedisStreamAdd', 'RedisStreamDeleteEntry', 'RedisStreamGroupCreate', 'RedisStreamGroupDestroy',
  ]) mocks[name] = vi.fn()
  return { mocks }
})
vi.mock('../../bindings/github.com/ys-ll/uniterm/app', () => ({ ...mocks }))
vi.mock('element-plus', async (importOriginal) => {
  const actual = await importOriginal<typeof import('element-plus')>()
  return { ...actual, ElMessageBox: { confirm: vi.fn().mockResolvedValue('confirm') } }
})
vi.mock('./RedisCollectionBar.vue', async () => {
  const { h } = await import('vue')
  return { default: { render: () => h('div', { class: 'col-bar-stub' }) } }
})
vi.mock('../i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('../services/message', () => ({ msg: { error: vi.fn(), warning: vi.fn(), success: vi.fn() } }))

beforeAll(() => {
  ;(globalThis as any).ResizeObserver = class { observe() {} unobserve() {} disconnect() {} }
  ;(globalThis as any).matchMedia = () => ({ matches: false, addEventListener() {}, removeEventListener() {} })
})

const GROUPS = [
  { name: 'g1', consumers: 4, pending: 0, lastDeliveredId: '1-1', lag: 0 },
  { name: 'g2', consumers: 2, pending: 3, lastDeliveredId: '9-0', lag: 12 },
]

let app: ReturnType<typeof createApp> | null = null
let root: HTMLElement
let keyName: any

beforeEach(async () => {
  for (const m of Object.values(mocks)) m.mockReset()
  mocks.RedisStreamRange.mockResolvedValue({
    total: 310, next: '', done: true,
    entries: [{ id: '1-1', fields: [{ field: 'payload', value: 'x' }] }],
  })
  mocks.RedisStreamGroups.mockResolvedValue(GROUPS.map(g => ({ ...g })))
  root = document.createElement('div')
  document.body.appendChild(root)
  keyName = ref('orders')
  app = createApp({ render: () => h(RedisStreamEditor, { sessionId: 's', keyName: keyName.value }) })
  app.use(ElementPlus)
  app.mount(root)
  await settle()
})

afterEach(() => {
  app?.unmount()
  app = null
  root.remove()
})

async function settle() {
  for (let i = 0; i < 4; i++) {
    await Promise.resolve()
    await nextTick()
  }
}

const groupsButton = () => [...root.querySelectorAll('.stream-actions button')].find(b => b.textContent?.includes('redis.streamGroups'))!

describe('RedisStreamEditor group count', () => {
  it('shows the real group count right after mount, without opening the panel', () => {
    expect(mocks.RedisStreamGroups).toHaveBeenCalledWith('s', 'orders')
    expect(groupsButton().textContent).toContain('redis.streamGroups (2)')
    // The panel stays closed; opening it re-reads the groups.
    expect(root.querySelector('.stream-groups')).toBeNull()
  })

  it('reloads the count when another key is shown, not the previous key\'s', async () => {
    mocks.RedisStreamGroups.mockClear()
    keyName.value = 'other'
    await settle()
    expect(mocks.RedisStreamGroups).toHaveBeenCalledWith('s', 'other')
    expect(groupsButton().textContent).toContain('redis.streamGroups (2)')
  })

  it('shows (0) for a key without groups', async () => {
    mocks.RedisStreamGroups.mockResolvedValue([])
    keyName.value = 'plain'
    await settle()
    expect(groupsButton().textContent).toContain('redis.streamGroups (0)')
  })
})
