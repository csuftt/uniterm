// @vitest-environment jsdom
// Consumer group detail: members with their assignments, the per-partition
// committed/log-end/lag table ("—" for never-committed partitions), the reset
// dialog (whole group by default, earliest by default) and group deletion
// gated by a confirmation.
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, h, nextTick, ref } from 'vue'
import ElementPlus from 'element-plus'
import KafkaGroupDetail from './KafkaGroupDetail.vue'

const { mocks, confirm } = vi.hoisted(() => {
  const mocks: Record<string, ReturnType<typeof vi.fn>> = {}
  for (const name of ['KafkaDeleteConsumerGroups', 'KafkaGetConsumerGroupDetail', 'KafkaResetConsumerGroupOffsets']) {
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

const DETAIL = {
  group: 'order-consumer',
  state: 'Empty',
  coordinator: 2,
  assignor: 'range',
  members: [
    {
      memberId: 'm-1',
      instanceId: 'worker-a',
      clientId: 'client-1',
      clientHost: '/10.0.0.1',
      assigned: [
        { topic: 'orders', partition: 0 },
        { topic: 'orders', partition: 1 },
      ],
    },
  ],
  offsets: [
    { topic: 'orders', partition: 0, committed: 5, logEnd: 9, lag: 4, memberId: 'm-1', host: '/10.0.0.1' },
    { topic: 'orders', partition: 1, committed: -1, logEnd: 3, lag: 3 },
  ],
  totalLag: 7,
}

beforeAll(() => {
  ;(globalThis as any).ResizeObserver = class { observe() {} unobserve() {} disconnect() {} }
  ;(globalThis as any).matchMedia = () => ({ matches: false, addEventListener() {}, removeEventListener() {} })
})

let app: ReturnType<typeof createApp> | null = null
let root: HTMLElement
let deleted: () => void
let sessionSeq = 0

beforeEach(() => {
  for (const m of Object.values(mocks)) m.mockReset()
  confirm.mockReset()
  confirm.mockResolvedValue('confirm')
  mocks.KafkaGetConsumerGroupDetail.mockResolvedValue(DETAIL)
  mocks.KafkaResetConsumerGroupOffsets.mockResolvedValue(DETAIL)
  mocks.KafkaDeleteConsumerGroups.mockResolvedValue(undefined)

  root = document.createElement('div')
  document.body.appendChild(root)
  deleted = vi.fn()
  const sessionId = ref('')
  app = createApp({
    render: () => h(KafkaGroupDetail, { sessionId: sessionId.value, group: 'order-consumer', onDeleted: () => deleted() }),
  })
  app.use(ElementPlus)
  app.mount(root)
  sessionId.value = `grp-${++sessionSeq}`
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
const rows = (scope: ParentNode = root) => [...scope.querySelectorAll('.el-table__body tr.el-table__row')] as HTMLElement[]
const dialog = () => document.querySelector('.el-dialog')

describe('KafkaGroupDetail', () => {
  it('renders members, assignments and the offsets table', async () => {
    await flush()
    expect(mocks.KafkaGetConsumerGroupDetail).toHaveBeenCalledWith(`grp-${sessionSeq}`, 'order-consumer')
    expect(text(root)).toContain('Empty')
    // 1 member + 1 topic tree row + 2 partition children (tree expands by default).
    expect(rows()).toHaveLength(4)
    const memberRow = text(rows()[0])
    expect(memberRow).toContain('m-1')
    expect(memberRow).toContain('orders-0')
    // The offsets tree: topic row sums the lag, partition children carry the
    // offsets; never-committed partition shows "—".
    const topicRow = text(rows()[1])
    expect(topicRow).toContain('orders')
    expect(topicRow).toContain('7') // summed lag 4 + 3
    expect(text(rows()[2])).toContain('5')
    expect(text(rows()[3])).toContain('—')
    expect(text(rows()[2])).toContain('/10.0.0.1')
  })

  it('resets the whole group to earliest by default', async () => {
    await flush()
    click(button('kafka.group.reset'))
    await flush()
    expect(dialog()).toBeTruthy()
    click(button('kafka.group.reset', dialog()!.querySelector('.el-dialog__footer')!))
    await flush()
    expect(mocks.KafkaResetConsumerGroupOffsets).toHaveBeenCalledWith(`grp-${sessionSeq}`, 'order-consumer', [], 'earliest', 0, 0)
  })

  it('blocks the reset for a group that still has members', async () => {
    // Reload with an active (Stable) group via the header refresh button.
    mocks.KafkaGetConsumerGroupDetail.mockResolvedValue({ ...DETAIL, state: 'Stable' })
    await flush()
    const refresh = [...root.querySelectorAll('button')].find(b => b.getAttribute('title') === 'common.refresh')!
    click(refresh)
    await flush()

    click(button('kafka.group.reset'))
    await flush()
    expect(dialog()).toBeTruthy()
    expect(text(dialog())).toContain('kafka.group.resetBlockedHint')
    const submit = button('kafka.group.reset', dialog()!.querySelector('.el-dialog__footer')!) as HTMLButtonElement
    expect(submit.disabled).toBe(true)
    submit.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true }))
    await flush()
    expect(mocks.KafkaResetConsumerGroupOffsets).not.toHaveBeenCalled()
  })

  it('deletes the group only after confirmation and reports to the parent', async () => {
    await flush()
    click(button('kafka.group.delete'))
    await flush()
    expect(confirm).toHaveBeenCalledTimes(1)
    expect(mocks.KafkaDeleteConsumerGroups).toHaveBeenCalledWith(`grp-${sessionSeq}`, ['order-consumer'])
    expect(deleted).toHaveBeenCalledTimes(1)

    confirm.mockRejectedValueOnce('cancel')
    click(button('kafka.group.delete'))
    await flush()
    expect(mocks.KafkaDeleteConsumerGroups).toHaveBeenCalledTimes(1)
    expect(deleted).toHaveBeenCalledTimes(1)
  })
})
