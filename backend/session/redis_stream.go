package session

// Stream (the Redis data type) access for the value editor: entries are
// browsed in ID order, each entry being a field/value record, plus the
// consumer groups of the stream.

import (
	"fmt"
	"strconv"
	"time"

	"github.com/gomodule/redigo/redis"
)

const streamPageSize = 1000

// StreamEntry is one message of a stream.
type StreamEntry struct {
	ID     string       `json:"id"`
	Fields []FieldEntry `json:"fields"`
}

// StreamPage is one page of a stream, oldest first.
type StreamPage struct {
	Total   int64         `json:"total"` // XLEN
	Entries []StreamEntry `json:"entries"`
	Next    string        `json:"next"` // exclusive start ID for the following page ("" at the end)
	Done    bool          `json:"done"`
}

// StreamGroup is one consumer group (XINFO GROUPS).
type StreamGroup struct {
	Name          string `json:"name"`
	Consumers     int64  `json:"consumers"`
	Pending       int64  `json:"pending"`
	LastDelivered string `json:"lastDeliveredId"`
	EntriesRead   int64  `json:"entriesRead"`
	Lag           int64  `json:"lag"`
}

// StreamConsumer is one consumer of a group (XINFO CONSUMERS).
type StreamConsumer struct {
	Name    string `json:"name"`
	Pending int64  `json:"pending"`
	IdleMS  int64  `json:"idleMs"`
}

// parseStreamEntries converts an XRANGE / XREVRANGE reply.
func parseStreamEntries(reply interface{}) ([]StreamEntry, error) {
	rows, err := redis.Values(reply, nil)
	if err != nil {
		return nil, err
	}
	entries := make([]StreamEntry, 0, len(rows))
	for _, row := range rows {
		pair, err := redis.Values(row, nil)
		if err != nil || len(pair) < 2 {
			continue
		}
		id, _ := redis.String(pair[0], nil)
		fields := make([]FieldEntry, 0, 4)
		if flat, ok := pair[1].([]interface{}); ok {
			for i := 0; i+1 < len(flat); i += 2 {
				f, _ := redis.String(flat[i], nil)
				v, _ := redis.String(flat[i+1], nil)
				fields = append(fields, FieldEntry{Field: f, Value: v})
			}
		}
		entries = append(entries, StreamEntry{ID: id, Fields: fields})
	}
	return entries, nil
}

// StreamRange returns up to count entries from start ("-" / an ID / an
// exclusive "(id"), oldest first. One extra entry is read to tell whether
// more follow.
func (s *RedisSession) StreamRange(key, start string, count int64) (*StreamPage, error) {
	if count <= 0 || count > streamPageSize {
		count = 200
	}
	if start == "" {
		start = "-"
	}
	total, err := redis.Int64(s.do(5*time.Second, "XLEN", key))
	if err != nil {
		return nil, fmt.Errorf("xlen: %w", err)
	}
	reply, err := s.do(10*time.Second, "XRANGE", key, start, "+", "COUNT", count+1)
	if err != nil {
		return nil, fmt.Errorf("xrange: %w", err)
	}
	entries, err := parseStreamEntries(reply)
	if err != nil {
		return nil, err
	}
	page := &StreamPage{Total: total}
	if int64(len(entries)) > count {
		entries = entries[:count]
		page.Next = "(" + entries[len(entries)-1].ID
	} else {
		page.Done = true
	}
	page.Entries = entries
	return page, nil
}

// infoMap flattens an XINFO record ([name, value, name, value …]) into a map.
func infoMap(record interface{}) map[string]string {
	out := map[string]string{}
	values, err := redis.Values(record, nil)
	if err != nil {
		return out
	}
	for i := 0; i+1 < len(values); i += 2 {
		k, _ := redis.String(values[i], nil)
		switch v := values[i+1].(type) {
		case []byte:
			out[k] = string(v)
		default:
			out[k] = fmt.Sprint(v)
		}
	}
	return out
}

func infoInt(m map[string]string, key string) int64 {
	n, _ := strconv.ParseInt(m[key], 10, 64)
	return n
}

// StreamGroups lists the consumer groups of a stream.
func (s *RedisSession) StreamGroups(key string) ([]StreamGroup, error) {
	reply, err := s.do(5*time.Second, "XINFO", "GROUPS", key)
	if err != nil {
		return nil, fmt.Errorf("xinfo groups: %w", err)
	}
	records, err := redis.Values(reply, nil)
	if err != nil {
		return nil, err
	}
	groups := make([]StreamGroup, 0, len(records))
	for _, rec := range records {
		m := infoMap(rec)
		groups = append(groups, StreamGroup{
			Name:          m["name"],
			Consumers:     infoInt(m, "consumers"),
			Pending:       infoInt(m, "pending"),
			LastDelivered: m["last-delivered-id"],
			EntriesRead:   infoInt(m, "entries-read"),
			Lag:           infoInt(m, "lag"),
		})
	}
	return groups, nil
}

// StreamConsumers lists the consumers of a group.
func (s *RedisSession) StreamConsumers(key, group string) ([]StreamConsumer, error) {
	reply, err := s.do(5*time.Second, "XINFO", "CONSUMERS", key, group)
	if err != nil {
		return nil, fmt.Errorf("xinfo consumers: %w", err)
	}
	records, err := redis.Values(reply, nil)
	if err != nil {
		return nil, err
	}
	consumers := make([]StreamConsumer, 0, len(records))
	for _, rec := range records {
		m := infoMap(rec)
		consumers = append(consumers, StreamConsumer{
			Name:    m["name"],
			Pending: infoInt(m, "pending"),
			IdleMS:  infoInt(m, "idle"),
		})
	}
	return consumers, nil
}

// StreamAdd appends an entry; id "" means "*".
func (s *RedisSession) StreamAdd(key, id string, fields []FieldEntry) (string, error) {
	if len(fields) == 0 {
		return "", fmt.Errorf("xadd: at least one field is required")
	}
	if id == "" {
		id = "*"
	}
	args := []interface{}{key, id}
	for _, f := range fields {
		args = append(args, f.Field, f.Value)
	}
	return redis.String(s.do(10*time.Second, "XADD", args...))
}

// StreamDeleteEntry removes one entry by ID.
func (s *RedisSession) StreamDeleteEntry(key, id string) error {
	_, err := s.do(10*time.Second, "XDEL", key, id)
	return err
}

// StreamGroupCreate creates a consumer group starting at id ("$" = only new
// entries, "0" = from the beginning).
func (s *RedisSession) StreamGroupCreate(key, group, id string) error {
	if id == "" {
		id = "$"
	}
	_, err := s.do(10*time.Second, "XGROUP", "CREATE", key, group, id)
	return err
}

// StreamGroupDestroy deletes a consumer group.
func (s *RedisSession) StreamGroupDestroy(key, group string) error {
	_, err := s.do(10*time.Second, "XGROUP", "DESTROY", key, group)
	return err
}
