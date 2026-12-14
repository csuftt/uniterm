// @vitest-environment jsdom
// Mount the real tenant tab with its configuration sub-tab stubbed and drive
// it: the namespaces list at once from the resource tree and take their
// stats when they land, a row opens the namespace tab (by its name or Edit),
// and an empty namespace is deleted in place after a confirmation.
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, h, nextTick, ref } from 'vue'
import type { Ref } from 'vue'
import ElementPlus from 'element-plus'
import PulsarTenantTab from './PulsarTenantTab.vue'
import { fmtBytes, fmtBytesRate, fmtRate } from '../utils/mqFormat'

const { mocks, confirm } = vi.hoisted(() => {
  const mocks: Record<string, ReturnType<typeof vi.fn>> = {}
  for (const name of ['PulsarGetTenantNamespaces', 'PulsarDeleteNamespace']) mocks[name] = vi.fn()
  return { mocks, confirm: vi.fn() }
})

vi.mock('../../bindings/github.com/ys-ll/uniterm/app', () => ({ ...mocks }))
vi.mock('element-plus', async (importOriginal) => {
  const actual = await importOriginal<typeof import('element-plus')>()
  return { ...actual, ElMessageBox: { confirm } }
})
vi.mock('../i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('../services/message', () => ({ msg: { error: vi.fn(), warning: vi.fn(), success: vi.fn(), info: vi.fn() } }))
vi.mock('./PulsarTenantConfig.vue', async () => {
  const { h } = await import('vue')
  return {
    default: {
      props: { sessionId: String, tenant: String },
      emits: ['deleted'],
      render(this: any) {
        return h('div', { class: 'config-stub', 'data-tenant': this.tenant, onClick: () => this.$emit('deleted') })
      },
    },
  }
})

const NAMESPACES = [
  { ns: 'sit', topicCount: 3 },
  { ns: 'prd', topicCount: 1 },
  { ns: 'empty', topicCount: 0 },
]
const STATS = [
  { namespace: 'sit', topics: 3, msgRateIn: 1.5, msgRateOut: 2, msgThroughputIn: 10, msgThroughputOut: 20, storageSize: 2048 },
  { namespace: 'prd', topics: 1, msgRateIn: 0, msgRateOut: 0, msgThroughputIn: 0, msgThroughputOut: 0, storageSize: 0, statsError: 'stats unavailable' },
]

// jsdom has neither; Element Plus needs both.
beforeAll(() => {
  ;(globalThis as any).ResizeObserver = class { observe() {} unobserve() {} disconnect() {} }
  ;(globalThis as any).matchMedia = () => ({ matches: false, addEventListener() {}, removeEventListener() {} })
})

let app: ReturnType<typeof createApp> | null = null
let root: HTMLElement
let sessionSeq = 0
let opened: string[] = []
let deletedNs: string[] = []
let tenantDeleted = 0
type TreeNamespace = { ns: string; topicCount: number }
let namespacesRef: Ref<TreeNamespace[]>

function mount() {
  opened = []
  deletedNs = []
  tenantDeleted = 0
  root = document.createElement('div')
  document.body.appendChild(root)
  const sessionId = ref('')
  namespacesRef = ref<TreeNamespace[]>(NAMESPACES.map((n) => ({ ...n })))
  app = createApp({
    render: () =>
      h(PulsarTenantTab, {
        sessionId: sessionId.value,
        tenant: 'iot-core',
        namespaces: namespacesRef.value,
        onOpenNamespace: (ns: string) => {
          opened.push(ns)
        },
        onNamespaceDeleted: (ns: string) => {
          deletedNs.push(ns)
        },
        onDeleted: () => {
          tenantDeleted++
        },
      }),
  })
  app.use(ElementPlus)
  app.mount(root)
  const sid = `tenant-${++sessionSeq}`
  sessionId.value = sid
  return sid
}

beforeEach(() => {
  for (const m of Object.values(mocks)) m.mockReset()
  confirm.mockReset()
  confirm.mockResolvedValue('confirm')
  mocks.PulsarGetTenantNamespaces.mockResolvedValue(STATS)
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
const rows = () => [...root.querySelectorAll('.el-table__body tr.el-table__row')] as HTMLElement[]
const cells = (row: Element) => [...row.querySelectorAll('td')].map((td) => text(td))
const rowOf = (ns: string) => rows().find((r) => cells(r)[0] === ns)!
const rowButton = (ns: string, label: string) => [...rowOf(ns).querySelectorAll('button')].find((b) => text(b) === label)!

describe('PulsarTenantTab', () => {
  it('lists the namespaces from the tree and fills in their stats', async () => {
    const sid = mount()
    await flush()
    expect(mocks.PulsarGetTenantNamespaces).toHaveBeenCalledWith(sid, 'iot-core')
    expect(rows()).toHaveLength(3)
    // name, topics, in/out rate, in/out throughput, storage
    expect(cells(rowOf('sit')).slice(0, 7)).toEqual([
      'sit', '3', fmtRate(1.5), fmtRate(2), fmtBytesRate(10), fmtBytesRate(20), fmtBytes(2048),
    ])
    // A namespace whose stats could not be read, and one the broker did not
    // report, show a marker instead of zeros.
    expect(cells(rowOf('prd')).slice(2, 7)).toEqual(['—', '—', '—', '—', '—'])
    expect(cells(rowOf('empty')).slice(2, 7)).toEqual(['—', '—', '—', '—', '—'])
  })

  it('filters the rows by keyword', async () => {
    mount()
    await flush()
    const input = root.querySelector('.ptn-search input') as HTMLInputElement
    input.value = 'pr'
    input.dispatchEvent(new Event('input', { bubbles: true }))
    await flush()
    expect(rows()).toHaveLength(1)
    expect(cells(rowOf('prd'))[0]).toBe('prd')
  })

  it('opens the namespace tab from the name and from Edit', async () => {
    mount()
    await flush()
    click(rowOf('sit').querySelector('a.ptn-link')!)
    click(rowButton('prd', 'common.edit'))
    expect(opened).toEqual(['sit', 'prd'])
  })

  it('deletes an empty namespace in place after a confirmation', async () => {
    const sid = mount()
    await flush()
    click(rowButton('empty', 'common.delete'))
    await flush()
    expect(confirm).toHaveBeenCalledTimes(1)
    expect(mocks.PulsarDeleteNamespace).toHaveBeenCalledWith(sid, 'iot-core', 'empty')
    expect(deletedNs).toEqual(['empty'])

    confirm.mockRejectedValueOnce('cancel')
    click(rowButton('sit', 'common.delete'))
    await flush()
    expect(mocks.PulsarDeleteNamespace).toHaveBeenCalledTimes(1)
    expect(deletedNs).toEqual(['empty'])
  })

  it('follows the tree when a namespace disappears', async () => {
    mount()
    await flush()
    // The host reloads its tree after the deletion and hands over the new list.
    namespacesRef.value = namespacesRef.value.filter((n) => n.ns !== 'empty')
    await flush()
    expect(rows().map((r) => cells(r)[0])).toEqual(['sit', 'prd'])
  })

  it('switches to the configuration sub-tab and forwards a deleted tenant', async () => {
    mount()
    await flush()
    expect(root.querySelector('.config-stub')).toBeNull()
    const radio = [...root.querySelectorAll('.el-radio-button')].find((el) => text(el) === 'pulsar.tabConfig')!
    click(radio.querySelector('input')!)
    await flush()
    const stub = root.querySelector('.config-stub')!
    expect(stub.getAttribute('data-tenant')).toBe('iot-core')
    // The configuration deletes the tenant; the host hears it through the tab.
    click(stub)
    expect(tenantDeleted).toBe(1)
  })
})
