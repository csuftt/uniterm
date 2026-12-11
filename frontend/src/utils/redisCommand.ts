// Redis-cli style command tokenizer for the console: whitespace-separated
// words, single/double quoted strings group words, a backslash escapes the
// next character (\n \r \t \a \b, \xHH, and \\ \" \' are decoded; inside
// single quotes the backslash is literal, as in redis-cli).

const HEX_ESCAPE = /^\\x([0-9a-fA-F]{2})/

function bytesToText(bytes: number[]): string {
  // A valid UTF-8 sequence decodes to its characters; anything else (binary
  // data) keeps one character per byte.
  const u8 = new Uint8Array(bytes)
  try {
    return new TextDecoder('utf-8', { fatal: true }).decode(u8)
  } catch {
    let out = ''
    for (let i = 0; i < u8.length; i += 0x8000) {
      out += String.fromCharCode(...u8.subarray(i, i + 0x8000))
    }
    return out
  }
}

// decodeEscapeRun handles the escape whose backslash is at line[start];
// start points at the escaped character. Returns the decoded text and the
// index right after the escape.
function decodeEscapeRun(line: string, start: number): { text: string; next: number } {
  const c = line[start]
  const simple: Record<string, string> = { n: '\n', r: '\r', t: '\t', a: '\x07', b: '\x08' }
  if (simple[c]) return { text: simple[c], next: start + 1 }
  if (c === 'x') {
    // Collect the whole run of consecutive \xHH escapes as ONE byte string,
    // so a UTF-8 sequence split across escapes decodes to a single character.
    const bytes: number[] = []
    let pos = start - 1
    for (;;) {
      const m = HEX_ESCAPE.exec(line.slice(pos, pos + 4))
      if (!m) break
      bytes.push(parseInt(m[1], 16))
      pos += 4
    }
    if (bytes.length > 0) return { text: bytesToText(bytes), next: pos }
  }
  // \\ \" \' and anything else: the character itself (a trailing lone
  // backslash is dropped).
  return { text: c ?? '', next: start + 1 }
}

export function splitRedisCommand(line: string): string[] {
  const out: string[] = []
  let cur = ''
  let has = false
  let quote: '"' | "'" | null = null
  for (let i = 0; i < line.length; i++) {
    const ch = line[i]
    if (quote) {
      if (ch === '\\' && quote === '"') {
        const { text, next } = decodeEscapeRun(line, i + 1)
        cur += text
        i = next - 1
      } else if (ch === quote) {
        quote = null
      } else {
        cur += ch
      }
      continue
    }
    if (ch === '"' || ch === "'") {
      quote = ch
      has = true
      continue
    }
    if (ch === '\\') {
      const { text, next } = decodeEscapeRun(line, i + 1)
      cur += text
      i = next - 1
      has = true
      continue
    }
    if (/\s/.test(ch)) {
      if (has) {
        out.push(cur)
        cur = ''
        has = false
      }
      continue
    }
    cur += ch
    has = true
  }
  if (quote) throw new Error('unterminated quote')
  if (has) out.push(cur)
  return out
}

// parseCommandLines reads a file of commands (a redis-cli dump: one command
// per line). Blank lines and `#` comments are skipped; a quoted value that
// spans lines is joined before splitting. A line that still does not split
// throws, so the caller can refuse the file instead of running it halfway.
export function parseCommandLines(text: string): string[][] {
  const lines = text.split(/\r?\n/)
  const out: string[][] = []
  let i = 0
  while (i < lines.length) {
    let line = lines[i].trim()
    i++
    if (!line || line.startsWith('#')) continue
    for (;;) {
      try {
        const args = splitRedisCommand(line)
        if (args.length > 0) out.push(args)
        break
      } catch (e) {
        const unterminated = String((e as Error)?.message).includes('unterminated quote')
        if (!unterminated || i >= lines.length) throw e
        line += '\n' + lines[i]
        i++
      }
    }
  }
  return out
}

// ── Console completion ─────────────────────────────────────────────────────

export interface CommandUsage {
  cmd: string // command with its subcommand, e.g. "CONFIG SET"
  args: string // argument part of the syntax line, e.g. "parameter value"
}

// usageTip reports whether a usage line is offered for the typed text. Tips
// show while the command words are being typed (GET, GET b, CONFIG se) and
// as a reminder right after they are complete ("GET "); once an argument is
// being typed ("GET mykey") the line is no longer offered.
export function usageTip(cmd: string, typed: string): boolean {
  const text = typed.trim().toUpperCase()
  if (!text) return false
  const typedWords = text.split(' ').length
  const words = cmd.split(' ').length
  if (typedWords > words) return false
  if (typedWords === words && typed.endsWith(' ')) return cmd === text
  return cmd.startsWith(text)
}

// usageTips lists the usage lines offered for the typed text, shortest
// command first and then alphabetical (GET before GETBIT and GEOADD).
export function usageTips(usages: CommandUsage[], typed: string): CommandUsage[] {
  return usages
    .filter(u => usageTip(u.cmd, typed))
    .sort((a, b) => a.cmd.length - b.cmd.length || a.cmd.localeCompare(b.cmd))
}
