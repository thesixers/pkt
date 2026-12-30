package utils

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// CreateProjectDir creates a project directory and returns its absolute path
func CreateProjectDir(root, name string) (string, error) {
	if strings.TrimSpace(root) == "" {
		return "", fmt.Errorf("project root directory cannot be empty")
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

// GetDirSize recursively calculates the total size of a directory
func GetDirSize(path string) (int64, error) {
	var size int64
	err := filepath.Walk(path, func(_ string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			size += info.Size()
		}
		return err
	})
	return size, err
}

// ShortPath replaces the user's home directory with ~
func ShortPath(path string) string {
	home, err := os.UserHomeDir()
	if err == nil && strings.HasPrefix(path, home) {
		return "~" + strings.TrimPrefix(path, home)
	}
	return path
}
