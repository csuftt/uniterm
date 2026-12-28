package session

import (
	"encoding/json"
	"fmt"
	"math"
	"net"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ys-ll/uniterm/backend/log"
	"golang.org/x/crypto/ssh"
)

type cpuSample struct{ total, idle uint64 }

type netSample struct{ rx, tx uint64 }

// diskIOStat holds the cumulative fields of a Linux block device stat file
// (/sys/class/block/<device>/stat) or the equivalent fields of /proc/diskstats.
type diskIOStat struct {
	readIOs      uint64
	readMerges   uint64
	readSectors  uint64
	readTicks    uint64
	writeIOs     uint64
	writeMerges  uint64
	writeSectors uint64
	writeTicks   uint64
	inFlight     uint64
	ioTicks      uint64
	timeInQueue  uint64
}

// DiskIOTarget is the resolved mount point -> block device mapping. Mapping is
// resolved once when the detail target is selected (or a disk snapshot is
// loaded), never on the recurring performance poll.
type DiskIOTarget struct {
	MountPoint string `json:"mountPoint"`
	Source     string `json:"source"`
	FSType     string `json:"fsType"`
	Device     string `json:"device"`
	Supported  bool   `json:"supported"`
}

// DiskIOPayload is the per-target disk I/O block embedded in the performance
// payload while a disk detail target is active. Await fields are nil when the
// interval completed no I/O operations (rendered as "--" by the UI).
type DiskIOPayload struct {
	MountPoint       string   `json:"mountPoint"`
	Source           string   `json:"source"`
	FSType           string   `json:"fsType"`
	Device           string   `json:"device"`
	Supported        bool     `json:"supported"`
	ReadBytesPerSec  float64  `json:"readBytesPerSec"`
	WriteBytesPerSec float64  `json:"writeBytesPerSec"`
	ReadOpsPerSec    float64  `json:"readOpsPerSec"`
	WriteOpsPerSec   float64  `json:"writeOpsPerSec"`
	ReadAwaitMs      *float64 `json:"readAwaitMs"`
	WriteAwaitMs     *float64 `json:"writeAwaitMs"`
	AwaitMs          *float64 `json:"awaitMs"`
	AquSz            float64  `json:"aquSz"`
	UtilPct          float64  `json:"utilPct"`
	InFlight         uint64   `json:"inFlight"`
	ReadBytesTotal   uint64   `json:"readBytesTotal"`
	WriteBytesTotal  uint64   `json:"writeBytesTotal"`
	SampleSec        float64  `json:"sampleSec"`
}

// Monitor metrics poll interval in seconds. Network byte rates are computed
// from deltas over this window and divided by it to yield bytes/second.
const performancePollSec = 3

// Optional collectors keep the default overview cost low. Each collector runs
// on its own goroutine guarded by an atomic CAS busy flag; the scheduler only
// fires due collectors and never waits for a remote command.
const (
	topProcessLimit           = 8
	performancePollInterval   = 3 * time.Second
	topProcessPollInterval    = 5 * time.Second
	processDialogPollInterval = 3 * time.Second
	systemInfoPollInterval    = 30 * time.Second
	monitorScheduleTick       = 1 * time.Second
	monitorCmdTimeout         = 8 * time.Second
	monitorMaxOutputBytes     = 256 * 1024
	fullProcessMaxOutputBytes = 1024 * 1024
)

// monitorPerfState belongs exclusively to the performance collector. Each
// collector owns a separate state block so the collectors can run on
// independent goroutines without racing on shared delta baselines.
type monitorPerfState struct {
	lastCpuTotal  uint64
	lastCpuIdle   uint64
	lastCpuUser   uint64
	lastCpuSystem uint64
	lastCpuIowait uint64
	lastNetRx     uint64
	lastNetTx     uint64
	hasPrev       bool

	// cpuAbsPct indicates the CPU section reports absolute percentages that
	// should be used directly (macOS: no cumulative tick source) instead of
	// the delta-between-samples calculation used on Linux.
	cpuAbsPct bool

	// Per-core and per-interface deltas for the expandable detail lists.
	lastPerCpu      map[int]cpuSample
	lastNetPerIface map[string]netSample

	// Active disk I/O detail target and its last cumulative baseline.
	lastDiskIOTarget *DiskIOTarget
	lastDiskIOStat   *diskIOStat
	lastDiskIOAt     time.Time
}

// monitorProcState belongs exclusively to the full-process collector. It keeps
// the process-tab summary CPU baseline, the Windows cumulative per-PID CPU
// baseline and the Linux /proc/<pid>/stat delta baseline.
type monitorProcState struct {
	lastProcCpuTotal uint64
	lastProcCpuIdle  uint64
	hasProcPrev      bool

	// Per-process cumulative CPU time (100ns) and sample timestamp for the
	// Windows process list, where CPU% is derived from deltas in Go.
	lastProcCpu   map[int]uint64
	lastProcCpuAt time.Time
	lastProcCores int

	// Linux /proc/<pid>/stat baseline (one sample per process).
	lastProcStat   map[int]procCPUSample
	lastProcStatAt time.Time
	clkTck         float64
}

// monitorTopState belongs exclusively to the lightweight Top process collector.
type monitorTopState struct {
	lastProcSamples map[int]procCPUSample
	lastProcAt      time.Time
}

type PortInfo struct {
	Protocol  string `json:"protocol"`
	LocalAddr string `json:"localAddr"`
	State     string `json:"state"`
	Process   string `json:"process"`
}

type DiskInfo struct {
	Name       string `json:"name"`
	Type       string `json:"type"`
	Size       string `json:"size"`
	MountPoint string `json:"mountPoint"`
	Used       string `json:"used"`
	Total      string `json:"total"`
	Usage      int    `json:"usage"`
	Media      string `json:"media"`
	FSType     string `json:"fsType"`
	UUID       string `json:"uuid"`
	Vendor     string `json:"vendor"`
	Model      string `json:"model"`
}

type NetCardInfo struct {
	Name       string   `json:"name"`
	State      string   `json:"state"`
	MAC        string   `json:"mac"`
	Speed      string   `json:"speed"`
	Type       string   `json:"type"`
	BondMaster string   `json:"bondMaster"`
	BondSlaves []string `json:"bondSlaves"`
	IPAddrs    []string `json:"ipAddrs"`
}

// Monitor display sections. Disabled sections are skipped by the poll loop
// (their remote commands are not sent, reducing load on the node) and left
// out of the emitted payload. Unknown keys / an empty map mean enabled.
var monitorSections = []string{"cpu", "allCpu", "memory", "network", "allNet", "disk", "processTop"}

type MonitorSession struct {
	baseSession
	client *ssh.Client
	config ConnectionConfig
	// isWindows is set once during Connect when the remote is Windows
	// OpenSSH (or a Windows shell answers the platform probe). All collectors
	// branch on it to run PowerShell instead of POSIX shell commands.
	isWindows bool
	// isDarwin is set once during Connect when a POSIX probe reports Darwin
	// (macOS has no /proc or Linux tools, so it uses its own collectors).
	isDarwin bool
	ticker   *time.Ticker
	quit     chan struct{}
	quitOnce sync.Once
	// wake immediately triggers a scheduler pass (used by the process dialog
	// so opening it does not wait for the next ticker tick).
	wake chan struct{}
	// Collector states are intentionally separate; each collector goroutine is
	// the sole writer of its own state block.
	perfState monitorPerfState
	procState monitorProcState
	topState  monitorTopState
	// Independent per-collector sequence numbers and busy guards.
	perfSeq         atomic.Uint64
	procSeq         atomic.Uint64
	topSeq          atomic.Uint64
	performanceBusy atomic.Bool
	topBusy         atomic.Bool
	processBusy     atomic.Bool
	sysInfoBusy     atomic.Bool
	// timingHook is an optional test observer for per-collector timing.
	timingHook func(collector string, timing MonitorTiming)
	// emitFramingMu serializes complete JSON frame emissions from the
	// independent collector goroutines.
	emitFramingMu sync.Mutex
	activeTab     string
	paused        bool
	sections      map[string]bool
	// diskIOTarget is the resolved target for the disk detail panel; nil means
	// no target is being sampled. Mapping happens in SetDiskIOTarget, not in
	// the poll loop.
	diskIOTarget *DiskIOTarget
	// processDialogActive requests full-process collection independently of the
	// active tab so the overview sidebar keeps refreshing performance and Top.
	processDialogActive bool
	mu                  sync.RWMutex
}

func NewMonitorSession(id string) *MonitorSession {
	return &MonitorSession{
		baseSession: baseSession{
			id:          id,
			sessionType: "monitor",
			status:      StatusDisconnected,
		},
		quit:      make(chan struct{}),
		wake:      make(chan struct{}, 1),
		activeTab: "performance",
	}
}

func (s *MonitorSession) triggerWake() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *MonitorSession) reportTiming(collector string, timing MonitorTiming) {
	if hook := s.timingHook; hook != nil {
		hook(collector, timing)
	}
}

// emitMonitorFrame marshals and emits one complete JSON frame. Serializing the
// emission keeps frame boundaries intact even when independent collectors
// finish at the same time (the session must not use the terminal emit loop,
// which would concatenate JSON frames).
func (s *MonitorSession) emitMonitorFrame(payload map[string]interface{}) {
	data, err := json.Marshal(payload)
	if err != nil {
		return
	}
	s.emitFramingMu.Lock()
	s.emitData(data)
	s.emitFramingMu.Unlock()
}

// SetActiveTab updates the active monitor tab and wakes the scheduler so a
// newly selected tab starts collecting immediately instead of waiting for the
// next ticker tick.
func (s *MonitorSession) SetActiveTab(tab string) {
	s.mu.Lock()
	s.activeTab = tab
	s.mu.Unlock()
	s.triggerWake()
}

func (s *MonitorSession) SetPaused(paused bool) {
	s.mu.Lock()
	s.paused = paused
	s.mu.Unlock()
}

func (s *MonitorSession) IsPaused() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.paused
}

func (s *MonitorSession) ActiveTab() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.activeTab
}

// SetProcessDialogActive toggles full-process collection for the process
// dialog without changing the active tab (so performance keeps refreshing).
// Opening the dialog immediately wakes the scheduler for the first full-process
// refresh; closing it stops scheduling full-process collection.
func (s *MonitorSession) SetProcessDialogActive(active bool) {
	s.mu.Lock()
	s.processDialogActive = active
	s.mu.Unlock()
	if active {
		s.triggerWake()
	}
}

func (s *MonitorSession) ProcessDialogActive() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.processDialogActive
}

// SetDiskIOTarget selects a mount point for the disk I/O detail panel. An
// empty mountPoint clears the target. The mount point -> block device mapping
// is resolved once here and cached; recurring polls only read one stat file.
func (s *MonitorSession) SetDiskIOTarget(mountPoint string) error {
	mount := strings.TrimSpace(mountPoint)
	if mount == "" {
		s.mu.Lock()
		s.diskIOTarget = nil
		s.mu.Unlock()
		return nil
	}
	if !validDiskIOMountPoint(mount) {
		return fmt.Errorf("invalid disk mount point: %s", mount)
	}
	var target *DiskIOTarget
	switch {
	case s.isWindows:
		target = windowsDiskIOTarget(mount)
	case s.isDarwin:
		// macOS has no equivalent block-layer counters; keep the target so the
		// payload can report supported=false instead of faking Linux metrics.
		target = &DiskIOTarget{MountPoint: mount, Source: mount, Supported: false}
	default:
		if s.client == nil {
			return fmt.Errorf("monitor session is not connected")
		}
		resolved, err := s.resolveDiskIOTarget(mount)
		if err != nil {
			return err
		}
		target = resolved
	}
	s.mu.Lock()
	s.diskIOTarget = target
	s.mu.Unlock()
	return nil
}

func (s *MonitorSession) diskIOTargetSnapshot() *DiskIOTarget {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.diskIOTarget
}

// validDiskIOMountPoint rejects control characters and relative paths before
// they reach remote shell command construction.
func validDiskIOMountPoint(mount string) bool {
	if mount == "" || strings.ContainsAny(mount, "\r\n\x00") {
		return false
	}
	if strings.HasPrefix(mount, "/") {
		return true
	}
	if len(mount) >= 2 && mount[1] == ':' {
		c := mount[0]
		return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
	}
	return false
}

// SetMonitorSections toggles which display sections the poll loop collects.
// Keys are section names ("cpu", "allCpu", ...); missing keys stay enabled.
func (s *MonitorSession) SetMonitorSections(sections map[string]bool) {
	cloned := make(map[string]bool, len(sections))
	for _, k := range monitorSections {
		if v, ok := sections[k]; ok {
			cloned[k] = v
		} else {
			cloned[k] = true
		}
	}
	s.mu.Lock()
	s.sections = cloned
	s.mu.Unlock()
}

func (s *MonitorSession) sectionEnabled(name string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if len(s.sections) == 0 {
		return true
	}
	return s.sections[name]
}

func (s *MonitorSession) Connect(config ConnectionConfig) error {
	s.setStatus(StatusConnecting)
	s.config = config
	s.title = fmt.Sprintf("%s@%s", config.User, config.Host)

	authMethods, cleanup, err := buildAuthMethodsWithCleanup(config)
	if err != nil {
		s.setStatus(StatusError)
		return err
	}
	defer cleanup()

	algoSet, _, err := resolveSSHAlgorithms(config.SSHAlgorithms)
	if err != nil {
		return err
	}
	clientConfig := &ssh.ClientConfig{
		User:              config.User,
		Auth:              authMethods,
		Timeout:           30 * time.Second,
		HostKeyCallback:   HostKeyCallback(config.Host, strconv.Itoa(config.Port), s.id),
		Config:            algoSet.config(),
		HostKeyAlgorithms: algoSet.HostKeys,
	}

	addr := net.JoinHostPort(config.Host, strconv.Itoa(config.Port))
	client, err := dialSSHTCP(addr, clientConfig, config.Proxy)
	if err != nil {
		s.setStatus(StatusError)
		return fmt.Errorf("ssh dial: %w", err)
	}

	s.client = client
	s.isWindows = detectWindowsRemote(client)
	if !s.isWindows {
		s.isDarwin = detectDarwinRemote(client)
	}
	remoteOS := "linux"
	if s.isWindows {
		remoteOS = remoteOSWindowsOpenSSH
	} else if s.isDarwin {
		remoteOS = remoteOSDarwin
	}
	log.Writef("monitor %s remote detected: sv=%q remoteOS=%q", s.ID(), client.ServerVersion(), remoteOS)
	s.setStatus(StatusConnected)

	s.triggerSystemInfo()

	s.ticker = time.NewTicker(monitorScheduleTick)
	go s.pollLoop()

	return nil
}

func (s *MonitorSession) triggerSystemInfo() {
	if !s.sysInfoBusy.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer s.sysInfoBusy.Store(false)
		s.pushSystemInfo()
	}()
}

func (s *MonitorSession) pushSystemInfo() {
	info := s.collectSystemInfo()
	if info != nil {
		s.emitMonitorFrame(map[string]interface{}{
			"type":   "system",
			"system": info,
		})
	}
}

func (s *MonitorSession) collectSystemInfo() map[string]interface{} {
	if s.isWindows {
		return s.collectSystemInfoWindows()
	}
	if s.isDarwin {
		return s.collectDarwinSystemInfo()
	}
	return s.collectSystemInfoPosix()
}

// monitorPollPlan decides which collectors are due on a scheduler tick. It is
// a pure function so the tab/dialog/section combinations can be tested directly:
//
//	overview                    -> performance (3s) + Top processes (5s, if enabled)
//	performance                 -> performance (3s)
//	processes                   -> full process list (3s)
//	overview + processDialog    -> performance + Top + full processes (3s)
//	performance + processDialog -> performance + full processes (3s)
//
// Opening the process dialog additionally sends an immediate wake which forces
// the first full-process collection without waiting for the ticker or interval.
func monitorPollPlan(tab string, paused, dialogActive, topEnabled bool, now, lastPerf, lastTop, lastFull time.Time) (collectPerformance, collectFull, collectTop bool) {
	if paused {
		return false, false, false
	}
	duePerf := lastPerf.IsZero() || now.Sub(lastPerf) >= performancePollInterval
	dueTop := lastTop.IsZero() || now.Sub(lastTop) >= topProcessPollInterval
	dueFull := lastFull.IsZero() || now.Sub(lastFull) >= processDialogPollInterval

	collectPerformance = (tab == "performance" || tab == "overview") && duePerf
	collectTop = tab == "overview" && topEnabled && dueTop
	if tab == "processes" || dialogActive {
		collectFull = dueFull
	}
	return collectPerformance, collectFull, collectTop
}

// pollLoop is a scheduler only: it decides which collector is due and starts
// its goroutine. It never waits for a remote command, so a slow Top or full
// process collection cannot delay the performance refresh (and vice versa).
func (s *MonitorSession) pollLoop() {
	// Shift the anchor back by half a tick so the 3s/5s intervals land on the
	// corresponding ticker ticks even when the ticker was created just before
	// this goroutine started.
	anchor := time.Now().Add(-monitorScheduleTick / 2)
	lastPerf := anchor
	lastTop := anchor
	lastFull := anchor
	lastSys := anchor

	schedule := func(now time.Time, forceFull bool) {
		s.mu.RLock()
		tab := s.activeTab
		paused := s.paused
		dialogActive := s.processDialogActive
		s.mu.RUnlock()
		if paused {
			return
		}

		topEnabled := s.sectionEnabled("processTop")
		collectPerf, collectFull, collectTop := monitorPollPlan(
			tab, paused, dialogActive, topEnabled, now, lastPerf, lastTop, lastFull)

		if collectPerf {
			lastPerf = now
			s.triggerPerformanceCollect()
		}
		if collectTop {
			lastTop = now
			s.triggerTopProcessCollect()
		}
		if forceFull && dialogActive {
			collectFull = true
		}
		if collectFull {
			lastFull = now
			s.triggerFullProcessCollect()
		}
		if now.Sub(lastSys) >= systemInfoPollInterval {
			lastSys = now
			s.triggerSystemInfo()
		}
	}

	for {
		select {
		case <-s.quit:
			return
		case <-s.wake:
			schedule(time.Now(), true)
		case now := <-s.ticker.C:
			schedule(now, false)
		}
	}
}

func (s *MonitorSession) triggerPerformanceCollect() {
	if !s.performanceBusy.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer s.performanceBusy.Store(false)
		s.collectPerformance()
	}()
}

func (s *MonitorSession) triggerTopProcessCollect() {
	if !s.topBusy.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer s.topBusy.Store(false)
		s.runTopProcessCollection()
	}()
}

func (s *MonitorSession) triggerFullProcessCollect() {
	if !s.processBusy.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer s.processBusy.Store(false)
		s.collectProcesses()
	}()
}

// probePerformance runs the platform probe script for the enabled sections.
// POSIX hosts go through the /proc shell script; Windows hosts use a
// PowerShell script. When target is active, the probe appends one read of
// that device's stat file (POSIX) or its logical-disk counters (Windows).
func (s *MonitorSession) probePerformance(cpuOn, memOn, diskOn, netOn, allCpu, allNet bool, target *DiskIOTarget) ([]byte, error) {
	if s.isWindows {
		logicalDisk := ""
		if target != nil && target.Supported {
			logicalDisk = target.Device
		}
		return s.runPSScript(buildWindowsPerformanceScriptWithDiskIO(cpuOn, memOn, diskOn, netOn, allCpu, allNet, logicalDisk))
	}
	return s.probePerformancePosix(cpuOn, memOn, diskOn, netOn, allCpu, allNet, target)
}

func (s *MonitorSession) collectPerformance() {
	started := time.Now()
	timing := makeMonitorTiming(s.perfSeq.Add(1), started)
	target := s.diskIOTargetSnapshot()
	if s.isDarwin {
		s.collectDarwinPerformanceWithTiming(target, &timing, started)
		return
	}
	cpuOn := s.sectionEnabled("cpu")
	memOn := s.sectionEnabled("memory")
	diskOn := s.sectionEnabled("disk")
	netOn := s.sectionEnabled("network")

	remoteStart := time.Now()
	out, err := s.probePerformance(cpuOn, memOn, diskOn, netOn,
		s.sectionEnabled("allCpu") && cpuOn, s.sectionEnabled("allNet") && netOn, target)
	timing.RemoteMs = durationMs(time.Since(remoteStart))
	if err != nil {
		// Keep the previous frame in the UI; emit a timing-only failure frame
		// so the frontend can annotate the failure and keep the old gauges.
		log.Writef("monitor %s performance poll failed: %v", s.ID(), err)
		finalizeMonitorTiming(&timing, started, 0, monitorTimingStatusError, err)
		s.emitMonitorFrame(map[string]interface{}{"type": "performance", "timing": timing})
		s.reportTiming("performance", timing)
		return
	}

	parseStart := time.Now()
	extras := map[string]interface{}{}
	now := time.Now()
	if target != nil {
		var payload DiskIOPayload
		if s.isWindows {
			payload = parseWindowsDiskIOPayload(target, string(out))
		} else {
			raw := strings.Join(extractSectionRawLines(string(out), "DISKIOSTAT"), "\n")
			cur, ok := parseBlockStat(raw)
			var curPtr *diskIOStat
			if ok {
				curPtr = &cur
			}
			if s.perfState.lastDiskIOTarget != target {
				// New target or re-opened detail panel: drop the old baseline.
				s.perfState.lastDiskIOStat = nil
				s.perfState.lastDiskIOAt = time.Time{}
			}
			var nextStat *diskIOStat
			var nextAt time.Time
			payload, nextStat, nextAt = computeDiskIOPayload(
				target, s.perfState.lastDiskIOStat, s.perfState.lastDiskIOAt, curPtr, now)
			s.perfState.lastDiskIOStat = nextStat
			s.perfState.lastDiskIOAt = nextAt
			s.perfState.lastDiskIOTarget = target
		}
		extras["diskIO"] = payload
	} else {
		s.perfState.lastDiskIOTarget = nil
		s.perfState.lastDiskIOStat = nil
		s.perfState.lastDiskIOAt = time.Time{}
	}
	s.assemblePerformanceWithTiming(string(out), cpuOn, memOn, diskOn, netOn, extras, &timing, started, parseStart)
}

// assemblePerformance parses the sectioned remote-script output (the same
// "---S:*---" / "---CORE---" / "---NETCARDS---" layout emitted by both the
// Linux and Darwin collectors) and emits the "performance" payload. Holding
// this in one place lets the Darwin collector reuse the identical gauges.
func (s *MonitorSession) assemblePerformance(out string, cpuOn, memOn, diskOn, netOn bool) {
	timing := makeMonitorTiming(s.perfSeq.Add(1), time.Now())
	started := time.Now()
	s.assemblePerformanceWithTiming(out, cpuOn, memOn, diskOn, netOn, nil, &timing, started, started)
}

func (s *MonitorSession) assemblePerformanceWith(out string, cpuOn, memOn, diskOn, netOn bool, extras map[string]interface{}) {
	s.assemblePerformanceWithTiming(out, cpuOn, memOn, diskOn, netOn, extras, nil, time.Time{}, time.Time{})
}

func (s *MonitorSession) assemblePerformanceWithTiming(out string, cpuOn, memOn, diskOn, netOn bool, extras map[string]interface{}, timing *MonitorTiming, started, parseStart time.Time) {
	// Split the marker sections: "S:*" sections hold key=value lines, the
	// detail sections keep raw lines for their parsers.
	kv := map[string]map[string]string{}
	raw := map[string][]string{}
	cur := ""
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "---") && strings.HasSuffix(line, "---") {
			cur = strings.Trim(line, "-")
			continue
		}
		if cur == "" {
			continue
		}
		if strings.HasPrefix(cur, "S:") {
			idx := strings.Index(line, "=")
			if idx <= 0 {
				continue
			}
			if kv[cur] == nil {
				kv[cur] = map[string]string{}
			}
			kv[cur][line[:idx]] = line[idx+1:]
		} else {
			raw[cur] = append(raw[cur], line)
		}
	}

	getU64 := func(sec, key string) uint64 {
		v, _ := strconv.ParseUint(strings.TrimSpace(kv[sec][key]), 10, 64)
		return v
	}
	getS := func(sec, key string) string {
		return strings.TrimSpace(kv[sec][key])
	}

	payload := map[string]interface{}{
		"type": "performance",
	}

	if cpuOn {
		cpuTotal := getU64("S:CPU", "cpu_total")
		cpuIdle := getU64("S:CPU", "cpu_idle")
		cpuUser := getU64("S:CPU", "cpu_user")
		cpuSystem := getU64("S:CPU", "cpu_system")
		cpuIowait := getU64("S:CPU", "cpu_iowait")
		cores := int(getU64("S:CPU", "cores"))

		// CPU usage: need delta between two samples (guard against uint64 underflow)
		cpuUsage := 0.0
		cpuUserPct := 0.0
		cpuSystemPct := 0.0
		cpuIowaitPct := 0.0
		if s.perfState.cpuAbsPct {
			// macOS reports absolute percentages already (cpu_total=100).
			cpuUsage = clampPct(100 - float64(cpuIdle))
			cpuUserPct = clampPct(float64(cpuUser))
			cpuSystemPct = clampPct(float64(cpuSystem))
		} else if s.perfState.hasPrev {
			if totalDiff, ok := uintDelta(cpuTotal, s.perfState.lastCpuTotal); ok && totalDiff > 0 {
				if idleDiff, ok := uintDelta(cpuIdle, s.perfState.lastCpuIdle); ok {
					cpuUsage = clampPct((float64(totalDiff) - float64(idleDiff)) / float64(totalDiff) * 100)
				}
				if userDiff, ok := uintDelta(cpuUser, s.perfState.lastCpuUser); ok {
					cpuUserPct = clampPct(float64(userDiff) / float64(totalDiff) * 100)
				}
				if sysDiff, ok := uintDelta(cpuSystem, s.perfState.lastCpuSystem); ok {
					cpuSystemPct = clampPct(float64(sysDiff) / float64(totalDiff) * 100)
				}
				if ioDiff, ok := uintDelta(cpuIowait, s.perfState.lastCpuIowait); ok {
					cpuIowaitPct = clampPct(float64(ioDiff) / float64(totalDiff) * 100)
				}
			}
		}

		// "Total CPU" style metric: usage x cores (as HexHub shows)
		cpuTotalPct := cpuUsage
		if cores > 0 {
			cpuTotalPct = cpuUsage * float64(cores)
		}

		load1, load5, load15 := 0.0, 0.0, 0.0
		if parts := strings.Fields(getS("S:CPU", "loadavg")); len(parts) >= 3 {
			load1, _ = strconv.ParseFloat(parts[0], 64)
			load5, _ = strconv.ParseFloat(parts[1], 64)
			load15, _ = strconv.ParseFloat(parts[2], 64)
		}

		payload["cpu"] = map[string]interface{}{
			"usage":     roundFloat(cpuUsage, 1),
			"total":     roundFloat(cpuTotalPct, 1),
			"user":      roundFloat(cpuUserPct, 1),
			"system":    roundFloat(cpuSystemPct, 1),
			"iowait":    roundFloat(cpuIowaitPct, 1),
			"cores":     cores,
			"processes": int(getU64("S:CPU", "processes")),
			"handles":   getU64("S:CPU", "handles"),
			"load1":     roundFloat(load1, 2),
			"load5":     roundFloat(load5, 2),
			"load15":    roundFloat(load15, 2),
		}

		s.perfState.lastCpuTotal = cpuTotal
		s.perfState.lastCpuIdle = cpuIdle
		s.perfState.lastCpuUser = cpuUser
		s.perfState.lastCpuSystem = cpuSystem
		s.perfState.lastCpuIowait = cpuIowait
	}

	if memOn {
		memTotal := getU64("S:MEM", "mem_total")
		memAvail := getU64("S:MEM", "mem_avail")
		memUsage := 0.0
		if memTotal > 0 {
			memUsage = float64(memTotal-memAvail) / float64(memTotal) * 100
		}
		swapTotal := getU64("S:MEM", "swap_total")
		swapFree := getU64("S:MEM", "swap_free")
		if raw := getS("S:MEM", "swap_usage"); raw != "" {
			if total, free, ok := parseDarwinSwapUsageKB(raw); ok {
				swapTotal, swapFree = total, free
			}
		}
		swapUsage := 0.0
		if swapTotal > 0 {
			swapUsage = float64(swapTotal-swapFree) / float64(swapTotal) * 100
		}
		payload["memory"] = map[string]interface{}{
			"total":   roundFloat(float64(memTotal)/1024/1024, 2),
			"used":    roundFloat(float64(memTotal-memAvail)/1024/1024, 2),
			"free":    roundFloat(float64(memAvail)/1024/1024, 2),
			"usage":   roundFloat(memUsage, 1),
			"cached":  roundFloat(float64(getU64("S:MEM", "mem_cached"))/1024/1024, 2),
			"buffers": roundFloat(float64(getU64("S:MEM", "mem_buffers"))/1024/1024, 2),
		}
		payload["swap"] = map[string]interface{}{
			"total": roundFloat(float64(swapTotal)/1024/1024, 2),
			"used":  roundFloat(float64(swapTotal-swapFree)/1024/1024, 2),
			"usage": roundFloat(swapUsage, 1),
		}
	}

	if diskOn {
		// The probe script reports KB figures summed over every unique /dev
		// filesystem; convert them to bytes for the human formatting.
		diskTotalKB := getU64("S:DISK", "disk_total")
		diskUsedKB := getU64("S:DISK", "disk_used")
		payload["disk"] = map[string]interface{}{
			"total": formatBytes(diskTotalKB * 1024),
			"used":  formatBytes(diskUsedKB * 1024),
			"usage": int(getU64("S:DISK", "disk_usage")),
		}
	}

	if netOn {
		netRx := getU64("S:NET", "net_rx")
		netTx := getU64("S:NET", "net_tx")
		netRxRate := uint64(0)
		netTxRate := uint64(0)
		if s.perfState.hasPrev {
			if netRx >= s.perfState.lastNetRx {
				netRxRate = uint64(math.Round(float64(netRx-s.perfState.lastNetRx) / performancePollSec))
			}
			if netTx >= s.perfState.lastNetTx {
				netTxRate = uint64(math.Round(float64(netTx-s.perfState.lastNetTx) / performancePollSec))
			}
		}
		payload["network"] = map[string]interface{}{
			"rx":      netRxRate,
			"tx":      netTxRate,
			"rxTotal": netRx,
			"txTotal": netTx,
		}
		s.perfState.lastNetRx = netRx
		s.perfState.lastNetTx = netTx
	}

	if s.sectionEnabled("allCpu") && s.sectionEnabled("cpu") {
		if cpus := s.computePerCore(strings.Join(raw["CORE"], "\n")); len(cpus) > 0 {
			payload["cpus"] = cpus
		}
	}
	if s.sectionEnabled("allNet") && s.sectionEnabled("network") {
		if nets := s.computePerNic(strings.Join(raw["NETCARDS"], "\n")); len(nets) > 0 {
			payload["nets"] = nets
		}
	}

	for k, v := range extras {
		payload[k] = v
	}
	if timing != nil {
		if !parseStart.IsZero() {
			timing.ParseMs = durationMs(time.Since(parseStart))
		}
		finalizeMonitorTiming(timing, started, countPerformanceSections(payload), monitorTimingStatusOK, nil)
		payload["timing"] = *timing
		s.reportTiming("performance", *timing)
	}
	s.emitMonitorFrame(payload)

	s.perfState.hasPrev = true
}

// countPerformanceSections counts the top-level metric sections in a
// performance payload (excluding frame metadata), used as timing.rowCount.
func countPerformanceSections(payload map[string]interface{}) int {
	n := 0
	for k := range payload {
		switch k {
		case "type", "timing":
			continue
		default:
			n++
		}
	}
	return n
}

// computePerCore turns the "---CORE---" subsection (one /proc/stat cpuN line
// per core) into per-core usage percentages using delta-with-previous-sample.
func (s *MonitorSession) computePerCore(corePart string) []map[string]interface{} {
	if s.perfState.lastPerCpu == nil {
		s.perfState.lastPerCpu = map[int]cpuSample{}
	}
	next := map[int]cpuSample{}
	usage := map[int]float64{}
	for _, line := range strings.Split(corePart, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "cpu") {
			continue
		}
		f := strings.Fields(line)
		if len(f) < 9 {
			continue
		}
		core, err := strconv.Atoi(strings.TrimPrefix(f[0], "cpu"))
		if err != nil {
			continue
		}
		var total uint64
		for i := 1; i <= 8; i++ {
			n, _ := strconv.ParseUint(f[i], 10, 64)
			total += n
		}
		idle, _ := strconv.ParseUint(f[4], 10, 64)
		if prev, ok := s.perfState.lastPerCpu[core]; ok && total >= prev.total {
			if diff := total - prev.total; diff > 0 {
				idleDiff := uint64(0)
				if idle >= prev.idle {
					idleDiff = idle - prev.idle
				}
				if idleDiff > diff {
					idleDiff = diff
				}
				usage[core] = clampPct(float64(diff-idleDiff) / float64(diff) * 100)
			}
		}
		next[core] = cpuSample{total: total, idle: idle}
	}
	s.perfState.lastPerCpu = next

	keys := make([]int, 0, len(usage))
	for k := range usage {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	result := make([]map[string]interface{}, 0, len(keys))
	for _, k := range keys {
		result = append(result, map[string]interface{}{"core": k, "usage": roundFloat(usage[k], 1)})
	}
	return result
}

// computePerNic turns the "---NET---" subsection ("name rx rx tx") into
// per-interface byte counters and rates, skipping loopback.
func (s *MonitorSession) computePerNic(netPart string) []map[string]interface{} {
	if s.perfState.lastNetPerIface == nil {
		s.perfState.lastNetPerIface = map[string]netSample{}
	}
	type netStats struct {
		rateRx, rateTx, rxTotal, txTotal uint64
	}
	items := map[string]netStats{}
	next := map[string]netSample{}
	for _, line := range strings.Split(netPart, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var f []string
		if strings.Contains(line, "\t") {
			// Windows adapter names contain spaces, so the tab-separated
			// format keeps name/rx/tx unambiguous.
			f = strings.Split(line, "\t")
		} else {
			f = strings.Fields(line)
		}
		if len(f) < 3 {
			continue
		}
		name := strings.TrimSpace(f[0])
		rx, _ := strconv.ParseUint(f[1], 10, 64)
		tx, _ := strconv.ParseUint(f[2], 10, 64)
		rateRx, rateTx := uint64(0), uint64(0)
		if prev, ok := s.perfState.lastNetPerIface[name]; ok {
			if rx >= prev.rx {
				rateRx = uint64(math.Round(float64(rx-prev.rx) / performancePollSec))
			}
			if tx >= prev.tx {
				rateTx = uint64(math.Round(float64(tx-prev.tx) / performancePollSec))
			}
		}
		next[name] = netSample{rx: rx, tx: tx}
		items[name] = netStats{rateRx: rateRx, rateTx: rateTx, rxTotal: rx, txTotal: tx}
	}
	s.perfState.lastNetPerIface = next

	// Stable order: sort NIC names alphabetically for the detail list.
	names := make([]string, 0, len(items))
	for n := range items {
		names = append(names, n)
	}
	sort.Strings(names)
	result := make([]map[string]interface{}, 0, len(names))
	for _, name := range names {
		st := items[name]
		result = append(result, map[string]interface{}{
			"name": name, "rx": st.rateRx, "tx": st.rateTx, "rxTotal": st.rxTotal, "txTotal": st.txTotal,
		})
	}
	return result
}

func (s *MonitorSession) collectProcesses() {
	if s.isWindows {
		s.collectProcessesWindows()
		return
	}
	if s.isDarwin {
		// macOS has no /proc or Linux ps flags; keep the capability boundary and
		// report an empty full-process frame with valid timing.
		started := time.Now()
		timing := makeMonitorTiming(s.procSeq.Add(1), started)
		finalizeMonitorTiming(&timing, started, 0, monitorTimingStatusOK, nil)
		s.reportTiming("processes", timing)
		s.emitMonitorFrame(map[string]interface{}{
			"type":      "processes",
			"processes": []map[string]interface{}{},
			"timing":    timing,
		})
		return
	}
	s.collectProcessesPosix()
}

// runTopProcessCollection is the Top collector entry point. It emits a
// dedicated topProcesses payload (never embedded in performance) with timing;
// a failed attempt emits a timing-only frame so the UI keeps the previous rows.
func (s *MonitorSession) runTopProcessCollection() {
	started := time.Now()
	timing := makeMonitorTiming(s.topSeq.Add(1), started)
	rows, err := s.collectTopProcessesTimed(&timing)
	if err != nil {
		log.Writef("monitor %s top processes poll failed: %v", s.ID(), err)
		finalizeMonitorTiming(&timing, started, 0, monitorTimingStatusError, err)
		s.reportTiming("topProcesses", timing)
		s.emitMonitorFrame(map[string]interface{}{"type": "topProcesses", "timing": timing})
		return
	}
	finalizeMonitorTiming(&timing, started, len(rows), monitorTimingStatusOK, nil)
	s.reportTiming("topProcesses", timing)
	s.emitMonitorFrame(map[string]interface{}{
		"type":         "topProcesses",
		"topProcesses": rows,
		"timing":       timing,
	})
}

// collectTopProcessesTimed collects the lightweight CPU/memory Top union used
// by the overview sidebar. It never fetches full args for every process.
func (s *MonitorSession) collectTopProcessesTimed(timing *MonitorTiming) ([]map[string]interface{}, error) {
	if s.isWindows {
		return s.collectTopProcessesWindowsTimed(timing)
	}
	if s.isDarwin {
		return []map[string]interface{}{}, nil
	}
	return s.collectTopProcessesPosixTimed(timing)
}

func (s *MonitorSession) GetProcessDetail(pid int) (map[string]interface{}, error) {
	if s.isWindows {
		return s.getProcessDetailWindows(pid)
	}
	return s.GetProcessDetailPosix(pid)
}

func (s *MonitorSession) KillProcess(pid int, signal string) error {
	if s.isWindows {
		return s.killProcessWindows(pid, signal)
	}
	return s.KillProcessPosix(pid, signal)
}

func (s *MonitorSession) GetPorts() ([]PortInfo, error) {
	if s.isWindows {
		return s.getPortsWindows()
	}
	return s.GetPortsPosix()
}

func (s *MonitorSession) GetDisks() ([]DiskInfo, error) {
	if s.isWindows {
		return s.getDisksWindows()
	}
	if s.isDarwin {
		return s.collectDarwinDisks()
	}
	return s.GetDisksPosix()
}

func (s *MonitorSession) GetNetworkCards() ([]NetCardInfo, error) {
	if s.isWindows {
		return s.getNetworkCardsWindows()
	}
	if s.isDarwin {
		return s.getNetworkCardsDarwin()
	}
	return s.GetNetworkCardsPosix()
}

// extractSectionRawLines returns the non-empty body lines of a "---NAME---"
// marker section from a probe output. It is shared by the performance
// assembler and the disk I/O / Windows parsers.
func extractSectionRawLines(out, section string) []string {
	target := "---" + section + "---"
	collecting := false
	var lines []string
	for _, line := range strings.Split(out, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "---") && strings.HasSuffix(trimmed, "---") {
			collecting = trimmed == target
			continue
		}
		if collecting && trimmed != "" {
			lines = append(lines, trimmed)
		}
	}
	return lines
}

// splitMonitorSections splits marker-delimited collector output into a map
// keyed by marker name ("---PS---" -> "PS"). Lines before the first marker are
// ignored. It preserves raw line content (only trailing CR/LF are trimmed when
// consumers parse fields).
func splitMonitorSections(out string) map[string]string {
	sections := map[string]string{}
	cur := ""
	var b strings.Builder
	flush := func() {
		if cur != "" {
			sections[cur] = b.String()
			b.Reset()
		}
	}
	for _, line := range strings.Split(out, "\n") {
		trimmed := strings.TrimSpace(line)
		if len(trimmed) > 6 && strings.HasPrefix(trimmed, "---") && strings.HasSuffix(trimmed, "---") {
			flush()
			cur = strings.Trim(trimmed, "-")
			continue
		}
		if cur == "" {
			continue
		}
		b.WriteString(line)
		b.WriteString("\n")
	}
	flush()
	return sections
}

// filterCollectorProcesses removes the collector's own shell and every
// descendant of that shell (ps/awk/tail/subshells). Filtering is strictly by
// PID ancestry: same-named user processes (including the user's own bash/ps)
// are retained.
func filterCollectorProcesses(rows []map[string]interface{}, shellPID int) []map[string]interface{} {
	if shellPID <= 0 || len(rows) == 0 {
		return rows
	}
	ppidByPID := make(map[int]int, len(rows))
	for _, row := range rows {
		ppidByPID[processRowInt(row, "pid")] = processRowInt(row, "ppid")
	}
	out := make([]map[string]interface{}, 0, len(rows))
	for _, row := range rows {
		pid := processRowInt(row, "pid")
		exclude := false
		p := pid
		for depth := 0; p != 0 && depth < 128; depth++ {
			if p == shellPID {
				exclude = true
				break
			}
			next, ok := ppidByPID[p]
			if !ok || next == p {
				break
			}
			p = next
		}
		if !exclude {
			out = append(out, row)
		}
	}
	return out
}

// computeCurrentCPU computes per-PID CPU percentages from two /proc/<pid>/stat
// samples. The delta is divided by CLK_TCK and the sample interval, so a
// multi-threaded process may report >100%. A disappeared PID is dropped from
// the next baseline, while PID reuse (different starttime) and counter
// regression reset only that PID. baselineFallback chooses the value reported
// while a new baseline is established. Missing /proc samples always fall back
// to the ps pcpu value.
func computeCurrentCPU(rows []map[string]interface{}, cur, prev map[int]procCPUSample, prevAt, now time.Time, clkTck float64, baselineFallback bool) (map[int]float64, map[int]procCPUSample) {
	pcts := make(map[int]float64, len(rows))
	next := make(map[int]procCPUSample, len(rows))
	if clkTck <= 0 {
		clkTck = 100
	}
	dt := 0.0
	if !prevAt.IsZero() && !now.IsZero() {
		dt = now.Sub(prevAt).Seconds()
	}
	for _, row := range rows {
		pid := processRowInt(row, "pid")
		fallback := processRowFloat(row, "cpu")
		sample, ok := cur[pid]
		if !ok {
			pcts[pid] = fallback
			continue
		}
		next[pid] = sample
		pct := 0.0
		if baselineFallback {
			pct = fallback
		}
		if dt > 0 && prev != nil {
			if old, had := prev[pid]; had && old.startTime == sample.startTime && sample.ticks >= old.ticks {
				pct = float64(sample.ticks-old.ticks) / (clkTck * dt) * 100
			}
		}
		pcts[pid] = pct
	}
	return pcts, next
}

// sortProcessRowsByCPU orders process rows the way the remote `ps --sort=-pcpu`
// used to: CPU descending, then PID ascending.
func sortProcessRowsByCPU(rows []map[string]interface{}) {
	sort.SliceStable(rows, func(i, j int) bool {
		ci, cj := processRowFloat(rows[i], "cpu"), processRowFloat(rows[j], "cpu")
		if ci != cj {
			return ci > cj
		}
		return processRowInt(rows[i], "pid") < processRowInt(rows[j], "pid")
	})
}

// computeDiskIOPayload turns two cumulative block-device samples into the
// iostat-style rates used by the disk detail panel. The returned baseline is
// always the current sample: the first frame and any counter-regression frame
// only establish a new baseline (zero rates, no fake await/util). in_flight is
// a gauge and is never part of the regression check.
func computeDiskIOPayload(target *DiskIOTarget, prev *diskIOStat, prevAt time.Time, cur *diskIOStat, now time.Time) (DiskIOPayload, *diskIOStat, time.Time) {
	payload := DiskIOPayload{}
	if target != nil {
		payload.MountPoint = target.MountPoint
		payload.Source = target.Source
		payload.FSType = target.FSType
		payload.Device = target.Device
	}
	if target == nil || !target.Supported || cur == nil {
		payload.Supported = false
		return payload, nil, time.Time{}
	}
	payload.Supported = true
	payload.InFlight = cur.inFlight
	payload.ReadBytesTotal = cur.readSectors * 512
	payload.WriteBytesTotal = cur.writeSectors * 512
	if prev == nil || prevAt.IsZero() {
		return payload, cur, now
	}
	if diskCounterRegressed(prev, cur) {
		// Device reset/remount: drop this delta frame and re-baseline.
		return payload, cur, now
	}
	dt := now.Sub(prevAt).Seconds()
	if dt <= 0 {
		return payload, cur, now
	}
	dReadIOs := cur.readIOs - prev.readIOs
	dReadSectors := cur.readSectors - prev.readSectors
	dReadTicks := cur.readTicks - prev.readTicks
	dWriteIOs := cur.writeIOs - prev.writeIOs
	dWriteSectors := cur.writeSectors - prev.writeSectors
	dWriteTicks := cur.writeTicks - prev.writeTicks
	dIoTicks := cur.ioTicks - prev.ioTicks
	dTimeInQueue := cur.timeInQueue - prev.timeInQueue

	payload.ReadOpsPerSec = roundFloat(float64(dReadIOs)/dt, 2)
	payload.WriteOpsPerSec = roundFloat(float64(dWriteIOs)/dt, 2)
	payload.ReadBytesPerSec = roundFloat(float64(dReadSectors)*512/dt, 2)
	payload.WriteBytesPerSec = roundFloat(float64(dWriteSectors)*512/dt, 2)
	if dReadIOs > 0 {
		v := roundFloat(float64(dReadTicks)/float64(dReadIOs), 2)
		payload.ReadAwaitMs = &v
	}
	if dWriteIOs > 0 {
		v := roundFloat(float64(dWriteTicks)/float64(dWriteIOs), 2)
		payload.WriteAwaitMs = &v
	}
	totalIOs := dReadIOs + dWriteIOs
	if totalIOs > 0 {
		v := roundFloat(float64(dReadTicks+dWriteTicks)/float64(totalIOs), 2)
		payload.AwaitMs = &v
	}
	payload.AquSz = roundFloat(float64(dTimeInQueue)/(1000*dt), 2)
	payload.UtilPct = roundFloat(clampPct(float64(dIoTicks)/(1000*dt)*100), 1)
	payload.SampleSec = roundFloat(dt, 2)
	return payload, cur, now
}

// diskCounterRegressed reports whether any monotonic block-device counter
// moved backwards between two samples. in_flight is a gauge and excluded.
func diskCounterRegressed(prev, cur *diskIOStat) bool {
	if cur.readIOs < prev.readIOs || cur.readMerges < prev.readMerges ||
		cur.readSectors < prev.readSectors || cur.readTicks < prev.readTicks ||
		cur.writeIOs < prev.writeIOs || cur.writeMerges < prev.writeMerges ||
		cur.writeSectors < prev.writeSectors || cur.writeTicks < prev.writeTicks ||
		cur.ioTicks < prev.ioTicks || cur.timeInQueue < prev.timeInQueue {
		return true
	}
	return false
}

func roundFloat(v float64, prec int) float64 {
	p := math.Pow(10, float64(prec))
	return math.Round(v*p) / p
}

// uintDelta returns cur-prev when counters moved forward; false on wrap/reset.
func uintDelta(cur, prev uint64) (uint64, bool) {
	if cur < prev {
		return 0, false
	}
	return cur - prev, true
}

func clampPct(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func formatBytes(bytes uint64) string {
	if bytes == 0 {
		return "0 B"
	}
	const k = 1024
	sizes := []string{"B", "KB", "MB", "GB", "TB"}
	i := 0
	f := float64(bytes)
	for f >= k && i < len(sizes)-1 {
		f /= k
		i++
	}
	return fmt.Sprintf("%.1f %s", f, sizes[i])
}

func (s *MonitorSession) Write(data []byte) error {
	return nil
}

func (s *MonitorSession) Disconnect() error {
	s.quitOnce.Do(func() {
		close(s.quit)
	})
	if s.ticker != nil {
		s.ticker.Stop()
	}
	s.mu.Lock()
	s.diskIOTarget = nil
	s.processDialogActive = false
	s.mu.Unlock()
	if s.client != nil {
		s.client.Close()
	}
	s.setStatus(StatusDisconnected)
	return nil
}

func (s *MonitorSession) Resize(cols, rows int) error {
	return nil
}

func (s *MonitorSession) IsConnected() bool {
	return s.Status() == StatusConnected
}

// --- Services / PCI devices / hardware health (systemctl, lspci, ipmitool, lm-sensors) ---

type ServiceInfo struct {
	Name        string `json:"name"`
	Load        string `json:"load"`
	Active      string `json:"active"`
	Sub         string `json:"sub"`
	Description string `json:"description"`
	Enabled     string `json:"enabled"`
}

// DeviceInfo is one row of the hardware devices tab. lshw is the primary
// source (PCI + USB + NVMe disks); lspci is the fallback (PCI only). Category
// is a display grouping key ("processor", "memory", "storage", "network",
// "display", "bus", "other") localized in the frontend.
type DeviceInfo struct {
	Category string `json:"category"`
	ID       string `json:"id"`
	Class    string `json:"class"`
	Vendor   string `json:"vendor"`
	Product  string `json:"product"`
	Driver   string `json:"driver"`
	Serial   string `json:"serial"`
	Capacity string `json:"capacity"`
	Rev      string `json:"rev"`
}

type SensorInfo struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Unit   string `json:"unit"`
	Status string `json:"status"`
	Source string `json:"source"`
}

type FruInfo struct {
	Product      string `json:"product"`
	Manufacturer string `json:"manufacturer"`
	Serial       string `json:"serial"`
	PartNumber   string `json:"partNumber"`
}

// HardwareSensors is the readings half: IPMI sensor list.
type HardwareSensors struct {
	Sensors []SensorInfo `json:"sensors"`
	HasIpmi bool         `json:"hasIpmi"`
}

// LanField is one ordered key/value row of `ipmitool lan print` output.
type LanField struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

var serviceActionWhitelist = map[string]bool{
	"start": true, "stop": true, "restart": true, "enable": true, "disable": true,
}

func validServiceAction(action string) bool {
	return serviceActionWhitelist[action]
}

// validUnitName rejects anything but the characters a systemd unit name may
// contain, so a hostile name cannot escape the shell command.
var unitNameRe = regexp.MustCompile(`^[A-Za-z0-9@._\-]+$`)

func validUnitName(name string) bool {
	return unitNameRe.MatchString(name)
}

func (s *MonitorSession) GetServiceLogs(name string, lines int) (string, error) {
	if s.isWindows {
		return "", nil
	}
	return s.GetServiceLogsPosix(name, lines)
}

func (s *MonitorSession) GetServices() ([]ServiceInfo, error) {
	if s.isWindows {
		return s.getServicesWindows()
	}
	return s.GetServicesPosix()
}

func (s *MonitorSession) GetServiceDetail(name string) (map[string]string, error) {
	if s.isWindows {
		return s.getServiceDetailWindows(name)
	}
	return s.GetServiceDetailPosix(name)
}

func (s *MonitorSession) ServiceAction(name, action string) error {
	if s.isWindows {
		return s.serviceActionWindows(name, action)
	}
	return s.ServiceActionPosix(name, action)
}

func (s *MonitorSession) GetDevices() ([]DeviceInfo, error) {
	if s.isWindows {
		return s.getDevicesWindows()
	}
	return s.GetDevicesPosix()
}

func (s *MonitorSession) GetHardwareFru() (*FruInfo, error) {
	if s.isWindows {
		return s.getHardwareFruWindows()
	}
	return s.GetHardwareFruPosix()
}

func (s *MonitorSession) GetHardwareLan() ([]LanField, error) {
	if s.isWindows {
		return s.getHardwareLanWindows()
	}
	return s.GetHardwareLanPosix()
}

func (s *MonitorSession) GetHardwareSensors() (*HardwareSensors, error) {
	if s.isWindows {
		return &HardwareSensors{Sensors: []SensorInfo{}, HasIpmi: false}, nil
	}
	return s.GetHardwareSensorsPosix()
}
