package session

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"time"

	"github.com/ys-ll/uniterm/backend/database"
	"github.com/ys-ll/uniterm/backend/log"
)

type DatabaseSession struct {
	baseSession
	db     *sql.DB
	dbType string
	closed bool
}

func NewDatabaseSession(id string) *DatabaseSession {
	return &DatabaseSession{
		baseSession: baseSession{
			id:          id,
			sessionType: "database",
			status:      StatusDisconnected,
		},
	}
}

// readOnlyDSNParams adds the session-level read-only fallback params for
// mysql/postgres: go-sql-driver turns unknown DSN params into per-connection
// SETs and pgx passes URL query params to the server as run-time GUCs, so
// the server itself refuses writes on EVERY pooled connection (CheckReadOnlySQL
// remains the primary gate — MySQL's session read-only blocks DML but not DDL).
// transaction_read_only needs MySQL 5.7+; on an older server the handshake
// fails visibly, which is the correct outcome for a read-only request rather
// than silently connecting writable.
func readOnlyDSNParams(config ConnectionConfig) string {
	if !config.DBReadonly {
		return config.DBParams
	}
	switch config.DBType {
	case "mysql":
		log.Writef("[DatabaseSession.Connect] readonly: adding transaction_read_only=1 to DSN")
		return joinDBParams(config.DBParams, "transaction_read_only=1")
	case "postgres":
		log.Writef("[DatabaseSession.Connect] readonly: adding default_transaction_read_only=on to DSN")
		return joinDBParams(config.DBParams, "default_transaction_read_only=on")
	}
	return config.DBParams
}

func joinDBParams(params, add string) string {
	if params == "" {
		return add
	}
	return add + "&" + params
}

func (s *DatabaseSession) Connect(config ConnectionConfig) error {
	log.Writef("[DatabaseSession.Connect] id=%s, dbType=%s, host=%s, port=%d, user=%s, dbName=%s",
		s.id, config.DBType, config.Host, config.Port, config.User, config.DBName)

	s.setStatus(StatusConnecting)

	s.dbType = config.DBType
	s.readonly = config.DBReadonly

	if config.Name != "" {
		s.title = config.Name
	} else if config.DBType == "sqlite" {
		// File-backed: title the session after the database file.
		s.title = filepath.Base(config.Host)
	} else {
		s.title = fmt.Sprintf("%s:%s@%s:%d", config.DBType, config.User, config.Host, config.Port)
	}

	// PostgreSQL-family connections may leave the database empty in the form;
	// the wire protocol needs one, so dial the conventional maintenance DB.
	// Other databases are reachable from the tree (each opens its own session).
	dbName := config.DBName
	if dbName == "" && database.IsPgFamily(config.DBType) {
		dbName = "postgres"
	}
	dsn, err := database.BuildDSN(config.DBType, config.Host, config.User, config.Password, dbName, readOnlyDSNParams(config), config.Port)
	if err != nil {
		log.Writef("[DatabaseSession.Connect] BuildDSN failed: %v", err)
		s.setStatus(StatusError)
		return err
	}
	log.Writef("[DatabaseSession.Connect] DSN built, opening database...")

	db, err := database.NewDBWithDial(config.DBType, dsn, dbProxyDial(config))
	if err != nil {
		log.Writef("[DatabaseSession.Connect] NewDB failed: %v", err)
		s.setStatus(StatusError)
		return err
	}

	db.SetMaxOpenConns(5)
	db.SetMaxIdleConns(2)
	db.SetConnMaxLifetime(5 * time.Minute)

	log.Writef("[DatabaseSession.Connect] db opened, pinging...")

	if err := db.Ping(); err != nil {
		log.Writef("[DatabaseSession.Connect] Ping failed: %v", err)
		db.Close()
		s.setStatus(StatusError)
		return fmt.Errorf("ping %s: %w", config.DBType, err)
	}

	log.Writef("[DatabaseSession.Connect] ping OK, connected successfully")
	s.db = db
	s.setStatus(StatusConnected)
	return nil
}

func (s *DatabaseSession) Disconnect() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	s.mu.Unlock()

	if s.db != nil {
		s.db.Close()
	}
	s.setStatus(StatusDisconnected)
	return nil
}

func (s *DatabaseSession) IsConnected() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.status == StatusConnected && s.db != nil
}

func (s *DatabaseSession) Write(data []byte) error {
	return nil
}

func (s *DatabaseSession) Resize(cols, rows int) error {
	return nil
}

// DB returns the underlying database/sql connection (used by Wails bindings).
func (s *DatabaseSession) DB() *sql.DB {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.db
}

// DBType returns the database type string.
func (s *DatabaseSession) DBType() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.dbType
}
