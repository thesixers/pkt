package cmd

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/genesix/pkt/internal/db"
	"github.com/genesix/pkt/internal/utils"
	"github.com/spf13/cobra"
)

var renameCmd = &cobra.Command{
	Use:   "rename <old-name> <new-name>",
	Short: "Rename a tracked project",
	Long: `Rename a project in pkt's registry and on disk.
This updates both the project name in the database and renames the folder.`,
	Args: cobra.ExactArgs(2),
	ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		if len(args) == 0 {
			return completeProjects(cmd, args, toComplete)
		}
		// Second arg is a free-form new name — no suggestions
		return nil, cobra.ShellCompDirectiveNoFileComp
	},
	RunE: func(cmd *cobra.Command, args []string) error {
		oldName := args[0]
		newName := args[1]

		if err := utils.ValidateProjectName(newName); err != nil {
			return err
		}

		// Resolve the project (prompts interactively if duplicate names exist)
		project, err := utils.ResolveProject(oldName)
		if err != nil {
			return err
		}

		// Check if new name already exists in database
		existingProjects, err := db.GetProjectsByName(newName)
		if err != nil {
			return fmt.Errorf("failed to check existing projects: %w", err)
		}

		if len(existingProjects) > 0 {
			return fmt.Errorf("a project named '%s' already exists", newName)
		}

		// Calculate new path (replace old folder name with new name)
		oldPath := project.Path
		parentDir := filepath.Dir(oldPath)
		newPath := filepath.Join(parentDir, newName)

		// Check if new path already exists on disk
		if _, err := os.Stat(newPath); err == nil {
			return fmt.Errorf("folder '%s' already exists on disk", newPath)
		}

		// Rename the folder on disk
		if err := os.Rename(oldPath, newPath); err != nil {
			return fmt.Errorf("failed to rename folder: %w", err)
		}

		// Update the project name and path in database
		if err := db.RenameProjectWithPath(project.ID, newName, newPath); err != nil {
			// Try to revert the folder rename if database update fails
			_ = os.Rename(newPath, oldPath)
			return fmt.Errorf("failed to update database: %w", err)
		}

		if err := utils.UpdateProjectNameInManifest(newPath, newName); err != nil {
			fmt.Printf("⚠️  Warning: failed to update %s: %v\n", utils.PktManifestFile, err)
		}

		fmt.Printf("✓ Renamed project '%s' to '%s'\n", oldName, newName)
		fmt.Printf("  Folder: %s → %s\n", oldPath, newPath)

		return nil
	},
}
