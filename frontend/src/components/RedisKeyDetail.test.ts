// @vitest-environment jsdom
// Mount the real value editor (one instance per value tab) and drive it:
// loading, edit tracking, save / revert / TTL, collection paging, and the
// guarantees the tab model relies on — independent state per instance, no
// write-back into a tab that was closed while a page was still loading.
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, h, nextTick } from 'vue'
import ElementPlus from 'element-plus'
import RedisKeyDetail from './RedisKeyDetail.vue'
import type { RedisKeyInfo } from '../types/redis'

const { mocks } = vi.hoisted(() => {
  const mocks: Record<string, ReturnType<typeof vi.fn>> = {}
  for (const name of [
    'RedisScanCollection', 'RedisHashSetMany', 'RedisHashFieldTTL', 'RedisHashFieldExpire',
    'RedisApplyListEdits', 'RedisGetKeyInfo', 'RedisGetString', 'RedisSetString', 'RedisHashDel',
    'RedisSetAdd', 'RedisSetRemove', 'RedisZSetAdd', 'RedisZSetRemove', 'RedisSetKeyTTL',
  ]) mocks[name] = vi.fn()
  return { mocks }
})

vi.mock('../../bindings/github.com/ys-ll/uniterm/app', () => ({ ...mocks }))
vi.mock('./RedisStreamEditor.vue', async () => {
  const { h } = await import('vue')
  return { default: { render: () => h('div', { class: 'stream-stub' }, 'stream') } }
})
vi.mock('element-plus', async (importOriginal) => {
  const actual = await importOriginal<typeof import('element-plus')>()
  return { ...actual, ElMessageBox: { confirm: vi.fn().mockResolvedValue('confirm'), prompt: vi.fn().mockResolvedValue({ value: '60' }) } }
})
vi.mock('../i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('../services/message', () => ({ msg: { error: vi.fn(), warning: vi.fn(), success: vi.fn() } }))

// jsdom has neither; Element Plus needs both.
beforeAll(() => {
  ;(globalThis as any).ResizeObserver = class { observe() {} unobserve() {} disconnect() {} }
  ;(globalThis as any).matchMedia = () => ({ matches: false, addEventListener() {}, removeEventListener() {} })
})

const mounted: Array<ReturnType<typeof createApp>> = []
beforeEach(() => {
  for (const m of Object.values(mocks)) m.mockReset()
  mocks.RedisGetKeyInfo.mockResolvedValue({ name: 'k', type: 'string', ttl: 42 })
  mocks.RedisGetString.mockResolvedValue('hello')
})
afterEach(() => {
  mounted.splice(0).forEach(a => a.unmount())
})

// The editor chains two or three requests before it has content.
async function settle() {
  for (let i = 0; i < 4; i++) {
    await new Promise(r => setTimeout(r, 0))
    await nextTick()
  }
}

async function mountKey(keyName: string, fallbackType?: RedisKeyInfo['type'], onDelete?: () => void) {
  const root = document.createElement('div')
  document.body.appendChild(root)
  const app = createApp({
    render: () => h(RedisKeyDetail, { sessionId: 'session', keyName, fallbackType, onDelete }),
  })
  app.use(ElementPlus)
  mounted.push(app)
  app.mount(root)
  await settle()
  return root
}

const text = (el: Element | null | undefined) => (el?.textContent ?? '').trim()
const buttons = (root: HTMLElement) => [...root.querySelectorAll('.value-actions button')]
const buttonNamed = (root: HTMLElement, label: string) => buttons(root).find(b => text(b) === label)
// A button by its label anywhere in the editor (the TTL one sits in the header).
const anyButton = (root: HTMLElement, label: string) =>
  [...root.querySelectorAll('button')].find(b => text(b) === label)
const textareaOf = (root: HTMLElement) => root.querySelector('textarea.el-textarea__inner') as HTMLTextAreaElement

async function setValue(el: HTMLTextAreaElement | HTMLInputElement, value: string) {
  el.value = value
  el.dispatchEvent(new Event('input', { bubbles: true }))
  await nextTick()
}
async function click(el: Element | undefined) {
  if (!el) throw new Error('missing element to click')
  el.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true }))
  await settle()
}

const HASH_PAGE = [
  { member: 'f1', value: 'v1' },
  { member: 'f2', value: 'v2' },
]
function useHashKey() {
  mocks.RedisGetKeyInfo.mockResolvedValue({ name: 'k', type: 'hash', ttl: -1 })
  mocks.RedisScanCollection.mockResolvedValue({ total: 3, nextCursor: 0, done: true, rows: [...HASH_PAGE, { member: 'f3', value: 'v3' }] })
  mocks.RedisScanCollection
    .mockResolvedValueOnce({ total: 3, nextCursor: 7, done: false, rows: HASH_PAGE })
    .mockResolvedValueOnce({ total: 3, nextCursor: 0, done: true, rows: [{ member: 'f3', value: 'v3' }] })
  mocks.RedisHashFieldTTL.mockResolvedValue([-1, 30])
}

describe('RedisKeyDetail', () => {
  it('loads a string, shows 撤销 only once it was edited, and saves the edit', async () => {
    const root = await mountKey('k')
    expect(mocks.RedisGetKeyInfo).toHaveBeenCalledWith('session', 'k')
    expect(mocks.RedisGetString).toHaveBeenCalledWith('session', 'k')

    // key, type, TTL row (the TTL number itself is an input, not text)
    const meta = [...root.querySelectorAll('.meta-row')].map(r => text(r.querySelector('.meta-value')))
    expect(meta).toEqual(['k', 'string', 'redis.setTTLredis.ttlHint'])
    expect((root.querySelector('.ttl-row input') as HTMLInputElement).value).toBe('42')
    expect(textareaOf(root).value).toBe('hello')
    expect(buttonNamed(root, 'redis.revert')).toBeUndefined()

    await setValue(textareaOf(root), 'hello!')
    expect(buttonNamed(root, 'redis.revert')).toBeDefined()

    await click(buttonNamed(root, 'common.save'))
    expect(mocks.RedisSetString).toHaveBeenCalledWith('session', 'k', 'hello!')
    // Saved: the edit is no longer an edit.
    expect(buttonNamed(root, 'redis.revert')).toBeUndefined()
  })

  it('reloads the stored value on 撤销', async () => {
    const root = await mountKey('k')
    await setValue(textareaOf(root), 'changed')
    await click(buttonNamed(root, 'redis.revert'))
    expect(mocks.RedisGetString).toHaveBeenCalledTimes(2)
    expect(textareaOf(root).value).toBe('hello')
    expect(buttonNamed(root, 'redis.revert')).toBeUndefined()
  })

  it('shows a JSON value in the highlighted Json view', async () => {
    mocks.RedisGetString.mockResolvedValue('{"a":1}')
    const root = await mountKey('k')
    const editor = root.querySelector('.code-editor-stack')
    expect(editor).not.toBeNull()
    // Entering the Json view pretty-prints the value in place.
    expect((root.querySelector('textarea.code-input-layer') as HTMLTextAreaElement).value).toBe('{\n  "a": 1\n}')
    expect(editor!.querySelector('.tok-key, .tok-number')).not.toBeNull()
  })

  it('pages a hash, shows its field TTLs and saves only the changed fields', async () => {
    useHashKey()
    const root = await mountKey('k')
    // First page only, then the field TTLs of what was loaded.
    expect(mocks.RedisScanCollection).toHaveBeenNthCalledWith(1, 'session', 'hash', 'k', '*', 0, 200)
    expect(mocks.RedisHashFieldTTL).toHaveBeenCalledWith('session', 'k', ['f1', 'f2'])
    expect([...root.querySelectorAll('.hash-ttl')].map(text)).toEqual(['redis.hashFieldTtlNone', '30s'])
    expect(buttonNamed(root, 'redis.revert')).toBeUndefined()

    // 加载更多 continues from the cursor the page returned.
    await click([...root.querySelectorAll('.col-bar button')].find(b => text(b) === 'redis.colLoadMore'))
    expect(mocks.RedisScanCollection).toHaveBeenNthCalledWith(2, 'session', 'hash', 'k', '*', 7, 200)
    expect(root.querySelectorAll('.el-table__body tr')).toHaveLength(3)

    // field | value textareas per row: the second textarea is f1's value.
    await setValue(root.querySelectorAll('.el-table textarea')[1] as HTMLTextAreaElement, 'v1-changed')
    await click(buttonNamed(root, 'common.save'))
    expect(mocks.RedisHashSetMany).toHaveBeenCalledWith('session', 'k', [['f1', 'v1-changed']])
    // After saving the editor reloads a fresh snapshot.
    expect(mocks.RedisScanCollection).toHaveBeenCalledTimes(3)
  })

  it('writes the TTL from the form', async () => {
    const root = await mountKey('k')
    await click(anyButton(root, 'redis.setTTL'))
    expect(mocks.RedisSetKeyTTL).toHaveBeenCalledWith('session', 'k', 42)
  })

  it('leaves deleting to the owner of the key list', async () => {
    const onDelete = vi.fn()
    const root = await mountKey('k', undefined, onDelete)
    await click(buttonNamed(root, 'common.delete'))
    expect(onDelete).toHaveBeenCalledTimes(1)
    for (const [name, m] of Object.entries(mocks)) {
      if (!['RedisGetKeyInfo', 'RedisGetString'].includes(name)) expect(m).not.toHaveBeenCalled()
    }
  })

  it('falls back to the type the key list reported when the key cannot be read', async () => {
    mocks.RedisGetKeyInfo.mockResolvedValue(null)
    useHashKey()
    mocks.RedisGetKeyInfo.mockResolvedValue(null)
    const root = await mountKey('k', 'hash')
    expect([...root.querySelectorAll('.meta-row')][1].textContent).toContain('hash')
    expect(mocks.RedisScanCollection).toHaveBeenCalledWith('session', 'hash', 'k', '*', 0, 200)
  })

  it('keeps the edits of two tabs apart', async () => {
    const a = await mountKey('a')
    const b = await mountKey('b')
    await setValue(textareaOf(a), 'edited in tab a')
    expect(textareaOf(b).value).toBe('hello')
    expect(buttonNamed(b, 'redis.revert')).toBeUndefined()
    expect(buttonNamed(a, 'redis.revert')).toBeDefined()
  })

  it('does not write a late page into a tab that was closed', async () => {
    useHashKey()
    let release!: (page: unknown) => void
    mocks.RedisScanCollection.mockReset().mockReturnValue(new Promise(resolve => { release = resolve }))
    const root = document.createElement('div')
    document.body.appendChild(root)
    const app = createApp({ render: () => h(RedisKeyDetail, { sessionId: 'session', keyName: 'k' }) })
    app.use(ElementPlus)
    app.mount(root)
    await settle()
    expect(mocks.RedisScanCollection).toHaveBeenCalledTimes(1)

    app.unmount()
    release({ total: 2, nextCursor: 0, done: true, rows: HASH_PAGE })
    await settle()
    // The page's rows would have asked for their field TTLs next.
    expect(mocks.RedisHashFieldTTL).not.toHaveBeenCalled()
    root.remove()
  })
})
