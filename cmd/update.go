package cmd

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/genesix/pkt/internal/db"
	"github.com/genesix/pkt/internal/pm"
	"github.com/genesix/pkt/internal/utils"
	"github.com/spf13/cobra"
)

var updateSubproject string

var updateCmd = &cobra.Command{
	Use:   "update [packages...]",
	Short: "Update dependencies in the current project",
	Long: `Update one or more dependencies to their latest versions.
If no packages are specified, all dependencies are updated (across all subprojects
when run from a multi-language project root).

Examples:
  pkt update              # Update all dependencies
  pkt update lodash       # Update specific package
  pkt update -s backend   # Update one subproject`,
	ValidArgsFunction: completeDepsForCurrentProject,
	RunE: func(cmd *cobra.Command, args []string) error {
		packages := args

		cwd, err := os.Getwd()
		if err != nil {
			return fmt.Errorf("failed to get current directory: %w", err)
		}

		project, err := utils.ResolveProjectByCWD(cwd)
		if err != nil {
			return fmt.Errorf("not in a tracked project. Run 'pkt init .' first")
		}

		subs := utils.LoadOrBuildSubprojects(project)
		var targets []utils.Subproject
		if updateSubproject != "" || len(subs) == 1 || len(packages) > 0 {
			sub, err := utils.ResolveSubproject(project, cwd, updateSubproject, true)
			if err != nil {
				return err
			}
			targets = []utils.Subproject{*sub}
		} else if filepath.Clean(cwd) != filepath.Clean(project.Path) {
			if matched, ok := utils.MatchSubprojectByCWD(project.Path, cwd, subs); ok {
				targets = []utils.Subproject{*matched}
			} else {
				targets = subs
			}
		} else {
			targets = subs
		}

		for _, sub := range targets {
			subPath, err := utils.SubprojectAbsPath(project.Path, sub)
			if err != nil {
				return err
			}
			packageManager, err := pm.Get(sub.Language, sub.PM)
			if err != nil {
				return err
			}

			if len(targets) > 1 {
				fmt.Printf("\n📦 Updating %s (%s/%s)...\n", sub.Name, sub.Language, sub.PM)
			} else if len(packages) == 0 {
				fmt.Println("📦 Updating all dependencies...")
			} else {
				fmt.Printf("📦 Updating %v...\n", packages)
			}

			if err := packageManager.Update(subPath, packages); err != nil {
				return fmt.Errorf("failed to update dependencies for %s: %w", sub.Name, err)
			}

			deps, err := utils.ParseDependencies(subPath, sub.Language)
			if err != nil {
				fmt.Printf("⚠️  Warning: failed to parse dependencies for %s: %v\n", sub.Name, err)
			} else {
				if err := db.SyncSubprojectDependencies(project.ID, sub.Path, deps); err != nil {
					fmt.Printf("⚠️  Warning: failed to sync dependencies for %s: %v\n", sub.Name, err)
				}
			}
		}

		fmt.Println("✓ Dependencies updated")
		return nil
	},
}

func init() {
	updateCmd.Flags().StringVarP(&updateSubproject, "subproject", "s", "", "Target subproject inside a multi-language project")
	_ = updateCmd.RegisterFlagCompletionFunc("subproject", completeSubprojectsForCurrentProject)
	rootCmd.AddCommand(updateCmd)
}
