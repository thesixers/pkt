package utils

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ValidateProjectName rejects empty, dot, or path-escaping project names.
func ValidateProjectName(name string) error {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return fmt.Errorf("project name cannot be empty")
	}
	if trimmed == "." || trimmed == ".." {
		return fmt.Errorf("invalid project name %q", name)
	}
	if strings.ContainsAny(name, `/\`) || strings.ContainsRune(name, '\x00') {
		return fmt.Errorf("invalid project name %q: must not contain path separators", name)
	}
	return nil
}

// CreateProjectDir creates a project directory and returns its absolute path
func CreateProjectDir(root, name string) (string, error) {
	if strings.TrimSpace(root) == "" {
		return "", fmt.Errorf("project root directory cannot be empty")
	}
	if err := ValidateProjectName(name); err != nil {
		return "", err
	}

	// Expand home directory and resolve to absolute path safely
	expandedRoot, err := ExpandPath(root)
	if err != nil {
		return "", err
	}

	// Create absolute path
	projectPath := filepath.Join(expandedRoot, name)

	// Check if directory already exists
	if _, err := os.Stat(projectPath); err == nil {
		return "", fmt.Errorf("directory already exists: %s", projectPath)
	}

	// Create directory
	if err := os.MkdirAll(projectPath, 0755); err != nil {
		return "", fmt.Errorf("failed to create directory: %w", err)
	}

	// Return absolute path
	absPath, err := filepath.Abs(projectPath)
	if err != nil {
		return "", fmt.Errorf("failed to get absolute path: %w", err)
	}

	return absPath, nil
}

// DeleteProjectDir removes a project directory
func DeleteProjectDir(path string) error {
	// Check if directory exists
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return fmt.Errorf("directory does not exist: %s", path)
	}

	// Remove directory and all contents
	if err := os.RemoveAll(path); err != nil {
		return fmt.Errorf("failed to delete directory: %w", err)
	}

	return nil
}

// IsInsideProject checks if the current directory is inside a project
func IsInsideProject(db interface{}, currentPath string) (bool, string, error) {
	// This is a placeholder - will be implemented with db access
	// For now, just return false
	return false, "", nil
}

// ExpandPath expands ~ in paths to home directory and converts to absolute path
func ExpandPath(path string) (string, error) {
	if len(path) == 0 {
		return path, nil
	}

	// Handle ~ prefix (both "~" alone and "~/...")
	if path == "~" {
		return os.UserHomeDir()
	}
	if len(path) >= 2 && path[:2] == "~/" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("failed to get home directory: %w", err)
		}
		path = filepath.Join(home, path[2:])
	}

	// Always return absolute path to ensure consistent comparisons
	return filepath.Abs(path)
}

// GetDirSize recursively calculates the total size of a directory, skipping unreadable entries.
func GetDirSize(path string) (int64, error) {
	var size int64
	err := filepath.Walk(path, func(_ string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			if info != nil && info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if info != nil && !info.IsDir() {
			size += info.Size()
		}
		return nil
	})
	return size, err
}

// ShortPath replaces the user's home directory with ~ using a path-separator boundary.
func ShortPath(path string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return path
	}
	cleanHome := filepath.Clean(home)
	cleanPath := filepath.Clean(path)
	if cleanPath == cleanHome {
		return "~"
	}
	sep := string(os.PathSeparator)
	prefix := cleanHome
	if !strings.HasSuffix(prefix, sep) {
		prefix += sep
	}
	if strings.HasPrefix(cleanPath, prefix) {
		return "~" + sep + strings.TrimPrefix(cleanPath, prefix)
	}
	return path
}
