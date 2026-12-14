// @vitest-environment jsdom
// Mount the real partition panel together with the real subscription-ops
// component and drive them: the partition's placement / producers /
// subscriptions render, the switcher reloads, a subscription row expands to
// its consumers, and a backlog operation from the row's context menu is sent
// against the partition-level topic.
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, h, nextTick, ref } from 'vue'
import type { Ref } from 'vue'
import ElementPlus from 'element-plus'
import PulsarPartitionPanel from './PulsarPartitionPanel.vue'

const { mocks, confirm, prompt } = vi.hoisted(() => {
  const mocks: Record<string, ReturnType<typeof vi.fn>> = {}
  for (const name of [
    'PulsarGetPartitionDetail', 'PulsarTopicUnload', 'PulsarSubscriptionClearBacklog',
    'PulsarSubscriptionSkip', 'PulsarSubscriptionExpire', 'PulsarSubscriptionUnsubscribe',
    'PulsarSubscriptionResetCursorByTime', 'PulsarSubscriptionResetCursorByPosition',
    'PulsarSubscriptionPeek', 'PulsarSubscriptionCreate',
  ]) {
    mocks[name] = vi.fn()
  }
  return { mocks, confirm: vi.fn(), prompt: vi.fn() }
})

vi.mock('../../bindings/github.com/ys-ll/uniterm/app', () => ({ ...mocks }))
vi.mock('element-plus', async (importOriginal) => {
  const actual = await importOriginal<typeof import('element-plus')>()
  return { ...actual, ElMessageBox: { confirm, prompt } }
})
vi.mock('../i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('../services/message', () => ({ msg: { error: vi.fn(), warning: vi.fn(), success: vi.fn(), info: vi.fn() } }))

const DETAIL = {
  topic: 't',
  tenant: 'iot-core',
  namespace: 'sit',
  partition: 1,
  name: 't-partition-1',
  domain: 'persistent',
  partitioned: true,
  partitions: 3,
  bundle: '0x40000000_0x80000000',
  brokerUrl: 'pulsar://b:6650',
  httpUrl: 'http://b:8080',
  msgRateIn: 1.5,
  msgRateOut: 2,
  msgThroughputIn: 10,
  msgThroughputOut: 20,
  storageSize: 1024,
  producers: [{ producerName: 'p0', avgMsgSize: 7, address: '/10.0.0.1:1', connectedSince: '', msgRateIn: 1.5, msgThroughputIn: 10 }],
  subscriptions: [
    {
      name: 'sub',
      type: 'Key_Shared',
      msgBacklog: 5,
      msgRateOut: 2,
      msgRateExpired: 0,
      msgThroughputOut: 20,
      unackedMessages: 1,
      consumers: [{ consumerName: 'c1', address: '/10.0.0.9:9', connectedSince: '', msgRateOut: 2, messageAckRate: 1, msgThroughputOut: 20, avgMsgSize: 7, unackedMessages: 1 }],
    },
  ],
}

// jsdom has neither; Element Plus needs both.
beforeAll(() => {
  ;(globalThis as any).ResizeObserver = class { observe() {} unobserve() {} disconnect() {} }
  ;(globalThis as any).matchMedia = () => ({ matches: false, addEventListener() {}, removeEventListener() {} })
})

let app: ReturnType<typeof createApp> | null = null
let root: HTMLElement
let sessionSeq = 0

function mount(partition: Ref<number>, focusSubscription?: string) {
  root = document.createElement('div')
  document.body.appendChild(root)
  const sessionId = ref('')
  app = createApp({
    render: () =>
      h(PulsarPartitionPanel, {
        sessionId: sessionId.value,
        tenant: 'iot-core',
        namespace: 'sit',
        topic: 't',
        persistent: true,
        partitioned: true,
        partitions: 3,
        partition: partition.value,
        switchable: true,
        focusSubscription,
        onSwitch: (n: number) => {
          partition.value = n
        },
      }),
  })
  app.use(ElementPlus)
  app.mount(root)
  // The tab mounts before its session exists; the id arrives once connected.
  const sid = `part-${++sessionSeq}`
  sessionId.value = sid
  return sid
}

beforeEach(() => {
  for (const m of Object.values(mocks)) m.mockReset()
  confirm.mockReset()
  prompt.mockReset()
  confirm.mockResolvedValue('confirm')
  mocks.PulsarGetPartitionDetail.mockResolvedValue(DETAIL)
  mocks.PulsarSubscriptionClearBacklog.mockResolvedValue(undefined)
  mocks.PulsarSubscriptionSkip.mockResolvedValue(undefined)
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
// The subscriptions table sits in the growing section; its own rows are the
// ones that carry the subscription name in their first cell.
const subRow = () =>
  [...root.querySelectorAll('.pp-grow tr.el-table__row')].find(r => r.querySelector('td') && r.querySelectorAll('td')[1]?.textContent?.trim() === 'sub') as HTMLElement | undefined
const rightClick = (el: Element) =>
  el.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: 10, clientY: 10 }))
const click = (el: Element) => el.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true }))
const menuItem = (label: string) => [...document.querySelectorAll('.pulsar-ops-menu .ops-item')].find(el => text(el) === label)!

describe('PulsarPartitionPanel', () => {
  it('loads its partition and shows placement, producers and subscriptions', async () => {
    const sid = mount(ref(1))
    await flush()
    expect(mocks.PulsarGetPartitionDetail).toHaveBeenCalledWith(sid, 'iot-core', 'sit', 't', true, true, 1)
    const panel = text(root.querySelector('.pp-panel'))
    expect(panel).toContain('0x40000000_0x80000000')
    expect(panel).toContain('pulsar://b:6650')
    expect(panel).toContain('p0')
    expect(subRow()).toBeTruthy()
  })

  it('reloads when the switcher moves it to another partition', async () => {
    const partition = ref(1)
    const sid = mount(partition)
    await flush()
    partition.value = 2
    await flush()
    expect(mocks.PulsarGetPartitionDetail).toHaveBeenLastCalledWith(sid, 'iot-core', 'sit', 't', true, true, 2)
  })

  it('expands a subscription row to the consumers attached to it', async () => {
    mount(ref(1), 'sub')
    await flush()
    // A focused subscription starts expanded.
    expect(text(root.querySelector('.pp-consumers'))).toContain('c1')
    expect(text(root.querySelector('.pp-consumers'))).toContain('/10.0.0.9:9')
  })

  it('sends a backlog operation to the partition-level topic and reloads', async () => {
    const sid = mount(ref(1))
    await flush()
    const loadsBefore = mocks.PulsarGetPartitionDetail.mock.calls.length

    rightClick(subRow()!)
    await nextTick()
    const labels = [...document.querySelectorAll('.pulsar-ops-menu .ops-item')].map(text)
    expect(labels).toEqual(['pulsar.ops.inspect', 'pulsar.ops.skip', 'pulsar.ops.expire', 'pulsar.ops.clear', 'pulsar.ops.reset', 'pulsar.ops.unsubscribe'])

    click(menuItem('pulsar.ops.clear'))
    await flush()
    // Destructive: confirmed first, then sent to this partition's own topic.
    expect(confirm).toHaveBeenCalledTimes(1)
    expect(mocks.PulsarSubscriptionClearBacklog).toHaveBeenCalledWith(sid, 'persistent', 'iot-core', 'sit', 't-partition-1', 'sub')
    expect(mocks.PulsarGetPartitionDetail.mock.calls.length).toBe(loadsBefore + 1)
    expect(document.querySelector('.pulsar-ops-menu')).toBeNull()
  })

  it('does nothing when the confirmation is dismissed', async () => {
    mount(ref(1))
    await flush()
    confirm.mockRejectedValueOnce('cancel')
    rightClick(subRow()!)
    await nextTick()
    click(menuItem('pulsar.ops.unsubscribe'))
    await flush()
    expect(mocks.PulsarSubscriptionUnsubscribe).not.toHaveBeenCalled()
  })
})
