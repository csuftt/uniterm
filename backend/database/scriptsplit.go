package database

import "strings"

// ScriptStatement is one executable statement extracted from a SQL script,
// together with the 1-based line number where it starts (for error reporting).
type ScriptStatement struct {
	SQL  string
	Line int
	// Comment is the comment group directly above the statement (markers
	// stripped, lines joined by spaces) — the DataGrip-style title of the
	// statement's result tab. Empty when the statement has none.
	Comment string
}

// SplitScript splits a SQL script into individual statements. It understands
// string literals ('…', "…", `…`), line comments (-- and #), block comments
// (/* … */), and the MySQL DELIMITER command used to define routines. The
// DELIMITER line itself is consumed and not emitted as a statement. Comments
// are not statement content, but the group right above a statement is kept
// in ScriptStatement.Comment.
func SplitScript(script string) []ScriptStatement {
	var stmts []ScriptStatement

	var b strings.Builder
	stmtStartLine := 1
	line := 1
	i := 0
	n := len(script)
	delimiter := ";"
	flushed := true // true means no statement content since last flush

	// Leading-comment tracking for ScriptStatement.Comment. A comment counts
	// for the next statement only while none of it has been read yet
	// (flushed) and nothing but whitespace precedes it on its line, so
	// `SELECT 1; -- note` is a trailing note and not the title of what
	// follows. Comment pieces on consecutive lines form one group; a blank
	// line starts a new group and only the last group is kept.
	var comment []string // pieces of the group being collected
	var lead []string    // last group read before the next statement's first token
	var stmtComment []string
	lastCommentLine := 0 // line the latest collected piece ended on
	lineHasContent := false

	addComment := func(text string, endLine int) {
		if len(comment) > 0 && line > lastCommentLine+1 {
			comment = nil
		}
		if text != "" {
			comment = append(comment, text)
		} else if len(comment) == 0 {
			return // an empty comment line cannot open a group
		}
		lastCommentLine = endLine
		lead = comment
	}

	// The statement's first token fixes its comment: whatever follows
	// belongs to the statement body.
	takeComment := func() {
		if !flushed {
			return
		}
		stmtComment, lead, comment = lead, nil, nil
	}

	emit := func() {
		s := strings.TrimSpace(b.String())
		if s != "" {
			stmts = append(stmts, ScriptStatement{SQL: s, Line: stmtStartLine, Comment: commentTitle(stmtComment)})
		}
		stmtComment = nil
		b.Reset()
		flushed = true
	}

	// A DELIMITER command can also open the script, before any newline.
	if d, consumed, ok := matchDelimiterCmd(script, 0); ok {
		delimiter = d
		i = consumed
		for i < n && script[i] != '\n' {
			i++
		}
	}

	for i < n {
		c := script[i]

		// newline tracking for line numbers
		if c == '\n' {
			line++
			lineHasContent = false
			// Detect DELIMITER command at line start (only when not mid-statement).
			if flushed {
				if d, consumed, ok := matchDelimiterCmd(script, i+1); ok {
					delimiter = d
					i += consumed
					// skip rest of that line
					for i < n && script[i] != '\n' {
						i++
					}
					// leave line counting to next loop; b is empty
					continue
				}
			}
			b.WriteByte(c)
			i++
			continue
		}

		// whitespace
		if c == ' ' || c == '\t' || c == '\r' {
			b.WriteByte(c)
			i++
			continue
		}

		// block comment /* ... */ : skip entirely
		if c == '/' && i+1 < n && script[i+1] == '*' {
			start := i
			i += 2
			for i < n {
				if script[i] == '*' && i+1 < n && script[i+1] == '/' {
					i += 2
					break
				}
				if script[i] == '\n' {
					line++
				}
				i++
			}
			// /*! … */ is executed by MySQL, so it is not a comment to keep.
			if flushed && !lineHasContent && !strings.HasPrefix(script[start:], "/*!") {
				addComment(blockCommentText(script[start:i]), line)
			}
			continue
		}

		// line comment -- or # : skip to end of line (comments are not statement content)
		if (c == '-' && i+1 < n && script[i+1] == '-') || c == '#' {
			text := i + 1
			if c == '-' {
				text++
			}
			for i < n && script[i] != '\n' {
				i++
			}
			if flushed && !lineHasContent {
				addComment(strings.TrimSpace(script[text:i]), line)
			}
			continue
		}

		// string literals
		if c == '\'' || c == '"' || c == '`' {
			if flushed {
				takeComment()
				stmtStartLine = line
			}
			quote := c
			b.WriteByte(c)
			i++
			for i < n {
				ch := script[i]
				if ch == '\\' && quote != '`' {
					b.WriteByte(ch)
					if i+1 < n {
						b.WriteByte(script[i+1])
						if script[i+1] == '\n' {
							line++
						}
						i += 2
						continue
					}
					i++
					continue
				}
				if ch == quote {
					// doubled quote = escaped quote
					if i+1 < n && script[i+1] == quote {
						b.WriteByte(ch)
						b.WriteByte(ch)
						i += 2
						continue
					}
					b.WriteByte(ch)
					i++
					break
				}
				if ch == '\n' {
					line++
				}
				b.WriteByte(ch)
				i++
			}
			flushed = false
			continue
		}

		// delimiter match (custom or ';')
		if strings.HasPrefix(script[i:], delimiter) {
			lineHasContent = true
			emit()
			i += len(delimiter)
			continue
		}

		if flushed {
			takeComment()
			stmtStartLine = line
			flushed = false
		}
		b.WriteByte(c)
		i++
	}

	emit()
	return stmts
}

// maxTitleRunes caps ScriptStatement.Comment so a long comment block cannot
// turn into an unwieldy result tab title.
const maxTitleRunes = 200

// commentTitle joins the lines of a leading comment group into one title.
func commentTitle(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	s := strings.Join(lines, " ")
	if r := []rune(s); len(r) > maxTitleRunes {
		return string(r[:maxTitleRunes]) + "…"
	}
	return s
}

// blockCommentText returns the text of a /* … */ comment as title lines:
// each line trimmed, "*" bullets of the aligned style dropped, empty lines
// skipped. s may be unterminated (the comment runs to the end of the script).
func blockCommentText(s string) string {
	if strings.HasPrefix(s, "/*") {
		s = s[2:]
	}
	if strings.HasSuffix(s, "*/") {
		s = s[:len(s)-2]
	}
	var lines []string
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "* ") {
			l = strings.TrimSpace(l[2:])
		}
		if l != "" {
			lines = append(lines, l)
		}
	}
	return strings.Join(lines, " ")
}

// statementTitle is the DataGrip-style result tab title of a query
// statement: the comment group right above it, else the first table of its
// top-level FROM clause as written (db.table). "" when it has neither.
func statementTitle(st ScriptStatement) string {
	if st.Comment != "" {
		return st.Comment
	}
	return fromTable(st.SQL)
}

// fromTable returns the table that follows the statement's first top-level
// FROM keyword, qualified name as written with quotes dropped ("db.table").
// A FROM that introduces a derived table is not a table reference and is
// passed over; "" when none is found. Subquery FROMs (EXTRACT(x FROM y),
// CTE bodies) sit at a deeper paren depth and never match.
func fromTable(sqlStr string) string {
	for _, w := range sqlWords(sqlStr) {
		if w.depth == 0 && w.text == "from" {
			if name := qualifiedIdent(sqlStr, w.end); name != "" {
				return name
			}
		}
	}
	return ""
}

// qualifiedIdent reads the possibly dotted identifier that starts at pos
// (after optional whitespace) and returns it with quotes dropped: "t",
// "db.table", "`db`.`table`" → "db.table", "[dbo].[t]" → "dbo.t". "" when
// no identifier starts there.
func qualifiedIdent(sqlStr string, pos int) string {
	isIdent := func(c byte) bool {
		return c == '_' || c == '$' || c == '@' || c >= 0x80 ||
			(c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
	}
	skipSpace := func(i int) int {
		for i < len(sqlStr) && (sqlStr[i] == ' ' || sqlStr[i] == '\t' || sqlStr[i] == '\r' || sqlStr[i] == '\n') {
			i++
		}
		return i
	}

	var parts []string
	i := skipSpace(pos)
	for {
		switch {
		case i < len(sqlStr) && (sqlStr[i] == '"' || sqlStr[i] == '`' || sqlStr[i] == '['):
			closing := byte(sqlStr[i])
			if closing == '[' {
				closing = ']'
			}
			j := strings.IndexByte(sqlStr[i+1:], closing)
			if j < 0 {
				return strings.Join(parts, ".")
			}
			parts = append(parts, sqlStr[i+1:i+1+j])
			i += j + 2
		case i < len(sqlStr) && isIdent(sqlStr[i]):
			j := i
			for j < len(sqlStr) && isIdent(sqlStr[j]) {
				j++
			}
			parts = append(parts, sqlStr[i:j])
			i = j
		default:
			return strings.Join(parts, ".")
		}
		// A qualifier dot continues the name; anything else ends it.
		if j := skipSpace(i); j < len(sqlStr) && sqlStr[j] == '.' {
			i = skipSpace(j + 1)
		} else {
			return strings.Join(parts, ".")
		}
	}
}

// matchDelimiterCmd checks whether the text starting at pos begins (after
// optional whitespace) with "DELIMITER <new-delimiter>", and returns the
// new delimiter + number of bytes consumed (including the keyword). Returns
// ok=false if it does not match.
func matchDelimiterCmd(script string, pos int) (string, int, bool) {
	i := pos
	for i < len(script) && (script[i] == ' ' || script[i] == '\t') {
		i++
	}
	kw := "DELIMITER"
	if i+len(kw) > len(script) || !strings.EqualFold(script[i:i+len(kw)], kw) {
		return "", 0, false
	}
	// must be followed by whitespace
	j := i + len(kw)
	if j >= len(script) || (script[j] != ' ' && script[j] != '\t') {
		return "", 0, false
	}
	for j < len(script) && (script[j] == ' ' || script[j] == '\t') {
		j++
	}
	start := j
	for j < len(script) && script[j] != ' ' && script[j] != '\t' && script[j] != '\n' && script[j] != '\r' {
		j++
	}
	if j == start {
		return "", 0, false
	}
	return script[start:j], j - pos, true
}
