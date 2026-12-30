package cmd

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/genesix/pkt/internal/db"
	"github.com/genesix/pkt/internal/utils"
	"github.com/spf13/cobra"
)

var statusCmd = &cobra.Command{
	Use:   "status [project | id | .]",
	Short: "Check git status",
	Long:  "Check the git status of all tracked projects, or a specific project, to find uncommitted changes or missing pushes.",
	Args:  cobra.MaximumNArgs(1),
	ValidArgsFunction: completeProjectOrDot,
	RunE: func(cmd *cobra.Command, args []string) error {
		var projects []*db.Project
		if len(args) == 1 {
			p, err := utils.ResolveProject(args[0])
			if err != nil {
				return err
			}
			projects = []*db.Project{p}
		} else {
			var err error
			projects, err = db.ListAllProjects()
			if err != nil {
				return err
			}
		}

		if len(projects) == 0 {
			fmt.Println("No projects tracked.")
			return nil
		}

		fmt.Println("🔍 Scanning repositories...")
		fmt.Println()

		w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
		_, _ = fmt.Fprintln(w, "PROJECT\tSTATUS\tBRANCH")
		_, _ = fmt.Fprintln(w, "-------\t------\t------")

		var hasRepos bool
		seenRepos := make(map[string]bool)
		checkRepo := func(label, repoPath string) {
			cleanPath := filepath.Clean(repoPath)
			if seenRepos[cleanPath] {
				return
			}
			gitDir := filepath.Join(cleanPath, ".git")
			if _, err := os.Stat(gitDir); os.IsNotExist(err) {
				return
			}
			seenRepos[cleanPath] = true
			hasRepos = true

			gitStatusCmd := exec.Command("git", "status", "--porcelain")
			gitStatusCmd.Dir = cleanPath
			out, err := gitStatusCmd.Output()
			statusStr := "\033[32mClean\033[0m"
			if err != nil {
				statusStr = "\033[31mError\033[0m"
			} else if len(strings.TrimSpace(string(out))) > 0 {
				statusStr = "\033[33mModified\033[0m"
			}

			gitBranchCmd := exec.Command("git", "branch", "--show-current")
			gitBranchCmd.Dir = cleanPath
			branchOut, _ := gitBranchCmd.Output()
			branchStr := strings.TrimSpace(string(branchOut))
			if branchStr == "" {
				branchStr = "unknown"
			}

			_, _ = fmt.Fprintf(w, "%s\t%s\t%s\n", label, statusStr, branchStr)
		}

		for _, p := range projects {
			checkRepo(p.Name, p.Path)
			subs := utils.LoadOrBuildSubprojects(p)
			for _, sub := range subs {
				if sub.Path == "." {
					continue
				}
				subPath, err := utils.SubprojectAbsPath(p.Path, sub)
				if err != nil {
					continue
				}
				checkRepo(fmt.Sprintf("%s:%s", p.Name, sub.Name), subPath)
			}
		}

		if !hasRepos {
			fmt.Println("No git repositories found in tracked projects.")
			return nil
		}

		_ = w.Flush()
		return nil
	},
}

func init() {
	rootCmd.AddCommand(statusCmd)
}
