package session

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

// --- systemctl list-units parsing ---

func TestParseSystemctlUnits(t *testing.T) {
	out := `nginx.service                       loaded    active     running     A high performance web server and a reverse proxy
ssh.service                         loaded    active     running     OpenBSD Secure Shell server
systemd-fsck@dev-sda1.service       loaded    active     exited      File System Check on /dev/sda1
docker.service                      loaded    failed     failed      Docker Application Container Engine
unattended-upgrades.service         loaded    inactive   dead        Unattended Upgrades Shutdown
`
	got := parseSystemctlUnits(out)
	want := []ServiceInfo{
		{Name: "nginx.service", Load: "loaded", Active: "active", Sub: "running", Description: "A high performance web server and a reverse proxy"},
		{Name: "ssh.service", Load: "loaded", Active: "active", Sub: "running", Description: "OpenBSD Secure Shell server"},
		{Name: "systemd-fsck@dev-sda1.service", Load: "loaded", Active: "active", Sub: "exited", Description: "File System Check on /dev/sda1"},
		{Name: "docker.service", Load: "loaded", Active: "failed", Sub: "failed", Description: "Docker Application Container Engine"},
		{Name: "unattended-upgrades.service", Load: "loaded", Active: "inactive", Sub: "dead", Description: "Unattended Upgrades Shutdown"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseSystemctlUnits mismatch\n got: %#v\nwant: %#v", got, want)
	}
}

func TestParseSystemctlUnitsShortLine(t *testing.T) {
	// A unit whose description is missing must not panic or drop fields.
	out := "foo.service    loaded    active     running\n"
	got := parseSystemctlUnits(out)
	if len(got) != 1 {
		t.Fatalf("want 1 service, got %d", len(got))
	}
	if got[0].Description != "" {
		t.Errorf("want empty description, got %q", got[0].Description)
	}
	if got[0].Name != "foo.service" || got[0].Active != "active" {
		t.Errorf("unexpected service: %#v", got[0])
	}
}

// --- systemctl list-unit-files parsing ---

func TestParseSystemctlUnitFiles(t *testing.T) {
	// Newer systemd prints a VENDOR-PRESET column; older prints only two.
	out := `nginx.service                        enabled      enabled
ssh.service                          enabled      enabled
cups.service                         disabled     disabled
systemd-fsck@dev-sda1.service        static       -
docker.service                       enabled      enabled
`
	got := parseSystemctlUnitFiles(out)
	want := map[string]string{
		"nginx.service":                 "enabled",
		"ssh.service":                   "enabled",
		"cups.service":                  "disabled",
		"docker.service":                "enabled",
		"systemd-fsck@dev-sda1.service": "static",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseSystemctlUnitFiles mismatch\n got: %#v\nwant: %#v", got, want)
	}
}

// --- lspci -mm parsing ---

func TestParseLspciMm(t *testing.T) {
	out := `00:00.0 "Host bridge" "Intel Corporation" "82G33/G31/P35/P31 Express DRAM Controller" -r0a "Dell" "OptiPlex 755"
00:1f.2 "SATA controller" "Intel Corporation" "82801IR/IO/IH (ICH9R/DO/DH) 6 port SATA Controller [AHCI mode]" -r02 "Dell" "OptiPlex 755"
01:00.0 "VGA compatible controller" "NVIDIA Corporation" "GK107 [GeForce GT 640]"
`
	got := parseLspciMm(out)
	if len(got) != 3 {
		t.Fatalf("want 3 devices, got %d", len(got))
	}
	d := got[0]
	if d.ID != "00:00.0" || d.Class != "Host bridge" || d.Vendor != "Intel Corporation" ||
		d.Product != "82G33/G31/P35/P31 Express DRAM Controller" || d.Rev != "0a" {
		t.Errorf("device 0 mismatch: %#v", d)
	}
	if got[2].Rev != "" || got[2].Vendor != "NVIDIA Corporation" {
		t.Errorf("device 2 mismatch: %#v", got[2])
	}
}

func TestParseLspciTextFallback(t *testing.T) {
	out := `00:00.0 Host bridge: Intel Corporation 82G33/G31/P35/P31 Express DRAM Controller (rev 0a)
01:00.0 VGA compatible controller: NVIDIA Corporation GK107 [GeForce GT 640] (rev a1)
`
	got := parseLspciText(out)
	if len(got) != 2 {
		t.Fatalf("want 2 devices, got %d", len(got))
	}
	// The text format has no vendor/device boundary, so the vendor keeps only
	// its first word and everything else lands in Product.
	d := got[0]
	if d.ID != "00:00.0" || d.Class != "Host bridge" || d.Vendor != "Intel" ||
		d.Product != "Corporation 82G33/G31/P35/P31 Express DRAM Controller" || d.Rev != "0a" {
		t.Errorf("device 0 mismatch: %#v", d)
	}
	if got[1].Product != "Corporation GK107 [GeForce GT 640]" {
		t.Errorf("device 1 mismatch: %#v", got[1])
	}
}

// --- ipmitool sensor list parsing ---

func TestParseIpmitoolSensors(t *testing.T) {
	out := `CPU Temp        | 34.000     | degrees C  | ok    | na        | 3.000     | 0.000     | 0.000     | 85.000    | 90.000
SYS FAN1        | 2400.000   | RPM        | cr    | na        | 100.000   | 200.000   | 300.000   | na        | na
+12V            | 12.100     | Volts      | ok    | na        | 0.000     | 0.000     | 0.000     | 11.000    | 13.000
PS Status       | 0x0        | discrete   | 0x0100| na        | na        | na        | na        | na        | na
`
	got := parseIpmitoolSensors(out)
	if len(got) != 4 {
		t.Fatalf("want 4 sensors, got %d", len(got))
	}
	if got[0].Name != "CPU Temp" || got[0].Value != "34.000" || got[0].Unit != "degrees C" || got[0].Status != "ok" {
		t.Errorf("sensor 0 mismatch: %#v", got[0])
	}
	if got[1].Status != "cr" {
		t.Errorf("sensor 1 status mismatch: %#v", got[1])
	}
	if got[3].Status != "0x0100" {
		t.Errorf("discrete status mismatch: %#v", got[3])
	}
}

// --- ipmitool fru print parsing ---

func TestParseIpmiFru(t *testing.T) {
	out := `FRU Device Description : Builtin FRU Device (ID 0)
 Board Product         : PowerEdge R740
 Board Manufacturer    : Dell Inc.
 Board Serial          : BOARD123
 Board Part Number     : 0PART
 Product Manufacturer  : Dell Inc.
 Product Name          : PowerEdge R740
 Product Serial        : SER456
 Product Part Number   : 0PN789
`
	got := parseIpmiFru(out)
	if got == nil {
		t.Fatal("want non-nil FruInfo")
	}
	if got.Product != "PowerEdge R740" || got.Manufacturer != "Dell Inc." ||
		got.Serial != "SER456" || got.PartNumber != "0PN789" {
		t.Errorf("FruInfo mismatch: %#v", got)
	}
}

func TestParseIpmiFruEmpty(t *testing.T) {
	if got := parseIpmiFru(""); got != nil {
		t.Errorf("want nil for empty output, got %#v", got)
	}
	if got := parseIpmiFru("not fru output at all"); got != nil {
		t.Errorf("want nil for non-FRU output, got %#v", got)
	}
}

// --- device category classification ---

func TestDeviceCategory(t *testing.T) {
	cases := map[string]string{
		// lshw classes
		"processor":     "processor",
		"memory":        "memory",
		"disk":          "storage",
		"storage":       "storage",
		"volume":        "storage",
		"tape":          "storage",
		"network":       "network",
		"communication": "network",
		"display":       "display",
		"multimedia":    "display",
		"bus":           "bus",
		"bridge":        "bus",
		"input":         "other",
		"generic":       "other",
		// lspci class texts (fallback path)
		"Host bridge":                    "bus",
		"USB controller":                 "bus",
		"VGA compatible controller":      "display",
		"Audio device":                   "display",
		"Ethernet controller":            "network",
		"Network controller":             "network",
		"SATA controller":                "storage",
		"Non-Volatile memory controller": "storage",
		"RAM memory":                     "memory",
		"ISA bridge":                     "bus",
		"Signal processing controller":   "other",
	}
	for in, want := range cases {
		if got := deviceCategory(in); got != want {
			t.Errorf("deviceCategory(%q) = %q, want %q", in, got, want)
		}
	}
}

// --- lshw -json parsing ---

const lshwSample = `{
  "id": "machine", "class": "system", "description": "Computer",
  "children": [
    {
      "id": "core", "class": "bus", "description": "Motherboard",
      "children": [
        {
          "id": "usb", "class": "bus", "description": "USB controller",
          "businfo": "pci@0000:00:14.0", "vendor": "Intel Corp.",
          "product": "8000 Series USB Controller", "version": "00",
          "configuration": {"driver": "xhci_hcd", "latency": "0"},
          "children": [
            {
              "id": "usbhost", "class": "bus", "description": "USB mass storage",
              "businfo": "usb@1:3", "vendor": "SanDisk",
              "product": "Ultra USB 3.0", "serial": "ABC123"
            }
          ]
        },
        {
          "id": "nvme", "class": "storage", "description": "Non-Volatile memory controller",
          "businfo": "pci@0000:01:00.0", "vendor": "Samsung",
          "product": "NVMe Controller", "configuration": {"driver": "nvme"},
          "children": [
            {
              "id": "namespace", "class": "disk", "description": "NVMe disk",
              "businfo": "nvme@0:1", "logicalname": ["nvme0n1"],
              "product": "Samsung SSD 970 EVO", "serial": "S123456",
              "version": "1B2QEXM7", "size": 512110190592
            }
          ]
        },
        {
          "id": "pci", "class": "bridge", "description": "PCI bridge",
          "businfo": "pci@0000:00:1c.0", "vendor": "Intel Corp.",
          "product": "6th Gen PCI Express Root Port", "configuration": {"driver": "pcieport"}
        },
        {
          "id": "sda", "class": "disk", "description": "SATA disk",
          "businfo": "scsi@0:0.0.0", "logicalname": ["/dev/sda"],
          "product": "SATA SSD", "size": 250059350016
        }
      ]
    }
  ]
}`

func TestParseLshwDevices(t *testing.T) {
	got := parseLshwDevices(lshwSample)
	// Every tree node becomes a row, in tree order; no filtering by bus type.
	if len(got) != 8 {
		t.Fatalf("want 8 devices, got %d: %#v", len(got), got)
	}
	d := got[2] // USB controller
	if d.ID != "pci@0000:00:14.0" || d.Vendor != "Intel Corp." ||
		d.Product != "8000 Series USB Controller" || d.Driver != "xhci_hcd" || d.Rev != "00" {
		t.Errorf("usb controller mismatch: %#v", d)
	}
	if got[3].ID != "usb@1:3" || got[3].Vendor != "SanDisk" || got[3].Serial != "ABC123" {
		t.Errorf("usb device mismatch: %#v", got[3])
	}
	if got[4].ID != "pci@0000:01:00.0" || got[4].Driver != "nvme" {
		t.Errorf("nvme controller mismatch: %#v", got[4])
	}
	nvmeDisk := got[5]
	if nvmeDisk.ID != "nvme0n1" || nvmeDisk.Serial != "S123456" ||
		nvmeDisk.Rev != "1B2QEXM7" || nvmeDisk.Capacity == "" {
		t.Errorf("nvme disk mismatch: %#v", nvmeDisk)
	}
	if got[6].ID != "pci@0000:00:1c.0" {
		t.Errorf("pci bridge mismatch: %#v", got[6])
	}
	if got[7].ID != "/dev/sda" || got[7].Capacity == "" {
		t.Errorf("sata disk mismatch: %#v", got[7])
	}
}

func TestParseLshwDevicesInvalid(t *testing.T) {
	if got := parseLshwDevices("lshw: not json"); len(got) != 0 {
		t.Errorf("want empty for non-JSON output, got %#v", got)
	}
	if got := parseLshwDevices(""); len(got) != 0 {
		t.Errorf("want empty for empty output, got %#v", got)
	}
}

// --- ipmitool lan print parsing ---

func TestParseIpmiLan(t *testing.T) {
	out := `Set in Progress         : Set Complete
Auth Type Support       :
Auth Type Enable        : Callback :
                        : MD2 :
                        : MD5 :
IP Address Source       : Static Address
IP Address              : 192.168.1.100
Subnet Mask             : 255.255.255.0
MAC Address             : 0c:c4:7a:11:22:33
SNMP Community String   : public
IP Header               : TTL=0x40 Flags=0x40 Precedence=0x00 TOS=0x10
Default Gateway IP      : 192.168.1.1
Default Gateway MAC     : 00:00:00:00:00:00
`
	got := parseIpmiLan(out)
	// Continuation lines (empty key) and empty values must be skipped.
	want := []LanField{
		{Key: "Set in Progress", Value: "Set Complete"},
		{Key: "Auth Type Enable", Value: "Callback :"},
		{Key: "IP Address Source", Value: "Static Address"},
		{Key: "IP Address", Value: "192.168.1.100"},
		{Key: "Subnet Mask", Value: "255.255.255.0"},
		{Key: "MAC Address", Value: "0c:c4:7a:11:22:33"},
		{Key: "SNMP Community String", Value: "public"},
		{Key: "IP Header", Value: "TTL=0x40 Flags=0x40 Precedence=0x00 TOS=0x10"},
		{Key: "Default Gateway IP", Value: "192.168.1.1"},
		{Key: "Default Gateway MAC", Value: "00:00:00:00:00:00"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseIpmiLan mismatch\n got: %#v\nwant: %#v", got, want)
	}
}

func TestParseIpmiLanEmpty(t *testing.T) {
	if got := parseIpmiLan(""); len(got) != 0 {
		t.Errorf("want empty for empty output, got %#v", got)
	}
}

func TestStandardLanFields(t *testing.T) {
	in := []LanField{
		{Key: "Set in Progress", Value: "Set Complete"},
		{Key: "IP Address Source", Value: "Static Address"},
		{Key: "IP Address", Value: "192.168.1.100"},
		{Key: "Subnet Mask", Value: "255.255.255.0"},
		{Key: "MAC Address", Value: "0c:c4:7a:11:22:33"},
		{Key: "SNMP Community String", Value: "public"},
		{Key: "Default Gateway IP", Value: "192.168.1.1"},
		{Key: "Default Gateway MAC", Value: "00:00:00:00:00:00"},
	}
	got := standardLanFields(in)
	// Only the standard network fields, in a fixed display order.
	want := []LanField{
		{Key: "IP Address", Value: "192.168.1.100"},
		{Key: "Subnet Mask", Value: "255.255.255.0"},
		{Key: "MAC Address", Value: "0c:c4:7a:11:22:33"},
		{Key: "Default Gateway IP", Value: "192.168.1.1"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("standardLanFields mismatch\n got: %#v\nwant: %#v", got, want)
	}
}

// --- systemctl show parsing ---

func TestParseSystemctlShow(t *testing.T) {
	out := `LoadState=loaded
ActiveState=active
SubState=running
UnitFileState=enabled
Description=OpenBSD Secure Shell server
ExecMainPID=1234
MemoryCurrent=15728640
`
	got := parseSystemctlShow(out)
	if got["LoadState"] != "loaded" || got["ActiveState"] != "active" ||
		got["Description"] != "OpenBSD Secure Shell server" || got["MemoryCurrent"] != "15728640" {
		t.Errorf("parseSystemctlShow mismatch: %#v", got)
	}
}

// --- service log line clamping ---

func TestClampLogLines(t *testing.T) {
	cases := []struct{ in, want int }{
		{0, defaultLogLines},
		{-5, defaultLogLines},
		{50, 50},
		{200, 200},
		{100000, maxLogLines},
	}
	for _, c := range cases {
		if got := clampLogLines(c.in); got != c.want {
			t.Errorf("clampLogLines(%d) = %d, want %d", c.in, got, c.want)
		}
	}
}

// --- service action / unit name validation ---

func TestValidateServiceAction(t *testing.T) {
	for _, a := range []string{"start", "stop", "restart", "enable", "disable"} {
		if !validServiceAction(a) {
			t.Errorf("action %q should be valid", a)
		}
	}
	for _, a := range []string{"", "reboot", "start;", "mask", "START"} {
		if validServiceAction(a) {
			t.Errorf("action %q should be invalid", a)
		}
	}
}

func TestValidUnitName(t *testing.T) {
	for _, n := range []string{"nginx.service", "systemd-fsck@dev-sda1.service", "user@1000.service", "php8.2-fpm.service"} {
		if !validUnitName(n) {
			t.Errorf("unit %q should be valid", n)
		}
	}
	for _, n := range []string{"", "nginx;reboot", "a b", "$(reboot)", "a/b", "nginx\n", "a`id`", ".ssh/authorized_keys"} {
		if validUnitName(n) {
			t.Errorf("unit %q should be invalid", n)
		}
	}
}

// --- df output parsing ---

func TestParseDfOutputWithTypeColumn(t *testing.T) {
	out := `Filesystem Type Size Used Avail Use% Mounted on
overlay overlay 200G 50G 150G 25% /
tmpfs tmpfs 64M 0 64M 0% /dev/shm
10.0.0.1:/export/nfs nfs4 1.0T 100G 900G 10% /mnt/nfs
`
	got := parseDfOutput(out)
	want := []dfEntry{
		{Spec: "overlay", FSType: "overlay", Total: "200G", Used: "50G", Usage: 25, Mount: "/"},
		{Spec: "tmpfs", FSType: "tmpfs", Total: "64M", Used: "0", Usage: 0, Mount: "/dev/shm"},
		{Spec: "10.0.0.1:/export/nfs", FSType: "nfs4", Total: "1.0T", Used: "100G", Usage: 10, Mount: "/mnt/nfs"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseDfOutput mismatch\n got: %#v\nwant: %#v", got, want)
	}
}

func TestParseDfOutputWithoutTypeColumn(t *testing.T) {
	// Busybox/old df without -T falls back to the six-column form.
	out := `Filesystem Size Used Avail Use% Mounted on
/dev/sda1 731.0M 93M 601M 13% /boot
`
	got := parseDfOutput(out)
	want := []dfEntry{
		{Spec: "/dev/sda1", Total: "731.0M", Used: "93M", Usage: 13, Mount: "/boot"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseDfOutput mismatch\n got: %#v\nwant: %#v", got, want)
	}
}

func TestParseDfOutputIgnoresShortLines(t *testing.T) {
	got := parseDfOutput("Filesystem Type Size\n\ngarbage\n")
	if len(got) != 0 {
		t.Errorf("want no rows, got %#v", got)
	}
}

func TestParseDfOutputLocalizedHeader(t *testing.T) {
	// On a Chinese-locale host df prints a localized header row; it must be
	// dropped instead of leaking into the disk list as a bogus entry.
	out := `文件系统 类型 容量 已用 可用 已用% 挂载点
/dev/sda2 ext4 40G 14G 26G 35% /
tmpfs tmpfs 16G 0 16G 0% /dev/shm
文件系统 容量 已用 可用 已用% 挂载点
`
	got := parseDfOutput(out)
	want := []dfEntry{
		{Spec: "/dev/sda2", FSType: "ext4", Total: "40G", Used: "14G", Usage: 35, Mount: "/"},
		{Spec: "tmpfs", FSType: "tmpfs", Total: "16G", Used: "0", Usage: 0, Mount: "/dev/shm"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseDfOutput mismatch\n got: %#v\nwant: %#v", got, want)
	}
}

// --- merging df-only filesystems into the lsblk list ---

func TestAppendDfOnlyDisks(t *testing.T) {
	disks := []DiskInfo{
		{Name: "sda", Type: "disk"},
		{Name: "  sda1", Type: "part", MountPoint: "/boot", Used: "93M", Total: "731.0M", Usage: 13},
	}
	rows := []dfEntry{
		{Spec: "/dev/sda1", FSType: "ext4", Total: "731.0M", Used: "93M", Usage: 13, Mount: "/boot"},
		{Spec: "overlay", FSType: "overlay", Total: "200G", Used: "50G", Usage: 25, Mount: "/"},
		{Spec: "tmpfs", FSType: "tmpfs", Total: "64M", Used: "0", Usage: 0, Mount: "/dev/shm"},
		{Spec: "tmpfs", FSType: "tmpfs", Total: "64M", Used: "0", Usage: 0, Mount: "/dev/shm"},
	}
	got := appendDfOnlyDisks(disks, rows)
	if len(got) != 4 {
		t.Fatalf("want 4 disks (2 lsblk + 2 df-only), got %d: %#v", len(got), got)
	}
	overlay := got[2]
	if overlay.Name != "overlay" || overlay.MountPoint != "/" || overlay.FSType != "overlay" || overlay.Usage != 25 {
		t.Errorf("unexpected overlay row: %#v", overlay)
	}
	if got[3].MountPoint != "/dev/shm" {
		t.Errorf("want deduped tmpfs row, got %#v", got[3])
	}
	if got[1].MountPoint != "/boot" || got[1].Used != "93M" {
		t.Errorf("lsblk row must keep its own usage: %#v", got[1])
	}
}

func TestAppendDfOnlyDisksEmptyLsblk(t *testing.T) {
	// In containers lsblk can come back empty; every df row must survive.
	rows := []dfEntry{
		{Spec: "overlay", FSType: "overlay", Total: "200G", Used: "50G", Usage: 25, Mount: "/"},
	}
	got := appendDfOnlyDisks(nil, rows)
	if len(got) != 1 || got[0].MountPoint != "/" {
		t.Errorf("want overlay row, got %#v", got)
	}
}

// --- ps listing parsing ---

func TestParseProcessRows(t *testing.T) {
	out := `10092     1 111 S 16.5 8.2 [TS_MAIN] /usr/bin/tsmain --config /etc/ts.conf
  40678   900 root S 13.0 0.6 OCRServer python3 /opt/ocr/server.py
bad line
`
	got := parseProcessRows(out)
	if len(got) != 2 {
		t.Fatalf("want 2 rows, got %d", len(got))
	}
	first := got[0]
	if first["pid"] != 10092 || first["ppid"] != 1 {
		t.Errorf("unexpected pids: %#v", first)
	}
	if first["user"] != "111" || first["state"] != "S" {
		t.Errorf("unexpected user/state: %#v", first)
	}
	if first["name"] != "[TS_MAIN]" {
		t.Errorf("unexpected name: %#v", first)
	}
	if first["cmd"] != "/usr/bin/tsmain --config /etc/ts.conf" {
		t.Errorf("unexpected cmd: %#v", first)
	}
	cpu := first["cpu"].(float64)
	if cpu != 16.5 {
		t.Errorf("unexpected cpu: %v", cpu)
	}
}

// --- disk I/O stat parsing / mountinfo mapping ---

func TestUnescapeMountInfoPath(t *testing.T) {
	if got := unescapeMountInfoPath(`/mnt/my\040disk`); got != "/mnt/my disk" {
		t.Errorf("space unescape got %q", got)
	}
	if got := unescapeMountInfoPath(`/a\134b`); got != "/a"+string(rune(92))+"b" {
		t.Errorf("backslash unescape got %q", got)
	}
	if got := unescapeMountInfoPath(`/plain/path`); got != "/plain/path" {
		t.Errorf("plain path changed: %q", got)
	}
}

func TestSelectMountInfoTargetLastEntryAndEscapes(t *testing.T) {
	out := `36 29 0:32 / / rw,relatime - overlay overlay rw
37 29 0:44 / /run rw,nosuid - tmpfs tmpfs rw
100 29 8:1 / /mnt/my\040disk rw - ext4 /dev/sda1 rw
101 29 8:2 / /mnt/my\040disk rw - ext4 /dev/sdb1 rw
`
	entry, ok := selectMountInfoTarget(out, "/mnt/my disk")
	if !ok {
		t.Fatal("mount point with escaped space not found")
	}
	if entry.MajorMinor != "8:2" || entry.Source != "/dev/sdb1" || entry.FSType != "ext4" {
		t.Errorf("topmost entry mismatch: %#v", entry)
	}
	run, ok := selectMountInfoTarget(out, "/run")
	if !ok || run.MajorMinor != "0:44" || run.FSType != "tmpfs" || run.Source != "tmpfs" {
		t.Errorf("tmpfs entry mismatch: %#v ok=%v", run, ok)
	}
	if _, ok := selectMountInfoTarget(out, "/missing"); ok {
		t.Error("missing mount point should not resolve")
	}
}

func TestValidMajorMinorAndDeviceName(t *testing.T) {
	for _, s := range []string{"8:1", "0:44", "259:0"} {
		if !validMajorMinor(s) {
			t.Errorf("validMajorMinor(%q) = false", s)
		}
	}
	for _, s := range []string{"", "8:", ":1", "8:1x", "a:b", "8:1/../x"} {
		if validMajorMinor(s) {
			t.Errorf("validMajorMinor(%q) = true", s)
		}
	}
	for _, name := range []string{"sda1", "nvme0n1p1", "dm-0", "md0", "loop0"} {
		if !validDiskDeviceName(name) {
			t.Errorf("validDiskDeviceName(%q) = false", name)
		}
	}
	for _, name := range []string{"", "../sda", "sda/1", "sda 1", "sda;rm", "a:b"} {
		if validDiskDeviceName(name) {
			t.Errorf("validDiskDeviceName(%q) = true", name)
		}
	}
}

func TestParseBlockStat(t *testing.T) {
	out := "   20 0 300 1500 15 0 150 750 3 2500 5000 0 0 0 0 0 0\n"
	st, ok := parseBlockStat(out)
	if !ok {
		t.Fatal("parseBlockStat failed")
	}
	if st.readIOs != 20 || st.readSectors != 300 || st.readTicks != 1500 ||
		st.writeIOs != 15 || st.writeSectors != 150 || st.writeTicks != 750 ||
		st.inFlight != 3 || st.ioTicks != 2500 || st.timeInQueue != 5000 {
		t.Errorf("unexpected stat: %#v", st)
	}
	if _, ok := parseBlockStat("1 2 3"); ok {
		t.Error("short stat should fail")
	}
	if _, ok := parseBlockStat("1 2 x 4 5 6 7 8 9 10 11"); ok {
		t.Error("non-numeric stat should fail")
	}
}

func TestComputeDiskIOPayloadBaselineAndRates(t *testing.T) {
	target := &DiskIOTarget{MountPoint: "/mnt/disk1", Source: "/dev/sda1", FSType: "ext4", Device: "sda1", Supported: true}
	prev := &diskIOStat{readIOs: 10, readSectors: 100, readTicks: 500, writeIOs: 5, writeSectors: 50, writeTicks: 250, inFlight: 2, ioTicks: 1000, timeInQueue: 2000}
	t0 := time.Unix(1000, 0)

	first, baseline, baselineAt := computeDiskIOPayload(target, nil, time.Time{}, prev, t0)
	if !first.Supported {
		t.Fatal("first frame should be supported")
	}
	if first.ReadBytesPerSec != 0 || first.ReadOpsPerSec != 0 || first.SampleSec != 0 {
		t.Errorf("first frame must not report fake rates: %#v", first)
	}
	if first.ReadAwaitMs != nil || first.WriteAwaitMs != nil || first.AwaitMs != nil {
		t.Errorf("first frame awaits must be nil: %#v", first)
	}
	if first.ReadBytesTotal != 100*512 || first.WriteBytesTotal != 50*512 || first.InFlight != 2 {
		t.Errorf("first frame totals mismatch: %#v", first)
	}
	if baseline != prev || !baselineAt.Equal(t0) {
		t.Errorf("first frame must establish baseline at %v", baselineAt)
	}

	cur := &diskIOStat{readIOs: 20, readSectors: 300, readTicks: 1500, writeIOs: 15, writeSectors: 150, writeTicks: 750, inFlight: 3, ioTicks: 2500, timeInQueue: 5000}
	t2 := t0.Add(2 * time.Second)
	second, baseline2, baselineAt2 := computeDiskIOPayload(target, baseline, baselineAt, cur, t2)
	if second.ReadOpsPerSec != 5 || second.WriteOpsPerSec != 5 {
		t.Errorf("IOPS mismatch: %#v", second)
	}
	if second.ReadBytesPerSec != 51200 || second.WriteBytesPerSec != 25600 {
		t.Errorf("bytes/sec mismatch: %#v", second)
	}
	if second.ReadAwaitMs == nil || *second.ReadAwaitMs != 100 ||
		second.WriteAwaitMs == nil || *second.WriteAwaitMs != 50 ||
		second.AwaitMs == nil || *second.AwaitMs != 75 {
		t.Errorf("await mismatch: %#v", second)
	}
	if second.AquSz != 1.5 || second.UtilPct != 75 || second.InFlight != 3 || second.SampleSec != 2 {
		t.Errorf("queue/util mismatch: %#v", second)
	}
	if second.ReadBytesTotal != 300*512 || second.WriteBytesTotal != 150*512 {
		t.Errorf("totals mismatch: %#v", second)
	}
	if baseline2 != cur || !baselineAt2.Equal(t2) {
		t.Error("baseline must advance to current sample")
	}
}

func TestComputeDiskIOPayloadCounterRegressionDropsFrame(t *testing.T) {
	target := &DiskIOTarget{MountPoint: "/", Source: "/dev/sda1", FSType: "ext4", Device: "sda1", Supported: true}
	prev := &diskIOStat{readIOs: 100, readSectors: 1000, readTicks: 5000, writeIOs: 50, writeSectors: 500, writeTicks: 1000, inFlight: 2, ioTicks: 1000, timeInQueue: 2000}
	t0 := time.Unix(2000, 0)
	cur := &diskIOStat{readIOs: 5, readSectors: 50, readTicks: 100, writeIOs: 1, writeSectors: 10, writeTicks: 20, inFlight: 0, ioTicks: 100, timeInQueue: 150}
	payload, baseline, _ := computeDiskIOPayload(target, prev, t0, cur, t0.Add(3*time.Second))
	if payload.ReadOpsPerSec != 0 || payload.WriteOpsPerSec != 0 || payload.ReadBytesPerSec != 0 || payload.SampleSec != 0 {
		t.Errorf("regression frame must report zero rates: %#v", payload)
	}
	if payload.AwaitMs != nil || payload.UtilPct != 0 || payload.AquSz != 0 {
		t.Errorf("regression frame must not compute await/util: %#v", payload)
	}
	if baseline != cur {
		t.Error("regression frame must establish a new baseline")
	}

	// in_flight is a gauge and may drop without being treated as a counter reset.
	prev2 := &diskIOStat{readIOs: 10, readSectors: 100, readTicks: 500, writeIOs: 5, writeSectors: 50, writeTicks: 250, inFlight: 9, ioTicks: 1000, timeInQueue: 2000}
	cur2 := &diskIOStat{readIOs: 20, readSectors: 300, readTicks: 1500, writeIOs: 15, writeSectors: 150, writeTicks: 750, inFlight: 1, ioTicks: 2000, timeInQueue: 3000}
	next, _, _ := computeDiskIOPayload(target, prev2, t0, cur2, t0.Add(2*time.Second))
	if next.ReadOpsPerSec != 5 || next.InFlight != 1 {
		t.Errorf("in_flight gauge drop must not reset delta: %#v", next)
	}
}

func TestComputeDiskIOPayloadUnsupported(t *testing.T) {
	target := &DiskIOTarget{MountPoint: "/run", Source: "tmpfs", FSType: "tmpfs", Supported: false}
	payload, baseline, at := computeDiskIOPayload(target, nil, time.Time{}, nil, time.Now())
	if payload.Supported || baseline != nil || !at.IsZero() {
		t.Errorf("unsupported target must return supported=false: %#v", payload)
	}
	if payload.MountPoint != "/run" || payload.Source != "tmpfs" || payload.FSType != "tmpfs" {
		t.Errorf("unsupported payload should keep identity fields: %#v", payload)
	}
}

func TestComputeDiskIOPayloadAwaitNilWhenNoOps(t *testing.T) {
	target := &DiskIOTarget{MountPoint: "/", Device: "sda", Supported: true}
	prev := &diskIOStat{readIOs: 10, readSectors: 100, readTicks: 500, writeIOs: 5, writeSectors: 50, writeTicks: 250, ioTicks: 1000, timeInQueue: 2000}
	cur := &diskIOStat{readIOs: 10, readSectors: 100, readTicks: 500, writeIOs: 5, writeSectors: 50, writeTicks: 250, ioTicks: 1000, timeInQueue: 2000}
	t0 := time.Unix(3000, 0)
	payload, _, _ := computeDiskIOPayload(target, prev, t0, cur, t0.Add(3*time.Second))
	if payload.ReadAwaitMs != nil || payload.WriteAwaitMs != nil || payload.AwaitMs != nil {
		t.Errorf("zero-ops interval must leave awaits nil: %#v", payload)
	}
	if payload.SampleSec != 3 {
		t.Errorf("sampleSec = %v, want 3", payload.SampleSec)
	}
}

func TestExtractSectionRawLines(t *testing.T) {
	out := "---S:CPU---\ncpu_total=1\n---DISKIOSTAT---\n  20 0 300 1500\n\n  15 0 150\n---MEMTOP---\nPID X\n"
	lines := extractSectionRawLines(out, "DISKIOSTAT")
	if len(lines) != 2 || lines[0] != "20 0 300 1500" || lines[1] != "15 0 150" {
		t.Errorf("section lines mismatch: %#v", lines)
	}
	if got := extractSectionRawLines(out, "MISSING"); len(got) != 0 {
		t.Errorf("missing section should be empty, got %#v", got)
	}
}

// --- Top processes parsing / merging / cmdline supplement ---

func TestParseAndMergeTopProcesses(t *testing.T) {
	cpuPart := `PID PPID USER STAT %CPU %MEM COMMAND
100 1 root R 50.0 2.0 nginx
200 1 app S 20.0 30.0 java
300 1 root S 1.0 5.0 sshd
`
	memPart := `PID PPID USER STAT %CPU %MEM COMMAND
400 1 db S 0.5 40.0 postgres
200 1 app S 20.0 30.0 java
500 1 root S 0.1 25.0 redis
`
	out := cpuPart + "---MEMTOP---\n" + memPart
	cpuRows, memRows := parseTopProcessSections(out)
	if len(cpuRows) != 3 || len(memRows) != 3 {
		t.Fatalf("unexpected parsed rows: cpu=%d mem=%d", len(cpuRows), len(memRows))
	}
	rows := mergeTopProcesses(cpuRows, memRows, 2)
	pids := make([]int, 0, len(rows))
	for _, row := range rows {
		pids = append(pids, processRowInt(row, "pid"))
	}
	wantPids := []int{100, 200, 400}
	if !reflect.DeepEqual(pids, wantPids) {
		t.Errorf("merged PIDs = %v, want %v (CPU top2 union mem top2)", pids, wantPids)
	}
	if rows[0]["name"] != "nginx" || rows[2]["name"] != "postgres" {
		t.Errorf("unexpected merged rows: %#v", rows)
	}
	if rows[0]["cmd"] != "" {
		t.Errorf("cmd should be empty before supplement: %#v", rows[0])
	}
	applyTopProcessCommands(rows, "100\t/usr/sbin/nginx -g daemon off\n200\tjava -jar app.jar\nbadline\n")
	if rows[0]["cmd"] != "/usr/sbin/nginx -g daemon off" || rows[1]["cmd"] != "java -jar app.jar" {
		t.Errorf("cmd supplement mismatch: %#v", rows)
	}
	if rows[2]["cmd"] != "postgres" {
		t.Errorf("missing cmdline should fall back to comm name: %#v", rows[2])
	}
	if got := mergeTopProcesses(cpuRows, memRows, 0); len(got) != 0 {
		t.Errorf("limit 0 should return empty, got %#v", got)
	}
}

func TestParseTopProcessRowsSkipsHeaderAndBadLines(t *testing.T) {
	out := "PID PPID USER STAT %CPU %MEM COMMAND\nfoo bar\n1 0 root R 0.5 1.0 init\n"
	rows := parseTopProcessRows(out)
	if len(rows) != 1 || processRowInt(rows[0], "pid") != 1 {
		t.Errorf("unexpected rows: %#v", rows)
	}
}

// --- poll loop scheduling combinations ---

func TestMonitorPollPlanCombinations(t *testing.T) {
	now := time.Unix(10000, 0)
	zero := time.Time{}
	perfDue := now.Add(-3 * time.Second)
	perfFresh := now.Add(-2 * time.Second)
	topDue := now.Add(-5 * time.Second)
	topFresh := now.Add(-4 * time.Second)
	fullDue := now.Add(-3 * time.Second)
	fullFresh := now.Add(-2 * time.Second)
	type tc struct {
		name       string
		tab        string
		paused     bool
		dialog     bool
		topEnabled bool
		lastPerf   time.Time
		lastTop    time.Time
		lastFull   time.Time
		wantPerf   bool
		wantFull   bool
		wantTop    bool
	}
	cases := []tc{
		{"overview first tick", "overview", false, false, true, zero, zero, zero, true, false, true},
		{"overview all fresh", "overview", false, false, true, perfFresh, topFresh, fullFresh, false, false, false},
		{"overview perf due top not", "overview", false, false, true, perfDue, topFresh, fullFresh, true, false, false},
		{"overview top due perf not", "overview", false, false, true, perfFresh, topDue, fullFresh, false, false, true},
		{"overview top disabled", "overview", false, false, false, zero, zero, zero, true, false, false},
		{"performance only", "performance", false, false, true, perfDue, topDue, fullDue, true, false, false},
		{"performance not due", "performance", false, true, true, perfFresh, topDue, fullDue, false, true, false},
		{"processes tab", "processes", false, false, true, perfDue, topDue, fullDue, false, true, false},
		{"processes tab fresh", "processes", false, false, true, perfFresh, topFresh, fullFresh, false, false, false},
		{"overview plus dialog due", "overview", false, true, true, perfDue, topDue, fullDue, true, true, true},
		{"overview plus dialog fresh", "overview", false, true, false, perfFresh, topFresh, fullFresh, false, false, false},
		{"performance plus dialog", "performance", false, true, true, perfDue, topDue, fullDue, true, true, false},
		{"paused overview", "overview", true, true, true, zero, zero, zero, false, false, false},
		{"paused processes", "processes", true, false, true, zero, zero, zero, false, false, false},
	}
	for _, c := range cases {
		perf, full, top := monitorPollPlan(c.tab, c.paused, c.dialog, c.topEnabled, now, c.lastPerf, c.lastTop, c.lastFull)
		if perf != c.wantPerf || full != c.wantFull || top != c.wantTop {
			t.Errorf("%s: got (%v,%v,%v), want (%v,%v,%v)", c.name, perf, full, top, c.wantPerf, c.wantFull, c.wantTop)
		}
	}
}

func TestValidDiskIOMountPoint(t *testing.T) {
	for _, mount := range []string{"/", "/mnt/disk1", "/mnt/my disk", "C:", "C:/"} {
		if !validDiskIOMountPoint(mount) {
			t.Errorf("validDiskIOMountPoint(%q) = false", mount)
		}
	}
	for _, mount := range []string{"", "relative/path", "/mnt/a\nb", "/mnt/a" + string(rune(0)) + "b"} {
		if validDiskIOMountPoint(mount) {
			t.Errorf("validDiskIOMountPoint(%q) = true", mount)
		}
	}
}

func TestMonitorProcessDialogAndDiskTargetState(t *testing.T) {
	s := NewMonitorSession("monitor-test")
	if s.ProcessDialogActive() {
		t.Fatal("process dialog should start inactive")
	}
	s.SetProcessDialogActive(true)
	if !s.ProcessDialogActive() {
		t.Fatal("process dialog state did not persist")
	}
	s.SetProcessDialogActive(false)
	if s.ProcessDialogActive() {
		t.Fatal("process dialog should clear")
	}

	// processTop defaults to enabled like the other monitor sections.
	s.SetMonitorSections(map[string]bool{})
	if !s.sectionEnabled("processTop") {
		t.Fatal("processTop should default to enabled")
	}
	s.SetMonitorSections(map[string]bool{"processTop": false})
	if s.sectionEnabled("processTop") {
		t.Fatal("processTop should be disabled")
	}

	if err := s.SetDiskIOTarget("relative"); err == nil {
		t.Fatal("relative mount point should be rejected")
	}
	if err := s.SetDiskIOTarget(""); err != nil {
		t.Fatalf("clearing target should succeed: %v", err)
	}
	if s.diskIOTargetSnapshot() != nil {
		t.Fatal("clearing target should leave no snapshot")
	}
	if err := s.SetDiskIOTarget("/"); err == nil {
		t.Fatal("setting target without a connected SSH client should fail")
	}
}

// --- POSIX current-CPU sampling, PID reuse/regression and collector filtering ---

func testProcRow(pid, ppid int, name string, cpu, mem float64) map[string]interface{} {
	return map[string]interface{}{
		"pid":   pid,
		"ppid":  ppid,
		"user":  "root",
		"state": "R",
		"cpu":   cpu,
		"mem":   mem,
		"name":  name,
		"cmd":   name,
	}
}

func TestFilterCollectorProcessesByAncestryOnly(t *testing.T) {
	rows := []map[string]interface{}{
		testProcRow(100, 1, "sh", 0, 0),    // collector shell
		testProcRow(101, 100, "ps", 0, 0),  // direct child
		testProcRow(102, 101, "awk", 0, 0), // grandchild
		testProcRow(200, 1, "bash", 0, 0),  // user's own bash
		testProcRow(201, 200, "ps", 0, 0),  // user's own ps
		testProcRow(202, 201, "awk", 0, 0), // user's own awk
	}
	got := filterCollectorProcesses(rows, 100)
	pids := make([]int, 0, len(got))
	for _, row := range got {
		pids = append(pids, processRowInt(row, "pid"))
	}
	want := []int{200, 201, 202}
	if !reflect.DeepEqual(pids, want) {
		t.Fatalf("filtered pids = %v, want %v (only collector shell subtree must be removed)", pids, want)
	}
	// Without a shell PID (e.g. legacy/failed marker) nothing is filtered.
	all := filterCollectorProcesses(rows, 0)
	if len(all) != len(rows) {
		t.Fatalf("shellPID=0 must not filter rows, got %d", len(all))
	}
}

func TestComputeCurrentCPUDeltaReuseRegressionFallback(t *testing.T) {
	rows := []map[string]interface{}{
		testProcRow(10, 1, "a", 1.0, 0),
		testProcRow(20, 1, "b", 2.0, 0),
		testProcRow(30, 1, "reused", 3.0, 0),
		testProcRow(40, 1, "regressed", 4.0, 0),
		testProcRow(50, 1, "nosample", 5.0, 0),
	}
	cur := map[int]procCPUSample{
		10: {ticks: 300, startTime: 1000},
		20: {ticks: 900, startTime: 2000},
		30: {ticks: 100, startTime: 3000}, // starttime changed -> PID reuse
		40: {ticks: 10, startTime: 4000},  // ticks < prev -> regression
	}
	prev := map[int]procCPUSample{
		10: {ticks: 100, startTime: 1000},
		20: {ticks: 100, startTime: 2000},
		30: {ticks: 500, startTime: 2999},
		40: {ticks: 100, startTime: 4000},
		99: {ticks: 10, startTime: 9999},
	}
	t0 := time.Unix(1000, 0)
	now := t0.Add(2 * time.Second) // dt=2s, CLK_TCK=100

	pcts, next := computeCurrentCPU(rows, cur, prev, t0, now, 100, false)
	if pcts[10] != 100 { // 200 ticks / (100*2s) * 100
		t.Errorf("pid 10 cpu = %v, want 100", pcts[10])
	}
	if pcts[20] != 400 { // 800 / 200 * 100, >100 allowed
		t.Errorf("pid 20 cpu = %v, want 400 (must allow >100%%)", pcts[20])
	}
	if pcts[30] != 0 {
		t.Errorf("reused PID cpu = %v, want 0 baseline", pcts[30])
	}
	if pcts[40] != 0 {
		t.Errorf("regressed PID cpu = %v, want 0 baseline", pcts[40])
	}
	if pcts[50] != 5.0 {
		t.Errorf("missing /proc sample should fall back to ps pcpu 5.0, got %v", pcts[50])
	}
	if _, ok := next[99]; ok {
		t.Error("disappeared PID must be dropped from the next baseline")
	}
	if _, ok := next[50]; ok {
		t.Error("PID without /proc sample must not be stored in baseline")
	}
	if next[30].startTime != 3000 || next[40].ticks != 10 {
		t.Errorf("reused/regressed PIDs must re-baseline: %+v", next)
	}

	// Only the reused/regressed PIDs reset; pid 10 keeps computing from the new
	// baseline and the rejected PIDs produce a delta on the following poll.
	cur2 := map[int]procCPUSample{
		10: {ticks: 400, startTime: 1000},
		20: {ticks: 1100, startTime: 2000},
		30: {ticks: 150, startTime: 3000},
		40: {ticks: 60, startTime: 4000},
	}
	pcts2, _ := computeCurrentCPU(rows, cur2, next, now, now.Add(time.Second), 100, false)
	if pcts2[10] != 100 { // 100 / (100*1)
		t.Errorf("pid 10 next cpu = %v, want 100", pcts2[10])
	}
	if pcts2[20] != 200 { // 200 / (100*1)
		t.Errorf("pid 20 next cpu = %v, want 200", pcts2[20])
	}
	if pcts2[30] != 50 { // 50 / (100*1) from reset baseline 100
		t.Errorf("reused pid next cpu = %v, want 50", pcts2[30])
	}
	if pcts2[40] != 50 { // 50 / (100*1) from reset baseline 10
		t.Errorf("regressed pid next cpu = %v, want 50", pcts2[40])
	}

	// Top baselineFallback uses ps pcpu when no valid delta exists.
	topPcts, _ := computeCurrentCPU(rows, cur, prev, t0, now, 100, true)
	if topPcts[30] != 3.0 || topPcts[40] != 4.0 || topPcts[50] != 5.0 {
		t.Errorf("top fallback mismatch: %+v", topPcts)
	}
	if topPcts[10] != 100 || topPcts[20] != 400 {
		t.Errorf("top valid deltas mismatch: %+v", topPcts)
	}
}

func TestParsePosixProcessSnapshotFiltersCollectorAndComputesCPU(t *testing.T) {
	out := `---SHELLPID---
900
---CLKTCK---
100
---PAGESIZE---
4096
---PS---
100 1 root R 50.0 2.0 cron /usr/sbin/cron
900 1 root S 1.0 0.1 sh sh -c script
901 900 root R 5.0 0.0 ps ps -eo pid,ppid,user,stat,pcpu,pmem,comm,args
902 901 root R 1.0 0.0 awk awk -v limit=8
200 1 alice R 10.0 1.0 bash -bash
201 200 alice R 2.0 0.0 ps ps aux
300 1 root R 7.0 3.0 nosample proc300
---SUMMARY---
{"cpu_total":1000,"cpu_idle":700,"cores":4,"proc_count":6,"mem_total":8388608,"mem_avail":4194304,"mem_cached":0,"mem_buffers":0,"load1":0.1,"load5":0.1,"load15":0.1}
---PROCSTAT---
100 500 100 1111 100
900 10 0 900
901 5 1 901
902 5 1 902
200 300 50 2222 200
201 40 10 2222
`
	snap := parsePosixProcessSnapshot(out)
	if snap.shellPID != 900 || snap.clkTck != 100 {
		t.Fatalf("shell/clk mismatch: %d %.0f", snap.shellPID, snap.clkTck)
	}
	pids := make([]int, 0, len(snap.rows))
	for _, row := range snap.rows {
		pids = append(pids, processRowInt(row, "pid"))
	}
	wantPIDs := []int{100, 200, 201, 300}
	if !reflect.DeepEqual(pids, wantPIDs) {
		t.Fatalf("pids = %v, want %v (collector subtree removed, user bash/ps kept)", pids, wantPIDs)
	}

	state := &monitorProcState{}
	t0 := time.Unix(2000, 0)
	applyPosixProcessCPU(snap, state, t0)
	byPID := map[int]map[string]interface{}{}
	for _, row := range snap.rows {
		byPID[processRowInt(row, "pid")] = row
	}
	// First frame establishes a baseline: sampled PIDs report 0, the PID with
	// no /proc sample keeps the ps pcpu fallback.
	if byPID[100]["cpu"] != 0.0 || byPID[200]["cpu"] != 0.0 || byPID[201]["cpu"] != 0.0 {
		t.Errorf("first frame sampled PIDs must be 0 baseline: 100=%v 200=%v 201=%v",
			byPID[100]["cpu"], byPID[200]["cpu"], byPID[201]["cpu"])
	}
	if byPID[300]["cpu"] != 7.0 {
		t.Errorf("missing sample fallback = %v, want 7", byPID[300]["cpu"])
	}
	if byPID[100]["rssKB"] != uint64(400) || byPID[100]["memBytes"] != uint64(409600) {
		t.Errorf("pid 100 rss mismatch: kb=%v bytes=%v", byPID[100]["rssKB"], byPID[100]["memBytes"])
	}
	if byPID[200]["rssKB"] != uint64(800) {
		t.Errorf("pid 200 rssKB = %v, want 800", byPID[200]["rssKB"])
	}

	snap2 := snap
	snap2.samples = map[int]procCPUSample{
		100: {ticks: 800, startTime: 1111}, // delta 200 over 1s -> 200%
		200: {ticks: 400, startTime: 2222}, // delta 50 over 1s -> 50%
		201: {ticks: 50, startTime: 2222},  // no change -> 0%
	}
	applyPosixProcessCPU(snap2, state, t0.Add(time.Second))
	if byPID[100]["cpu"] != 200.0 {
		t.Errorf("pid 100 current cpu = %v, want 200 (>100 allowed)", byPID[100]["cpu"])
	}
	if byPID[200]["cpu"] != 50.0 {
		t.Errorf("pid 200 current cpu = %v, want 50", byPID[200]["cpu"])
	}
	if byPID[201]["cpu"] != 0.0 {
		t.Errorf("pid 201 current cpu = %v, want 0", byPID[201]["cpu"])
	}
}

func TestParseTopProcessOutputAndDetailCPU(t *testing.T) {
	listOut := `---SHELLPID---
777
---CPUTOP---
777 1 root R 99.0 0.0 sh sh -c top
100 1 root R 20.0 5.0 nginx nginx
---MEMTOP---
100 1 root R 20.0 5.0 nginx nginx
200 1 root R 1.0 30.0 java java
`
	shellPID, cpuRows, memRows := parseTopProcessOutput(listOut)
	if shellPID != 777 || len(cpuRows) != 2 || len(memRows) != 2 {
		t.Fatalf("parseTopProcessOutput mismatch shell=%d cpu=%d mem=%d", shellPID, len(cpuRows), len(memRows))
	}
	cpuRows = filterCollectorProcesses(cpuRows, shellPID)
	if len(cpuRows) != 1 || processRowInt(cpuRows[0], "pid") != 100 {
		t.Fatalf("collector shell row must be filtered from top: %#v", cpuRows)
	}

	detailOut := "100\t100\t500\t100\t1111\t/usr/bin/nginx -g daemon off\n" +
		"200\t100\t300\t50\t2222\t\n" +
		"300\t100\t\t\t\t\n" +
		"badline\n"
	samples, cmds, clk := parseTopProcessDetail(detailOut)
	if clk != 100 {
		t.Fatalf("clk = %v, want 100", clk)
	}
	if samples[100] != (procCPUSample{ticks: 600, startTime: 1111}) ||
		samples[200] != (procCPUSample{ticks: 350, startTime: 2222}) {
		t.Fatalf("samples mismatch: %#v", samples)
	}
	if _, ok := samples[300]; ok {
		t.Error("empty /proc fields must not create a sample")
	}
	if cmds[100] != "/usr/bin/nginx -g daemon off" {
		t.Errorf("cmd 100 = %q", cmds[100])
	}

	rows := []map[string]interface{}{
		testProcRow(100, 1, "nginx", 12.0, 5.0),
		testProcRow(200, 1, "java", 5.0, 30.0),
		testProcRow(300, 1, "nosample", 7.0, 1.0),
	}
	state := &monitorTopState{}
	t0 := time.Unix(3000, 0)
	applyTopProcessDetail(rows, samples, cmds, state, t0, clk)
	// First frame: sampled PIDs establish a 0 baseline; missing /proc sample
	// falls back to ps pcpu.
	if rows[0]["cpu"] != 0.0 || rows[0]["cmd"] != "/usr/bin/nginx -g daemon off" {
		t.Errorf("first top row mismatch: %#v", rows[0])
	}
	if rows[1]["cpu"] != 0.0 || rows[1]["cmd"] != "java" {
		t.Errorf("second top row mismatch: %#v", rows[1])
	}
	if rows[2]["cpu"] != 7.0 || rows[2]["cmd"] != "nosample" {
		t.Errorf("missing sample top row mismatch: %#v", rows[2])
	}

	// Second frame: pid 100 has a valid delta; pid 200 reuses PID with a new
	// starttime and resets to a 0 baseline; pid 300 has no /proc sample.
	samples2 := map[int]procCPUSample{
		100: {ticks: 700, startTime: 1111},
		200: {ticks: 400, startTime: 9999},
	}
	applyTopProcessDetail(rows, samples2, cmds, state, t0.Add(time.Second), clk)
	if rows[0]["cpu"] != 100.0 { // delta 100 ticks / (100*1s) * 100
		t.Errorf("pid 100 current cpu = %v, want 100", rows[0]["cpu"])
	}
	if rows[1]["cpu"] != 0.0 {
		t.Errorf("reused top PID should reset to a 0 baseline, got %v", rows[1]["cpu"])
	}
	if rows[2]["cpu"] != 7.0 {
		t.Errorf("missing sample top row fallback changed: %v", rows[2]["cpu"])
	}
}

func TestPosixProcessScriptsHaveCollectorMarkers(t *testing.T) {
	fullScript := buildPosixProcessesScript()
	for _, marker := range []string{"---SHELLPID---", "---CLKTCK---", "---PAGESIZE---", "---PS---", "---SUMMARY---", "---PROCSTAT---", "getconf CLK_TCK", "getconf PAGESIZE", "/proc/[0-9]*/stat 2>/dev/null || true"} {
		if !strings.Contains(fullScript, marker) {
			t.Errorf("full process script missing %q", marker)
		}
	}
	if strings.Contains(fullScript, "--sort=-pcpu") {
		t.Error("full process script should not spend remote CPU sorting by lifetime pcpu")
	}
	topScript := buildTopProcessListScript(topProcessLimit)
	for _, marker := range []string{"---SHELLPID---", "---CPUTOP---", "---MEMTOP---", "underShell(pid"} {
		if !strings.Contains(topScript, marker) {
			t.Errorf("top list script missing %q", marker)
		}
	}
	detailScript := buildTopProcessDetailScript([]int{100, 200})
	for _, marker := range []string{"for pid in 100 200", "/proc/$pid/stat", "/proc/$pid/cmdline", "CLK_TCK"} {
		if !strings.Contains(detailScript, marker) {
			t.Errorf("top detail script missing %q", marker)
		}
	}
}
