package database

import (
	"database/sql"
	"fmt"
	"regexp"
	"strings"
)

// DDLGenOptions controls the SQL generator's output (DataGrip-style).
type DDLGenOptions struct {
	// SchemaPrefix: "auto" qualifies the object name only when the tree node
	// itself carries a schema ("db.schema" nodes), "always" always emits the
	// qualifier, "never" emits bare names.
	SchemaPrefix string `json:"schemaPrefix"`
	IfNotExists  bool   `json:"ifNotExists"`
	OrReplace    bool   `json:"orReplace"`
}

var (
	ddlCreateTableRe = regexp.MustCompile(`(?i)CREATE\s+TABLE\s+`)
	// View statements may carry dialect clauses between CREATE and VIEW —
	// MySQL SHOW CREATE VIEW emits e.g.
	// "CREATE ALGORITHM=UNDEFINED DEFINER=`u`@`%` SQL SECURITY DEFINER VIEW …"
	// — with or without an existing OR REPLACE.
	ddlViewStmtRe = regexp.MustCompile(`(?i)^CREATE\s+(?:(?:OR\s+REPLACE|ALGORITHM\s*=\s*\S+|DEFINER\s*=\s*\S+|SQL\s+SECURITY\s+\S+)\s+)*VIEW\b`)
	// Head capture used to insert OR REPLACE while keeping the case of CREATE.
	ddlCreateHeadRe = regexp.MustCompile(`(?i)^(CREATE\s+)`)
)

// GenerateDDL renders the CREATE statements for one table (tableName set) or
// for every table of a database/schema (tableName empty). The statement body
// comes from the provider's own dump output — SHOW CREATE TABLE or the
// catalog-built DDL, i.e. exact engine syntax — and is then adjusted:
//
//   - DROP statements and "--" comment lines are dropped (this is a CREATE
//     script, not a dump);
//   - CREATE … IF NOT EXISTS / CREATE OR REPLACE are inserted after CREATE
//     (or-replace wins when both are requested — the combination is invalid
//     SQL in every dialect);
//   - the object name is schema-qualified per SchemaPrefix.
func GenerateDDL(p Provider, db *sql.DB, dbName, tableName string, opts DDLGenOptions) (string, error) {
	if opts.SchemaPrefix == "" {
		opts.SchemaPrefix = "auto"
	}
	qualifier := ddlQualifier(p, dbName, opts.SchemaPrefix)

	renderOne := func(name string) (string, error) {
		dump, err := DumpTable(p, db, dbName, name, DumpOptions{Structure: true})
		if err != nil {
			return "", err
		}
		return rewriteDDL(p, dump, name, qualifier, opts), nil
	}

	if tableName != "" {
		out, err := renderOne(tableName)
		if err != nil {
			return "", err
		}
		return out, nil
	}

	tables, err := p.GetTables(db, dbName)
	if err != nil {
		return "", fmt.Errorf("list tables: %w", err)
	}
	if len(tables) == 0 {
		return "", nil
	}
	var b strings.Builder
	for _, tb := range tables {
		// Views are included by the listing; each renders its own CREATE.
		out, err := renderOne(tb.Name)
		if err != nil {
			// One unreadable object must not sink the whole script.
			b.WriteString("-- failed to render ")
			b.WriteString(tb.Name)
			b.WriteString(": ")
			b.WriteString(err.Error())
			b.WriteString("\n\n")
			continue
		}
		if out == "" {
			continue
		}
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString(out)
	}
	return b.String(), nil
}

// ddlQualifier resolves the schema/prefix used to qualify object names, or ""
// for bare names. The leaf object lives in the schema part of a "db.schema"
// node, else in the database itself (MySQL-style database.table).
func ddlQualifier(p Provider, dbName string, mode string) string {
	if mode == "never" {
		return ""
	}
	db, schema := SplitDbNodeName(dbName)
	qual := schema
	if qual == "" {
		qual = db
	}
	if qual == "" {
		return ""
	}
	if mode == "auto" && schema == "" {
		// Bare database node: MySQL-family dumps already read naturally
		// database-qualified only when asked; auto keeps them bare.
		return ""
	}
	return p.Dialect().Quote(qual)
}

// rewriteDDL strips the dump wrapper (DROP/comment lines) and applies the
// requested CREATE modifiers and name qualification.
func rewriteDDL(p Provider, dump, tableName, qualifier string, opts DDLGenOptions) string {
	var lines []string
	for _, ln := range strings.Split(dump, "\n") {
		t := strings.TrimSpace(ln)
		if t == "" || strings.HasPrefix(t, "--") {
			continue
		}
		if strings.HasPrefix(strings.ToUpper(t), "DROP ") {
			continue
		}
		lines = append(lines, ln)
	}
	out := strings.TrimSpace(strings.Join(lines, "\n"))
	if out == "" {
		return ""
	}

	// Dialect reality: CREATE OR REPLACE exists for VIEWS (MySQL/PG/…), while
	// tables have no such form — tables get IF NOT EXISTS instead. The two
	// options therefore apply to different object kinds and can coexist.
	if opts.IfNotExists {
		out = ddlCreateTableRe.ReplaceAllString(out, "CREATE TABLE IF NOT EXISTS ")
	}
	if opts.OrReplace && ddlViewStmtRe.MatchString(out) {
		// Insert OR REPLACE right after CREATE so the dialect clauses that
		// may precede VIEW (ALGORITHM/DEFINER/SQL SECURITY) are kept intact;
		// skip when the dump already carries OR REPLACE.
		head := ddlViewStmtRe.FindString(out)
		if !strings.Contains(strings.ToUpper(head), "OR REPLACE") {
			out = ddlCreateHeadRe.ReplaceAllString(out, "${1}OR REPLACE ")
		}
	}

	if qualifier != "" {
		quoted := p.Dialect().Quote(tableName)
		target := qualifier + "." + quoted
		if strings.Contains(out, quoted) {
			out = strings.Replace(out, quoted, target, 1)
		} else {
			// Bare identifier in the DDL (catalog-built statements): qualify
			// the name right after the CREATE clause.
			re := regexp.MustCompile(`(?i)(CREATE\s+(?:OR\s+REPLACE\s+)?(?:TABLE|VIEW)\s+(?:IF\s+NOT\s+EXISTS\s+)?)(` + regexp.QuoteMeta(tableName) + `)\b`)
			out = re.ReplaceAllString(out, "${1}"+target)
		}
	}

	// The dump already terminates the statement; keep a single semicolon.
	out = strings.TrimRight(out, "; \t\r\n")
	return out + ";\n"
}