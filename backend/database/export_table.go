package database

import (
	"context"
	"database/sql"
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// TableExportProgress reports bytes written to the output file (excluding the
// final rename) and rows encoded so far. The final call reports the committed
// totals on success.
type TableExportProgress func(rows, bytes int64)

// TableExportStreamingSupported reports whether the provider's driver can
// stream a full result set without buffering it in the driver. MySQL-family
// providers share go-sql-driver/mysql and read row packets incrementally.
func TableExportStreamingSupported(p Provider) bool {
	return p != nil && p.Dialect().Name() == "mysql"
}

// ExportTableCSV runs one unpaged SELECT for the table/filter combination and
// writes its complete result to destPath as UTF-8 CSV (BOM + CRLF, matching
// the existing results export). Rows are encoded and written incrementally;
// the target is only replaced after the query, encoding, flush and close all
// succeed. On failure or cancellation the temporary file is removed and any
// existing destination remains untouched.
func ExportTableCSV(ctx context.Context, p Provider, db *sql.DB, dbName, tableName, destPath string, opts BrowseOptions, onProgress TableExportProgress) (rowsWritten, bytesWritten int64, err error) {
	if strings.TrimSpace(destPath) == "" {
		return 0, 0, fmt.Errorf("export path is empty")
	}
	absDest, err := filepath.Abs(destPath)
	if err != nil {
		return 0, 0, err
	}
	var cols map[string]bool
	if len(opts.Filters) > 0 || len(opts.Sorts) > 0 {
		cols, err = browseTableColumns(p, db, dbName, tableName)
		if err != nil {
			return 0, 0, err
		}
	}
	var selectList string
	if rw, ok := p.(AggregateStateRewriter); ok {
		selectList = rw.BrowseSelectList(db, dbName, tableName)
	}
	query, args, err := buildTableSelectSQL(p, dbName, tableName, cols, opts, selectList)
	if err != nil {
		return 0, 0, err
	}

	conn, err := db.Conn(ctx)
	if err != nil {
		return 0, 0, err
	}
	defer conn.Close()
	if err := p.Dialect().PrepareConn(conn, dbName); err != nil {
		return 0, 0, err
	}
	rows, err := conn.QueryContext(ctx, query, args...)
	if err != nil {
		return 0, 0, err
	}
	defer rows.Close()

	headers, err := rows.Columns()
	if err != nil {
		return 0, 0, err
	}

	tmp, err := os.CreateTemp(filepath.Dir(absDest), "."+filepath.Base(absDest)+".*.tmp")
	if err != nil {
		return 0, 0, fmt.Errorf("create export file: %w", err)
	}
	tmpName := tmp.Name()
	committed := false
	defer func() {
		if !committed {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
		}
	}()

	counter := &exportCountingWriter{w: tmp}
	if _, err := counter.Write([]byte{0xEF, 0xBB, 0xBF}); err != nil {
		return 0, 0, fmt.Errorf("write export file: %w", err)
	}
	writer := csv.NewWriter(counter)
	writer.UseCRLF = true
	if err := writer.Write(headers); err != nil {
		return 0, 0, fmt.Errorf("encode CSV header: %w", err)
	}

	guids := guidColumns(rows)
	values := make([]any, len(headers))
	ptrs := make([]any, len(headers))
	for i := range values {
		ptrs[i] = &values[i]
	}
	record := make([]string, len(headers))
	var lastReport time.Time
	report := func(force bool) error {
		if !force && time.Since(lastReport) < 200*time.Millisecond {
			return nil
		}
		writer.Flush()
		if err := writer.Error(); err != nil {
			return fmt.Errorf("write CSV: %w", err)
		}
		lastReport = time.Now()
		if onProgress != nil {
			onProgress(rowsWritten, counter.n)
		}
		return nil
	}

	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return rowsWritten, counter.n, err
		}
		if err := rows.Scan(ptrs...); err != nil {
			return rowsWritten, counter.n, err
		}
		for i, v := range values {
			record[i] = scanToStringCol(v, isGuidCol(guids, i))
		}
		if err := writer.Write(record); err != nil {
			return rowsWritten, counter.n, fmt.Errorf("encode CSV row: %w", err)
		}
		rowsWritten++
		if err := report(false); err != nil {
			return rowsWritten, counter.n, err
		}
	}
	if err := rows.Err(); err != nil {
		return rowsWritten, counter.n, err
	}
	if err := ctx.Err(); err != nil {
		return rowsWritten, counter.n, err
	}
	if err := report(true); err != nil {
		return rowsWritten, counter.n, err
	}
	if err := tmp.Sync(); err != nil {
		return rowsWritten, counter.n, fmt.Errorf("sync export file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return rowsWritten, counter.n, fmt.Errorf("close export file: %w", err)
	}
	if err := os.Rename(tmpName, absDest); err != nil {
		return rowsWritten, counter.n, fmt.Errorf("finalize export file: %w", err)
	}
	committed = true
	if onProgress != nil {
		onProgress(rowsWritten, counter.n)
	}
	return rowsWritten, counter.n, nil
}

type exportCountingWriter struct {
	w io.Writer
	n int64
}

func (c *exportCountingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}
