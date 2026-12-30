package cmd

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/AlecAivazis/survey/v2"
	"github.com/genesix/pkt/internal/config"
	"github.com/genesix/pkt/internal/db"
	"github.com/genesix/pkt/internal/utils"
	"github.com/spf13/cobra"
)

var (
	joinName string
	joinOpen bool
	joinYes  bool
)

var joinCmd = &cobra.Command{
	Use:     "join <project1> <project2> [projects...]",
	Aliases: []string{"group"},
	Short:   "Join multiple existing projects into one multi-language project",
	Long: `Combine two or more tracked projects into a single project folder with a shared pkt.json.

Each source project is moved into its own subfolder inside the new project directory
under projects_root. Any existing .git directories inside the moved subprojects are
left untouched (a warning is displayed).

Examples:
  pkt join backend frontend payments
  pkt group backend frontend --name my-shop
  pkt join api web -n my-app --open`,
	Args:              cobra.MinimumNArgs(2),
	ValidArgsFunction: completeProjects,
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load()
		if err != nil {
			return err
		}

		sources, err := resolveUniqueProjects(args)
		if err != nil {
			return err
		}
		if len(sources) < 2 {
			return fmt.Errorf("need at least 2 distinct projects to join")
		}

		// Validate source folders exist and target subfolder names don't collide.
		folderNames := make([]string, len(sources))
		seenFolders := make(map[string]string, len(sources))
		var gitRepos []string
		for i, p := range sources {
			info, err := os.Stat(p.Path)
			if err != nil || !info.IsDir() {
				return fmt.Errorf("project directory missing or invalid for %q: %s", p.Name, p.Path)
			}
			folderName := filepath.Base(p.Path)
			if prev, exists := seenFolders[folderName]; exists {
				return fmt.Errorf("cannot join: projects %q and %q both use folder name %q", prev, p.Name, folderName)
			}
			seenFolders[folderName] = p.Name
			folderNames[i] = folderName

			if _, err := os.Stat(filepath.Join(p.Path, ".git")); err == nil {
				gitRepos = append(gitRepos, p.Name)
			}
		}

		// Reject overlapping/nested source project folders.
		sep := string(os.PathSeparator)
		for i := 0; i < len(sources); i++ {
			a := filepath.Clean(sources[i].Path)
			for j := i + 1; j < len(sources); j++ {
				b := filepath.Clean(sources[j].Path)
				if strings.HasPrefix(b, a+sep) || strings.HasPrefix(a, b+sep) {
					return fmt.Errorf("cannot join: projects %q and %q overlap on disk (%s and %s)", sources[i].Name, sources[j].Name, a, b)
				}
			}
		}

		// Prompt for new project name like pkt create if --name wasn't provided.
		newName := strings.TrimSpace(joinName)
		if newName == "" {
			prompt := &survey.Input{
				Message: "New joined project name:",
			}
			if err := survey.AskOne(prompt, &newName, survey.WithValidator(survey.Required)); err != nil {
				return fmt.Errorf("cancelled: %w", err)
			}
			newName = strings.TrimSpace(newName)
		}
		if err := utils.ValidateProjectName(newName); err != nil {
			return err
		}

		projectsRoot, err := utils.ExpandPath(cfg.ProjectsRoot)
		if err != nil {
			return fmt.Errorf("failed to expand projects root: %w", err)
		}
		targetRoot := filepath.Join(projectsRoot, newName)
		if _, err := os.Stat(targetRoot); err == nil {
			return fmt.Errorf("target directory already exists: %s", targetRoot)
		}
		for _, p := range sources {
			cleanSrc := filepath.Clean(p.Path)
			cleanDst := filepath.Clean(targetRoot)
			if cleanDst == cleanSrc || strings.HasPrefix(cleanDst, cleanSrc+string(filepath.Separator)) {
				return fmt.Errorf("cannot join: destination %s is inside source project %s", cleanDst, cleanSrc)
			}
		}

		fmt.Printf("\nPlanned join into %s:\n", utils.ShortPath(targetRoot))
		for i, p := range sources {
			dst := filepath.Join(targetRoot, folderNames[i])
			fmt.Printf("  • %s (%s/%s): %s → %s\n", p.Name, p.Language, p.PackageManager, utils.ShortPath(p.Path), utils.ShortPath(dst))
		}
		if len(gitRepos) > 0 {
			fmt.Printf("\n⚠️  Warning: the following project(s) contain their own .git directory: %s\n", strings.Join(gitRepos, ", "))
			fmt.Println("   pkt will NOT modify or delete those .git folders; they will remain inside their subfolders.")
		}
		fmt.Println()

		if !joinYes {
			var confirm bool
			prompt := &survey.Confirm{
				Message: fmt.Sprintf("Move these %d projects into '%s' and combine them under one pkt project?", len(sources), newName),
				Default: false,
			}
			if err := survey.AskOne(prompt, &confirm); err != nil {
				return fmt.Errorf("cancelled: %w", err)
			}
			if !confirm {
				fmt.Println("Join cancelled.")
				return nil
			}
		}

		if err := os.MkdirAll(targetRoot, 0755); err != nil {
			return fmt.Errorf("failed to create joined project directory: %w", err)
		}

		type movedPair struct {
			src string
			dst string
		}
		var moved []movedPair
		rollbackMoves := func() {
			for i := len(moved) - 1; i >= 0; i-- {
				_ = moveProject(moved[i].dst, moved[i].src)
			}
			_ = os.RemoveAll(targetRoot)
		}

		var combinedSubs []utils.Subproject
		oldIDs := make([]string, len(sources))
		for i, p := range sources {
			dst := filepath.Join(targetRoot, folderNames[i])
			if err := moveProject(p.Path, dst); err != nil {
				rollbackMoves()
				return fmt.Errorf("failed to move %q to %s: %w", p.Name, dst, err)
			}
			moved = append(moved, movedPair{src: p.Path, dst: dst})
			oldIDs[i] = p.ID

			// Preserve existing subprojects if a source project was itself already grouped.
			existingSubs := utils.LoadOrBuildSubprojects(p)
			for _, s := range existingSubs {
				relPath := folderNames[i]
				if s.Path != "" && s.Path != "." {
					relPath = filepath.ToSlash(filepath.Join(folderNames[i], filepath.FromSlash(s.Path)))
				}
				subName := s.Name
				if len(existingSubs) == 1 && (subName == "" || subName == p.Name) {
					subName = folderNames[i]
				}
				combinedSubs = append(combinedSubs, utils.Subproject{
					Name:     subName,
					Path:     relPath,
					Language: s.Language,
					PM:       s.PM,
				})
			}
		}

		// Ensure subproject names stay unique inside the combined pkt.json.
		combinedSubs = deduplicateSubprojectNames(combinedSubs)

		manifest := &utils.PktManifest{
			Name:        newName,
			Subprojects: combinedSubs,
		}
		if err := utils.SavePktManifest(targetRoot, manifest); err != nil {
			rollbackMoves()
			return fmt.Errorf("failed to write %s: %w", utils.PktManifestFile, err)
		}

		langSummary, pmSummary := utils.SummarizeProjectLanguagePM(combinedSubs)
		newProject := &db.Project{
			ID:             utils.GenerateID(),
			Name:           newName,
			Path:           targetRoot,
			Language:       langSummary,
			PackageManager: pmSummary,
			CreatedAt:      time.Now(),
		}
		if err := db.ReplaceJoinedProjects(oldIDs, newProject); err != nil {
			rollbackMoves()
			return fmt.Errorf("failed to update database: %w", err)
		}

		depCount, warnings := utils.SyncAllSubprojectDependencies(newProject, combinedSubs)
		for _, w := range warnings {
			fmt.Printf("⚠️  Warning: %s\n", w)
		}

		fmt.Printf("✓ Joined %d projects into: %s\n", len(sources), newName)
		fmt.Printf("  ID: %s\n", newProject.ID)
		fmt.Printf("  Path: %s\n", newProject.Path)
		fmt.Printf("  Language: %s\n", newProject.Language)
		fmt.Printf("  Package Manager: %s\n", newProject.PackageManager)
		fmt.Printf("  Manifest: %s\n", utils.PktManifestFile)
		fmt.Printf("  Subprojects (%d):\n", len(combinedSubs))
		for _, s := range combinedSubs {
			fmt.Printf("    • %s (%s/%s) — %s\n", s.Name, s.Language, s.PM, s.Path)
		}
		if depCount > 0 {
			fmt.Printf("  Dependencies: %d synced\n", depCount)
		}

		if joinOpen && cfg.EditorCommand != "" {
			editorCmd := exec.Command(cfg.EditorCommand, newProject.Path)
			if err := editorCmd.Start(); err != nil {
				fmt.Printf("⚠️  Warning: failed to open editor: %v\n", err)
			} else {
				fmt.Printf("✓ Opening %s in %s\n", newName, cfg.EditorCommand)
			}
		}

		return nil
	},
}

func resolveUniqueProjects(refs []string) ([]*db.Project, error) {
	seen := make(map[string]bool, len(refs))
	var out []*db.Project
	for _, ref := range refs {
		p, err := utils.ResolveProject(ref)
		if err != nil {
			return nil, fmt.Errorf("failed to resolve project %q: %w", ref, err)
		}
		if seen[p.ID] {
			continue
		}
		seen[p.ID] = true
		out = append(out, p)
	}
	return out, nil
}

func deduplicateSubprojectNames(subs []utils.Subproject) []utils.Subproject {
	counts := make(map[string]int, len(subs))
	for _, s := range subs {
		counts[s.Name]++
	}
	out := make([]utils.Subproject, len(subs))
	for i, s := range subs {
		if counts[s.Name] > 1 {
			s.Name = s.Path
		}
		out[i] = s
	}
	return out
}

func init() {
	joinCmd.Flags().StringVarP(&joinName, "name", "n", "", "Name for the new joined project")
	joinCmd.Flags().BoolVarP(&joinOpen, "open", "o", false, "Open the joined project in editor after joining")
	joinCmd.Flags().BoolVarP(&joinYes, "yes", "y", false, "Skip confirmation prompt")
	rootCmd.AddCommand(joinCmd)
}
