package db

import (
	"fmt"
	"time"
)

// Dependency represents a project dependency
type Dependency struct {
	ID         int
	ProjectID  string
	Subproject string // relative subproject path (defaults to ".")
	Name       string
	Version    string
	DepType    string // "prod" or "dev"
	CreatedAt  time.Time
}

// SyncDependencies replaces all dependencies for a project's root subproject (".").
func SyncDependencies(projectID string, deps map[string]*Dependency) error {
	return SyncSubprojectDependencies(projectID, ".", deps)
}

// SyncSubprojectDependencies replaces all dependencies for one subproject inside a project.
func SyncSubprojectDependencies(projectID, subproject string, deps map[string]*Dependency) error {
	if DB == nil {
		return fmt.Errorf("database not connected")
	}
	if subproject == "" {
		subproject = "."
	}

	tx, err := DB.Begin()
	if err != nil {
		return fmt.Errorf("failed to start transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err = tx.Exec("DELETE FROM dependencies WHERE project_id = ? AND subproject = ?", projectID, subproject); err != nil {
		return fmt.Errorf("failed to delete existing dependencies: %w", err)
	}

	query := `
		INSERT INTO dependencies (project_id, subproject, name, version, dep_type, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`
	now := time.Now()
	for _, dep := range deps {
		if _, err := tx.Exec(query, projectID, subproject, dep.Name, dep.Version, dep.DepType, now); err != nil {
			return fmt.Errorf("failed to insert dependency: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}
	return nil
}

// ReplaceAllProjectDependencies replaces every dependency row for projectID across all subprojects.
func ReplaceAllProjectDependencies(projectID string, bySubproject map[string]map[string]*Dependency) error {
	if DB == nil {
		return fmt.Errorf("database not connected")
	}

	tx, err := DB.Begin()
	if err != nil {
		return fmt.Errorf("failed to start transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec("DELETE FROM dependencies WHERE project_id = ?", projectID); err != nil {
		return fmt.Errorf("failed to delete existing dependencies: %w", err)
	}

	query := `
		INSERT INTO dependencies (project_id, subproject, name, version, dep_type, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`
	now := time.Now()
	for sub, deps := range bySubproject {
		if sub == "" {
			sub = "."
		}
		for _, dep := range deps {
			if _, err := tx.Exec(query, projectID, sub, dep.Name, dep.Version, dep.DepType, now); err != nil {
				return fmt.Errorf("failed to insert dependency: %w", err)
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}
	return nil
}

// SubprojectPathRename maps an old relative subproject path to its new path.
type SubprojectPathRename struct {
	Old string
	New string
}

// RenameSubprojectDependencies updates the subproject key for dependency rows
// inside a single transaction.
func RenameSubprojectDependencies(projectID string, renames []SubprojectPathRename) error {
	if DB == nil {
		return fmt.Errorf("database not connected")
	}
	if len(renames) == 0 {
		return nil
	}

	tx, err := DB.Begin()
	if err != nil {
		return fmt.Errorf("failed to start transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.Prepare("UPDATE dependencies SET subproject = ? WHERE project_id = ? AND subproject = ?")
	if err != nil {
		return fmt.Errorf("failed to prepare dependency update: %w", err)
	}
	defer func() { _ = stmt.Close() }()

	for _, r := range renames {
		oldKey := r.Old
		if oldKey == "" {
			oldKey = "."
		}
		newKey := r.New
		if newKey == "" {
			newKey = "."
		}
		if oldKey == newKey {
			continue
		}
		if _, err := stmt.Exec(newKey, projectID, oldKey); err != nil {
			return fmt.Errorf("failed to rename dependencies for subproject %q: %w", oldKey, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}
	return nil
}

// GetDependencies retrieves all dependencies for a project across all subprojects.
func GetDependencies(projectID string) ([]*Dependency, error) {
	if DB == nil {
		return nil, fmt.Errorf("database not connected")
	}

	query := `
		SELECT id, project_id, subproject, name, version, dep_type, created_at
		FROM dependencies
		WHERE project_id = ?
		ORDER BY subproject, dep_type, name
	`

	rows, err := DB.Query(query, projectID)
	if err != nil {
		return nil, fmt.Errorf("failed to query dependencies: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var dependencies []*Dependency
	for rows.Next() {
		dep := &Dependency{}
		err := rows.Scan(
			&dep.ID,
			&dep.ProjectID,
			&dep.Subproject,
			&dep.Name,
			&dep.Version,
			&dep.DepType,
			&dep.CreatedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to scan dependency: %w", err)
		}
		dependencies = append(dependencies, dep)
	}

	return dependencies, nil
}

// GetSubprojectDependencies retrieves all dependencies for one subproject inside a project.
func GetSubprojectDependencies(projectID, subproject string) ([]*Dependency, error) {
	if DB == nil {
		return nil, fmt.Errorf("database not connected")
	}
	if subproject == "" {
		subproject = "."
	}

	query := `
		SELECT id, project_id, subproject, name, version, dep_type, created_at
		FROM dependencies
		WHERE project_id = ? AND subproject = ?
		ORDER BY dep_type, name
	`

	rows, err := DB.Query(query, projectID, subproject)
	if err != nil {
		return nil, fmt.Errorf("failed to query dependencies: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var dependencies []*Dependency
	for rows.Next() {
		dep := &Dependency{}
		err := rows.Scan(
			&dep.ID,
			&dep.ProjectID,
			&dep.Subproject,
			&dep.Name,
			&dep.Version,
			&dep.DepType,
			&dep.CreatedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to scan dependency: %w", err)
		}
		dependencies = append(dependencies, dep)
	}

	return dependencies, nil
}
