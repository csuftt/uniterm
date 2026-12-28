import { describe, expect, it } from 'vitest'
import {
  extractTiming,
  fallbackTiming,
  formatTimingMs,
  formatTimingTime,
  timingDurationMs,
  timingStatusLabel,
  timingTimestamp,
} from './monitorTiming'

describe('monitor timing helpers', () => {
  it('extracts timing blocks and ignores non-object payloads', () => {
    const timing = { seq: 3, sentAtMs: 1000, totalMs: 25, status: 'ok' }
    expect(extractTiming({ type: 'processes', timing })).toEqual(timing)
    expect(extractTiming({ type: 'processes' })).toBeNull()
    expect(extractTiming({ timing: null })).toBeNull()
    expect(extractTiming(null)).toBeNull()
    expect(extractTiming({ timing: [] })).toBeNull()
  })

  it('derives duration from totalMs or remote+parse and computes a fallback', () => {
    expect(timingDurationMs({ totalMs: 42, remoteMs: 10, parseMs: 2 })).toBe(42)
    expect(timingDurationMs({ remoteMs: 10, parseMs: 2 })).toBe(12)
    expect(timingDurationMs({})).toBeNull()
    expect(timingDurationMs(null)).toBeNull()

    const synthetic = fallbackTiming({ rowCount: 4, now: 12345 })
    expect(synthetic).toEqual({ status: 'ok', sentAtMs: 12345, rowCount: 4 })
  })

  it('formats timestamps, durations and localized status labels', () => {
    const ms = new Date(2026, 0, 2, 3, 4, 5).getTime()
    expect(formatTimingTime(ms)).toBe('03:04:05')
    expect(formatTimingTime(undefined)).toBe('-')
    expect(formatTimingMs(42.4)).toBe('42 ms')
    expect(formatTimingMs(1500)).toBe('1.50 s')
    expect(formatTimingMs(null)).toBe('-')
    expect(timingTimestamp({ sentAtMs: 10, startedAtMs: 5 })).toBe(10)
    expect(timingTimestamp({ startedAtMs: 5 })).toBe(5)
    expect(timingTimestamp(null)).toBeNull()

    const t = (key: string) => key
    expect(timingStatusLabel(t, { status: 'ok' })).toBe('monitor.statusOk')
    expect(timingStatusLabel(t, { status: 'error' })).toBe('monitor.statusError')
    expect(timingStatusLabel(t, { status: 'degraded' })).toBe('degraded')
    expect(timingStatusLabel(t, null)).toBe('-')
  })
})
