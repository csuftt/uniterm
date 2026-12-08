package database

import (
	"strings"
	"testing"
)

func TestCheckReadOnlySQLAllowsReads(t *testing.T) {
	allowed := []string{
		"SELECT * FROM users WHERE id = 1",
		"select name, count(*) as cnt from t group by name order by cnt",
		"  -- only a comment\n",
		"/* block comment only */",
		"SHOW TABLES",
		"DESCRIBE users",
		"DESC users",
		"EXPLAIN SELECT * FROM t",
		"EXPLAIN (COSTS TRUE) SELECT * FROM t",
		"WITH recent AS (SELECT id FROM logs WHERE ts > 1) SELECT * FROM recent",
		"WITH a AS (SELECT 1), b AS (SELECT 2) SELECT * FROM a JOIN b ON a.id = b.id",
		"SELECT 'delete from x' AS note FROM t",          // write verb inside a string
		"SELECT \"delete\" FROM t",                       // quoted identifier
		"SELECT `delete` FROM t",                         // backtick identifier
		"SELECT REPLACE(name, 'a', 'b') FROM t",          // function write-verb at depth > 0
		"SELECT * FROM t WHERE body LIKE '%drop table%'", // verb inside a literal
		"SELECT * FROM delete_log",                       // word containing a verb
		"select * from t union all select * from t2",
		"SELECT @@version",
		"SELECT * FROM t WHERE col = CONCAT('dro','p')",
		"HELP 'SELECT'",
		"/*!40100 SELECT * FROM t */", // conditional comment wrapping a read
		"SELECT * FROM t LIMIT 10 OFFSET 5;",
	}
	for _, sql := range allowed {
		if err := CheckReadOnlySQL(sql); err != nil {
			t.Errorf("CheckReadOnlySQL(%q) = %v, want nil", sql, err)
		}
	}
}

func TestCheckReadOnlySQLBlocksWrites(t *testing.T) {
	blocked := []string{
		"DELETE FROM users",
		"delete from users where id = 1",
		"UPDATE users SET name = 'x'",
		"INSERT INTO t VALUES (1)",
		"REPLACE INTO t VALUES (1)",
		"MERGE INTO t USING s ON (...) WHEN MATCHED THEN UPDATE SET x = 1",
		"CREATE TABLE t (id int)",
		"ALTER TABLE t ADD COLUMN c int",
		"DROP TABLE t",
		"TRUNCATE TABLE t",
		"GRANT SELECT ON db.* TO u",
		"REVOKE SELECT ON db.* FROM u",
		"SET autocommit = 0",
		"USE other_db",
		"CALL do_writes()",
		"EXEC some_proc",
		"PREPARE s FROM 'DELETE FROM t'",
		"DO SLEEP(1)",
		"BEGIN", "START TRANSACTION", "COMMIT",
		"LOCK TABLES t WRITE",
		"VACUUM", "ANALYZE t", "OPTIMIZE TABLE t", "REPAIR TABLE t",
		"FLUSH TABLES", "SHUTDOWN", "PURGE BINARY LOGS TO 'x'", "KILL 12",
		"COPY t TO '/tmp/x'",
		"BACKUP DATABASE db TO DISK = 'x'",
		"REFRESH MATERIALIZED VIEW mv",
		"REINDEX INDEX idx",
		// comment-obfuscated writes
		"/* hidden */ DELETE FROM t",
		"-- note\ndelete from t",
		"/*!50003 DELETE FROM t */", // mysql conditional comment executes
		"DELETE /* c */ FROM t",
		// write hidden behind EXPLAIN ANALYZE (mysql 8 executes it)
		"EXPLAIN ANALYZE DELETE FROM t",
		// top-level SELECT INTO
		"SELECT * INTO newtable FROM t",
		"SELECT * INTO OUTFILE '/tmp/x' FROM t",
		"WITH cte AS (SELECT 1) SELECT * INTO newtable FROM cte",
		// locking reads
		"SELECT * FROM t WHERE id = 1 FOR UPDATE",
		"SELECT * FROM t FOR NO KEY UPDATE",
		// multi-statement scripts: one bad statement fails the whole script
		"SELECT 1; DELETE FROM t",
		"SELECT 1;\nSELECT 2;\nUPDATE t SET a = 1",
	}
	for _, sql := range blocked {
		err := CheckReadOnlySQL(sql)
		if err == nil {
			t.Errorf("CheckReadOnlySQL(%q) = nil, want error", sql)
			continue
		}
		if !strings.Contains(err.Error(), "line") && strings.Contains(sql, ";") && strings.Contains(sql, "\n") {
			// multi-statement cases should carry the failing line number
			t.Errorf("CheckReadOnlySQL(%q) error %q lacks line info", sql, err)
		}
	}
}

func TestCheckReadOnlySQLDollarQuotedLiteral(t *testing.T) {
	// Partial limitation: PG dollar-quoted strings are not recognized —
	// '$' is a word character, so a literal without spaces glues into one
	// token ("$$delete$$", "$$delete") and passes; with the content spaced
	// out the write keyword inside is a false positive. DO blocks (the
	// common user) are denied by their leading keyword regardless.
	// Documented in the package comment — pin the behavior here.
	if err := CheckReadOnlySQL("SELECT $$delete$$ FROM t"); err != nil {
		t.Errorf("CheckReadOnlySQL($$delete$$) = %v, want nil (single-token literal)", err)
	}
	if err := CheckReadOnlySQL("SELECT $$ delete from t $$ FROM t"); err == nil {
		t.Errorf("CheckReadOnlySQL($$ delete from t $$) = nil, want error (documented limitation)")
	}
}

func TestSqlWordsDepthTracking(t *testing.T) {
	words := sqlWords("WITH cte AS (SELECT * FROM t) SELECT c FROM cte")
	var top []string
	for _, w := range words {
		if w.depth == 0 {
			top = append(top, w.text)
		}
	}
	want := []string{"with", "cte", "as", "select", "c", "from", "cte"}
	if strings.Join(top, " ") != strings.Join(want, " ") {
		t.Errorf("top-level words = %v, want %v", top, want)
	}
}

func TestHasLimitClause(t *testing.T) {
	has := []string{
		"SELECT * FROM t LIMIT 100",
		"select * from t limit 10 offset 5",
		"SELECT * FROM t OFFSET 10 ROWS",
		"SELECT * FROM t FETCH FIRST 10 ROWS ONLY",
		"SELECT TOP 10 * FROM t",
		"SELECT FIRST 15 * FROM t",
		"SELECT DISTINCT TOP 5 x FROM t",
		"SELECT ALL TOP 5 x FROM t",
		"WITH cte AS (SELECT 1) SELECT * FROM cte LIMIT 5",
	}
	notHas := []string{
		"SELECT * FROM t",
		"SELECT * FROM t WHERE c = 1",
		"SELECT * FROM huge_table",
		"SELECT 'limit' AS w FROM t",      // keyword inside a string literal
		"SELECT * FROM t -- limit 5",      // keyword inside a comment
		"UPDATE t SET a = 1",              // not a query (uncapped by caller anyway)
		"WITH cte AS (SELECT * FROM t LIMIT 50) SELECT * FROM cte", // depth > 0, and outer result <= 50 anyway
	}
	for _, sql := range has {
		if !hasLimitClause(sql) {
			t.Errorf("hasLimitClause(%q) = false, want true", sql)
		}
	}
	for _, sql := range notHas {
		if hasLimitClause(sql) {
			t.Errorf("hasLimitClause(%q) = true, want false", sql)
		}
	}
}
