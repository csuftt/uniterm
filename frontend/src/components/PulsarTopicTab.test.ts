// @vitest-environment jsdom
// Mount the real topic tab (partitioned) and drive it: subscriptions start
// collapsed and expand to their per-partition rows, a partition row or the
// partition list leads to the partition tab, a skip issued from a partition
// sub-row targets that partition, and a subscription row's own menu acts on
// the whole topic.
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, h, nextTick, ref } from 'vue'
import ElementPlus from 'element-plus'
import PulsarTopicTab from './PulsarTopicTab.vue'
import type { PulsarOpenPartition } from '../types/mq'

const { mocks, confirm, prompt } = vi.hoisted(() => {
  const mocks: Record<string, ReturnType<typeof vi.fn>> = {}
  for (const name of [
    'PulsarGetTopicDetail', 'PulsarGetPartitionDetail', 'PulsarFetchMessages', 'PulsarProduceMessage',
    'PulsarSubscriptionSkip', 'PulsarSubscriptionClearBacklog', 'PulsarSubscriptionExpire',
    'PulsarSubscriptionUnsubscribe', 'PulsarSubscriptionResetCursorByTime', 'PulsarSubscriptionResetCursorByPosition',
    'PulsarSubscriptionPeek', 'PulsarSubscriptionPeekTopic', 'PulsarSubscriptionCreate', 'PulsarTopicUnload',
    'PulsarGetTopicPermissions', 'PulsarGrantTopicPermission', 'PulsarRevokeTopicPermission', 'PulsarDeleteTopic',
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

const PART = (i: number) => ({
  partition: i,
  name: `t-partition-${i}`,
  type: 'Key_Shared',
  msgBacklog: 2,
  msgRateOut: 1,
  msgRateExpired: 0,
  msgThroughputOut: 6,
})
const DETAIL = {
  topic: 't',
  tenant: 'iot-core',
  namespace: 'sit',
  domain: 'persistent',
  partitioned: true,
  partitions: 3,
  msgRateIn: 3,
  msgRateOut: 3,
  msgThroughputIn: 20,
  msgThroughputOut: 20,
  storageSize: 300,
  subscriptions: [{ ...PART(0), name: 'sub', msgBacklog: 6, consumers: 2, perPartition: [PART(0), PART(1), PART(2)] }],
  partitionList: [0, 1, 2].map((i) => ({ ...PART(i), producers: 1, subscriptions: 1, msgRateIn: 1, msgThroughputIn: 6, storageSize: 100 })),
}

// jsdom has neither; Element Plus needs both.
beforeAll(() => {
  ;(globalThis as any).ResizeObserver = class { observe() {} unobserve() {} disconnect() {} }
  ;(globalThis as any).matchMedia = () => ({ matches: false, addEventListener() {}, removeEventListener() {} })
})

let app: ReturnType<typeof createApp> | null = null
let root: HTMLElement
let vm: any
let sessionSeq = 0
let opened: PulsarOpenPartition[] = []
let deleted = 0

function mount(partitioned = true) {
  opened = []
  deleted = 0
  root = document.createElement('div')
  document.body.appendChild(root)
  const sessionId = ref('')
  app = createApp({
    render: () =>
      h(PulsarTopicTab, {
        sessionId: sessionId.value,
        tenant: 'iot-core',
        namespace: 'sit',
        topic: 't',
        persistent: true,
        partitioned,
        partitions: 3,
        onOpenPartition: (target: PulsarOpenPartition) => {
          opened.push(target)
        },
        onDeleted: () => {
          deleted++
        },
      }),
  })
  app.use(ElementPlus)
  vm = app.mount(root)
  const sid = `topic-${++sessionSeq}`
  sessionId.value = sid
  return sid
}

beforeEach(() => {
  for (const m of Object.values(mocks)) m.mockReset()
  confirm.mockReset()
  prompt.mockReset()
  confirm.mockResolvedValue('confirm')
  mocks.PulsarGetTopicDetail.mockResolvedValue(DETAIL)
  mocks.PulsarGetPartitionDetail.mockResolvedValue(undefined)
  mocks.PulsarSubscriptionSkip.mockResolvedValue(undefined)
  mocks.PulsarGetTopicPermissions.mockResolvedValue({ 'ns-admin': ['produce', 'consume'] })
  mocks.PulsarDeleteTopic.mockResolvedValue(undefined)
})

afterEach(() => {
  app?.unmount()
  app = null
  root.remove()
  document.querySelectorAll('.el-overlay, .el-popper').forEach((el) => el.remove())
})

async function flush() {
  for (let i = 0; i < 8; i++) {
    await Promise.resolve()
    await nextTick()
  }
}

const text = (el: Element | null | undefined) => (el?.textContent ?? '').trim()
const click = (el: Element) => el.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true }))
const rightClick = (el: Element) =>
  el.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: 10, clientY: 10 }))
// Section 0 is the subscriptions table, section 1 the partition list.
const section = (index: number) => root.querySelectorAll('.pt-sections .pt-section')[index] as HTMLElement | undefined
const sectionRows = (index: number) => [...(section(index)?.querySelectorAll('tr.el-table__row') ?? [])] as HTMLElement[]
const subscriptionRow = () => sectionRows(0).find((r) => r.querySelectorAll('td')[1]?.textContent?.trim() === 'sub')
const partRow = (name: string, scope: ParentNode = root) =>
  [...scope.querySelectorAll('tr.el-table__row')].find((r) => r.textContent?.includes(name)) as HTMLElement | undefined
const menuItem = (label: string) => [...document.querySelectorAll('.pulsar-ops-menu .ops-item')].find((el) => text(el) === label)!
const button = (label: string) => [...root.querySelectorAll('button')].find((el) => text(el) === label)!
const radio = (label: string) => [...root.querySelectorAll('.el-radio-button')].find((el) => text(el) === label)!

describe('PulsarTopicTab', () => {
  it('shows the summed rates, the subscriptions and the partition list', async () => {
    const sid = mount()
    await flush()
    expect(mocks.PulsarGetTopicDetail).toHaveBeenCalledWith(sid, 'iot-core', 'sit', 't', true, true)
    expect(subscriptionRow()).toBeTruthy()
    // Producers are one click away on the partition tab, not on this one.
    expect(section(1)?.textContent).toContain('t-partition-2')
    expect(root.querySelectorAll('.pt-section')).toHaveLength(2)
  })

  it('expands a subscription to its partitions and leads to the partition tab', async () => {
    mount()
    await flush()
    expect(root.querySelector('.pt-sub-parts')).toBeNull()
    click(subscriptionRow()!.querySelector('.el-table__expand-icon')!)
    await flush()

    const parts = root.querySelector('.pt-sub-parts')!
    expect(text(parts)).toContain('t-partition-1')
    // A partition row under a subscription opens that subscription there.
    click(partRow('t-partition-1', parts)!.querySelector('.pt-link')!)
    await flush()
    expect(opened).toEqual([{ partition: 1, subscription: 'sub' }])

    // A row of the partition list opens the partition alone.
    click(partRow('t-partition-2', section(1)!)!)
    await flush()
    expect(opened[1]).toEqual({ partition: 2 })
  })

  it('skips on the partition the sub-row belongs to, then reloads', async () => {
    const sid = mount()
    await flush()
    const loadsBefore = mocks.PulsarGetTopicDetail.mock.calls.length
    click(subscriptionRow()!.querySelector('.el-table__expand-icon')!)
    await flush()
    const parts = root.querySelector('.pt-sub-parts')!

    rightClick(partRow('t-partition-1', parts)!)
    await nextTick()
    prompt.mockResolvedValue({ value: '3' })
    click(menuItem('pulsar.ops.skip'))
    await flush()

    expect(prompt).toHaveBeenCalledTimes(1)
    expect(confirm).toHaveBeenCalledTimes(1)
    expect(mocks.PulsarSubscriptionSkip).toHaveBeenCalledWith(sid, 'persistent', 'iot-core', 'sit', 't-partition-1', 'sub', 3)
    expect(mocks.PulsarGetTopicDetail.mock.calls.length).toBe(loadsBefore + 1)
  })

  it('shows a non-partitioned topic as the single partition it is', async () => {
    const sid = mount(false)
    await flush()
    expect(mocks.PulsarGetTopicDetail).not.toHaveBeenCalled()
    expect(root.querySelector('.pp-panel')).toBeTruthy()
    expect(mocks.PulsarGetPartitionDetail).toHaveBeenCalledWith(sid, 'iot-core', 'sit', 't', true, false, 0)
  })

  // The subscription row itself: the partition sub-rows stay collapsed, the
  // operation goes to the partitioned topic, and the broker fans it out.
  const subMore = () => {
    const cells = subscriptionRow()!.querySelectorAll('td')
    return cells[cells.length - 1].querySelector('.btn-ghost')!
  }
  const openSubscriptionsMenu = async () => {
    rightClick(subscriptionRow()!)
    await nextTick()
  }

  it('keeps the partition sub-rows collapsed and acts on the whole topic from the subscription row', async () => {
    const sid = mount()
    await flush()
    expect(root.querySelector('.pt-sub-parts')).toBeNull()
    const loadsBefore = mocks.PulsarGetTopicDetail.mock.calls.length

    await openSubscriptionsMenu()
    click(menuItem('pulsar.ops.clear'))
    await flush()
    expect(confirm).toHaveBeenCalledTimes(1)
    expect(mocks.PulsarSubscriptionClearBacklog).toHaveBeenCalledWith(sid, 'persistent', 'iot-core', 'sit', 't', 'sub')
    expect(mocks.PulsarGetTopicDetail.mock.calls.length).toBe(loadsBefore + 1)
    // Still collapsed: the row's menu never needed the breakdown.
    expect(root.querySelector('.pt-sub-parts')).toBeNull()
  })

  it('counts the skip on every partition when asked from the subscription row', async () => {
    const sid = mount()
    await flush()
    click(subMore())
    await nextTick()
    prompt.mockResolvedValue({ value: '3' })
    click(menuItem('pulsar.ops.skip'))
    await flush()
    expect(mocks.PulsarSubscriptionSkip).toHaveBeenCalledWith(sid, 'persistent', 'iot-core', 'sit', 't', 'sub', 3)
  })

  it('inspects the whole subscription partition by partition', async () => {
    const sid = mount()
    await flush()
    mocks.PulsarSubscriptionPeekTopic.mockResolvedValue([
      { partition: 0, messages: [{ position: 1, messageId: '1:0', payload: '', publishTime: 0 }] },
      { partition: 2, messages: [{ position: 1, messageId: '9:0', payload: '', publishTime: 0 }] },
    ])
    prompt.mockResolvedValue({ value: '5' })
    await openSubscriptionsMenu()
    click(menuItem('pulsar.ops.inspect'))
    await flush()
    expect(mocks.PulsarSubscriptionPeekTopic).toHaveBeenCalledWith(sid, 'persistent', 'iot-core', 'sit', 't', 'sub', 3, 5)
    expect(mocks.PulsarSubscriptionPeek).not.toHaveBeenCalled()
    const dialog = [...document.querySelectorAll('.el-dialog')].find(d => d.textContent?.includes('pulsar.ops.inspectTitle'))!
    const rows = [...dialog.querySelectorAll('.el-table__body tr.el-table__row')]
    expect(rows).toHaveLength(2)
    // The rows carry the partition they were read from.
    expect(rows.map(r => r.querySelectorAll('td')[1]?.textContent?.trim())).toEqual(['0', '2'])
  })

  it('offers the new-subscription button in the house style, readable at rest', async () => {
    mount()
    await flush()
    expect(root.querySelector('.pt-section-title .btn.btn-primary')?.textContent?.trim()).toBe('pulsar.newSubscription')
    expect(root.querySelector('.pt-section-title .el-button--primary')).toBeNull()
  })

  it('browses all partitions by default on a partitioned topic', async () => {
    const sid = mount()
    await flush()
    click(radio('pulsar.tabMessages').querySelector('input')!)
    await flush()
    // "All partitions" first, then one entry each; the fetch targets all of
    // them at once and the backend merges them by publish time.
    expect((vm.$ as any).subTree.component.setupState.partitionChoices.map((c: any) => c.value)).toEqual([-1, 0, 1, 2])
    click(root.querySelector('.msg-toolbar .btn-ghost')!)
    await flush()
    expect(mocks.PulsarFetchMessages).toHaveBeenCalledWith(sid, 'iot-core', 'sit', 't', true, -1, 'earliest', 100)
  })

  it('deletes the topic from its policies sub-tab after a confirmation', async () => {
    const sid = mount()
    await flush()
    click(radio('pulsar.tabPolicies').querySelector('input')!)
    await flush()
    expect(mocks.PulsarGetTopicPermissions).toHaveBeenCalledWith(sid, 'persistent', 'iot-core', 'sit', 't')
    // The overview is gone; the roles the broker reports are on screen.
    expect(root.querySelector('.pt-sections')).toBeNull()
    expect(text(root.querySelector('.ptp-role-name'))).toBe('ns-admin')

    confirm.mockRejectedValueOnce('cancel')
    click(button('pulsar.topic.deleteTopic'))
    await flush()
    expect(deleted).toBe(0)

    click(button('pulsar.topic.deleteTopic'))
    await flush()
    expect(mocks.PulsarDeleteTopic).toHaveBeenCalledWith(sid, 'persistent', 'iot-core', 'sit', 't', true)
    expect(deleted).toBe(1)
  })
})
