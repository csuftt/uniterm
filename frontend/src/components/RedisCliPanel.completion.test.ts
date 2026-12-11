// @vitest-environment jsdom
// Mount the real console and drive its completion: what the popup lists for
// what was typed, and what Tab / Enter do with it.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, nextTick } from 'vue'
import RedisCliPanel from './RedisCliPanel.vue'

const { catalog, execute } = vi.hoisted(() => ({ catalog: vi.fn(), execute: vi.fn() }))
vi.mock('../../bindings/github.com/ys-ll/uniterm/app', () => ({
  RedisCommandCatalog: catalog,
  RedisExecute: execute,
  RedisCommandLog: vi.fn(),
  ReadFileBase64: vi.fn(),
  OpenFileDialog: vi.fn(),
}))
vi.mock('element-plus', () => ({ ElMessageBox: { confirm: vi.fn() } }))
vi.mock('../i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('../services/message', () => ({ msg: { error: vi.fn(), warning: vi.fn(), success: vi.fn() } }))
vi.mock('./RedisLivePanel.vue', () => ({ default: { render: () => null } }))

// The binding returns { name: command with subcommand, args, kind }.
const USAGE = [
  { name: 'GEOADD', args: 'key longitude latitude member', kind: 'write' },
  { name: 'GETBIT', args: 'key offset', kind: 'read' },
  { name: 'GET', args: 'key', kind: 'read' },
  { name: 'CONFIG GET', args: 'parameter', kind: 'admin' },
  { name: 'CONFIG SET', args: 'parameter value', kind: 'admin' },
  { name: 'DBSIZE', args: '', kind: 'read' },
]

let app: ReturnType<typeof createApp> | null = null
let root: HTMLElement
let input: HTMLInputElement
let sessionSeq = 0 // console state outlives a component: one session per test

beforeEach(async () => {
  catalog.mockReset().mockResolvedValue(USAGE)
  execute.mockReset().mockResolvedValue({ type: 'string', value: 'v' })
  root = document.createElement('div')
  document.body.appendChild(root)
  app = createApp(RedisCliPanel, { sessionId: `completion-${++sessionSeq}` })
  app.mount(root)
  await nextTick()
  await nextTick()
  input = root.querySelector('input.cli-input')!
})

afterEach(() => {
  app?.unmount()
  app = null
  root.remove()
})

async function type(text: string) {
  input.value = text
  input.dispatchEvent(new Event('input'))
  await nextTick()
}

function key(k: string) {
  input.dispatchEvent(new KeyboardEvent('keydown', { key: k, bubbles: true, cancelable: true }))
}

// The popup's rows as plain text; [] while it is closed.
function rows(): string[] {
  return [...root.querySelectorAll('.cli-completion')].map(r => (r.textContent ?? '').replace(/\s+/g, ' ').trim())
}
function activeRow(): string {
  return (root.querySelector('.cli-completion.active')?.textContent ?? '').replace(/\s+/g, ' ').trim()
}

describe('RedisCliPanel completion', () => {
  it('stays closed while the input is empty', async () => {
    await type('')
    expect(rows()).toEqual([])
  })

  it('lists a full usage line per command, shortest command first', async () => {
    await type('ge')
    expect(rows()).toEqual(['GET key', 'GEOADD key longitude latitude member', 'GETBIT key offset'])
    expect(activeRow()).toBe('GET key')
    // The part already typed is emphasised inside the command word.
    const typed = root.querySelector('.cli-completion .typed')?.textContent
    expect(typed).toBe('GE')
  })

  it('keeps the usage of the finished command and drops its neighbours', async () => {
    await type('get ')
    expect(rows()).toEqual(['GET key'])
    await type('DBSIZE ')
    expect(rows()).toEqual(['DBSIZE'])
  })

  it('narrows a subcommand by its first letters', async () => {
    await type('CONFIG ')
    expect(rows()).toEqual(['CONFIG GET parameter', 'CONFIG SET parameter value'])
    await type('config s')
    expect(rows()).toEqual(['CONFIG SET parameter value'])
    await type('CONFIG SET maxmemory')
    expect(rows()).toEqual([])
  })

  it('fills in the command words on Tab and lets Enter run what was typed', async () => {
    await type('ge')
    key('ArrowDown')
    await nextTick()
    expect(activeRow()).toBe('GEOADD key longitude latitude member')
    key('Tab')
    await nextTick()
    expect(input.value).toBe('GEOADD ')

    await type('GET mykey')
    key('Enter')
    await nextTick()
    expect(execute).toHaveBeenLastCalledWith(expect.any(String), ['GET', 'mykey'])
  })

  it('offers matching history entries and fills the whole line on Tab', async () => {
    await type('GET user:1')
    key('Enter')
    await nextTick()
    await nextTick()
    expect(execute).toHaveBeenCalledTimes(1)

    // "get user" is a prefix of the earlier line, not an argument of GET.
    await type('get user')
    expect(rows()).toEqual(['› GET user:1'])
    expect(root.querySelector('.cli-completion.history')).not.toBeNull()
    key('Tab')
    await nextTick()
    expect(input.value).toBe('GET user:1')
  })

  it('closes on Escape until the input changes', async () => {
    await type('ge')
    expect(rows().length).toBe(3)
    key('Escape')
    await nextTick()
    expect(rows()).toEqual([])
    await type('get')
    expect(rows()).toEqual(['GET key', 'GETBIT key offset'])
  })
})
