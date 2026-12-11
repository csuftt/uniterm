package session

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseCommandUsage(t *testing.T) {
	lines := parseCommandUsage(`
GET key
CONFIG SET parameter value
ACL LOG [count|RESET]
MEMORY USAGE key [SAMPLES count]
XREADGROUP GROUP group consumer STREAMS key id
DBSIZE
TS.CREATERULE source dest AGGREGATE sum 10

CLIENT REPLY ON|OFF|SKIP
`)
	want := []commandUsage{
		{"GET", "key"},
		{"CONFIG SET", "parameter value"},
		{"ACL LOG", "[count|RESET]"},
		{"MEMORY USAGE", "key [SAMPLES count]"},
		{"XREADGROUP GROUP", "group consumer STREAMS key id"},
		{"DBSIZE", ""},
		{"TS.CREATERULE", "source dest AGGREGATE sum 10"},
		{"CLIENT REPLY", "ON|OFF|SKIP"},
	}
	if !reflect.DeepEqual(lines, want) {
		t.Fatalf("parsed:\n%+v\nwant:\n%+v", lines, want)
	}

	// A line without a leading command word is a typo in the table: it must
	// fail at start-up instead of silently dropping out of the completion.
	defer func() {
		if recover() == nil {
			t.Fatal("a line without a command word must panic")
		}
	}()
	parseCommandUsage("GET key\nget key\n")
}

func TestCommandUsageTables(t *testing.T) {
	sets := map[CommandKind]map[string]bool{
		CommandRead: redisReadCommands, CommandWrite: redisWriteCommands, CommandAdmin: redisAdminCommands,
	}
	documented := map[CommandKind]map[string]bool{}
	seenLine := map[string]bool{}
	for _, table := range commandUsageTables {
		for _, line := range table.lines {
			if seenLine[line.command+" "+line.args] {
				t.Fatalf("duplicate usage line: %s %s", line.command, line.args)
			}
			seenLine[line.command+" "+line.args] = true
			name := strings.SplitN(line.command, " ", 2)[0]
			if !sets[table.kind][name] {
				t.Fatalf("%s is documented in the %s table but is not a known %s command", line.command, table.kind, table.kind)
			}
			if documented[table.kind] == nil {
				documented[table.kind] = map[string]bool{}
			}
			documented[table.kind][name] = true
		}
	}
	// Every known command has its usage line, in the table of its kind — and
	// sits in exactly one classification table.
	for kind, set := range sets {
		for name := range set {
			if !documented[kind][name] {
				t.Fatalf("%s has no usage line in the %s table", name, kind)
			}
			for other, otherSet := range sets {
				if other != kind && otherSet[name] {
					t.Fatalf("%s is in both the %s and the %s table", name, kind, other)
				}
			}
		}
	}
}

func TestCommandCatalogUsage(t *testing.T) {
	catalog := CommandCatalog()
	got := map[string]string{}
	for _, c := range catalog {
		key := c.Name + " " + c.Args
		if _, dup := got[key]; dup {
			t.Fatalf("duplicate catalog entry: %s", key)
		}
		got[key] = string(c.Kind)
	}
	for _, line := range []struct{ command, args, kind string }{
		{"GET", "key", "read"},
		{"SET", "key value [EX seconds|PX milliseconds|EXAT unix-time-seconds|PXAT unix-time-milliseconds|KEEPTTL] [NX|XX] [GET]", "write"},
		{"CONFIG SET", "parameter value", "admin"},
		{"ACL LOG", "[count|RESET]", "admin"},
		{"MEMORY USAGE", "key [SAMPLES count]", "read"},
		{"TS.CREATERULE", "sourceKey destKey AGGREGATE aggregator bucketDuration [alignTimestamp]", "write"},
	} {
		if got[line.command+" "+line.args] != line.kind {
			t.Fatalf("%s %s: got %q, want %s", line.command, line.args, got[line.command+" "+line.args], line.kind)
		}
	}
	// Sorted by command, then subcommand, so the completion lists a command's
	// subcommands together.
	for i := 1; i < len(catalog); i++ {
		if catalog[i-1].Name > catalog[i].Name {
			t.Fatalf("catalog not sorted: %q before %q", catalog[i-1].Name, catalog[i].Name)
		}
	}
}
