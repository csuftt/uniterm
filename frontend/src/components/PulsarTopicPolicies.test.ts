// @vitest-environment jsdom
// Mount the real topic-policies panel and drive it: the roles and their
// actions render, picked actions and new roles are sent to the broker, a
// role is revoked after a confirmation, and the topic is deleted with its
// partitioned flag after one.
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, h, nextTick, ref } from 'vue'
import ElementPlus from 'element-plus'
import PulsarTopicPolicies from './PulsarTopicPolicies.vue'

const { mocks, confirm, messages } = vi.hoisted(() => {
  const mocks: Record<string, ReturnType<typeof vi.fn>> = {}
  for (const name of ['PulsarGetTopicPermissions', 'PulsarGrantTopicPermission', 'PulsarRevokeTopicPermission', 'PulsarDeleteTopic']) {
    mocks[name] = vi.fn()
  }
  const messages = { error: vi.fn(), warning: vi.fn(), success: vi.fn(), info: vi.fn() }
  return { mocks, confirm: vi.fn(), messages }
})

vi.mock('../../bindings/github.com/ys-ll/uniterm/app', () => ({ ...mocks }))
vi.mock('element-plus', async (importOriginal) => {
  const actual = await importOriginal<typeof import('element-plus')>()
  return { ...actual, ElMessageBox: { confirm } }
})
vi.mock('../i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('../services/message', () => ({ msg: messages }))

const PERMS = { 'iot-reader': ['consume'], 'ns-admin': ['produce', 'consume', 'functions'] }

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

function mount(partitioned = true) {
  deleted = 0
  root = document.createElement('div')
  document.body.appendChild(root)
  // The tab mounts before its session exists; the id arrives once connected.
  const sessionId = ref('')
  app = createApp({
    render: () =>
      h(PulsarTopicPolicies, {
        sessionId: sessionId.value,
        tenant: 'iot-core',
        namespace: 'sit',
        topic: 't',
        persistent: true,
        partitioned,
        partitions: 16,
        onDeleted: () => {
          deleted++
        },
      }),
  })
  app.use(ElementPlus)
  vm = app.mount(root)
  const sid = `tpol-${++sessionSeq}`
  sessionId.value = sid
  return sid
}

beforeEach(() => {
  for (const m of Object.values(mocks)) m.mockReset()
  for (const m of Object.values(messages)) m.mockReset()
  confirm.mockReset()
  confirm.mockResolvedValue('confirm')
  mocks.PulsarGetTopicPermissions.mockResolvedValue({ ...PERMS })
  mocks.PulsarGrantTopicPermission.mockResolvedValue(undefined)
  mocks.PulsarRevokeTopicPermission.mockResolvedValue(undefined)
  mocks.PulsarDeleteTopic.mockResolvedValue(undefined)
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
const rows = () => [...root.querySelectorAll('.ptp-role')] as HTMLElement[]
const rowOf = (role: string) => rows().find((r) => text(r.querySelector('.ptp-role-name')) === role)!
const actionsOf = (role: string) => [...rowOf(role).querySelectorAll('.el-select .el-tag__content')].map(text)
const roleNames = () => rows().map((r) => text(r.querySelector('.ptp-role-name'))).filter(Boolean)
const typeRole = async (value: string) => {
  click(button('pulsar.topic.addRole'))
  await flush()
  const input = root.querySelector('.ptp-new-role input') as HTMLInputElement
  input.value = value
  input.dispatchEvent(new Event('input', { bubbles: true }))
  await flush()
  input.dispatchEvent(new KeyboardEvent('keyup', { key: 'Enter', bubbles: true }))
  await flush()
}

describe('PulsarTopicPolicies', () => {
  it('lists the roles with the actions the broker reports', async () => {
    const sid = mount()
    await flush()
    expect(mocks.PulsarGetTopicPermissions).toHaveBeenCalledWith(sid, 'persistent', 'iot-core', 'sit', 't')
    expect(roleNames()).toEqual(['iot-reader', 'ns-admin'])
    expect(actionsOf('iot-reader')).toEqual(['pulsar.topic.action.consume'])
    expect(actionsOf('ns-admin')).toEqual(['pulsar.topic.action.produce', 'pulsar.topic.action.consume', 'pulsar.topic.action.functions'])
  })

  it('sends the actions picked for a role and shows them once accepted', async () => {
    const sid = mount()
    await flush()
    ;(vm.$ as any).subTree.component.setupState.saveActions('iot-reader', ['consume', 'produce'])
    await flush()
    expect(mocks.PulsarGrantTopicPermission).toHaveBeenCalledWith(sid, 'persistent', 'iot-core', 'sit', 't', 'iot-reader', ['consume', 'produce'])
    expect(actionsOf('iot-reader')).toHaveLength(2)
  })

  it('adds a role with no access, and refuses one already listed', async () => {
    const sid = mount()
    await flush()
    await typeRole('dev')
    expect(mocks.PulsarGrantTopicPermission).toHaveBeenCalledWith(sid, 'persistent', 'iot-core', 'sit', 't', 'dev', [])
    expect(roleNames()).toEqual(['dev', 'iot-reader', 'ns-admin'])

    messages.error.mockClear()
    await typeRole('dev')
    expect(mocks.PulsarGrantTopicPermission).toHaveBeenCalledTimes(1)
    expect(messages.error).toHaveBeenCalledWith('pulsar.topic.roleExists')
  })

  it('revokes a role after a confirmation', async () => {
    const sid = mount()
    await flush()
    confirm.mockRejectedValueOnce('cancel')
    click([...rowOf('iot-reader').querySelectorAll('button')].find((b) => text(b) === 'pulsar.topic.revoke')!)
    await flush()
    expect(mocks.PulsarRevokeTopicPermission).not.toHaveBeenCalled()
    expect(roleNames()).toEqual(['iot-reader', 'ns-admin'])

    click([...rowOf('iot-reader').querySelectorAll('button')].find((b) => text(b) === 'pulsar.topic.revoke')!)
    await flush()
    expect(mocks.PulsarRevokeTopicPermission).toHaveBeenCalledWith(sid, 'persistent', 'iot-core', 'sit', 't', 'iot-reader')
    expect(roleNames()).toEqual(['ns-admin'])
  })

  it('deletes a partitioned topic only after a confirmation', async () => {
    const sid = mount(true)
    await flush()
    confirm.mockRejectedValueOnce('cancel')
    click(button('pulsar.topic.deleteTopic'))
    await flush()
    expect(mocks.PulsarDeleteTopic).not.toHaveBeenCalled()
    expect(deleted).toBe(0)

    click(button('pulsar.topic.deleteTopic'))
    await flush()
    expect(confirm).toHaveBeenCalledTimes(2)
    expect(mocks.PulsarDeleteTopic).toHaveBeenCalledWith(sid, 'persistent', 'iot-core', 'sit', 't', true)
    expect(deleted).toBe(1)
  })

  it('deletes a plain topic without the partitioned flag', async () => {
    const sid = mount(false)
    await flush()
    click(button('pulsar.topic.deleteTopic'))
    await flush()
    expect(mocks.PulsarDeleteTopic).toHaveBeenCalledWith(sid, 'persistent', 'iot-core', 'sit', 't', false)
  })
})
