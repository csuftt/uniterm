package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"
)

// queryTimeout caps user-initiated ad-hoc queries / DDL on a single
// connection. Without this the UI cannot cancel a stuck query — the user
// has to kill the whole app. 30s is generous enough for normal browsing
// and short enough that an accidental cross-join SELECT will not freeze the
// result grid for half a minute.
var queryTimeout = 30 * time.Second

// scriptTimeout caps a whole .sql import run. A single 30s cap per statement
// still applies inside ExecuteScript; this bounds the total for very large
// dumps so the goroutine cannot wedge forever.
var scriptTimeout = 10 * time.Minute

type QueryResultColumn struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

type QueryResult struct {
	Columns []QueryResultColumn `json:"columns"`
	Rows    []map[string]any    `json:"rows"`
	HasMore bool                `json:"hasMore,omitempty"`
}

type ExecResult struct {
	Affected     int64 `json:"affected"`
	LastInsertID int64 `json:"lastInsertId"`
}

// defaultResultLimit caps ad-hoc SELECT results when the user did not write
// any limit clause themselves (DataGrip-style auto limit): a bare
// `SELECT * FROM huge_table` must not drag a multi-million-row result into
// the UI. Queries WITH an explicit LIMIT/OFFSET/FETCH/TOP/FIRST are left
// untouched. The cap is a scan-time stop (HasMore=true), not a SQL rewrite,
// so it works uniformly across all 30+ dialects.
const defaultResultLimit = 100

func ExecuteQuery(p Provider, db *sql.DB, dbName, sqlStr string) (*QueryResult, error) {
	return executeQueryArgs(p, db, dbName, sqlStr, nil, autoLimit(sqlStr))
}

// autoLimit is the row cap a query runs under: defaultResultLimit unless the
// statement limits itself (see hasLimitClause); 0 = uncapped.
func autoLimit(sqlStr string) int {
	if hasLimitClause(sqlStr) {
		return 0
	}
	return defaultResultLimit
}

// ExecuteQuerySorted runs a SELECT re-sorted by one result column
// (InjectOrderBy rewrites the statement) and then applies the exact
// ExecuteQuery rules — read-only-friendly execution and the auto limit. On
// the rewritten statement the auto limit behaves the way the user expects:
// an explicit LIMIT/OFFSET/FETCH (and MSSQL TOP / Informix FIRST) survives
// the rewrite and keeps the query uncapped; a bare SELECT still stops at
// defaultResultLimit rows, now in the requested order.
func ExecuteQuerySorted(p Provider, db *sql.DB, dbName, sqlStr, column string, desc bool) (*QueryResult, error) {
	rewritten, err := InjectOrderBy(p, sqlStr, column, desc)
	if err != nil {
		return nil, err
	}
	return ExecuteQuery(p, db, dbName, rewritten)
}

func executeQueryArgs(p Provider, db *sql.DB, dbName, sqlStr string, args []any, maxRows int) (*QueryResult, error) {
	ctx, cancel := dbCtx(db, queryTimeout)
	defer cancel()
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	if err := p.Dialect().PrepareConn(conn, dbName); err != nil {
		return nil, err
	}

	return queryConn(ctx, conn, sqlStr, args, maxRows)
}

// queryConn runs one statement on a prepared connection and reads up to
// maxRows (0 = all). Shared by ExecuteQuery and the per-statement queries of
// ExecuteScript, which holds the connection for the whole script.
func queryConn(ctx context.Context, conn *sql.Conn, sqlStr string, args []any, maxRows int) (*QueryResult, error) {
	rows, err := conn.QueryContext(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}

	guids := guidColumns(rows)
	var result []map[string]any
	truncated := false
	for rows.Next() {
		values := make([]any, len(cols))
		valuePtrs := make([]any, len(cols))
		for i := range values {
			valuePtrs[i] = &values[i]
		}
		if err := rows.Scan(valuePtrs...); err != nil {
			return nil, err
		}
		row := make(map[string]any, len(cols))
		for i, col := range cols {
			row[col] = scanToAnyCol(values[i], isGuidCol(guids, i))
		}
		result = append(result, row)
		if maxRows > 0 && len(result) >= maxRows {
			// Stop reading; the driver closes the cursor behind us. The UI
			// shows HasMore so the user knows the result was cut short.
			truncated = true
			break
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	columns := make([]QueryResultColumn, 0, len(cols))
	for _, c := range cols {
		columns = append(columns, QueryResultColumn{Name: c, Type: ""})
	}

	if len(result) == 0 {
		return &QueryResult{Columns: columns, Rows: []map[string]any{}}, nil
	}
	return &QueryResult{Columns: columns, Rows: result, HasMore: truncated}, nil
}

// hasLimitClause reports whether the statement already carries a
// row-limiting clause: LIMIT/OFFSET/FETCH at paren depth 0, or MSSQL
// `SELECT TOP n` / Informix `SELECT FIRST n` right after the leading verb.
// Best-effort by design: a false positive (an unquoted column named "first")
// only skips the default cap, and a false negative cannot break an explicit
// limit since LIMIT/OFFSET/FETCH are reserved words in every engine that
// supports them.
func hasLimitClause(sqlStr string) bool {
	words := sqlWords(sqlStr)
	for idx, w := range words {
		if w.depth > 0 {
			continue
		}
		switch w.text {
		case "limit", "offset", "fetch":
			return true
		case "top", "first":
			if idx == 1 || (idx == 2 && words[0].text == "select" && (words[1].text == "all" || words[1].text == "distinct")) {
				return true
			}
		}
	}
	return false
}

func ExecuteStatement(p Provider, db *sql.DB, dbName, sqlStr string) (*ExecResult, error) {
	ctx, cancel := dbCtx(db, queryTimeout)
	defer cancel()
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	if err := p.Dialect().PrepareConn(conn, dbName); err != nil {
		return nil, err
	}

	result, err := conn.ExecContext(ctx, sqlStr)
	if err != nil {
		return nil, err
	}

	affected, _ := result.RowsAffected()
	lastID, _ := result.LastInsertId()

	return &ExecResult{Affected: affected, LastInsertID: lastID}, nil
}

// QueryResultToJSON serializes a QueryResult to JSON bytes.
func QueryResultToJSON(qr *QueryResult) ([]byte, error) {
	return json.Marshal(qr)
}

// ScriptQueryResult is the result set of one query-type statement (SELECT,
// SHOW, …) inside a script: a multi-statement run shows each in its own
// result tab, the way DataGrip does.
type ScriptQueryResult struct {
	Index      int                 `json:"index"` // 0-based position among the script's statements
	Line       int                 `json:"line"`  // 1-based line of the statement
	SQL        string              `json:"sql"`   // the statement as executed (comments stripped)
	Title      string              `json:"title"` // comment above the statement, else its first FROM table; "" when neither
	Columns    []QueryResultColumn `json:"columns"`
	Rows       []map[string]any    `json:"rows"`
	HasMore    bool                `json:"hasMore,omitempty"`
	DurationMs int64               `json:"durationMs"`
}

// ScriptResult is the outcome of running a multi-statement SQL script.
type ScriptResult struct {
	Executed      int                 `json:"executed"`          // statements that ran successfully
	FailedLine    int                 `json:"failedLine"`        // 1-based line of the failing statement; 0 if all ok
	FailedSQL     string              `json:"failedSql"`         // the failing statement (truncated for display)
	Error         string              `json:"error"`             // failure message
	AffectedTotal int64               `json:"affectedTotal"`     // sum of rows affected across statements
	Results       []ScriptQueryResult `json:"results,omitempty"` // result sets of the query statements, in execution order
}

// queryVerbs are the leading keywords of statements that return a result set.
var queryVerbs = map[string]bool{
	"select": true, "with": true, "show": true, "describe": true, "desc": true,
	"explain": true, "pragma": true,
}

// isQueryStatement reports whether a statement (comment-free, as SplitScript
// emits it) returns rows. The leading keyword decides: the repo has no SQL
// parser, and this is the same list the query console uses to pick between
// its query and update bindings.
func isQueryStatement(sqlStr string) bool {
	words := sqlWords(sqlStr)
	return len(words) > 0 && queryVerbs[words[0].text]
}

// ExecuteScript splits a SQL script and runs each statement sequentially on a
// single connection. It stops at the first error and reports the failing
// statement's line. Routines defined via DELIMITER are supported because the
// splitter already merged their bodies into a single statement. Statements
// that return rows (SELECT, SHOW, …) are read instead of merely executed, so
// each one's result set comes back in ScriptResult.Results — capped by the
// same auto limit as ExecuteQuery.
func ExecuteScript(p Provider, db *sql.DB, dbName, script string) (*ScriptResult, error) {
	stmts := SplitScript(script)
	res := &ScriptResult{}

	ctx, cancel := dbCtx(db, scriptTimeout)
	defer cancel()

	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	if err := p.Dialect().PrepareConn(conn, dbName); err != nil {
		return nil, err
	}

	for idx, st := range stmts {
		// per-statement deadline so one runaway statement cannot consume the
		// whole script budget (background context on dm — see dbCtx)
		sctx, scancel := dbCtx(db, queryTimeout)
		var err error
		if isQueryStatement(st.SQL) {
			started := time.Now()
			var qr *QueryResult
			qr, err = queryConn(sctx, conn, st.SQL, nil, autoLimit(st.SQL))
			scancel()
			if err == nil {
				res.Results = append(res.Results, ScriptQueryResult{
					Index:      idx,
					Line:       st.Line,
					SQL:        st.SQL,
					Title:      statementTitle(st),
					Columns:    qr.Columns,
					Rows:       qr.Rows,
					HasMore:    qr.HasMore,
					DurationMs: time.Since(started).Milliseconds(),
				})
			}
		} else {
			var r sql.Result
			r, err = conn.ExecContext(sctx, st.SQL)
			scancel()
			if err == nil && r != nil {
				if n, e := r.RowsAffected(); e == nil {
					res.AffectedTotal += n
				}
			}
		}
		if err != nil {
			res.FailedLine = st.Line
			res.FailedSQL = truncate(st.SQL, 500)
			res.Error = err.Error()
			return res, nil
		}
		res.Executed++
	}
	return res, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// quotedString wraps a string in single quotes with embedded quotes doubled.
// Shared by the per-dialect dump value escapers (all dialects agree on this
// rule).
func quotedString(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// hexLower returns the lowercase hex encoding of b.
func hexLower(b []byte) string {
	const hex = "0123456789abcdef"
	out := make([]byte, len(b)*2)
	for i, c := range b {
		out[i*2] = hex[c>>4]
		out[i*2+1] = hex[c&0x0f]
	}
	return string(out)
}

// quoteStringValue escapes and quotes a value for an INSERT statement. NULL is
// emitted as the bare keyword. Binary payloads become _binary 0x… .
func quoteSQLValue(v any) string {
	if v == nil {
		return "NULL"
	}
	switch val := v.(type) {
	case []byte:
		var b strings.Builder
		b.WriteString("_binary 0x")
		for _, c := range val {
			b.WriteString(hexByte(c))
		}
		return b.String()
	case string:
		return "'" + strings.ReplaceAll(val, "'", "''") + "'"
	case bool:
		if val {
			return "1"
		}
		return "0"
	default:
		return scanToString(v)
	}
}

func hexByte(c byte) string {
	const hex = "0123456789abcdef"
	return string([]byte{hex[c>>4], hex[c&0x0f]})
}
