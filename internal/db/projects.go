package db

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Project represents a tracked project
type Project struct {
	ID             string
	Name           string
	Path           string
	Language       string
	PackageManager string
	CreatedAt      time.Time
}

// CreateProject inserts a new project into the database
func CreateProject(id, name, path, language, pm string) (*Project, error) {
	if DB == nil {
		return nil, fmt.Errorf("database not connected")
	}

	project := &Project{
		ID:             id,
		Name:           name,
		Path:           path,
		Language:       language,
		PackageManager: pm,
		CreatedAt:      time.Now(),
	}

	query := `
		INSERT INTO projects (id, name, path, language, package_manager, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`

	_, err := DB.Exec(query, project.ID, project.Name, project.Path, project.Language, project.PackageManager, project.CreatedAt)
	if err != nil {
		return nil, fmt.Errorf("failed to create project: %w", err)
	}

	return project, nil
}

// GetProjectByID retrieves a project by its ID
func GetProjectByID(id string) (*Project, error) {
	if DB == nil {
		return nil, fmt.Errorf("database not connected")
	}

	project := &Project{}
	query := `SELECT id, name, path, language, package_manager, created_at FROM projects WHERE id = ?`

	err := DB.QueryRow(query, id).Scan(
		&project.ID,
		&project.Name,
		&project.Path,
		&project.Language,
		&project.PackageManager,
		&project.CreatedAt,
	)

	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("project not found")
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get project: %w", err)
	}

	return project, nil
}

// GetProjectByPath retrieves a project by its filesystem path
func GetProjectByPath(path string) (*Project, error) {
	if DB == nil {
		return nil, fmt.Errorf("database not connected")
	}

	project := &Project{}
	query := `SELECT id, name, path, language, package_manager, created_at FROM projects WHERE path = ?`

	err := DB.QueryRow(query, path).Scan(
		&project.ID,
		&project.Name,
		&project.Path,
		&project.Language,
		&project.PackageManager,
		&project.CreatedAt,
	)

	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("project not found")
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get project: %w", err)
	}

	return project, nil
}

// GetProjectsByName retrieves all projects with a given name (duplicates allowed)
func GetProjectsByName(name string) ([]*Project, error) {
	if DB == nil {
		return nil, fmt.Errorf("database not connected")
	}

	query := `SELECT id, name, path, language, package_manager, created_at FROM projects WHERE name = ? ORDER BY created_at DESC`

	rows, err := DB.Query(query, name)
	if err != nil {
		return nil, fmt.Errorf("failed to query projects: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var projects []*Project
	for rows.Next() {
		project := &Project{}
		err := rows.Scan(
			&project.ID,
			&project.Name,
			&project.Path,
			&project.Language,
			&project.PackageManager,
			&project.CreatedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to scan project: %w", err)
		}
		projects = append(projects, project)
	}

	return projects, nil
}

// GetProjectsByLanguage retrieves all projects with a given language
func GetProjectsByLanguage(language string) ([]*Project, error) {
	if DB == nil {
		return nil, fmt.Errorf("database not connected")
	}

	query := `SELECT id, name, path, language, package_manager, created_at FROM projects WHERE language = ? ORDER BY created_at DESC`

	rows, err := DB.Query(query, language)
	if err != nil {
		return nil, fmt.Errorf("failed to query projects: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var projects []*Project
	for rows.Next() {
		project := &Project{}
		err := rows.Scan(
			&project.ID,
			&project.Name,
			&project.Path,
			&project.Language,
			&project.PackageManager,
			&project.CreatedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to scan project: %w", err)
		}
		projects = append(projects, project)
	}

	return projects, nil
}

// ListAllProjects retrieves all projects from the database
func ListAllProjects() ([]*Project, error) {
	if DB == nil {
		return nil, fmt.Errorf("database not connected")
	}

	query := `SELECT id, name, path, language, package_manager, created_at FROM projects ORDER BY created_at DESC`

	rows, err := DB.Query(query)
	if err != nil {
		return nil, fmt.Errorf("failed to query projects: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var projects []*Project
	for rows.Next() {
		project := &Project{}
		err := rows.Scan(
			&project.ID,
			&project.Name,
			&project.Path,
			&project.Language,
			&project.PackageManager,
			&project.CreatedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to scan project: %w", err)
		}
		projects = append(projects, project)
	}

	return projects, nil
}

// DeleteProject removes a project from the database
func DeleteProject(id string) error {
	if DB == nil {
		return fmt.Errorf("database not connected")
	}

	query := `DELETE FROM projects WHERE id = ?`
	result, err := DB.Exec(query, id)
	if err != nil {
		return fmt.Errorf("failed to delete project: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to check rows affected: %w", err)
	}

	if rowsAffected == 0 {
		return fmt.Errorf("project not found")
	}

	return nil
}

// UpdateProjectPM updates the package manager for a project
func UpdateProjectPM(id, pm string) error {
	if DB == nil {
		return fmt.Errorf("database not connected")
	}

	query := `UPDATE projects SET package_manager = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`
	result, err := DB.Exec(query, pm, id)
	if err != nil {
		return fmt.Errorf("failed to update project: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to check rows affected: %w", err)
	}

	if rowsAffected == 0 {
		return fmt.Errorf("project not found")
	}

	return nil
}

// UpdateProjectLang updates the language and package manager for a project
func UpdateProjectLang(id, language, pm string) error {
	if DB == nil {
		return fmt.Errorf("database not connected")
	}

	query := `UPDATE projects SET language = ?, package_manager = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`
	result, err := DB.Exec(query, language, pm, id)
	if err != nil {
		return fmt.Errorf("failed to update project language: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to check rows affected: %w", err)
	}

	if rowsAffected == 0 {
		return fmt.Errorf("project not found")
	}

	return nil
}

// RenameProject updates the name of a project
func RenameProject(id, newName string) error {
	if DB == nil {
		return fmt.Errorf("database not connected")
	}

	query := `UPDATE projects SET name = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`
	result, err := DB.Exec(query, newName, id)
	if err != nil {
		return fmt.Errorf("failed to rename project: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to check rows affected: %w", err)
	}

	if rowsAffected == 0 {
		return fmt.Errorf("project not found")
	}

	return nil
}

// RenameProjectWithPath updates both the name and path of a project
func RenameProjectWithPath(id, newName, newPath string) error {
	if DB == nil {
		return fmt.Errorf("database not connected")
	}

	query := `UPDATE projects SET name = ?, path = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`
	result, err := DB.Exec(query, newName, newPath, id)
	if err != nil {
		return fmt.Errorf("failed to rename project: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to check rows affected: %w", err)
	}

	if rowsAffected == 0 {
		return fmt.Errorf("project not found")
	}

	return nil
}

// GetProjectByPathOrAncestor returns the project matching targetPath exactly,
// or the longest tracked project path that contains targetPath.
func GetProjectByPathOrAncestor(targetPath string) (*Project, error) {
	if DB == nil {
		return nil, fmt.Errorf("database not connected")
	}

	cleanTarget := filepath.Clean(targetPath)
	if project, err := GetProjectByPath(cleanTarget); err == nil {
		return project, nil
	}

	projects, err := ListAllProjects()
	if err != nil {
		return nil, err
	}

	sep := string(os.PathSeparator)
	var best *Project
	bestLen := -1
	for _, p := range projects {
		cleanP := filepath.Clean(p.Path)
		prefix := cleanP
		if !strings.HasSuffix(prefix, sep) {
			prefix += sep
		}
		if (cleanTarget == cleanP || strings.HasPrefix(cleanTarget, prefix)) && len(cleanP) > bestLen {
			best = p
			bestLen = len(cleanP)
		}
	}
	if best == nil {
		return nil, fmt.Errorf("project not found")
	}
	return best, nil
}

// ReplaceJoinedProjects atomically removes oldIDs and inserts newProject when
// joining multiple existing standalone projects into one folder/project.
func ReplaceJoinedProjects(oldIDs []string, newProject *Project) error {
	if DB == nil {
		return fmt.Errorf("database not connected")
	}

	tx, err := DB.Begin()
	if err != nil {
		return fmt.Errorf("failed to start transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	for _, id := range oldIDs {
		if _, err := tx.Exec("DELETE FROM projects WHERE id = ?", id); err != nil {
			return fmt.Errorf("failed to remove old project %s: %w", id, err)
		}
	}

	createdAt := newProject.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now()
		newProject.CreatedAt = createdAt
	}
	if _, err := tx.Exec(
		`INSERT INTO projects (id, name, path, language, package_manager, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		newProject.ID, newProject.Name, newProject.Path, newProject.Language, newProject.PackageManager, createdAt,
	); err != nil {
		return fmt.Errorf("failed to insert joined project: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}
	return nil
}

// AppendToJoinedProject atomically removes oldIDs and updates the target
// project's summary language and package manager.
func AppendToJoinedProject(oldIDs []string, targetID, language, pm string) error {
	if DB == nil {
		return fmt.Errorf("database not connected")
	}

	tx, err := DB.Begin()
	if err != nil {
		return fmt.Errorf("failed to start transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	for _, id := range oldIDs {
		if _, err := tx.Exec("DELETE FROM projects WHERE id = ?", id); err != nil {
			return fmt.Errorf("failed to remove old project %s: %w", id, err)
		}
	}

	result, err := tx.Exec(
		`UPDATE projects SET language = ?, package_manager = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`,
		language, pm, targetID,
	)
	if err != nil {
		return fmt.Errorf("failed to update target project: %w", err)
	}
	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to check rows affected: %w", err)
	}
	if rowsAffected == 0 {
		return fmt.Errorf("target project not found")
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}
	return nil
}
