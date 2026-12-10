// Lightweight SQL syntax highlighting for read-only previews (the SQL
// generator and the table DDL tab). One pass over the text, HTML-escaped
// first so any value can never inject markup. Colors are supplied by the
// caller's stylesheet (.sql-kw / .sql-str / .sql-num / .sql-com / .sql-type).
// DataGrip Darcula-style SQL coloring: keywords orange, string literals
// green, engine-provided functions/values (CURRENT_TIMESTAMP …) blue; data
// types and plain identifiers stay the default text color.
const KEYWORDS = new Set([
  'create', 'table', 'view', 'or', 'replace', 'if', 'not', 'exists', 'drop', 'alter',
  'primary', 'key', 'foreign', 'references', 'unique', 'index', 'constraint', 'default',
  'null', 'comment', 'auto_increment', 'character', 'set', 'collate', 'engine', 'row_format',
  'on', 'delete', 'update', 'cascade', 'restrict', 'no', 'action', 'using', 'temporary',
  'tablespace', 'partition', 'by', 'range', 'list', 'hash', 'values', 'less', 'than',
  'generated', 'always', 'as', 'stored', 'virtual', 'check', 'asc', 'desc',
  'and', 'in', 'like', 'between', 'is',
])

const FUNCTIONS = new Set([
  'current_timestamp', 'current_date', 'current_time', 'now', 'localtime', 'localtimestamp',
])

const TOKEN_RE = new RegExp(
  [
    /(--[^\n]*|\/\*[\s\S]*?\*\/)/.source, // 1 comment
    /('(?:''|\\.|[^'])*')/.source, // 2 string
    /("(?:""|[^"])*"|`(?:``|[^`])*`|\[[^\]]*\])/.source, // 3 quoted identifier
    /(\b\d+(?:\.\d+)?\b)/.source, // 4 number
    /([A-Za-z_][A-Za-z0-9_$]*)/.source, // 5 word
  ].join('|'),
  'g',
)

function esc(s: string): string {
  return s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')
}

export function highlightSql(sql: string): string {
  let out = ''
  let last = 0
  let m: RegExpExecArray | null
  TOKEN_RE.lastIndex = 0
  while ((m = TOKEN_RE.exec(sql)) !== null) {
    if (m.index > last) out += esc(sql.slice(last, m.index))
    const [tok, comment, str, ident, num, word] = m
    if (comment) {
      out += `<span class="sql-com">${esc(tok)}</span>`
    } else if (str) {
      out += `<span class="sql-str">${esc(tok)}</span>`
    } else if (ident) {
      out += `<span class="sql-id">${esc(tok)}</span>`
    } else if (num) {
      // Numbers stay the default color in the reference scheme.
      out += esc(tok)
    } else if (word) {
      const lower = word.toLowerCase()
      if (FUNCTIONS.has(lower)) out += `<span class="sql-fn">${esc(tok)}</span>`
      else if (KEYWORDS.has(lower)) out += `<span class="sql-kw">${esc(tok)}</span>`
      else out += esc(tok)
    }
    last = m.index + tok.length
  }
  if (last < sql.length) out += esc(sql.slice(last))
  return out
}