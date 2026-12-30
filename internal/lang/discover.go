package lang

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	// MultiLanguage indicates a project containing subprojects in more than one language.
	MultiLanguage = "multi"
	// MultiPM indicates a project whose subprojects use more than one package manager.
	MultiPM = "multi"
	// MaxDiscoverDepth is the default maximum subdirectory depth scanned for subprojects.
	MaxDiscoverDepth = 2
)

// DiscoveredSubproject describes a language project detected in a subdirectory.
type DiscoveredSubproject struct {
	Name           string
	RelPath        string // slash-separated path relative to project root
	Language       string
	PackageManager string
}

var skippedSubprojectDirs = map[string]bool{
	"node_modules": true,
	"vendor":       true,
	"venv":         true,
	"__pycache__":  true,
	"target":       true,
	"dist":         true,
	"build":        true,
	"out":          true,
	"coverage":     true,
	"bin":          true,
}

// DiscoverSubprojects scans subdirectories under rootDir (never rootDir itself)
// up to maxDepth levels deep for supported language manifests.
// Once a directory matches a manifest, recursion stops inside that directory.
func DiscoverSubprojects(rootDir string, maxDepth int) ([]DiscoveredSubproject, error) {
	if maxDepth < 1 {
		maxDepth = MaxDiscoverDepth
	}
	cleanRoot := filepath.Clean(rootDir)

	var found []DiscoveredSubproject
	var walk func(dir string, depth int) error
	walk = func(dir string, depth int) error {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			name := entry.Name()
			if strings.HasPrefix(name, ".") || skippedSubprojectDirs[name] {
				continue
			}
			subDir := filepath.Join(dir, name)
			if detected, err := Detect(subDir); err == nil {
				rel, err := filepath.Rel(cleanRoot, subDir)
				if err != nil {
					return err
				}
				found = append(found, DiscoveredSubproject{
					Name:           name,
					RelPath:        filepath.ToSlash(rel),
					Language:       detected.Name(),
					PackageManager: detected.DetectPackageManager(subDir),
				})
				continue
			}
			if depth < maxDepth {
				if err := walk(subDir, depth+1); err != nil {
					return err
				}
			}
		}
		return nil
	}

	if err := walk(cleanRoot, 1); err != nil {
		return nil, err
	}

	sort.Slice(found, func(i, j int) bool {
		return found[i].RelPath < found[j].RelPath
	})
	return found, nil
}
