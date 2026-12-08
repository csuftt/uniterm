// @vitest-environment jsdom
// The management tab's page (services/manageAgent.ts is the logic behind it):
// example requests go to the AI composer, the entries open their settings,
// and the change log follows the Go side's "mgmt:changed" events.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, nextTick } from 'vue'
import { createPinia, setActivePinia } from 'pinia'
import { ElIcon } from 'element-plus'
import ManagementTabContent from './ManagementTabContent.vue'

type Handler = (ev: { data: unknown }) => void

// The Wails event bus, reduced to what this page listens to.
const { handlers } = vi.hoisted(() => ({ handlers: {} as Record<string, Handler> }))
vi.mock('@wailsio/runtime', () => ({
  Events: {
    On: vi.fn((name: string, cb: Handler) => {
      handlers[name] = cb
      return () => {}
    }),
  },
}))
// Keys stand in for their translations, except the verbs the change log maps.
const VERBS: Record<string, string> = { 'manage.verb.create': '新建', 'manage.verb.delete': '删除' }
vi.mock('../i18n', () => ({
  useI18n: () => ({ t: (key: string) => VERBS[key] ?? key }),
}))

let app: ReturnType<typeof createApp> | undefined

beforeEach(() => {
  setActivePinia(createPinia())
})

afterEach(() => {
  app?.unmount()
  app = undefined
  document.body.innerHTML = ''
})

async function mountPage() {
  const root = document.createElement('div')
  document.body.appendChild(root)
  const emitted: { newConnection: number; openSettings: string[] } = { newConnection: 0, openSettings: [] }
  app = createApp(ManagementTabContent, {
    onNewConnection: () => { emitted.newConnection++ },
    onOpenSettings: (category: string) => { emitted.openSettings.push(category) },
  })
  app.component('ElIcon', ElIcon)
  app.mount(root)
  await nextTick()
  return { root, emitted }
}

function chips(section: Element): HTMLButtonElement[] {
  return [...section.querySelectorAll<HTMLButtonElement>('.manage-chip')]
}

function emitChange(change: unknown) {
  handlers['mgmt:changed']({ data: change })
}

describe('ManagementTabContent', () => {
  it('offers the example requests, the new-connection entry and the settings entries', async () => {
    const { root } = await mountPage()
    const sections = [...root.querySelectorAll('.manage-section')]
    const text = (section: Element) => chips(section).map(chip => chip.textContent?.trim())
    expect(sections.map(section => section.querySelector('.manage-section-title')?.textContent?.trim())).toEqual([
      'manage.sectionExamples',
      'manage.sectionEntries',
      'manage.sectionChanges',
    ])
    expect(text(sections[0])).toEqual([
      'manage.example.overview',
      'manage.example.create',
      'manage.example.quick',
      'manage.example.move',
      'manage.example.audit',
    ])
    expect(text(sections[1])).toEqual(['header.newConnection', 'settings.identities', 'settings.proxies', 'settings.tunnels'])
  })

  it('puts a clicked example into the AI composer', async () => {
    const { root } = await mountPage()
    const asked: string[] = []
    const onAsk = (e: Event) => asked.push((e as CustomEvent).detail)
    window.addEventListener('ai:ask', onAsk)
    try {
      chips(root.querySelectorAll('.manage-section')[0]).forEach(chip => chip.click())
      expect(asked).toEqual([
        'manage.example.overview',
        'manage.example.create',
        'manage.example.quick',
        'manage.example.move',
        'manage.example.audit',
      ])
    } finally {
      window.removeEventListener('ai:ask', onAsk)
    }
  })

  it('emits what its entries stand for', async () => {
    const { root, emitted } = await mountPage()
    const entries = chips(root.querySelectorAll('.manage-section')[1])
    entries[0].click()
    entries[2].click()
    expect(emitted).toEqual({ newConnection: 1, openSettings: ['proxies'] })
  })

  it('logs what the AI changed, newest first, deletions marked, and clears on request', async () => {
    const { root } = await mountPage()
    expect(root.querySelector('.manage-empty')?.textContent).toBe('manage.noChanges')
    expect(root.querySelector('.manage-clear')).toBeNull()

    emitChange({ time: '2026-12-07T23:00:00', tool: 'create_connections', summary: 'created connections: web-1, db-1' })
    emitChange({ time: '2026-12-07T23:00:05', tool: 'delete_connections', summary: 'deleted connections: old', target: 'old' })
    emitChange(null)
    await nextTick()

    const rows = [...root.querySelectorAll('.manage-change')]
    expect(rows.map(row => row.querySelector('.manage-change-verb')?.textContent)).toEqual(['删除', '新建'])
    expect(rows.map(row => row.querySelector('.manage-change-detail')?.textContent)).toEqual(['old', 'web-1, db-1'])
    expect(rows[0].querySelector('.manage-change-time')?.textContent).toBe('23:00:05')
    expect(rows[0].querySelector('.manage-change-verb')?.classList.contains('danger')).toBe(true)
    expect(rows[1].querySelector('.manage-change-verb')?.classList.contains('danger')).toBe(false)
    expect(root.querySelector('.manage-empty')).toBeNull()

    ;(root.querySelector('.manage-clear') as HTMLElement).click()
    await nextTick()
    expect(root.querySelector('.manage-change')).toBeNull()
    expect(root.querySelector('.manage-empty')?.textContent).toBe('manage.noChanges')
  })

  it('falls back to the tool name for a verb it has no translation for', async () => {
    const { root } = await mountPage()
    emitChange({ time: '2026-12-07T23:00:00', tool: 'archive_connections', summary: 'archived connections: web-1' })
    await nextTick()
    expect(root.querySelector('.manage-change-verb')?.textContent).toBe('archive_connections')
    expect(root.querySelector('.manage-change-detail')?.textContent).toBe('web-1')
  })

  it('keeps the newest 200 changes', async () => {
    const { root } = await mountPage()
    for (let i = 0; i < 201; i++) {
      emitChange({ time: '2026-12-07T23:00:00', tool: 'create_group', summary: `created folder: f${i}` })
    }
    await nextTick()
    const rows = [...root.querySelectorAll('.manage-change-detail')]
    expect(rows).toHaveLength(200)
    expect(rows[0].textContent).toBe('f200')
    expect(rows[199].textContent).toBe('f1')
  })
})
