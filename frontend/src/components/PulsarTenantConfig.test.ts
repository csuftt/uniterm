// @vitest-environment jsdom
// Mount the real tenant configuration and drive it: the saved roles and
// clusters render, each change resends the whole configuration, and the
// tenant is deleted only after a confirmation.
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, h, nextTick, ref } from 'vue'
import ElementPlus from 'element-plus'
import PulsarTenantConfig from './PulsarTenantConfig.vue'

const { mocks, confirm } = vi.hoisted(() => {
  const mocks: Record<string, ReturnType<typeof vi.fn>> = {}
  for (const name of ['PulsarGetTenantInfo', 'PulsarListClusters', 'PulsarUpdateTenant', 'PulsarDeleteTenant']) mocks[name] = vi.fn()
  return { mocks, confirm: vi.fn() }
})

vi.mock('../../bindings/github.com/ys-ll/uniterm/app', () => ({ ...mocks }))
vi.mock('element-plus', async (importOriginal) => {
  const actual = await importOriginal<typeof import('element-plus')>()
  return { ...actual, ElMessageBox: { confirm } }
})
vi.mock('../i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('../services/message', () => ({ msg: { error: vi.fn(), warning: vi.fn(), success: vi.fn(), info: vi.fn() } }))

const INFO = { adminRoles: ['admin', 'ops'], allowedClusters: ['pulsar-cluster'] }

// jsdom has neither; Element Plus needs both.
beforeAll(() => {
  ;(globalThis as any).ResizeObserver = class { observe() {} unobserve() {} disconnect() {} }
  ;(globalThis as any).matchMedia = () => ({ matches: false, addEventListener() {}, removeEventListener() {} })
})

let app: ReturnType<typeof createApp> | null = null
let root: HTMLElement
let sessionSeq = 0
let vm: any
let deleted = 0

function mount() {
  deleted = 0
  root = document.createElement('div')
  document.body.appendChild(root)
  // The tab mounts before its session exists; the id arrives once connected.
  const sessionId = ref('')
  app = createApp({
    render: () =>
      h(PulsarTenantConfig, {
        sessionId: sessionId.value,
        tenant: 'iot-core',
        onDeleted: () => {
          deleted++
        },
      }),
  })
  app.use(ElementPlus)
  vm = app.mount(root)
  const sid = `config-${++sessionSeq}`
  sessionId.value = sid
  return sid
}

beforeEach(() => {
  for (const m of Object.values(mocks)) m.mockReset()
  confirm.mockReset()
  confirm.mockResolvedValue('confirm')
  mocks.PulsarGetTenantInfo.mockResolvedValue({ ...INFO })
  mocks.PulsarListClusters.mockResolvedValue(['pulsar-cluster', 'dr'])
  mocks.PulsarUpdateTenant.mockResolvedValue(undefined)
  mocks.PulsarDeleteTenant.mockResolvedValue(undefined)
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
const tags = () => [...root.querySelectorAll('.ptc-tags .el-tag')] as HTMLElement[]

describe('PulsarTenantConfig', () => {
  it('shows the saved roles and the clusters to choose from', async () => {
    const sid = mount()
    await flush()
    expect(mocks.PulsarGetTenantInfo).toHaveBeenCalledWith(sid, 'iot-core')
    expect(mocks.PulsarListClusters).toHaveBeenCalledWith(sid)
    expect(tags().map((tag) => text(tag.querySelector('.el-tag__content')))).toEqual(['admin', 'ops'])
  })

  it('removes a role and resends the whole configuration', async () => {
    const sid = mount()
    await flush()
    click(tags()[1].querySelector('.el-tag__close')!)
    await flush()
    expect(mocks.PulsarUpdateTenant).toHaveBeenCalledWith(sid, 'iot-core', ['admin'], ['pulsar-cluster'])
    expect(tags().map((tag) => text(tag.querySelector('.el-tag__content')))).toEqual(['admin'])
  })

  it('adds a role from the inline input', async () => {
    const sid = mount()
    await flush()
    click(button('pulsar.tenant.newRole'))
    await flush()
    const input = root.querySelector('.ptc-role-input input') as HTMLInputElement
    input.value = 'dev'
    input.dispatchEvent(new Event('input', { bubbles: true }))
    await flush()
    input.dispatchEvent(new KeyboardEvent('keyup', { key: 'Enter', bubbles: true }))
    await flush()
    expect(mocks.PulsarUpdateTenant).toHaveBeenCalledWith(sid, 'iot-core', ['admin', 'ops', 'dev'], ['pulsar-cluster'])
    expect(tags().map((tag) => text(tag.querySelector('.el-tag__content')))).toEqual(['admin', 'ops', 'dev'])
  })

  it('sends a change of allowed clusters with the roles unchanged', async () => {
    const sid = mount()
    await flush()
    ;(vm.$ as any).subTree.component.setupState.saveClusters(['pulsar-cluster', 'dr'])
    await flush()
    expect(mocks.PulsarUpdateTenant).toHaveBeenCalledWith(sid, 'iot-core', ['admin', 'ops'], ['pulsar-cluster', 'dr'])
  })

  it('keeps the saved roles when the broker refuses a change', async () => {
    mount()
    await flush()
    mocks.PulsarUpdateTenant.mockRejectedValueOnce(new Error('Clusters can not be empty'))
    click(tags()[0].querySelector('.el-tag__close')!)
    await flush()
    expect(tags().map((tag) => text(tag.querySelector('.el-tag__content')))).toEqual(['admin', 'ops'])
  })

  it('deletes the tenant only after a confirmation', async () => {
    const sid = mount()
    await flush()
    confirm.mockRejectedValueOnce('cancel')
    click(button('pulsar.tenant.deleteTenant'))
    await flush()
    expect(mocks.PulsarDeleteTenant).not.toHaveBeenCalled()
    expect(deleted).toBe(0)

    click(button('pulsar.tenant.deleteTenant'))
    await flush()
    expect(confirm).toHaveBeenCalledTimes(2)
    expect(mocks.PulsarDeleteTenant).toHaveBeenCalledWith(sid, 'iot-core')
    expect(deleted).toBe(1)
  })
})
