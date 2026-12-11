package session

// Live streams for the console panel — Pub/Sub subscriptions and MONITOR.
// Each runs on its own dedicated connection (a subscribed or MONITOR
// connection only ever delivers data, so it must never come from the pool)
// and forwards what it receives to the UI in batches.

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gomodule/redigo/redis"
)

// How often received items are forwarded as one event, and the caps that
// keep a firehose from drowning the UI.
const (
	liveFlushInterval = 250 * time.Millisecond
	liveBatchMax      = 200
	livePayloadMax    = 64 * 1024
)

// PubsubMessage is one delivered publication.
type PubsubMessage struct {
	Kind      string `json:"kind"` // "message" | "pmessage"
	Channel   string `json:"channel"`
	Payload   string `json:"payload"`
	Truncated bool   `json:"truncated,omitempty"`
}

// MonitorLine is one MONITOR line.
type MonitorLine struct {
	Time    string `json:"time"` // 15:04:05.123
	DB      string `json:"db"`
	Client  string `json:"client"`
	Command string `json:"command"`
}

// dialLive opens a dedicated connection outside the pool and registers it
// under requestID, so StopLive / Disconnect can close it.
func (s *RedisSession) dialLive(requestID string) (redis.Conn, error) {
	if s.Status() != StatusConnected {
		// A disconnected session still holds its (closed) pool; never open
		// a stream on it. Status, not IsConnected: cluster sessions keep no
		// single pool.
		return nil, fmt.Errorf("not connected")
	}
	var conn redis.Conn
	var err error
	if pool := s.Client(); pool != nil {
		conn, err = pool.Dial()
	} else if cfg, ok := s.clusterConfig(); ok {
		conn, err = redis.Dial("tcp", s.seedAddr(),
			redigoDialOptions(cfg.User, cfg.Password, cfg.Proxy, cfg.RedisUseSSL, cfg.RedisSkipVerify)...)
	} else {
		return nil, fmt.Errorf("not connected")
	}
	if err != nil {
		return nil, err
	}
	s.liveMu.Lock()
	if s.live == nil {
		s.live = map[string]redis.Conn{}
	}
	s.live[requestID] = conn
	s.liveMu.Unlock()
	return conn, nil
}

// StopLive closes the dedicated connection of a live stream, which ends its
// loop. Unknown ids are ignored.
func (s *RedisSession) StopLive(requestID string) {
	s.liveMu.Lock()
	conn := s.live[requestID]
	delete(s.live, requestID)
	s.liveMu.Unlock()
	if conn != nil {
		_ = conn.Close()
	}
}

// forgetLive drops a live stream's connection once its loop has ended.
func (s *RedisSession) forgetLive(requestID string, conn redis.Conn) {
	s.liveMu.Lock()
	delete(s.live, requestID)
	s.liveMu.Unlock()
	_ = conn.Close()
}

// closeAllLive ends every live stream of the session (Disconnect).
func (s *RedisSession) closeAllLive() {
	s.liveMu.Lock()
	conns := s.live
	s.live = nil
	s.liveMu.Unlock()
	for _, conn := range conns {
		_ = conn.Close()
	}
}

// endedByClose tells a normal end (the connection was closed on purpose)
// from a failure.
func endedByClose(err error) bool {
	if err == nil {
		return true
	}
	msg := err.Error()
	return strings.Contains(msg, "use of closed network connection") ||
		strings.Contains(msg, "EOF") ||
		strings.Contains(msg, "connection reset")
}

// pumpLive forwards whatever `receive` yields through onBatch, in batches:
// every liveFlushInterval, or as soon as liveBatchMax items are in. It ends
// when receive fails, reporting the failure unless the connection was
// simply closed.
func pumpLive[T any](receive func() (interface{}, error), convert func(interface{}) (T, bool), onBatch func([]T)) error {
	recv := make(chan interface{})
	failed := make(chan error, 1)
	go func() {
		for {
			v, err := receive()
			if err != nil {
				failed <- err
				return
			}
			recv <- v
		}
	}()
	batch := make([]T, 0, liveBatchMax)
	flush := func() {
		if len(batch) > 0 {
			onBatch(batch)
			batch = make([]T, 0, liveBatchMax)
		}
	}
	ticker := time.NewTicker(liveFlushInterval)
	defer ticker.Stop()
	for {
		select {
		case err := <-failed:
			flush()
			if endedByClose(err) {
				return nil
			}
			return err
		case v := <-recv:
			if item, ok := convert(v); ok {
				batch = append(batch, item)
				if len(batch) >= liveBatchMax {
					flush()
				}
			}
		case <-ticker.C:
			flush()
		}
	}
}

func pubsubMessage(kind, channel string, data []byte) PubsubMessage {
	payload, truncated := clipRunes(string(data), livePayloadMax)
	return PubsubMessage{Kind: kind, Channel: channel, Payload: payload, Truncated: truncated}
}

// Subscribe subscribes to channels — or to glob patterns when pattern is
// set — and forwards every publication through onBatch until StopLive is
// called or the connection fails; it returns then.
func (s *RedisSession) Subscribe(requestID string, channels []string, pattern bool, onBatch func([]PubsubMessage)) error {
	if len(channels) == 0 {
		return fmt.Errorf("subscribe: no channel given")
	}
	conn, err := s.dialLive(requestID)
	if err != nil {
		return fmt.Errorf("subscribe: %w", err)
	}
	defer s.forgetLive(requestID, conn)
	psc := redis.PubSubConn{Conn: conn}
	args := make([]interface{}, len(channels))
	for i, c := range channels {
		args[i] = c
	}
	if pattern {
		err = psc.PSubscribe(args...)
	} else {
		err = psc.Subscribe(args...)
	}
	if err != nil {
		return fmt.Errorf("subscribe: %w", err)
	}
	convert := func(v interface{}) (PubsubMessage, bool) {
		switch m := v.(type) {
		case redis.Message:
			kind := "message"
			if m.Pattern != "" {
				kind = "pmessage" // a pattern subscription; m.Channel is the actual channel
			}
			return pubsubMessage(kind, m.Channel, m.Data), true
		}
		return PubsubMessage{}, false // the subscription confirmations
	}
	// PubSubConn.Receive hands errors back inside its interface value.
	receive := func() (interface{}, error) {
		v := psc.Receive()
		if err, ok := v.(error); ok {
			return nil, err
		}
		return v, nil
	}
	return pumpLive(receive, convert, onBatch)
}

var monitorLineRe = regexp.MustCompile(`^(\d+(?:\.\d+)?) \[(-?\d+) ([^\]]*)\] (.*)$`)

// parseMonitorLine turns
//
//	1700000000.123456 [0 127.0.0.1:50000] "GET" "user:1"
//
// into its parts; the command keeps Redis's quoting decoded
// (GET user:1).
func parseMonitorLine(line string) (MonitorLine, bool) {
	m := monitorLineRe.FindStringSubmatch(strings.TrimSpace(line))
	if m == nil {
		return MonitorLine{}, false
	}
	secs, frac, _ := strings.Cut(m[1], ".")
	unix, err := strconv.ParseInt(secs, 10, 64)
	if err != nil {
		return MonitorLine{}, false
	}
	// MONITOR prints microseconds; the UI shows milliseconds.
	if len(frac) > 3 {
		frac = frac[:3]
	}
	for len(frac) < 3 {
		frac += "0"
	}
	ms, _ := strconv.Atoi(frac)
	clock := time.Unix(unix, 0).Format("15:04:05")
	return MonitorLine{
		Time:    fmt.Sprintf("%s.%03d", clock, ms),
		DB:      m[2],
		Client:  m[3],
		Command: monitorArgs(m[4]),
	}, true
}

// monitorArgs turns `"GET" "user:1"` into `GET user:1`, decoding \" and
// \xHH (consecutive hex escapes form one UTF-8 sequence).
func monitorArgs(s string) string {
	var out []string
	for i := 0; i < len(s); {
		if s[i] != '"' {
			i++
			continue
		}
		i++
		var arg []byte
		for i < len(s) && s[i] != '"' {
			if s[i] == '\\' && i+1 < len(s) {
				i++
				switch {
				case s[i] == 'n':
					arg = append(arg, '\n')
				case s[i] == 'r':
					arg = append(arg, '\r')
				case s[i] == 'x' && i+2 < len(s):
					if b, err := strconv.ParseUint(s[i+1:i+3], 16, 8); err == nil {
						arg = append(arg, byte(b))
						i += 2
					}
				default:
					arg = append(arg, s[i])
				}
				i++
				continue
			}
			arg = append(arg, s[i])
			i++
		}
		i++
		out = append(out, string(arg))
	}
	return strings.Join(out, " ")
}

// Monitor runs MONITOR on a dedicated connection and forwards every line
// through onBatch until StopLive is called or the connection fails; it
// returns then.
func (s *RedisSession) Monitor(requestID string, onBatch func([]MonitorLine)) error {
	conn, err := s.dialLive(requestID)
	if err != nil {
		return fmt.Errorf("monitor: %w", err)
	}
	defer s.forgetLive(requestID, conn)
	if _, err := conn.Do("MONITOR"); err != nil {
		return fmt.Errorf("monitor: %w", err)
	}
	convert := func(v interface{}) (MonitorLine, bool) {
		switch line := v.(type) {
		case []byte:
			return parseMonitorLine(string(line))
		case string:
			return parseMonitorLine(line)
		}
		return MonitorLine{}, false
	}
	return pumpLive(conn.Receive, convert, onBatch)
}
