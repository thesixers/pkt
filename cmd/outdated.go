package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/genesix/pkt/internal/db"
	"github.com/genesix/pkt/internal/pm"
	"github.com/genesix/pkt/internal/utils"
	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"
)

var outdatedSubproject string

var outdatedCmd = &cobra.Command{
	Use:   "outdated [project]",
	Short: "Check for outdated dependencies",
	Long: `Check for outdated dependencies in a project.
If no project is specified, uses the current directory (or matching subproject).

Supports: JavaScript (npm/pnpm), Python (pip/poetry), Go, Rust

Examples:
  pkt outdated             # Check current project (all subprojects at root)
  pkt outdated -s backend  # Check one subproject
  pkt outdated my-app      # Check specific project`,
	Args:              cobra.MaximumNArgs(1),
	ValidArgsFunction: completeProjects,
	RunE: func(cmd *cobra.Command, args []string) error {
		var project *db.Project
		var err error
		cwd, _ := os.Getwd()

		if len(args) == 0 {
			project, err = utils.ResolveProjectByCWD(cwd)
			if err != nil {
				return fmt.Errorf("not in a tracked project")
			}
		} else {
			project, err = utils.ResolveProject(args[0])
			if err != nil {
				return err
			}
		}

		subs := utils.LoadOrBuildSubprojects(project)
		var targets []utils.Subproject
		if outdatedSubproject != "" {
			sub, ok := utils.FindSubproject(subs, outdatedSubproject)
			if !ok {
				return fmt.Errorf("subproject %q not found in %s", outdatedSubproject, project.Name)
			}
			targets = []utils.Subproject{*sub}
		} else if len(subs) == 1 {
			targets = subs
		} else if len(args) == 0 && filepath.Clean(cwd) != filepath.Clean(project.Path) {
			if matched, ok := utils.MatchSubprojectByCWD(project.Path, cwd, subs); ok {
				targets = []utils.Subproject{*matched}
			} else {
				targets = subs
			}
		} else {
			targets = subs
		}

		for idx, sub := range targets {
			subPath, err := utils.SubprojectAbsPath(project.Path, sub)
			if err != nil {
				return err
			}
			if idx > 0 {
				fmt.Println()
			}
			if len(subs) > 1 {
				fmt.Printf("📦 Checking outdated dependencies for %s (%s — %s/%s)...\n\n", project.Name, sub.Name, sub.Language, sub.PM)
			} else {
				fmt.Printf("📦 Checking outdated dependencies for %s...\n\n", project.Name)
			}

			switch sub.Language {
			case "javascript":
				err = checkOutdatedJS(subPath, sub.PM)
			case "python":
				err = checkOutdatedPython(subPath, sub.PM)
			case "go":
				err = checkOutdatedGo(subPath)
			case "rust":
				err = checkOutdatedRust(subPath)
			default:
				err = fmt.Errorf("outdated check not supported for %s", sub.Language)
			}
			if err != nil {
				return err
			}
		}

		return nil
	},
}

// JavaScript outdated check
func checkOutdatedJS(workDir, pm string) error {
	var cmd *exec.Cmd
	switch pm {
	case "npm":
		cmd = exec.Command("npm", "outdated")
	case "pnpm":
		cmd = exec.Command("pnpm", "outdated")
	case "bun":
		// Bun doesn't have outdated, use npm
		cmd = exec.Command("npm", "outdated")
	default:
		cmd = exec.Command("npm", "outdated")
	}
	cmd.Dir = workDir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	// npm outdated returns exit code 1 if there are outdated packages
	_ = cmd.Run()
	return nil
}

// Python outdated check
func checkOutdatedPython(workDir, pkgMgr string) error {
	var cmd *exec.Cmd
	switch pkgMgr {
	case "pip":
		// Use venv pip if available (.venv preferred, legacy venv fallback)
		venvDir := pm.PythonVenvPath(workDir)
		venvPip := filepath.Join(venvDir, "bin", "pip")
		if runtime.GOOS == "windows" {
			venvPip = filepath.Join(venvDir, "Scripts", "pip.exe")
		}
		if _, err := os.Stat(venvPip); err == nil {
			cmd = exec.Command(venvPip, "list", "--outdated", "--format=json")
		} else {
			cmd = exec.Command("pip", "list", "--outdated", "--format=json")
		}
	case "poetry":
		cmd = exec.Command("poetry", "show", "--outdated")
		cmd.Dir = workDir
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		return cmd.Run()
	case "uv":
		// uv doesn't have a direct outdated command yet
		fmt.Println("Note: uv doesn't have a built-in outdated command.")
		fmt.Println("Consider using: pip list --outdated")
		return nil
	default:
		cmd = exec.Command("pip", "list", "--outdated", "--format=json")
	}

	cmd.Dir = workDir
	output, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("failed to check outdated: %w", err)
	}

	// Parse JSON output
	var outdated []struct {
		Name           string `json:"name"`
		Version        string `json:"version"`
		LatestVersion  string `json:"latest_version"`
		LatestFiletype string `json:"latest_filetype"`
	}
	if err := json.Unmarshal(output, &outdated); err != nil {
		return fmt.Errorf("failed to parse outdated output: %w", err)
	}

	if len(outdated) == 0 {
		fmt.Println("All packages are up to date! ✓")
		return nil
	}

	// Display in table format
	t := table.NewWriter()
	t.SetOutputMirror(os.Stdout)
	t.SetStyle(table.StyleRounded)
	t.AppendHeader(table.Row{"NAME", "CURRENT", "LATEST", "TYPE"})

	for _, pkg := range outdated {
		t.AppendRow(table.Row{pkg.Name, pkg.Version, pkg.LatestVersion, "prod"})
	}

	t.Render()

	return nil
}

// Go outdated check
func checkOutdatedGo(workDir string) error {
	cmd := exec.Command("go", "list", "-u", "-m", "all")
	cmd.Dir = workDir
	output, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("failed to check outdated: %w", err)
	}

	lines := strings.Split(string(output), "\n")
	hasOutdated := false

	t := table.NewWriter()
	t.SetOutputMirror(os.Stdout)
	t.SetStyle(table.StyleRounded)
	t.AppendHeader(table.Row{"NAME", "CURRENT", "LATEST"})

	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		// Look for lines with [version] which indicate updates available
		if strings.Contains(line, "[") {
			parts := strings.Fields(line)
			if len(parts) >= 3 {
				name := parts[0]
				current := parts[1]
				latest := strings.Trim(parts[2], "[]")
				t.AppendRow(table.Row{name, current, latest})
				hasOutdated = true
			}
		}
	}

	if !hasOutdated {
		fmt.Println("All packages are up to date! ✓")
		return nil
	}

	t.Render()
	return nil
}

// Rust outdated check
func checkOutdatedRust(workDir string) error {
	// Check if cargo-outdated is installed
	if _, err := exec.LookPath("cargo-outdated"); err != nil {
		fmt.Println("Note: Install cargo-outdated for better output:")
		fmt.Println("  cargo install cargo-outdated")
		fmt.Println()
		fmt.Println("Using 'cargo update --dry-run' instead:")
		fmt.Println()

		cmd := exec.Command("cargo", "update", "--dry-run")
		cmd.Dir = workDir
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		return cmd.Run()
	}

	cmd := exec.Command("cargo", "outdated", "-R")
	cmd.Dir = workDir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func init() {
	outdatedCmd.Flags().StringVarP(&outdatedSubproject, "subproject", "s", "", "Target subproject inside a multi-language project")
	_ = outdatedCmd.RegisterFlagCompletionFunc("subproject", completeSubprojectsForCurrentProject)
	rootCmd.AddCommand(outdatedCmd)
}
