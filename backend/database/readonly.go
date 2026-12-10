package database

import (
	"fmt"
	"strings"
)

// Read-only connection support (the dbReadonly connection option).
//
// CheckReadOnlySQL is an anti-misfire guard, not a security boundary: the
// account behind the connection keeps its grants, and a determined user can
// always write through a raw terminal. Statements are classified with a
// lightweight lexer (the repo has no SQL parser) using a denylist of write
// keywords at paren depth 0 — good enough to catch accidental INSERT/UPDATE/
// DELETE/DDL, and deliberately permissive with unknown statements so exotic
// dialect reads are not blocked. On top of this gate, mysql/postgres get a
// server-side session fallback via DSN parameters (see DatabaseSession.Connect).

// writeVerbs are keywords that (when appearing unquoted at paren depth 0)
// always change data, schema, session state, or server state.
var writeVerbs = map[string]bool{
	"insert": true, "update": true, "delete": true, "merge": true, "replace": true,
	// schema
	"create": true, "alter": true, "drop": true, "truncate": true, "rename": true,
	"comment": true, "refresh": true, "reindex": true, "cluster": true,
	// privileges / server state
	"grant": true, "revoke": true, "flush": true, "shutdown": true, "restart": true,
	"purge": true, "kill": true, "backup": true, "restore": true,
	// session state / transactions (commit without the earlier writes is
	// pointless, and beginning one signals an intent to write)
	"set": true, "reset": true, "use": true, "begin": true, "start": true, "commit": true,
	// procedures / utilities that can write
	"call": true, "exec": true, "execute": true, "prepare": true, "do": true,
	"lock": true, "load": true, "copy": true, "vacuum": true, "analyze": true,
	"optimize": true, "repair": true,
}

// sqlWord is one identifier/keyword token with the paren depth at its
// position, plus the byte offsets of the token in the original string (used
// by the ORDER BY injector to splice clauses).
type sqlWord struct {
	text  string
	depth int
	start int
	end   int
}

// sqlWords scans sql and returns the word-level tokens, lowercased. String
// literals ('…' with ” and backslash escapes), quoted identifiers ("…", `…`,
// […]), and comments (-- , # , /* … */) are skipped entirely — so "delete"
// as a quoted column name never reads as the DELETE keyword. MySQL
// conditional comments /*!…*/ ARE executed by the server, so their content
// is scanned as SQL. PG dollar-quoted strings ($$…$$) are not recognized:
// their content is scanned as SQL, which only matters for exotic literals
// (DO blocks are denied by their leading keyword regardless).
func sqlWords(sql string) []sqlWord {
	var words []sqlWord
	depth := 0
	i, n := 0, len(sql)
	inBang := false // inside a /*! … */ conditional comment
	start := -1

	flush := func() {
		if start >= 0 {
			words = append(words, sqlWord{strings.ToLower(sql[start:i]), depth, start, i})
			start = -1
		}
	}

	for i < n {
		c := sql[i]
		switch {
		case c == '\'':
			flush()
			i++
			for i < n {
				if sql[i] == '\'' {
					if i+1 < n && sql[i+1] == '\'' { // '' escape
						i += 2
						continue
					}
					i++
					break
				}
				if sql[i] == '\\' && i+1 < n { // backslash escape
					i += 2
					continue
				}
				i++
			}
		case c == '"' || c == '`':
			flush()
			q := c
			i++
			for i < n {
				if sql[i] == q {
					if q == '"' && i+1 < n && sql[i+1] == '"' { // PG "" escape
						i += 2
						continue
					}
					i++
					break
				}
				i++
			}
		case c == '[':
			flush()
			i++
			for i < n && sql[i] != ']' {
				i++
			}
			if i < n {
				i++
			}
		case c == '-' && i+1 < n && sql[i+1] == '-':
			flush()
			for i < n && sql[i] != '\n' {
				i++
			}
		case c == '#':
			flush()
			for i < n && sql[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < n && sql[i+1] == '*':
			flush()
			if i+2 < n && sql[i+2] == '!' {
				inBang = true
				i += 3
			} else {
				i += 2
				for i < n {
					if sql[i] == '*' && i+1 < n && sql[i+1] == '/' {
						i += 2
						break
					}
					i++
				}
			}
		case inBang && c == '*' && i+1 < n && sql[i+1] == '/':
			inBang = false
			i += 2
		case c == '(':
			// A word immediately before '(' is a function/call name — charge
			// it to the call's depth so REPLACE(…) etc. never reads as the
			// top-level REPLACE statement keyword.
			if start >= 0 {
				words = append(words, sqlWord{strings.ToLower(sql[start:i]), depth + 1, start, i})
				start = -1
			}
			depth++
			i++
		case c == ')':
			flush()
			if depth > 0 {
				depth--
			}
			i++
		case c == '@' || c == '_' || c == '$' || c >= 0x80 ||
			(c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9'):
			if start < 0 {
				start = i
			}
			i++
		default:
			flush()
			i++
		}
	}
	flush()
	return words
}

// checkReadOnlyStatement refuses a single statement when it carries write
// keywords at paren depth 0, a top-level SELECT … INTO, or a locking read
// (FOR UPDATE / FOR NO KEY UPDATE). Function-level writes (REPLACE(…),
// subquery writes) hide behind depth > 0 or quoting and are intentionally
// out of scope — see the package comment.
func checkReadOnlyStatement(stmt string) error {
	words := sqlWords(stmt)
	for idx, w := range words {
		t := w.text
		if w.depth == 0 && writeVerbs[t] {
			return fmt.Errorf("read-only connection: %s is not allowed", strings.ToUpper(t))
		}
		if w.depth > 0 {
			continue
		}
		if t == "into" {
			return fmt.Errorf("read-only connection: SELECT ... INTO is not allowed")
		}
		if t == "for" && idx+1 < len(words) && words[idx+1].depth == 0 {
			next := words[idx+1].text
			if next == "update" || (next == "no" && idx+3 < len(words) && words[idx+2].text == "key" && words[idx+3].text == "update") {
				return fmt.Errorf("read-only connection: locking reads (FOR UPDATE) are not allowed")
			}
		}
	}
	return nil
}

// CheckReadOnlySQL validates that every statement in the script is read-only.
// Comments-only fragments produce no words and pass.
//
// Besides the per-statement pass (which reports failing line numbers), the
// raw script is scanned once more as a whole: SplitScript strips comments
// from the statements it emits, and MySQL conditional comments /*!…*/ ARE
// executed by the server when the raw text reaches it (single-statement
// ExecuteQuery/ExecuteStatement never go through the splitter), so their
// content must be scanned as SQL too.
func CheckReadOnlySQL(script string) error {
	for _, st := range SplitScript(script) {
		if err := checkReadOnlyStatement(st.SQL); err != nil {
			return fmt.Errorf("line %d: %w", st.Line, err)
		}
	}
	return checkReadOnlyStatement(script)
}
