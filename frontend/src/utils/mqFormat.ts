// Formatters shared by the message-queue panels (Kafka + Pulsar). Rates and
// byte counts arrive as bare numbers from the broker stats; the panels show
// them with the unit the reference admin UIs use.
import { base64ToBytes } from './redisValue'

/** Message rate: two decimals below 1000/s, whole numbers above. */
export function fmtRate(v?: number | null): string {
  if (v == null || Number.isNaN(v)) return '—'
  if (Math.abs(v) >= 1000) return v.toLocaleString(undefined, { maximumFractionDigits: 0 })
  return v.toFixed(2)
}

/** Byte rate with a binary unit suffix ("/s"). */
export function fmtBytesRate(v?: number | null): string {
  if (v == null || Number.isNaN(v)) return '—'
  return `${fmtBytes(v)}/s`
}

/** Byte count with a binary unit (B, KB, MB, GB, TB). */
export function fmtBytes(v?: number | null): string {
  if (v == null || Number.isNaN(v)) return '—'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let val = v
  let i = 0
  while (Math.abs(val) >= 1024 && i < units.length - 1) {
    val /= 1024
    i++
  }
  return `${val.toFixed(i === 0 || val >= 100 ? 0 : 1)} ${units[i]}`
}

/** Count with thousands separators; a null shows as "—". */
export function fmtCount(v?: number | null): string {
  if (v == null || Number.isNaN(v)) return '—'
  return v.toLocaleString()
}

/** Epoch milliseconds as a local date-time; 0/null shows as "—". */
export function fmtTime(ms?: number | null): string {
  if (!ms) return '—'
  return new Date(ms).toLocaleString()
}

/**
 * A broker timestamp. Pulsar reports "connected since" values in several
 * shapes depending on version ("2026-12-13T13:43:29.785+08:00", an ISO UTC
 * string, or epoch milliseconds).
 */
export function fmtBrokerTime(raw?: string | null): string {
  if (!raw) return '—'
  if (/^\d+$/.test(raw)) return fmtTime(Number(raw))
  const ms = Date.parse(raw)
  return Number.isNaN(ms) ? raw : new Date(ms).toLocaleString()
}

/** Renders base64 payload bytes as UTF-8 text (lossy on invalid sequences). */
export function base64ToText(b64?: string | null): string {
  if (!b64) return ''
  return new TextDecoder('utf-8', { fatal: false }).decode(base64ToBytes(b64))
}
