// @vitest-environment jsdom
// GroupTreeItem 行图标回归：合并后侧栏行必须仍走 DbTypeIcon——
// kafka/pulsar 出官方 SVG（dbVendorSvg），ssh 出 lucide 回退，
// 国产库无 SVG 时出字母徽标。防止再被换成上游 connIcon 链。
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { createApp, h, ref } from 'vue'

const { mocks } = vi.hoisted(() => ({
  mocks: {
    isFavorite: vi.fn(() => false),
  },
}))

vi.mock('../../bindings/github.com/ys-ll/uniterm/app', () => ({}))
vi.mock('@wailsio/runtime', () => ({}))
vi.mock('../i18n', () => ({
  useI18n: () => ({ t: (k: string) => k }),
}))
vi.mock('../stores/favoriteStore', () => ({
  useFavoriteStore: () => ({ isFavorite: mocks.isFavorite, toggle: vi.fn() }),
}))
vi.mock('../stores/settingsStore', () => ({
  useSettingsStore: () => ({ settings: { hostListMenuStyle: 'rightclick' } }),
}))

import GroupTreeItem from '../components/GroupTreeItem.vue'
import ElementPlus from 'element-plus'

function makeConn(over: Record<string, any>) {
  return {
    id: over.id, name: over.name, type: over.type, dbType: over.dbType,
    host: '10.0.0.1', port: 22, user: 'root',
  } as any
}

function mountTree(conns: any[]) {
  const root = document.createElement('div')
  document.body.appendChild(root)
  const app = createApp({
    setup() {
      return () => h(GroupTreeItem, {
        node: {
          group: { id: 'g1', name: '分组' },
          depth: 0,
          children: [],
          connections: conns,
        },
        depth: 0,
      } as any)
    },
  })
  app.use(ElementPlus)
  app.provide('expandedGroups', new Set(['g1']))
  app.provide('selectedIds', new Set<string>())
  app.provide('focusedId', ref(''))
  app.provide('openPanelConnIds', new Set<string>())
  app.provide('dragOverGroupId', ref(''))
  app.provide('dropIndicator', ref<any>(null))
  app.provide('groupHandlers', {
    onGroupHeaderClick: vi.fn(), onGroupContextMenu: vi.fn(),
    onConnClick: vi.fn(), onConnContextMenu: vi.fn(),
    onConnDragStart: vi.fn(), onFavoriteClick: vi.fn(), onMoreClick: vi.fn(),
  })
  app.provide('utils', {
    connIcon: () => undefined,
    getSubtitle: (c: any) => `${c.host}`,
    t: (k: string) => k,
  })
  app.provide('connRename', null)
  app.mount(root)
  return root
}

describe('GroupTreeItem 行图标（DbTypeIcon 回归）', () => {
  beforeEach(() => {
    mocks.isFavorite.mockReturnValue(false)
  })

  it('kafka 行渲染官方 vendor SVG', () => {
    const root = mountTree([makeConn({ id: 'k1', name: 'sit-log-kafka', type: 'kafka' })])
    const icon = root.querySelector('.conn-icon')
    expect(icon).toBeTruthy()
    expect(icon!.querySelector('.db-type-svg svg')).toBeTruthy()
    root.remove()
  })

  it('pulsar 行渲染官方 vendor SVG', () => {
    const root = mountTree([makeConn({ id: 'p1', name: 'sit-pulsar', type: 'pulsar' })])
    expect(root.querySelector('.conn-icon .db-type-svg svg')).toBeTruthy()
    root.remove()
  })

  it('ssh 行渲染 lucide 回退图标（非空）', () => {
    const root = mountTree([makeConn({ id: 's1', name: 'guoyan-x86-jumper', type: 'ssh' })])
    const icon = root.querySelector('.conn-icon')
    expect(icon).toBeTruthy()
    // lucide 回退：直接渲染 svg（无 .db-type-svg 容器）
    expect(icon!.querySelector('svg')).toBeTruthy()
    root.remove()
  })

  it('mysql 行渲染 vendor SVG', () => {
    const root = mountTree([makeConn({ id: 'm1', name: 'db', type: 'database', dbType: 'mysql' })])
    expect(root.querySelector('.conn-icon .db-type-svg svg')).toBeTruthy()
    root.remove()
  })

  it('达梦 DM 行渲染上游品牌图标（非字母徽标）', () => {
    const root = mountTree([makeConn({ id: 'd1', name: '地保正式数据库', type: 'database', dbType: 'dm' })])
    const icon = root.querySelector('.conn-icon')
    expect(icon!.querySelector('.db-type-svg svg')).toBeTruthy()
    expect(icon!.querySelector('.db-type-badge')).toBeNull()
    root.remove()
  })

  it('金仓 KingbaseES 行渲染上游品牌图标', () => {
    const root = mountTree([makeConn({ id: 'kb1', name: 'kb', type: 'database', dbType: 'kingbase' })])
    expect(root.querySelector('.conn-icon .db-type-svg svg')).toBeTruthy()
    root.remove()
  })
})
