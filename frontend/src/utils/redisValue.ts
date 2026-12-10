// Redis value display formatters, ported from Another Redis Desktop
// Manager's util.js (bufToHex / xToBuffer / base64 pairs) to keep the
// viewer behaviour identical: Hex view shows printable bytes as-is and
// everything else as \xNN escapes; Base64 is UTF-8 both ways.

export function utf8Bytes(str: string): Uint8Array {
  return new TextEncoder().encode(str)
}

// bufToHex: printable ASCII stays literal; every other byte becomes \xNN.
export function bufToHex(bytes: Uint8Array): string {
  let out = ''
  for (const b of bytes) {
    if (b >= 32 && b <= 126) {
      out += String.fromCharCode(b)
    } else {
      out += `\\x${b.toString(16).padStart(2, '0')}`
    }
  }
  return out
}

// hexToBytes parses a \xNN-escaped display string back to raw text
// (ARDM's xToBuffer); plain characters contribute their UTF-8 bytes.
export function hexToBytes(display: string): Uint8Array {
  const bytes: number[] = []
  let i = 0
  while (i < display.length) {
    if (display[i] === '\\' && display[i + 1] === 'x') {
      const hex = display.slice(i + 2, i + 4)
      const parsed = parseInt(hex, 16)
      if (!Number.isNaN(parsed)) {
        bytes.push(parsed)
        i += 4
        continue
      }
    }
    bytes.push(...utf8Bytes(display[i]))
    i++
  }
  return new Uint8Array(bytes)
}

export function bytesToBase64(bytes: Uint8Array): string {
  let binary = ''
  for (const b of bytes) binary += String.fromCharCode(b)
  return btoa(binary)
}

export function base64ToBytes(b64: string): Uint8Array {
  const binary = atob(b64.trim())
  const bytes = new Uint8Array(binary.length)
  for (let i = 0; i < binary.length; i++) bytes[i] = binary.charCodeAt(i)
  return bytes
}

// isJsonText reports whether the value parses as JSON (object/array/number/
// string literal all count, mirroring JSON.parse validity).
export function isJsonText(value: string): boolean {
  if (!value) return false
  const t = value.trim()
  if (!t) return false
  try {
    JSON.parse(t)
    return true
  } catch {
    return false
  }
}

// prettyJson pretty-prints a valid JSON value; invalid input returns null.
export function prettyJson(value: string): string | null {
  try {
    return JSON.stringify(JSON.parse(value), null, 2)
  } catch {
    return null
  }
}

export function formatByteSize(n: number): string {
  if (n < 1024) return `${n} B`
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`
  return `${(n / 1024 / 1024).toFixed(2)} MB`
}
