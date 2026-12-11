package session

// Slow log (SLOWLOG): the server-side log of commands that took longer than
// the slowlog-log-slower-than threshold. SLOWLOG is node-local, so cluster
// mode queries every master and tags each entry with its node.

import (
	"fmt"
	"time"

	"github.com/gomodule/redigo/redis"
)

// slowLogMax caps how many entries one request may fetch per node.
const slowLogMax = 256

// SlowLogEntry is one SLOWLOG GET record.
type SlowLogEntry struct {
	Node      string   `json:"node,omitempty"` // cluster master that owns the entry
	ID        int64    `json:"id"`
	Timestamp int64    `json:"timestamp"` // unix seconds
	ExecUS    int64    `json:"execUs"`    // execution time in microseconds
	Command   []string `json:"command"`
	Client    string   `json:"client"`
	Name      string   `json:"name"`
}

// parseSlowLogReply converts a SLOWLOG GET reply into entries. Every record
// is [id, timestamp, duration_us, [args...], client, name]; malformed rows
// are skipped rather than failing the whole list.
func parseSlowLogReply(reply interface{}, node string) []SlowLogEntry {
	rows, err := redis.Values(reply, nil)
	if err != nil {
		return nil
	}
	entries := make([]SlowLogEntry, 0, len(rows))
	for _, row := range rows {
		fields, err := redis.Values(row, nil)
		if err != nil || len(fields) < 4 {
			continue
		}
		e := SlowLogEntry{Node: node}
		e.ID, _ = redis.Int64(fields[0], nil)
		e.Timestamp, _ = redis.Int64(fields[1], nil)
		e.ExecUS, _ = redis.Int64(fields[2], nil)
		e.Command, _ = redis.Strings(fields[3], nil)
		if len(fields) > 4 {
			e.Client, _ = redis.String(fields[4], nil)
		}
		if len(fields) > 5 {
			e.Name, _ = redis.String(fields[5], nil)
		}
		entries = append(entries, e)
	}
	return entries
}

// SlowLogGet returns up to count slow log entries, most recent first.
func (s *RedisSession) SlowLogGet(count int64) ([]SlowLogEntry, error) {
	if count <= 0 || count > slowLogMax {
		count = slowLogMax
	}
	if s.isCluster() {
		var all []SlowLogEntry
		answered := false
		for _, addr := range s.clusterMasterAddrs() {
			pool := s.clusterPoolFor(addr)
			if pool == nil {
				continue
			}
			reply, err := s.doOnPool(addr, pool, 5*time.Second, "SLOWLOG", "GET", count)
			if err != nil {
				// One node refusing the command must not sink the others.
				continue
			}
			answered = true
			all = append(all, parseSlowLogReply(reply, addr)...)
		}
		if !answered {
			return nil, fmt.Errorf("slowlog: no node answered")
		}
		return all, nil
	}
	reply, err := s.do(5*time.Second, "SLOWLOG", "GET", count)
	if err != nil {
		return nil, fmt.Errorf("slowlog: %w", err)
	}
	return parseSlowLogReply(reply, ""), nil
}
