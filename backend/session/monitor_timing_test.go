package session

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf16"

	"golang.org/x/crypto/ssh"
)

// fakeMonitorSSH is an in-process SSH server that answers monitor collector
// exec requests with canned output and configurable per-command delays. It is
// used to measure scheduling/timing without depending on local PowerShell or
// Linux commands.
type fakeMonitorSSH struct {
	delays  map[string]time.Duration
	outputs map[string]string

	mu    sync.Mutex
	execs []fakeMonitorExec
}

type fakeMonitorExec struct {
	kind  string
	start time.Time
	end   time.Time
}

func (f *fakeMonitorSSH) recordStart(kind string, start time.Time) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.execs = append(f.execs, fakeMonitorExec{kind: kind, start: start})
	return len(f.execs) - 1
}

func (f *fakeMonitorSSH) recordEnd(idx int) {
	f.mu.Lock()
	if idx >= 0 && idx < len(f.execs) {
		f.execs[idx].end = time.Now()
	}
	f.mu.Unlock()
}

func (f *fakeMonitorSSH) execRecords() []fakeMonitorExec {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]fakeMonitorExec, len(f.execs))
	copy(out, f.execs)
	return out
}

func (f *fakeMonitorSSH) setOutput(kind, out string) {
	f.mu.Lock()
	if f.outputs == nil {
		f.outputs = map[string]string{}
	}
	f.outputs[kind] = out
	f.mu.Unlock()
}

func (f *fakeMonitorSSH) countExecs(kind string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, e := range f.execs {
		if e.kind == kind {
			n++
		}
	}
	return n
}

func decodeFakePSStdin(stdin string) string {
	const prefix = "FromBase64String('"
	start := strings.Index(stdin, prefix)
	if start < 0 {
		return ""
	}
	start += len(prefix)
	end := strings.Index(stdin[start:], "')")
	if end < 0 {
		return ""
	}
	raw, err := base64.StdEncoding.DecodeString(stdin[start : start+end])
	if err != nil || len(raw)%2 != 0 {
		return ""
	}
	u := make([]uint16, len(raw)/2)
	for i := range u {
		u[i] = uint16(raw[i*2]) | uint16(raw[i*2+1])<<8
	}
	return string(utf16.Decode(u))
}

func classifyMonitorScript(cmd string) string {
	switch {
	case strings.Contains(cmd, "Win32_PerfFormattedData_PerfProc_Process"):
		return "windowsTop"
	case strings.Contains(cmd, "Win32_Process") && strings.Contains(cmd, "---SUMMARY---"):
		return "windowsProcesses"
	case strings.Contains(cmd, "---DFRAW---"):
		return "darwinPerf"
	case strings.Contains(cmd, "for pid in "):
		return "topCmd"
	case strings.Contains(cmd, "---MEMTOP---"):
		return "topList"
	case strings.Contains(cmd, "ps -eo pid,ppid,user,stat,pcpu,pmem,comm,args"):
		return "processes"
	case strings.Contains(cmd, "---S:CPU---"):
		return "performance"
	case strings.Contains(cmd, "---PROCSTAT---"), strings.Contains(cmd, "---SUMMARY---"):
		return "processes"
	default:
		return "other"
	}
}

func defaultFakeMonitorOutput(kind string) string {
	switch kind {
	case "performance":
		return `---S:CPU---
cpu_total=1000
cpu_idle=700
cpu_user=200
cpu_system=100
cpu_iowait=0
cores=4
processes=120
handles=100
loadavg=0.50 0.40 0.30
---S:MEM---
mem_total=8388608
mem_avail=4194304
mem_cached=1024
mem_buffers=128
swap_total=0
swap_free=0
---S:DISK---
disk_total=1000000
disk_used=500000
disk_usage=50
---S:NET---
net_rx=1000
net_tx=2000
`
	case "topList":
		var b strings.Builder
		b.WriteString("---SHELLPID---\n9999\n---CPUTOP---\n")
		for i := 0; i < topProcessLimit; i++ {
			fmt.Fprintf(&b, "%d 1 root R %.1f %.1f nginx%d\n", 1000+i, 20-float64(i), 5+float64(i), i)
		}
		b.WriteString("---MEMTOP---\n")
		for i := 0; i < topProcessLimit; i++ {
			fmt.Fprintf(&b, "%d 1 root R %.1f %.1f java%d\n", 1100+i, 1+float64(i), 30-float64(i), i)
		}
		return b.String()
	case "topCmd":
		var b strings.Builder
		for i := 0; i < topProcessLimit*2; i++ {
			fmt.Fprintf(&b, "%d\t100\t10\t5\t1234\t/usr/bin/proc%d --flag\n", 1000+i, i)
		}
		return b.String()
	case "processes":
		var b strings.Builder
		b.WriteString("---SHELLPID---\n9999\n---CLKTCK---\n100\n---PS---\n")
		for i := 0; i < 4000; i++ {
			fmt.Fprintf(&b, "%d %d root S 1.0 2.0 proc%d /usr/bin/proc%d --config /etc/proc%d.conf\n",
				2000+i, 1+(i%50), i, i, i)
		}
		b.WriteString("---SUMMARY---\n")
		b.WriteString(`{"cpu_total":1000,"cpu_idle":700,"cores":4,"proc_count":4000,"mem_total":8388608,"mem_avail":4194304,"mem_cached":1024,"mem_buffers":128,"load1":0.5,"load5":0.4,"load15":0.3}` + "\n")
		b.WriteString("---PROCSTAT---\n")
		for i := 0; i < 4000; i++ {
			fmt.Fprintf(&b, "%d 100 20 1234\n", 2000+i)
		}
		return b.String()
	case "windowsTop":
		return "123\t-\tR\t12.34\t5.67\tnginx\tnginx -g daemon off\n"
	case "windowsProcesses":
		return "100\t1\t4096\t10000000\t2\tinit.exe\tC:\\\\init.exe\n" +
			"---SUMMARY---\n" +
			`{"cpu_total":1000,"cpu_idle":700,"cores":4,"proc_count":1,"mem_total":8388608,"mem_avail":4194304,"mem_cached":1024,"mem_buffers":0}` + "\n"
	case "darwinPerf":
		return `---S:CPU---
cpu_total=100
cpu_idle=70
cpu_user=10
cpu_system=20
cpu_iowait=0
cores=8
processes=120
handles=0
loadavg=1.50 1.20 0.90
---S:MEM---
mem_total=8388608
mem_avail=4194304
mem_cached=1024
mem_buffers=0
swap_usage=total = 0.00M  used = 0.00M  free = 0.00M
`
	default:
		return ""
	}
}

func startFakeMonitorSSH(t *testing.T, server *fakeMonitorSSH) *ssh.Client {
	t.Helper()
	if server.delays == nil {
		server.delays = map[string]time.Duration{}
	}
	signer, err := ssh.ParsePrivateKey([]byte(testHostKeyPEM))
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{NoClientAuth: true}
	cfg.AddHostKey(signer)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		raw, err := ln.Accept()
		if err != nil {
			return
		}
		defer raw.Close()
		conn, channels, requests, err := ssh.NewServerConn(raw, cfg)
		if err != nil {
			return
		}
		defer conn.Close()
		go ssh.DiscardRequests(requests)
		for nc := range channels {
			go server.serveChannel(nc)
		}
	}()
	return dialTestSSHClient(t, ln.Addr().String())
}

func (f *fakeMonitorSSH) serveChannel(nc ssh.NewChannel) {
	ch, requests, err := nc.Accept()
	if err != nil {
		return
	}
	defer ch.Close()
	for req := range requests {
		if req.Type != "exec" {
			_ = req.Reply(false, nil)
			continue
		}
		var payload struct{ Command string }
		if ssh.Unmarshal(req.Payload, &payload) != nil {
			return
		}
		_ = req.Reply(true, nil)
		script := payload.Command
		if strings.Contains(payload.Command, "powershell.exe") {
			stdin, _ := io.ReadAll(ch)
			script = decodeFakePSStdin(string(stdin))
		}
		kind := classifyMonitorScript(script)
		start := time.Now()
		execIdx := f.recordStart(kind, start)
		if d := f.delays[kind]; d > 0 {
			time.Sleep(d)
		}
		out := ""
		f.mu.Lock()
		if f.outputs != nil {
			out = f.outputs[kind]
		}
		f.mu.Unlock()
		if out == "" {
			out = defaultFakeMonitorOutput(kind)
		}
		_, _ = io.WriteString(ch, out)
		_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Code uint32 }{0}))
		f.recordEnd(execIdx)
		return
	}
}

func newFakeMonitorSession(t *testing.T, server *fakeMonitorSSH) (*MonitorSession, *fakeMonitorSink) {
	t.Helper()
	client := startFakeMonitorSSH(t, server)
	s := NewMonitorSession("monitor-test")
	s.client = client
	s.isWindows = false
	s.isDarwin = false
	sink := &fakeMonitorSink{}
	s.onDataCallback = sink.add
	t.Cleanup(func() {
		s.quitOnce.Do(func() { close(s.quit) })
		client.Close()
	})
	return s, sink
}

type fakeMonitorSink struct {
	mu     sync.Mutex
	frames [][]byte
	times  []time.Time
}

func (f *fakeMonitorSink) add(data []byte) {
	cp := make([]byte, len(data))
	copy(cp, data)
	f.mu.Lock()
	f.frames = append(f.frames, cp)
	f.times = append(f.times, time.Now())
	f.mu.Unlock()
}

type fakeMonitorFrame struct {
	at      time.Time
	payload map[string]interface{}
}

func (f *fakeMonitorSink) entries() []fakeMonitorFrame {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]fakeMonitorFrame, 0, len(f.frames))
	for i, raw := range f.frames {
		var payload map[string]interface{}
		if json.Unmarshal(raw, &payload) == nil {
			out = append(out, fakeMonitorFrame{at: f.times[i], payload: payload})
		}
	}
	return out
}

func (f *fakeMonitorSink) snapshot() []map[string]interface{} {
	entries := f.entries()
	out := make([]map[string]interface{}, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.payload)
	}
	return out
}

func waitForMonitorPayload(t *testing.T, sink *fakeMonitorSink, timeout time.Duration, pred func(map[string]interface{}) bool) map[string]interface{} {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		for _, e := range sink.entries() {
			if pred(e.payload) {
				return e.payload
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for monitor payload; frames=%d", len(sink.entries()))
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func waitForCondition(t *testing.T, timeout time.Duration, condition func() bool, message string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatal("timed out: " + message)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func monitorTimingOf(t *testing.T, payload map[string]interface{}) MonitorTiming {
	t.Helper()
	raw, ok := payload["timing"]
	if !ok {
		t.Fatalf("payload type=%v missing timing: %#v", payload["type"], payload)
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		t.Fatalf("marshal timing: %v", err)
	}
	var timing MonitorTiming
	if err := json.Unmarshal(encoded, &timing); err != nil {
		t.Fatalf("unmarshal timing: %v", err)
	}
	return timing
}

func assertMonitorTimingOK(t *testing.T, collector string, timing MonitorTiming, wantSeq uint64) {
	t.Helper()
	if timing.Seq != wantSeq {
		t.Errorf("%s timing seq = %d, want %d", collector, timing.Seq, wantSeq)
	}
	if timing.Status != monitorTimingStatusOK {
		t.Errorf("%s timing status = %q, want ok (error=%q)", collector, timing.Status, timing.Error)
	}
	if timing.StartedAtMs <= 0 || timing.SentAtMs < timing.StartedAtMs {
		t.Errorf("%s timing timestamps invalid: started=%d sent=%d", collector, timing.StartedAtMs, timing.SentAtMs)
	}
	if timing.TotalMs < 0 || timing.RemoteMs < 0 || timing.ParseMs < 0 {
		t.Errorf("%s timing durations invalid: %+v", collector, timing)
	}
	if timing.RowCount <= 0 {
		t.Errorf("%s timing rowCount = %d, want > 0", collector, timing.RowCount)
	}
	if timing.Error != "" {
		t.Errorf("%s timing error should be empty: %q", collector, timing.Error)
	}
}

// TestMonitorAsyncSlowTopFullPerformanceFirst verifies that the independent
// collectors run concurrently: a slow Top/full collection must not delay the
// performance frame, and each payload carries its own timing with an
// independent sequence number.
func TestMonitorAsyncSlowTopFullPerformanceFirst(t *testing.T) {
	server := &fakeMonitorSSH{
		delays: map[string]time.Duration{
			"performance": 80 * time.Millisecond,
			"topList":     300 * time.Millisecond,
			"topCmd":      120 * time.Millisecond,
			"processes":   420 * time.Millisecond,
		},
	}
	s, sink := newFakeMonitorSession(t, server)
	s.SetActiveTab("overview")
	s.SetProcessDialogActive(true)

	start := time.Now()
	s.triggerPerformanceCollect()
	s.triggerTopProcessCollect()
	s.triggerFullProcessCollect()

	perf := waitForMonitorPayload(t, sink, 2*time.Second, func(p map[string]interface{}) bool {
		return p["type"] == "performance"
	})
	top := waitForMonitorPayload(t, sink, 2*time.Second, func(p map[string]interface{}) bool {
		return p["type"] == "topProcesses"
	})
	full := waitForMonitorPayload(t, sink, 2*time.Second, func(p map[string]interface{}) bool {
		return p["type"] == "processes"
	})

	if _, embedded := perf["topProcesses"]; embedded {
		t.Error("performance payload must not embed topProcesses anymore")
	}
	if rows, ok := top["topProcesses"].([]interface{}); !ok || len(rows) == 0 {
		t.Fatalf("topProcesses payload missing rows: %#v", top)
	}
	if rows, ok := full["processes"].([]interface{}); !ok || len(rows) == 0 {
		t.Fatalf("processes payload missing rows: %#v", full)
	}

	var perfAt, topAt, fullAt time.Time
	for _, e := range sink.entries() {
		if !e.at.After(start) {
			continue
		}
		switch e.payload["type"] {
		case "performance":
			if perfAt.IsZero() {
				perfAt = e.at
			}
		case "topProcesses":
			if topAt.IsZero() {
				topAt = e.at
			}
		case "processes":
			if fullAt.IsZero() {
				fullAt = e.at
			}
		}
	}
	if !perfAt.Before(topAt) || !perfAt.Before(fullAt) {
		t.Errorf("performance should arrive before slow Top/full: perf=%v top=%v full=%v", perfAt.Sub(start), topAt.Sub(start), fullAt.Sub(start))
	}
	if elapsed := perfAt.Sub(start); elapsed > 350*time.Millisecond {
		t.Errorf("performance waited for slow collectors: %v (expected ~80ms)", elapsed)
	}

	perfTiming := monitorTimingOf(t, perf)
	topTiming := monitorTimingOf(t, top)
	fullTiming := monitorTimingOf(t, full)
	assertMonitorTimingOK(t, "performance", perfTiming, 1)
	assertMonitorTimingOK(t, "topProcesses", topTiming, 1)
	assertMonitorTimingOK(t, "processes", fullTiming, 1)
	if perfTiming.RowCount == 0 || topTiming.RowCount != 16 || fullTiming.RowCount != 4000 {
		t.Errorf("unexpected row counts: perf=%d top=%d full=%d", perfTiming.RowCount, topTiming.RowCount, fullTiming.RowCount)
	}
	if perfTiming.RemoteMs <= 0 || topTiming.RemoteMs <= 0 || fullTiming.RemoteMs <= 0 {
		t.Errorf("expected remote timings > 0: %+v %+v %+v", perfTiming, topTiming, fullTiming)
	}
	t.Logf("FIXED async: perf arrives at %v (remote=%.2fms parse=%.2fms), top at %v (remote=%.2fms parse=%.2fms), full at %v (remote=%.2fms parse=%.2fms)",
		perfAt.Sub(start), perfTiming.RemoteMs, perfTiming.ParseMs,
		topAt.Sub(start), topTiming.RemoteMs, topTiming.ParseMs,
		fullAt.Sub(start), fullTiming.RemoteMs, fullTiming.ParseMs)
}

// TestMonitorProcessDialogWakeImmediateAndStop verifies that opening the
// process dialog wakes the scheduler immediately (without waiting for a ticker
// tick) and closing it stops scheduling full-process collections.
func TestMonitorProcessDialogWakeImmediateAndStop(t *testing.T) {
	server := &fakeMonitorSSH{
		delays: map[string]time.Duration{"processes": 40 * time.Millisecond},
	}
	s, sink := newFakeMonitorSession(t, server)
	s.SetActiveTab("overview")
	// A ticker that never fires proves the immediate refresh comes from wake.
	s.ticker = time.NewTicker(time.Hour)
	defer s.ticker.Stop()
	go s.pollLoop()

	start := time.Now()
	s.SetProcessDialogActive(true)
	waitForMonitorPayload(t, sink, 900*time.Millisecond, func(p map[string]interface{}) bool {
		return p["type"] == "processes"
	})
	if latency := time.Since(start); latency > 600*time.Millisecond {
		t.Fatalf("process dialog wake took %v, expected immediate refresh", latency)
	}
	if got := server.countExecs("processes"); got != 1 {
		t.Fatalf("full process exec count = %d, want 1", got)
	}

	s.SetProcessDialogActive(false)
	// Wake the scheduler while the dialog is closed; overview must not schedule
	// another full-process collection.
	s.SetActiveTab("overview")
	time.Sleep(150 * time.Millisecond)
	if got := server.countExecs("processes"); got != 1 {
		t.Fatalf("full process collection continued after dialog closed: execs=%d", got)
	}
}

// TestMonitorCollectorBusyPreventsOverlap verifies the atomic CAS busy guard
// drops an overlapping trigger of the same collector.
func TestMonitorCollectorBusyPreventsOverlap(t *testing.T) {
	server := &fakeMonitorSSH{
		delays: map[string]time.Duration{"processes": 250 * time.Millisecond},
	}
	s, sink := newFakeMonitorSession(t, server)
	s.triggerFullProcessCollect()
	waitForCondition(t, time.Second, func() bool { return server.countExecs("processes") >= 1 }, "first full process exec to start")
	s.triggerFullProcessCollect() // must be ignored while busy
	waitForMonitorPayload(t, sink, time.Second, func(p map[string]interface{}) bool {
		return p["type"] == "processes"
	})
	time.Sleep(100 * time.Millisecond)
	if got := server.countExecs("processes"); got != 1 {
		t.Fatalf("overlapping full process collection was not prevented: execs=%d", got)
	}
}

// TestMonitorTimingFailureFrame verifies that timeout/truncation failures emit
// a timing-only frame with status=error (no stale data fields) so the frontend
// keeps its previous frame.
func TestMonitorWindowsIndependentPayloadsTimingAndCPUDelta(t *testing.T) {
	server := &fakeMonitorSSH{}
	s, sink := newFakeMonitorSession(t, server)
	s.isWindows = true
	s.isDarwin = false
	s.SetActiveTab("overview")

	s.collectPerformance()
	perf := waitForMonitorPayload(t, sink, time.Second, func(p map[string]interface{}) bool {
		return p["type"] == "performance"
	})
	perfTiming := monitorTimingOf(t, perf)
	assertMonitorTimingOK(t, "windows performance", perfTiming, 1)
	if _, ok := perf["cpu"]; !ok {
		t.Fatalf("windows performance payload missing cpu: %#v", perf)
	}

	s.runTopProcessCollection()
	top := waitForMonitorPayload(t, sink, time.Second, func(p map[string]interface{}) bool {
		return p["type"] == "topProcesses"
	})
	topTiming := monitorTimingOf(t, top)
	assertMonitorTimingOK(t, "windows topProcesses", topTiming, 1)
	if rows, ok := top["topProcesses"].([]interface{}); !ok || len(rows) != 1 {
		t.Fatalf("windows top payload rows mismatch: %#v", top)
	}

	summary := `{"cpu_total":1000,"cpu_idle":700,"cores":4,"proc_count":1,"mem_total":8388608,"mem_avail":4194304,"mem_cached":1024,"mem_buffers":0}`
	s.collectProcesses()
	first := waitForMonitorPayload(t, sink, time.Second, func(p map[string]interface{}) bool {
		if p["type"] != "processes" {
			return false
		}
		return monitorTimingOf(t, p).Seq == 1
	})
	firstTiming := monitorTimingOf(t, first)
	assertMonitorTimingOK(t, "windows processes first", firstTiming, 1)
	firstRows := first["processes"].([]interface{})
	if len(firstRows) != 1 {
		t.Fatalf("windows first process rows = %d, want 1", len(firstRows))
	}
	if cpu := firstRows[0].(map[string]interface{})["cpu"].(float64); cpu != 0 {
		t.Errorf("windows first frame cpu = %v, want 0", cpu)
	}

	// Second sample: +10,000,000 (100ns units = 1s CPU) over a 2s interval ->
	// 50% using the existing cumulative Kernel+User delta algorithm.
	s.procState.lastProcCpuAt = time.Now().Add(-2 * time.Second)
	server.setOutput("windowsProcesses",
		"100\t1\t4096\t20000000\t2\tinit.exe\tC:\\\\init.exe\n---SUMMARY---\n"+summary+"\n")
	s.collectProcesses()
	second := waitForMonitorPayload(t, sink, time.Second, func(p map[string]interface{}) bool {
		if p["type"] != "processes" {
			return false
		}
		return monitorTimingOf(t, p).Seq == 2
	})
	secondTiming := monitorTimingOf(t, second)
	assertMonitorTimingOK(t, "windows processes second", secondTiming, 2)
	secondRows := second["processes"].([]interface{})
	cpu := secondRows[0].(map[string]interface{})["cpu"].(float64)
	if cpu < 45 || cpu > 52 {
		t.Errorf("windows second frame cpu = %v, want ~50 (cumulative delta preserved)", cpu)
	}
}

func TestMonitorDarwinCapabilityBoundariesAndPerformanceTiming(t *testing.T) {
	server := &fakeMonitorSSH{}
	s, sink := newFakeMonitorSession(t, server)
	s.isDarwin = true

	s.collectPerformance()
	perf := waitForMonitorPayload(t, sink, time.Second, func(p map[string]interface{}) bool {
		return p["type"] == "performance"
	})
	perfTiming := monitorTimingOf(t, perf)
	assertMonitorTimingOK(t, "darwin performance", perfTiming, 1)
	if _, embedded := perf["topProcesses"]; embedded {
		t.Error("darwin performance must not embed topProcesses")
	}
	cpu := perf["cpu"].(map[string]interface{})
	if cpu["usage"] != 30.0 {
		t.Errorf("darwin absolute cpu usage = %v, want 30", cpu["usage"])
	}

	s.runTopProcessCollection()
	top := waitForMonitorPayload(t, sink, time.Second, func(p map[string]interface{}) bool {
		return p["type"] == "topProcesses"
	})
	topTiming := monitorTimingOf(t, top)
	if topTiming.Status != monitorTimingStatusOK || topTiming.RowCount != 0 {
		t.Errorf("darwin top timing mismatch: %+v", topTiming)
	}
	if rows, ok := top["topProcesses"].([]interface{}); !ok || len(rows) != 0 {
		t.Errorf("darwin top should be an empty success boundary: %#v", top)
	}

	s.collectProcesses()
	proc := waitForMonitorPayload(t, sink, time.Second, func(p map[string]interface{}) bool {
		return p["type"] == "processes"
	})
	procTiming := monitorTimingOf(t, proc)
	if procTiming.Status != monitorTimingStatusOK || procTiming.RowCount != 0 {
		t.Errorf("darwin processes timing mismatch: %+v", procTiming)
	}
	if rows, ok := proc["processes"].([]interface{}); !ok || len(rows) != 0 {
		t.Errorf("darwin processes should be an empty success boundary: %#v", proc)
	}
}

func TestMonitorTimingFailureFrame(t *testing.T) {
	cases := []struct {
		name       string
		collector  string
		outputKey  string
		frameType  string
		dataField  string
		outputSize int
		trigger    func(*MonitorSession)
	}{
		{"performance", "performance", "performance", "performance", "cpu", monitorMaxOutputBytes + 1024, func(s *MonitorSession) { s.triggerPerformanceCollect() }},
		{"topProcesses", "topProcesses", "topList", "topProcesses", "topProcesses", monitorMaxOutputBytes + 1024, func(s *MonitorSession) { s.triggerTopProcessCollect() }},
		{"processes", "processes", "processes", "processes", "processes", fullProcessMaxOutputBytes + 1024, func(s *MonitorSession) { s.triggerFullProcessCollect() }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := &fakeMonitorSSH{
				outputs: map[string]string{tc.outputKey: strings.Repeat("x", tc.outputSize)},
			}
			s, sink := newFakeMonitorSession(t, server)
			tc.trigger(s)
			frame := waitForMonitorPayload(t, sink, 2*time.Second, func(p map[string]interface{}) bool {
				return p["type"] == tc.frameType
			})
			if _, has := frame[tc.dataField]; has {
				t.Errorf("failure frame must not include %q data: %#v", tc.dataField, frame)
			}
			timing := monitorTimingOf(t, frame)
			if timing.Status != monitorTimingStatusError {
				t.Errorf("status = %q, want error", timing.Status)
			}
			if timing.Error == "" || !strings.Contains(timing.Error, "exceeded") {
				t.Errorf("error = %q, want truncation error", timing.Error)
			}
			if timing.RowCount != 0 || timing.Seq != 1 {
				t.Errorf("failure timing mismatch: %+v", timing)
			}
		})
	}
}
