export interface DiskIOStats {
  mountPoint: string
  source: string
  device: string
  supported: boolean
  readBytesPerSec: number | null
  writeBytesPerSec: number | null
  readOpsPerSec: number | null
  writeOpsPerSec: number | null
  readAwaitMs: number | null
  writeAwaitMs: number | null
  awaitMs: number | null
  aquSz: number | null
  utilPct: number | null
  inFlight: number | null
  readBytesTotal: number | null
  writeBytesTotal: number | null
  sampleSec: number | null
}

export interface DiskIOTarget {
  mountPoint: string
  device: string
  name?: string
  source?: string
  total?: string
  used?: string
  usage?: number
  fstype?: string
}

function num(value: unknown): number | null {
  if (value == null || value === '') return null
  const n = Number(value)
  return Number.isFinite(n) ? n : null
}

function str(value: unknown): string {
  return value == null ? '-' : String(value)
}

/** Normalize one backend diskIO object into the camelCase field set the UI uses. */
export function normalizeDiskIO(raw: any): DiskIOStats | null {
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return null
  return {
    mountPoint: str(raw.mountPoint ?? raw.mount_point ?? ''),
    source: str(raw.source ?? raw.spec ?? ''),
    device: str(raw.device ?? raw.name ?? ''),
    // Older/incomplete payloads omit supported; a present sample is treated as supported.
    supported: raw.supported !== undefined ? !!raw.supported : true,
    readBytesPerSec: num(raw.readBytesPerSec ?? raw.read_bytes_per_sec),
    writeBytesPerSec: num(raw.writeBytesPerSec ?? raw.write_bytes_per_sec),
    readOpsPerSec: num(raw.readOpsPerSec ?? raw.read_ops_per_sec ?? raw.readIops),
    writeOpsPerSec: num(raw.writeOpsPerSec ?? raw.write_ops_per_sec ?? raw.writeIops),
    readAwaitMs: num(raw.readAwaitMs ?? raw.read_await_ms),
    writeAwaitMs: num(raw.writeAwaitMs ?? raw.write_await_ms),
    awaitMs: num(raw.awaitMs ?? raw.await_ms ?? raw.await),
    aquSz: num(raw.aquSz ?? raw.aqu_sz),
    utilPct: num(raw.utilPct ?? raw.util_pct ?? raw.util),
    inFlight: num(raw.inFlight ?? raw.in_flight),
    readBytesTotal: num(raw.readBytesTotal ?? raw.read_bytes_total),
    writeBytesTotal: num(raw.writeBytesTotal ?? raw.write_bytes_total),
    sampleSec: num(raw.sampleSec ?? raw.sample_sec),
  }
}

function matchesTarget(raw: any, target: DiskIOTarget): boolean {
  if (!target) return true
  const mount = raw?.mountPoint ?? raw?.mount_point ?? ''
  if (target.mountPoint && mount && String(mount) === String(target.mountPoint)) return true
  const targetDev = String(target.device || target.source || target.name || '').trim()
  if (!targetDev) return false
  const devCandidates = [raw?.device, raw?.name, raw?.source, raw?.spec]
    .filter((v) => v != null)
    .map((v) => String(v).trim())
  return devCandidates.some((v) => v === targetDev || v.endsWith('/' + targetDev))
}

/**
 * Pick the I/O sample belonging to the target disk from a diskIO payload.
 * The backend may send one object, an array of per-mount objects, or an
 * object keyed by mount point; all three shapes are accepted.
 */
export function extractDiskIO(raw: any, target?: DiskIOTarget | null): DiskIOStats | null {
  if (!raw || typeof raw !== 'object') return null
  if (Array.isArray(raw)) {
    const hit = target ? raw.find((item) => matchesTarget(item, target)) : raw[0]
    return hit ? normalizeDiskIO(hit) : null
  }
  if (Array.isArray(raw.disks)) {
    const hit = target ? raw.disks.find((item: any) => matchesTarget(item, target)) : raw.disks[0]
    return hit ? normalizeDiskIO(hit) : null
  }
  if (target) {
    if (raw[target.mountPoint] && typeof raw[target.mountPoint] === 'object') {
      return normalizeDiskIO(raw[target.mountPoint])
    }
    if (raw.byMount && raw.byMount[target.mountPoint]) {
      return normalizeDiskIO(raw.byMount[target.mountPoint])
    }
    // A single object without mount point/device metadata is assumed to be the
    // active target's sample.
    const hasIdentity = raw.mountPoint != null || raw.mount_point != null || raw.device != null || raw.source != null
    if (hasIdentity && !matchesTarget(raw, target)) return null
  }
  return normalizeDiskIO(raw)
}

export function formatRate(bytesPerSec: number | null | undefined): string {
  if (bytesPerSec == null || !Number.isFinite(bytesPerSec)) return '--'
  return `${formatBytes(bytesPerSec)}/s`
}

export function formatBytes(bytes: number): string {
  if (!bytes || bytes < 0) return '0 B'
  const k = 1024
  const sizes = ['B', 'KB', 'MB', 'GB', 'TB']
  const i = Math.min(Math.floor(Math.log(bytes) / Math.log(k)), sizes.length - 1)
  return parseFloat((bytes / Math.pow(k, i)).toFixed(1)) + ' ' + sizes[i]
}

export function formatNum(value: number | null | undefined, digits = 2): string {
  if (value == null || !Number.isFinite(value)) return '--'
  return value.toFixed(digits)
}

export function formatCount(value: number | null | undefined): string {
  if (value == null || !Number.isFinite(value)) return '--'
  return Number.isInteger(value) ? String(value) : value.toFixed(2)
}
