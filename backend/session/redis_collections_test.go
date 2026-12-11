package session

import (
	"fmt"
	"testing"

	"github.com/alicebob/miniredis/v2"
)

func TestGlobMatch(t *testing.T) {
	cases := []struct {
		pattern, s string
		want       bool
	}{
		{"*", "anything/with/slashes", true},
		{"*son*", "jackson", true},
		{"*son*", "johnson", true},
		{"*son*", "nothing", false},
		{"user:?", "user:1", true},
		{"user:?", "user:12", false},
		{"[a-c]x", "bx", true},
		{"[a-c]x", "dx", false},
		{"[^a-c]x", "dx", true},
		{"[^a-c]x", "bx", false},
		{`a\*b`, "a*b", true},
		{`a\*b`, "axb", false},
		{"a[b", "a[b", true},
		{"*end", "the-end", true},
		{"*end", "the-ending", false},
		{"中文*", "中文值", true},
		{"", "", true},
		{"", "x", false},
		{"a*b*c", "aXbYc", true},
		{"a*b*c", "aXbY", false},
	}
	for _, c := range cases {
		if got := globMatch(c.pattern, c.s); got != c.want {
			t.Fatalf("globMatch(%q, %q) = %v, want %v", c.pattern, c.s, got, c.want)
		}
	}
}

func mustPage(t *testing.T, s *RedisSession, kind, key, pattern string, cursor, count int64) *CollectionPage {
	t.Helper()
	page, err := s.ScanCollection(kind, key, pattern, cursor, count)
	if err != nil {
		t.Fatalf("ScanCollection(%s %s %q @%d): %v", kind, key, pattern, cursor, err)
	}
	return page
}

// collectAll walks a collection until every page is read. How many pages
// that takes is up to the server (COUNT is a hint).
func collectAll(t *testing.T, s *RedisSession, kind, key, pattern string, count int64) []CollectionRow {
	t.Helper()
	var rows []CollectionRow
	var cursor int64
	for i := 0; i < 100; i++ {
		page := mustPage(t, s, kind, key, pattern, cursor, count)
		rows = append(rows, page.Rows...)
		if page.Done {
			return rows
		}
		if page.NextCursor <= cursor && len(page.Rows) == 0 {
			t.Fatalf("ScanCollection(%s) made no progress at cursor %d", kind, cursor)
		}
		cursor = page.NextCursor
	}
	t.Fatalf("ScanCollection(%s) never finished", kind)
	return nil
}

func TestScanCollection(t *testing.T) {
	mr := newTestRedis(t, "")
	s := newTestSession(t, mr, "")

	// Hash: two pages cover all six fields, no duplicates.
	for i := 0; i < 6; i++ {
		mr.HSet("h", fmt.Sprintf("f%d", i), fmt.Sprintf("v%d", i))
	}
	first := mustPage(t, s, "hash", "h", "", 0, 4)
	if first.Total != 6 || len(first.Rows) == 0 || len(first.Rows) > 6 {
		t.Fatalf("hash first page: %+v", first)
	}
	seen := map[string]string{}
	for _, r := range collectAll(t, s, "hash", "h", "", 4) {
		seen[r.Member] = r.Value
	}
	if len(seen) != 6 || seen["f3"] != "v3" {
		t.Fatalf("hash pages: %v", seen)
	}
	if p := mustPage(t, s, "hash", "h", "f1*", 0, 100); len(p.Rows) != 1 || p.Rows[0].Member != "f1" || !p.Done {
		t.Fatalf("hash with pattern: %+v", p)
	}

	// Set.
	mr.SetAdd("s", "a", "b", "c")
	setRows := collectAll(t, s, "set", "s", "", 2)
	if len(setRows) != 3 || setRows[0].Value != "" || setRows[0].Score != "" {
		t.Fatalf("set: %+v", setRows)
	}

	// Sorted set: score travels as text.
	mr.ZAdd("z", 1.5, "m1")
	mr.ZAdd("z", 2, "m2")
	if p := mustPage(t, s, "zset", "z", "", 0, 100); p.Total != 2 || len(p.Rows) != 2 || p.Rows[0].Member != "m1" || p.Rows[0].Score == "" {
		t.Fatalf("zset: %+v", p)
	}

	// List: index windows, then a filtered page.
	for i := 0; i < 11; i++ {
		mr.RPush("l", fmt.Sprintf("item%d", i))
	}
	p := mustPage(t, s, "list", "l", "", 0, 4)
	if p.Total != 11 || len(p.Rows) != 4 || p.NextCursor != 4 || p.Done || p.Rows[3].Index != 3 || p.Rows[3].Value != "item3" {
		t.Fatalf("list first page: %+v", p)
	}
	if p = mustPage(t, s, "list", "l", "", 4, 100); len(p.Rows) != 7 || !p.Done {
		t.Fatalf("list rest: %+v", p)
	}
	if p = mustPage(t, s, "list", "l", "*1*", 0, 100); len(p.Rows) != 2 || p.Rows[0].Index != 1 || p.Rows[1].Index != 10 || !p.Done {
		t.Fatalf("list filtered: %+v", p)
	}
	if p = mustPage(t, s, "list", "l", "item?", 0, 1); len(p.Rows) != 1 || p.Rows[0].Value != "item0" || p.NextCursor != 1 || p.Done {
		t.Fatalf("list filtered first page: %+v", p)
	}

	// Missing key: an empty, complete page; unknown kind: an error.
	if p = mustPage(t, s, "hash", "nope", "", 0, 10); p.Total != 0 || len(p.Rows) != 0 || !p.Done {
		t.Fatalf("missing key: %+v", p)
	}
	if _, err := s.ScanCollection("stream", "l", "", 0, 10); err == nil {
		t.Fatal("unknown kind must fail")
	}
}

func listValues(mr *miniredis.Miniredis, key string) []string {
	v, _ := mr.List(key)
	return v
}

func TestApplyListEdits(t *testing.T) {
	mr := newTestRedis(t, "")
	s := newTestSession(t, mr, "")
	mr.RPush("l", "a", "b", "c", "c", "d")

	// Edit, remove one index (duplicates untouched) and append in one go.
	if err := s.ApplyListEdits("l", []ListEdit{{Index: 1, Value: "B"}}, []int64{2}, []string{"e"}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	got := listValues(mr, "l")
	want := []string{"a", "B", "c", "d", "e"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("list = %v, want %v", got, want)
	}

	// Removing several indices.
	mr.Del("l")
	mr.RPush("l", "1", "2", "3", "4", "5")
	if err := s.ApplyListEdits("l", nil, []int64{0, 2, 4}, nil); err != nil {
		t.Fatalf("apply removals: %v", err)
	}
	if got = listValues(mr, "l"); fmt.Sprint(got) != fmt.Sprint([]string{"2", "4"}) {
		t.Fatalf("list = %v", got)
	}

	// An index past the end is reported, not ignored.
	if err := s.ApplyListEdits("l", []ListEdit{{Index: 9, Value: "x"}}, nil, nil); err == nil {
		t.Fatal("out-of-range LSET must fail")
	}
	// The failed pipeline must not leave the pooled connection desynced.
	if v, err := s.do(5e9, "LLEN", "l"); err != nil || v.(int64) != 2 {
		t.Fatalf("connection out of sync after a failed pipeline: %v %v", v, err)
	}
	if err := s.ApplyListEdits("l", nil, nil, nil); err != nil {
		t.Fatalf("no-op: %v", err)
	}
}

func TestHashSetMany(t *testing.T) {
	mr := newTestRedis(t, "")
	s := newTestSession(t, mr, "")
	if err := s.HashSetMany("h", [][]string{{"a", "1"}, {"b", "2"}}); err != nil {
		t.Fatalf("hset many: %v", err)
	}
	if v := mr.HGet("h", "b"); v != "2" {
		t.Fatalf("h[b] = %q", v)
	}
	if err := s.HashSetMany("h", [][]string{{"bad"}}); err == nil {
		t.Fatal("malformed pair must fail")
	}
	if err := s.HashSetMany("h", nil); err != nil {
		t.Fatalf("no-op: %v", err)
	}
}

func TestHashFieldTTL(t *testing.T) {
	mr := newTestRedis(t, "")
	s := newTestSession(t, mr, "")
	mr.HSet("h", "a", "1", "b", "2")

	// -1 = no expiry, -2 = the field does not exist.
	ttls, err := s.HashFieldTTL("h", []string{"a", "b", "zz"})
	if err != nil || fmt.Sprint(ttls) != "[-1 -1 -2]" {
		t.Fatalf("httl: %v %v", ttls, err)
	}
	if _, err = s.HashFieldExpire("h", []string{"a"}, 100); err != nil {
		t.Fatalf("hexpire: %v", err)
	}
	if ttls, err = s.HashFieldTTL("h", []string{"a", "b"}); err != nil || ttls[0] <= 0 || ttls[0] > 100 || ttls[1] != -1 {
		t.Fatalf("httl after hexpire: %v %v", ttls, err)
	}
	// A negative value clears the expiry (HPERSIST).
	if _, err = s.HashFieldExpire("h", []string{"a"}, -1); err != nil {
		t.Fatalf("hpersist: %v", err)
	}
	if ttls, err = s.HashFieldTTL("h", []string{"a"}); err != nil || ttls[0] != -1 {
		t.Fatalf("httl after hpersist: %v %v", ttls, err)
	}
	if ttls, err = s.HashFieldTTL("h", nil); err != nil || len(ttls) != 0 {
		t.Fatalf("no fields: %v %v", ttls, err)
	}
}
