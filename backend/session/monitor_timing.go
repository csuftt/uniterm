package session

import "time"

// MonitorTiming describes one collector attempt. Every collector (performance,
// top processes, full processes) owns an independent sequence number and
// reports its timing either alongside its data frame or in a timing-only frame
// when the attempt failed (so the UI keeps the previous data).
type MonitorTiming struct {
	Seq         uint64  `json:"seq"`
	StartedAtMs int64   `json:"startedAtMs"`
	SentAtMs    int64   `json:"sentAtMs"`
	RemoteMs    float64 `json:"remoteMs"`
	ParseMs     float64 `json:"parseMs"`
	TotalMs     float64 `json:"totalMs"`
	RowCount    int     `json:"rowCount"`
	Status      string  `json:"status"`
	Error       string  `json:"error,omitempty"`
}

const (
	monitorTimingStatusOK    = "ok"
	monitorTimingStatusError = "error"
)

// procCPUSample is one /proc/<pid>/stat CPU sample. startTime guards against
// PID reuse: a reused PID has a different start time and must not produce a
// delta against the previous process.
type procCPUSample struct {
	ticks     uint64
	startTime uint64
}

func durationMs(d time.Duration) float64 {
	if d < 0 {
		d = 0
	}
	return roundFloat(float64(d)/float64(time.Millisecond), 2)
}

func makeMonitorTiming(seq uint64, started time.Time) MonitorTiming {
	return MonitorTiming{
		Seq:         seq,
		StartedAtMs: started.UnixMilli(),
	}
}

func finalizeMonitorTiming(t *MonitorTiming, started time.Time, rows int, status string, err error) {
	now := time.Now()
	t.SentAtMs = now.UnixMilli()
	t.TotalMs = durationMs(now.Sub(started))
	t.RowCount = rows
	if status == "" {
		status = monitorTimingStatusOK
	}
	if err != nil {
		status = monitorTimingStatusError
	}
	t.Status = status
	if err != nil {
		t.Error = err.Error()
	}
}
