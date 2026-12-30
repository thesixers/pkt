package db

import (
	"database/sql"
	_ "embed"
	"fmt"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schemaSQL string

var DB *sql.DB

// dbPath returns the path to the SQLite database file.
// Honors PKT_CONFIG_PATH and PKT_CONFIG_DIR when set, matching internal/config.
func dbPath() (string, error) {
	if customPath := os.Getenv("PKT_CONFIG_PATH"); customPath != "" {
		return filepath.Join(filepath.Dir(customPath), "pkt2.db"), nil
	}
	if customDir := os.Getenv("PKT_CONFIG_DIR"); customDir != "" {
		return filepath.Join(customDir, "pkt2.db"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("failed to get home directory: %w", err)
	}
	return filepath.Join(home, ".pkt", "pkt2.db"), nil
}

// DBPath returns the resolved path to the SQLite database file.
func DBPath() (string, error) {
	return dbPath()
}

// Connect establishes a connection to the SQLite database
func Connect() error {
	path, err := dbPath()
	if err != nil {
		return err
	}

	// Ensure the directory exists
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("failed to create database directory: %w", err)
	}

	// Adopt legacy pkt.db automatically before opening pkt2.db.
	legacyPath := filepath.Join(dir, "pkt.db")
	dummyReport := &MigrationReport{LegacyDBPath: legacyPath, TargetDBPath: path}
	if err := migrateLegacyDBFile(legacyPath, path, dummyReport); err != nil {
		return err
	}

	// Open database connection
	DB, err = sql.Open("sqlite", path)
	if err != nil {
		return fmt.Errorf("failed to connect to database: %w", err)
	}

	// Enable foreign key support
	if _, err := DB.Exec("PRAGMA foreign_keys = ON"); err != nil {
		return fmt.Errorf("failed to enable foreign keys: %w", err)
	}

	// Test connection
	if err := DB.Ping(); err != nil {
		return fmt.Errorf("failed to ping database: %w", err)
	}

	// Run migrations (with backup safety) to ensure tables and schema are up to date
	if err := runMigrationsOn(DB, path, dummyReport); err != nil {
		return fmt.Errorf("failed to run migrations: %w", err)
	}

	return nil
}

// InitDB creates the database file and runs migrations
func InitDB() error {
	// Connect first (this will create the file if it doesn't exist)
	if err := Connect(); err != nil {
		return err
	}

	// Run migrations
	return RunMigrations()
}

// RunMigrations executes the schema SQL to create tables and indexes
func RunMigrations() error {
	if DB == nil {
		return fmt.Errorf("database connection not established")
	}

	return runMigrationsOn(DB, "", nil)
}

// migrateDependenciesSubprojectOn upgrades legacy dependencies tables that lack
// the subproject column so multiple subprojects inside one pkt project can
// track overlapping dependency names independently.
func migrateDependenciesSubprojectOn(conn *sql.DB) error {
	tx, err := conn.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	stmts := []string{
		`CREATE TABLE dependencies_new (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
			subproject TEXT NOT NULL DEFAULT '.',
			name TEXT NOT NULL,
			version TEXT NOT NULL,
			dep_type TEXT NOT NULL CHECK (dep_type IN ('prod', 'dev')),
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(project_id, subproject, name)
		)`,
		`INSERT INTO dependencies_new (id, project_id, subproject, name, version, dep_type, created_at)
		 SELECT id, project_id, '.', name, version, dep_type, created_at FROM dependencies`,
		`DROP TABLE dependencies`,
		`ALTER TABLE dependencies_new RENAME TO dependencies`,
		`CREATE INDEX IF NOT EXISTS idx_dependencies_project_id ON dependencies(project_id)`,
	}
	for _, stmt := range stmts {
		if _, err := tx.Exec(stmt); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Close closes the database connection
func Close() error {
	if DB != nil {
		return DB.Close()
	}
	return nil
}

// SetConfig is kept for API compatibility but is no longer needed for SQLite
func SetConfig(cfg interface{}) {
	// No-op for SQLite - database path is ~/.pkt/pkt2.db (or $PKT_CONFIG_DIR/pkt2.db)
}

// TestConnection tests the database connection without storing it
func TestConnection() error {
	path, err := dbPath()
	if err != nil {
		return err
	}

	// Ensure the directory exists
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("failed to create database directory: %w", err)
	}

	// Open database connection
	testDB, err := sql.Open("sqlite", path)
	if err != nil {
		return fmt.Errorf("failed to connect to database: %w", err)
	}
	defer func() { _ = testDB.Close() }()

	// Test connection
	if err := testDB.Ping(); err != nil {
		return fmt.Errorf("failed to ping database: %w", err)
	}

	return nil
}
