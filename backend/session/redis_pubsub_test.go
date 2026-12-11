package session

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// collect runs Subscribe in the background and returns the batch channel.
func collect(s *RedisSession, id string, channels []string, pattern bool) chan []PubsubMessage {
	out := make(chan []PubsubMessage, 16)
	go func() {
		defer close(out)
		_ = s.Subscribe(id, channels, pattern, func(batch []PubsubMessage) { out <- batch })
	}()
	return out
}

// waitForMessage reads batches until one carries a publication.
func waitForMessage(t *testing.T, batches chan []PubsubMessage) PubsubMessage {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case batch := <-batches:
			for _, m := range batch {
				if m.Kind == "message" || m.Kind == "pmessage" {
					return m
				}
			}
		case <-deadline:
			t.Fatal("no publication arrived")
		}
	}
}

func TestSubscribe(t *testing.T) {
	mr := newTestRedis(t, "")
	s := newTestSession(t, mr, "")

	// Channel subscription: a publication on the channel is forwarded, and
	// StopLive ends the loop without an error.
	batches := collect(s, "r1", []string{"ch"}, false)
	time.Sleep(150 * time.Millisecond) // let the subscription register
	mr.Publish("ch", "hello")
	m := waitForMessage(t, batches)
	if m.Kind != "message" || m.Channel != "ch" || m.Payload != "hello" || m.Truncated {
		t.Fatalf("message: %+v", m)
	}

	// Pattern subscription reports the actual channel.
	patternBatches := collect(s, "r2", []string{"news.*"}, true)
	time.Sleep(150 * time.Millisecond)
	mr.Publish("news.a", "x")
	if m = waitForMessage(t, patternBatches); m.Kind != "pmessage" || m.Channel != "news.a" || m.Payload != "x" {
		t.Fatalf("pattern message: %+v", m)
	}

	s.StopLive("r2")
	s.StopLive("r1")
	s.StopLive("unknown") // ignored

	// A live stream ends with its session.
	third := collect(s, "r3", []string{"ch"}, false)
	time.Sleep(150 * time.Millisecond)
	_ = s.Disconnect()
	select {
	case _, open := <-third:
		if open {
			t.Fatal("a batch arrived after Disconnect")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Disconnect must end the live stream")
	}

	// Without channels, or without a connection, nothing starts.
	if err := s.Subscribe("r4", nil, false, func([]PubsubMessage) {}); err == nil {
		t.Fatal("subscribe without channels must fail")
	}
	if err := s.Subscribe("r5", []string{"ch"}, false, func([]PubsubMessage) {}); err == nil {
		t.Fatal("subscribe on a disconnected session must fail")
	}
}

func TestParseMonitorLine(t *testing.T) {
	line, ok := parseMonitorLine(`1700000000.123456 [0 127.0.0.1:50000] "GET" "user:1"`)
	if !ok || line.DB != "0" || line.Client != "127.0.0.1:50000" || line.Command != "GET user:1" ||
		!strings.HasSuffix(line.Time, ".123") {
		t.Fatalf("monitor line: %+v %v", line, ok)
	}
	if line, ok = parseMonitorLine(`1700000000.5 [5 lua] "SETEX" "k" "10" "a b"`); !ok || line.DB != "5" || line.Command != "SETEX k 10 a b" {
		t.Fatalf("monitor line with spaces: %+v %v", line, ok)
	}
	if _, ok = parseMonitorLine("garbage"); ok {
		t.Fatal("garbage must not parse")
	}

	// Escapes: quotes, newlines and a UTF-8 character split into hex bytes.
	if got := monitorArgs(`"SET" "say \"hi\"" "a\nb" "\xe4\xb8\xad"`); got != "SET say \"hi\" a\nb 中" {
		t.Fatalf("monitorArgs: %q", got)
	}
}

func TestPumpLive(t *testing.T) {
	convert := func(v interface{}) (int, bool) { n, ok := v.(int); return n, ok }

	// More than one batch's worth of items: the first flush happens at the
	// batch size, without waiting for the interval.
	const total = liveBatchMax + 5
	items := make(chan interface{}, total)
	for i := 0; i < total; i++ {
		items <- i
	}
	done := make(chan struct{})
	receive := func() (interface{}, error) {
		select {
		case v := <-items:
			return v, nil
		case <-done:
			return nil, errors.New("use of closed network connection")
		}
	}
	sizes := make(chan int, 4)
	errCh := make(chan error, 1)
	go func() {
		errCh <- pumpLive(receive, convert, func(batch []int) { sizes <- len(batch) })
	}()
	deadline := time.After(3 * time.Second)
	select {
	case n := <-sizes:
		if n != liveBatchMax {
			t.Fatalf("first batch = %d, want %d (flush at the batch size)", n, liveBatchMax)
		}
	case <-deadline:
		t.Fatal("first batch not flushed at the batch size")
	}
	close(done)
	for {
		select {
		case err := <-errCh:
			if err != nil {
				t.Fatalf("a closed connection must end the pump without error, got %v", err)
			}
		case <-sizes:
			continue // the rest of the buffered items, flushed on the way out
		case <-time.After(3 * time.Second):
			t.Fatal("the pump did not end after the connection was closed")
		}
		break
	}

	// A real failure is reported.
	if err := pumpLive(func() (interface{}, error) { return nil, errors.New("connection refused") }, convert, func([]int) {}); err == nil ||
		!strings.Contains(err.Error(), "connection refused") {
		t.Fatalf("a failure must be reported, got %v", err)
	}
}

func TestPubsubMessageClip(t *testing.T) {
	m := pubsubMessage("message", "ch", []byte(strings.Repeat("x", livePayloadMax+10)))
	if !m.Truncated || len(m.Payload) != livePayloadMax {
		t.Fatalf("payload not clipped: truncated=%v len=%d", m.Truncated, len(m.Payload))
	}
	if m = pubsubMessage("message", "ch", []byte("short")); m.Truncated || m.Payload != "short" {
		t.Fatalf("short payload: %+v", m)
	}
}
