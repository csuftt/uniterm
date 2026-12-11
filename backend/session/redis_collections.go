package session

// Paged access to the four collection types (hash / list / set / zset) for
// the value editor, plus the editors' index-based batch saves. The editor
// never loads a whole collection: it asks for pages of `count` rows,
// optionally filtered by a glob pattern (the in-collection search), and
// saves only the differences of the part it has loaded.

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gomodule/redigo/redis"
)

// CollectionRow is one element of a collection page. Which fields are set
// depends on the kind: hash → Member (the field) + Value; list → Index +
// Value; set → Member; zset → Member + Score.
type CollectionRow struct {
	Index  int64  `json:"index,omitempty"`
	Member string `json:"member,omitempty"`
	Value  string `json:"value,omitempty"`
	Score  string `json:"score,omitempty"`
}

// CollectionPage is one page of a collection.
type CollectionPage struct {
	Total      int64           `json:"total"`      // HLEN / LLEN / SCARD / ZCARD
	NextCursor int64           `json:"nextCursor"` // SCAN cursor, or the next list index
	Done       bool            `json:"done"`       // every matching element is loaded
	Rows       []CollectionRow `json:"rows"`
}

const (
	collectionPageSize = 1000
	// scanRounds caps the SCAN calls one page may need: with a restrictive
	// MATCH, SCAN keeps returning (nearly) empty pages.
	scanRounds = 200
	// listSearchWindow is the LRANGE step used while filtering a list.
	listSearchWindow = 1000
)

// ScanCollection returns one page of a hash / list / set / zset value.
// cursor continues a previous page (SCAN cursor, or the next list index);
// pattern is a Redis glob ("*" or "" for no filter).
func (s *RedisSession) ScanCollection(kind, key, pattern string, cursor int64, count int64) (*CollectionPage, error) {
	if count <= 0 || count > collectionPageSize {
		count = 200
	}
	if pattern == "" {
		pattern = "*"
	}
	page := &CollectionPage{Rows: []CollectionRow{}}
	var err error
	switch strings.ToLower(kind) {
	case "hash", "set", "zset":
		err = s.scanCollectionScan(strings.ToLower(kind), key, pattern, cursor, count, page)
	case "list":
		err = s.scanList(key, pattern, cursor, count, page)
	default:
		return nil, fmt.Errorf("unknown collection kind %q", kind)
	}
	if err != nil {
		return nil, err
	}
	return page, nil
}

// scanCollectionScan pages a hash / set / zset through its SCAN command,
// reading until `count` matching elements are gathered or the cursor wraps.
func (s *RedisSession) scanCollectionScan(kind, key, pattern string, cursor int64, count int64, page *CollectionPage) error {
	var cmd, lenCmd string
	switch kind {
	case "hash":
		cmd, lenCmd = "HSCAN", "HLEN"
	case "set":
		cmd, lenCmd = "SSCAN", "SCARD"
	default:
		cmd, lenCmd = "ZSCAN", "ZCARD"
	}
	total, err := redis.Int64(s.do(5*time.Second, lenCmd, key))
	if err != nil {
		return fmt.Errorf("%s: %w", strings.ToLower(lenCmd), err)
	}
	page.Total = total
	for round := 0; round < scanRounds && int64(len(page.Rows)) < count; round++ {
		reply, err := s.do(10*time.Second, cmd, key, strconv.FormatInt(cursor, 10), "MATCH", pattern, "COUNT", count)
		if err != nil {
			return fmt.Errorf("%s: %w", strings.ToLower(cmd), err)
		}
		items, next, err := parseScanReply(reply)
		if err != nil {
			return err
		}
		switch kind {
		case "hash":
			for i := 0; i+1 < len(items); i += 2 {
				page.Rows = append(page.Rows, CollectionRow{Member: items[i], Value: items[i+1]})
			}
		case "set":
			for _, m := range items {
				page.Rows = append(page.Rows, CollectionRow{Member: m})
			}
		default:
			for i := 0; i+1 < len(items); i += 2 {
				page.Rows = append(page.Rows, CollectionRow{Member: items[i], Score: items[i+1]})
			}
		}
		cursor = int64(next)
		if cursor == 0 {
			break
		}
	}
	page.NextCursor = cursor
	page.Done = cursor == 0
	return nil
}

// scanList pages through LRANGE. Without a filter it is a plain index
// window; with one, windows are read until `count` elements match or the
// list ends (LRANGE cannot filter server-side).
func (s *RedisSession) scanList(key, pattern string, cursor int64, count int64, page *CollectionPage) error {
	total, err := redis.Int64(s.do(5*time.Second, "LLEN", key))
	if err != nil {
		return fmt.Errorf("llen: %w", err)
	}
	page.Total = total
	if cursor < 0 {
		cursor = 0
	}
	start := cursor
	for start < total && int64(len(page.Rows)) < count {
		end := start + listSearchWindow - 1
		if end > total-1 {
			end = total - 1
		}
		reply, err := s.do(10*time.Second, "LRANGE", key, start, end)
		if err != nil {
			return fmt.Errorf("lrange: %w", err)
		}
		values, err := redis.Strings(reply, nil)
		if err != nil {
			return fmt.Errorf("lrange: %w", err)
		}
		for i, v := range values {
			if pattern == "*" || globMatch(pattern, v) {
				page.Rows = append(page.Rows, CollectionRow{Index: start + int64(i), Value: v})
				if int64(len(page.Rows)) >= count {
					start += int64(i) + 1
					page.NextCursor, page.Done = start, start >= total
					return nil
				}
			}
		}
		if len(values) == 0 {
			break // the list shrank underneath us
		}
		start += int64(len(values))
	}
	page.NextCursor, page.Done = start, start >= total
	return nil
}

// globMatch implements Redis glob matching as used by MATCH: * any run of
// characters, ? one character, [set] one character of the set (^ negates,
// a-z ranges), \x a literal x. Matching is byte-wise, like Redis.
func globMatch(pattern, s string) bool {
	var p, i int
	starP, starS := -1, 0
	for i < len(s) {
		if p < len(pattern) {
			switch c := pattern[p]; c {
			case '*':
				starP, starS = p, i
				p++
				continue
			case '?':
				p++
				i++
				continue
			case '[':
				if end := strings.IndexByte(pattern[p:], ']'); end > 1 {
					if charClassMatch(pattern[p+1:p+end], s[i]) {
						p += end + 1
						i++
						continue
					}
				} else if s[i] == '[' { // no closing bracket: a literal '['
					p++
					i++
					continue
				}
			case '\\':
				if p+1 < len(pattern) {
					p++
					if pattern[p] == s[i] {
						p++
						i++
						continue
					}
				}
			default:
				if c == s[i] {
					p++
					i++
					continue
				}
			}
		}
		// Mismatch: backtrack to the last '*' and let it swallow one more
		// character.
		if starP < 0 {
			return false
		}
		starS++
		p, i = starP+1, starS
	}
	for p < len(pattern) && pattern[p] == '*' {
		p++
	}
	return p == len(pattern)
}

// charClassMatch reports whether b is in a glob character class body.
func charClassMatch(class string, b byte) bool {
	negate := false
	if strings.HasPrefix(class, "^") {
		negate, class = true, class[1:]
	}
	match := false
	for i := 0; i < len(class); {
		switch {
		case class[i] == '\\' && i+1 < len(class):
			if class[i+1] == b {
				match = true
			}
			i += 2
		case i+2 < len(class) && class[i+1] == '-':
			if class[i] <= b && b <= class[i+2] {
				match = true
			}
			i += 3
		default:
			if class[i] == b {
				match = true
			}
			i++
		}
	}
	return match != negate
}

// ── Batch saves ──────────────────────────────────────────────────────────

// ListEdit is one LSET of the list editor's save.
type ListEdit struct {
	Index int64  `json:"index"`
	Value string `json:"value"`
}

// listTombstone is a value no application would ever store: positions being
// deleted are first overwritten with it.
func listTombstone() string {
	buf := make([]byte, 8)
	_, _ = rand.Read(buf)
	return "\x00uniterm-tomb:" + hex.EncodeToString(buf)
}

// toArgs converts strings to command arguments.
func toArgs(values []string) []interface{} {
	out := make([]interface{}, len(values))
	for i, v := range values {
		out[i] = v
	}
	return out
}

// ApplyListEdits saves the list editor's changes in one pipeline:
//
//  1. every edit → LSET index value;
//  2. every removed index → LSET index <tombstone>, then ONE
//     LREM key <len(removed)> <tombstone>: there is no "delete by index",
//     so the doomed positions are marked with a unique value first;
//  3. appended values → one RPUSH.
//
// Parts of the list the editor never loaded are not touched.
func (s *RedisSession) ApplyListEdits(key string, sets []ListEdit, removed []int64, appends []string) error {
	if len(sets) == 0 && len(removed) == 0 && len(appends) == 0 {
		return nil
	}
	tomb := listTombstone()
	run := func(send func(cmd string, args ...interface{}) error, flush func() error, receive func() (interface{}, error)) error {
		n := 0
		for _, e := range sets {
			if err := send("LSET", key, e.Index, e.Value); err != nil {
				return err
			}
			n++
		}
		for _, idx := range removed {
			if err := send("LSET", key, idx, tomb); err != nil {
				return err
			}
			n++
		}
		if len(removed) > 0 {
			if err := send("LREM", key, len(removed), tomb); err != nil {
				return err
			}
			n++
		}
		if len(appends) > 0 {
			if err := send("RPUSH", append([]interface{}{key}, toArgs(appends)...)...); err != nil {
				return err
			}
			n++
		}
		if err := flush(); err != nil {
			return err
		}
		// Read every reply even after a failure, so the pooled connection
		// never goes back with unread data in its buffer.
		var firstErr error
		for i := 0; i < n; i++ {
			if _, err := receive(); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		return firstErr
	}
	if s.isCluster() {
		return s.clusterPipeline(s.routeAddr("LSET", []interface{}{key}), 30*time.Second, run)
	}
	return s.pipeline(30*time.Second, run)
}

// HashSetMany writes several hash fields in one HSET.
func (s *RedisSession) HashSetMany(key string, pairs [][]string) error {
	if len(pairs) == 0 {
		return nil
	}
	args := []interface{}{key}
	for _, p := range pairs {
		if len(p) != 2 {
			return fmt.Errorf("hash pair: want [field, value]")
		}
		args = append(args, p[0], p[1])
	}
	_, err := s.do(30*time.Second, "HSET", args...)
	return err
}

// ── Hash field TTL (Redis 7.4+) ──────────────────────────────────────────

// HashFieldTTL returns the remaining time to live, in seconds, of each hash
// field (HTTL): -1 no expiry, -2 the field does not exist, -3 the hash does
// not exist.
func (s *RedisSession) HashFieldTTL(key string, fields []string) ([]int64, error) {
	if len(fields) == 0 {
		return []int64{}, nil
	}
	args := []interface{}{key, "FIELDS", len(fields)}
	args = append(args, toArgs(fields)...)
	return redis.Int64s(s.do(10*time.Second, "HTTL", args...))
}

// HashFieldExpire sets the TTL of hash fields in seconds (HEXPIRE); a
// negative value clears it instead (HPERSIST). The result holds the
// per-field status code of the command.
func (s *RedisSession) HashFieldExpire(key string, fields []string, seconds int64) ([]int64, error) {
	if len(fields) == 0 {
		return []int64{}, nil
	}
	cmd := "HEXPIRE"
	args := []interface{}{key}
	if seconds >= 0 {
		args = append(args, seconds)
	} else {
		cmd = "HPERSIST"
	}
	args = append(args, "FIELDS", len(fields))
	args = append(args, toArgs(fields)...)
	return redis.Int64s(s.do(10*time.Second, cmd, args...))
}
