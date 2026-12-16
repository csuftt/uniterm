package main

import (
	"database/sql"
	"fmt"
	"os/exec"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/ys-ll/uniterm/backend/database"
	"github.com/ys-ll/uniterm/backend/database/jdbcbridge"
	"github.com/ys-ll/uniterm/backend/log"
	"github.com/ys-ll/uniterm/backend/session"
	"github.com/ys-ll/uniterm/backend/store"
)

// ── Database methods ──

// LogMessage is a diagnostic hook: the frontend calls it at each step of the
// table-open mount chain so a freeze can be pinpointed in uniterm.log. It is a
// no-op sink (returns nil) and does not affect application logic.
func (a *App) LogMessage(msg string) error {
	log.Writef("[FE] %s", msg)
	return nil
}

func (a *App) dbSession(sessionID string) (*session.DatabaseSession, error) {
	s, ok := a.sessionManager.Get(sessionID)
	if !ok {
		log.Writef("[dbSession] session not found: %s", sessionID)
		return nil, fmt.Errorf("session not found: %s", sessionID)
	}
	ds, ok := s.(*session.DatabaseSession)
	if !ok {
		log.Writef("[dbSession] session is not a database session: %s (type=%s)", sessionID, s.Type())
		return nil, fmt.Errorf("session is not a database session: %s", sessionID)
	}
	return ds, nil
}

func (a *App) dbProvider(sessionID string) (*session.DatabaseSession, database.Provider, error) {
	ds, err := a.dbSession(sessionID)
	if err != nil {
		return nil, nil, err
	}
	p, err := database.NewProvider(ds.DBType())
	if err != nil {
		return nil, nil, err
	}
	if database.IsJDBCPluginType(ds.DBType()) {
		// The dialect preset is per-connection; resolve it from the open
		// handle so quoting/schema discovery match the target database.
		p, err = database.NewJDBCProviderFor(ds.DBType(), ds.DB())
		if err != nil {
			return nil, nil, err
		}
	}
	return ds, p, nil
}

// errDBReadOnly is returned by every write binding when the session was
// opened with the dbReadonly connection option.
var errDBReadOnly = fmt.Errorf("connection is read-only")

// requireWritableSession refuses write operations on sessions opened with
// the dbReadonly connection option. It covers the structured write bindings
// of every database flavor (rows, schema, Mongo, Redis, ES); free-form SQL
// additionally runs database.CheckReadOnlySQL in the execute bindings.
func (a *App) requireWritableSession(sessionID string) error {
	s, ok := a.sessionManager.Get(sessionID)
	if !ok {
		return fmt.Errorf("session not found: %s", sessionID)
	}
	if ro, ok := s.(session.ReadonlySession); ok && ro.Readonly() {
		return errDBReadOnly
	}
	return nil
}

// esRestWriteFragments are the REST path fragments that mutate index/doc
// state even under POST; any other POST (search, analytics) stays allowed.
var esRestWriteFragments = []string{
	"_bulk", "_doc", "_create", "_update", "_delete_by_query", "_update_by_query",
	"_reindex", "_clone", "_split", "_shrink", "_rollover",
}

// checkEsRestReadonly gates the ES tab's generic REST console: GET is always
// fine, PUT/DELETE change state and are refused, POST is refused only for
// the known write endpoints.
func (a *App) checkEsRestReadonly(sessionID, method, path string) error {
	if err := a.requireWritableSession(sessionID); err != nil {
		return err
	}
	switch strings.ToUpper(method) {
	case "GET":
		return nil
	case "POST":
		lower := strings.ToLower(path)
		for _, frag := range esRestWriteFragments {
			if strings.Contains(lower, frag) {
				return errDBReadOnly
			}
		}
		return nil
	}
	return errDBReadOnly // PUT / DELETE
}

func (a *App) GetDatabases(sessionID string) ([]string, error) {
	ds, p, err := a.dbProvider(sessionID)
	if err != nil {
		return nil, err
	}
	dbs, err := p.GetDatabases(ds.DB())
	if err != nil {
		log.Writef("[GetDatabases] failed: %v", err)
	}
	return dbs, err
}

// GetSchemas lists the inner schemas of a database for dialects that have
// them (SQL Server, PostgreSQL); empty for schema-less dialects.
func (a *App) GetSchemas(sessionID string, dbName string) ([]string, error) {
	ds, p, err := a.dbProvider(sessionID)
	if err != nil {
		return nil, err
	}
	schemas, err := p.GetSchemas(ds.DBFor(dbName), dbName)
	if err != nil {
		log.Writef("[GetSchemas] db=%s failed: %v", dbName, err)
	}
	return schemas, err
}

func (a *App) GetTables(sessionID string, dbName string) ([]database.TableInfo, error) {
	ds, p, err := a.dbProvider(sessionID)
	if err != nil {
		return nil, err
	}
	tables, err := p.GetTables(ds.DBFor(dbName), dbName)
	if err != nil {
		log.Writef("[GetTables] failed: %v", err)
		return nil, err
	}
	sort.Slice(tables, func(i, j int) bool {
		return tables[i].Name < tables[j].Name
	})
	return tables, nil
}

// GetTablePage returns one ordered page of the tree's table list plus the total
// number of tables. The frontend tree uses it for immersive "load more"
// scrolling so a schema with hundreds of thousands of tables is never
// materialized at once; a non-empty query filters by table name (LIKE) for both
// arbitrary-offset jump loading and full-schema search.
func (a *App) GetTablePage(sessionID string, dbName string, query string, offset int, limit int) ([]database.TableInfo, int, error) {
	ds, p, err := a.dbProvider(sessionID)
	if err != nil {
		return nil, 0, err
	}
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 || limit > 20000 {
		limit = 200
	}
	infos, total, err := p.GetTablePage(ds.DBFor(dbName), dbName, query, offset, limit)
	if err != nil {
		log.Writef("[GetTablePage] db=%s query=%q offset=%d limit=%d failed: %v", dbName, query, offset, limit, err)
		return nil, 0, err
	}
	return infos, total, nil
}

func (a *App) GetTableSchema(sessionID string, dbName string, tableName string) (*database.SchemaResult, error) {
	ds, p, err := a.dbProvider(sessionID)
	if err != nil {
		return nil, err
	}
	start := time.Now()
	res, err := p.GetTableSchema(ds.DBFor(dbName), dbName, tableName)
	log.Writef("[GetTableSchema] db=%s table=%s took=%v err=%v", dbName, tableName, time.Since(start), err)
	return res, err
}

func (a *App) CreateDatabase(sessionID string, dbName string) error {
	if err := a.requireWritableSession(sessionID); err != nil {
		return err
	}
	ds, p, err := a.dbProvider(sessionID)
	if err != nil {
		return err
	}
	return p.CreateDatabase(ds.DBFor(dbName), dbName)
}

func (a *App) DropDatabase(sessionID string, dbName string) error {
	if err := a.requireWritableSession(sessionID); err != nil {
		return err
	}
	ds, p, err := a.dbProvider(sessionID)
	if err != nil {
		return err
	}
	return p.DropDatabase(ds.DBFor(dbName), dbName)
}

// schemaDropper is implemented by providers that manage schemas inside a
// database (SQL Server's composite "db.schema" tree nodes).
type schemaDropper interface {
	DropSchema(db *sql.DB, dbName string) error
}

// DropSchema drops the schema part of a composite node name. Providers
// without a schema concept report unsupported.
func (a *App) DropSchema(sessionID string, dbName string) error {
	if err := a.requireWritableSession(sessionID); err != nil {
		return err
	}
	ds, p, err := a.dbProvider(sessionID)
	if err != nil {
		return err
	}
	sp, ok := p.(schemaDropper)
	if !ok {
		return fmt.Errorf("schema management not supported for %s", ds.DBType())
	}
	return sp.DropSchema(ds.DBFor(dbName), dbName)
}

func (a *App) CreateTable(sessionID string, dbName string, tableName string) error {
	if err := a.requireWritableSession(sessionID); err != nil {
		return err
	}
	ds, p, err := a.dbProvider(sessionID)
	if err != nil {
		return err
	}
	return p.CreateTable(ds.DBFor(dbName), dbName, tableName)
}

func (a *App) DropTable(sessionID string, dbName string, tableName string) error {
	if err := a.requireWritableSession(sessionID); err != nil {
		return err
	}
	ds, p, err := a.dbProvider(sessionID)
	if err != nil {
		return err
	}
	return p.DropTable(ds.DBFor(dbName), dbName, tableName)
}

func (a *App) DropView(sessionID string, dbName string, viewName string) error {
	if err := a.requireWritableSession(sessionID); err != nil {
		return err
	}
	ds, p, err := a.dbProvider(sessionID)
	if err != nil {
		return err
	}
	return p.DropView(ds.DBFor(dbName), dbName, viewName)
}

func (a *App) TruncateTable(sessionID string, dbName string, tableName string) error {
	if err := a.requireWritableSession(sessionID); err != nil {
		return err
	}
	ds, p, err := a.dbProvider(sessionID)
	if err != nil {
		return err
	}
	return p.TruncateTable(ds.DBFor(dbName), dbName, tableName)
}

func (a *App) ExecuteQuery(sessionID string, dbName string, sql string) (*database.QueryResult, error) {
	// NOTE: no blanket requireWritableSession here — reads must pass on a
	// read-only session; ds.Readonly() + CheckReadOnlySQL below only refuse
	// statements carrying write keywords.
	ds, p, err := a.dbProvider(sessionID)
	if err != nil {
		return nil, err
	}
	if ds.Readonly() {
		if err := database.CheckReadOnlySQL(sql); err != nil {
			return nil, err
		}
	}
	return database.ExecuteQuery(p, ds.DBFor(dbName), dbName, sql)
}

// ExecuteQuerySorted is ExecuteQuery with the DataGrip-style column sort of
// the result grid: the statement's top-level ORDER BY is replaced (or the
// clause is inserted before a trailing limit / appended) so the engine sorts
// by the clicked column, then everything re-runs under the same read-only
// and auto-limit rules. The original sql text is never sent to the wire.
func (a *App) ExecuteQuerySorted(sessionID string, dbName string, sql string, column string, desc bool) (*database.QueryResult, error) {
	ds, p, err := a.dbProvider(sessionID)
	if err != nil {
		return nil, err
	}
	if ds.Readonly() {
		if err := database.CheckReadOnlySQL(sql); err != nil {
			return nil, err
		}
	}
	return database.ExecuteQuerySorted(p, ds.DBFor(dbName), dbName, sql, column, desc)
}

func (a *App) ExecuteStatement(sessionID string, dbName string, sql string) (*database.ExecResult, error) {
	// See ExecuteQuery: reads pass, only write-keyword statements are refused.
	ds, p, err := a.dbProvider(sessionID)
	if err != nil {
		return nil, err
	}
	if ds.Readonly() {
		if err := database.CheckReadOnlySQL(sql); err != nil {
			return nil, err
		}
	}
	return database.ExecuteStatement(p, ds.DBFor(dbName), dbName, sql)
}

func (a *App) DBDefaultTableQuery(sessionID string, dbName string, tableName string, limit int, offset int) (string, error) {
	log.Writef("[DBDefaultTableQuery] db=%s table=%s entered", dbName, tableName)
	ds, p, err := a.dbProvider(sessionID)
	if err != nil {
		log.Writef("[DBDefaultTableQuery] db=%s table=%s provider err=%v", dbName, tableName, err)
		return "", err
	}
	if limit <= 0 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	// Aggregate-state columns (ClickHouse AggregateFunction) fail to decode in
	// a plain SELECT *; swap in an explicit finalizeAggregation list when the
	// provider supports it. Lookup failure keeps the plain query.
	query := p.Dialect().DefaultTableQuery(dbName, tableName, limit, offset)
	if rw, ok := p.(database.AggregateStateRewriter); ok {
		query = rw.DefaultTableQueryWithList(dbName, tableName, rw.BrowseSelectList(ds.DBFor(dbName), dbName, tableName), limit, offset)
	}
	log.Writef("[DBDefaultTableQuery] db=%s table=%s done", dbName, tableName)
	return query, nil
}

func (a *App) DBPagedTableQuery(sessionID string, dbName string, tableName string, limit int, offset int) (string, error) {
	ds, p, err := a.dbProvider(sessionID)
	if err != nil {
		return "", err
	}
	query := p.Dialect().PagedTableQuery(dbName, tableName, limit, offset)
	if rw, ok := p.(database.AggregateStateRewriter); ok {
		query = rw.PagedTableQueryWithList(dbName, tableName, rw.BrowseSelectList(ds.DBFor(dbName), dbName, tableName), limit, offset)
	}
	return query, nil
}

func (a *App) ExecuteSQLScript(sessionID string, dbName string, script string) (*database.ScriptResult, error) {
	// See ExecuteQuery: reads pass, only write-keyword statements are refused.
	ds, p, err := a.dbProvider(sessionID)
	if err != nil {
		return nil, err
	}
	if ds.Readonly() {
		if err := database.CheckReadOnlySQL(script); err != nil {
			return nil, err
		}
	}
	return database.ExecuteScript(p, ds.DBFor(dbName), dbName, script)
}

func (a *App) DumpTable(sessionID string, dbName string, tableName string, withStructure bool, withData bool) (string, error) {
	ds, p, err := a.dbProvider(sessionID)
	if err != nil {
		return "", err
	}
	return p.DumpTable(ds.DBFor(dbName), dbName, tableName, database.DumpOptions{Structure: withStructure, Data: withData})
}

// GenerateDDL renders CREATE statements for a table, or for every table of a
// database/schema when tableName is empty (the tree's SQL generator). Read-only
// friendly: it never mutates anything.
func (a *App) GenerateDDL(sessionID string, dbName string, tableName string, options database.DDLGenOptions) (string, error) {
	ds, p, err := a.dbProvider(sessionID)
	if err != nil {
		return "", err
	}
	return database.GenerateDDL(p, ds.DBFor(dbName), dbName, tableName, options)
}

func (a *App) CopyTable(sessionID string, dbName string, tableName string, newTableName string) error {
	if err := a.requireWritableSession(sessionID); err != nil {
		return err
	}
	ds, p, err := a.dbProvider(sessionID)
	if err != nil {
		return err
	}
	return p.CopyTable(ds.DBFor(dbName), dbName, tableName, newTableName)
}

func (a *App) DBInsertRow(sessionID string, dbName string, tableName string, values map[string]any) error {
	if err := a.requireWritableSession(sessionID); err != nil {
		return err
	}
	ds, p, err := a.dbProvider(sessionID)
	if err != nil {
		return err
	}
	db := ds.DBFor(dbName)
	d := p.Dialect()
	sql, args, err := d.BuildInsert(db, dbName, tableName, values)
	if err != nil {
		return err
	}
	return database.ExecViaDialect(db, dbName, d, sql, args)
}

func (a *App) DBUpdateRow(sessionID string, dbName string, tableName string, set map[string]any, where map[string]any) error {
	if err := a.requireWritableSession(sessionID); err != nil {
		return err
	}
	ds, p, err := a.dbProvider(sessionID)
	if err != nil {
		return err
	}
	db := ds.DBFor(dbName)
	d := p.Dialect()
	sql, args, err := d.BuildUpdate(db, dbName, tableName, set, where)
	if err != nil {
		return err
	}
	return database.ExecViaDialect(db, dbName, d, sql, args)
}

func (a *App) DBDeleteRow(sessionID string, dbName string, tableName string, where map[string]any) error {
	if err := a.requireWritableSession(sessionID); err != nil {
		return err
	}
	ds, p, err := a.dbProvider(sessionID)
	if err != nil {
		return err
	}
	db := ds.DBFor(dbName)
	d := p.Dialect()
	sql, args, err := d.BuildDelete(db, dbName, tableName, where)
	if err != nil {
		return err
	}
	return database.ExecViaDialect(db, dbName, d, sql, args)
}

func (a *App) DBBrowseTable(sessionID, dbName, tableName string, options database.BrowseOptions) (*database.QueryResult, error) {
	log.Writef("[DBBrowseTable] ENTER db=%s table=%s filter=%d sort=%d limit=%d offset=%d", dbName, tableName, len(options.Filters), len(options.Sorts), options.Limit, options.Offset)
	ds, p, err := a.dbProvider(sessionID)
	if err != nil {
		log.Writef("[DBBrowseTable] db=%s table=%s provider err=%v", dbName, tableName, err)
		return nil, err
	}
	start := time.Now()
	res, err := database.BrowseTable(p, ds.DBFor(dbName), dbName, tableName, options)
	log.Writef("[DBBrowseTable] EXIT db=%s table=%s rows=%d took=%v err=%v",
		dbName, tableName,
		func() int {
			if res != nil {
				return len(res.Rows)
			}
			return -1
		}(), time.Since(start), err)
	return res, err
}

func (a *App) DBUpdateRowsAtomic(sessionID, dbName, tableName string, updates []database.RowUpdate) error {
	if err := a.requireWritableSession(sessionID); err != nil {
		return err
	}
	ds, p, err := a.dbProvider(sessionID)
	if err != nil {
		return err
	}
	return database.UpdateRowsAtomic(p, ds.DBFor(dbName), dbName, tableName, updates)
}

func (a *App) DBPreviewCSV(path string) (*database.CSVPreview, error) {
	path, err := a.confineLocalPath(path)
	if err != nil {
		return nil, err
	}
	return database.PreviewCSV(path)
}

func (a *App) DBImportCSV(sessionID, dbName, tableName, path string, mapping []database.CSVColumnMapping) (int, error) {
	if err := a.requireWritableSession(sessionID); err != nil {
		return 0, err
	}
	path, err := a.confineLocalPath(path)
	if err != nil {
		return 0, err
	}
	ds, p, err := a.dbProvider(sessionID)
	if err != nil {
		return 0, err
	}
	return database.ImportCSV(p, ds.DBFor(dbName), dbName, tableName, path, mapping)
}

func (a *App) AddColumn(sessionID string, dbName string, tableName string, col database.ColumnDef) error {
	if err := a.requireWritableSession(sessionID); err != nil {
		return err
	}
	ds, p, err := a.dbProvider(sessionID)
	if err != nil {
		return err
	}
	return p.AddColumn(ds.DBFor(dbName), dbName, tableName, col)
}

func (a *App) ModifyColumn(sessionID string, dbName string, tableName string, col database.ColumnDef) error {
	if err := a.requireWritableSession(sessionID); err != nil {
		return err
	}
	ds, p, err := a.dbProvider(sessionID)
	if err != nil {
		return err
	}
	return p.ModifyColumn(ds.DBFor(dbName), dbName, tableName, col)
}

func (a *App) DropColumn(sessionID string, dbName string, tableName string, colName string) error {
	if err := a.requireWritableSession(sessionID); err != nil {
		return err
	}
	ds, p, err := a.dbProvider(sessionID)
	if err != nil {
		return err
	}
	return p.DropColumn(ds.DBFor(dbName), dbName, tableName, colName)
}

func (a *App) AddIndex(sessionID string, dbName string, tableName string, idx database.IndexDef) error {
	if err := a.requireWritableSession(sessionID); err != nil {
		return err
	}
	ds, p, err := a.dbProvider(sessionID)
	if err != nil {
		return err
	}
	return p.AddIndex(ds.DBFor(dbName), dbName, tableName, idx)
}

func (a *App) DropIndexOp(sessionID string, dbName string, tableName string, idxName string, isPrimary bool, autoIncCols []string) error {
	if err := a.requireWritableSession(sessionID); err != nil {
		return err
	}
	ds, p, err := a.dbProvider(sessionID)
	if err != nil {
		return err
	}
	return p.DropIndex(ds.DBFor(dbName), dbName, tableName, idxName, isPrimary, autoIncCols)
}

func (a *App) GetDBCapabilities(sessionID string) (database.DBCapabilities, error) {
	_, p, err := a.dbProvider(sessionID)
	if err != nil {
		return nil, err
	}
	return database.MergeCapabilities(p.Dialect().GetCapabilities()), nil
}

// ── Redis methods ──

func (a *App) redisSession(sessionID string) (*session.RedisSession, error) {
	s, ok := a.sessionManager.Get(sessionID)
	if !ok {
		return nil, fmt.Errorf("session not found: %s", sessionID)
	}
	rs, ok := s.(*session.RedisSession)
	if !ok {
		return nil, fmt.Errorf("session is not a redis session: %s (type=%s)", sessionID, s.Type())
	}
	return rs, nil
}

func (a *App) RedisPing(sessionID string) error {
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return err
	}
	return rs.Ping()
}

func (a *App) RedisSwitchDB(sessionID string, idx int) error {
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return err
	}
	return rs.SwitchDB(idx)
}

func (a *App) RedisScanKeys(sessionID string, pattern string, cursor uint64, count int64) (*session.ScanResult, error) {
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return nil, err
	}
	return rs.ScanKeys(pattern, cursor, count)
}

// RedisScanAllKeys searches the whole keyspace for pattern and returns every
// match up to the cap (Another-Redis-Desktop-style search). The hard ceiling
// protects the connection; the client default is 10000.
func (a *App) RedisScanAllKeys(sessionID string, pattern string, maxKeys int64) (*session.ScanAllResult, error) {
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return nil, err
	}
	if maxKeys <= 0 || maxKeys > 50000 {
		maxKeys = 10000
	}
	return rs.ScanAllKeys(pattern, maxKeys)
}

// RedisServerInfo snapshots every node behind the session (per-master for
// cluster) with parsed INFO fields and per-db key stats.
func (a *App) RedisServerInfo(sessionID string) ([]session.RedisNodeInfo, error) {
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return nil, err
	}
	return rs.ServerInfo()
}

// RedisSlowLogGet returns the server's slow query log (every master in
// cluster mode, entries tagged with their node).
func (a *App) RedisSlowLogGet(sessionID string, count int64) ([]session.SlowLogEntry, error) {
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return nil, err
	}
	return rs.SlowLogGet(count)
}

// RedisExecute runs one console command on the session and returns its
// rendered reply. Connection-state commands are refused; on a read-only
// session only known read commands run.
func (a *App) RedisExecute(sessionID string, args []string) (*session.RedisReply, error) {
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return nil, err
	}
	reply, err := rs.Execute(args)
	if err != nil {
		return nil, err
	}
	return &reply, nil
}

// RedisCommandLog returns the session's recent command log — what the GUI
// and the console issued — oldest first.
func (a *App) RedisCommandLog(sessionID string) ([]session.LoggedCommand, error) {
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return nil, err
	}
	return rs.CommandLog(), nil
}

// RedisCommandCatalog lists every known Redis command with its kind and the
// argument hint where one exists; the console's completion uses it.
func (a *App) RedisCommandCatalog() []session.CommandInfo {
	return session.CommandCatalog()
}

// RedisScanCollection loads one page of a hash / list / set / zset value,
// with an optional glob pattern for the in-collection search — the value
// editor never loads a whole collection.
func (a *App) RedisScanCollection(sessionID, kind, key, pattern string, cursor int64, count int64) (*session.CollectionPage, error) {
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return nil, err
	}
	return rs.ScanCollection(kind, key, pattern, cursor, count)
}

// RedisHashSetMany writes several hash fields in one HSET.
func (a *App) RedisHashSetMany(sessionID, key string, pairs [][]string) error {
	if err := a.requireWritableSession(sessionID); err != nil {
		return err
	}
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return err
	}
	return rs.HashSetMany(key, pairs)
}

// RedisApplyListEdits saves the list editor's changes by index — LSET for
// edits, tombstone + LREM for removals, RPUSH for additions — so only the
// part the editor loaded is touched.
func (a *App) RedisApplyListEdits(sessionID, key string, sets []session.ListEdit, removed []int64, appends []string) error {
	if err := a.requireWritableSession(sessionID); err != nil {
		return err
	}
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return err
	}
	return rs.ApplyListEdits(key, sets, removed, appends)
}

// ── Redis stream methods ──

// RedisStreamRange loads one page of a stream's entries, oldest first.
func (a *App) RedisStreamRange(sessionID, key, start string, count int64) (*session.StreamPage, error) {
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return nil, err
	}
	return rs.StreamRange(key, start, count)
}

func (a *App) RedisStreamGroups(sessionID, key string) ([]session.StreamGroup, error) {
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return nil, err
	}
	return rs.StreamGroups(key)
}

func (a *App) RedisStreamConsumers(sessionID, key, group string) ([]session.StreamConsumer, error) {
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return nil, err
	}
	return rs.StreamConsumers(key, group)
}

// RedisStreamAdd appends an entry (id "" = auto).
func (a *App) RedisStreamAdd(sessionID, key, id string, fields []session.FieldEntry) (string, error) {
	if err := a.requireWritableSession(sessionID); err != nil {
		return "", err
	}
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return "", err
	}
	return rs.StreamAdd(key, id, fields)
}

// RedisStreamDeleteEntry removes one entry by ID.
func (a *App) RedisStreamDeleteEntry(sessionID, key, id string) error {
	if err := a.requireWritableSession(sessionID); err != nil {
		return err
	}
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return err
	}
	return rs.StreamDeleteEntry(key, id)
}

// RedisStreamGroupCreate creates a consumer group (id "$" = new entries only).
func (a *App) RedisStreamGroupCreate(sessionID, key, group, id string) error {
	if err := a.requireWritableSession(sessionID); err != nil {
		return err
	}
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return err
	}
	return rs.StreamGroupCreate(key, group, id)
}

// RedisStreamGroupDestroy deletes a consumer group.
func (a *App) RedisStreamGroupDestroy(sessionID, key, group string) error {
	if err := a.requireWritableSession(sessionID); err != nil {
		return err
	}
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return err
	}
	return rs.StreamGroupDestroy(key, group)
}

// RedisDeleteByPattern scans keys matching pattern (up to 50000) and deletes
// them in per-node batches — the "scan and delete the whole folder" action.
// Returns the number of keys deleted.
func (a *App) RedisDeleteByPattern(sessionID string, pattern string, maxKeys int64) (int64, error) {
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return 0, err
	}
	if maxKeys <= 0 || maxKeys > 50000 {
		maxKeys = 50000
	}
	return rs.DeleteByPattern(pattern, maxKeys)
}

// RedisDeleteKeys removes exactly the listed keys (the folder-delete panel's
// "delete all" — it deletes what it listed). Returns the number deleted.
func (a *App) RedisDeleteKeys(sessionID string, keys []string) (int64, error) {
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return 0, err
	}
	return rs.DeleteKeys(keys)
}

// RedisStopScan aborts the session's streaming scan / memory analysis.
func (a *App) RedisStopScan(sessionID string) error {
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return err
	}
	rs.StopScan()
	return nil
}

// RedisMemoryScanStream walks pattern and emits per-page MEMORY USAGE rows as
// "redis:memBatch" events {requestId, rows:[{name,size}]}, then a final
// "redis:memDone" {requestId, total, size, err}. The caller's requestID is
// echoed so stale events from a previous run are ignored.
func (a *App) RedisMemoryScanStream(sessionID string, pattern string, maxKeys int64, requestID string) error {
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return err
	}
	if maxKeys <= 0 || maxKeys > 50000 {
		maxKeys = 50000
	}
	var total, size int64
	result, err := rs.MemoryScanStream(pattern, maxKeys, func(name string, bytes int64) {
		total++
		size += bytes
		a.emit("redis:memBatch", map[string]any{
			"requestId": requestID,
			"rows":      []session.KeyMemory{{Name: name, Size: bytes}},
		})
	})
	done := map[string]any{
		"requestId": requestID,
		"total":     total,
		"size":      size,
	}
	if result != nil && result.Truncated {
		done["truncated"] = true
	}
	if err != nil {
		done["err"] = err.Error()
	}
	a.emit("redis:memDone", done)
	return err
}

// RedisScanAllKeysStream is the progressive search used by the Redis panel:
// while the keyspace walk runs, every page of matched key names is emitted as
// a "redis:scanBatch" event {requestId, names}, and after hydration the final
// result arrives as "redis:scanDone" {requestId, keys, truncated, err}. The
// requestID comes from the caller so a newer search can ignore stale events.
// The method returns only after the walk (the frontend drives UI from the
// events; the returned error mirrors the done event's err).
func (a *App) RedisScanAllKeysStream(sessionID string, pattern string, maxKeys int64, requestID string) error {
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return err
	}
	if maxKeys <= 0 || maxKeys > 50000 {
		maxKeys = 10000
	}
	result, err := rs.ScanAllKeysStream(pattern, maxKeys, func(names []string) {
		a.emit("redis:scanBatch", map[string]any{"requestId": requestID, "names": names})
	})
	done := map[string]any{
		"requestId": requestID,
		"truncated": result != nil && result.Truncated,
		"keys":      []session.RedisKeyInfo{},
	}
	if result != nil {
		done["keys"] = result.Keys
	}
	if err != nil {
		done["err"] = err.Error()
	}
	a.emit("redis:scanDone", done)
	return err
}

func (a *App) RedisGetKeyInfo(sessionID string, key string) (*session.RedisKeyInfo, error) {
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return nil, err
	}
	return rs.GetKeyInfo(key)
}

func (a *App) RedisDBSize(sessionID string) (int64, error) {
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return 0, err
	}
	return rs.DBSize()
}

func (a *App) RedisKeyspaceInfo(sessionID string) (map[int]int64, error) {
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return nil, err
	}
	return rs.KeyspaceInfo()
}

func (a *App) RedisDBCount(sessionID string) (int, error) {
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return 0, err
	}
	return rs.DBCount()
}

func (a *App) RedisDeleteKey(sessionID string, key string) error {
	if err := a.requireWritableSession(sessionID); err != nil {
		return err
	}
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return err
	}
	return rs.DeleteKey(key)
}

func (a *App) RedisKeyExists(sessionID string, key string) (bool, error) {
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return false, err
	}
	return rs.KeyExists(key)
}

func (a *App) RedisGetKeyTTL(sessionID string, key string) (int64, error) {
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return -2, err
	}
	return rs.GetKeyTTL(key)
}

func (a *App) RedisSetKeyTTL(sessionID string, key string, seconds int64) error {
	if err := a.requireWritableSession(sessionID); err != nil {
		return err
	}
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return err
	}
	return rs.SetKeyTTL(key, seconds)
}

func (a *App) RedisGetString(sessionID string, key string) (string, error) {
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return "", err
	}
	return rs.GetString(key)
}

func (a *App) RedisSetString(sessionID string, key string, value string) error {
	if err := a.requireWritableSession(sessionID); err != nil {
		return err
	}
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return err
	}
	return rs.SetString(key, value)
}

func (a *App) RedisGetHashAll(sessionID string, key string) ([]session.FieldEntry, error) {
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return nil, err
	}
	return rs.GetHashAll(key)
}

func (a *App) RedisHashSet(sessionID string, key string, field string, value string) error {
	if err := a.requireWritableSession(sessionID); err != nil {
		return err
	}
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return err
	}
	return rs.HashSet(key, field, value)
}

func (a *App) RedisHashDel(sessionID string, key string, fields []string) (int64, error) {
	if err := a.requireWritableSession(sessionID); err != nil {
		return 0, err
	}
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return 0, err
	}
	return rs.HashDel(key, fields)
}

func (a *App) RedisGetListRange(sessionID string, key string, start int64, stop int64) ([]string, error) {
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return nil, err
	}
	return rs.GetListRange(key, start, stop)
}

func (a *App) RedisListPush(sessionID string, key string, direction string, values []string) (int64, error) {
	if err := a.requireWritableSession(sessionID); err != nil {
		return 0, err
	}
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return 0, err
	}
	return rs.ListPush(key, direction, values)
}

func (a *App) RedisListPop(sessionID string, key string, direction string) (string, error) {
	if err := a.requireWritableSession(sessionID); err != nil {
		return "", err
	}
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return "", err
	}
	return rs.ListPop(key, direction)
}

func (a *App) RedisListSet(sessionID string, key string, index int64, value string) error {
	if err := a.requireWritableSession(sessionID); err != nil {
		return err
	}
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return err
	}
	return rs.ListSet(key, index, value)
}

func (a *App) RedisListRemove(sessionID string, key string, value string, count int64) (int64, error) {
	if err := a.requireWritableSession(sessionID); err != nil {
		return 0, err
	}
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return 0, err
	}
	return rs.ListRemove(key, value, count)
}

func (a *App) RedisGetSetAll(sessionID string, key string) ([]string, error) {
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return nil, err
	}
	return rs.GetSetAll(key)
}

func (a *App) RedisSetAdd(sessionID string, key string, members []string) (int64, error) {
	if err := a.requireWritableSession(sessionID); err != nil {
		return 0, err
	}
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return 0, err
	}
	return rs.SetAdd(key, members)
}

func (a *App) RedisSetRemove(sessionID string, key string, members []string) (int64, error) {
	if err := a.requireWritableSession(sessionID); err != nil {
		return 0, err
	}
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return 0, err
	}
	return rs.SetRemove(key, members)
}

func (a *App) RedisGetSortedSetRange(sessionID string, key string, min string, max string) ([]session.ScoredMember, error) {
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return nil, err
	}
	return rs.GetSortedSetRange(key, min, max)
}

func (a *App) RedisZSetAdd(sessionID string, key string, members []session.ScoredMember) (int64, error) {
	if err := a.requireWritableSession(sessionID); err != nil {
		return 0, err
	}
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return 0, err
	}
	return rs.ZSetAdd(key, members)
}

func (a *App) RedisZSetRemove(sessionID string, key string, members []string) (int64, error) {
	if err := a.requireWritableSession(sessionID); err != nil {
		return 0, err
	}
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return 0, err
	}
	return rs.ZSetRemove(key, members)
}

// ── MongoDB methods ──

func (a *App) mongoSession(sessionID string) (*session.MongoSession, error) {
	s, ok := a.sessionManager.Get(sessionID)
	if !ok {
		return nil, fmt.Errorf("session not found: %s", sessionID)
	}
	ms, ok := s.(*session.MongoSession)
	if !ok {
		return nil, fmt.Errorf("session is not a mongodb session: %s (type=%s)", sessionID, s.Type())
	}
	return ms, nil
}

func (a *App) MongoPing(sessionID string) error {
	ms, err := a.mongoSession(sessionID)
	if err != nil {
		return err
	}
	return ms.Ping()
}

func (a *App) MongoListDatabases(sessionID string) ([]string, error) {
	ms, err := a.mongoSession(sessionID)
	if err != nil {
		return nil, err
	}
	return ms.ListDatabases()
}

func (a *App) MongoListCollections(sessionID string, dbName string) ([]string, error) {
	ms, err := a.mongoSession(sessionID)
	if err != nil {
		return nil, err
	}
	return ms.ListCollections(dbName)
}

func (a *App) MongoFind(sessionID string, dbName string, collection string, filterJSON string, skip int64, limit int64) (*session.MongoQueryResult, error) {
	ms, err := a.mongoSession(sessionID)
	if err != nil {
		return nil, err
	}
	return ms.Find(dbName, collection, filterJSON, skip, limit)
}

func (a *App) MongoGetDocument(sessionID string, dbName string, collection string, docID string) (string, error) {
	ms, err := a.mongoSession(sessionID)
	if err != nil {
		return "", err
	}
	return ms.GetDocument(dbName, collection, docID)
}

func (a *App) MongoInsertOne(sessionID string, dbName string, collection string, docJSON string) (string, error) {
	if err := a.requireWritableSession(sessionID); err != nil {
		return "", err
	}
	ms, err := a.mongoSession(sessionID)
	if err != nil {
		return "", err
	}
	return ms.InsertOne(dbName, collection, docJSON)
}

func (a *App) MongoUpdateOne(sessionID string, dbName string, collection string, filterJSON string, updateJSON string) error {
	if err := a.requireWritableSession(sessionID); err != nil {
		return err
	}
	ms, err := a.mongoSession(sessionID)
	if err != nil {
		return err
	}
	return ms.UpdateOne(dbName, collection, filterJSON, updateJSON)
}

func (a *App) MongoDeleteOne(sessionID string, dbName string, collection string, filterJSON string) error {
	if err := a.requireWritableSession(sessionID); err != nil {
		return err
	}
	ms, err := a.mongoSession(sessionID)
	if err != nil {
		return err
	}
	return ms.DeleteOne(dbName, collection, filterJSON)
}

func (a *App) MongoListIndexes(sessionID string, dbName string, collection string) ([]session.MongoIndexInfo, error) {
	ms, err := a.mongoSession(sessionID)
	if err != nil {
		return nil, err
	}
	return ms.ListIndexes(dbName, collection)
}

func (a *App) MongoCreateCollection(sessionID string, dbName string, collection string) error {
	if err := a.requireWritableSession(sessionID); err != nil {
		return err
	}
	ms, err := a.mongoSession(sessionID)
	if err != nil {
		return err
	}
	return ms.CreateCollection(dbName, collection)
}

func (a *App) MongoDropCollection(sessionID string, dbName string, collection string) error {
	if err := a.requireWritableSession(sessionID); err != nil {
		return err
	}
	ms, err := a.mongoSession(sessionID)
	if err != nil {
		return err
	}
	return ms.DropCollection(dbName, collection)
}

func (a *App) MongoDropDatabase(sessionID string, dbName string) error {
	if err := a.requireWritableSession(sessionID); err != nil {
		return err
	}
	ms, err := a.mongoSession(sessionID)
	if err != nil {
		return err
	}
	return ms.DropDatabase(dbName)
}

func (a *App) MongoCreateIndex(sessionID string, dbName string, collection string, name string, keys []string, unique bool) error {
	if err := a.requireWritableSession(sessionID); err != nil {
		return err
	}
	ms, err := a.mongoSession(sessionID)
	if err != nil {
		return err
	}
	return ms.CreateIndex(dbName, collection, name, keys, unique)
}

func (a *App) MongoDropIndex(sessionID string, dbName string, collection string, name string) error {
	if err := a.requireWritableSession(sessionID); err != nil {
		return err
	}
	ms, err := a.mongoSession(sessionID)
	if err != nil {
		return err
	}
	return ms.DropIndex(dbName, collection, name)
}

// ── Elasticsearch methods ──

func (a *App) esSession(sessionID string) (*session.ElasticsearchSession, error) {
	s, ok := a.sessionManager.Get(sessionID)
	if !ok {
		return nil, fmt.Errorf("session not found: %s", sessionID)
	}
	es, ok := s.(*session.ElasticsearchSession)
	if !ok {
		return nil, fmt.Errorf("session is not an elasticsearch session: %s (type=%s)", sessionID, s.Type())
	}
	return es, nil
}

func (a *App) EsPing(sessionID string) error {
	es, err := a.esSession(sessionID)
	if err != nil {
		return err
	}
	return es.Ping()
}

func (a *App) EsClusterInfo(sessionID string) (*session.EsClusterInfo, error) {
	es, err := a.esSession(sessionID)
	if err != nil {
		return nil, err
	}
	return es.ClusterInfo()
}

func (a *App) EsClusterHealth(sessionID string) (*session.EsClusterHealth, error) {
	es, err := a.esSession(sessionID)
	if err != nil {
		return nil, err
	}
	return es.ClusterHealth()
}

func (a *App) EsNodesStats(sessionID string) ([]session.EsNodeSummary, error) {
	es, err := a.esSession(sessionID)
	if err != nil {
		return nil, err
	}
	return es.NodesStats()
}

func (a *App) EsListIndices(sessionID string) ([]session.EsIndexInfo, error) {
	es, err := a.esSession(sessionID)
	if err != nil {
		return nil, err
	}
	return es.ListIndices()
}

func (a *App) EsGetMapping(sessionID string, index string) (string, error) {
	es, err := a.esSession(sessionID)
	if err != nil {
		return "", err
	}
	return es.GetMapping(index)
}

func (a *App) EsGetSettings(sessionID string, index string) (string, error) {
	es, err := a.esSession(sessionID)
	if err != nil {
		return "", err
	}
	return es.GetSettings(index)
}

func (a *App) EsSearch(sessionID string, index string, bodyJSON string, from int, size int) (*session.EsSearchResult, error) {
	es, err := a.esSession(sessionID)
	if err != nil {
		return nil, err
	}
	return es.Search(index, bodyJSON, from, size)
}

func (a *App) EsGetDoc(sessionID string, index string, id string) (string, error) {
	es, err := a.esSession(sessionID)
	if err != nil {
		return "", err
	}
	return es.GetDoc(index, id)
}

func (a *App) EsIndexDoc(sessionID string, index string, id string, docJSON string) (string, error) {
	if err := a.requireWritableSession(sessionID); err != nil {
		return "", err
	}
	es, err := a.esSession(sessionID)
	if err != nil {
		return "", err
	}
	return es.IndexDoc(index, id, docJSON)
}

func (a *App) EsUpdateDoc(sessionID string, index string, id string, docJSON string) error {
	if err := a.requireWritableSession(sessionID); err != nil {
		return err
	}
	es, err := a.esSession(sessionID)
	if err != nil {
		return err
	}
	return es.UpdateDoc(index, id, docJSON)
}

func (a *App) EsDeleteDoc(sessionID string, index string, id string) error {
	if err := a.requireWritableSession(sessionID); err != nil {
		return err
	}
	es, err := a.esSession(sessionID)
	if err != nil {
		return err
	}
	return es.DeleteDoc(index, id)
}

func (a *App) EsCreateIndex(sessionID string, index string, bodyJSON string) error {
	if err := a.requireWritableSession(sessionID); err != nil {
		return err
	}
	es, err := a.esSession(sessionID)
	if err != nil {
		return err
	}
	return es.CreateIndex(index, bodyJSON)
}

func (a *App) EsDeleteIndex(sessionID string, index string) error {
	if err := a.requireWritableSession(sessionID); err != nil {
		return err
	}
	es, err := a.esSession(sessionID)
	if err != nil {
		return err
	}
	return es.DeleteIndex(index)
}

func (a *App) EsOpenIndex(sessionID string, index string) error {
	if err := a.requireWritableSession(sessionID); err != nil {
		return err
	}
	es, err := a.esSession(sessionID)
	if err != nil {
		return err
	}
	return es.OpenIndex(index)
}

func (a *App) EsCloseIndex(sessionID string, index string) error {
	if err := a.requireWritableSession(sessionID); err != nil {
		return err
	}
	es, err := a.esSession(sessionID)
	if err != nil {
		return err
	}
	return es.CloseIndex(index)
}

func (a *App) EsRest(sessionID string, method string, path string, bodyJSON string) (*session.EsRestResult, error) {
	if err := a.checkEsRestReadonly(sessionID, method, path); err != nil {
		return nil, err
	}
	es, err := a.esSession(sessionID)
	if err != nil {
		return nil, err
	}
	return es.Rest(method, path, bodyJSON)
}

// ── Redis live streams (Pub/Sub, MONITOR) ──

// RedisSubscribe subscribes to channels — glob patterns when pattern is set
// — and forwards every publication as a "redis:pubsub" event
// {requestId, messages:[{kind, channel, payload}]}. RedisUnsubscribe ends
// it; a final "redis:pubsubDone" {requestId, error?} marks the end. The
// call returns when the subscription ends.
func (a *App) RedisSubscribe(sessionID string, channels []string, pattern bool, requestID string) error {
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return err
	}
	err = rs.Subscribe(requestID, channels, pattern, func(batch []session.PubsubMessage) {
		a.emit("redis:pubsub", map[string]any{"requestId": requestID, "messages": batch})
	})
	a.emitLiveDone("redis:pubsubDone", requestID, err)
	return err
}

func (a *App) RedisUnsubscribe(sessionID, requestID string) error {
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return err
	}
	rs.StopLive(requestID)
	return nil
}

// RedisMonitor runs MONITOR on a dedicated connection and forwards the
// server's command stream as "redis:monitor" events
// {requestId, lines:[{time, db, client, command}]}. RedisMonitorStop ends
// it; a final "redis:monitorDone" {requestId, error?} marks the end.
func (a *App) RedisMonitor(sessionID, requestID string) error {
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return err
	}
	err = rs.Monitor(requestID, func(batch []session.MonitorLine) {
		a.emit("redis:monitor", map[string]any{"requestId": requestID, "lines": batch})
	})
	a.emitLiveDone("redis:monitorDone", requestID, err)
	return err
}

func (a *App) RedisMonitorStop(sessionID, requestID string) error {
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return err
	}
	rs.StopLive(requestID)
	return nil
}

// emitLiveDone marks the end of a live stream; error is absent when the
// stream was stopped on purpose.
func (a *App) emitLiveDone(name, requestID string, err error) {
	done := map[string]any{"requestId": requestID}
	if err != nil {
		done["error"] = err.Error()
	}
	a.emit(name, done)
}

// ── Redis hash field TTL (7.4+) ──

// RedisHashFieldTTL returns the remaining TTL, in seconds, of the given
// hash fields (-1 no expiry, -2 the field does not exist).
func (a *App) RedisHashFieldTTL(sessionID, key string, fields []string) ([]int64, error) {
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return nil, err
	}
	return rs.HashFieldTTL(key, fields)
}

// RedisHashFieldExpire sets the TTL of hash fields, or clears it when
// seconds is negative.
func (a *App) RedisHashFieldExpire(sessionID, key string, fields []string, seconds int64) ([]int64, error) {
	if err := a.requireWritableSession(sessionID); err != nil {
		return nil, err
	}
	rs, err := a.redisSession(sessionID)
	if err != nil {
		return nil, err
	}
	return rs.HashFieldExpire(key, fields, seconds)
}

// openInFileManager reveals a directory in the platform file manager.
func openInFileManager(dir string) error {
	switch runtime.GOOS {
	case "windows":
		// explorer returns exit code 1 on success; ignore the error.
		_ = exec.Command("explorer", dir).Run()
		return nil
	case "darwin":
		return exec.Command("open", dir).Run()
	default:
		return exec.Command("xdg-open", dir).Run()
	}
}

// ── JDBC plugin management (settings) ───────────────────────────────────
// Plugins live in <dataDir>/drivers/*.jar; their configs (name, driver
// class, URL template, dialect, enabled flag) persist in the data dir.
// Disabled plugins never register a database type, so they stay invisible in
// the connection form until enabled — and enabling validates the config.

// registerJDBCPlugins (re)registers every plugin from the store as a
// database type — plugins are always enabled once added (there is no
// enable/disable switch anymore). Called at startup and after every config
// change.
func (a *App) registerJDBCPlugins() {
	if a.jdbcPluginStore == nil {
		return
	}
	plugins, err := a.jdbcPluginStore.Load()
	if err != nil {
		log.Writef("[jdbc] load plugins: %v", err)
		return
	}
	// Unregister everything first so deleted plugins disappear.
	for _, pl := range plugins {
		database.UnregisterJDBCPlugin(pl.DBType)
	}
	for _, pl := range plugins {
		if err := database.RegisterJDBCPlugin(pl); err != nil {
			log.Writef("[jdbc] register plugin %s: %v", pl.DBType, err)
		}
	}
}

// migrateLegacyJdbcJarPaths rewrites jar paths in jdbc_plugins.json that
// still point into the legacy exe-side plugins/jdbc dir to the new data-dir
// location. The jars themselves were already copied by SetupJDBC at startup
// (jdbcbridge.migrateLegacyJars); this only fixes up the stored config so
// enabled plugins keep connecting without manual repair.
func migrateLegacyJdbcJarPaths(jps *store.JDBCPluginStore) {
	plugins, err := jps.Load()
	if err != nil || len(plugins) == 0 {
		return
	}
	changed := false
	for i := range plugins {
		if np, ok := database.JDBCRemapLegacyJarPath(plugins[i].Jar); ok {
			plugins[i].Jar = np
			changed = true
		}
	}
	if !changed {
		return
	}
	if err := jps.Save(plugins); err != nil {
		log.Writef("[jdbc] rewrite legacy jar paths: %v", err)
	}
}

// JdbcGetEnv reports the Java runtime and the plugin jar directory for the
// plugin-management UI.
func (a *App) JdbcGetEnv() map[string]any {
	env := database.JDBCDetectJava()
	dir := database.JDBCPluginJarDir()
	return map[string]any{
		"java":      env,
		"pluginDir": dir,
		"ready":     env.Found,
	}
}

// JdbcListJars scans the plugin jar directory for driver jars (file, size,
// SPI classes).
func (a *App) JdbcListJars() []jdbcbridge.DriverJar {
	return database.JDBCListPluginJars()
}

// JdbcGetPlugins returns the configured plugin list.
func (a *App) JdbcGetPlugins() ([]database.JDBCPluginConfig, error) {
	if a.jdbcPluginStore == nil {
		return nil, fmt.Errorf("jdbc plugin store not initialized")
	}
	return a.jdbcPluginStore.Load()
}

// JdbcSavePlugin upserts one plugin config. The config is always validated
// for completeness first (jar exists, dialect known, URL template routable,
// driver class set) — plugins are enabled the moment they are saved, so an
// incomplete config is rejected up front.
func (a *App) JdbcSavePlugin(pl database.JDBCPluginConfig) error {
	if a.jdbcPluginStore == nil {
		return fmt.Errorf("jdbc plugin store not initialized")
	}
	if err := database.ValidateJDBCPlugin(pl); err != nil {
		return err
	}
	// No enable/disable switch anymore: every saved plugin is active. The
	// field is forced so configs written by older builds read consistently.
	pl.Enabled = true
	plugins, err := a.jdbcPluginStore.Load()
	if err != nil {
		return err
	}
	replaced := false
	for i := range plugins {
		if plugins[i].DBType == pl.DBType {
			plugins[i] = pl
			replaced = true
			break
		}
	}
	if !replaced {
		plugins = append(plugins, pl)
	}
	if err := a.jdbcPluginStore.Save(plugins); err != nil {
		return err
	}
	a.registerJDBCPlugins()
	return nil
}

// JdbcDeletePlugin removes a plugin config and unregisters its type.
func (a *App) JdbcDeletePlugin(dbType string) error {
	if a.jdbcPluginStore == nil {
		return fmt.Errorf("jdbc plugin store not initialized")
	}
	plugins, err := a.jdbcPluginStore.Load()
	if err != nil {
		return err
	}
	kept := plugins[:0]
	for _, pl := range plugins {
		if pl.DBType != dbType {
			kept = append(kept, pl)
		}
	}
	if err := a.jdbcPluginStore.Save(kept); err != nil {
		return err
	}
	database.UnregisterJDBCPlugin(dbType)
	a.registerJDBCPlugins()
	return nil
}

// JdbcOpenPluginDir opens the plugin jar directory (<dataDir>/drivers) in
// the OS file manager, creating it first so users always land in a working
// folder.
func (a *App) JdbcOpenPluginDir() error {
	dir, err := database.JDBCEnsurePluginJarDir()
	if err != nil {
		return err
	}
	return openInFileManager(dir)
}
