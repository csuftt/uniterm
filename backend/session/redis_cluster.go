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
	"net"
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

// firstKeyCommands lists commands whose FIRST argument is a key: the
// session's own commands plus the common key-first commands, so console
// commands go straight to the owning master. Other key commands still work —
// they start on the seed node and follow the MOVED redirect.
var firstKeyCommands = newCommandSet(`
get set del exists unlink type ttl pttl expire pexpire expireat pexpireat persist
setex psetex setnx getset getdel getex mget mset msetnx incr decr incrby decrby
incrbyfloat append strlen getrange setrange getbit setbit bitcount bitpos
bitfield dump restore touch
hgetall hget hmget hlen hkeys hvals hexists hincrby hincrbyfloat hset hsetnx hdel
hscan hrandfield hstrlen
lrange lpush rpush lpop rpop lpushx rpushx lmove blmove rpoplpush brpoplpush lset
lrem ltrim lindex llen linsert lpos
smembers sismember smismember sadd srem scard srandmember spop smove sscan sinter
sunion sdiff sintercard
zadd zrem zscore zmscore zrank zrevrank zcard zcount zlexcount zrange zrevrange
zrangebyscore zrevrangebyscore zrangebylex zrevrangebylex zrangebyscore
zremrangebyrank zremrangebyscore zremrangebylex zincrby zpopmin zpopmax
zrandmember bzpopmin bzpopmax zscan zintercard zinter zunion zdiff
georadius georadius_ro geosearch geohash geopos geodist
xadd xrange xrevrange xlen xdel xtrim xsetid xpending
`)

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
	opts := redigoDialOptions(config.User, config.Password, config.Proxy, config.RedisUseSSL, config.RedisSkipVerify)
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
	opts := redigoDialOptions(s.clusterCfg.User, s.clusterCfg.Password, s.clusterCfg.Proxy, s.clusterCfg.RedisUseSSL, s.clusterCfg.RedisSkipVerify)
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
			opts := redigoDialOptions(cfg.User, cfg.Password, cfg.Proxy, cfg.RedisUseSSL, cfg.RedisSkipVerify)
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

// clusterConfig returns a snapshot of the cluster connection settings.
func (s *RedisSession) clusterConfig() (ConnectionConfig, bool) {
	s.clusterMu.Lock()
	defer s.clusterMu.Unlock()
	if s.clusterCfg == nil {
		return ConnectionConfig{}, false
	}
	return *s.clusterCfg, true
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

// doOnPool runs one command on a pooled connection of the given node
// ("" for single-node sessions) and records it in the command log.
func (s *RedisSession) doOnPool(node string, pool *redis.Pool, timeout time.Duration, cmd string, args ...interface{}) (interface{}, error) {
	if pool == nil {
		return nil, fmt.Errorf("not connected")
	}
	conn := pool.Get()
	defer conn.Close()
	return s.runOnConn(conn, timeout, node, cmd, args...)
}

// doCluster routes a command to the master owning its key and follows
// MOVED / ASK redirects once: known key commands go straight to the right
// node; anything else runs on the seed node first, and when the server
// redirects (an unknown-to-us key command, or a stale slot table after a
// failover / resharding) the command is retried on the node it names.
func (s *RedisSession) doCluster(timeout time.Duration, cmd string, args ...interface{}) (interface{}, error) {
	lower := strings.ToLower(cmd)
	addr := s.seedAddr()
	if firstKeyCommands[lower] && len(args) > 0 {
		addr = s.routeAddr(cmd, args)
	}
	reply, err := s.doOnPool(addr, s.clusterPoolFor(addr), timeout, cmd, args...)
	if err == nil {
		return reply, nil
	}
	target, ask, redirected := redirectTarget(err)
	if !redirected {
		return reply, err
	}
	if firstKeyCommands[lower] {
		// The slot table is stale: reload it so later commands route directly.
		_ = s.refreshClusterSlots()
	}
	if strings.HasPrefix(target, ":") {
		// "MOVED <slot> :port" — the server announced no host.
		if host, _, splitErr := net.SplitHostPort(addr); splitErr == nil {
			target = host + target
		}
	}
	pool := s.ensureClusterPool(target)
	if ask {
		return s.doAsking(pool, timeout, target, cmd, args...)
	}
	return s.doOnPool(target, pool, timeout, cmd, args...)
}

// clusterPoolFor returns the pool for addr (nil → not connected).
func (s *RedisSession) clusterPoolFor(addr string) *redis.Pool {
	s.clusterMu.Lock()
	defer s.clusterMu.Unlock()
	return s.clusterPools[addr]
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

// StopScan aborts a streaming scan in flight (folder tools' pause button).
func (s *RedisSession) StopScan() {
	s.scanStop.Store(true)
}

// KeyMemory is one key's MEMORY USAGE sample.
type KeyMemory struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// pipelinePool runs fn against ONE pooled connection of the given node
// (single-node path of clusterPipeline).
func (s *RedisSession) pipelinePool(node string, pool *redis.Pool, timeout time.Duration, fn func(send func(cmd string, args ...interface{}) error, flush func() error, receive func() (interface{}, error)) error) error {
	if pool == nil {
		return fmt.Errorf("not connected")
	}
	conn := pool.Get()
	defer conn.Close()
	var sent []string
	send := func(cmd string, args ...interface{}) error {
		sent = append(sent, strings.ToUpper(cmd))
		return conn.Send(cmd, args...)
	}
	flush := func() error { return conn.Flush() }
	receive := func() (interface{}, error) { return redis.ReceiveWithTimeout(conn, timeout) }
	start := time.Now()
	err := fn(send, flush, receive)
	s.logPipeline(start, node, sent, err)
	return err
}

// MemoryScanStream walks pattern like ScanAllKeysStream, sampling MEMORY
// USAGE for every matched key (per-node pipelines, one round trip per page)
// and reporting rows through onRow as pages arrive.
func (s *RedisSession) MemoryScanStream(pattern string, maxKeys int64, onRow func(name string, size int64)) (*ScanAllResult, error) {
	return s.ScanAllKeysStream(pattern, maxKeys, func(names []string) {
		// Group the page's keys by owning node, then one pipeline per node.
		byNode := map[string][]int{}
		order := make([]string, 0, 1)
		for i, name := range names {
			addr := s.routeAddr("MEMORY", []interface{}{name})
			if _, seen := byNode[addr]; !seen {
				order = append(order, addr)
			}
			byNode[addr] = append(byNode[addr], i)
		}
		for _, addr := range order {
			idxs := byNode[addr]
			var pool *redis.Pool
			if s.isCluster() {
				pool = s.clusterPoolFor(addr)
			} else {
				pool = s.Client()
			}
			if pool == nil {
				continue
			}
			err := s.pipelinePool(addr, pool, 10*time.Second, func(send func(cmd string, args ...interface{}) error, flush func() error, receive func() (interface{}, error)) error {
				for _, i := range idxs {
					if err := send("MEMORY", "USAGE", names[i]); err != nil {
						return err
					}
				}
				if err := flush(); err != nil {
					return err
				}
				for _, i := range idxs {
					reply, err := receive()
					if err != nil {
						continue
					}
					if n, ok := reply.(int64); ok && n >= 0 {
						onRow(names[i], n)
					}
				}
				return nil
			})
			if err != nil && err != redis.ErrNil {
				log.Writef("memory usage pipeline: %v", err)
			}
		}
	})
}

// DeleteKeys removes exactly the given keys (per-node batched DEL) — used by
// the folder-delete panel, which deletes the keys it listed. Returns the
// number actually deleted.
func (s *RedisSession) DeleteKeys(names []string) (int64, error) {
	if len(names) == 0 {
		return 0, nil
	}
	type group struct {
		addr string
		pool *redis.Pool
		keys []interface{}
	}
	groups := map[string]*group{}
	for _, key := range names {
		var pool *redis.Pool
		addr := ""
		if s.isCluster() {
			addr = s.routeAddr("DEL", []interface{}{key})
			pool = s.clusterPoolFor(addr)
			if pool == nil {
				continue
			}
		} else {
			pool = s.Client()
			if pool == nil {
				return 0, fmt.Errorf("not connected")
			}
		}
		g := groups[addr]
		if g == nil {
			g = &group{addr: addr, pool: pool}
			groups[addr] = g
		}
		g.keys = append(g.keys, key)
	}

	var deleted int64
	const delBatch = 200
	for _, g := range groups {
		for start := 0; start < len(g.keys); start += delBatch {
			end := start + delBatch
			if end > len(g.keys) {
				end = len(g.keys)
			}
			reply, err := s.doOnPool(g.addr, g.pool, 30*time.Second, "DEL", g.keys[start:end]...)
			if err != nil {
				return deleted, fmt.Errorf("del: %w", err)
			}
			if n, ok := reply.(int64); ok {
				deleted += n
			}
		}
	}
	return deleted, nil
}

// DeleteByPattern scans keys matching pattern (names only, no TYPE/TTL
// hydration — deletion does not need it) up to maxKeys, then DELs them in
// per-node batches of 200 (cluster-safe: keys are grouped by owning node).
// Returns the number of keys actually deleted.
func (s *RedisSession) DeleteByPattern(pattern string, maxKeys int64) (int64, error) {
	res, err := s.ScanAllKeysStream(pattern, maxKeys, nil)
	if err != nil {
		return 0, err
	}
	names := make([]string, 0, len(res.Keys))
	for _, k := range res.Keys {
		names = append(names, k.Name)
	}
	return s.DeleteKeys(names)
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
	var sent []string
	send := func(cmd string, args ...interface{}) error {
		sent = append(sent, strings.ToUpper(cmd))
		return conn.Send(cmd, args...)
	}
	flush := func() error { return conn.Flush() }
	receive := func() (interface{}, error) { return redis.ReceiveWithTimeout(conn, timeout) }
	start := time.Now()
	err := fn(send, flush, receive)
	s.logPipeline(start, addr, sent, err)
	return err
}
