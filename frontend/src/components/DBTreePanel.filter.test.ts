// @vitest-environment jsdom
// DBTreePanel visible-database filter: the popover lists every database,
// checkbox changes stay in a draft, and applying persists hidden names for the
// connection and hides those rows from the tree.
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, h, nextTick, ref } from 'vue'
import type { App } from 'vue'
import ElementPlus from 'element-plus'
import DBTreePanel from './DBTreePanel.vue'

const { mocks, local } = vi.hoisted(() => {
  const mocks: Record<string, ReturnType<typeof vi.fn>> = {}
  for (const name of [
    'GetDatabases', 'GetSchemas', 'GetTablePage', 'CreateDatabase', 'DropDatabase', 'DropSchema',
    'CreateTable', 'DropTable', 'DropView', 'TruncateTable', 'CopyTable', 'GetDBCapabilities',
    'DumpTable', 'SaveFileDialogFiltered', 'WriteFileBase64', 'OpenFileDialogFiltered',
    'ReadFileBase64', 'ExecuteSQLScript',
  ]) mocks[name] = vi.fn()
  const local = {
    state: { dbHiddenDbs: {} as Record<string, string[]>, localServiceDirs: {} as Record<string, string> },
    update: vi.fn(async (patch: Record<string, any>) => {
      Object.assign(local.state, patch)
      return true
    }),
    init: vi.fn(async () => {}),
  }
  return { mocks, local }
})

vi.mock('../../bindings/github.com/ys-ll/uniterm/app', () => ({ ...mocks }))
vi.mock('../i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('../services/message', () => ({ msg: { error: vi.fn(), warning: vi.fn(), success: vi.fn() } }))
vi.mock('../services/webSftpBridge', () => ({
  isWebServerMode: async () => false,
  pickBrowserFiles: vi.fn(),
  readBrowserFileAsText: vi.fn(),
  saveBase64InWebServerMode: vi.fn(),
}))
vi.mock('../stores/localStateStore', () => ({ useLocalStateStore: () => local }))
vi.mock('../utils/androidSave', () => ({ tryAndroidSave: async () => 'fallback' }))
vi.mock('../utils/platform', async () => {
  const { ref } = await import('vue')
  return { isNarrowScreen: ref(false) }
})
vi.mock('./Menu.vue', () => ({
  default: {
    props: { visible: Boolean },
    emits: ['update:visible'],
    setup(props: any, { slots, expose, emit }: any) {
      expose({
        open: () => emit('update:visible', true),
        close: () => emit('update:visible', false),
        toggle: () => emit('update:visible', !props.visible),
      })
      return () => props.visible ? h('div', { class: 'menu-stub' }, slots.default?.({ current: undefined })) : null
    },
  },
}))
vi.mock('./MenuItem.vue', async () => {
  const { h } = await import('vue')
  return { default: { setup(_p: any, { slots }: any) { return () => h('div', { class: 'menu-item' }, slots.default?.()) } } }
})
vi.mock('./MenuDivider.vue', () => ({ default: { render: () => null } }))
vi.mock('./MenuSubmenu.vue', async () => {
  const { h } = await import('vue')
  return { default: { setup(_p: any, { slots }: any) { return () => h('div', slots.default?.()) } } }
})
vi.mock('./SqlGeneratorDialog.vue', () => ({ default: { render: () => null } }))

let app: App | undefined
let root: HTMLElement

beforeAll(() => {
  ;(globalThis as any).ResizeObserver = class { observe() {} unobserve() {} disconnect() {} }
  ;(globalThis as any).matchMedia = () => ({ matches: false, addEventListener() {}, removeEventListener() {} })
})

beforeEach(() => {
  for (const m of Object.values(mocks)) m.mockReset()
  local.update.mockClear()
  local.state.dbHiddenDbs = {}
  mocks.GetDBCapabilities.mockResolvedValue({ supportsSchemas: false })
  mocks.GetDatabases.mockResolvedValue(['information_schema', 'mysql', 'db_a', 'db_b'])
  mocks.GetSchemas.mockResolvedValue([])
  mocks.GetTablePage.mockResolvedValue([[], 0])
  root = document.createElement('div')
  document.body.appendChild(root)
})

afterEach(() => {
  app?.unmount()
  app = undefined
  root.remove()
})

async function flush() {
  for (let i = 0; i < 8; i++) {
    await Promise.resolve()
    await nextTick()
  }
}

async function mountTree() {
  app = createApp(DBTreePanel, {
    sessionId: 's1', connectionId: 'conn-1', hostName: 'localhost', defaultDbName: 'db_b', dbType: 'mysql',
  })
  app.use(ElementPlus)
  const vm = app.mount(root)
  await flush()
  return { state: () => (vm.$ as any).setupState }
}

const dbRows = () => [...root.querySelectorAll('.db-header')].map(el => el.getAttribute('data-db-row'))

describe('DBTreePanel visible database filter', () => {
  it('applies the checkbox draft on apply and persists hidden names', async () => {
    const { state } = await mountTree()
    expect(dbRows()).toEqual(['information_schema', 'mysql', 'db_a', 'db_b'])

    ;(root.querySelector('.db-filter-btn') as HTMLElement).dispatchEvent(new MouseEvent('click', { bubbles: true }))
    await flush()
    const panel = root.querySelector('.db-filter-panel') as HTMLElement
    expect(panel).toBeTruthy()
    const checks = [...panel.querySelectorAll('.db-filter-list input[type=checkbox]')] as HTMLInputElement[]
    expect(checks).toHaveLength(4)
    expect(checks.every(c => c.checked)).toBe(true)

    // Uncheck information_schema and mysql, then apply (Enter / outside close path).
    checks[0].click()
    checks[1].click()
    await nextTick()
    expect(state().filterDraft.has('mysql')).toBe(false)
    // Tree is unchanged while the draft is still open.
    expect(dbRows()).toEqual(['information_schema', 'mysql', 'db_a', 'db_b'])

    state().filterMenuVisible = false
    await flush()
    expect(dbRows()).toEqual(['db_a', 'db_b'])
    expect(local.update).toHaveBeenCalledWith({
      dbHiddenDbs: { 'conn-1': ['information_schema', 'mysql'] },
    })
  })

  it('filters the list by keyword and scopes select-all to matching databases', async () => {
    local.state.dbHiddenDbs = { 'conn-1': ['mysql'] }
    const { state } = await mountTree()
    ;(root.querySelector('.db-filter-btn') as HTMLElement).dispatchEvent(new MouseEvent('click', { bubbles: true }))
    await flush()
    const input = root.querySelector('.db-filter-search-input') as HTMLInputElement
    expect(input).toBeTruthy()
    input.value = 'DB_'
    input.dispatchEvent(new Event('input', { bubbles: true }))
    await nextTick()
    const names = () => [...root.querySelectorAll('.db-filter-list .db-filter-name')].map(e => (e.textContent || '').trim())
    expect(names()).toEqual(['db_a', 'db_b'])

    const headInput = root.querySelector('.db-filter-head input') as HTMLInputElement
    expect(headInput.checked).toBe(true)
    headInput.click()
    await nextTick()
    expect(state().filterDraft.has('db_a')).toBe(false)
    expect(state().filterDraft.has('db_b')).toBe(false)
    // Unmatched selections stay untouched: information_schema remains selected,
    // and the originally hidden mysql is not added by matching-subset select-all.
    expect(state().filterDraft.has('information_schema')).toBe(true)
    expect(state().filterDraft.has('mysql')).toBe(false)
    expect(headInput.checked).toBe(false)
    headInput.click()
    await nextTick()
    expect(state().filterDraft.has('db_a')).toBe(true)
    expect(state().filterDraft.has('db_b')).toBe(true)

    input.value = 'zzz'
    input.dispatchEvent(new Event('input', { bubbles: true }))
    await nextTick()
    expect(names()).toEqual([])
    expect(root.textContent).toContain('db.noMatchingDatabases')

    ;(root.querySelector('.db-filter-clear') as HTMLElement).dispatchEvent(new MouseEvent('click', { bubbles: true }))
    await nextTick()
    expect(names()).toEqual(['information_schema', 'mysql', 'db_a', 'db_b'])
    expect(state().filterQuery).toBe('')
  })

  it('hides databases without matching tables during search', async () => {
    mocks.GetTablePage.mockImplementation(async (_sid: string, unit: string, q: string) => {
      if (q) return unit === 'db_a' ? [[{ name: 'cam_table', type: 'table' }], 1] : [[], 0]
      return [[{ name: `${unit}_table`, type: 'table' }], 1]
    })
    await mountTree()
    const input = root.querySelector('.search-wrap .search-input') as HTMLInputElement
    input.value = 'cam'
    input.dispatchEvent(new Event('input', { bubbles: true }))
    await new Promise(r => setTimeout(r, 320))
    await flush()
    expect(dbRows()).toEqual(['db_a'])
    expect(root.textContent).toContain('cam_table')
    expect(root.textContent).not.toContain('db.noTables')

    // Clearing restores every database (back to normal unfiltered mode).
    ;(root.querySelector('.search-wrap .inline-clear-btn') as HTMLElement).dispatchEvent(new MouseEvent('click', { bubbles: true }))
    await new Promise(r => setTimeout(r, 320))
    await flush()
    expect(dbRows()).toEqual(['information_schema', 'mysql', 'db_a', 'db_b'])
  })

  it('Ctrl+F enters highlight-only match mode and Esc exits', async () => {
    mocks.GetTablePage.mockImplementation(async (_sid: string, unit: string) => {
      return unit === 'db_a' ? [[{ name: 'db_table', type: 'table' }], 1] : [[], 0]
    })
    const { state } = await mountTree()
    await state().onToggleDb('db_a')
    await flush()
    expect(root.textContent).toContain('db_table')
    const callsBefore = mocks.GetTablePage.mock.calls.length

    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'f', ctrlKey: true, bubbles: true, cancelable: true }))
    await flush()
    expect(state().highlightMode).toBe(true)
    const input = root.querySelector('.search-wrap .search-input') as HTMLInputElement
    expect(document.activeElement).toBe(input)
    input.value = 'db_'
    input.dispatchEvent(new Event('input', { bubbles: true }))
    await nextTick()

    // Highlight-only: the tree keeps every database and does not query tables.
    expect(dbRows()).toEqual(['information_schema', 'mysql', 'db_a', 'db_b'])
    expect(mocks.GetTablePage.mock.calls.length).toBe(callsBefore)
    expect(state().searchQuery).toBe('')
    expect(state().matchQuery).toBe('db_')
    const marks = [...root.querySelectorAll('mark.tree-match')].map(el => el.textContent)
    expect(marks.filter(t => t === 'db_').length).toBeGreaterThanOrEqual(3)
    expect(root.querySelector('.table-name mark.tree-match')).toBeTruthy()

    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }))
    await flush()
    expect(state().highlightMode).toBe(false)
    expect(state().matchQuery).toBe('')
    expect(root.querySelectorAll('mark.tree-match').length).toBe(0)
  })

  it('restores persisted hidden databases for the connection and can show all again', async () => {
    local.state.dbHiddenDbs = { 'conn-1': ['mysql'] }
    const { state } = await mountTree()
    expect(dbRows()).toEqual(['information_schema', 'db_a', 'db_b'])

    // Header select-all reflects a partial selection and checks every database.
    ;(root.querySelector('.db-filter-btn') as HTMLElement).dispatchEvent(new MouseEvent('click', { bubbles: true }))
    await flush()
    const panel = root.querySelector('.db-filter-panel') as HTMLElement
    const headInput = panel.querySelector('.db-filter-head input') as HTMLInputElement
    expect(headInput.checked).toBe(false)
    expect(headInput.indeterminate).toBe(true)
    headInput.click()
    await nextTick()
    expect(state().filterDraft.size).toBe(4)
    expect(headInput.checked).toBe(true)

    // Uncheck all then apply: tree shows the empty-filter state with reset action.
    headInput.click()
    await nextTick()
    state().onApplyFilterMenu()
    await flush()
    expect(dbRows()).toEqual([])
    expect(root.textContent).toContain('db.noVisibleDatabases')

    const reset = [...root.querySelectorAll('.tree-empty-hint button')][0] as HTMLButtonElement
    reset.click()
    await flush()
    expect(dbRows()).toEqual(['information_schema', 'mysql', 'db_a', 'db_b'])
    expect(local.update).toHaveBeenLastCalledWith({ dbHiddenDbs: {} })
  })
})
