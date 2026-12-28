import { describe, expect, it } from 'vitest'
import { extractDiskIO, formatCount, formatNum, formatRate, normalizeDiskIO } from './monitorDisk'

const sample = {
  mountPoint: '/mnt/data',
  source: '/dev/mapper/data',
  device: 'dm-0',
  supported: true,
  readBytesPerSec: 1048576,
  writeBytesPerSec: 2097152,
  readOpsPerSec: 12,
  writeOpsPerSec: 8,
  awaitMs: 1.25,
  aquSz: 0.5,
  utilPct: 42.5,
  inFlight: 2,
  sampleSec: 3,
}

describe('monitor disk I/O helpers', () => {
  it('normalizes the backend diskIO sample fields', () => {
    const parsed = normalizeDiskIO(sample)
    expect(parsed).toMatchObject(sample)
    expect(normalizeDiskIO(null)).toBeNull()
  })

  it('selects the target mount from array, keyed and single-object payloads', () => {
    const other = { ...sample, mountPoint: '/', device: 'sda1' }
    expect(extractDiskIO([other, sample], { mountPoint: '/mnt/data', device: 'dm-0' })?.mountPoint).toBe('/mnt/data')
    expect(extractDiskIO({ '/mnt/data': sample }, { mountPoint: '/mnt/data', device: 'dm-0' })?.mountPoint).toBe('/mnt/data')
    expect(extractDiskIO(sample, { mountPoint: '/mnt/data', device: 'dm-0' })?.utilPct).toBe(42.5)
    expect(extractDiskIO(sample, { mountPoint: '/other', device: 'sdb1' })).toBeNull()
  })

  it('keeps an explicit unsupported sample so the UI can show that state', () => {
    const parsed = extractDiskIO({ mountPoint: '/mnt/nfs', supported: false }, { mountPoint: '/mnt/nfs', device: '' })
    expect(parsed?.supported).toBe(false)
    expect(parsed?.readBytesPerSec).toBeNull()
  })

  it('formats rates and numeric fields with -- for missing values', () => {
    expect(formatRate(1048576)).toBe('1 MB/s')
    expect(formatRate(null)).toBe('--')
    expect(formatNum(1.256)).toBe('1.26')
    expect(formatNum(null)).toBe('--')
    expect(formatCount(2)).toBe('2')
    expect(formatCount(2.5)).toBe('2.50')
  })
})
