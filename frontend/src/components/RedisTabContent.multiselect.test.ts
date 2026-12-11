// @vitest-environment jsdom
// Mount the real Redis tab and drive the key tree's multi-select mode: hidden
// by default, entered from the context menu, left through 取消.
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, h, nextTick, ref } from 'vue'
import ElementPlus from 'element-plus'
import RedisTabContent from './RedisTabContent.vue'

const { mocks, handlers } = vi.hoisted(() => {
  const mocks: Record<string, ReturnType<typeof vi.fn>> = {}
  for (const name of [
    'SaveFileDialog', 'WriteFileBase64', 'RedisScanAllKeysStream', 'RedisDeleteKeys', 'RedisScanCollection',
    'RedisStreamRange', 'RedisHashSetMany', 'RedisHashFieldTTL', 'RedisHashFieldExpire', 'RedisApplyListEdits',
    'RedisGetKeyInfo', 'RedisGetString', 'RedisSetString', 'RedisGetHashAll', 'RedisHashSet', 'RedisHashDel',
    'RedisGetListRange', 'RedisListPush', 'RedisGetSetAll', 'RedisSetAdd', 'RedisSetRemove',
    'RedisGetSortedSetRange', 'RedisZSetAdd', 'RedisZSetRemove', 'RedisDeleteKey', 'RedisSetKeyTTL',
    'RedisSwitchDB', 'RedisKeyspaceInfo', 'RedisDBCount',
  ]) mocks[name] = vi.fn()
  return { mocks, handlers: {} as Record<string, (ev: unknown) => void> }
})

vi.mock('../../bindings/github.com/ys-ll/uniterm/app', () => ({ ...mocks }))
// The streaming search registers its event handlers here; the test fires them.
vi.mock('@wailsio/runtime', () => ({
  Events: {
    On: (name: string, cb: (ev: unknown) => void) => {
      handlers[name] = cb
      return () => {}
    },
  },
}))
// The right-hand panels are not under test; only their import must not pull
// in the bindings.
vi.mock('./RedisInfoPanel.vue', () => ({ default: { render: () => null } }))
vi.mock('./RedisFolderTools.vue', () => ({ default: { render: () => null } }))
vi.mock('./RedisSlowLogPanel.vue', () => ({ default: { render: () => null } }))
vi.mock('./RedisCollectionBar.vue', () => ({ default: { render: () => null } }))
vi.mock('./RedisStreamEditor.vue', () => ({ default: { render: () => null } }))
vi.mock('./RedisCliPanel.vue', () => ({ default: { render: () => null } }))
vi.mock('element-plus', async (importOriginal) => {
  const actual = await importOriginal<typeof import('element-plus')>()
  return { ...actual, ElMessageBox: { confirm: vi.fn(), prompt: vi.fn() } }
})
vi.mock('../i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('../services/message', () => ({ msg: { error: vi.fn(), warning: vi.fn(), success: vi.fn() } }))
vi.mock('../stores/localStateStore', () => ({
  useLocalStateStore: () => ({ state: { redisTreeWidth: 0 }, init: async () => {}, update: vi.fn() }),
}))

const KEYS = [
  { name: 'app:order:1', type: 'string', ttl: -1 },
  { name: 'app:user:1', type: 'string', ttl: -1 },
  { name: 'app:user:2', type: 'hash', ttl: -1 },
]

// jsdom has neither; Element Plus needs both.
beforeAll(() => {
  ;(globalThis as any).ResizeObserver = class { observe() {} unobserve() {} disconnect() {} }
  ;(globalThis as any).matchMedia = () => ({ matches: false, addEventListener() {}, removeEventListener() {} })
})

let app: ReturnType<typeof createApp> | null = null
let root: HTMLElement
let sessionSeq = 0 // key list state outlives the component: one session per test

beforeEach(async () => {
  for (const m of Object.values(mocks)) m.mockReset()
  mocks.RedisKeyspaceInfo.mockResolvedValue({})
  mocks.RedisScanAllKeysStream.mockResolvedValue(undefined)
  root = document.createElement('div')
  document.body.appendChild(root)
  // As in App.vue: the tab mounts before its session exists and the id
  // arrives once connected — that is what starts the first scan.
  const sessionId = ref('')
  app = createApp({
    render: () => h(RedisTabContent, { sessionId: sessionId.value, keySeparator: ':' }),
  })
  app.use(ElementPlus)
  app.mount(root)
  sessionId.value = `multi-${++sessionSeq}`
  // Mount chains two requests before the scan starts: let them settle.
  await flush()
  // The scan streams its pages in and ends with the hydrated list.
  const scanCalls = mocks.RedisScanAllKeysStream.mock.calls
  const requestId = scanCalls[scanCalls.length - 1]?.[3] as string
  expect(requestId).toMatch(/^multi-\d+#\d+$/)
  handlers['redis:scanBatch']({ data: { requestId, names: KEYS.map(k => k.name) } })
  handlers['redis:scanDone']({ data: { requestId, keys: KEYS, truncated: false } })
  await nextTick()
})

afterEach(() => {
  app?.unmount()
  app = null
  root.remove()
})

async function flush() {
  for (let i = 0; i < 6; i++) {
    await Promise.resolve()
    await nextTick()
  }
}

const click = (el: Element) => el.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true }))
const rightClick = (el: Element) => el.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: 10, clientY: 10 }))
const text = (el: Element | null | undefined) => (el?.textContent ?? '').trim()
const folderRow = (label: string) => [...root.querySelectorAll('.db-header')].find(r => text(r.querySelector('.db-name')) === label)!
const keyRow = (label: string) => [...root.querySelectorAll('.table-item')].find(r => text(r.querySelector('.table-name')) === label)!
const expand = async (label: string) => {
  click(folderRow(label).querySelector('.db-arrow')!)
  await nextTick()
}
const menuItems = () => [...root.querySelectorAll('.redis-ctx-item')].map(text)
const checks = () => [...root.querySelectorAll('.redis-key-list .row-check')] as HTMLInputElement[]
const barButtons = () => [...root.querySelectorAll('.multi-bar button')].map(text)

// Enter the mode the way a user does: 多项选择 in the folder's context menu.
async function enterMultiSelect() {
  rightClick(folderRow('app'))
  await nextTick()
  click(root.querySelector('.redis-ctx-item')!)
  await nextTick()
}

describe('RedisTabContent multi-select mode', () => {
  it('hides the checkboxes and the batch bar until the context menu asks for them', async () => {
    await expand('app')
    await expand('user')
    expect(root.querySelectorAll('.table-item').length).toBe(2)
    expect(checks()).toHaveLength(0)
    expect(root.querySelector('.multi-bar')).toBeNull()

    rightClick(folderRow('app'))
    await nextTick()
    expect(menuItems()).toEqual(['redis.ctxMultiSelect', 'redis.ctxLoadFolder', 'redis.ctxMemoryScan', 'redis.ctxDeleteFolder'])
  })

  it('offers 多项选择 in the key menu as well, between 删除 and 导出', async () => {
    await expand('app')
    await expand('user')
    rightClick(keyRow('1'))
    await nextTick()
    expect(menuItems()).toEqual(['common.copy', 'common.delete', 'redis.ctxMultiSelect', 'redis.ctxExportKey'])
    click(root.querySelectorAll('.redis-ctx-item')[2])
    await nextTick()
    expect(root.querySelector('.multi-bar')).not.toBeNull()
    // Already in the mode: the item is not offered again.
    rightClick(keyRow('1'))
    await nextTick()
    expect(menuItems()).toEqual(['common.copy', 'common.delete', 'redis.ctxExportKey'])
  })

  it('shows the batch bar and a checkbox on every row once entered', async () => {
    await enterMultiSelect()
    expect(barButtons()).toEqual(['common.copy', 'redis.ctxExportKey', 'common.delete', 'common.cancel'])
    expect(text(root.querySelector('.sel-count'))).toBe('redis.selectedCount')
    // Nothing is ticked yet: the batch actions wait, 取消 does not.
    const buttons = [...root.querySelectorAll('.multi-bar button')]
    expect(buttons.slice(0, 3).map(b => (b as HTMLButtonElement).disabled)).toEqual([true, true, true])
    expect((buttons[3] as HTMLButtonElement).disabled).toBe(false)

    expect(checks()).toHaveLength(1) // app
    await expand('app')
    expect(checks()).toHaveLength(3) // app, order, user
    await expand('user')
    expect(checks()).toHaveLength(5)
  })

  it('ticks on a row click instead of opening the key, and cascades through folders', async () => {
    await enterMultiSelect()
    await expand('app')
    await expand('user')
    const [appBox, orderBox, userBox, user1Box, user2Box] = checks()

    click(keyRow('1'))
    await nextTick()
    expect(user1Box.checked).toBe(true)
    expect(userBox.indeterminate).toBe(true)
    expect(appBox.indeterminate).toBe(true)
    expect(mocks.RedisGetKeyInfo).not.toHaveBeenCalled()

    // A folder row ticks its keys instead of folding.
    click(folderRow('order'))
    await nextTick()
    expect(orderBox.checked).toBe(true)
    expect(root.querySelectorAll('.table-item').length).toBe(2)
    expect(appBox.indeterminate).toBe(true)

    click(folderRow('user'))
    await nextTick()
    expect(user2Box.checked).toBe(true)
    expect(userBox.checked).toBe(true)
    expect(userBox.indeterminate).toBe(false)
    expect(appBox.checked).toBe(true)

    // Everything is ticked: the folder box unticks it again.
    click(appBox)
    await nextTick()
    expect(checks().every(c => !c.checked && !c.indeterminate)).toBe(true)

    click(keyRow('1'))
    await nextTick()
    expect(user1Box.checked).toBe(true)
  })

  it('leaves the mode on 取消 and opens keys on click again', async () => {
    await enterMultiSelect()
    await expand('app')
    await expand('user')
    click(keyRow('1'))
    await nextTick()
    click(root.querySelectorAll('.multi-bar button')[3])
    await nextTick()
    expect(root.querySelector('.multi-bar')).toBeNull()
    expect(checks()).toHaveLength(0)

    click(keyRow('1'))
    await nextTick()
    expect(mocks.RedisGetKeyInfo).toHaveBeenCalledWith(expect.any(String), 'app:user:1')
  })
})
