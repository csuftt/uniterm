// @vitest-environment jsdom
// Mount the real namespace-policies form and drive its danger zone: the
// namespace is deleted in place after a confirmation, and the button is
// there even when the policies themselves failed to load.
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, h, nextTick } from 'vue'
import ElementPlus from 'element-plus'
import PulsarNamespacePolicies from './PulsarNamespacePolicies.vue'

const { mocks, confirm } = vi.hoisted(() => {
  const mocks: Record<string, ReturnType<typeof vi.fn>> = {}
  for (const name of ['PulsarGetNamespacePolicies', 'PulsarListClusters', 'PulsarSetNamespacePolicy', 'PulsarDeleteNamespace']) {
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

const POLICIES = {
  retentionTimeMinutes: 0, retentionSizeMb: 0, messageTtlSeconds: 0, backlogQuotaLimitBytes: 0,
  backlogQuotaPolicy: 'producer_exception', deduplication: false, maxProducersPerTopic: 0,
  maxConsumersPerTopic: 0, maxConsumersPerSubscription: 0, dispatchMsgRate: -1, dispatchByteRate: -1,
  dispatchPeriodSeconds: 1, schemaCompatibility: 'FULL', schemaValidationEnforced: false,
  replicationClusters: ['pulsar-cluster'], subscriptionAuthMode: 'None',
}

// jsdom has neither; Element Plus needs both.
beforeAll(() => {
  ;(globalThis as any).ResizeObserver = class { observe() {} unobserve() {} disconnect() {} }
  ;(globalThis as any).matchMedia = () => ({ matches: false, addEventListener() {}, removeEventListener() {} })
})

let app: ReturnType<typeof createApp> | null = null
let root: HTMLElement
let sessionSeq = 0
let deleted = 0

function mount() {
  deleted = 0
  root = document.createElement('div')
  document.body.appendChild(root)
  // The form only mounts inside an opened tab, session in hand — it loads on
  // mount, so the id has to be there up front.
  const sid = `npol-${++sessionSeq}`
  app = createApp({
    render: () =>
      h(PulsarNamespacePolicies, {
        sessionId: sid,
        tenant: 'iot-core',
        namespace: 'sit',
        onDeleted: () => {
          deleted++
        },
      }),
  })
  app.use(ElementPlus)
  app.mount(root)
  return sid
}

beforeEach(() => {
  for (const m of Object.values(mocks)) m.mockReset()
  confirm.mockReset()
  confirm.mockResolvedValue('confirm')
  mocks.PulsarGetNamespacePolicies.mockResolvedValue({ ...POLICIES })
  mocks.PulsarListClusters.mockResolvedValue(['pulsar-cluster'])
  mocks.PulsarDeleteNamespace.mockResolvedValue(undefined)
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
const button = (label: string) => [...root.querySelectorAll('button')].find(el => text(el) === label)!

describe('PulsarNamespacePolicies', () => {
  it('deletes the namespace from its danger zone after a confirmation', async () => {
    const sid = mount()
    await flush()
    confirm.mockRejectedValueOnce('cancel')
    click(button('pulsar.deleteNamespace'))
    await flush()
    expect(mocks.PulsarDeleteNamespace).not.toHaveBeenCalled()
    expect(deleted).toBe(0)

    click(button('pulsar.deleteNamespace'))
    await flush()
    expect(confirm).toHaveBeenCalledTimes(2)
    expect(mocks.PulsarDeleteNamespace).toHaveBeenCalledWith(sid, 'iot-core', 'sit')
    expect(deleted).toBe(1)
  })

  it('keeps the danger zone when the policies could not be loaded', async () => {
    mocks.PulsarGetNamespacePolicies.mockRejectedValue(new Error('boom'))
    const sid = mount()
    await flush()
    expect(text(root.querySelector('.pn-pol-error'))).toContain('boom')
    click(button('pulsar.deleteNamespace'))
    await flush()
    expect(mocks.PulsarDeleteNamespace).toHaveBeenCalledWith(sid, 'iot-core', 'sit')
  })
})
