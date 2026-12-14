// @vitest-environment jsdom
// Mount the real namespace-bundles panel and drive it: the bundle ranges
// render, and each operation — per bundle or across all of them — is sent
// to the namespace-level endpoint only after its confirmation.
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, h, nextTick, ref } from 'vue'
import ElementPlus from 'element-plus'
import PulsarNamespaceBundles from './PulsarNamespaceBundles.vue'

const { mocks, confirm } = vi.hoisted(() => {
  const mocks: Record<string, ReturnType<typeof vi.fn>> = {}
  for (const name of [
    'PulsarGetNamespaceBundles', 'PulsarNamespaceUnload', 'PulsarNamespaceClearBacklog',
    'PulsarNamespaceBundleSplit', 'PulsarNamespaceBundleUnload', 'PulsarNamespaceBundleClearBacklog',
  ]) {
    mocks[name] = vi.fn()
  }
  return { mocks, confirm: vi.fn() }
})

vi.mock('../../bindings/github.com/ys-ll/uniterm/app', () => ({ ...mocks }))
vi.mock('element-plus', async (importOriginal) => {
  const actual = await importOriginal<typeof import('element-plus')>()
  return { ...actual, ElMessageBox: { confirm } }
})
vi.mock('../i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('../services/message', () => ({ msg: { error: vi.fn(), warning: vi.fn(), success: vi.fn(), info: vi.fn() } }))

const BUNDLES = ['0x00000000_0x40000000', '0x40000000_0x80000000']

// jsdom has neither; Element Plus needs both.
beforeAll(() => {
  ;(globalThis as any).ResizeObserver = class { observe() {} unobserve() {} disconnect() {} }
  ;(globalThis as any).matchMedia = () => ({ matches: false, addEventListener() {}, removeEventListener() {} })
})

let app: ReturnType<typeof createApp> | null = null
let root: HTMLElement
let sessionSeq = 0

beforeEach(() => {
  for (const m of Object.values(mocks)) m.mockReset()
  confirm.mockReset()
  confirm.mockResolvedValue('confirm')
  mocks.PulsarGetNamespaceBundles.mockResolvedValue(BUNDLES)
  mocks.PulsarNamespaceUnload.mockResolvedValue(undefined)
  mocks.PulsarNamespaceClearBacklog.mockResolvedValue(undefined)
  mocks.PulsarNamespaceBundleSplit.mockResolvedValue(undefined)
  mocks.PulsarNamespaceBundleUnload.mockResolvedValue(undefined)
  mocks.PulsarNamespaceBundleClearBacklog.mockResolvedValue(undefined)

  root = document.createElement('div')
  document.body.appendChild(root)
  // The tab mounts before its session exists; the id arrives once connected.
  const sessionId = ref('')
  app = createApp({
    render: () =>
      h(PulsarNamespaceBundles, {
        sessionId: sessionId.value,
        tenant: 'iot-core',
        namespace: 'sit',
      }),
  })
  app.use(ElementPlus)
  app.mount(root)
  sessionId.value = `bundles-${++sessionSeq}`
})

afterEach(() => {
  app?.unmount()
  app = null
  root.remove()
  document.querySelectorAll('.el-overlay, .el-popper').forEach(el => el.remove())
})

async function flush() {
  for (let i = 0; i < 8; i++) {
    await Promise.resolve()
    await nextTick()
  }
}

const text = (el: Element | null | undefined) => (el?.textContent ?? '').trim()
const click = (el: Element) => el.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true }))
const button = (label: string, scope: ParentNode = root) =>
  [...scope.querySelectorAll('button')].find(el => text(el) === label)!
const rows = () => [...root.querySelectorAll('.el-table__body tr.el-table__row')] as HTMLElement[]

describe('PulsarNamespaceBundles', () => {
  it('lists the bundles of the namespace', async () => {
    await flush()
    expect(mocks.PulsarGetNamespaceBundles).toHaveBeenCalledWith(`bundles-${sessionSeq}`, 'iot-core', 'sit')
    expect(rows()).toHaveLength(2)
    expect(text(rows()[0])).toContain('0x00000000_0x40000000')
    expect(text(rows()[1])).toContain('0x40000000_0x80000000')
  })

  it('unloads and clears everything only after a confirmation', async () => {
    await flush()
    click(button('pulsar.bundle.unloadAll'))
    await flush()
    expect(confirm).toHaveBeenCalledTimes(1)
    expect(mocks.PulsarNamespaceUnload).toHaveBeenCalledWith(`bundles-${sessionSeq}`, 'iot-core', 'sit')

    click(button('pulsar.bundle.clearAll'))
    await flush()
    expect(mocks.PulsarNamespaceClearBacklog).toHaveBeenCalledWith(`bundles-${sessionSeq}`, 'iot-core', 'sit')

    confirm.mockRejectedValueOnce('cancel')
    click(button('pulsar.bundle.unloadAll'))
    await flush()
    expect(mocks.PulsarNamespaceUnload).toHaveBeenCalledTimes(1)
  })

  it('splits one bundle, then reloads the list', async () => {
    await flush()
    const loadsBefore = mocks.PulsarGetNamespaceBundles.mock.calls.length
    click(button('pulsar.bundle.split', rows()[1]))
    await flush()
    expect(mocks.PulsarNamespaceBundleSplit).toHaveBeenCalledWith(`bundles-${sessionSeq}`, 'iot-core', 'sit', '0x40000000_0x80000000')
    // A split changes the bundle layout.
    expect(mocks.PulsarGetNamespaceBundles.mock.calls.length).toBe(loadsBefore + 1)
  })

  it('unloads and clears the backlog of a single bundle', async () => {
    await flush()
    click(button('pulsar.bundle.unload', rows()[0]))
    await flush()
    expect(mocks.PulsarNamespaceBundleUnload).toHaveBeenCalledWith(`bundles-${sessionSeq}`, 'iot-core', 'sit', '0x00000000_0x40000000')
    expect(mocks.PulsarNamespaceUnload).not.toHaveBeenCalled()

    click(button('pulsar.bundle.clear', rows()[0]))
    await flush()
    expect(mocks.PulsarNamespaceBundleClearBacklog).toHaveBeenCalledWith(`bundles-${sessionSeq}`, 'iot-core', 'sit', '0x00000000_0x40000000')
    expect(mocks.PulsarNamespaceClearBacklog).not.toHaveBeenCalled()
  })
})
