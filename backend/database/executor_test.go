package database

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func newScriptTestDB(t *testing.T) (Provider, *sql.DB) {
	t.Helper()
	p, err := NewProvider("sqlite")
	if err != nil {
		t.Fatalf("provider: %v", err)
	}
	db, err := NewDB("sqlite", p.DSN(filepath.Join(t.TempDir(), "script.db"), 0, "", "", "", nil))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return p, db
}

// A multi-statement run reads the query statements instead of only executing
// them: every result set comes back, titled by the comment above it or by the
// first FROM table, while the write statements keep adding to AffectedTotal.
func TestExecuteScript_QueryResults(t *testing.T) {
	p, db := newScriptTestDB(t)
	if _, err := db.Exec(`CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO items (id, name) VALUES (1, 'a'), (2, 'b')`); err != nil {
		t.Fatal(err)
	}

	script := "-- A. all items\n" +
		"SELECT id, name FROM main.items;\n" +
		"INSERT INTO items (id, name) VALUES (3, 'c');\n" +
		"SELECT COUNT(*) AS n FROM main.items;\n" +
		"UPDATE items SET name = 'z' WHERE id = 1;"
	res, err := ExecuteScript(p, db, "main", script)
	if err != nil {
		t.Fatalf("ExecuteScript: %v", err)
	}
	if res.FailedLine != 0 || res.Error != "" {
		t.Fatalf("script failed at line %d: %s", res.FailedLine, res.Error)
	}
	if res.Executed != 4 || res.AffectedTotal != 2 {
		t.Fatalf("executed %d, affected %d; want 4 / 2", res.Executed, res.AffectedTotal)
	}
	if len(res.Results) != 2 {
		t.Fatalf("got %d results: %+v", len(res.Results), res.Results)
	}

	a := res.Results[0]
	if a.Index != 0 || a.Line != 2 || a.Title != "A. all items" ||
		a.SQL != "SELECT id, name FROM main.items" || len(a.Rows) != 2 {
		t.Fatalf("result 0: %+v", a)
	}
	if len(a.Columns) != 2 || a.Columns[0].Name != "id" || fmt.Sprint(a.Rows[0]["name"]) != "a" {
		t.Fatalf("result 0 columns %v, row 0 %v", a.Columns, a.Rows[0])
	}

	b := res.Results[1]
	if b.Index != 2 || b.Line != 4 || b.Title != "main.items" ||
		len(b.Rows) != 1 || fmt.Sprint(b.Rows[0]["n"]) != "3" {
		t.Fatalf("result 1: %+v", b)
	}
}

// The auto limit of ExecuteQuery applies to each query of the script.
func TestExecuteScript_QueryResultsAutoLimit(t *testing.T) {
	p, db := newScriptTestDB(t)
	script := "WITH RECURSIVE seq(x) AS (SELECT 1 UNION ALL SELECT x + 1 FROM seq WHERE x < 150) SELECT * FROM seq;"
	res, err := ExecuteScript(p, db, "main", script)
	if err != nil {
		t.Fatalf("ExecuteScript: %v", err)
	}
	if res.FailedLine != 0 || len(res.Results) != 1 {
		t.Fatalf("failed at %d (%s), %d results", res.FailedLine, res.Error, len(res.Results))
	}
	r := res.Results[0]
	// The CTE body's FROM sits inside the parentheses: the outer FROM names
	// the CTE.
	if r.Title != "seq" || len(r.Rows) != defaultResultLimit || !r.HasMore {
		t.Fatalf("title %q, %d rows, hasMore %v", r.Title, len(r.Rows), r.HasMore)
	}
}

// A failure stops the script but keeps what the earlier queries returned.
func TestExecuteScript_ErrorKeepsEarlierResults(t *testing.T) {
	p, db := newScriptTestDB(t)
	res, err := ExecuteScript(p, db, "main", "SELECT 1 AS one;\nSELECT * FROM no_such_table;")
	if err != nil {
		t.Fatalf("ExecuteScript: %v", err)
	}
	if res.FailedLine != 2 || res.Executed != 1 || res.Error == "" {
		t.Fatalf("failedLine %d, executed %d, error %q", res.FailedLine, res.Executed, res.Error)
	}
	if len(res.Results) != 1 || res.Results[0].Title != "" || len(res.Results[0].Rows) != 1 {
		t.Fatalf("results: %+v", res.Results)
	}
}

func TestScanToAnyColPreservesJavaScriptUnsafeIntegers(t *testing.T) {
	const unsafe int64 = 165247159271165952

	got := scanToAnyCol(unsafe, false)
	if got != "165247159271165952" {
		t.Fatalf("unsafe integer = %#v, want exact decimal string", got)
	}

	if got := scanToAnyCol(int64(javascriptSafeInteger), false); got != javascriptSafeInteger {
		t.Fatalf("safe integer = %#v, want numeric int64", got)
	}
	if got := scanToAnyCol(uint64(javascriptSafeInteger)+1, false); got != "9007199254740992" {
		t.Fatalf("unsafe uint64 = %#v, want exact decimal string", got)
	}
}

func TestExecuteQuerySerializesLargeIntegerAsExactString(t *testing.T) {
	p, db := newScriptTestDB(t)
	if _, err := db.Exec(`CREATE TABLE ids (id INTEGER PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO ids (id) VALUES (165247159271165952)`); err != nil {
		t.Fatal(err)
	}

	result, err := ExecuteQuery(p, db, "main", "SELECT id FROM ids")
	if err != nil {
		t.Fatalf("ExecuteQuery: %v", err)
	}
	if len(result.Rows) != 1 {
		t.Fatalf("got %d rows, want 1", len(result.Rows))
	}
	if got := result.Rows[0]["id"]; got != "165247159271165952" {
		t.Fatalf("query value = %#v, want exact decimal string", got)
	}

	payload, err := QueryResultToJSON(result)
	if err != nil {
		t.Fatalf("QueryResultToJSON: %v", err)
	}
	json := string(payload)
	if !strings.Contains(json, `"id":"165247159271165952"`) {
		t.Fatalf("JSON payload lost the exact integer: %s", json)
	}
	if strings.Contains(json, `"id":165247159271165952`) {
		t.Fatalf("JSON payload still emits an unsafe numeric literal: %s", json)
	}
}
