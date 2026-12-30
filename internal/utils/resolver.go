package utils

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/AlecAivazis/survey/v2"
	"github.com/genesix/pkt/internal/db"
	"github.com/oklog/ulid/v2"
)

// ResolveProject resolves a project by name, ID, or current directory
func ResolveProject(input string) (*db.Project, error) {
	// Case 1: Current directory (".")
	if input == "." {
		cwd, err := os.Getwd()
		if err != nil {
			return nil, fmt.Errorf("failed to get current directory: %w", err)
		}
		return ResolveProjectByCWD(cwd)
	}

	// Case 2: Try by ID (ULID format)
	if isULID(input) {
		project, err := db.GetProjectByID(input)
		if err == nil {
			return project, nil
		}
		// If not found by ID, try by name
	}

	// Case 3: Try by name
	projects, err := db.GetProjectsByName(input)
	if err != nil {
		return nil, fmt.Errorf("failed to query projects: %w", err)
	}

	if len(projects) == 0 {
		return nil, fmt.Errorf("project not found: %s", input)
	}

	if len(projects) == 1 {
		return projects[0], nil
	}

	// Case 4: Multiple projects with same name - prompt user
	return selectProject(projects)
}

// selectProject prompts the user to select from multiple projects
func selectProject(projects []*db.Project) (*db.Project, error) {
	options := make([]string, len(projects))
	for i, p := range projects {
		options[i] = fmt.Sprintf("%s (%s) - %s", p.Name, p.ID, p.Path)
	}

	var selected string
	prompt := &survey.Select{
		Message: "Multiple projects found. Select one:",
		Options: options,
	}

	if err := survey.AskOne(prompt, &selected); err != nil {
		return nil, fmt.Errorf("project selection cancelled: %w", err)
	}

	// Find selected project
	for i, opt := range options {
		if opt == selected {
			return projects[i], nil
		}
	}

	return nil, fmt.Errorf("invalid selection")
}

// isULID checks if a string looks like a ULID
func isULID(s string) bool {
	if len(s) != 26 {
		return false
	}
	// Try to parse as ULID
	_, err := ulid.Parse(s)
	return err == nil
}

// GenerateID generates a new ULID for a project
func GenerateID() string {
	return strings.ToUpper(ulid.Make().String())
}

// ResolveProjectByCWD returns the project matching cwd or its nearest tracked ancestor.
func ResolveProjectByCWD(cwd string) (*db.Project, error) {
	return db.GetProjectByPathOrAncestor(cwd)
}

// ResolveSubproject chooses the target subproject inside project for cwd or an explicit flag.
// When multiple subprojects exist and cwd is at the project root with no "." entry, it prompts
// interactively if allowPrompt is true (otherwise returns an error listing valid names).
func ResolveSubproject(project *db.Project, cwd, subprojectFlag string, allowPrompt bool) (*Subproject, error) {
	subs := LoadOrBuildSubprojects(project)
	if len(subs) == 0 {
		return nil, fmt.Errorf("no subprojects configured for project %q", project.Name)
	}

	if strings.TrimSpace(subprojectFlag) != "" {
		sub, ok := FindSubproject(subs, subprojectFlag)
		if !ok {
			return nil, fmt.Errorf("subproject %q not found in %s (available: %s)", subprojectFlag, project.Name, formatSubprojectNames(subs))
		}
		return sub, nil
	}

	if len(subs) == 1 {
		return &subs[0], nil
	}

	if matched, ok := MatchSubprojectByCWD(project.Path, cwd, subs); ok {
		return matched, nil
	}

	if !allowPrompt {
		return nil, fmt.Errorf("multiple subprojects in %s; specify --subproject/-s (%s)", project.Name, formatSubprojectNames(subs))
	}

	return selectSubproject(project.Name, subs)
}

func selectSubproject(projectName string, subs []Subproject) (*Subproject, error) {
	options := make([]string, len(subs))
	for i, s := range subs {
		options[i] = fmt.Sprintf("%s (%s/%s) - %s", s.Name, s.Language, s.PM, s.Path)
	}

	var selected string
	prompt := &survey.Select{
		Message: fmt.Sprintf("Project '%s' has multiple subprojects. Select one:", projectName),
		Options: options,
	}
	if err := survey.AskOne(prompt, &selected); err != nil {
		return nil, fmt.Errorf("subproject selection cancelled: %w", err)
	}
	for i, opt := range options {
		if opt == selected {
			return &subs[i], nil
		}
	}
	return nil, fmt.Errorf("invalid subproject selection")
}

func formatSubprojectNames(subs []Subproject) string {
	names := make([]string, len(subs))
	for i, s := range subs {
		names[i] = s.Name
	}
	return strings.Join(names, ", ")
}

// ResolvePktPath takes a string like "@my-project/src/index.js" or "./local.txt"
// and resolves it to a full absolute filesystem path.
func ResolvePktPath(input string) (string, error) {
	if !strings.HasPrefix(input, "@") {
		// Standard file path
		return filepath.Abs(input)
	}

	// It's a project path. Extract project name and relative path.
	// Format: @project-name/rest/of/path
	pathWithoutAt := input[1:]
	
	// Find the first separator
	sepIdx := strings.IndexAny(pathWithoutAt, "/\\")
	
	var projectName, relativePath string
	if sepIdx == -1 {
		// Just @project-name
		projectName = pathWithoutAt
		relativePath = ""
	} else {
		projectName = pathWithoutAt[:sepIdx]
		relativePath = pathWithoutAt[sepIdx+1:]
	}

	proj, err := ResolveProject(projectName)
	if err != nil {
		return "", fmt.Errorf("could not resolve project '%s' from path '%s': %w", projectName, input, err)
	}

	cleanProjPath := filepath.Clean(proj.Path)
	if relativePath == "" {
		return cleanProjPath, nil
	}

	cleanRelativePath := filepath.Clean(relativePath)
	if filepath.IsAbs(cleanRelativePath) || cleanRelativePath == ".." || strings.HasPrefix(cleanRelativePath, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("project path %q escapes the root of project %q", input, projectName)
	}

	resolved := filepath.Join(cleanProjPath, cleanRelativePath)
	if !isWithinRoot(cleanProjPath, resolved) {
		return "", fmt.Errorf("project path %q escapes the root of project %q", input, projectName)
	}

	// Guard against symlink escapes, walking upward with os.Lstat so
	// non-existent target suffixes are still validated against their deepest
	// existing ancestor while dangling symlinks fail closed.
	realProjPath, err := filepath.EvalSymlinks(cleanProjPath)
	if err != nil {
		if os.IsNotExist(err) {
			return resolved, nil
		}
		return "", fmt.Errorf("could not resolve project root for %q: %w", projectName, err)
	}

	candidate := resolved
	for {
		_, lstatErr := os.Lstat(candidate)
		if lstatErr == nil {
			break
		}
		if !os.IsNotExist(lstatErr) {
			return "", fmt.Errorf("could not inspect project path %q: %w", input, lstatErr)
		}
		if candidate == cleanProjPath {
			break
		}
		parent := filepath.Dir(candidate)
		if parent == candidate {
			break
		}
		candidate = parent
	}

	realCandidate, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", fmt.Errorf("project path %q escapes or references an invalid symlink in project %q: %w", input, projectName, err)
	}
	if !isWithinRoot(realProjPath, realCandidate) {
		return "", fmt.Errorf("project path %q escapes the root of project %q", input, projectName)
	}
	return resolved, nil
}

func isWithinRoot(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil || filepath.IsAbs(rel) {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
