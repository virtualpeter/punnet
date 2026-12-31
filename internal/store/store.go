package store

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

const schemaVersion = "1"

// DB is one open punnet SQLite database.
type DB struct {
	SQL  *sql.DB
	Home string
}

var (
	cacheMu sync.Mutex
	cache   = map[string]*DB{}
)

// Path is the SQLite file under home.
func Path(home string) string {
	return filepath.Join(home, "punnet.db")
}

// Open returns a cached handle for home, creating and migrating the database if needed.
func Open(home string) (*DB, error) {
	if home == "" {
		return nil, fmt.Errorf("home directory is required")
	}
	abs, err := filepath.Abs(home)
	if err != nil {
		abs = home
	}
	cacheMu.Lock()
	defer cacheMu.Unlock()
	if db, ok := cache[abs]; ok {
		return db, nil
	}
	if err := os.MkdirAll(home, 0o755); err != nil {
		return nil, err
	}
	sqlDB, err := sql.Open("sqlite", Path(home))
	if err != nil {
		return nil, fmt.Errorf("opening sqlite: %w", err)
	}
	if err := configure(sqlDB); err != nil {
		sqlDB.Close()
		return nil, err
	}
	db := &DB{SQL: sqlDB, Home: home}
	if err := db.migrateSchema(); err != nil {
		sqlDB.Close()
		return nil, err
	}
	if err := db.importLegacy(); err != nil {
		sqlDB.Close()
		return nil, err
	}
	_ = os.Chmod(Path(home), 0o600)
	cache[abs] = db
	return db, nil
}

func configure(db *sql.DB) error {
	pragmas := []string{
		`PRAGMA journal_mode=WAL`,
		`PRAGMA synchronous=NORMAL`,
		`PRAGMA busy_timeout=30000`,
		`PRAGMA foreign_keys=ON`,
	}
	for _, q := range pragmas {
		if _, err := db.Exec(q); err != nil {
			return fmt.Errorf("setting pragma: %w", err)
		}
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)
	return nil
}

func (db *DB) migrateSchema() error {
	if _, err := db.SQL.Exec(schema); err != nil {
		return fmt.Errorf("applying schema: %w", err)
	}
	if err := db.ensureHintColumns(); err != nil {
		return err
	}
	_, err := db.SQL.Exec(`INSERT OR IGNORE INTO meta (key, value) VALUES ('schema_version', ?)`, schemaVersion)
	return err
}

func (db *DB) ensureHintColumns() error {
	rows, err := db.SQL.Query(`PRAGMA table_info(hint_items)`)
	if err != nil {
		return err
	}
	defer rows.Close()
	have := map[string]bool{}
	for rows.Next() {
		var (
			cid, notnull, pk int
			name, ctype      string
			dflt             sql.NullString
		)
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return err
		}
		have[name] = true
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, col := range []string{"version_key", "version_path", "version_regex"} {
		if have[col] {
			continue
		}
		if _, err := db.SQL.Exec(`ALTER TABLE hint_items ADD COLUMN ` + col + ` TEXT NOT NULL DEFAULT ''`); err != nil {
			return fmt.Errorf("adding hint_items.%s: %w", col, err)
		}
	}
	return nil
}

// FormatTime stores a timestamp, or empty for the zero value.
func FormatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

// ParseTime reads a stored timestamp.
func ParseTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.UTC()
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC()
	}
	return time.Time{}
}

// BoolInt stores a bool as 0 or 1.
func BoolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

// IntBool reads a stored bool.
func IntBool(v int) bool {
	return v != 0
}

// Meta returns a meta value.
func (db *DB) Meta(key string) (string, error) {
	var value string
	err := db.SQL.QueryRow(`SELECT value FROM meta WHERE key = ?`, key).Scan(&value)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return value, err
}

// SetMeta writes a meta value.
func (db *DB) SetMeta(key, value string) error {
	_, err := db.SQL.Exec(`INSERT INTO meta (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}
