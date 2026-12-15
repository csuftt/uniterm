package database

import (
	"strings"
	"testing"
)

func stmts(ss []ScriptStatement) []string {
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = s.SQL
	}
	return out
}

func TestSplitScript_BasicMulti(t *testing.T) {
	s := SplitScript("SELECT 1; SELECT 2;")
	got := stmts(s)
	want := []string{"SELECT 1", "SELECT 2"}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestSplitScript_SemicolonInString(t *testing.T) {
	s := SplitScript("INSERT INTO t VALUES ('a;b'); SELECT 2;")
	got := stmts(s)
	if len(got) != 2 || got[0] != "INSERT INTO t VALUES ('a;b')" || got[1] != "SELECT 2" {
		t.Fatalf("got %v", got)
	}
}

func TestSplitScript_LineComments(t *testing.T) {
	in := "-- comment\nSELECT 1; # another\nSELECT 2;"
	got := stmts(SplitScript(in))
	if len(got) != 2 || got[0] != "SELECT 1" || got[1] != "SELECT 2" {
		t.Fatalf("got %v", got)
	}
}

func TestSplitScript_BlockComment(t *testing.T) {
	in := "/* hi; */ SELECT 1; /* x */ SELECT 2;"
	got := stmts(SplitScript(in))
	if len(got) != 2 || got[0] != "SELECT 1" || got[1] != "SELECT 2" {
		t.Fatalf("got %v", got)
	}
}

func TestSplitScript_DelimiterRoutine(t *testing.T) {
	in := "DROP PROCEDURE IF EXISTS p;\nDELIMITER $$\nCREATE PROCEDURE p()\nBEGIN\n  SELECT 1;\n  SELECT 2;\nEND$$\nDELIMITER ;\nCALL p();"
	got := stmts(SplitScript(in))
	want := []string{
		"DROP PROCEDURE IF EXISTS p",
		"CREATE PROCEDURE p()\nBEGIN\n  SELECT 1;\n  SELECT 2;\nEND",
		"CALL p()",
	}
	if len(got) != 3 {
		t.Fatalf("got %d stmts: %v", len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("stmt %d:\n got=[%s]\nwant=[%s]", i, got[i], want[i])
		}
	}
}

func TestSplitScript_LineNumbers(t *testing.T) {
	in := "SELECT 1;\nSELECT 2;\nBAD SQL HERE"
	got := SplitScript(in)
	if len(got) != 3 {
		t.Fatalf("got %d", len(got))
	}
	if got[0].Line != 1 || got[1].Line != 2 || got[2].Line != 3 {
		t.Fatalf("lines: %v", []int{got[0].Line, got[1].Line, got[2].Line})
	}
}

func TestSplitScript_EscapedQuote(t *testing.T) {
	in := `INSERT INTO t VALUES ('it''s'); SELECT 2;`
	got := stmts(SplitScript(in))
	if len(got) != 2 || got[0] != `INSERT INTO t VALUES ('it''s')` {
		t.Fatalf("got %v", got)
	}
}

func TestSplitScript_DelimiterOnFirstLine(t *testing.T) {
	in := "DELIMITER $$\nCREATE PROCEDURE p()\nBEGIN\n  SELECT 1;\n  SELECT 2;\nEND$$\nDELIMITER ;\nCALL p();"
	got := SplitScript(in)
	want := []string{
		"CREATE PROCEDURE p()\nBEGIN\n  SELECT 1;\n  SELECT 2;\nEND",
		"CALL p()",
	}
	if len(got) != len(want) {
		t.Fatalf("got %d stmts: %v", len(got), stmts(got))
	}
	for i := range want {
		if got[i].SQL != want[i] {
			t.Fatalf("stmt %d:\n got=[%s]\nwant=[%s]", i, got[i].SQL, want[i])
		}
	}
	if got[0].Line != 2 || got[1].Line != 8 {
		t.Fatalf("lines: %v", []int{got[0].Line, got[1].Line})
	}
}

// Leading comments: the group right above a statement is kept as its title.
func TestSplitScript_LeadingComments(t *testing.T) {
	cases := []struct {
		name string
		in   string
		sql  []string
		want []string
	}{
		{"line comments above each statement", "-- A. title\nSELECT 1;\n-- B\n# C\nSELECT 2;",
			[]string{"SELECT 1", "SELECT 2"}, []string{"A. title", "B C"}},
		{"trailing comment is not the next title", "SELECT 1; -- trailing\nSELECT 2;",
			[]string{"SELECT 1", "SELECT 2"}, []string{"", ""}},
		{"comment on its own line after a statement", "SELECT 1;\n-- B\nSELECT 2;",
			[]string{"SELECT 1", "SELECT 2"}, []string{"", "B"}},
		{"blank lines before the comment are fine", "\n\n   -- indented\n\n\n   SELECT 1;",
			[]string{"SELECT 1"}, []string{"indented"}},
		{"blank line starts a new group, the last one wins", "-- a\n\n-- b\n\n-- c\nSELECT 1;",
			[]string{"SELECT 1"}, []string{"c"}},
		{"block comment", "/* block */\nSELECT 1;", []string{"SELECT 1"}, []string{"block"}},
		{"multi-line block comment", "/* multi\n * line\n */\nSELECT 1;", []string{"SELECT 1"}, []string{"multi line"}},
		{"same-line block comment", "/* hint */ SELECT 1;", []string{"SELECT 1"}, []string{"hint"}},
		{"empty comment lines", "--\n-- A\n--\nSELECT 1;", []string{"SELECT 1"}, []string{"A"}},
		{"comment inside the statement body", "SELECT 1 /* inner */, 2 FROM t;", []string{"SELECT 1 , 2 FROM t"}, []string{""}},
		{"comment after the first token", "-- before\nSELECT 1 -- after\n;", []string{"SELECT 1"}, []string{"before"}},
		{"semicolon inside a comment", "-- A; B\nSELECT 1;", []string{"SELECT 1"}, []string{"A; B"}},
		{"around a DELIMITER routine", "DELIMITER $$\n-- proc\nCREATE PROCEDURE p()\nBEGIN\n  SELECT 1;\nEND$$\nDELIMITER ;\n-- after\nSELECT 2;",
			[]string{"CREATE PROCEDURE p()\nBEGIN\n  SELECT 1;\nEND", "SELECT 2"}, []string{"proc", "after"}},
		{"MySQL executable comment is not a title", "/*!40101 SET @x = 1 */;\nSELECT 1;", []string{"SELECT 1"}, []string{""}},
		{"CRLF line endings", "-- A\r\nSELECT 1;\r\n-- B\r\nSELECT 2;", []string{"SELECT 1", "SELECT 2"}, []string{"A", "B"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := SplitScript(c.in)
			if len(got) != len(c.sql) {
				t.Fatalf("got %d stmts: %v", len(got), stmts(got))
			}
			for i := range got {
				if got[i].SQL != c.sql[i] || got[i].Comment != c.want[i] {
					t.Fatalf("stmt %d: got [%s] comment [%s], want [%s] comment [%s]",
						i, got[i].SQL, got[i].Comment, c.sql[i], c.want[i])
				}
			}
		})
	}
}

func TestSplitScript_CommentOnly(t *testing.T) {
	if got := SplitScript("-- nothing to run\n# nor this"); len(got) != 0 {
		t.Fatalf("got %v", stmts(got))
	}
}

func TestSplitScript_LongCommentIsCapped(t *testing.T) {
	got := SplitScript("-- " + strings.Repeat("x", maxTitleRunes+100) + "\nSELECT 1;")
	want := strings.Repeat("x", maxTitleRunes) + "…"
	if len(got) != 1 || got[0].Comment != want {
		t.Fatalf("got %d stmts, comment len %d", len(got), len(got[0].Comment))
	}
}

func TestSplitScript_StatementLineWithLeadingComment(t *testing.T) {
	got := SplitScript("-- title\n-- more\nSELECT 1;")
	if len(got) != 1 || got[0].Line != 3 {
		t.Fatalf("got %+v", got)
	}
}

// Result tab titles: the leading comment, else the first FROM table.
func TestStatementTitle(t *testing.T) {
	cases := []struct{ sql, comment, want string }{
		{"SELECT * FROM suiteng_iot.iot_thing_model WHERE id = 1", "", "suiteng_iot.iot_thing_model"},
		{"SELECT * FROM t", "", "t"},
		{"select * from Tbl t", "", "Tbl"},
		{"SELECT a FROM `db`.`t` AS x JOIN y ON y.id = x.id", "", "db.t"},
		{"SELECT * FROM a.b.c e", "", "a.b.c"},
		{"SELECT * FROM 库.表", "", "库.表"},
		{"WITH c AS (SELECT id FROM src) SELECT * FROM c", "", "c"},
		{"SELECT EXTRACT(YEAR FROM created_at) FROM orders", "", "orders"},
		{"SELECT (SELECT max(x) FROM b) FROM a", "", "a"},
		{"SELECT 'from x' AS s FROM real", "", "real"},
		{"SHOW TABLES FROM suiteng_iot", "", "suiteng_iot"},
		{"SELECT * FROM (SELECT id FROM inner_t) x", "", ""},
		{"SELECT * FROM [dbo].[t] WHERE x = 1", "", "dbo.t"},
		{"SELECT 1", "", ""},
		{"DESCRIBE t", "", ""},
		{"SELECT * FROM t", "A. comment", "A. comment"},
		{"SELECT 1", "B", "B"},
	}
	for _, c := range cases {
		got := statementTitle(ScriptStatement{SQL: c.sql, Comment: c.comment})
		if got != c.want {
			t.Errorf("%s (comment %q): got %q, want %q", c.sql, c.comment, got, c.want)
		}
	}
}

func TestIsQueryStatement(t *testing.T) {
	yes := []string{"SELECT 1", "select * from t", "WITH c AS (SELECT 1) SELECT * FROM c", "SHOW TABLES", "DESC t", "DESCRIBE t", "EXPLAIN SELECT 1", "PRAGMA table_info(t)"}
	no := []string{"INSERT INTO t VALUES (1)", "UPDATE t SET a = 1", "DELETE FROM t", "CREATE TABLE t (a INT)", "CALL p()", "SET @a = 1", ""}
	for _, s := range yes {
		if !isQueryStatement(s) {
			t.Errorf("%q should be a query", s)
		}
	}
	for _, s := range no {
		if isQueryStatement(s) {
			t.Errorf("%q should not be a query", s)
		}
	}
}
