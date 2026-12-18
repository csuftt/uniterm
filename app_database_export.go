package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ys-ll/uniterm/backend/database"
	"github.com/ys-ll/uniterm/backend/log"
)

// DBStartTableExport starts a background full-result export for a table-data
// view. taskID is caller-supplied so progress/completion events can never race
// ahead of the frontend learning the ID. conditions are the already-applied
// browse options (WHERE / ORDER BY); the query runs once without UI paging and
// streams CSV directly to path. Progress and completion arrive as
// db:export:progress / db:export:done events carrying taskID.
func (a *App) DBStartTableExport(taskID string, sessionID string, dbName string, tableName string, path string, options database.BrowseOptions) error {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return fmt.Errorf("export task id is empty")
	}
	path, err := a.confineLocalPath(path)
	if err != nil {
		return err
	}
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("export path is empty")
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if info, err := os.Stat(filepath.Dir(absPath)); err != nil || !info.IsDir() {
		if err == nil {
			err = fmt.Errorf("not a directory")
		}
		return fmt.Errorf("export directory unavailable: %w", err)
	}
	ds, p, err := a.dbProvider(sessionID)
	if err != nil {
		return err
	}
	if !database.TableExportStreamingSupported(p) {
		return fmt.Errorf("full result export is not supported for %s", ds.DBType())
	}
	if strings.TrimSpace(tableName) == "" {
		return fmt.Errorf("table name is empty")
	}
	db := ds.DBFor(dbName)
	ctx, cancel := context.WithCancel(context.Background())
	a.dbTableExportMu.Lock()
	if a.dbTableExports == nil {
		a.dbTableExports = map[string]context.CancelFunc{}
	}
	if _, exists := a.dbTableExports[taskID]; exists {
		a.dbTableExportMu.Unlock()
		cancel()
		return fmt.Errorf("export task %q already exists", taskID)
	}
	a.dbTableExports[taskID] = cancel
	a.dbTableExportMu.Unlock()

	go func() {
		defer func() {
			cancel()
			a.dbTableExportMu.Lock()
			delete(a.dbTableExports, taskID)
			a.dbTableExportMu.Unlock()
		}()
		log.Writef("[DBExport] start task=%s db=%s table=%s path=%s", taskID, dbName, tableName, absPath)
		rows, bytes, err := database.ExportTableCSV(ctx, p, db, dbName, tableName, absPath, options, func(rows, bytes int64) {
			a.emit("db:export:progress", map[string]any{
				"taskId": taskID, "rows": rows, "bytes": bytes,
			})
		})
		status := "done"
		errMsg := ""
		if err != nil {
			if errors.Is(err, context.Canceled) || ctx.Err() != nil {
				status = "cancelled"
			} else {
				status = "error"
				errMsg = err.Error()
			}
		}
		log.Writef("[DBExport] finish task=%s status=%s rows=%d bytes=%d err=%v", taskID, status, rows, bytes, err)
		a.emit("db:export:done", map[string]any{
			"taskId": taskID, "status": status, "rows": rows, "bytes": bytes,
			"path": absPath, "error": errMsg,
		})
	}()
	return nil
}

// DBCancelTableExport asks an active full-result export to stop. The job's
// completion event reports the cancelled outcome after cleanup.
func (a *App) DBCancelTableExport(taskID string) {
	a.dbTableExportMu.Lock()
	cancel := a.dbTableExports[taskID]
	a.dbTableExportMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (a *App) cancelDBTableExports() {
	a.dbTableExportMu.Lock()
	cancels := make([]context.CancelFunc, 0, len(a.dbTableExports))
	for _, cancel := range a.dbTableExports {
		cancels = append(cancels, cancel)
	}
	a.dbTableExportMu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
}
