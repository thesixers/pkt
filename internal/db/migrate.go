package db

import (
	"database/sql"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

const sqliteMagicHeader = "SQLite format 3\x00"

// MigrationReport summarizes actions taken while checking and migrating pkt databases.
type MigrationReport struct {
	LegacyDBPath         string
	TargetDBPath         string
	CopiedLegacyDB       bool
	ImportedLegacyRows   bool
	BackupPath           string
	AddedLanguageColumn  bool
	AddedSubprojectCol   bool
	MigratedProjects     int
	MigratedDependencies int
	Warnings             []string
}

// Changed reports whether any file or schema migration occurred.
func (r *MigrationReport) Changed() bool {
	if r == nil {
		return false
	}
	return r.CopiedLegacyDB || r.ImportedLegacyRows || r.AddedLanguageColumn || r.AddedSubprojectCol
}

// LegacyDBPath returns the path to the legacy pre-v1 SQLite database (pkt.db).
func LegacyDBPath() (string, error) {
	target, err := dbPath()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(target), "pkt.db"), nil
}

// EnsureMigrated checks for a legacy pkt.db, migrates it into pkt2.db if needed,
// and ensures the pkt2.db schema is up to date. It is safe and idempotent to run
// on first start, during pkt upgrade, or manually via pkt migrate.
func EnsureMigrated() (*MigrationReport, error) {
	targetPath, err := dbPath()
	if err != nil {
		return nil, err
	}
	legacyPath := filepath.Join(filepath.Dir(targetPath), "pkt.db")
	report := &MigrationReport{
		LegacyDBPath: legacyPath,
		TargetDBPath: targetPath,
	}

	if err := os.MkdirAll(filepath.Dir(targetPath), 0755); err != nil {
		return report, fmt.Errorf("failed to create database directory: %w", err)
	}

	// Step 1: Adopt legacy pkt.db if pkt2.db does not exist yet.
	if err := migrateLegacyDBFile(legacyPath, targetPath, report); err != nil {
		return report, err
	}

	// Step 2: Open pkt2.db (using a temporary handle if global DB is nil) and migrate schema.
	ownsConn := false
	conn := DB
	if conn == nil {
		var openErr error
		conn, openErr = sql.Open("sqlite", targetPath)
		if openErr != nil {
			return report, fmt.Errorf("failed to open database: %w", openErr)
		}
		if _, err := conn.Exec("PRAGMA foreign_keys = ON"); err != nil {
			_ = conn.Close()
			return report, fmt.Errorf("failed to enable foreign keys: %w", err)
		}
		if err := conn.Ping(); err != nil {
			_ = conn.Close()
			return report, fmt.Errorf("failed to ping database: %w", err)
		}
		ownsConn = true
	}
	defer func() {
		if ownsConn {
			_ = conn.Close()
		}
	}()

	if err := runMigrationsOn(conn, targetPath, report); err != nil {
		return report, err
	}

	// Step 3: If both pkt.db and pkt2.db existed and pkt2.db has zero projects
	// while pkt.db has projects, import rows from pkt.db safely.
	if !report.CopiedLegacyDB && fileExists(legacyPath) {
		if err := importLegacyRowsIfTargetEmpty(conn, legacyPath, targetPath, report); err != nil {
			report.Warnings = append(report.Warnings, fmt.Sprintf("could not import from legacy %s: %v", legacyPath, err))
		}
	}

	if report.Changed() {
		_ = conn.QueryRow("SELECT COUNT(*) FROM projects").Scan(&report.MigratedProjects)
		_ = conn.QueryRow("SELECT COUNT(*) FROM dependencies").Scan(&report.MigratedDependencies)
	}

	return report, nil
}

func migrateLegacyDBFile(legacyPath, targetPath string, report *MigrationReport) error {
	if !fileExists(legacyPath) || fileExists(targetPath) {
		return nil
	}
	if !isSQLiteFile(legacyPath) {
		report.Warnings = append(report.Warnings, fmt.Sprintf("skipped legacy %s: not a valid SQLite database", legacyPath))
		return nil
	}
	if err := copyFileAtomic(legacyPath, targetPath); err != nil {
		return fmt.Errorf("failed to copy legacy database %s to %s: %w", legacyPath, targetPath, err)
	}
	// Preserve any SQLite WAL/SHM sidecar files so uncommitted WAL transactions replay cleanly.
	for _, suffix := range []string{"-wal", "-shm"} {
		if fileExists(legacyPath + suffix) {
			if err := copyFileAtomic(legacyPath+suffix, targetPath+suffix); err != nil {
				return fmt.Errorf("failed to copy legacy database sidecar %s%s: %w", legacyPath, suffix, err)
			}
		}
	}
	report.CopiedLegacyDB = true
	return nil
}

func runMigrationsOn(conn *sql.DB, targetPath string, report *MigrationReport) error {
	hasProjects, err := tableExists(conn, "projects")
	if err != nil {
		return fmt.Errorf("failed to inspect projects table: %w", err)
	}

	needsLanguage := false
	if hasProjects {
		hasLang, err := columnExists(conn, "projects", "language")
		if err != nil {
			return fmt.Errorf("failed to inspect projects columns: %w", err)
		}
		needsLanguage = !hasLang
	}

	hasDeps, err := tableExists(conn, "dependencies")
	if err != nil {
		return fmt.Errorf("failed to inspect dependencies table: %w", err)
	}

	needsSubproject := false
	if hasDeps {
		hasSub, err := columnExists(conn, "dependencies", "subproject")
		if err != nil {
			return fmt.Errorf("failed to inspect dependencies columns: %w", err)
		}
		needsSubproject = !hasSub
	}

	// Back up an existing non-empty database file before mutating its schema.
	// Skip when we just copied from legacy pkt.db since pkt.db is already preserved intact.
	if (needsLanguage || needsSubproject) && targetPath != "" && report != nil && !report.CopiedLegacyDB && report.BackupPath == "" && nonEmptyFile(targetPath) {
		backupPath, err := backupDBFile(targetPath)
		if err != nil {
			return fmt.Errorf("failed to back up database before migration: %w", err)
		}
		report.BackupPath = backupPath
	}

	// Add projects.language BEFORE running schemaSQL so idx_projects_language succeeds.
	if needsLanguage {
		if _, err := conn.Exec(`ALTER TABLE projects ADD COLUMN language TEXT NOT NULL DEFAULT 'javascript'`); err != nil {
			return fmt.Errorf("failed to add language column to projects: %w", err)
		}
		if report != nil {
			report.AddedLanguageColumn = true
		}
	}

	if _, err := conn.Exec(schemaSQL); err != nil {
		return fmt.Errorf("failed to run migrations: %w", err)
	}

	if needsSubproject {
		if err := migrateDependenciesSubprojectOn(conn); err != nil {
			return fmt.Errorf("failed to migrate dependencies table: %w", err)
		}
		if report != nil {
			report.AddedSubprojectCol = true
		}
	}

	return nil
}

func importLegacyRowsIfTargetEmpty(targetConn *sql.DB, legacyPath, targetPath string, report *MigrationReport) error {
	if !isSQLiteFile(legacyPath) {
		return nil
	}

	var targetCount int
	if err := targetConn.QueryRow("SELECT COUNT(*) FROM projects").Scan(&targetCount); err != nil {
		return err
	}
	if targetCount > 0 {
		return nil
	}

	legacyConn, err := sql.Open("sqlite", legacyPath)
	if err != nil {
		return err
	}
	defer func() { _ = legacyConn.Close() }()

	hasProjects, err := tableExists(legacyConn, "projects")
	if err != nil || !hasProjects {
		return err
	}
	var legacyCount int
	if err := legacyConn.QueryRow("SELECT COUNT(*) FROM projects").Scan(&legacyCount); err != nil {
		return err
	}
	if legacyCount == 0 {
		return nil
	}

	if report.BackupPath == "" && nonEmptyFile(targetPath) {
		backupPath, err := backupDBFile(targetPath)
		if err != nil {
			return fmt.Errorf("failed to back up database before import: %w", err)
		}
		report.BackupPath = backupPath
	}

	hasLang, _ := columnExists(legacyConn, "projects", "language")
	projQuery := `SELECT id, name, path, 'javascript', package_manager, created_at FROM projects`
	if hasLang {
		projQuery = `SELECT id, name, path, language, package_manager, created_at FROM projects`
	}

	rows, err := legacyConn.Query(projQuery)
	if err != nil {
		return err
	}
	type legacyProj struct {
		id, name, path, lang, pm string
		createdAt                string
	}
	var projects []legacyProj
	for rows.Next() {
		var p legacyProj
		if err := rows.Scan(&p.id, &p.name, &p.path, &p.lang, &p.pm, &p.createdAt); err != nil {
			_ = rows.Close()
			return err
		}
		projects = append(projects, p)
	}
	if err := rows.Close(); err != nil {
		return err
	}

	type legacyDep struct {
		projectID, subproject, name, version, depType, createdAt string
	}
	var deps []legacyDep
	if hasDeps, _ := tableExists(legacyConn, "dependencies"); hasDeps {
		hasSub, _ := columnExists(legacyConn, "dependencies", "subproject")
		depQuery := `SELECT project_id, '.', name, version, dep_type, created_at FROM dependencies`
		if hasSub {
			depQuery = `SELECT project_id, subproject, name, version, dep_type, created_at FROM dependencies`
		}
		dRows, err := legacyConn.Query(depQuery)
		if err != nil {
			return err
		}
		for dRows.Next() {
			var d legacyDep
			if err := dRows.Scan(&d.projectID, &d.subproject, &d.name, &d.version, &d.depType, &d.createdAt); err != nil {
				_ = dRows.Close()
				return err
			}
			deps = append(deps, d)
		}
		if err := dRows.Close(); err != nil {
			return err
		}
	}

	tx, err := targetConn.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	for _, p := range projects {
		if _, err := tx.Exec(
			`INSERT OR IGNORE INTO projects (id, name, path, language, package_manager, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
			p.id, p.name, p.path, p.lang, p.pm, p.createdAt,
		); err != nil {
			return err
		}
	}
	for _, d := range deps {
		if _, err := tx.Exec(
			`INSERT OR IGNORE INTO dependencies (project_id, subproject, name, version, dep_type, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
			d.projectID, d.subproject, d.name, d.version, d.depType, d.createdAt,
		); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}

	report.ImportedLegacyRows = true
	return nil
}

func tableExists(conn *sql.DB, tableName string) (bool, error) {
	var name string
	err := conn.QueryRow(`SELECT name FROM sqlite_master WHERE type='table' AND name=?`, tableName).Scan(&name)
	if err == sql.ErrNoRows {
		return false, nil
	}
	return err == nil, err
}

func columnExists(conn *sql.DB, tableName, columnName string) (bool, error) {
	rows, err := conn.Query(fmt.Sprintf("PRAGMA table_info(%s)", tableName))
	if err != nil {
		return false, err
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var cid int
		var name, colType string
		var notNull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			return false, err
		}
		if name == columnName {
			return true, nil
		}
	}
	return false, rows.Err()
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func nonEmptyFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir() && info.Size() > 0
}

func isSQLiteFile(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()

	buf := make([]byte, len(sqliteMagicHeader))
	if _, err := io.ReadFull(f, buf); err != nil {
		return false
	}
	return string(buf) == sqliteMagicHeader
}

func backupDBFile(srcPath string) (string, error) {
	base := fmt.Sprintf("%s.bak-%s", srcPath, time.Now().Format("20060102-150405"))
	backupPath := base
	for i := 1; fileExists(backupPath); i++ {
		backupPath = fmt.Sprintf("%s-%d", base, i)
	}
	if err := copyFileAtomic(srcPath, backupPath); err != nil {
		return "", err
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if fileExists(srcPath + suffix) {
			if err := copyFileAtomic(srcPath+suffix, backupPath+suffix); err != nil {
				return "", err
			}
		}
	}
	return backupPath, nil
}

func copyFileAtomic(srcPath, dstPath string) error {
	src, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }()

	tmpPath := dstPath + ".tmp"
	dst, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := dst.Sync(); err != nil {
		_ = dst.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := dst.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return os.Rename(tmpPath, dstPath)
}
