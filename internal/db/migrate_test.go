package db

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func createLegacyV0DB(t *testing.T, dbFile string) {
	t.Helper()
	conn, err := sql.Open("sqlite", dbFile)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()

	// Pre-v1 pkt.db schema: no projects.language and no dependencies.subproject.
	schema := `
		CREATE TABLE projects (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			path TEXT NOT NULL UNIQUE,
			package_manager TEXT NOT NULL,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		);
		CREATE TABLE dependencies (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
			name TEXT NOT NULL,
			version TEXT NOT NULL,
			dep_type TEXT NOT NULL CHECK (dep_type IN ('prod', 'dev')),
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(project_id, name)
		);
		INSERT INTO projects (id, name, path, package_manager) VALUES ('LEG01', 'old-app', '/tmp/old-app', 'npm');
		INSERT INTO dependencies (project_id, name, version, dep_type) VALUES ('LEG01', 'react', '^18.2.0', 'prod');
	`
	if _, err := conn.Exec(schema); err != nil {
		t.Fatal(err)
	}
}

func TestEnsureMigratedCopiesLegacyDBAndUpgradesSchema(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PKT_CONFIG_DIR", dir)
	prev := DB
	DB = nil
	t.Cleanup(func() {
		if DB != nil {
			_ = DB.Close()
		}
		DB = prev
	})

	legacyPath := filepath.Join(dir, "pkt.db")
	createLegacyV0DB(t, legacyPath)

	report, err := EnsureMigrated()
	if err != nil {
		t.Fatalf("EnsureMigrated() error = %v", err)
	}
	if !report.CopiedLegacyDB {
		t.Error("expected CopiedLegacyDB = true")
	}
	if !report.AddedLanguageColumn {
		t.Error("expected AddedLanguageColumn = true")
	}
	if !report.AddedSubprojectCol {
		t.Error("expected AddedSubprojectCol = true")
	}
	if report.BackupPath != "" {
		t.Errorf("expected no redundant BackupPath when CopiedLegacyDB=true (original pkt.db is preserved), got %q", report.BackupPath)
	}
	if report.MigratedProjects != 1 || report.MigratedDependencies != 1 {
		t.Errorf("unexpected counts: projects=%d deps=%d", report.MigratedProjects, report.MigratedDependencies)
	}

	// Original pkt.db must remain preserved.
	if _, err := os.Stat(legacyPath); err != nil {
		t.Errorf("expected original pkt.db to remain intact: %v", err)
	}

	// Second run must be an idempotent no-op.
	second, err := EnsureMigrated()
	if err != nil {
		t.Fatalf("second EnsureMigrated() error = %v", err)
	}
	if second.Changed() {
		t.Errorf("expected second run to be a no-op, got: %+v", second)
	}

	// Verify migrated project and dependency via normal Connect()/queries.
	if err := Connect(); err != nil {
		t.Fatalf("Connect() error = %v", err)
	}
	p, err := GetProjectByID("LEG01")
	if err != nil {
		t.Fatalf("GetProjectByID(LEG01) error = %v", err)
	}
	if p.Language != "javascript" || p.PackageManager != "npm" {
		t.Errorf("unexpected migrated project: %+v", p)
	}
	deps, err := GetDependencies("LEG01")
	if err != nil || len(deps) != 1 || deps[0].Subproject != "." || deps[0].Name != "react" {
		t.Fatalf("unexpected migrated deps: (%+v, %v)", deps, err)
	}
}

func TestEnsureMigratedImportsIntoEmptyTarget(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PKT_CONFIG_DIR", dir)
	prev := DB
	DB = nil
	t.Cleanup(func() {
		if DB != nil {
			_ = DB.Close()
		}
		DB = prev
	})

	createLegacyV0DB(t, filepath.Join(dir, "pkt.db"))

	// Pre-create an empty pkt2.db with current schema.
	targetPath := filepath.Join(dir, "pkt2.db")
	conn, err := sql.Open("sqlite", targetPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(schemaSQL); err != nil {
		_ = conn.Close()
		t.Fatal(err)
	}
	_ = conn.Close()

	report, err := EnsureMigrated()
	if err != nil {
		t.Fatalf("EnsureMigrated() error = %v", err)
	}
	if !report.ImportedLegacyRows {
		t.Error("expected ImportedLegacyRows = true when pkt2.db was empty")
	}
	if report.MigratedProjects != 1 || report.MigratedDependencies != 1 {
		t.Errorf("unexpected counts: projects=%d deps=%d", report.MigratedProjects, report.MigratedDependencies)
	}
}

func TestEnsureMigratedSkipsNonEmptyTarget(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PKT_CONFIG_DIR", dir)
	prev := DB
	DB = nil
	t.Cleanup(func() {
		if DB != nil {
			_ = DB.Close()
		}
		DB = prev
	})

	createLegacyV0DB(t, filepath.Join(dir, "pkt.db"))

	conn, err := sql.Open("sqlite", filepath.Join(dir, "pkt2.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(schemaSQL); err != nil {
		_ = conn.Close()
		t.Fatal(err)
	}
	if _, err := conn.Exec(`INSERT INTO projects (id, name, path, language, package_manager) VALUES ('CUR01', 'current', '/tmp/current', 'go', 'go')`); err != nil {
		_ = conn.Close()
		t.Fatal(err)
	}
	_ = conn.Close()

	report, err := EnsureMigrated()
	if err != nil {
		t.Fatalf("EnsureMigrated() error = %v", err)
	}
	if report.Changed() {
		t.Errorf("expected non-empty pkt2.db not to be overwritten/imported, got: %+v", report)
	}
}

func TestEnsureMigratedSkipsCorruptLegacyFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PKT_CONFIG_DIR", dir)
	prev := DB
	DB = nil
	t.Cleanup(func() {
		if DB != nil {
			_ = DB.Close()
		}
		DB = prev
	})

	if err := os.WriteFile(filepath.Join(dir, "pkt.db"), []byte("not a sqlite db"), 0644); err != nil {
		t.Fatal(err)
	}

	report, err := EnsureMigrated()
	if err != nil {
		t.Fatalf("EnsureMigrated() error = %v", err)
	}
	if report.CopiedLegacyDB {
		t.Error("expected corrupt pkt.db not to be copied")
	}
	if len(report.Warnings) == 0 {
		t.Error("expected warning for corrupt legacy pkt.db")
	}
}

func TestBackupDBFileUniqueSameSecondAndSidecars(t *testing.T) {
	dir := t.TempDir()
	dbFile := filepath.Join(dir, "pkt2.db")
	if err := os.WriteFile(dbFile, []byte("db-data"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dbFile+"-wal", []byte("wal-data"), 0644); err != nil {
		t.Fatal(err)
	}

	b1, err := backupDBFile(dbFile)
	if err != nil {
		t.Fatal(err)
	}
	b2, err := backupDBFile(dbFile)
	if err != nil {
		t.Fatal(err)
	}
	if b1 == b2 {
		t.Errorf("expected distinct backup paths in same second, both were %q", b1)
	}
	if _, err := os.Stat(b1 + "-wal"); err != nil {
		t.Errorf("expected WAL sidecar copied for backup %q: %v", b1, err)
	}
}
