// @vitest-environment jsdom
// Mount the real Pulsar tab (tree + tab strip) with its tab bodies stubbed,
// and drive the navigation the panel promises: every level of the tree opens
// its own tab, an open tab is reused rather than duplicated, a topic keeps a
// single partition tab that moves to the partition asked for, and a freshly
// created resource opens once the tree has reloaded.
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, h, nextTick, ref } from 'vue'
import ElementPlus from 'element-plus'
import PulsarTabContent from './PulsarTabContent.vue'

const { mocks, opened } = vi.hoisted(() => {
  const mocks: Record<string, ReturnType<typeof vi.fn>> = {}
  for (const name of ['PulsarGetResourceTree', 'PulsarListTenants', 'PulsarGetClusterInfo', 'PulsarListClusters']) {
    mocks[name] = vi.fn()
  }
  // What the stubbed create dialog was asked to open.
  const opened: unknown[][] = []
  return { mocks, opened }
})

vi.mock('../../bindings/github.com/ys-ll/uniterm/app', () => ({ ...mocks }))
vi.mock('../i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('../services/message', () => ({ msg: { error: vi.fn(), warning: vi.fn(), success: vi.fn(), info: vi.fn() } }))

// Tab bodies are stubs that render the props they were opened with and can
// raise the events the real components raise.
vi.mock('./PulsarTenantTab.vue', async () => {
  const { h } = await import('vue')
  return {
    default: {
      props: { sessionId: String, tenant: String, namespaces: Array },
      emits: ['open-namespace', 'create-namespace', 'namespace-deleted', 'deleted'],
      render(this: any) {
        return h('div', { class: 'tenant-stub', 'data-tenant': this.tenant, 'data-namespaces': JSON.stringify(this.namespaces) }, [
          h('button', { class: 'tenant-delete-ns', onClick: () => this.$emit('namespace-deleted', 'sit') }, 'delete ns'),
          h('button', { class: 'tenant-delete-self', onClick: () => this.$emit('deleted') }, 'delete tenant'),
        ])
      },
    },
  }
})
vi.mock('./PulsarNamespaceTab.vue', async () => {
  const { h } = await import('vue')
  return {
    default: {
      props: { sessionId: String, tenant: String, namespace: String },
      emits: ['open-topic', 'create-topic', 'deleted'],
      render(this: any) {
        return h('div', { class: 'ns-stub', 'data-key': `${this.tenant}/${this.namespace}` }, [
          h('button', {
            class: 'ns-open-topic',
            onClick: () => this.$emit('open-topic', { name: 't1', persistent: true, partitioned: true, partitions: 3 }),
          }),
          h('button', { class: 'ns-delete-self', onClick: () => this.$emit('deleted') }),
        ])
      },
    },
  }
})
vi.mock('./PulsarTopicTab.vue', async () => {
  const { h } = await import('vue')
  return {
    default: {
      props: { sessionId: String, tenant: String, namespace: String, topic: String, persistent: Boolean, partitioned: Boolean, partitions: Number },
      emits: ['open-partition', 'deleted'],
      render(this: any) {
        return h(
          'div',
          { class: 'topic-stub', 'data-key': `${this.tenant}/${this.namespace}/${this.topic}`, 'data-shape': `${this.partitioned ? 'partitioned' : 'plain'}/${this.partitions}` },
          [
            h('button', { class: 'topic-open-p1', onClick: () => this.$emit('open-partition', { partition: 1, subscription: 'sub' }) }),
            h('button', { class: 'topic-open-p2', onClick: () => this.$emit('open-partition', { partition: 2 }) }),
            h('button', { class: 'topic-delete-self', onClick: () => this.$emit('deleted') }),
          ],
        )
      },
    },
  }
})
vi.mock('./PulsarPartitionPanel.vue', async () => {
  const { h } = await import('vue')
  return {
    default: {
      props: {
        sessionId: String, tenant: String, namespace: String, topic: String, persistent: Boolean,
        partitioned: Boolean, partitions: Number, partition: Number, switchable: Boolean, focusSubscription: String,
      },
      emits: ['switch'],
      render(this: any) {
        return h('div', { class: 'partition-stub', 'data-key': `${this.topic}/${this.partition}`, 'data-focus': this.focusSubscription ?? '' }, [
          h('button', { class: 'partition-switch', onClick: () => this.$emit('switch', 0) }),
        ])
      },
    },
  }
})
vi.mock('./PulsarCreateDialogs.vue', async () => {
  const { h } = await import('vue')
  return {
    default: {
      props: { sessionId: String, tenants: Array, namespaceMap: Object },
      emits: ['created'],
      methods: {
        open(mode: string, preset?: unknown) {
          opened.push([mode, preset])
        },
      },
      render(this: any) {
        return h(
          'button',
          {
            class: 'create-stub',
            'data-tenants': JSON.stringify(this.tenants),
            'data-map': JSON.stringify(this.namespaceMap),
            onClick: () =>
              this.$emit('created', {
                mode: 'topic',
                tenant: 'iot-core',
                namespace: 'sit',
                topic: { name: 't-new', persistent: true, partitioned: false, partitions: 0 },
              }),
          },
          'create',
        )
      },
    },
  }
})

const TREE = [
  {
    tenant: 'iot-core',
    namespaces: [{ ns: 'sit', topics: [{ name: 't1', persistent: true, partitioned: true, partitions: 3 }] }],
  },
]

// jsdom has neither; Element Plus needs both.
beforeAll(() => {
  ;(globalThis as any).ResizeObserver = class { observe() {} unobserve() {} disconnect() {} }
  ;(globalThis as any).matchMedia = () => ({ matches: false, addEventListener() {}, removeEventListener() {} })
})

let app: ReturnType<typeof createApp> | null = null
let root: HTMLElement
let tab: any // the PulsarTabContent instance: its script-setup bindings
let sessionSeq = 0

beforeEach(async () => {
  for (const m of Object.values(mocks)) m.mockReset()
  opened.length = 0
  mocks.PulsarListTenants.mockResolvedValue(['iot-core'])
  mocks.PulsarGetResourceTree.mockResolvedValue(TREE)
  mocks.PulsarGetClusterInfo.mockResolvedValue([{ name: 'pulsar-cluster', brokers: [{ webUrl: 'http://b:8080' }] }])
  root = document.createElement('div')
  document.body.appendChild(root)
  // As in App.vue: the tab mounts before its session exists and the id
  // arrives once connected — that is what starts the first load.
  const sessionId = ref('')
  app = createApp({ render: () => h(PulsarTabContent, { sessionId: sessionId.value }) })
  app.use(ElementPlus)
  const vm = app.mount(root)
  tab = (vm.$ as any).subTree.component.setupState
  sessionId.value = `tabs-${++sessionSeq}`
  await flush()
})

afterEach(() => {
  app?.unmount()
  app = null
  root.remove()
})

async function flush() {
  for (let i = 0; i < 8; i++) {
    await Promise.resolve()
    await nextTick()
  }
}

const click = (el: Element) => el.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true }))
const middleClick = (el: Element) => el.dispatchEvent(new MouseEvent('mousedown', { button: 1, bubbles: true, cancelable: true }))
const text = (el: Element | null | undefined) => (el?.textContent ?? '').trim()
const tabLabels = () => [...root.querySelectorAll('.right-tab .right-tab-label')].map(text)
const activeLabel = () => root.querySelector('.right-tab.active .right-tab-label')?.textContent?.trim()
const stub = (cls: string, key?: string) =>
  [...root.querySelectorAll(`.${cls}`)].find(el => key == null || el.getAttribute('data-key') === key)!
const treeRow = (label: string) =>
  [...root.querySelectorAll('.pulsar-tree .el-tree-node__content')].find(el => text(el.querySelector('.node-label')) === label)!
const clickTree = async (label: string) => {
  click(treeRow(label))
  await flush()
}
const clickTab = async (label: string) => {
  click([...root.querySelectorAll('.right-tab')].find(el => text(el.querySelector('.right-tab-label')) === label)!)
  await flush()
}
// A topic sits two levels down: open its tenant and namespace first.
const openTopicT1 = async () => {
  await clickTree('iot-core')
  await clickTree('sit')
  await clickTree('t1')
}

describe('PulsarTabContent', () => {
  it('preloads the whole tree and starts on the cluster overview', async () => {
    expect(mocks.PulsarGetResourceTree).toHaveBeenCalledWith(`tabs-${sessionSeq}`)
    expect(treeRow('iot-core')).toBeTruthy()
    expect(tabLabels()).toEqual(['pulsar.clusterOverview'])
    expect(root.querySelector('.tenant-stub')).toBeNull()
  })

  it('opens one tab per level of the tree and reuses an open one', async () => {
    await clickTree('iot-core')
    expect(tabLabels()).toEqual(['pulsar.clusterOverview', 'iot-core'])
    // The tenant tab lists its namespaces straight from the loaded tree.
    expect(stub('tenant-stub').getAttribute('data-namespaces')).toBe(JSON.stringify([{ ns: 'sit', topicCount: 1 }]))

    await clickTree('sit')
    expect(tabLabels()).toEqual(['pulsar.clusterOverview', 'iot-core', 'iot-core/sit'])
    expect(stub('ns-stub', 'iot-core/sit')).toBeTruthy()

    await clickTree('t1')
    expect(tabLabels()).toEqual(['pulsar.clusterOverview', 'iot-core', 'iot-core/sit', 't1'])
    expect(stub('topic-stub', 'iot-core/sit/t1').getAttribute('data-shape')).toBe('partitioned/3')

    // Clicking the tenant again lands on its tab instead of adding one.
    await clickTree('iot-core')
    expect(tabLabels()).toHaveLength(4)
    expect(root.querySelector('.right-tab.active .right-tab-label')?.textContent?.trim()).toBe('iot-core')
  })

  it('keeps one partition tab per topic and moves it to the partition asked for', async () => {
    await openTopicT1()
    click(stub('topic-stub', 'iot-core/sit/t1').querySelector('.topic-open-p1')!)
    await flush()
    expect(tabLabels()).toEqual(['pulsar.clusterOverview', 'iot-core', 'iot-core/sit', 't1', 't1-partition-1'])
    // Opened from a subscription's partition row: that subscription is focused.
    expect(stub('partition-stub').getAttribute('data-key')).toBe('t1/1')
    expect(stub('partition-stub').getAttribute('data-focus')).toBe('sub')

    await clickTab('t1')
    click(stub('topic-stub', 'iot-core/sit/t1').querySelector('.topic-open-p2')!)
    await flush()
    expect(tabLabels()).toEqual(['pulsar.clusterOverview', 'iot-core', 'iot-core/sit', 't1', 't1-partition-2'])
    expect(stub('partition-stub').getAttribute('data-key')).toBe('t1/2')
    expect(stub('partition-stub').getAttribute('data-focus')).toBe('')

    // The panel's own switcher drives the same tab.
    click(stub('partition-stub').querySelector('.partition-switch')!)
    await flush()
    expect(tabLabels()).toEqual(['pulsar.clusterOverview', 'iot-core', 'iot-core/sit', 't1', 't1-partition-0'])
    expect(stub('partition-stub').getAttribute('data-key')).toBe('t1/0')
  })

  it('lands on the neighbour when a tab closes', async () => {
    await clickTree('iot-core')
    expect(root.querySelector('.right-tab.active .right-tab-label')?.textContent?.trim()).toBe('iot-core')
    middleClick([...root.querySelectorAll('.right-tab')].find(el => text(el.querySelector('.right-tab-label')) === 'iot-core')!)
    await flush()
    expect(tabLabels()).toEqual(['pulsar.clusterOverview'])
    expect(root.querySelector('.right-tab.active .right-tab-label')?.textContent?.trim()).toBe('pulsar.clusterOverview')
  })

  it('hands the create dialog the tree and opens what it created', async () => {
    tab.openCreate('topic', { tenant: 'iot-core', namespace: 'sit' })
    await flush()
    expect(opened[opened.length - 1]).toEqual(['topic', { tenant: 'iot-core', namespace: 'sit' }])
    const create = root.querySelector('.create-stub')!
    expect(create.getAttribute('data-tenants')).toBe(JSON.stringify(['iot-core']))
    expect(create.getAttribute('data-map')).toBe(JSON.stringify({ 'iot-core': ['sit'] }))

    const loadsBefore = mocks.PulsarGetResourceTree.mock.calls.length
    click(create)
    await flush()
    // The tree reloads, then the new topic's tab opens.
    expect(mocks.PulsarGetResourceTree.mock.calls.length).toBe(loadsBefore + 1)
    expect(tabLabels()).toContain('t-new')
    expect(stub('topic-stub', 'iot-core/sit/t-new').getAttribute('data-shape')).toBe('plain/0')
    expect(root.querySelector('.right-tab.active .right-tab-label')?.textContent?.trim()).toBe('t-new')
  })

  it('drops the tabs under a deleted namespace or tenant and reloads the tree', async () => {
    await openTopicT1()
    expect(tabLabels()).toEqual(['pulsar.clusterOverview', 'iot-core', 'iot-core/sit', 't1'])
    const loadsBefore = mocks.PulsarGetResourceTree.mock.calls.length

    click(stub('tenant-stub').querySelector('.tenant-delete-ns')!)
    await flush()
    // The namespace's own tab and the topic tab under it are gone; the
    // tenant tab and the tree stay, and the tenant tab takes over.
    expect(tabLabels()).toEqual(['pulsar.clusterOverview', 'iot-core'])
    expect(mocks.PulsarGetResourceTree.mock.calls.length).toBe(loadsBefore + 1)
    expect(activeLabel()).toBe('iot-core')

    click(stub('tenant-stub').querySelector('.tenant-delete-self')!)
    await flush()
    expect(tabLabels()).toEqual(['pulsar.clusterOverview'])
    expect(mocks.PulsarGetResourceTree.mock.calls.length).toBe(loadsBefore + 2)
    expect(activeLabel()).toBe('pulsar.clusterOverview')
  })

  it('lands on the tenant tab when a namespace deletes itself', async () => {
    await openTopicT1()
    await clickTab('iot-core/sit')
    expect(activeLabel()).toBe('iot-core/sit')
    const loadsBefore = mocks.PulsarGetResourceTree.mock.calls.length

    click(stub('ns-stub', 'iot-core/sit').querySelector('.ns-delete-self')!)
    await flush()
    expect(tabLabels()).toEqual(['pulsar.clusterOverview', 'iot-core'])
    expect(mocks.PulsarGetResourceTree.mock.calls.length).toBe(loadsBefore + 1)
    expect(activeLabel()).toBe('iot-core')
  })

  it('drops a deleted topic with its partition tab and lands on its namespace', async () => {
    await openTopicT1()
    click(stub('topic-stub', 'iot-core/sit/t1').querySelector('.topic-open-p1')!)
    await flush()
    expect(tabLabels()).toEqual(['pulsar.clusterOverview', 'iot-core', 'iot-core/sit', 't1', 't1-partition-1'])
    await clickTab('t1')
    const loadsBefore = mocks.PulsarGetResourceTree.mock.calls.length

    click(stub('topic-stub', 'iot-core/sit/t1').querySelector('.topic-delete-self')!)
    await flush()
    // The topic's own tab and the partition tab kept for it are gone.
    expect(tabLabels()).toEqual(['pulsar.clusterOverview', 'iot-core', 'iot-core/sit'])
    expect(mocks.PulsarGetResourceTree.mock.calls.length).toBe(loadsBefore + 1)
    expect(activeLabel()).toBe('iot-core/sit')
  })
})
