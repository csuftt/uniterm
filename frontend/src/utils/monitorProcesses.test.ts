import { describe, expect, it } from 'vitest'
import {
  extractTopProcesses,
  filterProcesses,
  mergeProcessList,
  sortProcessList,
  sortTopProcesses,
  type MonitorProcess,
} from './monitorProcesses'

const rows: MonitorProcess[] = [
  { pid: 1, name: 'systemd', user: 'root', state: 'Ss', cpu: 0.1, mem: 0.4, cmd: '/sbin/init splash' },
  { pid: 20, name: 'nginx', user: 'www-data', state: 'S', cpu: 4.5, mem: 12.0, cmd: 'nginx: worker process --conf /etc/nginx/nginx.conf' },
  { pid: 300, name: 'java', user: 'app', state: 'Sl', cpu: 55.2, mem: 30.5, cmd: 'java -jar app.jar --password secret' },
]

describe('monitor process helpers', () => {
  it('searches name, user, pid and command line case-insensitively', () => {
    expect(filterProcesses(rows, 'NGINX').map(p => p.pid)).toEqual([20])
    expect(filterProcesses(rows, 'app').map(p => p.pid)).toEqual([300])
    expect(filterProcesses(rows, '30').map(p => p.pid)).toEqual([300])
    expect(filterProcesses(rows, '--conf').map(p => p.pid)).toEqual([20])
    expect(filterProcesses(rows, '  ')).toBe(rows)
  })

  it('sorts the full list in both directions on numeric and raw string fields', () => {
    expect(sortProcessList(rows, { prop: 'cpu', order: 'desc' }).map(p => p.pid)).toEqual([300, 20, 1])
    expect(sortProcessList(rows, { prop: 'cpu', order: 'asc' }).map(p => p.pid)).toEqual([1, 20, 300])
    expect(sortProcessList(rows, { prop: 'state', order: 'asc' }).map(p => p.state)).toEqual(['S', 'Sl', 'Ss'])
    expect(sortProcessList(rows, { prop: 'cmd', order: 'desc' })[0].pid).toBe(20)
    expect(sortProcessList(rows, null).map(p => p.pid)).toEqual([1, 20, 300])
  })

  it('sorts the sidebar top processes descending only and caps the row count', () => {
    expect(sortTopProcesses(rows, 'cpu', 2).map(p => p.pid)).toEqual([300, 20])
    expect(sortTopProcesses(rows, 'mem', 2).map(p => p.pid)).toEqual([300, 20])
    expect(sortTopProcesses(rows, 'mem', 2).map(p => p.mem)).toEqual([30.5, 12.0])
    // Clicking a header again never produces an ascending order.
    expect(sortTopProcesses(rows, 'cpu', 3).map(p => p.cpu)).toEqual([55.2, 4.5, 0.1])
  })

  it('extracts topProcesses from performance or standalone payloads', () => {
    expect(extractTopProcesses({ type: 'performance', topProcesses: rows })).toEqual(rows)
    expect(extractTopProcesses({ type: 'topProcesses', topProcesses: rows })).toEqual(rows)
    expect(extractTopProcesses({ type: 'topProcesses', processes: rows })).toEqual(rows)
    expect(extractTopProcesses({ type: 'performance', cpu: {} })).toBeNull()
    expect(extractTopProcesses(null)).toBeNull()
  })

  it('reuses unchanged process rows when merging a new snapshot', () => {
    const first = mergeProcessList([], rows)
    expect(first).toBe(rows)
    const same = mergeProcessList(first, rows.map(r => ({ ...r })))
    expect(same).toBe(first)
    const changed = mergeProcessList(first, [{ ...rows[0], cpu: 9.9 }, rows[1], rows[2]])
    expect(changed[0].cpu).toBe(9.9)
    expect(changed[1]).toBe(rows[1])
  })
})
