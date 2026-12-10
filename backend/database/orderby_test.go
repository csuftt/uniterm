package database

import (
	"strings"
	"testing"
)

func TestInjectOrderByMySQL(t *testing.T) {
	p := &mysqlProvider{}
	cases := []struct {
		name   string
		sql    string
		column string
		desc   bool
		want   string
	}{
		{"bare select", "SELECT * FROM t", "id", false, "SELECT * FROM t ORDER BY `id` ASC"},
		{"with limit", "SELECT * FROM t LIMIT 100", "id", true, "SELECT * FROM t ORDER BY `id` DESC LIMIT 100"},
		{"replaces existing order", "SELECT * FROM t ORDER BY x ASC, y DESC LIMIT 50", "id", false, "SELECT * FROM t ORDER BY `id` ASC LIMIT 50"},
		{"replaces order without limit", "SELECT * FROM t ORDER BY name", "id", true, "SELECT * FROM t ORDER BY `id` DESC"},
		{"literal keywords ignored", "SELECT * FROM t WHERE name = 'order by x limit 5'", "id", false, "SELECT * FROM t WHERE name = 'order by x limit 5' ORDER BY `id` ASC"},
		{"union appends at end", "SELECT a FROM t1 UNION SELECT a FROM t2", "a", false, "SELECT a FROM t1 UNION SELECT a FROM t2 ORDER BY `a` ASC"},
		{"subquery limit ignored", "SELECT * FROM (SELECT * FROM t LIMIT 10) s", "id", false, "SELECT * FROM (SELECT * FROM t LIMIT 10) s ORDER BY `id` ASC"},
		{"trailing semicolon stripped", "SELECT * FROM t;", "id", false, "SELECT * FROM t ORDER BY `id` ASC"},
		{"inserted before limit-offset", "SELECT * FROM t LIMIT 100 OFFSET 200", "id", false, "SELECT * FROM t ORDER BY `id` ASC LIMIT 100 OFFSET 200"},
	}
	for _, c := range cases {
		got, err := InjectOrderBy(p, c.sql, c.column, c.desc)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

func TestInjectOrderByDoubleQuotedDialect(t *testing.T) {
	p := &dmProvider{}
	got, err := InjectOrderBy(p, "SELECT * FROM T FETCH FIRST 100 ROWS ONLY", "APP_ID", true)
	want := `SELECT * FROM T ORDER BY "APP_ID" DESC FETCH FIRST 100 ROWS ONLY`
	if err != nil || got != want {
		t.Errorf("got %q, %v; want %q", got, err, want)
	}
	// A hostile/odd result column name goes through the provider's quoting
	// and can never break out of the identifier.
	got, err = InjectOrderBy(p, "SELECT * FROM T", `na"me`, false)
	want = `SELECT * FROM T ORDER BY "na""me" ASC`
	if err != nil || got != want {
		t.Errorf("got %q, %v; want %q", got, err, want)
	}
}

func TestInjectOrderByErrors(t *testing.T) {
	p := &mysqlProvider{}
	for _, sql := range []string{"SELECT * FROM t", "SELECT * FROM t;"} {
		if _, err := InjectOrderBy(p, sql, "  ", false); err == nil {
			t.Errorf("empty column on %q should error", sql)
		}
	}
	if _, err := InjectOrderBy(p, "   ", "id", false); err == nil {
		t.Error("empty statement should error")
	}
}

// Insertion offsets must respect the original layout: a multi-line statement
// keeps its line breaks with the new clause on its own line.
func TestInjectOrderByMultiline(t *testing.T) {
	p := &mysqlProvider{}
	sql := "SELECT *\nFROM t\nWHERE x = 1\nLIMIT 100"
	got, err := InjectOrderBy(p, sql, "id", true)
	want := "SELECT *\nFROM t\nWHERE x = 1\nORDER BY `id` DESC LIMIT 100"
	if err != nil || got != want {
		t.Errorf("got %q, %v; want %q", got, err, want)
	}
	if strings.Contains(got, "\n\n") {
		t.Error("injector produced a doubled blank line")
	}
}
