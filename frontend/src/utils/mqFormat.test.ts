import { describe, expect, it } from 'vitest'
import { base64ToText, fmtBrokerTime, fmtBytes, fmtBytesRate, fmtCount, fmtRate, fmtTime } from './mqFormat'
import { bytesToBase64, utf8Bytes } from './redisValue'

describe('mqFormat', () => {
  it('formats message rates', () => {
    expect(fmtRate(undefined)).toBe('—')
    expect(fmtRate(2.875)).toBe('2.88')
    expect(fmtRate(0)).toBe('0.00')
    expect(fmtRate(1500.4)).toBe((1500.4).toLocaleString(undefined, { maximumFractionDigits: 0 }))
  })

  it('formats byte counts with a binary unit', () => {
    expect(fmtBytes(undefined)).toBe('—')
    expect(fmtBytes(0)).toBe('0 B')
    expect(fmtBytes(1024)).toBe('1.0 KB')
    expect(fmtBytes(1536)).toBe('1.5 KB')
    expect(fmtBytes(15 * 1024 * 1024)).toBe('15.0 MB')
    // Three-digit values drop the decimal: "300 MB", not "300.0 MB".
    expect(fmtBytes(300 * 1024 * 1024)).toBe('300 MB')
    expect(fmtBytes(2 * 1024 ** 3)).toBe('2.0 GB')
  })

  it('formats byte rates', () => {
    expect(fmtBytesRate(undefined)).toBe('—')
    expect(fmtBytesRate(1258.2912)).toBe('1.2 KB/s')
  })

  it('formats counts and times', () => {
    expect(fmtCount(null)).toBe('—')
    expect(fmtCount(1234567)).toBe((1234567).toLocaleString())
    expect(fmtTime(0)).toBe('—')
    expect(fmtTime(1700000000000)).toBe(new Date(1700000000000).toLocaleString())
  })

  it('reads broker timestamps in every shape they arrive in', () => {
    expect(fmtBrokerTime('')).toBe('—')
    const ms = Date.parse('2026-12-13T13:43:29.785+08:00')
    expect(fmtBrokerTime('2026-12-13T13:43:29.785+08:00')).toBe(new Date(ms).toLocaleString())
    expect(fmtBrokerTime(String(ms))).toBe(new Date(ms).toLocaleString())
    expect(fmtBrokerTime('not a time')).toBe('not a time')
  })

  it('decodes base64 payload bytes as UTF-8 text', () => {
    expect(base64ToText('')).toBe('')
    expect(base64ToText(undefined)).toBe('')
    expect(base64ToText(bytesToBase64(utf8Bytes('{"a":1}')))).toBe('{"a":1}')
    expect(base64ToText(bytesToBase64(utf8Bytes('中文消息')))).toBe('中文消息')
  })
})
