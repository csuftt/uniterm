// @vitest-environment jsdom
// The Kafka panel wiring (phase 6): the toolbar + opens the new-topic
// dialog, a topic row opens the topic tab, a consumer-group row opens the
// group detail tab, and the overview broker table exposes per-broker config
// tabs.
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, h, nextTick, ref } from 'vue'
import ElementPlus from 'element-plus'
import KafkaTabContent from './KafkaTabContent.vue'

const { mocks } = vi.hoisted(() => {
  const mocks: Record<string, ReturnType<typeof vi.fn>> = {}
  for (const name of [
    'KafkaDeleteRecords', 'KafkaFetchMessages', 'KafkaGetBrokerConfig', 'KafkaGetClusterInfo',
    'KafkaGetConsumerGroupDetail', 'KafkaGetTopicConfig', 'KafkaGetTopicDetail', 'KafkaListConsumerGroups',
    'KafkaListTopics', 'KafkaProduceMessage',
  ]) {
    mocks[name] = vi.fn()
  }
  return { mocks }
})

vi.mock('../../bindings/github.com/ys-ll/uniterm/app', () => ({ ...mocks }))
vi.mock('../i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('../services/message', () => ({ msg: { error: vi.fn(), warning: vi.fn(), success: vi.fn(), info: vi.fn() } }))
vi.mock('../utils/platform', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../utils/platform')>()),
  isNarrowScreen: ref(false),
}))

const TOPICS = [
  { name: 'orders', partitions: 3, replicationFactor: 1, internal: false },
  { name: 'users', partitions: 1, replicationFactor: 1, internal: false },
]
const GROUPS = [{ group: 'order-consumer', state: 'Stable', members: 1, topics: 1, totalLag: 4, coordinator: 1 }]
const CLUSTER = {
  clusterId: 'cid', controllerId: 1, topicCount: 2,
  partitionTotal: 4, online: 4, urp: 0, inSyncReplicas: 4, outOfSyncReplicas: 0,
  brokers: [{ nodeId: 1, host: 'b1', port: 9092, rack: '', leaders: 1, replicas: 1, inSync: 1, leadersSkew: 0, replicasSkew: 0, diskUsage: 0 }],
}
const TOPIC_INFO = {
  name: 'orders', partitions: 3, replicationFactor: 1, internal: false,
  partitionsDetail: [{ partition: 0, leader: 1, replicas: [1], isr: [1], startOffset: 0, endOffset: 9, messageCount: 9 }],
  totalMessages: 9,
}
const GROUP_DETAIL = {
  group: 'order-consumer', state: 'Stable', coordinator: 1, assignor: 'range',
  members: [{ memberId: 'm-1', clientId: 'c1', clientHost: '/10.0.0.1', assigned: [{ topic: 'orders', partition: 0 }] }],
  offsets: [{ topic: 'orders', partition: 0, committed: 5, logEnd: 9, lag: 4, memberId: 'm-1' }],
  totalLag: 4,
}

beforeAll(() => {
  ;(globalThis as any).ResizeObserver = class { observe() {} unobserve() {} disconnect() {} }
  ;(globalThis as any).matchMedia = () => ({ matches: false, addEventListener() {}, removeEventListener() {} })
})

let app: ReturnType<typeof createApp> | null = null
let root: HTMLElement
let sessionSeq = 0

beforeEach(() => {
  for (const m of Object.values(mocks)) m.mockReset()
  mocks.KafkaListTopics.mockResolvedValue(TOPICS)
  mocks.KafkaListConsumerGroups.mockResolvedValue(GROUPS)
  mocks.KafkaGetClusterInfo.mockResolvedValue(CLUSTER)
  mocks.KafkaGetTopicDetail.mockResolvedValue(TOPIC_INFO)
  mocks.KafkaGetTopicConfig.mockResolvedValue([])
  mocks.KafkaGetConsumerGroupDetail.mockResolvedValue(GROUP_DETAIL)
  mocks.KafkaGetBrokerConfig.mockResolvedValue([])
  mocks.KafkaFetchMessages.mockResolvedValue([
    {
      partition: 0,
      offset: 42,
      timestamp: 1765000000000,
      // base64("hello-kafka")
      key: 'aGVsbG8ta2Fma2E=',
      // base64({"ts":1}) — assert the copy button hands out decoded text
      value: 'eyJ0cyI6MX0=',
      headers: [],
    },
  ])
  mocks.KafkaDeleteRecords.mockResolvedValue(undefined)
  mocks.KafkaProduceMessage.mockResolvedValue({ partition: 0, offset: 0 })

  root = document.createElement('div')
  document.body.appendChild(root)
  const sessionId = ref('')
  app = createApp({ render: () => h(KafkaTabContent, { sessionId: sessionId.value }) })
  app.use(ElementPlus)
  app.mount(root)
  sessionId.value = `tab-${++sessionSeq}`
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
const topicRows = () => [...root.querySelectorAll('.kafka-topic-row.topic-entry')] as HTMLElement[]
const tableRowWith = (needle: string) => [...root.querySelectorAll('.el-table__body tr.el-table__row')].find(r => text(r).includes(needle))!
const rightTabTitles = () => [...root.querySelectorAll('.right-tab .right-tab-label')].map(text)
// Tabs stay mounted (v-show); only the active one has a visible body.
const panelTitle = () =>
  text(
    [...root.querySelectorAll('.kafka-right-body')]
      .find(el => (el as HTMLElement).style.display !== 'none')
      ?.querySelector('.panel-title'),
  )

describe('KafkaTabContent phase 6 wiring', () => {
  it('loads topics + groups and auto-opens the overview on connect', async () => {
    await flush()
    expect(mocks.KafkaListTopics).toHaveBeenCalledWith(`tab-${sessionSeq}`, '', false, 500)
    expect(topicRows()).toHaveLength(2)
    expect(mocks.KafkaListConsumerGroups).toHaveBeenCalledWith(`tab-${sessionSeq}`, '')
    // The left Brokers item's overview tab opens by itself on connect.
    expect(mocks.KafkaGetClusterInfo).toHaveBeenCalledWith(`tab-${sessionSeq}`)
    expect(text(root)).toContain('cid')
    expect(text(root)).toContain('kafka.onlinePartitions')
    expect(text(root)).toContain('kafka.diskUsage')
  })

  it('opens the consumer-group list under the left Consumers item', async () => {
    await flush()
    const consumersNav = [...root.querySelectorAll('.nav-item')].find(el => text(el) === 'kafka.navConsumers')!
    click(consumersNav)
    await flush()
    const groupEntries = [...root.querySelectorAll('.kafka-topic-row.group-entry')]
    expect(groupEntries.length).toBeGreaterThanOrEqual(1)
    expect(text(groupEntries[0])).toContain('order-consumer')
    expect(text(groupEntries[0])).toContain('Stable')
  })

  it('opens the new-topic dialog from the toolbar +', async () => {
    await flush()
    const plus = [...root.querySelectorAll('.kafka-toolbar button')].find(b => b.getAttribute('title') === 'kafka.create.title')!
    click(plus)
    await flush()
    expect(document.querySelector('.el-dialog')).toBeTruthy()
    expect(text(document.querySelector('.el-dialog__header'))).toContain('kafka.create.title')
  })

  it('opens a topic tab on a topic row click', async () => {
    await flush()
    click(topicRows()[0])
    await flush()
    expect(mocks.KafkaGetTopicDetail).toHaveBeenCalledWith(`tab-${sessionSeq}`, 'orders')
    expect(rightTabTitles()).toContain('orders')
    expect(panelTitle()).toBe('orders')
  })

  it('opens a consumer group detail tab from the left list', async () => {
    await flush()
    const consumersNav = [...root.querySelectorAll('.nav-item')].find(el => text(el) === 'kafka.navConsumers')!
    click(consumersNav)
    await flush()
    const groupEntry = [...root.querySelectorAll('.kafka-topic-row.group-entry')].find(r => text(r).includes('order-consumer'))!
    click(groupEntry)
    await flush()
    expect(mocks.KafkaGetConsumerGroupDetail).toHaveBeenCalledWith(`tab-${sessionSeq}`, 'order-consumer')
    expect(rightTabTitles().some(name => name.includes('order-consumer'))).toBe(true)
    expect(text(root)).toContain('m-1')
  })

  it('copies an expanded message key/value and leaves the payload selectable', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    ;(navigator as any).clipboard = { writeText }
    await flush()
    click(topicRows()[0])
    await flush()
    // Switch to the messages sub-tab and load.
    const body = [...root.querySelectorAll('.kafka-right-body')].find(el => (el as HTMLElement).style.display !== 'none')!
    const msgRadio = [...body.querySelectorAll('.el-radio-button')].find(r => text(r) === 'kafka.tabMessages')!
    click(msgRadio)
    await flush()
    const refresh = [...body.querySelectorAll('button')].find(b => b.getAttribute('title') === 'common.refresh')!
    click(refresh)
    await flush()
    // Expand the first row.
    const expand = body.querySelector('.el-table__body tr.el-table__row .el-table__expand-icon') as HTMLElement
    click(expand)
    await flush()
    const detail = body.querySelector('.msg-detail')!
    expect(detail).toBeTruthy()
    // Copy buttons sit in the Key/Value labels; Value copies the decoded text.
    const copyIcons = [...detail.querySelectorAll('.msg-copy-icon')]
    expect(copyIcons).toHaveLength(2)
    click(copyIcons[1])
    await flush()
    expect(writeText).toHaveBeenCalledWith('{"ts":1}')
  })

  it('opens a broker config tab from the overview broker table', async () => {
    await flush()
    click(tableRowWith('b1'))
    await flush()
    expect(mocks.KafkaGetBrokerConfig).toHaveBeenCalledWith(`tab-${sessionSeq}`, 1)
    expect(rightTabTitles().some(name => name.includes('kafka.brokerConfigTitle'))).toBe(true)
  })

  it('expands the Brokers item into a node list that opens broker config tabs', async () => {
    await flush()
    const brokersNav = [...root.querySelectorAll('.nav-item')].find(el => text(el) === 'kafka.navBrokers')!
    click(brokersNav)
    await flush()
    const nodeEntries = [...root.querySelectorAll('.kafka-topic-row.broker-entry')]
    expect(nodeEntries).toHaveLength(1)
    expect(text(nodeEntries[0])).toContain('b1')
    expect(text(nodeEntries[0])).toContain('✔') // controller marker
    click(nodeEntries[0])
    await flush()
    expect(mocks.KafkaGetBrokerConfig).toHaveBeenCalledWith(`tab-${sessionSeq}`, 1)
  })

  it('closes any right tab via its close button', async () => {
    await flush()
    expect(rightTabTitles()).toContain('kafka.clusterOverview')
    // Every tab carries a close X now, fixed tabs included.
    const closeButtons = [...root.querySelectorAll('.right-tab .right-tab-close')]
    expect(closeButtons.length).toBe(rightTabTitles().length)
    click(closeButtons[0])
    await flush()
    expect(rightTabTitles()).not.toContain('kafka.clusterOverview')
    // The closed overview can come back from the left Brokers item.
    const brokersNav = [...root.querySelectorAll('.nav-item')].find(el => text(el) === 'kafka.navBrokers')!
    click(brokersNav)
    await flush()
    expect(rightTabTitles()).toContain('kafka.clusterOverview')
  })

  it('closes other / left / right right-tabs from the tab context menu', async () => {
    await flush()
    // overview + orders + users
    click(topicRows()[0])
    await flush()
    click(topicRows()[1])
    await flush()
    expect(rightTabTitles()).toEqual(['kafka.clusterOverview', 'orders', 'users'])

    const openCtx = async (index: number) => {
      const tab = root.querySelectorAll('.right-tab')[index] as HTMLElement
      tab.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: 30, clientY: 40 }))
      await flush()
      expect(root.querySelector('.kafka-ctx-menu')).toBeTruthy()
    }
    const clickMenu = async (key: string) => {
      const item = [...root.querySelectorAll('.kafka-ctx-item')].find(el => text(el) === key)!
      click(item)
      await flush()
    }

    await openCtx(1) // orders
    await clickMenu('tab.closeLeft')
    expect(rightTabTitles()).toEqual(['orders', 'users'])
    expect(panelTitle()).toBe('orders')

    await openCtx(0) // orders is now first
    await clickMenu('tab.closeRight')
    expect(rightTabTitles()).toEqual(['orders'])

    click(topicRows()[1]) // users again
    await flush()
    await openCtx(0) // orders
    await clickMenu('tab.closeOther')
    expect(rightTabTitles()).toEqual(['orders'])
    expect(root.querySelector('.kafka-ctx-menu')).toBeFalsy()
  })
})
