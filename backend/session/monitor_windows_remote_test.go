package session

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"unicode/utf16"

	"golang.org/x/crypto/ssh"
)

func TestWindowsServiceStateMapping(t *testing.T) {
	cases := []struct {
		state string
		want  string
	}{
		{"Running", "active"},
		{"Stopped", "inactive"},
		{"Paused", "paused"},
	}
	for _, tc := range cases {
		if got := windowsServiceActive(tc.state); got != tc.want {
			t.Errorf("windowsServiceActive(%q) = %q, want %q", tc.state, got, tc.want)
		}
	}
	modeCases := []struct {
		mode string
		want string
	}{
		{"Auto", "enabled"},
		{"Disabled", "disabled"},
		{"Manual", "manual"},
	}
	for _, tc := range modeCases {
		if got := windowsServiceEnabled(tc.mode); got != tc.want {
			t.Errorf("windowsServiceEnabled(%q) = %q, want %q", tc.mode, got, tc.want)
		}
	}
}

func TestWindowsDeviceCategory(t *testing.T) {
	cases := map[string]string{
		"net":        "network",
		"Bluetooth":  "network",
		"DiskDrive":  "storage",
		"volume":     "storage",
		"Display":    "display",
		"Processor":  "processor",
		"USB":        "bus",
		"UnknownCls": "other",
	}
	for class, want := range cases {
		if got := windowsDeviceCategory(class); got != want {
			t.Errorf("windowsDeviceCategory(%q) = %q, want %q", class, got, want)
		}
	}
}

func TestIsIPv6AddrPort(t *testing.T) {
	if !isIPv6AddrPort("[::]:22") {
		t.Error("[::]:22 should be detected as IPv6")
	}
	if isIPv6AddrPort("0.0.0.0:22") {
		t.Error("0.0.0.0:22 should not be detected as IPv6")
	}
}

func TestEncodePSCommandUTF16(t *testing.T) {
	script := "Write-Output '你好'"
	encoded := encodePSCommand(script)
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(raw)%2 != 0 {
		t.Fatalf("UTF-16 byte length must be even, got %d", len(raw))
	}
	u := make([]uint16, len(raw)/2)
	for i := range u {
		u[i] = uint16(raw[i*2]) | uint16(raw[i*2+1])<<8
	}
	decoded := string(utf16.Decode(u))
	if !strings.HasPrefix(decoded, psPreamble) || !strings.HasSuffix(decoded, script) {
		t.Errorf("decoded script mismatch: %q", decoded)
	}
}

func TestBuildWindowsPerformanceScript(t *testing.T) {
	all := buildWindowsPerformanceScript(true, true, true, true, true, true)
	for _, marker := range []string{"---S:CPU---", "---CORE---", "---S:MEM---", "---S:DISK---", "---S:NET---", "---NETCARDS---"} {
		if !strings.Contains(all, marker) {
			t.Errorf("full script missing %s", marker)
		}
	}
	// No backticks: PowerShell escape character would be mangled inside Go raw strings.
	if strings.ContainsRune(all, '`') {
		t.Error("script must not contain backticks")
	}
	// The net card lines are tab-delimited so adapter names with spaces survive.
	if !strings.Contains(all, "[string][char]9") {
		t.Error("NETCARDS should be tab-delimited")
	}

	summaryOnly := buildWindowsPerformanceScript(true, false, false, false, false, false)
	if strings.Contains(summaryOnly, "---S:MEM---") || strings.Contains(summaryOnly, "---CORE---") {
		t.Error("disabled sections should not be emitted")
	}
}

func TestNormalizeWindowsPSResult(t *testing.T) {
	t.Run("strips UTF-8 BOM", func(t *testing.T) {
		out, err := normalizeWindowsPSResult([]byte{0xEF, 0xBB, 0xBF, 'o', 's', '=', 'x'}, nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if string(out) != "os=x" {
			t.Fatalf("out = %q, want os=x", out)
		}
	})

	t.Run("keeps output when exit status is missing", func(t *testing.T) {
		out, err := normalizeWindowsPSResult([]byte("os=x\r\n"), &ssh.ExitMissingError{})
		if err != nil {
			t.Fatalf("ExitMissingError with output should be ignored: %v", err)
		}
		if string(out) != "os=x\r\n" {
			t.Fatalf("out = %q", out)
		}
	})

	t.Run("keeps error when exit status is missing without output", func(t *testing.T) {
		if _, err := normalizeWindowsPSResult(nil, &ssh.ExitMissingError{}); err == nil {
			t.Fatal("empty output with ExitMissingError should still fail")
		}
	})

	t.Run("propagates other errors even with output", func(t *testing.T) {
		sentinel := errors.New("boom")
		if _, err := normalizeWindowsPSResult([]byte("partial"), sentinel); !errors.Is(err, sentinel) {
			t.Fatalf("err = %v, want boom", err)
		}
	})
}

func TestPSPreambleGuardsConsoleEncoding(t *testing.T) {
	if !strings.Contains(psPreamble, "try { [Console]::OutputEncoding") || !strings.Contains(psPreamble, "} catch {}") {
		t.Fatalf("OutputEncoding assignment must be guarded for non-interactive channels: %q", psPreamble)
	}
}

func TestWindowsLogicalDiskName(t *testing.T) {
	cases := []struct {
		mount string
		want  string
		ok    bool
	}{
		{`C:\`, "C:", true},
		{"C:", "C:", true},
		{"d:/", "D:", true},
		{`C:\sub`, "", false},
		{`\server\share`, "", false},
		{"", "", false},
	}
	for _, c := range cases {
		got, ok := windowsLogicalDiskName(c.mount)
		if got != c.want || ok != c.ok {
			t.Errorf("windowsLogicalDiskName(%q) = (%q,%v), want (%q,%v)", c.mount, got, ok, c.want, c.ok)
		}
	}
}

func TestBuildWindowsPerformanceScriptWithDiskIO(t *testing.T) {
	withDisk := buildWindowsPerformanceScriptWithDiskIO(true, false, false, false, false, false, "C:")
	for _, marker := range []string{"---S:CPU---", "---DISKIO---", "Name='C:'"} {
		if !strings.Contains(withDisk, marker) {
			t.Errorf("script with disk target missing %q", marker)
		}
	}
	if strings.ContainsRune(withDisk, '`') {
		t.Error("script must not contain backticks")
	}
	without := buildWindowsPerformanceScript(true, false, false, false, false, false)
	if strings.Contains(without, "---DISKIO---") {
		t.Error("no disk target must keep the existing performance script unchanged")
	}
}

func TestParseWindowsDiskIOPayload(t *testing.T) {
	target := &DiskIOTarget{MountPoint: `C:\`, Source: "C:", Device: "C:", Supported: true}
	out := "\n---DISKIO---\n" +
		"supported=1\nreadBytesPerSec=1024.5\nwriteBytesPerSec=512\n" +
		"readOpsPerSec=10\nwriteOpsPerSec=5\nreadAwaitMs=2.5\nwriteAwaitMs=\n" +
		"awaitMs=\naquSz=1.25\nutilPct=42.4\ninFlight=2\nreadBytesTotal=0\n" +
		"writeBytesTotal=0\nsampleSec=3\n"
	got := parseWindowsDiskIOPayload(target, out)
	if !got.Supported || got.Device != "C:" || got.MountPoint != `C:\` {
		t.Errorf("supported payload identity mismatch: %#v", got)
	}
	if got.ReadBytesPerSec != 1024.5 || got.WriteBytesPerSec != 512 ||
		got.ReadOpsPerSec != 10 || got.WriteOpsPerSec != 5 ||
		got.AquSz != 1.25 || got.UtilPct != 42.4 || got.InFlight != 2 || got.SampleSec != 3 {
		t.Errorf("payload fields mismatch: %#v", got)
	}
	if got.ReadAwaitMs == nil || *got.ReadAwaitMs != 2.5 {
		t.Errorf("readAwaitMs should parse: %#v", got.ReadAwaitMs)
	}
	if got.WriteAwaitMs != nil || got.AwaitMs != nil {
		t.Errorf("blank awaits must stay nil: %#v", got)
	}
	// Unsupported target or missing marker reports supported=false.
	if got := parseWindowsDiskIOPayload(&DiskIOTarget{MountPoint: `\srv\share`, Supported: false}, out); got.Supported {
		t.Error("unsupported target should stay unsupported")
	}
	if got := parseWindowsDiskIOPayload(target, "---S:CPU---\nx=1\n"); got.Supported {
		t.Error("missing DISKIO section should be unsupported")
	}
}

func TestBuildWindowsTopProcessesScript(t *testing.T) {
	script := buildWindowsTopProcessesScript(8)
	for _, want := range []string{"Win32_PerfFormattedData_PerfProc_Process", "Select-Object -First 8", "Win32_Process", "CommandLine"} {
		if !strings.Contains(script, want) {
			t.Errorf("top script missing %q", want)
		}
	}
	if strings.ContainsRune(script, '`') {
		t.Error("top script must not contain backticks")
	}
}

func TestParseWindowsTopProcessOutput(t *testing.T) {
	out := "123\t-\tR\t12.34\t5.67\tnginx\tnginx -g daemon off\r\n" +
		"456\t-\tR\t0.5\t20.0\tjava\t\r\n" +
		"bad line\n"
	rows := parseWindowsTopProcessOutput(out)
	if len(rows) != 2 {
		t.Fatalf("want 2 rows, got %d: %#v", len(rows), rows)
	}
	if rows[0]["pid"] != 123 || rows[0]["cmd"] != "nginx -g daemon off" || rows[0]["name"] != "nginx" {
		t.Errorf("row 0 mismatch: %#v", rows[0])
	}
	if rows[0]["cpu"] != 12.3 || rows[0]["mem"] != 5.7 {
		t.Errorf("row 0 cpu/mem mismatch: %#v", rows[0])
	}
	if rows[1]["cmd"] != "java" {
		t.Errorf("empty cmd should fall back to name: %#v", rows[1])
	}
}
