package utils

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/genesix/pkt/internal/db"
	"github.com/genesix/pkt/internal/lang"
)

// PktManifestFile is the per-project manifest filename stored in each project root.
const PktManifestFile = "pkt.json"

// Subproject represents a single language/package-manager unit inside a pkt project.
type Subproject struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	Language string `json:"language"`
	PM       string `json:"pm"`
}

// PktManifest describes a pkt project and its subprojects.
type PktManifest struct {
	Name        string       `json:"name"`
	Subprojects []Subproject `json:"subprojects"`
}

// LoadPktManifest reads pkt.json from projectPath.
func LoadPktManifest(projectPath string) (*PktManifest, error) {
	manifestPath := filepath.Join(projectPath, PktManifestFile)
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, err
	}
	var m PktManifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("failed to parse %s: %w", PktManifestFile, err)
	}
	seenPaths := make(map[string]bool, len(m.Subprojects))
	for i := range m.Subprojects {
		m.Subprojects[i].Path = normalizeSubprojectPath(m.Subprojects[i].Path)
		if m.Subprojects[i].Language != "" {
			m.Subprojects[i].Language = lang.NormalizeName(m.Subprojects[i].Language)
		}
		if _, err := SubprojectAbsPath(projectPath, m.Subprojects[i]); err != nil {
			return nil, fmt.Errorf("invalid %s: %w", PktManifestFile, err)
		}
		if seenPaths[m.Subprojects[i].Path] {
			return nil, fmt.Errorf("invalid %s: duplicate subproject path %q", PktManifestFile, m.Subprojects[i].Path)
		}
		seenPaths[m.Subprojects[i].Path] = true
	}
	return &m, nil
}

// SavePktManifest writes pkt.json into projectPath.
func SavePktManifest(projectPath string, m *PktManifest) error {
	normalized := &PktManifest{
		Name:        m.Name,
		Subprojects: make([]Subproject, len(m.Subprojects)),
	}
	for i, s := range m.Subprojects {
		normalized.Subprojects[i] = Subproject{
			Name:     s.Name,
			Path:     normalizeSubprojectPath(s.Path),
			Language: s.Language,
			PM:       s.PM,
		}
	}

	data, err := json.MarshalIndent(normalized, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal %s: %w", PktManifestFile, err)
	}
	data = append(data, '\n')

	manifestPath := filepath.Join(projectPath, PktManifestFile)
	if err := os.WriteFile(manifestPath, data, 0644); err != nil {
		return fmt.Errorf("failed to write %s: %w", PktManifestFile, err)
	}
	return nil
}

// LoadOrBuildSubprojects returns subprojects from pkt.json if present, or
// synthesizes a single root subproject from the database record for legacy projects.
func LoadOrBuildSubprojects(project *db.Project) []Subproject {
	if project == nil {
		return nil
	}
	if m, err := LoadPktManifest(project.Path); err == nil && len(m.Subprojects) > 0 {
		return m.Subprojects
	}
	return []Subproject{
		{
			Name:     project.Name,
			Path:     ".",
			Language: project.Language,
			PM:       project.PackageManager,
		},
	}
}

// BuildPktManifest constructs a PktManifest from optional root detection and discovered subprojects.
func BuildPktManifest(projectName, rootLang, rootPM string, discovered []lang.DiscoveredSubproject) *PktManifest {
	var subs []Subproject
	if rootLang != "" {
		name := projectName
		if len(discovered) > 0 {
			name = "root"
		}
		subs = append(subs, Subproject{
			Name:     name,
			Path:     ".",
			Language: rootLang,
			PM:       rootPM,
		})
	}

	nameCounts := make(map[string]int, len(discovered)+len(subs))
	for _, s := range subs {
		nameCounts[s.Name]++
	}
	for _, d := range discovered {
		nameCounts[d.Name]++
	}

	for _, d := range discovered {
		subName := d.Name
		if nameCounts[d.Name] > 1 {
			subName = normalizeSubprojectPath(d.RelPath)
		}
		subs = append(subs, Subproject{
			Name:     subName,
			Path:     normalizeSubprojectPath(d.RelPath),
			Language: d.Language,
			PM:       d.PackageManager,
		})
	}

	return &PktManifest{
		Name:        projectName,
		Subprojects: subs,
	}
}

// SummarizeProjectLanguagePM computes the summary language and PM stored on the projects row.
func SummarizeProjectLanguagePM(subs []Subproject) (string, string) {
	if len(subs) == 0 {
		return "", ""
	}
	if len(subs) == 1 {
		return subs[0].Language, subs[0].PM
	}

	langs := make(map[string]bool)
	pms := make(map[string]bool)
	var singleLang, singlePM string
	for _, s := range subs {
		if s.Language != "" {
			langs[s.Language] = true
			singleLang = s.Language
		}
		if s.PM != "" {
			pms[s.PM] = true
			singlePM = s.PM
		}
	}

	langSummary := lang.MultiLanguage
	if len(langs) == 1 {
		langSummary = singleLang
	}
	pmSummary := lang.MultiPM
	if len(pms) == 1 {
		pmSummary = singlePM
	}
	return langSummary, pmSummary
}

// UniqueLanguages returns the sorted unique languages across subprojects.
func UniqueLanguages(subs []Subproject) []string {
	seen := make(map[string]bool)
	for _, s := range subs {
		if s.Language != "" {
			seen[s.Language] = true
		}
	}
	out := make([]string, 0, len(seen))
	for l := range seen {
		out = append(out, l)
	}
	sort.Strings(out)
	return out
}

// IsGroupedManifest reports whether m represents a grouped/joined container project
// whose subprojects all live in subdirectories rather than at the project root (".").
func IsGroupedManifest(m *PktManifest) bool {
	if m == nil || len(m.Subprojects) == 0 {
		return false
	}
	for _, s := range m.Subprojects {
		if normalizeSubprojectPath(s.Path) == "." {
			return false
		}
	}
	return true
}

// HasLanguage reports whether a project contains at least one subproject with fullLang.
func HasLanguage(project *db.Project, fullLang string) bool {
	if project == nil {
		return false
	}
	for _, s := range LoadOrBuildSubprojects(project) {
		if s.Language == fullLang {
			return true
		}
	}
	return false
}

// SubprojectAbsPath resolves a subproject's absolute directory safely under projectRoot.
func SubprojectAbsPath(projectRoot string, sub Subproject) (string, error) {
	cleanRoot := filepath.Clean(projectRoot)
	rel := normalizeSubprojectPath(sub.Path)
	if rel == "." {
		return cleanRoot, nil
	}
	cleanRel := filepath.Clean(filepath.FromSlash(rel))
	if filepath.IsAbs(cleanRel) || cleanRel == ".." || strings.HasPrefix(cleanRel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("subproject path %q escapes project root", sub.Path)
	}
	abs := filepath.Join(cleanRoot, cleanRel)
	if !isWithinRoot(cleanRoot, abs) {
		return "", fmt.Errorf("subproject path %q escapes project root", sub.Path)
	}
	return abs, nil
}

// MatchSubprojectByCWD returns the longest-prefix subproject containing cwd.
// If cwd is at the project root and no "." subproject exists, it returns (nil, false).
func MatchSubprojectByCWD(projectRoot, cwd string, subs []Subproject) (*Subproject, bool) {
	cleanRoot := filepath.Clean(projectRoot)
	cleanCWD := filepath.Clean(cwd)

	var best *Subproject
	bestLen := -1
	for i := range subs {
		abs, err := SubprojectAbsPath(cleanRoot, subs[i])
		if err != nil {
			continue
		}
		if isWithinRoot(abs, cleanCWD) && len(abs) > bestLen {
			bestLen = len(abs)
			best = &subs[i]
		}
	}
	if best == nil {
		return nil, false
	}
	return best, true
}

// FindSubproject finds a subproject by exact name or normalized relative path.
func FindSubproject(subs []Subproject, ref string) (*Subproject, bool) {
	target := strings.TrimSpace(ref)
	targetPath := normalizeSubprojectPath(target)
	for i := range subs {
		if subs[i].Name == target || normalizeSubprojectPath(subs[i].Path) == targetPath {
			return &subs[i], true
		}
	}
	return nil, false
}

// SyncAllSubprojectDependencies parses and syncs dependencies for every subproject in project.
func SyncAllSubprojectDependencies(project *db.Project, subs []Subproject) (int, []string) {
	bySub := make(map[string]map[string]*db.Dependency, len(subs))
	total := 0
	var warnings []string

	for _, s := range subs {
		subPath, err := SubprojectAbsPath(project.Path, s)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("%s: %v", s.Name, err))
			continue
		}
		deps, err := ParseDependencies(subPath, s.Language)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("%s: failed to parse dependencies: %v", s.Name, err))
			continue
		}
		subKey := normalizeSubprojectPath(s.Path)
		for _, dep := range deps {
			dep.Subproject = subKey
		}
		bySub[subKey] = deps
		total += len(deps)
	}

	if err := db.ReplaceAllProjectDependencies(project.ID, bySub); err != nil {
		warnings = append(warnings, fmt.Sprintf("failed to sync dependencies: %v", err))
		return 0, warnings
	}
	return total, warnings
}

// UpdateSubprojectInManifest updates a matching subproject's language and PM in pkt.json
// and refreshes the summary language/PM stored in the database.
func UpdateSubprojectInManifest(project *db.Project, target Subproject, newLang, newPM string) error {
	subs := LoadOrBuildSubprojects(project)
	targetPath := normalizeSubprojectPath(target.Path)
	updated := false
	for i := range subs {
		if normalizeSubprojectPath(subs[i].Path) == targetPath {
			subs[i].Language = newLang
			subs[i].PM = newPM
			updated = true
			break
		}
	}
	if !updated {
		return fmt.Errorf("subproject %q not found in %s", target.Name, PktManifestFile)
	}

	manifest := &PktManifest{
		Name:        project.Name,
		Subprojects: subs,
	}
	if err := SavePktManifest(project.Path, manifest); err != nil {
		return err
	}
	langSummary, pmSummary := SummarizeProjectLanguagePM(subs)
	return db.UpdateProjectLang(project.ID, langSummary, pmSummary)
}

// UpdateProjectNameInManifest updates the top-level name in pkt.json if present.
func UpdateProjectNameInManifest(projectPath, newName string) error {
	m, err := LoadPktManifest(projectPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	m.Name = newName
	if len(m.Subprojects) == 1 && normalizeSubprojectPath(m.Subprojects[0].Path) == "." {
		m.Subprojects[0].Name = newName
	}
	return SavePktManifest(projectPath, m)
}

func normalizeSubprojectPath(p string) string {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" || trimmed == "." {
		return "."
	}
	clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(trimmed)))
	if clean == "" {
		return "."
	}
	return strings.TrimPrefix(clean, "./")
}
