package database

import (
	"fmt"
	"strings"
)

// InjectOrderBy rewrites a single SELECT so its result sorts by one column —
// the DataGrip behaviour behind the result grid's sortable headers: clicking
// a column re-runs the statement ordered.
//
// All decisions happen on paren-depth-0 tokens (sqlWords skips string
// literals, quoted identifiers and comments, so text inside '…' or `…` never
// reads as a clause keyword):
//
//   - an existing top-level ORDER BY is REPLACED — its sort columns give way
//     to the clicked column (re-clicking another column in DataGrip swaps
//     the sort), and any LIMIT/OFFSET/FETCH after it is preserved;
//   - otherwise the clause is inserted before a trailing LIMIT/OFFSET/FETCH
//     (MySQL/PostgreSQL/SQLite style, and Oracle/DM 12c FETCH FIRST — the
//     sort must precede the limit to apply to the whole set);
//   - otherwise (MSSQL `SELECT TOP n`, Informix `FIRST`, Oracle ROWNUM
//     subqueries, plain statements) it is appended at the very end — ORDER
//     BY is the last clause of a SELECT in every dialect, and for a top-level
//     UNION appending at the end sorts the combined result.
//
// The column identifier is quoted through the provider's Quote, so result
// column names can never smuggle SQL into the clause. A result column that
// is not a nameable expression (e.g. an unaliased `COUNT(*)`) produces an
// invalid reference on purpose — the engine's error surfaces honestly
// instead of the sort silently not applying.
//
// Limitation kept on purpose (matching what the user's own SQL could do):
// for Oracle-style `WHERE ROWNUM <= n` or `FETCH FIRST` the sort applies
// after the limit narrowed the row set — a full "sort then limit" would
// require wrapping arbitrary SQL in a derived table, which is riskier than
// the sort is worth.
func InjectOrderBy(p Provider, sqlStr, column string, desc bool) (string, error) {
	column = strings.TrimSpace(column)
	if column == "" {
		return "", fmt.Errorf("sort column is empty")
	}
	body := strings.TrimRight(strings.TrimSpace(sqlStr), "; \t\r\n")
	if body == "" {
		return "", fmt.Errorf("nothing to sort: the statement is empty")
	}
	quoted := p.Dialect().Quote(column)
	dir := "ASC"
	if desc {
		dir = "DESC"
	}
	words := sqlWords(body)

	// First depth-0 ORDER (of an ORDER BY pair) and the first depth-0
	// LIMIT/OFFSET/FETCH.
	orderIdx, byIdx, limitIdx := -1, -1, -1
	for idx, w := range words {
		if w.depth != 0 {
			continue
		}
		switch {
		case orderIdx < 0 && w.text == "order" && idx+1 < len(words) &&
			words[idx+1].text == "by" && words[idx+1].depth == 0:
			orderIdx, byIdx = idx, idx+1
		case limitIdx < 0 && (w.text == "limit" || w.text == "offset" || w.text == "fetch"):
			limitIdx = idx
		}
	}

	switch {
	case orderIdx >= 0:
		// Replace the existing sort columns: everything between the end of
		// BY and the next depth-0 tail clause (LIMIT/OFFSET/FETCH) or the
		// statement end.
		clauseEnd := len(body)
		for idx := byIdx + 1; idx < len(words); idx++ {
			w := words[idx]
			if w.depth == 0 && (w.text == "limit" || w.text == "offset" || w.text == "fetch") {
				clauseEnd = w.start
				break
			}
		}
		out := body[:words[byIdx].end] + " " + quoted + " " + dir
		if clauseEnd < len(body) {
			out += " " + body[clauseEnd:]
		}
		return out, nil
	case limitIdx >= 0:
		// Insert before the tail limit clause.
		return body[:words[limitIdx].start] + "ORDER BY " + quoted + " " + dir + " " + body[words[limitIdx].start:], nil
	default:
		return body + " ORDER BY " + quoted + " " + dir, nil
	}
}
