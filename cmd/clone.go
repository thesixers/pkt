package cmd

import (
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/genesix/pkt/internal/config"
	"github.com/genesix/pkt/internal/db"
	"github.com/genesix/pkt/internal/lang"
	"github.com/genesix/pkt/internal/pm"
	"github.com/genesix/pkt/internal/utils"
	"github.com/spf13/cobra"
)

var (
	cloneName    string
	cloneInstall bool
	cloneOpen    bool
)

var cloneCmd = &cobra.Command{
	Use:   "clone <repository>",
	Short: "Clone a git repository and track it",
	Long: `Clone a git repository into the pkt workspace and automatically track it.

The repository will be cloned to the workspace directory, language will be
auto-detected, and the project will be registered in the database.

Examples:
  pkt clone https://github.com/user/repo
  pkt clone git@github.com:user/repo.git
  pkt clone https://github.com/user/repo --name my-project
  pkt clone https://github.com/user/repo --install`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		repoURL := args[0]

		// Get workspace directory
		cfg, err := config.Load()
		if err != nil {
			return fmt.Errorf("failed to load config: %w", err)
		}

		// Determine project name
		projectName := cloneName
		if projectName == "" {
			projectName = extractRepoName(repoURL)
		}
		if err := utils.ValidateProjectName(projectName); err != nil {
			return err
		}

		// Target directory
		targetPath := filepath.Join(cfg.ProjectsRoot, projectName)

		// Check if directory already exists
		if _, err := os.Stat(targetPath); err == nil {
			return fmt.Errorf("directory already exists: %s", targetPath)
		}

		// Clone the repository
		fmt.Printf("📥 Cloning %s...\n", repoURL)
		cloneCmd := exec.Command("git", "clone", repoURL, targetPath)
		cloneCmd.Stdout = os.Stdout
		cloneCmd.Stderr = os.Stderr
		if err := cloneCmd.Run(); err != nil {
			return fmt.Errorf("failed to clone repository: %w", err)
		}

		// Preserve an existing committed pkt.json if present; otherwise auto-detect.
		var manifest *utils.PktManifest
		if existing, loadErr := utils.LoadPktManifest(targetPath); loadErr == nil && len(existing.Subprojects) > 0 {
			manifest = existing
			if manifest.Name == "" {
				manifest.Name = projectName
			}
		} else {
			var rootLang, rootPM string
			if detectedLang, err := lang.Detect(targetPath); err == nil {
				rootLang = detectedLang.Name()
				rootPM = detectedLang.DetectPackageManager(targetPath)
			}
			discovered, err := lang.DiscoverSubprojects(targetPath, lang.MaxDiscoverDepth)
			if err != nil {
				return fmt.Errorf("failed to scan subprojects: %w", err)
			}
			if rootLang == "" && len(discovered) == 0 {
				fmt.Printf("⚠️  Could not detect language, defaulting to JavaScript\n")
				defaultLang, _ := lang.Get("javascript")
				rootLang = defaultLang.Name()
				rootPM = defaultLang.DetectPackageManager(targetPath)
			}
			manifest = utils.BuildPktManifest(projectName, rootLang, rootPM, discovered)
			if err := utils.SavePktManifest(targetPath, manifest); err != nil {
				fmt.Printf("⚠️  Warning: failed to write %s: %v\n", utils.PktManifestFile, err)
			}
		}
		langSummary, pmSummary := utils.SummarizeProjectLanguagePM(manifest.Subprojects)

		// Generate project ID
		projectID := utils.GenerateID()

		// Create project in database
		project, err := db.CreateProject(projectID, projectName, targetPath, langSummary, pmSummary)
		if err != nil {
			return fmt.Errorf("failed to register project: %w", err)
		}

		// Sync dependencies for all subprojects
		_, warnings := utils.SyncAllSubprojectDependencies(project, manifest.Subprojects)
		for _, w := range warnings {
			fmt.Printf("⚠️  Warning: %s\n", w)
		}

		fmt.Println()
		fmt.Printf("✓ Cloned and registered: %s\n", projectName)
		fmt.Printf("  ID: %s\n", project.ID)
		fmt.Printf("  Path: %s\n", project.Path)
		fmt.Printf("  Language: %s\n", project.Language)
		fmt.Printf("  Package Manager: %s\n", project.PackageManager)
		fmt.Printf("  Manifest: %s\n", utils.PktManifestFile)
		if len(manifest.Subprojects) > 1 {
			fmt.Printf("  Subprojects (%d):\n", len(manifest.Subprojects))
			for _, s := range manifest.Subprojects {
				fmt.Printf("    • %s (%s/%s) — %s\n", s.Name, s.Language, s.PM, s.Path)
			}
		}

		// Optionally run install
		if cloneInstall {
			fmt.Println()
			fmt.Println("📦 Installing dependencies...")
			for _, s := range manifest.Subprojects {
				subPath, err := utils.SubprojectAbsPath(targetPath, s)
				if err != nil {
					return err
				}
				pkgMgr, err := pm.Get(s.Language, s.PM)
				if err != nil {
					return fmt.Errorf("failed to get package manager for %s: %w", s.Name, err)
				}
				if len(manifest.Subprojects) > 1 {
					fmt.Printf("  → %s (%s/%s)\n", s.Name, s.Language, s.PM)
				}
				if err := pkgMgr.Install(subPath); err != nil {
					return fmt.Errorf("failed to install dependencies for %s: %w", s.Name, err)
				}
			}
			fmt.Println("✓ Dependencies installed")
		}

		if cloneOpen && cfg.EditorCommand != "" {
			editorCmd := exec.Command(cfg.EditorCommand, project.Path)
			if err := editorCmd.Start(); err != nil {
				fmt.Printf("⚠️  Warning: failed to open editor: %v\n", err)
			} else {
				fmt.Printf("✓ Opening %s in %s\n", projectName, cfg.EditorCommand)
			}
		}

		return nil
	},
}

// extractRepoName extracts the repository name from a git URL
func extractRepoName(repoURL string) string {
	// Handle HTTPS URLs
	if strings.HasPrefix(repoURL, "https://") || strings.HasPrefix(repoURL, "http://") {
		u, err := url.Parse(repoURL)
		if err == nil {
			path := strings.TrimSuffix(u.Path, ".git")
			parts := strings.Split(path, "/")
			if len(parts) > 0 {
				return parts[len(parts)-1]
			}
		}
	}

	// Handle SSH URLs (git@github.com:user/repo.git)
	if strings.HasPrefix(repoURL, "git@") {
		parts := strings.Split(repoURL, ":")
		if len(parts) == 2 {
			path := strings.TrimSuffix(parts[1], ".git")
			pathParts := strings.Split(path, "/")
			if len(pathParts) > 0 {
				return pathParts[len(pathParts)-1]
			}
		}
	}

	// Fallback: just use the last path segment
	parts := strings.Split(strings.TrimSuffix(repoURL, ".git"), "/")
	return parts[len(parts)-1]
}

func init() {
	cloneCmd.Flags().StringVarP(&cloneName, "name", "n", "", "Custom name for the project")
	cloneCmd.Flags().BoolVarP(&cloneInstall, "install", "i", false, "Run install after cloning")
	cloneCmd.Flags().BoolVarP(&cloneOpen, "open", "o", false, "Open project in editor after cloning")
	rootCmd.AddCommand(cloneCmd)
}
