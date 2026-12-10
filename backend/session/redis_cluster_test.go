package session

import (
	"testing"
	"time"
)

func TestClusterInfoEnabled(t *testing.T) {
	// Redis 7.x: CLUSTER INFO succeeds (no cluster_enabled line) on members
	// and errors on non-members. The real reply shape is ONE bulk string of
	// CRLF-separated "key: value" lines.
	modern := "cluster_state:ok\r\ncluster_slots_assigned:16384\r\ncluster_known_nodes:6\r\ncluster_size:3\r\n"
	if !clusterInfoExists(t, modern) {
		t.Fatalf("modern cluster reply without cluster_enabled line must read as enabled")
	}
	if !clusterInfoExists(t, "cluster_enabled:1\r\ncluster_state:ok\r\n") {
		t.Fatalf("legacy cluster_enabled:1 must read as enabled")
	}
	if clusterInfoExists(t, "cluster_enabled:0\r\n") {
		t.Fatalf("cluster_enabled:0 must read as disabled")
	}
	if clusterInfoExists(t, "") {
		t.Fatalf("empty reply must read as disabled")
	}
	bulk := []interface{}{} // wrong reply type must read as disabled
	if clusterInfoEnabled(bulk, nil) {
		t.Fatalf("array reply must not parse as enabled")
	}
}

// clusterInfoExists feeds text through clusterInfoEnabled as a bulk reply.
func clusterInfoExists(t *testing.T, text string) bool {
	t.Helper()
	return clusterInfoEnabled([]byte(text), nil)
}

func TestKeySlotVectors(t *testing.T) {
	// Verified against an independent CRC16-XMODEM oracle (crc_hqx).
	if got := keySlot("foo"); got != 12182 {
		t.Fatalf("keySlot(foo) = %d, want 12182", got)
	}
	if got := keySlot("bar"); got != 5061 {
		t.Fatalf("keySlot(bar) = %d, want 5061", got)
	}
	if got := keySlot("baz"); got != 4813 {
		t.Fatalf("keySlot(baz) = %d, want 4813", got)
	}
}

func TestKeySlotHashTags(t *testing.T) {
	// Hash tags: only the {...} part is hashed, so all three agree.
	want := keySlot("user1000")
	if keySlot("{user1000}.following") != want {
		t.Fatalf("tag slot mismatch: %d != %d", keySlot("{user1000}.following"), want)
	}
	if keySlot("{user1000}.followers") != want {
		t.Fatalf("tag slot mismatch: %d != %d", keySlot("{user1000}.followers"), want)
	}
	// Unbalanced brace → whole key is hashed.
	if keySlot("{user1000") != keySlot("{user1000") {
		t.Fatalf("unbalanced brace not deterministic")
	}
}

func TestRedisClusterMode(t *testing.T) {
	mr := newTestRedis(t, "")
	s := newTestSession(t, mr, "")

	mr.Set("a:1", "x")
	mr.Set("b:2", "y")
	mr.Set("plain", "z")

	// Flip the session into cluster mode and discover the (single) master.
	// miniredis answers CLUSTER SLOTS with one node covering 0..16383, which
	// exercises the discovery + routing path end-to-end.
	cfg := mrConnectConfig(mr, "")
	cfg.RedisMode = "cluster"
	s.clusterCfg = &cfg
	if err := s.refreshClusterSlots(); err != nil {
		t.Fatalf("refresh slots: %v", err)
	}
	if addrs := s.clusterMasterAddrs(); len(addrs) != 1 {
		t.Fatalf("masters: got %v", addrs)
	}

	// Key commands route through the slot table.
	v, err := s.do(5*time.Second, "GET", "a:1")
	if err != nil {
		t.Fatalf("cluster GET: %v", err)
	}
	if sv, _ := redisString(v); sv != "x" {
		t.Fatalf("cluster GET: got %q", sv)
	}

	// DB topology: cluster has only db 0.
	if n, err := s.DBCount(); err != nil || n != 1 {
		t.Fatalf("DBCount: %d, %v", n, err)
	}
	if err := s.SwitchDB(1); err == nil {
		t.Fatalf("SwitchDB(1) must fail on cluster")
	}
	if err := s.SwitchDB(0); err != nil {
		t.Fatalf("SwitchDB(0): %v", err)
	}

	// Sizes aggregate over masters (one master here).
	if n, err := s.DBSize(); err != nil || n != 3 {
		t.Fatalf("DBSize: %d, %v", n, err)
	}
	if ks, err := s.KeyspaceInfo(); err != nil || ks[0] != 3 {
		t.Fatalf("KeyspaceInfo: %v, %v", ks, err)
	}

	// Full search scans the masters and hydrates via per-node pipelines.
	result, err := s.ScanAllKeys("*", 10000)
	if err != nil {
		t.Fatalf("ScanAllKeys: %v", err)
	}
	if len(result.Keys) != 3 || result.Truncated {
		t.Fatalf("ScanAllKeys: got %d keys %+v truncated=%v", len(result.Keys), result.Keys, result.Truncated)
	}
	for _, k := range result.Keys {
		if k.Type != "string" {
			t.Fatalf("key %s: type %q", k.Name, k.Type)
		}
	}

	// Cap still truncates.
	result, err = s.ScanAllKeys("*", 1)
	if err != nil || len(result.Keys) != 1 || !result.Truncated {
		t.Fatalf("ScanAllKeys capped: %d keys, %v, truncated=%v", len(result.Keys), err, result != nil && result.Truncated)
	}
}

func TestRedisScanAllKeysStream(t *testing.T) {
	mr := newTestRedis(t, "")
	s := newTestSession(t, mr, "")

	mr.Set("user:1", "a")
	mr.Set("user:2", "b")
	mr.Set("other:1", "x")

	// The stream callback receives each page's fresh names as they arrive.
	var streamed []string
	result, err := s.ScanAllKeysStream("user:*", 10000, func(names []string) {
		streamed = append(streamed, names...)
	})
	if err != nil {
		t.Fatalf("stream scan: %v", err)
	}
	if len(streamed) != 2 {
		t.Fatalf("streamed names: %v", streamed)
	}
	if len(result.Keys) != 2 || result.Truncated {
		t.Fatalf("stream result: %d keys, truncated=%v", len(result.Keys), result.Truncated)
	}
}

// redisString converts a redigo bulk reply ([]byte) to a string.
func redisString(v interface{}) (string, error) {
	switch t := v.(type) {
	case []byte:
		return string(t), nil
	case string:
		return t, nil
	}
	return "", nil
}
