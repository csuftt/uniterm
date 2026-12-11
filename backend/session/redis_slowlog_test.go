package session

import "testing"

func TestParseSlowLogReply(t *testing.T) {
	reply := []interface{}{
		[]interface{}{int64(14), int64(1309448221), int64(15), []interface{}{[]byte("ping")}, []byte("1.2.3.4:56604"), []byte("worker-123")},
		[]interface{}{int64(13), int64(1309448220), int64(2450), []interface{}{[]byte("hgetall"), []byte("user:1")}},
		[]interface{}{int64(12)}, // malformed record: skipped, not fatal
	}
	got := parseSlowLogReply(reply, "n1:6379")
	if len(got) != 2 {
		t.Fatalf("want 2 entries, got %d (%+v)", len(got), got)
	}
	first := got[0]
	if first.Node != "n1:6379" || first.ID != 14 || first.Timestamp != 1309448221 || first.ExecUS != 15 {
		t.Fatalf("scalar fields wrong: %+v", first)
	}
	if len(first.Command) != 1 || first.Command[0] != "ping" {
		t.Fatalf("command wrong: %v", first.Command)
	}
	if first.Client != "1.2.3.4:56604" || first.Name != "worker-123" {
		t.Fatalf("client/name wrong: %q %q", first.Client, first.Name)
	}
	second := got[1]
	if len(second.Command) != 2 || second.Command[1] != "user:1" || second.Client != "" {
		t.Fatalf("record without client/name parsed wrong: %+v", second)
	}
}
