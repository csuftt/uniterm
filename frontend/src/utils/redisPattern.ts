// Redis search pattern translation (Another-Redis-Desktop style): plain
// text searches by containment so users never type asterisks; `$` anchors
// the ends — `$kw` prefix, `kw$` suffix, `$kw$` exact. Explicit globs
// (* ? […) pass through untouched for power users.
export function normalizeRedisPattern(input: string): string {
  let t = (input ?? '').trim()
  if (!t || t === '*') return '*'
  if (/[*?\[]/.test(t)) return t
  let head = false
  let tail = false
  if (t.startsWith('$')) {
    head = true
    t = t.slice(1)
  }
  if (t.endsWith('$')) {
    tail = true
    t = t.slice(0, -1)
  }
  if (!t) return '*'
  return `${head ? '' : '*'}${t}${tail ? '' : '*'}`
}
