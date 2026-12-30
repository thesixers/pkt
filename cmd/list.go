package cmd

import (
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/dustin/go-humanize"
	"github.com/genesix/pkt/internal/db"
	"github.com/genesix/pkt/internal/lang"
	"github.com/genesix/pkt/internal/utils"
	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"
)

var (
	listLangFilter string
	listNameFilter string
	listAllFlag    bool
)

var listCmd = &cobra.Command{
	Use:   "list",
	Short: "List all tracked projects",
	Long: `List all projects tracked by pkt with their details.

Use --lang to filter by language (js, py, go, rs).

Examples:
  pkt list            # All projects
  pkt list -l js      # JavaScript projects only
  pkt list -l py      # Python projects only`,
	RunE: func(cmd *cobra.Command, args []string) error {
		var projects []*db.Project
		var err error

		// Filter by language if specified (checks pkt.json subprojects too)
		projects, err = db.ListAllProjects()
		if err != nil {
			return fmt.Errorf("failed to list projects: %w", err)
		}
		if listLangFilter != "" {
			fullName := lang.NormalizeName(listLangFilter)
			var matched []*db.Project
			for _, p := range projects {
				if utils.HasLanguage(p, fullName) {
					matched = append(matched, p)
				}
			}
			projects = matched
		}

		if listNameFilter != "" {
			nameRegex, err := regexp.Compile("(?i)" + listNameFilter)
			if err != nil {
				return fmt.Errorf("invalid filter regex: %w", err)
			}
			var filtered []*db.Project
			for _, p := range projects {
				if nameRegex.MatchString(p.Name) {
					filtered = append(filtered, p)
				}
			}
			projects = filtered
		}

		if len(projects) == 0 {
			if listLangFilter != "" {
				fmt.Printf("No %s projects found.\n", listLangFilter)
			} else {
				fmt.Println("No projects found.")
			}
			fmt.Println("Create one with: pkt create <project-name>")
			return nil
		}

		t := table.NewWriter()
		t.SetOutputMirror(os.Stdout)
		t.SetStyle(table.StyleRounded)

		if listAllFlag {
			t.AppendHeader(table.Row{"NAME", "LANG", "PM", "SUBPROJECTS", "ID", "SIZE", "PATH"})
		} else {
			t.AppendHeader(table.Row{"NAME", "LANG", "PATH"})
		}

		for _, project := range projects {
			subs := utils.LoadOrBuildSubprojects(project)
			shortLang := formatProjectLanguages(subs)

			if listAllFlag {
				sizeBytes, _ := utils.GetDirSize(project.Path)
				sizeStr := humanize.Bytes(uint64(sizeBytes))
				t.AppendRow(table.Row{
					project.Name,
					shortLang,
					project.PackageManager,
					len(subs),
					project.ID,
					sizeStr,
					utils.ShortPath(project.Path),
				})
			} else {
				t.AppendRow(table.Row{
					project.Name,
					shortLang,
					utils.ShortPath(project.Path),
				})
			}
		}

		t.Render()

		return nil
	},
}

// formatProjectLanguages formats unique subproject languages as short comma-separated codes.
func formatProjectLanguages(subs []utils.Subproject) string {
	langs := utils.UniqueLanguages(subs)
	if len(langs) == 0 {
		return ""
	}
	shorts := make([]string, len(langs))
	for i, l := range langs {
		shorts[i] = langToShort(l)
	}
	return strings.Join(shorts, ", ")
}

// langToShort converts full language name to short code
func langToShort(language string) string {
	switch language {
	case "javascript":
		return "js"
	case "python":
		return "py"
	case "rust":
		return "rs"
	default:
		return language
	}
}

func init() {
	listCmd.Flags().StringVarP(&listLangFilter, "lang", "l", "", "Filter by language (js, py, go, rs)")
	listCmd.Flags().StringVarP(&listNameFilter, "filter", "f", "", "Filter projects by regex on their name")
	listCmd.Flags().BoolVarP(&listAllFlag, "all", "a", false, "Show all details including ID and Package Manager")
	_ = listCmd.RegisterFlagCompletionFunc("lang", completeLangFlag)
}
