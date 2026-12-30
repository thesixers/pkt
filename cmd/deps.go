package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"text/tabwriter"

	"github.com/genesix/pkt/internal/db"
	"github.com/genesix/pkt/internal/utils"
	"github.com/spf13/cobra"
)

var depsSubproject string

var depsCmd = &cobra.Command{
	Use:   "deps [project | id | .]",
	Short: "List dependencies for a project",
	Long: `List all dependencies for a project.
If no argument is provided, uses the current directory (or matching subproject).`,
	Args:              cobra.MaximumNArgs(1),
	ValidArgsFunction: completeProjectOrDot,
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
		if depsSubproject != "" {
			sub, ok := utils.FindSubproject(subs, depsSubproject)
			if !ok {
				return fmt.Errorf("subproject %q not found in %s", depsSubproject, project.Name)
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
			deps, err := utils.ParseDependencies(subPath, sub.Language)
			if err != nil {
				return fmt.Errorf("failed to parse dependencies for %s: %w", sub.Name, err)
			}
			if err := db.SyncSubprojectDependencies(project.ID, sub.Path, deps); err != nil {
				return fmt.Errorf("failed to sync dependencies for %s: %w", sub.Name, err)
			}
			dbDeps, err := db.GetSubprojectDependencies(project.ID, sub.Path)
			if err != nil {
				return fmt.Errorf("failed to get dependencies for %s: %w", sub.Name, err)
			}

			if idx > 0 {
				fmt.Println()
			}
			label := project.Name
			if len(subs) > 1 {
				label = fmt.Sprintf("%s (%s — %s/%s)", project.Name, sub.Name, sub.Language, sub.PM)
			}
			if len(dbDeps) == 0 {
				fmt.Printf("No dependencies found for %s\n", label)
				continue
			}

			fmt.Printf("Dependencies for %s:\n\n", label)
			w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
			_, _ = fmt.Fprintln(w, "NAME\tVERSION\tTYPE")
			_, _ = fmt.Fprintln(w, "----\t-------\t----")
			for _, dep := range dbDeps {
				_, _ = fmt.Fprintf(w, "%s\t%s\t%s\n", dep.Name, dep.Version, dep.DepType)
			}
			_ = w.Flush()
		}

		return nil
	},
}

func init() {
	depsCmd.Flags().StringVarP(&depsSubproject, "subproject", "s", "", "Target subproject inside a multi-language project")
	_ = depsCmd.RegisterFlagCompletionFunc("subproject", completeSubprojectsForCurrentProject)
}
