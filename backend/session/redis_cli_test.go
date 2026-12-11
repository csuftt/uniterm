package session

import (
	"strings"
	"testing"
	"time"

	"github.com/gomodule/redigo/redis"
)

func TestRedisExecute(t *testing.T) {
	mr := newTestRedis(t, "")
	s := newTestSession(t, mr, "")

	// Status, string, int, array and null replies render into the tree.
	reply, err := s.Execute([]string{"SET", "k", "v"})
	if err != nil || reply.Type != "status" || reply.Value != "OK" {
		t.Fatalf("SET: %+v %v", reply, err)
	}
	reply, err = s.Execute([]string{"get", "k"}) // command names are case-insensitive
	if err != nil || reply.Type != "string" || reply.Value != "v" {
		t.Fatalf("GET: %+v %v", reply, err)
	}
	mr.Set("counter", "0")
	reply, err = s.Execute([]string{"INCR", "counter"})
	if err != nil || reply.Type != "int" || reply.Value != "1" {
		t.Fatalf("INCR: %+v %v", reply, err)
	}
	reply, err = s.Execute([]string{"HSET", "h", "f", "1"})
	if err != nil {
		t.Fatalf("HSET: %v", err)
	}
	reply, err = s.Execute([]string{"HGETALL", "h"})
	if err != nil || reply.Type != "array" || len(reply.Items) != 2 ||
		reply.Items[0].Value != "f" || reply.Items[1].Value != "1" {
		t.Fatalf("HGETALL: %+v %v", reply, err)
	}
	reply, err = s.Execute([]string{"GET", "missing"})
	if err != nil || reply.Type != "null" {
		t.Fatalf("GET missing: %+v %v", reply, err)
	}

	// Server-side errors are returned as errors (and keep the message).
	if _, err = s.Execute([]string{"INCR", "k"}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "not an integer") {
		t.Fatalf("INCR on a string must fail with the server error, got %v", err)
	}

	// Connection-state commands never reach the server.
	for _, cmd := range [][]string{{"SELECT", "1"}, {"multi"}, {"EXEC"}, {"subscribe", "ch"}, {"AUTH", "default", "x"}} {
		_, err = s.Execute(cmd)
		if err == nil || !strings.Contains(err.Error(), "not available in the console") {
			t.Fatalf("%v must be refused, got %v", cmd, err)
		}
	}
	if _, err = s.Execute(nil); err == nil || err.Error() != "empty command" {
		t.Fatalf("empty command: %v", err)
	}
}

func TestRedisExecuteReadonly(t *testing.T) {
	mr := newTestRedis(t, "")
	s := newTestSession(t, mr, "")
	mr.Set("k", "v")
	s.readonly = true

	// Reads run (the server's own answer comes back, here a real value).
	reply, err := s.Execute([]string{"GET", "k"})
	if err != nil || reply.Value != "v" {
		t.Fatalf("read-only GET: %+v %v", reply, err)
	}
	if _, err = s.Execute([]string{"TYPE", "k"}); err != nil {
		t.Fatalf("read-only TYPE: %v", err)
	}

	// Writes, state changes and unknown commands are refused BEFORE anything
	// is sent — the error is the policy's, not the server's.
	blocked := [][]string{
		{"SET", "k", "x"}, {"DEL", "k"}, {"FLUSHALL"}, {"FLUSHDB", "ASYNC"},
		{"CONFIG", "SET", "maxmemory", "1"}, {"SCRIPT", "LOAD", "return 1"},
		{"DEBUG", "SET-ACTIVE-EXPIRE", "1"}, {"SHUTDOWN"}, {"CLIENT", "KILL", "ID", "1"},
		{"BITOP", "AND", "dst", "k"}, {"XREADGROUP", "GROUP", "g", "c", "COUNT", "1", "STREAMS", "s", ">"},
		{"JSON.SET", "k", "$", "1"}, {"SOME.FUTURE.WRITE"},
	}
	for _, cmd := range blocked {
		_, err = s.Execute(cmd)
		if err == nil || !strings.HasPrefix(err.Error(), "read-only session:") {
			t.Fatalf("%v must be refused by the read-only policy, got %v", cmd, err)
		}
	}

	// Read-only subcommands of admin commands stay available.
	for _, cmd := range [][]string{{"CONFIG", "GET", "databases"}, {"CLIENT", "LIST"}, {"CLUSTER", "INFO"}, {"SLOWLOG", "GET"}} {
		if _, err = s.Execute(cmd); err != nil && strings.HasPrefix(err.Error(), "read-only session:") {
			t.Fatalf("%v is a read and must pass the policy: %v", cmd, err)
		}
	}

	// Without the switch the same write goes through.
	s.readonly = false
	if _, err = s.Execute([]string{"SET", "k", "x"}); err != nil {
		t.Fatalf("writable SET: %v", err)
	}
}

func TestCommandLog(t *testing.T) {
	mr := newTestRedis(t, "")
	s := newTestSession(t, mr, "")
	mr.Set("a", "1")
	mr.Set("b", "2")

	// Consecutive same-named GUI commands merge into one entry.
	s.do(5*time.Second, "PING")
	s.do(5*time.Second, "TYPE", "a")
	s.do(5*time.Second, "PING")
	s.do(5*time.Second, "PING")
	log := s.CommandLog()
	if len(log) != 3 {
		t.Fatalf("want 3 entries (PING, TYPE, PING×2), got %+v", log)
	}
	if log[0].Command != "PING" || log[0].Repeat != 0 {
		t.Fatalf("first entry: %+v", log[0])
	}
	if log[1].Command != "TYPE a" || log[2].Repeat != 1 {
		t.Fatalf("log: %+v", log)
	}

	// Console commands are logged verbatim and never merged.
	s.Execute([]string{"GET", "a"})
	s.Execute([]string{"GET", "b"})
	log = s.CommandLog()
	if n := len(log); n < 2 || !log[n-2].Console || !log[n-1].Console ||
		log[n-1].Command != "GET b" || log[n-1].Repeat != 0 {
		t.Fatalf("console entries: %+v", log)
	}
}

func TestReplyToJSON(t *testing.T) {
	if r := replyToJSON(nil); r.Type != "null" {
		t.Fatalf("nil: %+v", r)
	}
	if r := replyToJSON(int64(42)); r.Type != "int" || r.Value != "42" {
		t.Fatalf("int: %+v", r)
	}
	r := replyToJSON([]interface{}{[]byte("a"), int64(1), []interface{}{[]byte("x")}})
	if r.Type != "array" || len(r.Items) != 3 || r.Items[2].Type != "array" {
		t.Fatalf("nested array: %+v", r)
	}
	if r := replyToJSON(redis.Error("MOVED 1 1.2.3.4:1")); r.Type != "string" {
		t.Fatalf("redis error value: %+v", r)
	}

	// Oversized replies are capped and flagged with the original size.
	long := strings.Repeat("中", consoleMaxStringRunes+50)
	r = replyToJSON([]byte(long))
	if !r.Truncated || len([]rune(r.Value)) != consoleMaxStringRunes || r.Total != len(long) {
		t.Fatalf("long string not capped: truncated=%v runes=%d total=%d", r.Truncated, len([]rune(r.Value)), r.Total)
	}
	items := make([]interface{}, consoleMaxArrayItems+10)
	for i := range items {
		items[i] = int64(i)
	}
	r = replyToJSON(items)
	if !r.Truncated || len(r.Items) != consoleMaxArrayItems || r.Total != len(items) {
		t.Fatalf("long array not capped: %+v", r)
	}
}

func TestCommandTextClipsArguments(t *testing.T) {
	long := strings.Repeat("x", 500)
	got := commandText("set", []interface{}{"key", long})
	if !strings.HasPrefix(got, "SET key ") || len(got) > 410 {
		t.Fatalf("argument not clipped: %d chars", len(got))
	}
	if got := commandText("TYPE", []interface{}{[]byte("k")}); got != "TYPE k" {
		t.Fatalf("bytes argument: %q", got)
	}
}

func TestRedirectTarget(t *testing.T) {
	for _, tc := range []struct {
		err  error
		addr string
		ask  bool
		ok   bool
	}{
		{redis.Error("MOVED 3999 127.0.0.1:6381"), "127.0.0.1:6381", false, true},
		{redis.Error("ASK 3999 127.0.0.1:6381"), "127.0.0.1:6381", true, true},
		{redis.Error("MOVED 3999 :7379"), ":7379", false, true},
		{redis.Error("CROSSSLOT Keys in request don't hash to the same slot"), "", false, false},
		{nil, "", false, false},
	} {
		addr, ask, ok := redirectTarget(tc.err)
		if addr != tc.addr || ask != tc.ask || ok != tc.ok {
			t.Fatalf("%v: got (%q, %v, %v)", tc.err, addr, ask, ok)
		}
	}
}

func TestCommandCatalog(t *testing.T) {
	kinds := map[string]CommandKind{}
	for _, c := range CommandCatalog() {
		kinds[strings.SplitN(c.Name, " ", 2)[0]] = c.Kind
	}
	for name, want := range map[string]CommandKind{
		"GET": CommandRead, "SET": CommandWrite, "CONFIG": CommandAdmin,
		"BITOP": CommandWrite, "XREADGROUP": CommandWrite, "GETEX": CommandWrite,
		"GEOSEARCH": CommandRead, "HEXPIRE": CommandWrite,
	} {
		if kinds[name] != want {
			t.Fatalf("%s: kind %q, want %q", name, kinds[name], want)
		}
	}
	// ARDM misclassifications must not have come back through the back door.
	if redisReadCommands["BITOP"] || redisReadCommands["XREADGROUP"] {
		t.Fatal("BITOP / XREADGROUP must be writes")
	}
	// Unknown commands are treated conservatively.
	if CommandKindOf("SOME.MODULE.CMD") != CommandWrite {
		t.Fatalf("unknown command kind: %q", CommandKindOf("SOME.MODULE.CMD"))
	}
}
