// Statement helpers for the DB query console. The console picks between its
// run-as-script, run-as-query and run-as-update bindings from the text alone,
// so the split must know SQL quoting and comments: a `;` inside a literal or
// a comment is not a statement boundary, and a comment above a statement must
// not hide its leading keyword.

/**
 * Splits text into statements on `;` outside quotes and comments. The `;`
 * separators are dropped; comments stay with their statement (every engine
 * accepts them). Empty fragments — blank lines, comment-only text between
 * statements — are not statements.
 *
 * `#` is deliberately not a line comment here: MySQL reads it as one, but
 * PostgreSQL and Oracle use it in operators (`#>`, `#-`).
 */
export function splitSqlStatements(text: string): string[] {
  const parts: string[] = []
  let cur = ''
  let quote: '"' | "'" | '`' | null = null
  let lineComment = false
  let blockComment = false
  for (let i = 0; i < text.length; i++) {
    const c = text[i]
    const next = i + 1 < text.length ? text[i + 1] : ''
    if (lineComment) {
      if (c === '\n') lineComment = false
    } else if (blockComment) {
      if (c === '*' && next === '/') {
        blockComment = false
        cur += '*/'
        i++
        continue
      }
    } else if (quote) {
      // Backslash escapes (MySQL) and doubled quotes both stay inside.
      if (c === '\\' && quote !== '`' && next) {
        cur += c + next
        i++
        continue
      }
      if (c === quote) {
        if (next === quote) {
          cur += c + next
          i++
          continue
        }
        quote = null
      }
    } else if (c === '-' && next === '-') {
      lineComment = true
    } else if (c === '/' && next === '*') {
      blockComment = true
    } else if (c === "'" || c === '"' || c === '`') {
      quote = c
    } else if (c === ';') {
      if (cur.trim()) parts.push(cur)
      cur = ''
      continue
    }
    cur += c
  }
  if (cur.trim()) parts.push(cur)
  return parts
}

/** The first statement of text, trimmed ('' when there is none). */
export function firstSqlStatement(text: string): string {
  return splitSqlStatements(text)[0]?.trim() ?? ''
}

/**
 * Removes the comments that precede the first token: leading `--` lines,
 * `/* … *\/` blocks and `#` lines (a MySQL comment; before any token it can
 * never be an operator).
 */
export function stripLeadingSqlComments(sql: string): string {
  let s = sql
  for (;;) {
    const t = s.trimStart()
    if (t.startsWith('--') || t.startsWith('#')) {
      const eol = t.indexOf('\n')
      if (eol < 0) return ''
      s = t.slice(eol + 1)
    } else if (t.startsWith('/*')) {
      const end = t.indexOf('*/', 2)
      if (end < 0) return ''
      s = t.slice(end + 2)
    } else {
      return t
    }
  }
}

const QUERY_VERB = /^\s*(WITH|SELECT|SHOW|DESCRIBE|DESC|EXPLAIN|PRAGMA)\b/i

/** True when text is a statement that returns rows. */
export function isQuerySql(text: string): boolean {
  return QUERY_VERB.test(stripLeadingSqlComments(firstSqlStatement(text)))
}

/** True when text holds more than one statement. */
export function hasMultipleStatements(text: string): boolean {
  return splitSqlStatements(text).length > 1
}
