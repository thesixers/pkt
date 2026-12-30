package cmd

import (
	"fmt"

	"github.com/genesix/pkt/internal/db"
	"github.com/genesix/pkt/internal/utils"
	"github.com/spf13/cobra"
)

var migrateCmd = &cobra.Command{
	Use:   "migrate",
	Short: "Check for and migrate legacy pkt databases",
	Long: `Check whether an older pkt database (such as ~/.pkt/pkt.db or an older pkt2.db schema)
exists, back it up when modifying the schema, and migrate it to the current format.

This runs automatically during 'pkt start' and 'pkt upgrade'.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return runDBMigration(true)
	},
}

func runDBMigration(verbose bool) error {
	report, err := db.EnsureMigrated()
	if err != nil {
		return err
	}
	if report == nil {
		return nil
	}

	for _, w := range report.Warnings {
		fmt.Printf("  [!] %s\n", w)
	}

	if !report.Changed() {
		if verbose {
			fmt.Printf("  [=] Database up to date (%s)\n", utils.ShortPath(report.TargetDBPath))
		}
		return nil
	}

	if report.CopiedLegacyDB {
		fmt.Printf("  [+] Migrated legacy database %s → %s (original preserved)\n",
			utils.ShortPath(report.LegacyDBPath), utils.ShortPath(report.TargetDBPath))
	}
	if report.ImportedLegacyRows {
		fmt.Printf("  [+] Imported projects from legacy database %s → %s\n",
			utils.ShortPath(report.LegacyDBPath), utils.ShortPath(report.TargetDBPath))
	}
	if report.BackupPath != "" {
		fmt.Printf("  [+] Created backup at %s\n", utils.ShortPath(report.BackupPath))
	}
	if report.AddedLanguageColumn {
		fmt.Println("  [+] Added projects.language column")
	}
	if report.AddedSubprojectCol {
		fmt.Println("  [+] Added dependencies.subproject column for multi-language projects")
	}
	fmt.Printf("  [+] Database ready: %d project(s), %d dependency record(s)\n",
		report.MigratedProjects, report.MigratedDependencies)
	return nil
}

func init() {
	rootCmd.AddCommand(migrateCmd)
}
