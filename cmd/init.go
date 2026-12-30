package cmd

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/AlecAivazis/survey/v2"
	"github.com/genesix/pkt/internal/config"
	"github.com/genesix/pkt/internal/db"
	"github.com/genesix/pkt/internal/lang"
	"github.com/genesix/pkt/internal/utils"
	"github.com/spf13/cobra"
)

var initCmd = &cobra.Command{
	Use:   "init [path]",
	Short: "Initialize an existing project for pkt management",
	Long: `Initialize an existing project for pkt management.
This command takes an existing project folder and adds it to pkt's tracking system.

Supports: JavaScript, Python, Go, Rust projects.

If the project is outside pkt's projects folder, it will be moved there.
The project language is auto-detected from manifest files.

Examples:
  pkt init .                        # Initialize current directory
  pkt init /path/to/my-project      # Initialize a specific project`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		// Get the path (default to current directory)
		inputPath := "."
		if len(args) > 0 {
			inputPath = args[0]
		}

		// Resolve the path to absolute
		absPath, err := filepath.Abs(inputPath)
		if err != nil {
			return fmt.Errorf("failed to resolve path: %w", err)
		}

		// SAFETY CHECK: Prevent initializing system-critical directories
		homeDir, _ := os.UserHomeDir()
		if absPath == "/" || absPath == homeDir || absPath == "/etc" || absPath == "/usr" || absPath == "/var" {
			return fmt.Errorf("DANGER: Cannot initialize and move critical system directories (%s)", absPath)
		}

		// Check if folder exists
		info, err := os.Stat(absPath)
		if err != nil {
			if os.IsNotExist(err) {
				return fmt.Errorf("path does not exist: %s", absPath)
			}
			return fmt.Errorf("failed to access path: %w", err)
		}
		if !info.IsDir() {
			return fmt.Errorf("path is not a directory: %s", absPath)
		}

		// Check if folder is already tracked (or inside a tracked project)
		existingProject, err := db.GetProjectByPath(absPath)
		if err == nil && existingProject != nil {
			return fmt.Errorf("project is already tracked with ID: %s", existingProject.ID)
		}
		if parent, err := db.GetProjectByPathOrAncestor(absPath); err == nil && parent != nil && filepath.Clean(parent.Path) != filepath.Clean(absPath) {
			return fmt.Errorf("path is already inside tracked project '%s' (%s). Run 'pkt rebuild %s' to refresh its subprojects", parent.Name, parent.Path, parent.Name)
		}

		// Detect existing pkt.json, root language, and any subprojects inside subdirectories
		if initName != "" {
			if err := utils.ValidateProjectName(initName); err != nil {
				return err
			}
		}

		existingManifest, existingManifestErr := utils.LoadPktManifest(absPath)
		hasExistingManifest := existingManifestErr == nil && len(existingManifest.Subprojects) > 0

		var rootLang, rootPM string
		var discovered []lang.DiscoveredSubproject
		if !hasExistingManifest {
			if detectedLang, err := lang.Detect(absPath); err == nil {
				rootLang = detectedLang.Name()
				rootPM = detectedLang.DetectPackageManager(absPath)
			}
			discovered, err = lang.DiscoverSubprojects(absPath, lang.MaxDiscoverDepth)
			if err != nil {
				return fmt.Errorf("failed to scan subprojects: %w", err)
			}
		}

		if !hasExistingManifest && rootLang == "" && len(discovered) == 0 {
			// Detection failed, prompt user to select language
			fmt.Println("⚠️  Could not auto-detect project type.")
			fmt.Println("   No manifest file found (package.json, requirements.txt, go.mod, Cargo.toml)")
			fmt.Println()

			langOptions := []string{
				"js - JavaScript/Node.js",
				"py - Python",
				"go - Go",
				"rs - Rust",
			}
			var selected string
			prompt := &survey.Select{
				Message: "Select project language:",
				Options: langOptions,
				Default: langOptions[0],
			}
			if err := survey.AskOne(prompt, &selected); err != nil {
				return fmt.Errorf("cancelled: %w", err)
			}

			// Extract language code from selection
			var langCode string
			for i := 0; i < len(selected); i++ {
				if selected[i] == ' ' {
					langCode = selected[:i]
					break
				}
			}

			detectedLang, err := lang.Get(langCode)
			if err != nil {
				return err
			}
			rootLang = detectedLang.Name()
			rootPM = detectedLang.DetectPackageManager(absPath)
		}

		// Get project name from directory name or flag
		projectName := initName
		if projectName == "" {
			projectName = filepath.Base(absPath)
		}

		// Load config
		cfg, err := config.Load()
		if err != nil {
			return err
		}

		// Determine final path
		finalPath := absPath

		// Check if project is outside pkt's projects folder
		projectsRoot, err := utils.ExpandPath(cfg.ProjectsRoot)
		if err != nil {
			return fmt.Errorf("failed to expand projects root: %w", err)
		}

		// Ensure both paths are clean for proper comparison
		projectsRoot = filepath.Clean(projectsRoot)
		cleanAbsPath := filepath.Clean(absPath)

		// Check if already inside workspace (add trailing separator for proper prefix check)
		insideWorkspace := strings.HasPrefix(cleanAbsPath, projectsRoot+string(filepath.Separator)) ||
			cleanAbsPath == projectsRoot

		if !insideWorkspace {
			fmt.Printf("📦 Project is outside pkt workspace, moving to %s...\n", projectsRoot)

			// Use custom name if provided, otherwise use original directory name
			targetDirName := projectName
			targetPath := filepath.Join(projectsRoot, targetDirName)
			targetPath, err = getUniqueFolder(targetPath)
			if err != nil {
				return fmt.Errorf("failed to find unique folder name: %w", err)
			}

			// Verify destination is not inside source (prevents infinite recursion)
			if strings.HasPrefix(targetPath, absPath+string(filepath.Separator)) {
				return fmt.Errorf("cannot move project: destination %s is inside source %s - please check your projectsRoot config", targetPath, absPath)
			}

			// Move the project
			if err := moveProject(absPath, targetPath); err != nil {
				return fmt.Errorf("failed to move project: %w", err)
			}

			finalPath = targetPath
			fmt.Printf("✓ Moved to: %s\n", finalPath)
		} else if initName != "" && filepath.Base(absPath) != initName {
			// Project is inside workspace but needs renaming
			targetPath := filepath.Join(filepath.Dir(absPath), initName)
			if _, err := os.Stat(targetPath); err == nil {
				return fmt.Errorf("cannot rename: directory %s already exists", targetPath)
			}

			if err := os.Rename(absPath, targetPath); err != nil {
				return fmt.Errorf("failed to rename project directory: %w", err)
			}

			finalPath = targetPath
			fmt.Printf("✓ Renamed to: %s\n", finalPath)
		}

		var manifest *utils.PktManifest
		if hasExistingManifest {
			manifest = existingManifest
			if manifest.Name == "" {
				manifest.Name = projectName
			}
		} else {
			manifest = utils.BuildPktManifest(projectName, rootLang, rootPM, discovered)
			if err := utils.SavePktManifest(finalPath, manifest); err != nil {
				fmt.Printf("⚠️  Warning: failed to write %s: %v\n", utils.PktManifestFile, err)
			}
		}
		langSummary, pmSummary := utils.SummarizeProjectLanguagePM(manifest.Subprojects)

		// Generate project ID
		projectID := utils.GenerateID()

		// Insert project into database
		project, err := db.CreateProject(projectID, projectName, finalPath, langSummary, pmSummary)
		if err != nil {
			return fmt.Errorf("failed to add project to database: %w", err)
		}

		// Sync dependencies across all subprojects
		depCount, warnings := utils.SyncAllSubprojectDependencies(project, manifest.Subprojects)
		for _, w := range warnings {
			fmt.Printf("⚠️  Warning: %s\n", w)
		}

		fmt.Println()
		fmt.Printf("✓ Initialized project: %s\n", projectName)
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
		if depCount > 0 {
			fmt.Printf("  Dependencies: %d synced\n", depCount)
		}

		if initOpen && cfg.EditorCommand != "" {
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

// getUniqueFolder returns a unique folder path, appending numbers if needed
func getUniqueFolder(basePath string) (string, error) {
	path := basePath
	for i := 1; i <= 100; i++ {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			return path, nil
		}
		path = fmt.Sprintf("%s-%d", basePath, i)
	}
	return "", fmt.Errorf("could not find unique folder name after 100 attempts")
}

// moveProject moves a project directory to a new location, preserving symlinks on cross-device fallback.
func moveProject(src, dst string) error {
	// Try simple rename first (works if on same filesystem)
	if err := os.Rename(src, dst); err == nil {
		return nil
	}

	// Cross-device fallback: symlink-safe copy then remove source
	if err := utils.CopyItem(src, dst); err != nil {
		return fmt.Errorf("failed to copy directory: %w", err)
	}

	if err := os.RemoveAll(src); err != nil {
		return fmt.Errorf("failed to remove source directory: %w", err)
	}

	return nil
}

var (
	initName string
	initOpen bool
)

func init() {
	initCmd.Flags().StringVarP(&initName, "name", "n", "", "Custom project name (default: directory name)")
	initCmd.Flags().BoolVarP(&initOpen, "open", "o", false, "Open project in editor after initialization")
	rootCmd.AddCommand(initCmd)
}
