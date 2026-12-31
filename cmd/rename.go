package cmd

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/genesix/pkt/internal/db"
	"github.com/genesix/pkt/internal/utils"
	"github.com/spf13/cobra"
)

var renameSubproject string

var renameCmd = &cobra.Command{
	Use:   "rename <old-name> <new-name> | rename [project] -s <subproject> <new-name>",
	Short: "Rename a tracked project or subproject",
	Long: `Rename a project in pkt's registry and on disk, or rename a subproject inside
a multi-language/grouped project using --subproject (-s).

When renaming a project, this updates the project name in the database, renames
the folder, and updates pkt.json.

When renaming a subproject, this updates its name and path in pkt.json, renames
its subfolder on disk (unless it is the root "." entry), updates any nested
subproject paths, and updates dependency records in the database.

Examples:
  pkt rename old-app new-app
  pkt rename -s backend api
  pkt rename my-shop -s backend api`,
	Args: cobra.RangeArgs(1, 2),
	ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		if strings.TrimSpace(renameSubproject) != "" {
			// In subproject mode, args are either <new-name> or <project> <new-name>.
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		if len(args) == 0 {
			return completeProjects(cmd, args, toComplete)
		}
		// Second arg is a free-form new name — no suggestions
		return nil, cobra.ShellCompDirectiveNoFileComp
	},
	RunE: func(cmd *cobra.Command, args []string) error {
		subRef := strings.TrimSpace(renameSubproject)
		if subRef != "" {
			var projectRef, newName string
			if len(args) == 1 {
				newName = args[0]
			} else {
				projectRef = args[0]
				newName = args[1]
			}
			return runRenameSubproject(projectRef, subRef, newName)
		}

		if len(args) != 2 {
			return fmt.Errorf("usage: pkt rename <old-name> <new-name> (or pkt rename [project] -s <subproject> <new-name>)")
		}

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

func runRenameSubproject(projectRef, subRef, newNameArg string) error {
	newName := strings.TrimSpace(newNameArg)
	if err := utils.ValidateProjectName(newName); err != nil {
		return err
	}

	var project *db.Project
	var err error
	if projectRef != "" {
		project, err = utils.ResolveProject(projectRef)
	} else {
		var cwd string
		cwd, err = os.Getwd()
		if err != nil {
			return fmt.Errorf("failed to get current directory: %w", err)
		}
		project, err = utils.ResolveProjectByCWD(cwd)
	}
	if err != nil {
		return err
	}

	manifestPath := filepath.Join(project.Path, utils.PktManifestFile)
	prevManifestBytes, err := os.ReadFile(manifestPath)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("project %q has no %s; use 'pkt rename %s %s' to rename the project", project.Name, utils.PktManifestFile, project.Name, newName)
		}
		return fmt.Errorf("failed to read %s for %q: %w", utils.PktManifestFile, project.Name, err)
	}

	manifest, err := utils.LoadPktManifest(project.Path)
	if err != nil {
		return fmt.Errorf("failed to load %s for %q: %w", utils.PktManifestFile, project.Name, err)
	}

	target, ok := utils.FindSubproject(manifest.Subprojects, subRef)
	if !ok {
		names := make([]string, len(manifest.Subprojects))
		for i, s := range manifest.Subprojects {
			names[i] = s.Name
		}
		return fmt.Errorf("subproject %q not found in %s (available: %s)", subRef, project.Name, strings.Join(names, ", "))
	}

	targetIdx := -1
	for i := range manifest.Subprojects {
		if manifest.Subprojects[i].Path == target.Path {
			targetIdx = i
			break
		}
	}
	oldSubName := manifest.Subprojects[targetIdx].Name
	oldRelPath := manifest.Subprojects[targetIdx].Path

	if len(manifest.Subprojects) == 1 && oldRelPath == "." {
		return fmt.Errorf("subproject %q is the only root subproject in %q; use 'pkt rename %s %s' instead", oldSubName, project.Name, project.Name, newName)
	}

	newRelPath := oldRelPath
	if oldRelPath != "." {
		parentRel := path.Dir(oldRelPath)
		if parentRel == "." || parentRel == "" {
			newRelPath = newName
		} else {
			newRelPath = parentRel + "/" + newName
		}
	}

	if oldSubName == newName && newRelPath == oldRelPath {
		return fmt.Errorf("subproject %q is already named %q", oldSubName, newName)
	}

	for i, s := range manifest.Subprojects {
		if i == targetIdx {
			continue
		}
		if s.Name == newName {
			return fmt.Errorf("a subproject named %q already exists in %s", newName, project.Name)
		}
		if newRelPath != oldRelPath && s.Path == newRelPath {
			return fmt.Errorf("a subproject already exists at path %q in %s", newRelPath, project.Name)
		}
	}

	var oldAbs, newAbs string
	moveFolder := newRelPath != oldRelPath
	if moveFolder {
		oldAbs, err = utils.SubprojectAbsPath(project.Path, manifest.Subprojects[targetIdx])
		if err != nil {
			return err
		}
		newAbs, err = utils.SubprojectAbsPath(project.Path, utils.Subproject{Path: newRelPath})
		if err != nil {
			return err
		}
		info, err := os.Stat(oldAbs)
		if err != nil || !info.IsDir() {
			return fmt.Errorf("subproject directory missing or invalid for %q: %s", oldSubName, oldAbs)
		}
		if _, err := os.Lstat(newAbs); err == nil {
			return fmt.Errorf("folder %q already exists on disk", newAbs)
		} else if !os.IsNotExist(err) {
			return fmt.Errorf("failed to check target folder %q: %w", newAbs, err)
		}
	}

	updatedSubs := make([]utils.Subproject, len(manifest.Subprojects))
	var pathRenames []db.SubprojectPathRename
	for i, s := range manifest.Subprojects {
		if i == targetIdx {
			s.Name = newName
			s.Path = newRelPath
			if moveFolder {
				pathRenames = append(pathRenames, db.SubprojectPathRename{Old: oldRelPath, New: newRelPath})
			}
		} else if moveFolder && strings.HasPrefix(s.Path, oldRelPath+"/") {
			childNew := newRelPath + strings.TrimPrefix(s.Path, oldRelPath)
			pathRenames = append(pathRenames, db.SubprojectPathRename{Old: s.Path, New: childNew})
			s.Path = childNew
		}
		updatedSubs[i] = s
	}

	if moveFolder {
		if err := os.Rename(oldAbs, newAbs); err != nil {
			return fmt.Errorf("failed to rename subproject folder: %w", err)
		}
	}
	rollback := func() {
		_ = os.WriteFile(manifestPath, prevManifestBytes, 0644)
		if moveFolder {
			_ = os.Rename(newAbs, oldAbs)
		}
	}

	updatedManifest := &utils.PktManifest{
		Name:        manifest.Name,
		Subprojects: updatedSubs,
	}
	if err := utils.SavePktManifest(project.Path, updatedManifest); err != nil {
		if moveFolder {
			_ = os.Rename(newAbs, oldAbs)
		}
		return fmt.Errorf("failed to update %s: %w", utils.PktManifestFile, err)
	}

	if len(pathRenames) > 0 {
		if err := db.RenameSubprojectDependencies(project.ID, pathRenames); err != nil {
			rollback()
			return fmt.Errorf("failed to update database: %w", err)
		}
	}

	fmt.Printf("✓ Renamed subproject '%s' to '%s' in '%s'\n", oldSubName, newName, project.Name)
	if moveFolder {
		fmt.Printf("  Folder: %s → %s\n", oldRelPath, newRelPath)
	}
	if len(pathRenames) > 1 {
		fmt.Printf("  Updated %d nested subproject path(s)\n", len(pathRenames)-1)
	}
	return nil
}

func completeRenameSubprojects(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	if len(args) >= 1 {
		if project, err := utils.ResolveProject(args[0]); err == nil {
			var names []string
			for _, s := range utils.LoadOrBuildSubprojects(project) {
				if strings.HasPrefix(s.Name, toComplete) {
					names = append(names, s.Name)
				}
			}
			return names, cobra.ShellCompDirectiveNoFileComp
		}
	}
	return completeSubprojectsForCurrentProject(cmd, args, toComplete)
}

func init() {
	renameCmd.Flags().StringVarP(&renameSubproject, "subproject", "s", "", "Rename a subproject inside a multi-language/grouped project")
	_ = renameCmd.RegisterFlagCompletionFunc("subproject", completeRenameSubprojects)
}
