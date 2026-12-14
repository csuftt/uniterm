// @vitest-environment jsdom
// The new-topic dialog: a valid form reaches KafkaCreateTopic (with the
// retention/cleanup overrides folded into the config map), while invalid
// names or retention values block the submit before any binding call.
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, h, nextTick, ref } from 'vue'
import ElementPlus from 'element-plus'
import KafkaCreateTopic from './KafkaCreateTopic.vue'

const { mocks } = vi.hoisted(() => {
  const mocks: Record<string, ReturnType<typeof vi.fn>> = {}
  mocks.KafkaCreateTopic = vi.fn()
  return { mocks }
})

vi.mock('../../bindings/github.com/ys-ll/uniterm/app', () => ({ ...mocks }))
vi.mock('../i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

beforeAll(() => {
  ;(globalThis as any).ResizeObserver = class { observe() {} unobserve() {} disconnect() {} }
  ;(globalThis as any).matchMedia = () => ({ matches: false, addEventListener() {}, removeEventListener() {} })
})

let app: ReturnType<typeof createApp> | null = null
let root: HTMLElement
let visible: ReturnType<typeof ref<boolean>>

beforeEach(() => {
  mocks.KafkaCreateTopic.mockReset()
  mocks.KafkaCreateTopic.mockResolvedValue(undefined)
  root = document.createElement('div')
  document.body.appendChild(root)
  visible = ref(false)
  app = createApp({
    render: () => h(KafkaCreateTopic, { sessionId: 's1', visible: visible.value, 'onUpdate:visible': (v: boolean) => (visible.value = v) }),
  })
  app.use(ElementPlus)
  app.mount(root)
  visible.value = true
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
const dialog = () => document.querySelector('.el-dialog')
const button = (label: string, scope: ParentNode = document.body) =>
  [...scope.querySelectorAll('button')].find(el => text(el) === label)!
const nameInput = () => dialog()?.querySelector('.kct-form .kct-field .el-input__inner') as HTMLInputElement
const errors = () => [...(dialog()?.querySelectorAll('.kct-error') ?? [])].map(text)

async function type(input: HTMLInputElement, value: string) {
  input.value = value
  input.dispatchEvent(new Event('input', { bubbles: true }))
  await flush()
}

describe('KafkaCreateTopic', () => {
  it('opens with an empty form and creates a plain topic', async () => {
    await flush()
    expect(dialog()).toBeTruthy()
    await type(nameInput(), 'orders-events')
    click(button('kafka.create.submit'))
    await flush()
    expect(mocks.KafkaCreateTopic).toHaveBeenCalledWith('s1', 'orders-events', 1, 1, {})
    // A successful create closes the dialog.
    expect(visible.value).toBe(false)
  })

  it('folds non-default fields into the config map', async () => {
    await flush()
    await type(nameInput(), 'logs')
    const retention = (dialog()?.querySelectorAll('.kct-form > .kct-field .el-input__inner')[1] ?? null) as HTMLInputElement
    await type(retention, '604800000')
    click(button('kafka.create.submit'))
    await flush()
    expect(mocks.KafkaCreateTopic).toHaveBeenCalledWith('s1', 'logs', 1, 1, { 'retention.ms': '604800000' })
  })

  it('rejects invalid topic names before calling the backend', async () => {
    await flush()
    await type(nameInput(), 'bad name!')
    expect(errors()).toContain('kafka.create.nameInvalid')
    click(button('kafka.create.submit'))
    await flush()
    expect(mocks.KafkaCreateTopic).not.toHaveBeenCalled()
  })

  it('rejects a non-numeric retention value', async () => {
    await flush()
    await type(nameInput(), 'logs')
    const retention = (dialog()?.querySelectorAll('.kct-form > .kct-field .el-input__inner')[1] ?? null) as HTMLInputElement
    await type(retention, 'seven days')
    expect(errors()).toContain('kafka.create.retentionInvalid')
    click(button('kafka.create.submit'))
    await flush()
    expect(mocks.KafkaCreateTopic).not.toHaveBeenCalled()
  })

  it('reports broker errors in the footer and keeps the dialog open', async () => {
    mocks.KafkaCreateTopic.mockRejectedValueOnce(new Error('TOPIC_ALREADY_EXISTS'))
    await flush()
    await type(nameInput(), 'dup')
    click(button('kafka.create.submit'))
    await flush()
    expect(errors().some(e => e.includes('TOPIC_ALREADY_EXISTS'))).toBe(true)
    expect(visible.value).toBe(true)
  })
})
