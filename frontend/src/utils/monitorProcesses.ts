export interface MonitorProcess {
  pid: number
  ppid?: number
  user?: string
  state?: string
  cpu?: number
  mem?: number
  name?: string
  cmd?: string
  [key: string]: any
}

export type ProcessSortOrder = 'asc' | 'desc'

export interface ProcessSortState {
  prop: string
  order: ProcessSortOrder
}

/** Default row count shown in the compact sidebar Top-processes panel. */
export const TOP_PROCESS_LIMIT = 8

function text(value: unknown): string {
  return value == null ? '' : String(value)
}

/**
 * Filter the full process list by PID, name, user or command line.
 * Matching is case-insensitive and works on the complete dataset, before
 * sorting and lazy paging.
 */
export function filterProcesses(list: MonitorProcess[], query: string): MonitorProcess[] {
  const q = query.trim().toLowerCase()
  if (!q) return list
  return list.filter((p) => {
    return text(p.name).toLowerCase().includes(q) ||
      text(p.user).toLowerCase().includes(q) ||
      text(p.pid).includes(q) ||
      text(p.cmd).toLowerCase().includes(q)
  })
}

function compareValue(a: unknown, b: unknown): number {
  if (typeof a === 'number' && typeof b === 'number') return a - b
  if (typeof a === 'number') {
    const bn = Number(b)
    if (Number.isFinite(bn)) return a - bn
  }
  if (typeof b === 'number') {
    const an = Number(a)
    if (Number.isFinite(an)) return an - b
  }
  return String(a ?? '').localeCompare(String(b ?? ''))
}

/**
 * Sort the complete filtered process list in either direction. Used by the
 * full process table and the process dialog; `prop` may be any process field
 * (numeric fields such as pid/cpu/mem compare numerically, the rest as
 * localized strings — state sorts on its raw value, not the displayed letter).
 */
export function sortProcessList(list: MonitorProcess[], sort: ProcessSortState | null): MonitorProcess[] {
  if (!sort) return [...list]
  const dir = sort.order === 'desc' ? -1 : 1
  return [...list].sort((a, b) => compareValue(a[sort.prop], b[sort.prop]) * dir)
}

/**
 * Sort the Top-processes rows for the sidebar panel. Only descending order is
 * supported: a click always means "biggest first".
 */
export function sortTopProcesses(
  list: MonitorProcess[],
  key: 'cpu' | 'mem',
  limit = TOP_PROCESS_LIMIT,
): MonitorProcess[] {
  const sorted = [...list].sort((a, b) => {
    const av = Number(a[key]) || 0
    const bv = Number(b[key]) || 0
    if (bv !== av) return bv - av
    return (Number(a.pid) || 0) - (Number(b.pid) || 0)
  })
  return limit > 0 ? sorted.slice(0, limit) : sorted
}

/**
 * Extract the compact Top-process list from either the performance payload
 * (payload.topProcesses) or a dedicated topProcesses payload. Returns null
 * when the frame carries no Top data, so unrelated payloads leave the panel
 * untouched.
 */
export function extractTopProcesses(payload: any): MonitorProcess[] | null {
  if (!payload || typeof payload !== 'object') return null
  const candidates = [
    payload.topProcesses,
    payload.processes,
    payload.top_processes,
    payload.list,
  ]
  const isTopType = payload.type === 'topProcesses' || payload.type === 'top_processes'
  const list = isTopType
    ? candidates.find(Array.isArray)
    : (Array.isArray(payload.topProcesses) ? payload.topProcesses : undefined)
  if (!Array.isArray(list)) return null
  return list as MonitorProcess[]
}

/**
 * Merge a fresh full process snapshot by PID, reusing unchanged row objects
 * (and the previous array itself when the frame is identical) so el-table's
 * row-key diff stays cheap and scroll position is preserved.
 */
export function mergeProcessList(prev: MonitorProcess[], next: MonitorProcess[]): MonitorProcess[] {
  if (prev.length !== next.length) return next
  const prevByPid = new Map<number, MonitorProcess>()
  for (const row of prev) prevByPid.set(row.pid, row)
  let changed = false
  const merged = next.map((row, i) => {
    if (prev[i].pid !== row.pid) changed = true
    const old = prevByPid.get(row.pid)
    if (!old) {
      changed = true
      return row
    }
    const keys = Object.keys(old)
    if (keys.length !== Object.keys(row).length || keys.some((k) => old[k] !== row[k])) {
      changed = true
      return row
    }
    return old
  })
  return changed ? merged : prev
}
