package session

// Redis command classification for the console. The base tables are ported
// from Another Redis Desktop Manager's src/commands.js (readCMD / writeCMD /
// adminCMD); names after the ARDM lists extend them for commands ARDM does
// not know (Redis 6.2–8.x additions). Two ARDM classifications are corrected
// because they would let a read-only session write: BITOP (writes destkey)
// and XREADGROUP (advances the group's last-delivered id) are writes.

import (
	"sort"
	"strings"
)

// CommandKind classifies a command for the console.
type CommandKind string

const (
	CommandRead  CommandKind = "read"
	CommandWrite CommandKind = "write"
	CommandAdmin CommandKind = "admin"
)

// CommandInfo is one entry of the console's command catalog: a usage line.
// Name is the command with its subcommand ("GET", "CONFIG SET"), Args the
// argument part of the syntax ("key", "parameter value").
type CommandInfo struct {
	Name string      `json:"name"`
	Args string      `json:"args,omitempty"`
	Kind CommandKind `json:"kind"`
}

func newCommandSet(names string) map[string]bool {
	set := make(map[string]bool)
	for _, n := range strings.Fields(names) {
		set[n] = true
	}
	return set
}

var redisReadCommands = newCommandSet(`
AUTH COMMAND DBSIZE DUMP ECHO EXISTS GET GETBIT GETRANGE BITCOUNT BITPOS HEXISTS HGET HGETALL
HKEYS HLEN HMGET HSCAN HVALS INFO KEYS LASTSAVE LINDEX LLEN LRANGE MGET MULTI
ARCOUNT ARGET ARGETRANGE ARGREP ARINFO ARLASTITEMS ARLEN ARNEXT ARSCAN
OBJECT PING PUBSUB PTTL RANDOMKEY ROLE SCAN SCARD SDIFF SELECT SINTER SISMEMBER
SMEMBERS SRANDMEMBER SSCAN STRLEN SUNION TIME TTL TYPE UNWATCH WATCH
ZCARD ZCOUNT ZLEXCOUNT ZRANGE ZRANGEBYLEX ZRANGEBYSCORE ZRANK ZREVRANGE
ZREVRANGEBYLEX ZREVRANGEBYSCORE ZREVRANK ZSCAN ZSCORE
GEOHASH GEOPOS GEODIST HSTRLEN MEMORY XINFO XRANGE XREVRANGE XLEN XREAD XPENDING
VCARD VDIM VEMB VGETATTR VINFO VISMEMBER VLINKS VRANDMEMBER VRANGE VSIM
TS.GET TS.INFO TS.RANGE TS.REVRANGE TS.QUERYINDEX
HRANDFIELD ZRANDMEMBER ZMSCORE SMISMEMBER SINTERCARD ZINTERCARD LPOS BITFIELD_RO
LCS EXPIRETIME PEXPIRETIME GEOSEARCH SORT_RO ZDIFF ZINTER ZUNION
EVAL_RO EVALSHA_RO FCALL_RO HELLO LOLWUT GEORADIUS_RO
`)

var redisWriteCommands = newCommandSet(`
APPEND ARDEL ARINSERT ARMSET ARRING ARSEEK ARSET BLMOVE BLPOP BRPOP BRPOPLPUSH
BZPOPMAX BZPOPMIN COPY DECR DECRBY DEL EVAL EVALSHA EXPIRE EXPIREAT FLUSHALL
FLUSHDB GEOADD GETDEL GETSET HDEL HINCRBY HINCRBYFLOAT HMSET HSET HSETNX INCR
INCRBY INCRBYFLOAT LINSERT LMOVE LPOP LPUSH LPUSHX LREM LSET LTRIM MIGRATE MOVE
MSET MSETNX PERSIST PEXPIRE PEXPIREAT PSETEX PUBLISH RENAME RENAMENX RESTORE
RPOP RPOPLPUSH RPUSH RPUSHX SADD SCRIPT SDIFFSTORE SET SETBIT SETEX SETNX
SETRANGE SINTERSTORE SMOVE SORT SPOP SREM SUNIONSTORE SWAPDB UNLINK XADD XDEL
XGROUP XTRIM
TS.ADD TS.ALTER TS.CREATE TS.CREATERULE TS.DECRBY TS.DEL TS.DELETERULE TS.INCRBY
TS.MADD
ZADD ZDIFFSTORE ZINCRBY ZINTERSTORE ZPOPMAX ZPOPMIN ZRANGESTORE ZREM
ZREMRANGEBYLEX ZREMRANGEBYRANK ZREMRANGEBYSCORE ZUNIONSTORE
VADD VREM VSETATTR
GETEX BITFIELD LMPOP ZMPOP XACK XCLAIM XAUTOCLAIM XSETID SPUBLISH WAIT BITOP XREADGROUP
HEXPIRE HPEXPIRE HEXPIREAT HPEXPIREAT HPERSIST HSETEX HGETDEL HGETEX
GEORADIUS GEOSEARCHSTORE
`)

var redisAdminCommands = newCommandSet(`
ACL BGREWRITEAOF BGSAVE CLIENT CLUSTER CONFIG DEBUG FAILOVER LATENCY MODULE
MONITOR PFDEBUG PFSELFTEST PSYNC REPLCONF REPLICAOF SAVE SHUTDOWN SLAVEOF
SLOWLOG SYNC FUNCTION RESET
`)

// readonlyAdminSubcommands lists, for admin commands, the subcommands a
// READ-ONLY session may still run; every other subcommand changes server
// state and is refused.
var readonlyAdminSubcommands = map[string]map[string]bool{
	"ACL":      {"WHOAMI": true, "LIST": true, "CAT": true, "GETUSER": true, "LOG": true, "DRYRUN": true, "USAGE": true, "USERS": true},
	"CLIENT":   {"ID": true, "INFO": true, "LIST": true, "GETNAME": true, "IDLIST": true},
	"CLUSTER":  {"INFO": true, "NODES": true, "SLOTS": true, "SHARDS": true, "MYID": true, "COUNTKEYSINSLOT": true, "GETKEYSINSLOT": true, "KEYSLOT": true, "HELP": true, "LINKS": true},
	"CONFIG":   {"GET": true},
	"DEBUG":    {"OBJECT": true, "SLEEP": true, "JMAP": true},
	"SLOWLOG":  {"GET": true, "LEN": true, "HELP": true},
	"LATENCY":  {"LATEST": true, "HISTORY": true, "HISTORY-EVENT": true, "DOCTOR": true},
	"SCRIPT":   {"EXISTS": true, "STATS": true},
	"FUNCTION": {"LIST": true, "STATS": true, "DUMP": true},
	"MODULE":   {"LIST": true},
	"MEMORY":   {"USAGE": true, "STATS": true, "DOCTOR": true, "HELP": true},
}

// consoleBlockedCommands cannot be run from the console at all: each one
// leaves the pooled connection in a different state (transaction / subscribe
// mode, another database or user) and would poison later commands. Use the
// DB selector for SELECT; write scripts as a single EVAL/FCALL.
var consoleBlockedCommands = newCommandSet(`
MULTI EXEC DISCARD WATCH UNWATCH SUBSCRIBE UNSUBSCRIBE PSUBSCRIBE PUNSUBSCRIBE
SSUBSCRIBE SUNSUBSCRIBE MONITOR AUTH HELLO SELECT RESET QUIT SYNC PSYNC
`)

// CommandKindOf classifies a command name (any case); unknown commands are
// reported as CommandWrite so callers treat them conservatively.
func CommandKindOf(name string) CommandKind {
	upper := strings.ToUpper(name)
	if redisReadCommands[upper] {
		return CommandRead
	}
	if redisWriteCommands[upper] {
		return CommandWrite
	}
	if redisAdminCommands[upper] {
		return CommandAdmin
	}
	return CommandWrite
}

// readonlyConsoleViolation explains why a read-only session may not run the
// command ("" when it may). Unknown commands are refused: a read-only
// session only runs commands known to be reads.
func readonlyConsoleViolation(args []string) string {
	name := strings.ToUpper(args[0])
	sub := ""
	if len(args) > 1 {
		sub = strings.ToUpper(args[1])
	}
	if allowed, isAdmin := readonlyAdminSubcommands[name]; isAdmin {
		if sub != "" && allowed[sub] {
			return ""
		}
		return name + " " + sub + " changes server state"
	}
	if redisReadCommands[name] {
		return ""
	}
	return name + " is not a read command"
}

// CommandCatalog lists the usage line of every known command, sorted by
// command then subcommand. A command with subcommands has one entry each
// (CONFIG GET, CONFIG SET, CONFIG RESETSTAT).
func CommandCatalog() []CommandInfo {
	out := make([]CommandInfo, 0, 420)
	for _, table := range commandUsageTables {
		for _, line := range table.lines {
			out = append(out, CommandInfo{
				Name: line.command,
				Args: line.args,
				Kind: CommandKindOf(strings.SplitN(line.command, " ", 2)[0]),
			})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].Args < out[j].Args
	})
	return out
}

// IsDangerousConsoleCommand reports whether a command needs an explicit
// confirmation before the console runs it (destroys all data or takes the
// server down / out of the replication chain).
func IsDangerousConsoleCommand(args []string) bool {
	switch strings.ToUpper(args[0]) {
	case "FLUSHALL", "FLUSHDB", "SHUTDOWN", "DEBUG", "REPLICAOF", "SLAVEOF", "FAILOVER", "SWAPDB":
		return true
	}
	return false
}
