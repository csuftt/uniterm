package database

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildTableSelectSQLUnpaged(t *testing.T) {
	p := &mysqlProvider{}
	opts := BrowseOptions{
		RawWhere:   "id >= 2",
		RawOrderBy: "id DESC",
		Filters:    []TableFilter{{Column: "name", Op: "equals", Value: "a"}},
	}
	query, args, err := buildTableSelectSQL(p, "mydb", "items", map[string]bool{"id": true, "name": true}, opts, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"FROM `mydb`.`items`", "(id >= 2)", "`name` = ?", "ORDER BY id DESC"} {
		if !strings.Contains(query, want) {
			t.Fatalf("query missing %q: %s", want, query)
		}
	}
	if strings.Contains(query, "LIMIT") || strings.Contains(query, "OFFSET") {
		t.Fatalf("export query must not paginate: %s", query)
	}
	if len(args) != 1 || args[0] != "a" {
		t.Fatalf("args = %#v", args)
	}
}

func TestExportTableCSVStreamsAllMatchingRows(t *testing.T) {
	p, db := testTableDB(t)
	for _, row := range []struct {
		id   int
		name string
		qty  any
	}{
		{1, "a", 10},
		{2, `b,"quoted"`, nil},
		{3, "c\nline", 30},
		{4, "a2", 40},
	} {
		if _, err := db.Exec(`INSERT INTO items (id, name, qty) VALUES (?, ?, ?)`, row.id, row.name, row.qty); err != nil {
			t.Fatal(err)
		}
	}
	dest := filepath.Join(t.TempDir(), "out.csv")
	var progressCalls int
	rows, bytes, err := ExportTableCSV(context.Background(), p, db, "main", "items", dest, BrowseOptions{
		RawWhere: "id >= 2", RawOrderBy: "id DESC",
	}, func(r, b int64) {
		progressCalls++
		if r < 0 || b < 0 {
			t.Errorf("negative progress: rows=%d bytes=%d", r, b)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if rows != 3 {
		t.Fatalf("rows = %d, want 3", rows)
	}
	data, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if int64(len(data)) != bytes {
		t.Fatalf("bytes = %d, file size = %d", bytes, len(data))
	}
	if progressCalls == 0 {
		t.Fatal("expected progress callbacks")
	}
	if !strings.HasPrefix(string(data), "\xEF\xBB\xBFid,name,qty\r\n") {
		t.Fatalf("unexpected CSV prefix: %q", string(data[:min(40, len(data))]))
	}
	wantBody := "4,a2,40\r\n3,\"c\r\nline\",30\r\n2,\"b,\"\"quoted\"\"\",\r\n"
	if string(data) != "\xEF\xBB\xBFid,name,qty\r\n"+wantBody {
		t.Fatalf("CSV mismatch:\n%q", string(data))
	}
	// The destination directory must not keep temp files after commit.
	entries, err := os.ReadDir(filepath.Dir(dest))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "out.csv" {
		t.Fatalf("unexpected files after export: %v", entries)
	}
}

func TestExportTableCSVEmptyResultKeepsHeader(t *testing.T) {
	p, db := testTableDB(t)
	dest := filepath.Join(t.TempDir(), "empty.csv")
	rows, _, err := ExportTableCSV(context.Background(), p, db, "main", "items", dest, BrowseOptions{
		RawWhere: "id < 0",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if rows != 0 {
		t.Fatalf("rows = %d, want 0", rows)
	}
	data, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "\xEF\xBB\xBFid,name,qty\r\n" {
		t.Fatalf("CSV = %q", string(data))
	}
}

func TestExportTableCSVCancelLeavesDestinationUntouched(t *testing.T) {
	p, db := testTableDB(t)
	for id := 1; id <= 50; id++ {
		if _, err := db.Exec(`INSERT INTO items (id, name, qty) VALUES (?, ?, ?)`, id, fmt.Sprintf("row-%d", id), id); err != nil {
			t.Fatal(err)
		}
	}
	dest := filepath.Join(t.TempDir(), "keep.csv")
	const oldContent = "previous export"
	if err := os.WriteFile(dest, []byte(oldContent), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rows, _, err := ExportTableCSV(ctx, p, db, "main", "items", dest, BrowseOptions{}, func(r, b int64) {
		cancel()
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if rows >= 50 {
		t.Fatalf("expected cancellation before full scan, rows=%d", rows)
	}
	data, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != oldContent {
		t.Fatalf("destination was modified: %q", string(data))
	}
	entries, err := os.ReadDir(filepath.Dir(dest))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "keep.csv" {
		t.Fatalf("temp file left behind: %v", entries)
	}
}
