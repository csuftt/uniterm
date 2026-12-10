package session

// Cluster mode for RedisSession (Another-Redis-Desktop style: the user fills
// in ONE node's host:port and the rest of the topology is auto-discovered).
// CLUSTER SLOTS maps every slot to its master; commands carrying a key route
// to the owning node via the cluster-spec hash (CRC16 modulo 16384, honouring
// hash tags). MOVED replies refresh the slot table and retry once, so
// failovers and resharding are picked up transparently. Everything runs on
// plain redigo pools per master — no cluster client library.

import (
	"fmt"
	"strings"
	"time"

	"github.com/gomodule/redigo/redis"
	"github.com/ys-ll/uniterm/backend/log"
)

const clusterSlotsCount = 16384

// crc16Table is the CCITT/XMODEM table (polynomial 0x1021) used by Redis
// Cluster's slot hash.
var crc16Table = func() [256]uint16 {
	var t [256]uint16
	for i := 0; i < 256; i++ {
		crc := uint16(i) << 8
		for j := 0; j < 8; j++ {
			if crc&0x8000 != 0 {
				crc = crc<<1 ^ 0x1021
			} else {
				crc <<= 1
			}
		}
		t[i] = crc
	}
	return t
}()

// redisCrc16 computes the CRC16 (XMODEM) checksum, the cluster slot hash.
func redisCrc16(data []byte) uint16 {
	var crc uint16
	for _, b := range data {
		crc = crc<<8 ^ crc16Table[byte(crc>>8)^b]
	}
	return crc
}

// keyHashTag extracts the hash-tag part of a key per the cluster spec: the
// text between the first "{" and the next "}", hashed only when non-empty.
func keyHashTag(key string) string {
	open := strings.Index(key, "{")
	if open < 0 {
		return ""
	}
	closeIdx := strings.Index(key[open+1:], "}")
	if closeIdx < 0 || closeIdx == 0 {
		return ""
	}
	return key[open+1 : open+1+closeIdx]
}

// keySlot returns the cluster slot (0..16383) of key.
func keySlot(key string) int {
	tag := keyHashTag(key)
	if tag == "" {
		tag = key
	}
	return int(redisCrc16([]byte(tag)) % clusterSlotsCount)
}

// firstKeyCommands lists the session's commands whose FIRST argument is a key
// (all of them key-position 1). Everything else the session issues (PING,
// INFO, DBSIZE, CONFIG, CLUSTER, SELECT, SCAN) is node-local or overridden.
var firstKeyCommands = map[string]bool{
	"get": true, "set": true, "del": true, "exists": true,
	"type": true, "ttl": true, "expire": true, "persist": true,
	"hgetall": true, "hset": true, "hdel": true,
	"lrange": true, "lpush": true, "rpush": true, "lpop": true, "rpop": true,
	"lset": true, "lrem": true,
	"smembers": true, "sadd": true, "srem": true,
	"zadd": true, "zrem": true,
}

// clusterInfoEnabled decides whether a CLUSTER INFO reply says the node is a
// cluster member. Modern Redis (7.x) only answers CLUSTER INFO when cluster
// mode is on (the command errors otherwise) and its output no longer carries
// a cluster_enabled line — an absent line means enabled. Older builds still
// emit cluster_enabled:0/1, which wins when present.
func clusterInfoEnabled(reply interface{}, err error) bool {
	if err != nil {
		return false
	}
	text, err := redis.String(reply, nil)
	if err != nil || text == "" {
		return false
	}
	enabled := true
	for _, ln := range strings.Split(text, "\n") {
		ln = strings.TrimSpace(ln)
		if strings.HasPrefix(ln, "cluster_enabled:") {
			enabled = strings.TrimSpace(strings.TrimPrefix(ln, "cluster_enabled:")) == "1"
		}
	}
	return enabled
}

// connectCluster connects to the seed node. If it is a real cluster member
// (cluster_enabled=1), the slot table and per-master pools are built; if not
// — the endpoint may be a plain standalone node or a proxy labelled "cluster"
// — the session degrades to a single-node connection over the seed, the same
// tolerance Another Redis Desktop shows, instead of failing the connect.
func (s *RedisSession) connectCluster(config ConnectionConfig) error {
	seed := fmt.Sprintf("%s:%d", config.Host, config.Port)
	opts := redigoDialOptions(config.User, config.Password, config.Proxy)
	conn, err := redis.Dial("tcp", seed, opts...)
	if err != nil {
		return fmt.Errorf("redis cluster seed %s: %w", seed, err)
	}
	reply, err := redis.DoWithTimeout(conn, 10*time.Second, "PING")
	if err != nil {
		conn.Close()
		return fmt.Errorf("redis cluster ping: %w", err)
	}
	if _, err = redis.String(reply, err); err != nil && err != redis.ErrNil {
		conn.Close()
		return fmt.Errorf("redis cluster ping: %w", err)
	}
	info, infoErr := redis.DoWithTimeout(conn, 10*time.Second, "CLUSTER", "INFO")
	conn.Close()

	if clusterInfoEnabled(info, infoErr) {
		s.clusterCfg = &config
		if err := s.refreshClusterSlots(); err != nil {
			return err
		}
		log.Writef("[RedisSession] cluster mode: %d masters discovered", len(s.clusterMasterAddrs()))
		return nil
	}
	// Not (verifiably) a cluster node: fall back to the seed as a plain
	// single-node server. clusterCfg stays nil so every key command uses the
	// regular single-pool path.
	log.Writef("[RedisSession] cluster probe: %s reports no cluster (err=%v) — falling back to single node", seed, infoErr)
	s.pool = s.standalonePool(config)
	return nil
}

// refreshClusterSlots re-reads CLUSTER SLOTS and rebuilds the slot table and
// per-master pools (new masters get pools; retired masters get closed).
func (s *RedisSession) refreshClusterSlots() error {
	seed := s.seedAddr()
	opts := redigoDialOptions(s.clusterCfg.User, s.clusterCfg.Password, s.clusterCfg.Proxy)
	conn, err := redis.Dial("tcp", seed, opts...)
	if err != nil {
		return fmt.Errorf("redis cluster slots: %w", err)
	}
	reply, err := redis.DoWithTimeout(conn, 10*time.Second, "CLUSTER", "SLOTS")
	conn.Close()
	if err != nil {
		return fmt.Errorf("redis cluster slots: %w", err)
	}
	slots := [clusterSlotsCount]string{}
	masters := map[string]bool{seed: true}
	ranges, err := redis.Values(reply, err)
	if err != nil {
		return fmt.Errorf("redis cluster slots: %w", err)
	}
	for _, r := range ranges {
		entry, ok := r.([]interface{})
		if !ok || len(entry) < 3 {
			continue
		}
		start, errA := redis.Int(entry[0], nil)
		end, errB := redis.Int(entry[1], nil)
		node, okN := entry[2].([]interface{})
		if errA != nil || errB != nil || !okN || len(node) < 2 {
			continue
		}
		host, _ := redis.String(node[0], nil)
		port, _ := redis.Int(node[1], nil)
		if host == "" || port <= 0 || start < 0 || end >= clusterSlotsCount {
			continue
		}
		addr := fmt.Sprintf("%s:%d", host, port)
		masters[addr] = true
		for slot := start; slot <= end; slot++ {
			slots[slot] = addr
		}
	}

	s.clusterMu.Lock()
	defer s.clusterMu.Unlock()
	old := s.clusterPools
	pools := make(map[string]*redis.Pool, len(masters))
	for addr := range masters {
		if p, ok := old[addr]; ok {
			delete(old, addr)
			pools[addr] = p
			continue
		}
		pools[addr] = s.clusterPool(addr)
	}
	for addr, p := range old {
		p.Close()
		delete(old, addr)
	}
	s.clusterPools = pools
	s.clusterSlotTable = slots
	return nil
}

// clusterPool returns a pool for one cluster node (no SELECT — cluster has
// only db 0).
func (s *RedisSession) clusterPool(addr string) *redis.Pool {
	cfg := s.clusterCfg
	return &redis.Pool{
		Dial: func() (redis.Conn, error) {
			opts := redigoDialOptions(cfg.User, cfg.Password, cfg.Proxy)
			return redis.Dial("tcp", addr, opts...)
		},
		TestOnBorrow: testOnBorrow,
	}
}

// routeAddr resolves the node that owns cmd's key (first argument) via the
// slot table; key-less commands land on the seed node. An EMPTY key is a
// legal Redis key (slot 0) and routes through the table like any other.
func (s *RedisSession) routeAddr(cmd string, args []interface{}) string {
	key, errKey := redis.String(args[0], nil)
	if errKey != nil {
		return s.seedAddr()
	}
	s.clusterMu.Lock()
	defer s.clusterMu.Unlock()
	addr := s.clusterSlotTable[keySlot(key)]
	if addr == "" {
		return s.seedAddr()
	}
	return addr
}

// seedAddr returns the configured seed node address.
func (s *RedisSession) seedAddr() string {
	s.clusterMu.Lock()
	defer s.clusterMu.Unlock()
	if s.clusterCfg == nil {
		return ""
	}
	return fmt.Sprintf("%s:%d", s.clusterCfg.Host, s.clusterCfg.Port)
}

// doOnPool runs one command on a pooled connection.
func (s *RedisSession) doOnPool(pool *redis.Pool, timeout time.Duration, cmd string, args ...interface{}) (interface{}, error) {
	if pool == nil {
		return nil, fmt.Errorf("not connected")
	}
	conn := pool.Get()
	defer conn.Close()
	return redis.DoWithTimeout(conn, timeout, cmd, args...)
}

// doCluster routes a command and retries once after a MOVED reply (the first
// retry runs on the refreshed slot table, so resharded keys land right).
func (s *RedisSession) doCluster(timeout time.Duration, cmd string, args ...interface{}) (interface{}, error) {
	lower := strings.ToLower(cmd)
	addr := s.seedAddr()
	if firstKeyCommands[lower] && len(args) > 0 {
		addr = s.routeAddr(cmd, args)
	}
	reply, err := s.doOnPool(s.clusterPoolFor(addr), timeout, cmd, args...)
	if err == nil || !isMovedError(err) {
		return reply, err
	}
	// Topology moved under us: refresh and retry once.
	if refreshErr := s.refreshClusterSlots(); refreshErr != nil {
		return reply, err
	}
	if firstKeyCommands[lower] && len(args) > 0 {
		addr = s.routeAddr(cmd, args)
	}
	return s.doOnPool(s.clusterPoolFor(addr), timeout, cmd, args...)
}

// clusterPoolFor returns the pool for addr (nil → not connected).
func (s *RedisSession) clusterPoolFor(addr string) *redis.Pool {
	s.clusterMu.Lock()
	defer s.clusterMu.Unlock()
	return s.clusterPools[addr]
}

// isMovedError reports whether err is a MOVED redirection reply.
func isMovedError(err error) bool {
	if e, ok := err.(redis.Error); ok {
		return strings.HasPrefix(string(e), "MOVED ") || strings.HasPrefix(string(e), "ASK ")
	}
	return false
}

// clusterMasterAddrs lists every known master address (deduplicated).
func (s *RedisSession) clusterMasterAddrs() []string {
	s.clusterMu.Lock()
	defer s.clusterMu.Unlock()
	seen := map[string]bool{}
	addrs := make([]string, 0, len(s.clusterPools))
	for _, addr := range s.clusterSlotTable {
		if addr != "" && !seen[addr] {
			seen[addr] = true
			addrs = append(addrs, addr)
		}
	}
	return addrs
}

// clusterPipeline runs fn against ONE node's pooled connection — the cluster
// variants of TYPE/TTL grouping call it per node.
func (s *RedisSession) clusterPipeline(addr string, timeout time.Duration, fn func(send func(cmd string, args ...interface{}) error, flush func() error, receive func() (interface{}, error)) error) error {
	pool := s.clusterPoolFor(addr)
	if pool == nil {
		return fmt.Errorf("not connected")
	}
	conn := pool.Get()
	defer conn.Close()
	send := func(cmd string, args ...interface{}) error { return conn.Send(cmd, args...) }
	flush := func() error { return conn.Flush() }
	receive := func() (interface{}, error) { return redis.ReceiveWithTimeout(conn, timeout) }
	return fn(send, flush, receive)
}
