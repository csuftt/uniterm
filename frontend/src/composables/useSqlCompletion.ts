// DataGrip-style SQL completion for the database query editor.
//
// Three sources merged into one popup:
//   - keywords: lang-sql's keywordCompletionSource for the connection's
//     dialect, casing following the typed word (lowercase input → lowercase
//     suggestions, any uppercase letter → upper-case list),
//   - tables/columns: OUR OWN live source over caller-owned metadata
//     (lang-sql's schemaCompletionSource snapshots the schema at creation
//     time — completeFromSchema builds its completion tree eagerly — so
//     metadata loaded after setup never appears; this source reads live).
//     Supports the full dotted chain: `table.` → columns, `alias.` → the
//     aliased table's columns, `db.` → that database's tables, and
//     `db.table.` → its columns (cross-database qualified references). A
//     bare identifier outside FROM/JOIN positions (SELECT/WHERE/ON/ORDER BY
//     …) additionally completes the statement tables' columns.
//   - snippets: 常用语句 templates.
// Metadata loads lazily: completion after a dotted chain with no cached
// columns/tables fires the caller's loaders, and once loaded the popup
// re-opens automatically if the cursor is still there.
import { acceptCompletion, autocompletion, startCompletion, type Completion, type CompletionContext, type CompletionResult } from '@codemirror/autocomplete'
import { EditorState, type Extension } from '@codemirror/state'
import { EditorView, keymap, type Command } from '@codemirror/view'
import { indentMore } from '@codemirror/commands'
import { keywordCompletionSource, StandardSQL, type SQLDialect } from '@codemirror/lang-sql'

export interface SqlCompletionOptions {
  // Tables of the ACTIVE database: table -> columns. The caller owns the
  // object and mutates it as metadata loads (this source reads it live).
  schema: Record<string, string[]>
  // Fetch columns for an active-database table and write them into schema.
  loadColumns: (table: string) => void | Promise<void>
  // Keyword dialect (MySQL/PostgreSQL/MSSQL/…); defaults to standard SQL.
  dialect?: SQLDialect
  // Right-hand detail text for rows (DataGrip shows the database there).
  // A getter: the console's selected database can change at runtime.
  detail?: () => string
  // The connection's database list (for `db.table` completion). The caller
  // keeps it current.
  databases?: () => string[]
  // Live per-database table maps (db -> table -> columns); null when that
  // database's tables are not loaded yet.
  dbSchema?: (db: string) => Record<string, string[]> | null
  // Fetch all tables of a database into dbSchema (empty column lists).
  loadDbTables?: (db: string) => void | Promise<void>
  // Fetch one table's columns inside a database database's map.
  loadDbColumns?: (db: string, table: string) => void | Promise<void>
}

// 常用语句 templates. Plain `apply` inserts — the typed prefix filters them
// like any other completion, and they rank below tables/columns/keywords.
const SNIPPETS: Completion[] = [
  { label: 'SELECT * FROM', apply: 'SELECT * FROM ', type: 'keyword', detail: 'snippet', boost: -1 },
  { label: 'SELECT COUNT(*) FROM', apply: 'SELECT COUNT(*) FROM ', type: 'keyword', detail: 'snippet', boost: -1 },
  { label: 'SELECT DISTINCT', apply: 'SELECT DISTINCT * FROM ', type: 'keyword', detail: 'snippet', boost: -1 },
  { label: 'INSERT INTO VALUES', apply: 'INSERT INTO table_name (col1, col2)\nVALUES (value1, value2)', type: 'keyword', detail: 'snippet', boost: -1 },
  { label: 'UPDATE SET WHERE', apply: 'UPDATE table_name\nSET column = value\nWHERE id = ', type: 'keyword', detail: 'snippet', boost: -1 },
  { label: 'DELETE FROM WHERE', apply: 'DELETE FROM table_name\nWHERE id = ', type: 'keyword', detail: 'snippet', boost: -1 },
  { label: 'LEFT JOIN ON', apply: 'LEFT JOIN table2 ON t1.id = table2.id', type: 'keyword', detail: 'snippet', boost: -1 },
  { label: 'JOIN ON', apply: 'JOIN table2 ON t1.id = table2.id', type: 'keyword', detail: 'snippet', boost: -1 },
  { label: 'ORDER BY', apply: 'ORDER BY ', type: 'keyword', detail: 'snippet', boost: -1 },
  { label: 'GROUP BY', apply: 'GROUP BY ', type: 'keyword', detail: 'snippet', boost: -1 },
  { label: 'LIMIT', apply: 'LIMIT 100', type: 'keyword', detail: 'snippet', boost: -1 },
]

const IDENT = String.raw`[A-Za-z_][\w$]*` + String.raw`|` + String.raw`` + "`[^`]+`"
const CHAIN_RE = new RegExp(`((?:${IDENT})(?:\\.(?:${IDENT}))*)\\.([\\w$]*)$`)
const VALID_FOR = /^[\w$]*$/

// A word typed inside a FROM/JOIN clause's table list (the tail from the
// clause keyword to the cursor holds only table tokens — no WHERE/ON/GROUP
// … terminator) names a table: tables complete there, columns don't.
export function inTableList(fullBefore: string): boolean {
  let idx = -1
  const clauseRe = /\b(?:from|join)\b/gi
  let m: RegExpExecArray | null
  while ((m = clauseRe.exec(fullBefore)) !== null) idx = m.index
  if (idx < 0) return false
  return !/\b(?:where|on|and|or|group|order|having|limit|offset|fetch|union|except|intersect|select|set|values|into|when|returning|window)\b/i.test(fullBefore.slice(idx))
}

// The FROM/JOIN tables mentioned anywhere in the statement: the column pool
// for unqualified column completion. Last path segment wins (`FROM db.table`
// yields the table, an alias token is not captured); deduped case-folded.
export function sqlStatementTables(docText: string): string[] {
  const out: string[] = []
  const re = /(?:\bfrom\b|\bjoin\b)\s+(`[^`]+`|[\w$.]+)/gi
  let m: RegExpExecArray | null
  while ((m = re.exec(docText)) !== null) {
    const table = m[1].replace(/`/g, '').split('.').pop()!.trim()
    if (table && !out.some(t => t.toLowerCase() === table.toLowerCase())) out.push(table)
  }
  return out
}

// Case-insensitive lookup: SQL identifiers are case-insensitive on most
// engines and the user may type a different case than the catalog returned.
function lookupTable(map: Record<string, string[]> | null, name: string): string | null {
  if (!map) return null
  if (name in map) return name
  const lower = name.toLowerCase()
  for (const key of Object.keys(map)) {
    if (key.toLowerCase() === lower) return key
  }
  return null
}

// The dotted identifier chain right before the cursor (current line only):
// `nacos.config_info.` → parents ['nacos','config_info'], partial ''.
function detectChain(state: { doc: { lineAt(pos: number): { text: string; from: number } } }, pos: number): { parents: string[]; partial: string; from: number; before: string } | null {
  const line = state.doc.lineAt(pos)
  const before = line.text.slice(0, pos - line.from)
  const m = before.match(CHAIN_RE)
  if (!m) return null
  return {
    parents: m[1].split('.').map(s => s.replace(/`/g, '')),
    partial: m[2],
    from: pos - m[2].length,
    before,
  }
}

// Alias resolution: scan the text before the cursor for the nearest
// `FROM/JOIN <table> <alias>` mapping (also `AS alias`) and return the
// backing table for `ident`. Unmatched identifiers are their own table.
function resolveAlias(textBefore: string, ident: string): string {
  const re = /(?:\bfrom\b|\bjoin\b)\s+`?([\w$]+)`?\s+(?:as\s+)?`?([\w$]+)`?/gi
  let m: RegExpExecArray | null
  let result = ident
  while ((m = re.exec(textBefore)) !== null) {
    if (m[2].toLowerCase() === ident.toLowerCase()) result = m[1]
  }
  return result
}

// DataGrip-style popup: always-dark panel (like the DataGrip screenshots —
// it stays dark even in a light IDE theme), monospace labels, icon per kind
// (table grid / column) and the detail (database) right-aligned muted.
// Fixed colors instead of theme variables: the fallback chain through
// var(--bg-primary) landed dark-on-dark in the light theme.
const POPUP_THEME = EditorView.theme({
  '.cm-tooltip.cm-tooltip-autocomplete': {
    border: '1px solid #454545',
    background: '#1e1e1e',
    color: '#d4d4d4',
    borderRadius: '4px',
    overflow: 'hidden',
    boxShadow: '0 4px 16px rgba(0, 0, 0, 0.35)',
    padding: '0.15rem 0',
  },
  '.cm-tooltip.cm-tooltip-autocomplete > ul': {
    maxHeight: '15em',
    fontFamily: 'var(--font-mono, ui-monospace, Consolas, monospace)',
    fontSize: '0.8rem',
    background: 'transparent',
  },
  '.cm-tooltip.cm-tooltip-autocomplete > ul > li': {
    padding: '0.18rem 0.5rem',
    display: 'flex',
    alignItems: 'center',
    minHeight: '1.5em',
    color: '#d4d4d4',
  },
  '.cm-tooltip-autocomplete > ul > li[aria-selected]': {
    background: '#2d63cf',
    color: '#ffffff !important',
  },
  '.cm-completionLabel': {
    fontFamily: 'inherit',
  },
  '.cm-completionDetail': {
    fontStyle: 'normal',
    marginLeft: 'auto',
    paddingLeft: '1.25rem',
    color: '#9a9a9a',
    fontSize: '0.72rem',
    fontFamily: 'var(--font-ui, sans-serif)',
  },
  'li[aria-selected] .cm-completionDetail': {
    color: 'rgba(255, 255, 255, 0.85)',
  },
  // Table grid icon (type "class") — DataGrip renders tables with one too.
  '.cm-completionIcon-class::before': {
    content: "''",
    display: 'inline-block',
    width: '0.95em',
    height: '0.95em',
    marginRight: '0.3rem',
    opacity: 1,
    background: "url(\"data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 16 16'%3E%3Crect x='1.5' y='2.5' width='13' height='11' rx='1.5' fill='none' stroke='%237ab8f5' stroke-width='1.4'/%3E%3Cpath d='M1.5 6.5h13M6.5 6.5v7M11.5 6.5v7' stroke='%237ab8f5' stroke-width='1.1' fill='none'/%3E%3C/svg%3E\") center / contain no-repeat",
  },
  // Column icon (type "property").
  '.cm-completionIcon-property::before': {
    content: "''",
    display: 'inline-block',
    width: '0.95em',
    height: '0.95em',
    marginRight: '0.3rem',
    opacity: 1,
    background: "url(\"data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 16 16'%3E%3Crect x='2' y='2.5' width='12' height='11' rx='1.5' fill='none' stroke='%23b09cf5' stroke-width='1.4'/%3E%3Cpath d='M5.5 2.5v11M9 2.5v11M12.5 2.5v11' stroke='%23b09cf5' stroke-width='1.1' fill='none'/%3E%3C/svg%3E\") center / contain no-repeat",
  },
  // Database/schema icon (type "namespace").
  '.cm-completionIcon-namespace::before': {
    content: "''",
    display: 'inline-block',
    width: '0.95em',
    height: '0.95em',
    marginRight: '0.3rem',
    opacity: 1,
    background: "url(\"data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 16 16'%3E%3Cellipse cx='8' cy='4' rx='5.5' ry='2.2' fill='none' stroke='%2366d0a8' stroke-width='1.4'/%3E%3Cpath d='M2.5 4v8c0 1.2 2.5 2.2 5.5 2.2s5.5-1 5.5-2.2V4' fill='none' stroke='%2366d0a8' stroke-width='1.4'/%3E%3Cpath d='M2.5 8c0 1.2 2.5 2.2 5.5 2.2s5.5-1 5.5-2.2' fill='none' stroke='%2366d0a8' stroke-width='1.1'/%3E%3C/svg%3E\") center / contain no-repeat",
  },
})

function snippetSource(ctx: CompletionContext): CompletionResult | null {
  const word = ctx.matchBefore(/[\w$]+$/)
  if (!word) return null
  const text = word.text.toLowerCase()
  const options = SNIPPETS.filter(s => s.label.toLowerCase().startsWith(text))
  if (options.length === 0) return null
  return { from: word.from, options, validFor: VALID_FOR }
}

// Keywords are followed by a space in practically every statement (`FROM`,
// `WHERE`, `GROUP BY` …), so accepting one (Tab/Enter) also types that space.
// When whitespace already follows the cursor only the keyword goes in, so the
// accept never doubles up. Tables/columns keep their bare apply: they lead
// into `.` chains or aliases.
function applyKeyword(label: string) {
  return (view: EditorView, _completion: Completion, from: number, to: number) => {
    const after = to < view.state.doc.length ? view.state.sliceDoc(to, to + 1) : ''
    const insert = /\s/.test(after) ? label : label + ' '
    view.dispatch({
      changes: { from, to, insert },
      selection: { anchor: from + insert.length },
    })
  }
}

function withKeywordSpace(result: CompletionResult): CompletionResult {
  return {
    ...result,
    options: result.options.map(o => ({ ...o, apply: applyKeyword(o.label) })),
  }
}

// Tab with no completion popup: type a real tab at the cursor. The editor's
// indentWithTab only shifts the line's leading whitespace (a mid-line Tab did
// nothing), while selections keep block-indenting; Shift-Tab still unindents
// through the editor keymap.
const insertTab: Command = (view) => {
  if (view.state.selection.ranges.some(r => !r.empty)) return indentMore(view)
  view.dispatch(view.state.replaceSelection('\t'))
  return true
}

export function createSqlCompletion(opts: SqlCompletionOptions): Extension[] {
  const inflight = new Map<string, Promise<void>>()
  // Both casings are built once; the source picks per keystroke below.
  const keywordSourceUpper = keywordCompletionSource(opts.dialect ?? StandardSQL, true)
  const keywordSourceLower = keywordCompletionSource(opts.dialect ?? StandardSQL, false)

  // Keywords follow the typed word: all-lowercase (or no word) → the
  // lowercase list, any uppercase letter → the upper-case list. Matching in
  // the popup is case-insensitive, so a mixed prefix still completes.
  function keywordSource(ctx: CompletionContext): CompletionResult | Promise<CompletionResult | null> | null {
    const word = ctx.matchBefore(/[\w$]+$/)
    if (word && /[A-Z]/.test(word.text)) return keywordSourceUpper(ctx)
    return keywordSourceLower(ctx)
  }

  // Fire a metadata load once per signature; dedup concurrent calls.
  function once(key: string, run: () => void | Promise<void>) {
    if (inflight.has(key)) return
    const p = Promise.resolve(run()).catch(() => { /* metadata best-effort */ }).finally(() => {
      inflight.delete(key)
    })
    inflight.set(key, p)
  }

  function tableCompletions(tables: Record<string, string[]>, detail: string, boost: number, from: number): CompletionResult {
    return {
      from,
      options: Object.keys(tables).map(t => ({ label: t, type: 'class', detail, boost })),
      validFor: VALID_FOR,
    }
  }

  function columnCompletions(cols: string[], detail: string, from: number): CompletionResult {
    return {
      from,
      options: cols.map(c => ({ label: c, type: 'property', detail, boost: 1 })),
      validFor: VALID_FOR,
    }
  }

  // Unqualified column completions: the union of the statement tables'
  // columns (deduped across tables), filtered by the typed prefix. Tables
  // whose columns are not cached fire a load; the update listener re-opens
  // the popup once it lands. Columns rank above tables (they are what a
  // WHERE/SELECT position wants; tables stay for shared prefixes).
  function columnOptionsFor(docText: string, prefix: string, detail: string): Completion[] {
    const out: Completion[] = []
    const seenCols = new Set<string>()
    const seenTables = new Set<string>()
    for (const table of sqlStatementTables(docText)) {
      const key = lookupTable(opts.schema, table)
      const cols = key ? opts.schema[key] : null
      if (!cols || cols.length === 0) {
        once(`t:${key ?? table}`, () => opts.loadColumns(key ?? table))
        continue
      }
      const tableKey = key!.toLowerCase()
      if (seenTables.has(tableKey)) continue
      seenTables.add(tableKey)
      for (const c of cols) {
        if (!c.toLowerCase().startsWith(prefix)) continue
        const colKey = c.toLowerCase()
        if (seenCols.has(colKey)) continue
        seenCols.add(colKey)
        out.push({ label: c, type: 'property', detail, boost: 3 })
      }
    }
    return out
  }

  // Live schema source (see module comment for why not schemaCompletionSource).
  function schemaSource(ctx: CompletionContext): CompletionResult | null {
    const detail = opts.detail?.() ?? ''
    const chain = detectChain(ctx.state, ctx.pos)
    if (!chain) {
      // Top level: tables of the active database + the connection's other
      // database/schema names (DataGrip mixes both; picking a schema name
      // feeds the `db.table` chain below). Outside FROM/JOIN positions the
      // statement's tables also lend their columns (`WHERE fo|` → forbidden,
      // `SELECT id, na|` → name), metadata loading lazily like the chain
      // paths do.
      const word = ctx.matchBefore(/[\w$]+$/)
      if (!word) return null
      const text = word.text.toLowerCase()
      const options: Completion[] = []
      if (!inTableList(ctx.state.doc.sliceString(0, ctx.pos))) {
        options.push(...columnOptionsFor(ctx.state.doc.toString(), text, detail))
      }
      for (const t of Object.keys(opts.schema)) {
        if (t.toLowerCase().startsWith(text)) {
          options.push({ label: t, type: 'class', detail, boost: 2 })
        }
      }
      for (const d of opts.databases?.() ?? []) {
        if (d.toLowerCase() === detail.toLowerCase()) continue
        if (d.toLowerCase().startsWith(text)) {
          options.push({ label: d, type: 'namespace', detail: '', boost: 1 })
        }
      }
      if (options.length === 0) return null
      return { from: word.from, options, validFor: VALID_FOR }
    }

    const { parents } = chain
    const from = chain.from
    if (parents.length === 1) {
      // `table.` / `alias.` → columns of the active database's table.
      const table = lookupTable(opts.schema, resolveAlias(chain.before, parents[0]))
      const cols = table ? opts.schema[table] : null
      if (cols && cols.length > 0) return columnCompletions(cols, detail, from)
      // `other_db.` → that database's tables (cross-database reference).
      const dbs = opts.databases?.() ?? []
      const db = dbs.find(d => d.toLowerCase() === parents[0].toLowerCase())
      if (db) {
        const ts = opts.dbSchema?.(db) ?? null
        if (!ts) {
          once(`db:${db}`, () => opts.loadDbTables?.(db))
          return null
        }
        return tableCompletions(ts, db, 2, from)
      }
      if (table) once(`t:${table}`, () => opts.loadColumns(table))
      return null
    }

    if (parents.length === 2) {
      // `db.table.` → columns of a cross-database table.
      const dbs = opts.databases?.() ?? []
      const db = dbs.find(d => d.toLowerCase() === parents[0].toLowerCase())
      if (!db) return null
      const ts = opts.dbSchema?.(db) ?? null
      if (!ts) {
        once(`db:${db}`, () => opts.loadDbTables?.(db))
        return null
      }
      const tkey = lookupTable(ts, parents[1])
      if (!tkey) return null
      const cols = ts[tkey]
      if (!cols || cols.length === 0) {
        once(`dbc:${db}.${tkey}`, () => opts.loadDbColumns?.(db, tkey))
        return null
      }
      return columnCompletions(cols, db, from)
    }
    return null
  }

  async function combinedSource(ctx: CompletionContext): Promise<CompletionResult | null> {
    const results = (await Promise.all([
      Promise.resolve(keywordSource(ctx)).then(r => (r ? withKeywordSpace(r) : null)),
      Promise.resolve(schemaSource(ctx)),
      Promise.resolve(snippetSource(ctx)),
    ])).filter((r): r is CompletionResult => r !== null)
    if (results.length === 0) return null
    const from = Math.min(...results.map(r => r.from))
    const aligned = results.filter(r => r.from === from)
    if (aligned.length === 1) return aligned[0]
    return {
      from,
      options: aligned.flatMap(r => r.options),
      validFor: VALID_FOR,
    }
  }

  return [
    POPUP_THEME,
    // Lazy metadata: on a dotted chain whose tables/columns are not cached,
    // load them and re-open the popup if the chain before the cursor is
    // still the same.
    EditorView.updateListener.of((u) => {
      if (!u.docChanged || u.view.composing) return
      const head = u.state.selection.main.head
      const chain = detectChain(u.state, head)
      if (!chain) {
        // Bare word outside a FROM/JOIN table list: a statement table whose
        // columns are not cached yet loads now, and the popup re-opens once
        // the same prefix is still under the cursor.
        const line = u.state.doc.lineAt(head)
        const before = line.text.slice(0, head - line.from)
        const wm = /[\w$]+$/.exec(before)
        if (!wm) return
        const fullBefore = u.state.doc.sliceString(0, head)
        if (inTableList(fullBefore)) return
        const missing = sqlStatementTables(u.state.doc.toString()).find(t => {
          const k = lookupTable(opts.schema, t)
          return !k || opts.schema[k].length === 0
        })
        if (!missing) return
        const key = `t:${lookupTable(opts.schema, missing) ?? missing}`
        if (inflight.has(key)) return
        once(key, () => opts.loadColumns(key.slice(2)))
        void inflight.get(key)!.then(() => {
          const cur = u.view.state
          const curLine = cur.doc.lineAt(cur.selection.main.head)
          const curBefore = curLine.text.slice(0, cur.selection.main.head - curLine.from)
          const curWord = /[\w$]+$/.exec(curBefore)
          if (curWord && curWord[0] === wm[0]) startCompletion(u.view)
        })
        return
      }
      const { parents } = chain
      let key: string | null = null
      if (parents.length === 1) {
        const table = lookupTable(opts.schema, resolveAlias(chain.before, parents[0]))
        const cols = table ? opts.schema[table] : null
        if (!table || (cols && cols.length > 0)) return
        const dbs = opts.databases?.() ?? []
        if (dbs.some(d => d.toLowerCase() === parents[0].toLowerCase())) return // db branch loads via its own key below
        key = `t:${table}`
      } else if (parents.length === 2) {
        const dbs = opts.databases?.() ?? []
        const db = dbs.find(d => d.toLowerCase() === parents[0].toLowerCase())
        if (!db) return
        const ts = opts.dbSchema?.(db)
        if (!ts) {
          key = `db:${db}`
        } else {
          const tkey = lookupTable(ts, parents[1])
          const cols = tkey ? ts[tkey] : null
          if (!tkey || (cols && cols.length > 0)) return
          key = `dbc:${db}.${tkey}`
        }
      } else {
        return
      }
      if (inflight.has(key)) return
      const signature = parents.join('.')
      once(key, () => {
        if (key.startsWith('db:')) return opts.loadDbTables?.(key.slice(3))
        if (key.startsWith('dbc:')) {
          const [db, table] = key.slice(4).split('.')
          return opts.loadDbColumns?.(db, table)
        }
        return opts.loadColumns(key.slice(2))
      })
      void inflight.get(key)!.then(() => {
        const cur = u.view.state
        const curChain = detectChain(cur, cur.selection.main.head)
        if (curChain && curChain.parents.join('.') === signature) startCompletion(u.view)
      })
    }),
    // Tab accepts the active completion (CodeMirror's built-in
    // completionKeymap only binds Enter); with no popup it types a tab.
    // Two-column tab stops match the editor's 2-space indent unit, so the
    // inserted tab indents like two spaces.
    EditorState.tabSize.of(2),
    keymap.of([
      { key: 'Tab', run: acceptCompletion },
      { key: 'Tab', run: insertTab },
    ]),
    autocompletion({ override: [combinedSource] }),
  ]
}
