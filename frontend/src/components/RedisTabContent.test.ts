// @vitest-environment jsdom
// Mount the real Redis tab and drive it:
//  - the key tree's multi-select mode: hidden by default, entered from the
//    context menu, left through 取消;
//  - the right pane's tab strip (ARDM's Tabs.vue rules): which click reuses a
//    tab, which one opens another, and how tabs close.
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, h, nextTick, ref } from 'vue'
import ElementPlus from 'element-plus'
import RedisTabContent from './RedisTabContent.vue'

const { mocks, handlers } = vi.hoisted(() => {
  const mocks: Record<string, ReturnType<typeof vi.fn>> = {}
  for (const name of [
    'SaveFileDialog', 'WriteFileBase64', 'RedisScanAllKeysStream', 'RedisDeleteKeys',
    'RedisStreamRange', 'RedisGetKeyInfo', 'RedisGetString', 'RedisSetString', 'RedisGetHashAll',
    'RedisHashSet', 'RedisGetListRange', 'RedisListPush', 'RedisGetSetAll', 'RedisSetAdd',
    'RedisGetSortedSetRange', 'RedisZSetAdd', 'RedisDeleteKey', 'RedisSetKeyTTL',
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
// The tab bodies are stubs that render what the tab strip needs to show:
// the key of a value tab, and which tab a console belongs to.
vi.mock('./RedisKeyDetail.vue', async () => {
  const { h } = await import('vue')
  return {
    default: {
      props: { sessionId: String, keyName: String, fallbackType: String, deleting: Boolean },
      emits: ['delete'],
      render(this: any) { return h('div', { class: 'key-detail-stub' }, this.keyName) },
    },
  }
})
vi.mock('./RedisCliPanel.vue', async () => {
  const { h } = await import('vue')
  return {
    default: {
      props: { sessionId: String, instanceId: String, active: Boolean },
      render(this: any) { return h('div', { class: 'cli-stub', 'data-instance': this.instanceId }, 'cli') },
    },
  }
})
vi.mock('./RedisInfoPanel.vue', async () => {
  const { h } = await import('vue')
  return { default: { render: () => h('div', { class: 'info-stub' }, 'info') } }
})
vi.mock('./RedisSlowLogPanel.vue', async () => {
  const { h } = await import('vue')
  return { default: { render: () => h('div', { class: 'slowlog-stub' }, 'slowlog') } }
})
vi.mock('./RedisFolderTools.vue', async () => {
  const { h } = await import('vue')
  return {
    default: {
      props: { sessionId: String, mode: String, pattern: String, maxKeys: Number },
      emits: ['close', 'deleted'],
      render(this: any) {
        // Lets a test report a folder delete the way the real panel does.
        return h('button', { class: 'tools-stub', 'data-pattern': this.pattern, onClick: () => this.$emit('deleted', 1, ['app:user:1']) }, 'tools')
      },
    },
  }
})
vi.mock('element-plus', async (importOriginal) => {
  const actual = await importOriginal<typeof import('element-plus')>()
  return { ...actual, ElMessageBox: { confirm: vi.fn().mockResolvedValue('confirm'), prompt: vi.fn() } }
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
let tab: any // the RedisTabContent instance: its script-setup bindings
let sessionSeq = 0 // key list state outlives the component: one session per test

beforeEach(async () => {
  for (const m of Object.values(mocks)) m.mockReset()
  mocks.RedisKeyspaceInfo.mockResolvedValue({})
  mocks.RedisScanAllKeysStream.mockResolvedValue(undefined)
  mocks.RedisSwitchDB.mockResolvedValue(undefined)
  root = document.createElement('div')
  document.body.appendChild(root)
  // As in App.vue: the tab mounts before its session exists and the id
  // arrives once connected — that is what starts the first scan.
  const sessionId = ref('')
  app = createApp({
    render: () => h(RedisTabContent, { sessionId: sessionId.value, keySeparator: ':' }),
  })
  app.use(ElementPlus)
  const vm = app.mount(root)
  tab = (vm.$ as any).subTree.component.setupState
  sessionId.value = `tabs-${++sessionSeq}`
  // Mount chains two requests before the scan starts: let them settle.
  await flush()
  // The scan streams its pages in and ends with the hydrated list.
  const scanCalls = mocks.RedisScanAllKeysStream.mock.calls
  const requestId = scanCalls[scanCalls.length - 1]?.[3] as string
  expect(requestId).toMatch(/^tabs-\d+#\d+$/)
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

const click = (el: Element, init: MouseEventInit = {}) =>
  el.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true, ...init }))
const ctrlClick = (el: Element) => click(el, { ctrlKey: true })
const middleClick = (el: Element) =>
  el.dispatchEvent(new MouseEvent('mousedown', { button: 1, bubbles: true, cancelable: true }))
const rightClick = (el: Element) =>
  el.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: 10, clientY: 10 }))
const wheel = (el: Element, deltaY: number) =>
  el.dispatchEvent(new WheelEvent('wheel', { deltaY, bubbles: true, cancelable: true }))
const text = (el: Element | null | undefined) => (el?.textContent ?? '').trim()

const folderRow = (label: string) => [...root.querySelectorAll('.db-header')].find(r => text(r.querySelector('.db-name')) === label)!
const keyRow = (label: string) => [...root.querySelectorAll('.table-item')].find(r => text(r.querySelector('.table-name')) === label)!
const expand = async (label: string) => {
  click(folderRow(label).querySelector('.db-arrow')!)
  await nextTick()
}
// Make app:user:1 ("1") and app:user:2 ("2") visible under the "user" folder.
const openKeys = async () => {
  await expand('app')
  await expand('user')
}
const toolbar = (title: string) => root.querySelector(`.redis-toolbar button[title="${title}"]`)!
const menuItems = () => [...root.querySelectorAll('.redis-ctx-item')].map(text)
const clickMenuItem = async (label: string) => {
  click([...root.querySelectorAll('.redis-ctx-item')].find(el => text(el) === label)!)
  await nextTick()
}

const checks = () => [...root.querySelectorAll('.redis-key-list .row-check')] as HTMLInputElement[]
const barButtons = () => [...root.querySelectorAll('.multi-bar button')].map(text)

// The tab strip and the tab bodies.
const tabs = () => [...root.querySelectorAll('.right-tab')]
const tabLabels = () => tabs().map(t => text(t.querySelector('.right-tab-label')))
const activeTabIndex = () => tabs().findIndex(t => t.classList.contains('active'))
const shownBodies = () =>
  [...root.querySelectorAll('.redis-right-body')]
    .filter(b => (b as HTMLElement).style.display !== 'none')
    .map(text)
const tabStrip = () => root.querySelector('.redis-right-tabs')!

// Enter the multi-select mode the way a user does: 多项选择 in the folder's context menu.
async function enterMultiSelect() {
  rightClick(folderRow('app'))
  await nextTick()
  click(root.querySelector('.redis-ctx-item')!)
  await nextTick()
}

describe('RedisTabContent multi-select mode', () => {
  it('hides the checkboxes and the batch bar until the context menu asks for them', async () => {
    await openKeys()
    expect(root.querySelectorAll('.table-item').length).toBe(2)
    expect(checks()).toHaveLength(0)
    expect(root.querySelector('.multi-bar')).toBeNull()

    rightClick(folderRow('app'))
    await nextTick()
    expect(menuItems()).toEqual(['redis.ctxMultiSelect', 'redis.ctxLoadFolder', 'redis.ctxMemoryScan', 'redis.ctxDeleteFolder'])
  })

  it('offers 多项选择 in the key menu as well, between 删除 and 新标签页打开', async () => {
    await openKeys()
    rightClick(keyRow('1'))
    await nextTick()
    expect(menuItems()).toEqual(['common.copy', 'common.delete', 'redis.ctxMultiSelect', 'redis.ctxOpenNewTab', 'redis.ctxExportKey'])
    click(root.querySelectorAll('.redis-ctx-item')[2])
    await nextTick()
    expect(root.querySelector('.multi-bar')).not.toBeNull()
    // Already in the mode: the item is not offered again.
    rightClick(keyRow('1'))
    await nextTick()
    expect(menuItems()).toEqual(['common.copy', 'common.delete', 'redis.ctxOpenNewTab', 'redis.ctxExportKey'])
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
    await openKeys()
    const [appBox, orderBox, userBox, user1Box, user2Box] = checks()

    click(keyRow('1'))
    await nextTick()
    expect(user1Box.checked).toBe(true)
    expect(userBox.indeterminate).toBe(true)
    expect(appBox.indeterminate).toBe(true)
    // Ticking does not open the key: no value tab appears.
    expect(tabs()).toHaveLength(0)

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
    await openKeys()
    click(keyRow('1'))
    await nextTick()
    click(root.querySelectorAll('.multi-bar button')[3])
    await nextTick()
    expect(root.querySelector('.multi-bar')).toBeNull()
    expect(checks()).toHaveLength(0)

    click(keyRow('1'))
    await nextTick()
    expect(tabLabels()).toEqual(['app:user:1'])
    expect(shownBodies()).toEqual(['app:user:1'])
  })
})

describe('RedisTabContent right tabs', () => {
  it('starts without tabs and shows the placeholder', () => {
    expect(tabs()).toHaveLength(0)
    expect(text(root.querySelector('.redis-placeholder.full'))).toBe('redis.selectKey')
  })

  it('opens another console on every click; info and slow log keep one tab each', async () => {
    click(toolbar('redis.cliConsole')); await nextTick()
    click(toolbar('redis.cliConsole')); await nextTick()
    click(toolbar('redis.infoPanel')); await nextTick()
    click(toolbar('redis.infoPanel')); await nextTick()
    click(toolbar('redis.slowLog')); await nextTick()
    click(toolbar('redis.slowLog')); await nextTick()

    expect(tabLabels()).toEqual(['redis.cliConsole', 'redis.cliConsole', 'redis.infoPanel', 'redis.slowLog'])
    expect(activeTabIndex()).toBe(3)
    // Two consoles, each its own instance; only the active tab's body shows.
    expect(root.querySelectorAll('.cli-stub')).toHaveLength(2)
    expect(shownBodies()).toEqual(['slowlog'])
    // The toolbar marks the kind of the active tab.
    expect(toolbar('redis.slowLog').classList.contains('active')).toBe(true)
    expect(toolbar('redis.infoPanel').classList.contains('active')).toBe(false)

    click(tabs()[1])
    await nextTick()
    expect(shownBodies()).toEqual(['cli'])
  })

  it('replaces the active value tab with a clicked key, or appends when another kind is active', async () => {
    await openKeys()
    click(keyRow('1')); await nextTick()
    expect(tabLabels()).toEqual(['app:user:1'])
    expect(shownBodies()).toEqual(['app:user:1'])

    click(keyRow('2')); await nextTick()
    // In place: still a single value tab, now for the other key.
    expect(tabLabels()).toEqual(['app:user:2'])

    click(toolbar('redis.cliConsole')); await nextTick()
    expect(tabLabels()).toEqual(['app:user:2', 'redis.cliConsole'])
    expect(activeTabIndex()).toBe(1)

    click(keyRow('1')); await nextTick()
    expect(tabLabels()).toEqual(['app:user:2', 'redis.cliConsole', 'app:user:1'])
    expect(activeTabIndex()).toBe(2)
    expect(shownBodies()).toEqual(['app:user:1'])
  })

  it('only activates a key that is already open', async () => {
    await openKeys()
    click(keyRow('1')); await nextTick()
    click(toolbar('redis.cliConsole')); await nextTick()
    expect(activeTabIndex()).toBe(1)

    click(keyRow('1')); await nextTick()
    expect(tabLabels()).toEqual(['app:user:1', 'redis.cliConsole'])
    expect(activeTabIndex()).toBe(0)
  })

  it('appends on Ctrl+click, and marks the row of the active value tab', async () => {
    await openKeys()
    ctrlClick(keyRow('1')); await nextTick()
    ctrlClick(keyRow('2')); await nextTick()
    expect(tabLabels()).toEqual(['app:user:1', 'app:user:2'])
    // Already open, even for Ctrl+click: it is activated, not duplicated.
    ctrlClick(keyRow('1')); await nextTick()
    expect(tabLabels()).toEqual(['app:user:1', 'app:user:2'])
    expect(activeTabIndex()).toBe(0)

    expect(keyRow('1').classList.contains('selected')).toBe(true)
    expect(keyRow('2').classList.contains('selected')).toBe(false)
  })

  it('offers 新标签页打开 in the key menu', async () => {
    await openKeys()
    rightClick(keyRow('1'))
    await nextTick()
    expect(menuItems()).toEqual(['common.copy', 'common.delete', 'redis.ctxMultiSelect', 'redis.ctxOpenNewTab', 'redis.ctxExportKey'])
    await clickMenuItem('redis.ctxOpenNewTab')
    expect(tabLabels()).toEqual(['app:user:1'])

    click(keyRow('2')); await nextTick()
    expect(tabLabels()).toEqual(['app:user:2'])
    rightClick(keyRow('1'))
    await nextTick()
    await clickMenuItem('redis.ctxOpenNewTab')
    expect(tabLabels()).toEqual(['app:user:2', 'app:user:1'])
    expect(activeTabIndex()).toBe(1)
  })

  it('picks the right neighbour when the active tab closes, else the left one', async () => {
    await openKeys()
    click(keyRow('1')); await nextTick()
    click(toolbar('redis.cliConsole')); await nextTick()
    ctrlClick(keyRow('2')); await nextTick()
    expect(tabLabels()).toEqual(['app:user:1', 'redis.cliConsole', 'app:user:2'])

    click(tabs()[1]); await nextTick()
    click(tabs()[1].querySelector('.right-tab-close')!); await nextTick()
    expect(tabLabels()).toEqual(['app:user:1', 'app:user:2'])
    expect(activeTabIndex()).toBe(1)

    // The last tab: nothing to its right, so the left one follows.
    click(tabs()[1].querySelector('.right-tab-close')!); await nextTick()
    expect(tabLabels()).toEqual(['app:user:1'])
    expect(activeTabIndex()).toBe(0)

    click(tabs()[0].querySelector('.right-tab-close')!); await nextTick()
    expect(tabs()).toHaveLength(0)
    expect(text(root.querySelector('.redis-placeholder.full'))).toBe('redis.selectKey')
  })

  it('closes on a middle click and steps through the tabs with the wheel', async () => {
    await openKeys()
    click(keyRow('1')); await nextTick()
    click(toolbar('redis.cliConsole')); await nextTick()
    ctrlClick(keyRow('2')); await nextTick()
    expect(activeTabIndex()).toBe(2)

    wheel(tabStrip(), -100); await nextTick()
    expect(activeTabIndex()).toBe(1)
    wheel(tabStrip(), -100); await nextTick()
    expect(activeTabIndex()).toBe(0)
    // No tab further left.
    wheel(tabStrip(), -100); await nextTick()
    expect(activeTabIndex()).toBe(0)
    wheel(tabStrip(), 100); await nextTick()
    expect(activeTabIndex()).toBe(1)

    // Closing a tab that is not the active one leaves the active one alone.
    middleClick(tabs()[2]); await nextTick()
    expect(tabLabels()).toEqual(['app:user:1', 'redis.cliConsole'])
    expect(activeTabIndex()).toBe(1)
  })

  it('closes this / other / left / right tabs from the tab menu', async () => {
    await openKeys()
    click(keyRow('1')); await nextTick()
    click(toolbar('redis.cliConsole')); await nextTick()
    ctrlClick(keyRow('2')); await nextTick()
    click(toolbar('redis.infoPanel')); await nextTick()
    expect(tabLabels()).toEqual(['app:user:1', 'redis.cliConsole', 'app:user:2', 'redis.infoPanel'])

    rightClick(tabs()[2]); await nextTick()
    expect(menuItems()).toEqual(['common.close', 'tab.closeOther', 'tab.closeLeft', 'tab.closeRight'])
    await clickMenuItem('tab.closeRight')
    expect(tabLabels()).toEqual(['app:user:1', 'redis.cliConsole', 'app:user:2'])
    expect(activeTabIndex()).toBe(2)

    rightClick(tabs()[0]); await nextTick()
    await clickMenuItem('tab.closeLeft')
    expect(tabLabels()).toEqual(['app:user:1', 'redis.cliConsole', 'app:user:2'])
    expect(activeTabIndex()).toBe(0)

    rightClick(tabs()[1]); await nextTick()
    await clickMenuItem('tab.closeOther')
    expect(tabLabels()).toEqual(['redis.cliConsole'])
    expect(activeTabIndex()).toBe(0)

    rightClick(tabs()[0]); await nextTick()
    await clickMenuItem('common.close')
    expect(tabs()).toHaveLength(0)
  })

  it('closes the tab of a deleted key', async () => {
    await openKeys()
    click(keyRow('1')); await nextTick()
    ctrlClick(keyRow('2')); await nextTick()
    expect(tabLabels()).toEqual(['app:user:1', 'app:user:2'])

    rightClick(keyRow('2'))
    await nextTick()
    await clickMenuItem('common.delete')
    await flush()
    expect(mocks.RedisDeleteKey).toHaveBeenCalledWith(expect.any(String), 'app:user:2')
    expect(tabLabels()).toEqual(['app:user:1'])
  })

  it('opens another folder-tool tab per click, each bound to its folder', async () => {
    rightClick(folderRow('app'))
    await nextTick()
    await clickMenuItem('redis.ctxMemoryScan')
    rightClick(folderRow('app'))
    await nextTick()
    await clickMenuItem('redis.ctxMemoryScan')
    rightClick(folderRow('app'))
    await nextTick()
    await clickMenuItem('redis.ctxDeleteFolder')

    expect(tabLabels()).toEqual(['redis.ctxMemoryScan', 'redis.ctxMemoryScan', 'redis.ctxDeleteFolder'])
    expect(tabs().map(t => t.getAttribute('title'))).toEqual([
      'redis.ctxMemoryScan: app:*', 'redis.ctxMemoryScan: app:*', 'redis.ctxDeleteFolder: app:*',
    ])
    expect(activeTabIndex()).toBe(2)
  })

  it('closes the tabs of keys a folder scan-delete removed', async () => {
    await openKeys()
    click(keyRow('1')); await nextTick()
    ctrlClick(keyRow('2')); await nextTick()
    rightClick(folderRow('app'))
    await nextTick()
    await clickMenuItem('redis.ctxDeleteFolder')
    expect(tabLabels()).toEqual(['app:user:1', 'app:user:2', 'redis.ctxDeleteFolder'])

    click(root.querySelector('.tools-stub')!)
    await flush()
    expect(tabLabels()).toEqual(['app:user:2', 'redis.ctxDeleteFolder'])
  })

  it('closes value and folder-tool tabs when the DB changes, and keeps the rest', async () => {
    await openKeys()
    click(keyRow('1')); await nextTick()
    rightClick(folderRow('app'))
    await nextTick()
    await clickMenuItem('redis.ctxMemoryScan')
    click(toolbar('redis.cliConsole')); await nextTick()
    click(toolbar('redis.infoPanel')); await nextTick()
    expect(tabLabels()).toEqual(['app:user:1', 'redis.ctxMemoryScan', 'redis.cliConsole', 'redis.infoPanel'])

    await tab.onSwitchDB(1)
    await flush()
    expect(mocks.RedisSwitchDB).toHaveBeenCalledWith(expect.any(String), 1)
    expect(tabLabels()).toEqual(['redis.cliConsole', 'redis.infoPanel'])
    expect(activeTabIndex()).toBe(1)
  })
})

describe('RedisTabContent key export', () => {
  async function tickAndExport() {
    await enterMultiSelect()
    await openKeys()
    click(keyRow('1'))
    await nextTick()
    const exportBtn = [...root.querySelectorAll('.multi-bar button')]
      .find(b => text(b) === 'redis.ctxExportKey') as HTMLButtonElement
    click(exportBtn)
    await flush()
    return exportBtn
  }

  it('shows a spinner on the batch button while the export runs', async () => {
    mocks.RedisGetKeyInfo.mockResolvedValue({ name: 'app:user:1', type: 'string', ttl: -1 })
    mocks.RedisGetString.mockResolvedValue('v')
    let resolveSave!: (p: unknown) => void
    mocks.SaveFileDialog.mockReturnValue(new Promise(r => { resolveSave = r }))

    const exportBtn = await tickAndExport()
    // Still writing: the button spins (and cannot be clicked again).
    expect(exportBtn.className).toContain('is-loading')
    expect(exportBtn.disabled).toBe(true)
    expect(mocks.SaveFileDialog).toHaveBeenCalledTimes(1)
    click(exportBtn)
    await flush()
    expect(mocks.SaveFileDialog).toHaveBeenCalledTimes(1)

    resolveSave('C:/demo/keys.json')
    await flush()
    expect(mocks.WriteFileBase64).toHaveBeenCalledTimes(1)
    // Done: no spinner, and leaving the mode again is part of the flow.
    const bar = root.querySelector('.multi-bar')
    expect(bar).toBeNull()
  })

  it('refuses a second export while one is still running (context menu too)', async () => {
    mocks.RedisGetKeyInfo.mockResolvedValue({ name: 'app:user:1', type: 'string', ttl: -1 })
    mocks.RedisGetString.mockResolvedValue('v')
    let resolveSave!: (p: unknown) => void
    mocks.SaveFileDialog.mockReturnValue(new Promise(r => { resolveSave = r }))

    await tickAndExport()
    rightClick(keyRow('1'))
    await nextTick()
    await clickMenuItem('redis.ctxExportKey')
    await nextTick()
    // The running export owns the flag; the second request is dropped.
    expect(mocks.SaveFileDialog).toHaveBeenCalledTimes(1)

    resolveSave('C:/demo/one.json')
    await flush()
    // The guard is released: another export goes through.
    mocks.SaveFileDialog.mockResolvedValue('C:/demo/2.json')
    rightClick(keyRow('1'))
    await nextTick()
    await clickMenuItem('redis.ctxExportKey')
    await flush()
    expect(mocks.SaveFileDialog).toHaveBeenCalledTimes(2)
  })
})
