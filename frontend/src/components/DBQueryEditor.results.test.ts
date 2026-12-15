// @vitest-environment jsdom
// Mount the real query console with its editor and grid stubbed and drive a
// multi-statement run: one result tab per query statement, titled by the
// comment above it (else its first FROM table, else "结果 n"); switching tabs
// swaps the rows on screen and each tab keeps its own column sort. Plus the
// single-statement path: a comment above a SELECT must not hide the query.
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import { createApp, h, nextTick } from 'vue'
import type { App } from 'vue'
import ElementPlus from 'element-plus'
import DBQueryEditor from './DBQueryEditor.vue'

const { mocks, selected } = vi.hoisted(() => {
  const mocks: Record<string, ReturnType<typeof vi.fn>> = {}
  for (const name of [
    'ExecuteQuery', 'ExecuteQuerySorted', 'ExecuteStatement', 'GetDatabases', 'GetTables', 'GetTableSchema',
    'DBDefaultTableQuery', 'DBBrowseTable', 'DBUpdateRowsAtomic', 'DBPreviewCSV', 'DBImportCSV', 'DBInsertRow',
    'DBUpdateRow', 'DBDeleteRow', 'ExecuteSQLScript', 'OpenFileDialogFiltered', 'ReadFileBase64',
    'SaveFileDialogFiltered', 'WriteFileBase64', 'LogMessage',
  ]) mocks[name] = vi.fn()
  return { mocks, selected: { text: '' } }
})

vi.mock('../../bindings/github.com/ys-ll/uniterm/app', () => ({ ...mocks }))
vi.mock('../../bindings/github.com/ys-ll/uniterm/backend/database/models', () => ({ ScriptResult: class {} }))
vi.mock('@wailsio/runtime', () => ({ Clipboard: { SetText: vi.fn() } }))
// The editor hands the console whatever the test put in the selection.
vi.mock('./SyntaxEditor.vue', async () => {
  const { h } = await import('vue')
  return {
    default: {
      props: { modelValue: String, filePath: String, compact: Boolean, extraExtensions: null },
      emits: ['update:modelValue', 'execute'],
      setup(_props: unknown, { emit, expose }: any) {
        expose({ getSelectedOrAll: () => selected.text, focus: () => {} })
        return () => h('div', { class: 'editor-stub' })
      },
    },
  }
})
// The grid renders the rows it is given and lets a test click a column.
vi.mock('./DBResultGrid.vue', async () => {
  const { h } = await import('vue')
  return {
    default: {
      props: { rows: Array, columns: Array, sortColumn: String, sortDesc: Boolean },
      emits: ['sort-column'],
      setup(props: any, { emit, expose }: any) {
        // The console closes an open cell edit before every new run.
        expose({ clearEdit: () => {} })
        return () => h('div', {
          class: 'grid-stub',
          'data-sort': `${props.sortColumn}:${props.sortDesc}`,
        }, [
          ...props.columns.map((c: { name: string }) => h('button', { class: 'col', onClick: () => emit('sort-column', c.name) }, c.name)),
          ...props.rows.map((r: Record<string, unknown>) =>
            h('div', { class: 'row' }, props.columns.map((c: { name: string }) => String(r[c.name])).join('|'))),
        ])
      },
    },
  }
})
vi.mock('./DbClauseInput.vue', () => ({ default: { render: () => null } }))
vi.mock('./Menu.vue', () => ({ default: { render: () => null } }))
vi.mock('./MenuItem.vue', () => ({ default: { render: () => null } }))
vi.mock('./MenuDivider.vue', () => ({ default: { render: () => null } }))
vi.mock('../composables/useSqlCompletion', () => ({ createSqlCompletion: () => [] }))
vi.mock('../services/llm', () => ({ chat: vi.fn() }))
vi.mock('../services/message', () => ({ msg: { error: vi.fn(), warning: vi.fn(), success: vi.fn() } }))
vi.mock('../services/webSftpBridge', () => ({
  isWebServerMode: async () => false,
  pickAndStageLocalFileInBrowser: vi.fn(),
  pickBrowserFiles: vi.fn(),
  readBrowserFileAsText: vi.fn(),
  saveBase64InWebServerMode: vi.fn(),
}))
vi.mock('../composables/useDbSqlHistory', () => ({
  loadSqlHistory: () => [],
  pushSqlHistory: (_sessionId: string, entry: unknown) => [entry],
}))
vi.mock('../stores/localStateStore', () => ({
  useLocalStateStore: () => ({ state: { dbConsoleEditorHeight: 0 }, init: async () => {}, update: vi.fn() }),
}))
vi.mock('../utils/androidSave', () => ({ tryAndroidSave: async () => 'fallback' }))
vi.mock('../utils/platform', async () => {
  const { ref } = await import('vue')
  return { isNarrowScreen: ref(false) }
})
vi.mock('../i18n', () => ({
  useI18n: () => ({
    t: (key: string, params?: Record<string, unknown>) => (key === 'db.resultTab' ? `结果 ${params?.n}` : key),
  }),
}))

const COLUMNS = [{ name: 'id', type: '' }, { name: 'model_name', type: '' }]
const RESULTS = [
  {
    index: 0, line: 2, title: 'A. 最可疑：正式设备模型的状态', durationMs: 2636,
    sql: 'SELECT id, model_name FROM suiteng_iot.iot_device_model WHERE model_code IN (\'2100000001\', \'2100000002\')',
    columns: COLUMNS, rows: [{ id: 1, model_name: '枪式摄像头' }, { id: 2, model_name: '球机' }], hasMore: false,
  },
  {
    index: 1, line: 6, title: 'B. 物模型草稿建出来没有', durationMs: 713,
    sql: 'SELECT id, model_name FROM suiteng_iot.iot_thing_model_draft WHERE id = 1',
    columns: COLUMNS, rows: [{ id: 1, model_name: 'draft' }], hasMore: false,
  },
  {
    index: 2, line: 10, title: '', durationMs: 743,
    sql: 'SELECT id, model_name FROM suiteng_iot.iot_thing_model WHERE id = 1',
    columns: COLUMNS, rows: [{ id: 1, model_name: 'formal' }], hasMore: false,
  },
]
const SCRIPT = [
  '-- A. 最可疑：正式设备模型的状态（同步时会连正式记录一起校验）',
  RESULTS[0].sql + ';',
  '',
  '-- B. 物模型草稿建出来没有（枪式摄像头走的是另一条同步链路）',
  RESULTS[1].sql + ';',
  '',
  '-- C. 正式物模型状态',
  RESULTS[2].sql + ';',
].join('\n')

let app: App | undefined

beforeAll(() => {
  // jsdom has no media queries and no ResizeObserver; Element Plus wants both.
  vi.stubGlobal('matchMedia', (query: string) => ({
    matches: false, media: query, onchange: null,
    addListener: vi.fn(), removeListener: vi.fn(),
    addEventListener: vi.fn(), removeEventListener: vi.fn(), dispatchEvent: vi.fn(),
  }))
  vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} })
  mocks.GetDatabases.mockResolvedValue(['suiteng_iot'])
  mocks.GetTables.mockResolvedValue([])
})

afterEach(() => {
  app?.unmount()
  app = undefined
  selected.text = ''
  for (const fn of Object.values(mocks)) fn.mockClear()
})

async function settle() {
  await new Promise(resolve => setTimeout(resolve, 0))
  await nextTick()
}

async function mount() {
  const root = document.createElement('div')
  document.body.appendChild(root)
  app = createApp(DBQueryEditor, { sessionId: 's1', dbName: 'suiteng_iot', dbType: 'mysql' })
  app.use(ElementPlus)
  const vm = app.mount(root)
  await settle()
  // The console exposes nothing itself: reach its script-setup bindings
  // through the internal instance (populated in the dev build vitest runs).
  const state = () => (vm.$ as any).setupState
  return {
    root,
    run: async () => { await state().onExecute(); await settle() },
    sort: async (column: string) => { await state().onSortColumn(column); await settle() },
  }
}

const tabTitles = (root: HTMLElement) => [...root.querySelectorAll('.result-tab')].map(b => b.textContent?.trim())
const activeTab = (root: HTMLElement) => root.querySelector('.result-tab.active')?.textContent?.trim()
const gridRows = (root: HTMLElement) => [...root.querySelectorAll('.grid-stub .row')].map(r => r.textContent)
const gridSort = (root: HTMLElement) => root.querySelector('.grid-stub')?.getAttribute('data-sort')

async function runScript() {
  mocks.ExecuteSQLScript.mockResolvedValue({ executed: 3, failedLine: 0, error: '', affectedTotal: 0, results: RESULTS })
  const console_ = await mount()
  selected.text = SCRIPT
  await console_.run()
  return console_
}

describe('DBQueryEditor result tabs', () => {
  it('opens one tab per query statement, titled by comment / FROM table / ordinal', async () => {
    const { root } = await runScript()
    expect(mocks.ExecuteSQLScript).toHaveBeenCalledWith('s1', 'suiteng_iot', SCRIPT)
    // The run summary stays; the tabs sit under it.
    expect(root.textContent).toContain('db.scriptExecuted')
    // The third result has no title from the backend (no comment, and the
    // test payload leaves it empty), so it gets the ordinal fallback.
    expect(tabTitles(root)).toEqual(['A. 最可疑：正式设备模型的状态', 'B. 物模型草稿建出来没有', '结果 3'])
    expect(activeTab(root)).toBe('A. 最可疑：正式设备模型的状态')
    expect(gridRows(root)).toEqual(['1|枪式摄像头', '2|球机'])
  })

  it('switching tabs swaps the rows and each tab keeps its own sort', async () => {
    const { root, sort } = await runScript()

    root.querySelectorAll('.result-tab')[1].dispatchEvent(new Event('click'))
    await nextTick()
    expect(activeTab(root)).toBe('B. 物模型草稿建出来没有')
    expect(gridRows(root)).toEqual(['1|draft'])

    // A header click on tab B re-runs B's own statement with the ORDER BY.
    mocks.ExecuteQuerySorted.mockResolvedValue({ columns: COLUMNS, rows: [{ id: 1, model_name: 'draft sorted' }] })
    await sort('id')
    expect(mocks.ExecuteQuerySorted).toHaveBeenCalledWith('s1', 'suiteng_iot', RESULTS[1].sql, 'id', false)
    expect(gridRows(root)).toEqual(['1|draft sorted'])
    expect(gridSort(root)).toBe('id:false')

    // Tab A is untouched; back on B the sorted rows and the indicator remain.
    root.querySelectorAll('.result-tab')[0].dispatchEvent(new Event('click'))
    await nextTick()
    expect(gridRows(root)).toEqual(['1|枪式摄像头', '2|球机'])
    expect(gridSort(root)).toBe(':false')

    root.querySelectorAll('.result-tab')[1].dispatchEvent(new Event('click'))
    await nextTick()
    expect(gridRows(root)).toEqual(['1|draft sorted'])
    expect(gridSort(root)).toBe('id:false')
  })

  it('a new run replaces the tabs', async () => {
    const { root, run } = await runScript()
    expect(tabTitles(root)).toHaveLength(3)

    selected.text = 'SELECT 9 AS n'
    mocks.ExecuteQuery.mockResolvedValue({ columns: [{ name: 'n', type: '' }], rows: [{ n: 9 }] })
    await run()
    expect(tabTitles(root)).toEqual([])
    expect(root.querySelector('.result-tabs')).toBeNull()
    expect(gridRows(root)).toEqual(['9'])
  })
})

describe('DBQueryEditor single statement', () => {
  it('a comment above a SELECT still runs as a query', async () => {
    mocks.ExecuteQuery.mockResolvedValue({ columns: [{ name: 'n', type: '' }], rows: [{ n: 1 }] })
    const { root, run } = await mount()
    selected.text = '-- A. note; with a semicolon\nSELECT 1 AS n'
    await run()
    expect(mocks.ExecuteQuery).toHaveBeenCalledWith('s1', 'suiteng_iot', '-- A. note; with a semicolon\nSELECT 1 AS n')
    expect(mocks.ExecuteStatement).not.toHaveBeenCalled()
    expect(mocks.ExecuteSQLScript).not.toHaveBeenCalled()
    expect(tabTitles(root)).toEqual([])
    expect(gridRows(root)).toEqual(['1'])
  })
})
