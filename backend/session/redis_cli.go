package session

// Interactive console for the Redis panel: one arbitrary command per call,
// plus the per-session log of every command the application issued (the GUI
// and the console alike).

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gomodule/redigo/redis"
)

// Console replies are capped before they cross into the UI: a KEYS * on a
// million-key server must not freeze the window.
const (
	consoleMaxArrayItems  = 5000
	consoleMaxStringRunes = 200000
)

// RedisReply is a JSON-friendly rendering of one Redis reply.
type RedisReply struct {
	Type      string       `json:"type"`            // "status" | "string" | "int" | "array" | "null"
	Value     string       `json:"value,omitempty"` // scalar text
	Items     []RedisReply `json:"items,omitempty"` // array elements
	Truncated bool         `json:"truncated,omitempty"`
	Total     int          `json:"total,omitempty"` // original element count / rune length when truncated
}

func clipRunes(s string, max int) (string, bool) {
	if utf8.RuneCountInString(s) <= max {
		return s, false
	}
	return string([]rune(s)[:max]), true
}

// replyToJSON converts redigo's Go types (RESP2) into the reply tree.
func replyToJSON(reply interface{}) RedisReply {
	switch v := reply.(type) {
	case nil:
		return RedisReply{Type: "null"}
	case redis.Error:
		return RedisReply{Type: "string", Value: v.Error()}
	case string:
		return RedisReply{Type: "status", Value: v}
	case []byte:
		text, truncated := clipRunes(string(v), consoleMaxStringRunes)
		return RedisReply{Type: "string", Value: text, Truncated: truncated, Total: len(v)}
	case int64:
		return RedisReply{Type: "int", Value: strconv.FormatInt(v, 10)}
	case int:
		return RedisReply{Type: "int", Value: strconv.Itoa(v)}
	case []interface{}:
		out := RedisReply{Type: "array", Total: len(v)}
		n := len(v)
		if n > consoleMaxArrayItems {
			n = consoleMaxArrayItems
			out.Truncated = true
		}
		out.Items = make([]RedisReply, 0, n)
		for _, item := range v[:n] {
			out.Items = append(out.Items, replyToJSON(item))
		}
		return out
	default:
		return RedisReply{Type: "string", Value: fmt.Sprint(v)}
	}
}

// LoggedCommand is one entry of the session's command log. Consecutive
// same-named commands issued by the GUI are merged into one entry
// (Repeat > 1), so a SCAN page walk shows as a single "SCAN ×812" line
// instead of flooding the log.
type LoggedCommand struct {
	Time       time.Time `json:"time"`
	Node       string    `json:"node,omitempty"`
	Command    string    `json:"command"`
	DurationUS int64     `json:"durationUs"`
	Repeat     int       `json:"repeat,omitempty"`
	Error      string    `json:"error,omitempty"`
	Console    bool      `json:"console,omitempty"`

	name string // merge key: upper-cased command (or PIPELINE summary)
}

const commandLogCap = 200

// logCommand appends an entry to the session's command log.
func (s *RedisSession) logCommand(e LoggedCommand) {
	s.cmdLogMu.Lock()
	defer s.cmdLogMu.Unlock()
	if n := len(s.cmdLog); n > 0 && !e.Console {
		if last := &s.cmdLog[n-1]; !last.Console && last.name == e.name && last.Node == e.Node {
			last.Repeat++
			last.DurationUS += e.DurationUS
			last.Error = e.Error
			last.Time = e.Time
			return
		}
	}
	s.cmdLog = append(s.cmdLog, e)
	if len(s.cmdLog) > commandLogCap {
		s.cmdLog = s.cmdLog[len(s.cmdLog)-commandLogCap:]
	}
}

// CommandLog returns a copy of the command log, oldest first.
func (s *RedisSession) CommandLog() []LoggedCommand {
	s.cmdLogMu.Lock()
	defer s.cmdLogMu.Unlock()
	out := make([]LoggedCommand, len(s.cmdLog))
	copy(out, s.cmdLog)
	return out
}

// commandText renders "CMD arg1 arg2…" for the log. Every argument is
// clipped to 120 characters and the whole line to 400, so values never
// flood the log.
func commandText(cmd string, args []interface{}) string {
	var b strings.Builder
	b.WriteString(strings.ToUpper(cmd))
	for _, a := range args {
		var text string
		switch v := a.(type) {
		case []byte:
			text = string(v)
		default:
			text = fmt.Sprint(v)
		}
		text, _ = clipRunes(text, 120)
		if b.Len() > 400 {
			break
		}
		b.WriteByte(' ')
		b.WriteString(text)
	}
	if b.Len() > 400 {
		line, _ := clipRunes(b.String(), 400)
		return line + "…"
	}
	return b.String()
}

// newLoggedCommand builds a log entry for one command call.
func newLoggedCommand(start time.Time, node, cmd string, args []interface{}, err error, console bool) LoggedCommand {
	errText := ""
	if err != nil {
		errText = err.Error()
	}
	return LoggedCommand{
		Time:       start,
		Node:       node,
		Command:    commandText(cmd, args),
		name:       strings.ToUpper(cmd),
		DurationUS: time.Since(start).Microseconds(),
		Error:      errText,
		Console:    console,
	}
}

// recordCall writes one command entry to the log. Calls driven by the
// console stay quiet here: Execute logs them itself, right after.
func (s *RedisSession) recordCall(start time.Time, node, cmd string, args []interface{}, err error) {
	if s.consoleRun.Load() {
		return
	}
	s.logCommand(newLoggedCommand(start, node, cmd, args, err, false))
}

// runOnConn executes one command on conn and records it in the command log.
// node is "" for single-node sessions, the master address in cluster mode.
func (s *RedisSession) runOnConn(conn redis.Conn, timeout time.Duration, node string, cmd string, args ...interface{}) (interface{}, error) {
	start := time.Now()
	reply, err := redis.DoWithTimeout(conn, timeout, cmd, args...)
	s.recordCall(start, node, cmd, args, err)
	return reply, err
}

// logPipeline records a pipeline as one summary line: the distinct command
// names in order of first use, and how many of each were sent.
func (s *RedisSession) logPipeline(start time.Time, node string, sent []string, err error) {
	if s.consoleRun.Load() {
		return
	}
	order := make([]string, 0, 4)
	counts := map[string]int{}
	for _, name := range sent {
		if _, seen := counts[name]; !seen {
			order = append(order, name)
		}
		counts[name]++
	}
	parts := make([]string, 0, len(order))
	for _, name := range order {
		parts = append(parts, fmt.Sprintf("%s ×%d", name, counts[name]))
	}
	errText := ""
	if err != nil {
		errText = err.Error()
	}
	s.logCommand(LoggedCommand{
		Time:       start,
		Node:       node,
		Command:    "PIPELINE " + strings.Join(parts, " "),
		name:       "PIPELINE " + strings.Join(order, " "),
		DurationUS: time.Since(start).Microseconds(),
		Error:      errText,
	})
}

// Execute runs one console command and renders its reply.
//
//   - commands that change the pooled connection's state are refused;
//   - on a read-only session only known read commands run (see
//     readonlyConsoleViolation);
//   - cluster mode routes by the first key's slot for known key commands,
//     and follows MOVED / ASK redirects for everything else.
func (s *RedisSession) Execute(args []string) (RedisReply, error) {
	if len(args) == 0 {
		return RedisReply{}, fmt.Errorf("empty command")
	}
	lower := strings.ToLower(args[0])
	if consoleBlockedCommands[strings.ToUpper(args[0])] {
		return RedisReply{}, fmt.Errorf("%s is not available in the console: it changes the connection state", strings.ToUpper(args[0]))
	}
	if s.Readonly() {
		if why := readonlyConsoleViolation(args); why != "" {
			return RedisReply{}, errors.New("read-only session: " + why)
		}
	}
	rest := make([]interface{}, len(args)-1)
	for i, a := range args[1:] {
		rest[i] = a
	}
	node := ""
	if s.isCluster() && firstKeyCommands[lower] && len(args) > 1 {
		node = s.routeAddr(args[0], rest)
	}

	s.consoleRun.Store(true)
	start := time.Now()
	reply, err := s.do(30*time.Second, args[0], rest...)
	s.consoleRun.Store(false)

	errText := ""
	if err != nil {
		errText = err.Error()
	}
	s.logCommand(LoggedCommand{
		Time:       start,
		Node:       node,
		Command:    commandText(args[0], rest),
		name:       strings.ToUpper(args[0]),
		DurationUS: time.Since(start).Microseconds(),
		Error:      errText,
		Console:    true,
	})
	if err != nil {
		return RedisReply{}, err
	}
	return replyToJSON(reply), nil
}

// ── Cluster routing for arbitrary commands ───────────────────────────────

// redirectTarget parses "MOVED <slot> <host>:<port>" and
// "ASK <slot> <host>:<port>" errors.
func redirectTarget(err error) (addr string, ask bool, ok bool) {
	redisErr, isErr := err.(redis.Error)
	if !isErr {
		return "", false, false
	}
	parts := strings.Fields(string(redisErr))
	if len(parts) != 3 || (parts[0] != "MOVED" && parts[0] != "ASK") {
		return "", false, false
	}
	return parts[2], parts[0] == "ASK", true
}

// ensureClusterPool returns the pool for addr, creating one on demand — the
// target of a MOVED / ASK redirect may be a node without a pool yet.
func (s *RedisSession) ensureClusterPool(addr string) *redis.Pool {
	s.clusterMu.Lock()
	defer s.clusterMu.Unlock()
	if s.clusterCfg == nil {
		return nil
	}
	if p, ok := s.clusterPools[addr]; ok {
		return p
	}
	p := s.clusterPool(addr)
	s.clusterPools[addr] = p
	return p
}

// doAsking sends ASKING right before the command on one connection, which is
// what an ASK redirect requires.
func (s *RedisSession) doAsking(pool *redis.Pool, timeout time.Duration, node string, cmd string, args ...interface{}) (interface{}, error) {
	if pool == nil {
		return nil, fmt.Errorf("not connected")
	}
	conn := pool.Get()
	defer conn.Close()
	if err := conn.Send("ASKING"); err != nil {
		return nil, err
	}
	if err := conn.Send(cmd, args...); err != nil {
		return nil, err
	}
	if err := conn.Flush(); err != nil {
		return nil, err
	}
	if _, err := redis.ReceiveWithTimeout(conn, timeout); err != nil {
		return nil, err // the ASKING reply
	}
	start := time.Now()
	reply, err := redis.ReceiveWithTimeout(conn, timeout)
	s.recordCall(start, node, cmd, args, err)
	return reply, err
}
