// Path helpers for the files sidebar's directory tree.
//
// The tree navigates the same paths as the file list: POSIX absolute paths
// ("/data/file") for remote hosts and drive-first paths ("C:/Users/x") for
// the local/WSL companion. Kept free of Vue/Pinia imports so it stays easy to
// unit test.

/** Join a directory path and a child entry name the way the file list does. */
export function fileTreeChildPath(parent: string, name: string): string {
  // Drive entries appear at the listing root as "C:" — they are absolute
  // already, joining them under "/" would produce "/C:".
  if (/^[A-Za-z]:$/.test(name)) return name
  const child = name.replace(/^\/+/, '')
  if (!parent || parent === '/') return '/' + child
  return parent.replace(/\/+$/, '') + '/' + child
}

/**
 * Ancestor directories of `path`, root first, excluding `path` itself.
 * Loading each of these is what makes the current directory visible in the
 * tree: for "/data/file" → ["/", "/data"]; for "C:/Users/x" →
 * ["/", "C:", "C:/Users"].
 */
export function fileTreeAncestors(path: string): string[] {
  const norm = (path || '').replace(/\\/g, '/')
  if (!norm) return []

  if (/^[A-Za-z]:/.test(norm)) {
    const parts = norm.split('/').filter(Boolean) // ["C:", "Users", "x"]
    if (parts.length <= 1) return ['/']
    const out = ['/']
    let acc = parts[0]
    for (let i = 1; i < parts.length - 1; i++) {
      out.push(acc)
      acc += '/' + parts[i]
    }
    out.push(acc)
    return out
  }

  if (norm.startsWith('/')) {
    const parts = norm.split('/').filter(Boolean)
    if (parts.length === 0) return []
    const out = ['/']
    let acc = ''
    for (let i = 0; i < parts.length - 1; i++) {
      acc += '/' + parts[i]
      out.push(acc)
    }
    return out
  }

  return []
}