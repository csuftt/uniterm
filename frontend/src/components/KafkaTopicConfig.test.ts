// @vitest-environment jsdom
// The topic config sub-tab: only topic-level overrides are editable, saving
// an edit (or reverting to the default) goes through incremental alters, and
// every danger-zone operation — purge, delete — fires only after its
// confirmation. Deletion notifies the parent via the `deleted` event.
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, h, nextTick, ref } from 'vue'
import ElementPlus from 'element-plus'
import KafkaTopicConfig from './KafkaTopicConfig.vue'

const { mocks, confirm } = vi.hoisted(() => {
  const mocks: Record<string, ReturnType<typeof vi.fn>> = {}
  for (const name of [
    'KafkaAlterTopicConfig', 'KafkaCreatePartitions', 'KafkaDeleteTopic',
    'KafkaGetTopicConfig', 'KafkaPurgeRecords', 'KafkaRecreateTopic',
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

const CONFIGS = [
  { name: 'cleanup.policy', value: 'delete', isDefault: true, sensitive: false },
  { name: 'retention.ms', value: '604800000', isDefault: false, sensitive: false },
  { name: 'min.insync.replicas', value: '1', isDefault: true, sensitive: false },
]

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
  mocks.KafkaGetTopicConfig.mockResolvedValue(CONFIGS)
  mocks.KafkaAlterTopicConfig.mockResolvedValue(undefined)
  mocks.KafkaCreatePartitions.mockResolvedValue(undefined)
  mocks.KafkaDeleteTopic.mockResolvedValue(undefined)
  mocks.KafkaPurgeRecords.mockResolvedValue(undefined)
  mocks.KafkaRecreateTopic.mockResolvedValue(undefined)

  root = document.createElement('div')
  document.body.appendChild(root)
  deleted = vi.fn()
  const sessionId = ref('')
  app = createApp({
    render: () =>
      h(KafkaTopicConfig, {
        sessionId: sessionId.value,
        topic: 'orders',
        partitions: 3,
        onDeleted: () => deleted(),
      }),
  })
  app.use(ElementPlus)
  app.mount(root)
  sessionId.value = `cfg-${++sessionSeq}`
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

describe('KafkaTopicConfig', () => {
  it('lists only the topic-level overrides, not broker defaults', async () => {
    await flush()
    expect(mocks.KafkaGetTopicConfig).toHaveBeenCalledWith(`cfg-${sessionSeq}`, 'orders')
    expect(rows()).toHaveLength(1)
    expect(text(rows()[0])).toContain('retention.ms')
  })

  it('edits an override inline through an incremental alter', async () => {
    await flush()
    click(button('common.edit', rows()[0]))
    await flush()
    const input = rows()[0].querySelector('.el-input__inner') as HTMLInputElement
    input.value = '3600000'
    input.dispatchEvent(new Event('input', { bubbles: true }))
    await flush()
    click(button('common.save', rows()[0]))
    await flush()
    expect(mocks.KafkaAlterTopicConfig).toHaveBeenCalledWith(`cfg-${sessionSeq}`, 'orders', { 'retention.ms': '3600000' }, [])
  })

  it('reverts an override to the broker default only after confirmation', async () => {
    await flush()
    // Cancel first: the row keeps its override.
    confirm.mockRejectedValueOnce('cancel')
    click(button('kafka.cfg.revert', rows()[0]))
    await flush()
    expect(confirm).toHaveBeenCalledTimes(1)
    expect(mocks.KafkaAlterTopicConfig).not.toHaveBeenCalled()
    expect(rows()).toHaveLength(1)

    // Confirm: the row reverts to default and leaves the overrides table.
    click(button('kafka.cfg.revert', rows()[0]))
    await flush()
    expect(mocks.KafkaAlterTopicConfig).toHaveBeenCalledWith(`cfg-${sessionSeq}`, 'orders', {}, ['retention.ms'])
    expect(rows()).toHaveLength(0)
  })

  it('adds a new override for a config still on its default', async () => {
    await flush()
    const inputs = [...root.querySelectorAll('.ktc-add .el-input__inner')] as HTMLInputElement[]
    inputs[0].value = 'max.message.bytes'
    inputs[0].dispatchEvent(new Event('input', { bubbles: true }))
    inputs[1].value = '1048576'
    inputs[1].dispatchEvent(new Event('input', { bubbles: true }))
    await flush()
    click(button('kafka.cfg.add'))
    await flush()
    expect(mocks.KafkaAlterTopicConfig).toHaveBeenCalledWith(`cfg-${sessionSeq}`, 'orders', { 'max.message.bytes': '1048576' }, [])
    // The new override joins the table after the existing one.
    expect(rows()).toHaveLength(2)
    expect(text(rows()[1])).toContain('max.message.bytes')
  })

  it('purges messages only after the danger confirmation', async () => {
    await flush()
    click(button('kafka.cfg.purge'))
    await flush()
    expect(confirm).toHaveBeenCalledTimes(1)
    expect(mocks.KafkaPurgeRecords).toHaveBeenCalledWith(`cfg-${sessionSeq}`, 'orders')

    confirm.mockRejectedValueOnce('cancel')
    click(button('kafka.cfg.purge'))
    await flush()
    expect(mocks.KafkaPurgeRecords).toHaveBeenCalledTimes(1)
  })

  it('deletes the topic after confirmation and tells the parent', async () => {
    await flush()
    click(button('kafka.cfg.delete'))
    await flush()
    expect(mocks.KafkaDeleteTopic).toHaveBeenCalledWith(`cfg-${sessionSeq}`, 'orders')
    expect(deleted).toHaveBeenCalledTimes(1)
  })
})
