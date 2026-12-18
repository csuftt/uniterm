// @vitest-environment jsdom
// DbClauseInput: syntax-color backdrop (columns / string & numeric values /
// keywords) and single-quote auto-pairing with caret placement.
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createApp, h, nextTick, ref } from 'vue'
import type { App } from 'vue'
import DbClauseInput from './DbClauseInput.vue'

let app: App | undefined
let root: HTMLElement

afterEach(() => {
  app?.unmount()
  app = undefined
  root?.remove()
})

async function mount(initial: string) {
  const value = ref(initial)
  const update = vi.fn((v: string) => { value.value = v })
  root = document.createElement('div')
  document.body.appendChild(root)
  app = createApp({
    render: () => h(DbClauseInput, {
      modelValue: value.value,
      label: 'WHERE',
      columns: [],
      keywords: [],
      'onUpdate:modelValue': update,
    }),
  })
  const vm = app.mount(root)
  await nextTick()
  return {
    input: root.querySelector('input') as HTMLInputElement,
    highlight: root.querySelector('.clause-highlight') as HTMLElement,
    value,
    update,
    state: () => (vm.$ as any).setupState,
  }
}

describe('DbClauseInput highlighting and quote pairing', () => {
  it('colors columns, string values, numbers and keywords', async () => {
    const { highlight } = await mount("account='123456' and created_time<'2026-12-18' limit 10 desc")
    expect(highlight.querySelectorAll('.sql-id').length).toBe(2)
    expect([...highlight.querySelectorAll('.sql-id')].map(el => el.textContent)).toEqual(['account', 'created_time'])
    expect([...highlight.querySelectorAll('.sql-str')].map(el => el.textContent)).toEqual(["'123456'", "'2026-12-18'"])
    expect([...highlight.querySelectorAll('.sql-kw')].map(el => el.textContent)).toEqual(['and', 'limit', 'desc'])
    expect(highlight.querySelector('.sql-num')?.textContent).toBe('10')
    expect(highlight.textContent).toBe("account='123456' and created_time<'2026-12-18' limit 10 desc")
  })

  it("typing ' inserts '' with the caret between the quotes", async () => {
    const { input, update } = await mount('account=')
    input.focus()
    input.setSelectionRange(8, 8)
    const ev = new KeyboardEvent('keydown', { key: "'", bubbles: true, cancelable: true })
    input.dispatchEvent(ev)
    await nextTick()
    expect(ev.defaultPrevented).toBe(true)
    expect(update).toHaveBeenLastCalledWith("account=''")
    expect(input.value).toBe("account=''")
    expect([input.selectionStart, input.selectionEnd]).toEqual([9, 9])
  })

  it("steps over an existing following quote instead of inserting another", async () => {
    const { input, update } = await mount("account=''")
    input.focus()
    input.setSelectionRange(9, 9)
    input.dispatchEvent(new KeyboardEvent('keydown', { key: "'", bubbles: true, cancelable: true }))
    await nextTick()
    expect(update).not.toHaveBeenCalled()
    expect(input.value).toBe("account=''")
    expect([input.selectionStart, input.selectionEnd]).toEqual([10, 10])
  })

  it('wraps selected text in quotes', async () => {
    const { input, update, value } = await mount('Ab')
    input.focus()
    input.setSelectionRange(0, 2)
    input.dispatchEvent(new KeyboardEvent('keydown', { key: "'", bubbles: true, cancelable: true }))
    await nextTick()
    expect(update).toHaveBeenLastCalledWith("'Ab'")
    expect(value.value).toBe("'Ab'")
    expect([input.selectionStart, input.selectionEnd]).toEqual([1, 3])
  })

  it('shows a clear button only while there is text and clears on click', async () => {
    const { input, update, value } = await mount('id=1')
    expect(root.querySelector('.clause-clear-btn')).toBeTruthy()
    ;(root.querySelector('.clause-clear-btn') as HTMLElement).click()
    await nextTick()
    expect(update).toHaveBeenLastCalledWith('')
    expect(value.value).toBe('')
    expect(input.value).toBe('')
    expect(root.querySelector('.clause-clear-btn')).toBeNull()
  })
})
