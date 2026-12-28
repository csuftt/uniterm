// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, h, nextTick } from 'vue'
import ProcessCommandCell from './ProcessCommandCell.vue'

const { copied, copyError } = vi.hoisted(() => ({ copied: vi.fn(), copyError: vi.fn() }))
vi.mock('../i18n', () => ({ t: (key: string) => key, useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('../services/message', () => ({ msg: { success: copied, error: copyError, warning: vi.fn() } }))

function rect(left: number, top: number, width: number, height: number): DOMRect {
  return {
    x: left, y: top, left, top, width, height, right: left + width, bottom: top + height,
    toJSON: () => ({}),
  } as DOMRect
}

let app: ReturnType<typeof createApp> | undefined
let triggerRect = rect(20, 20, 80, 20)
let tipHeight = 120
let originalRect: typeof HTMLElement.prototype.getBoundingClientRect

beforeEach(() => {
  vi.useFakeTimers()
  originalRect = HTMLElement.prototype.getBoundingClientRect
  vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
    if (this.classList.contains('process-cmd-trigger')) return triggerRect
    if (this.classList.contains('process-cmd-tip')) return rect(0, 0, 300, tipHeight)
    return originalRect.call(this)
  })
  Object.defineProperty(window, 'innerWidth', { value: 1024, configurable: true })
  Object.defineProperty(window, 'innerHeight', { value: 768, configurable: true })
  Object.defineProperty(navigator, 'clipboard', {
    value: { writeText: vi.fn().mockResolvedValue(undefined) },
    configurable: true,
  })
  copied.mockReset()
  copyError.mockReset()
})

afterEach(() => {
  app?.unmount()
  app = undefined
  vi.clearAllTimers()
  vi.useRealTimers()
  vi.restoreAllMocks()
  document.body.innerHTML = ''
})

async function mountCell(text: string, onDetail = vi.fn()) {
  const root = document.createElement('div')
  document.body.appendChild(root)
  app = createApp({
    setup() {
      return () => h(ProcessCommandCell, { text, row: { pid: 7 }, onOpenDetail: onDetail })
    },
  })
  app.mount(root)
  await nextTick()
  return { root, onDetail }
}

async function hover(root: HTMLElement) {
  const trigger = root.querySelector('.process-cmd-trigger') as HTMLElement
  trigger.dispatchEvent(new MouseEvent('mouseenter', { bubbles: true }))
  await vi.advanceTimersByTimeAsync(1000)
  await nextTick()
  await nextTick()
  return document.body.querySelector('.process-cmd-tip') as HTMLElement
}

describe('ProcessCommandCell tooltip', () => {
  it('waits about 1 second on hover and cancels if the pointer leaves early', async () => {
    const { root } = await mountCell('delayed-command')
    const trigger = root.querySelector('.process-cmd-trigger') as HTMLElement
    trigger.dispatchEvent(new MouseEvent('mouseenter', { bubbles: true }))
    await vi.advanceTimersByTimeAsync(900)
    await nextTick()
    expect(document.body.querySelector('.process-cmd-tip')).toBeNull()

    // Leaving before the delay cancels the pending tooltip.
    trigger.dispatchEvent(new MouseEvent('mouseleave', { bubbles: true }))
    await vi.advanceTimersByTimeAsync(400)
    await nextTick()
    expect(document.body.querySelector('.process-cmd-tip')).toBeNull()

    trigger.dispatchEvent(new MouseEvent('mouseenter', { bubbles: true }))
    await vi.advanceTimersByTimeAsync(1000)
    await nextTick()
    await nextTick()
    expect(document.body.querySelector('.process-cmd-tip')).toBeTruthy()
  })

  it('shows the complete long command including an unbroken token and is scrollable/copyable', async () => {
    const token = 'x'.repeat(400)
    const text = `java -jar /opt/app.jar --very-long-option=${token} --flag=value`
    const { root, onDetail } = await mountCell(text)
    const tip = await hover(root)
    expect(tip).toBeTruthy()
    expect(tip.textContent).toContain(token)
    expect(tip.querySelector('.process-cmd-tip-body')?.textContent).toBe(text)

    const buttons = tip.querySelectorAll('.process-cmd-tip-btn') as NodeListOf<HTMLButtonElement>
    expect(buttons).toHaveLength(2)
    buttons[0].click()
    await nextTick()
    expect(navigator.clipboard.writeText).toHaveBeenCalledWith(text)
    expect(copied).toHaveBeenCalled()

    buttons[1].click()
    await nextTick()
    expect(onDetail).toHaveBeenCalledWith({ pid: 7 })
    expect(document.body.querySelector('.process-cmd-tip')).toBeNull()
  })

  it('clamps to the right/bottom edge and adapts to small viewports', async () => {
    Object.defineProperty(window, 'innerWidth', { value: 500, configurable: true })
    Object.defineProperty(window, 'innerHeight', { value: 400, configurable: true })
    triggerRect = rect(470, 380, 20, 16)
    tipHeight = 700
    const { root } = await mountCell('very-long-command')
    const tip = await hover(root)
    const style = tip.style
    expect(parseFloat(style.width)).toBeLessThanOrEqual(500 - 16)
    expect(parseFloat(style.maxWidth)).toBe(484)
    expect(parseFloat(style.maxHeight)).toBe(384)
    expect(parseFloat(style.left)).toBeGreaterThanOrEqual(8)
    expect(parseFloat(style.left) + parseFloat(style.width)).toBeLessThanOrEqual(500 - 8)
    expect(parseFloat(style.top)).toBeGreaterThanOrEqual(8)
    expect(parseFloat(style.top)).toBeLessThanOrEqual(400 - 8)
  })

  it('uses a bounded width on wide windows and keeps left/top within margins', async () => {
    Object.defineProperty(window, 'innerWidth', { value: 1920, configurable: true })
    Object.defineProperty(window, 'innerHeight', { value: 1080, configurable: true })
    triggerRect = rect(100, 200, 80, 20)
    tipHeight = 150
    const { root } = await mountCell('wide-command')
    const tip = await hover(root)
    expect(parseFloat(tip.style.width)).toBe(672)
    expect(parseFloat(tip.style.left)).toBe(100)
    expect(parseFloat(tip.style.top)).toBeGreaterThanOrEqual(8)
    expect(parseFloat(tip.style.top) + 150).toBeLessThanOrEqual(1080 - 8)
  })
})
