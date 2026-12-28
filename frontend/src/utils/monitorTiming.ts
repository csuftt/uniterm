// Shared shape of the per-payload refresh timing the monitor backend attaches
// to performance / processes / topProcesses frames. Every field is optional so
// older frames (and tests) without timing still render a basic refresh state.
export interface MonitorTiming {
  seq?: number
  startedAtMs?: number
  sentAtMs?: number
  remoteMs?: number
  parseMs?: number
  totalMs?: number
  rowCount?: number
  status?: string
  error?: string
}

/** Return the timing object carried by a monitor payload, if any. */
export function extractTiming(payload: any): MonitorTiming | null {
  if (!payload || typeof payload !== 'object' || Array.isArray(payload)) return null
  const raw = payload.timing
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return null
  return { ...raw } as MonitorTiming
}

/** Timing for a frame that arrived without a backend timing block. */
export function fallbackTiming(opts: { rowCount?: number; now?: number; status?: string } = {}): MonitorTiming {
  return {
    status: opts.status ?? 'ok',
    sentAtMs: opts.now ?? Date.now(),
    ...(opts.rowCount != null ? { rowCount: opts.rowCount } : {}),
  }
}

/**
 * Total compute duration of a frame: prefers totalMs and falls back to
 * remoteMs + parseMs so partially populated timing blocks still show a value.
 */
export function timingDurationMs(timing?: MonitorTiming | null): number | null {
  if (!timing) return null
  if (typeof timing.totalMs === 'number' && Number.isFinite(timing.totalMs)) return timing.totalMs
  const parts = [timing.remoteMs, timing.parseMs]
    .filter((v): v is number => typeof v === 'number' && Number.isFinite(v))
  if (parts.length === 0) return null
  return parts.reduce((sum, v) => sum + v, 0)
}

/** Timestamp to label a frame with: sent time first, then start time. */
export function timingTimestamp(timing?: MonitorTiming | null): number | null {
  if (!timing) return null
  const value = timing.sentAtMs ?? timing.startedAtMs
  return typeof value === 'number' && Number.isFinite(value) ? value : null
}

function pad2(value: number): string {
  return value < 10 ? `0${value}` : `${value}`
}

/** Local wall-clock time (HH:mm:ss) of a timing timestamp. */
export function formatTimingTime(ms?: number | null): string {
  if (ms == null || !Number.isFinite(ms)) return '-'
  const d = new Date(ms)
  return `${pad2(d.getHours())}:${pad2(d.getMinutes())}:${pad2(d.getSeconds())}`
}

/** Human-readable duration ("42 ms" / "1.25 s"). */
export function formatTimingMs(ms?: number | null): string {
  if (ms == null || !Number.isFinite(ms)) return '-'
  const value = Math.max(0, ms)
  if (value >= 1000) return `${(value / 1000).toFixed(2)} s`
  return `${Math.round(value)} ms`
}

/** Localized refresh status label. Unknown statuses are shown verbatim. */
export function timingStatusLabel(t: (key: string) => string, timing?: MonitorTiming | null): string {
  const status = timing?.status
  if (!status) return '-'
  if (status === 'ok') return t('monitor.statusOk')
  if (status === 'error') return t('monitor.statusError')
  return status
}
