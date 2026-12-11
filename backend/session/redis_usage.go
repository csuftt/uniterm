package session

// Usage lines for the console's completion, ported from Another Redis Desktop
// Manager's src/commands.js (allCMD) and updated to the Redis 7/8 syntax.
// Commands the classification tables know but ARDM does not are part of their
// group here too, so every known command has a line.
//
// A line is the syntax block of the redis.io command page: the leading run of
// upper-case words is the command with its subcommand (GET, CONFIG SET,
// CLUSTER COUNT-FAILURE-REPORTS), everything after it is the argument part.

import (
	"regexp"
	"strings"
)

var adminCommandUsage = parseCommandUsage(`
ACL CAT [categoryname]
ACL DELUSER username [username ...]
ACL DRYRUN username command [arg [arg ...]]
ACL GENPASS [bits]
ACL GETUSER username
ACL LIST
ACL LOAD
ACL LOG [count|RESET]
ACL SAVE
ACL SETUSER username [rule [rule ...]]
ACL USERS
ACL WHOAMI
BGREWRITEAOF
BGSAVE
CLIENT GETNAME
CLIENT ID
CLIENT IDLIST
CLIENT INFO
CLIENT LIST [TYPE normal|master|replica|pubsub] [ID client-id [client-id ...]]
CLIENT NO-EVICT on|off
CLIENT NO-TOUCH on|off
CLIENT REPLY ON|OFF|SKIP
CLIENT SETNAME client-name
CLIENT UNPAUSE
CLUSTER COUNT-FAILURE-REPORTS node-id
CLUSTER COUNTKEYSINSLOT slot
CLUSTER GETKEYSINSLOT slot count
CLUSTER INFO
CLUSTER KEYSLOT key
CLUSTER LINKS
CLUSTER MYID
CLUSTER NODES
CLUSTER REPLICAS node-id
CLUSTER SHARDS
CLUSTER SLAVES node-id
CLUSTER SLOTS
CONFIG GET parameter
CONFIG RESETSTAT
CONFIG SET parameter value
DEBUG OBJECT key
DEBUG SEGFAULT
DEBUG SLEEP seconds
FAILOVER [TO host port [FORCE]] [ABORT] [TIMEOUT milliseconds]
FUNCTION DUMP
FUNCTION FLUSH [ASYNC|SYNC]
FUNCTION LIST [LIBRARYNAME pattern] [WITHCODE]
FUNCTION LOAD [REPLACE] function-code
FUNCTION RESTORE serialized-payload [FLUSH]
FUNCTION STATS
LATENCY DOCTOR
LATENCY GRAPH event
LATENCY HISTOGRAM [command [command ...]]
LATENCY HISTORY event
LATENCY LATEST
LATENCY RESET [event [event ...]]
MODULE LIST
MODULE LOAD path [arg [arg ...]]
MODULE UNLOAD name
MONITOR
PFDEBUG
PFSELFTEST
PSYNC replicationid offset
REPLCONF
REPLICAOF host port
RESET
SAVE
SHUTDOWN [NOSAVE|SAVE] [NOW] [FORCE] [ABORT]
SLAVEOF host port
SLOWLOG GET [count]
SLOWLOG LEN
SLOWLOG RESET
SYNC
`)

var readCommandUsage = parseCommandUsage(`
ARCOUNT key
ARGET key index
ARGETRANGE key start end
ARINFO key [FULL]
ARLASTITEMS key count
ARLEN key
ARNEXT key
ARSCAN key start end [LIMIT limit]
ARGREP key start end <EXACT string | MATCH string | GLOB pattern | RE pattern> [AND|OR|LIMIT limit|WITHVALUES|NOCASE]
AUTH password
BITCOUNT key [start end [BYTE|BIT]]
BITFIELD_RO key [GET encoding offset [GET encoding offset ...]]
BITPOS key bit [start end [BYTE|BIT]]
COMMAND COUNT
COMMAND DOCS [command-name [command-name ...]]
COMMAND GETKEYS command [arg [arg ...]]
COMMAND INFO command-name [command-name ...]
COMMAND LIST [FILTERBY MODULE name|ACLCAT category|PATTERN pattern] [MODULE name] [ACLCAT category] [PATTERN pattern]
DBSIZE
DUMP key
ECHO message
EVAL_RO script numkeys key [key ...] arg [arg ...]
EVALSHA_RO sha1 numkeys key [key ...] arg [arg ...]
EXISTS key [key ...]
EXPIRETIME key
FCALL_RO function numkeys key [key ...] arg [arg ...]
GEODIST key member1 member2 [M|KM|FT|MI]
GEOHASH key [member [member ...]]
GEORADIUS_RO key longitude latitude radius M|KM|FT|MI [WITHCOORD] [WITHDIST] [WITHHASH] [COUNT count [ANY]] [ASC|DESC]
GEOPOS key [member [member ...]]
GEOSEARCH key FROMMEMBER member|FROMLONLAT longitude latitude BYRADIUS radius M|KM|FT|MI|BYBOX width height M|KM|FT|MI [ASC|DESC] [COUNT count [ANY]] [WITHCOORD] [WITHDIST] [WITHHASH]
GET key
GETBIT key offset
GETRANGE key start end
HELLO [protover [AUTH username password] [SETNAME clientname]]
HEXISTS key field
HGET key field
HGETALL key
HKEYS key
HLEN key
HMGET key field [field ...]
HRANDFIELD key [count [WITHVALUES]]
HSCAN key cursor [MATCH pattern] [COUNT count] [NOVALUES]
HSTRLEN key field
HVALS key
INFO [section]
KEYS pattern
LASTSAVE
LCS key1 key2 [LEN] [IDX] [MINMATCHLEN min-match-len] [WITHMATCHLEN]
LINDEX key index
LLEN key
LOLWUT [VERSION version [N additional-args]]
LPOS key element [RANK rank] [COUNT num-matches [MAXLEN len]]
LRANGE key start stop
MEMORY DOCTOR
MEMORY HELP
MEMORY MALLOC-STATS
MEMORY STATS
MEMORY USAGE key [SAMPLES count]
MGET key [key ...]
MULTI
OBJECT ENCODING key
OBJECT FREQ key
OBJECT IDLETIME key
OBJECT REFCOUNT key
PEXPIRETIME key
PING [message]
PTTL key
PUBSUB CHANNELS [pattern]
PUBSUB NUMPAT
PUBSUB NUMSUB [channel [channel ...]]
PUBSUB SHARDCHANNELS [pattern]
PUBSUB SHARDNUMSUB [shardchannel [shardchannel ...]]
RANDOMKEY
ROLE
SCAN cursor [MATCH pattern] [COUNT count] [TYPE type]
SCARD key
SDIFF key [key ...]
SELECT index
SINTER key [key ...]
SINTERCARD numkeys key [key ...] [LIMIT count]
SISMEMBER key member
SMEMBERS key
SMISMEMBER key member [member ...]
SORT_RO key [BY pattern] [LIMIT offset count] [GET pattern [GET pattern ...]] [ASC|DESC] [ALPHA]
SRANDMEMBER key [count]
SSCAN key cursor [MATCH pattern] [COUNT count]
STRLEN key
SUNION key [key ...]
TIME
TS.GET key [LATEST]
TS.INFO key [DEBUG]
TS.QUERYINDEX filter [filter ...]
TS.RANGE key fromTimestamp toTimestamp [LATEST] [FILTER_BY_TS timestamp ...] [FILTER_BY_VALUE min max] [COUNT count] [ALIGN align] [AGGREGATION aggregator bucketDuration]
TS.REVRANGE key fromTimestamp toTimestamp [LATEST] [FILTER_BY_TS timestamp ...] [FILTER_BY_VALUE min max] [COUNT count] [ALIGN align] [AGGREGATION aggregator bucketDuration]
TTL key
TYPE key
UNWATCH
VCARD key
VDIM key
VEMB key element [RAW]
VGETATTR key element
VINFO key
VISMEMBER key element
VLINKS key element [WITHSCORES]
VRANDMEMBER key [count]
VRANGE key start end [count]
VSIM key (ELE element | FP32 vector | VALUES num values...) [WITHSCORES] [WITHATTRIBS] [COUNT num]
WATCH key [key ...]
XINFO CONSUMERS key groupname
XINFO GROUPS key
XINFO STREAM key [FULL [COUNT count]]
XLEN key
XPENDING key group [[IDLE min-idle-time] start end count [consumer]]
XRANGE key start end [COUNT count]
XREAD [COUNT count] [BLOCK milliseconds] STREAMS key [key ...] id [id ...]
XREVRANGE key end start [COUNT count]
ZCARD key
ZCOUNT key min max
ZDIFF numkeys key [key ...] [WITHSCORES]
ZINTER numkeys key [key ...] [WEIGHTS weight [weight ...]] [AGGREGATE SUM|MIN|MAX] [WITHSCORES]
ZINTERCARD numkeys key [key ...] [LIMIT count]
ZLEXCOUNT key min max
ZMSCORE key member [member ...]
ZRANDMEMBER key [count [WITHSCORES]]
ZRANGE key start stop [BYSCORE|BYLEX] [REV] [LIMIT offset count] [WITHSCORES]
ZRANGEBYLEX key min max [LIMIT offset count]
ZRANGEBYSCORE key min max [WITHSCORES] [LIMIT offset count]
ZRANK key member [WITHSCORE]
ZREVRANGE key start stop [WITHSCORES]
ZREVRANGEBYLEX key max min [LIMIT offset count]
ZREVRANGEBYSCORE key max min [WITHSCORES] [LIMIT offset count]
ZREVRANK key member [WITHSCORE]
ZSCAN key cursor [MATCH pattern] [COUNT count]
ZSCORE key member
ZUNION numkeys key [key ...] [WEIGHTS weight [weight ...]] [AGGREGATE SUM|MIN|MAX] [WITHSCORES]
`)

var writeCommandUsage = parseCommandUsage(`
APPEND key value
ARDEL key index [index ...]
ARINSERT key index value [value ...]
ARMSET key index value [index value ...]
ARRING key size value [value ...]
ARSEEK key index
ARSET key index value [index value ...]
BITFIELD key [GET encoding offset] [SET encoding offset value] [INCRBY encoding offset increment] [OVERFLOW WRAP|SAT|FAIL]
BITOP operation destkey key [key ...]
BLMOVE source destination LEFT|RIGHT LEFT|RIGHT timeout
BLPOP key [key ...] timeout
BRPOP key [key ...] timeout
BRPOPLPUSH source destination timeout
BZPOPMAX key [key ...] timeout
BZPOPMIN key [key ...] timeout
COPY source destination [DB destination-db] [REPLACE]
DECR key
DECRBY key decrement
DEL key [key ...]
EVAL script numkeys key [key ...] arg [arg ...]
EVALSHA sha1 numkeys key [key ...] arg [arg ...]
EXPIRE key seconds [NX|XX|GT|LT]
EXPIREAT key unix-time-seconds [NX|XX|GT|LT]
FLUSHALL [ASYNC|SYNC]
FLUSHDB [ASYNC|SYNC]
GEOADD key [NX|XX] [CH] longitude latitude member [longitude latitude member ...]
GEORADIUS key longitude latitude radius M|KM|FT|MI [WITHCOORD] [WITHDIST] [WITHHASH] [COUNT count [ANY]] [ASC|DESC] [STORE key] [STOREDIST key]
GEOSEARCHSTORE destination source [FROMMEMBER member|FROMLONLAT longitude latitude] [BYRADIUS radius M|KM|FT|MI|BYBOX width height M|KM|FT|MI] [ASC|DESC] [COUNT count [ANY]] [STOREDIST]
GETDEL key
GETEX key [EX seconds|PX milliseconds|EXAT unix-time-seconds|PXAT unix-time-milliseconds|PERSIST]
GETSET key value
HDEL key field [field ...]
HEXPIRE key seconds [NX|XX|GT|LT] FIELDS numfields field [field ...]
HEXPIREAT key unix-time-seconds [NX|XX|GT|LT] FIELDS numfields field [field ...]
HGETDEL key FIELDS numfields field [field ...]
HGETEX key [EX seconds|PX milliseconds|EXAT unix-time-seconds|PXAT unix-time-milliseconds|PERSIST] FIELDS numfields field [field ...]
HINCRBY key field increment
HINCRBYFLOAT key field increment
HMSET key field value [field value ...]
HPEXPIRE key milliseconds [NX|XX|GT|LT] FIELDS numfields field [field ...]
HPEXPIREAT key unix-time-milliseconds [NX|XX|GT|LT] FIELDS numfields field [field ...]
HPERSIST key FIELDS numfields field [field ...]
HSET key field value [field value ...]
HSETEX key seconds [KEEPTTL] [FX] FIELDS numfields field value [field value ...]
HSETNX key field value
INCR key
INCRBY key increment
INCRBYFLOAT key increment
LINSERT key BEFORE|AFTER pivot element
LMPOP numkeys key [key ...] LEFT|RIGHT [COUNT count]
LMOVE source destination LEFT|RIGHT LEFT|RIGHT
LPOP key [count]
LPUSH key element [element ...]
LPUSHX key element [element ...]
LREM key count element
LSET key index element
LTRIM key start stop
MIGRATE host port key destination-db timeout [COPY] [REPLACE] [AUTH password] [AUTH2 username password] [KEYS key [key ...]]
MOVE key db
MSET key value [key value ...]
MSETNX key value [key value ...]
PERSIST key
PEXPIRE key milliseconds [NX|XX|GT|LT]
PEXPIREAT key unix-time-milliseconds [NX|XX|GT|LT]
PSETEX key milliseconds value
PUBLISH channel message
RENAME key newkey
RENAMENX key newkey
RESTORE key ttl serialized-value [REPLACE] [ABSTTL] [IDLETIME seconds] [FREQ frequency]
RPOP key [count]
RPOPLPUSH source destination
RPUSH key element [element ...]
RPUSHX key element [element ...]
SADD key member [member ...]
SCRIPT EXISTS sha1 [sha1 ...]
SCRIPT FLUSH [ASYNC|SYNC]
SCRIPT KILL
SCRIPT LOAD script [script ...]
SCRIPT STATS
SDIFFSTORE destination key [key ...]
SET key value [EX seconds|PX milliseconds|EXAT unix-time-seconds|PXAT unix-time-milliseconds|KEEPTTL] [NX|XX] [GET]
SETBIT key offset value
SETEX key seconds value
SETNX key value
SETRANGE key offset value
SINTERSTORE destination key [key ...]
SMOVE source destination member
SORT key [BY pattern] [LIMIT offset count] [GET pattern [GET pattern ...]] [ASC|DESC] [ALPHA] [STORE destination]
SPUBLISH shardchannel message
SPOP key [count]
SREM key member [member ...]
SUNIONSTORE destination key [key ...]
SWAPDB index1 index2
TS.ADD key timestamp value [RETENTION retentionPeriod] [ENCODING <UNCOMPRESSED|COMPRESSED>] [CHUNK_SIZE size] [ON_DUPLICATE policy] [LABELS label value ...]
TS.ALTER key [RETENTION retentionPeriod] [CHUNK_SIZE size] [DUPLICATE_POLICY policy] [LABELS label value ...]
TS.CREATE key [RETENTION retentionPeriod] [ENCODING <UNCOMPRESSED|COMPRESSED>] [CHUNK_SIZE size] [DUPLICATE_POLICY policy] [LABELS label value ...]
TS.CREATERULE sourceKey destKey AGGREGATE aggregator bucketDuration [alignTimestamp]
TS.DECRBY key value [TIMESTAMP timestamp] [RETENTION retentionPeriod] [UNCOMPRESSED] [CHUNK_SIZE size] [LABELS label value ...]
TS.DEL key fromTimestamp toTimestamp
TS.DELETERULE sourceKey destKey
TS.INCRBY key value [TIMESTAMP timestamp] [RETENTION retentionPeriod] [UNCOMPRESSED] [CHUNK_SIZE size] [LABELS label value ...]
TS.MADD key timestamp value [key timestamp value ...]
UNLINK key [key ...]
VADD key [REDUCE dim] (FP32 vector | VALUES num values...) element [CAS] [NOQUANT|BIN|Q8] [EF build-exploration-factor] [SETATTR attributes] [M numlinks]
VREM key element [element ...]
VSETATTR key element attributes
WAIT numreplicas timeout
XACK key group id [id ...]
XADD key [NOMKSTREAM] [MAXLEN|MINID [=|~] threshold [LIMIT count]] <*|id> field value [field value ...]
XAUTOCLAIM key group consumer min-idle-time start [COUNT count] [JUSTID]
XCLAIM key group consumer min-idle-time id [id ...] [IDLE ms] [TIME ms-unix-time] [RETRYCOUNT count] [FORCE] [JUSTID]
XDEL key id [id ...]
XGROUP CREATE key group id|$ [MKSTREAM] [ENTRIESREAD entries-read]
XGROUP CREATECONSUMER key group consumer
XGROUP DELCONSUMER key group consumer
XGROUP DELGROUP key group
XGROUP DESTROY key group
XGROUP SETID key group id|$ [ENTRIESREAD entries-read]
XREADGROUP GROUP group consumer [COUNT count] [BLOCK milliseconds] [NOACK] STREAMS key [key ...] id [id ...]
XSETID key group id|$ [ENTRIESADDED entries-added] [MAXDELETEDID max-deleted-id]
XTRIM key MAXLEN|MINID [=|~] threshold [LIMIT count]
ZADD key [NX|XX] [GT|LT] [CH] [INCR] score member [score member ...]
ZDIFFSTORE destination numkeys key [key ...]
ZINCRBY key increment member
ZINTERSTORE destination numkeys key [key ...] [WEIGHTS weight [weight ...]] [AGGREGATE SUM|MIN|MAX]
ZMPOP numkeys key [key ...] MIN|MAX [COUNT count]
ZPOPMAX key [count]
ZPOPMIN key [count]
ZRANGESTORE dst src min max [BYSCORE|BYLEX] [REV] [LIMIT offset count]
ZREM key member [member ...]
ZREMRANGEBYLEX key min max
ZREMRANGEBYRANK key start stop
ZREMRANGEBYSCORE key min max
ZUNIONSTORE destination numkeys key [key ...] [WEIGHTS weight [weight ...]] [AGGREGATE SUM|MIN|MAX]
`)

// usageWord matches one word of a command name: the command itself and, for
// container commands, the subcommand. The first word it does not match starts
// the arguments (a lower-case placeholder, an optional "[...]" group, ...).
var usageWord = regexp.MustCompile(`^[A-Z][A-Z0-9._-]*$`)

// commandUsage is one parsed line of the tables above.
type commandUsage struct {
	command string // command with its subcommand, e.g. "CONFIG SET"
	args    string // argument part, "" for a command without arguments
}

// parseCommandUsage splits every line of a usage table at the first argument.
// A line it cannot split (no leading command word) is a typo in the table and
// must fail loudly at start-up rather than vanish from the completion.
func parseCommandUsage(table string) []commandUsage {
	lines := []commandUsage{}
	for _, line := range strings.Split(strings.TrimSpace(table), "\n") {
		words := strings.Fields(line)
		if len(words) == 0 {
			continue
		}
		n := 0
		for n < len(words) && usageWord.MatchString(words[n]) {
			n++
		}
		if n == 0 {
			panic("redis usage line without a command: " + line)
		}
		lines = append(lines, commandUsage{command: strings.Join(words[:n], " "), args: strings.Join(words[n:], " ")})
	}
	return lines
}

// commandUsageTables lists the tables with the kind each one documents.
var commandUsageTables = []struct {
	kind  CommandKind
	lines []commandUsage
}{
	{CommandAdmin, adminCommandUsage},
	{CommandRead, readCommandUsage},
	{CommandWrite, writeCommandUsage},
}
