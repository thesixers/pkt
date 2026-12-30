package cmd

import (
	"fmt"
	"os"
	"strings"

	"github.com/genesix/pkt/internal/db"
	"github.com/genesix/pkt/internal/pm"
	"github.com/genesix/pkt/internal/utils"
	"github.com/spf13/cobra"
)

var removeSubproject string

var removeCmd = &cobra.Command{
	Use:   "remove <package> [packages...]",
	Short: "Remove dependencies from the current project",
	Long: `Remove one or more dependencies from the current project using its package manager.
Can be run inside a subproject folder or at the project root (prompts if multiple subprojects).`,
	Args:              cobra.MinimumNArgs(1),
	ValidArgsFunction: completeDepsForCurrentProject,
	RunE: func(cmd *cobra.Command, args []string) error {
		packages := args

		cwd, err := os.Getwd()
		if err != nil {
			return fmt.Errorf("failed to get current directory: %w", err)
		}

		project, err := utils.ResolveProjectByCWD(cwd)
		if err != nil {
			return fmt.Errorf("not in a tracked project. Run this command inside a project folder")
		}

		sub, err := utils.ResolveSubproject(project, cwd, removeSubproject, true)
		if err != nil {
			return err
		}
		subPath, err := utils.SubprojectAbsPath(project.Path, *sub)
		if err != nil {
			return err
		}

		packageManager, err := pm.Get(sub.Language, sub.PM)
		if err != nil {
			return err
		}

		packagesStr := strings.Join(packages, " ")
		if sub.Path != "." {
			fmt.Printf("Removing %s from %s...\n", packagesStr, sub.Name)
		} else {
			fmt.Printf("Removing %s...\n", packagesStr)
		}

		if err := packageManager.Remove(subPath, packages); err != nil {
			return fmt.Errorf("failed to remove dependencies: %w", err)
		}

		deps, err := utils.ParseDependencies(subPath, sub.Language)
		if err != nil {
			fmt.Printf("⚠️  Warning: failed to parse dependencies: %v\n", err)
		} else {
			if err := db.SyncSubprojectDependencies(project.ID, sub.Path, deps); err != nil {
				fmt.Printf("⚠️  Warning: failed to sync dependencies: %v\n", err)
			}
		}

		if len(packages) == 1 {
			fmt.Printf("✓ Removed %s\n", packages[0])
		} else {
			fmt.Printf("✓ Removed %d packages: %s\n", len(packages), packagesStr)
		}

		return nil
	},
}

func init() {
	removeCmd.Flags().StringVarP(&removeSubproject, "subproject", "s", "", "Target subproject inside a multi-language project")
	_ = removeCmd.RegisterFlagCompletionFunc("subproject", completeSubprojectsForCurrentProject)
}
