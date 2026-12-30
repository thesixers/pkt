package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/AlecAivazis/survey/v2"
	"github.com/genesix/pkt/internal/ai"
	"github.com/genesix/pkt/internal/db"
	"github.com/genesix/pkt/internal/pm"
	"github.com/genesix/pkt/internal/utils"
	"github.com/spf13/cobra"
)

var (
	devFlag       bool
	allFlag       bool
	aiFlag        bool
	aiProvider    string
	addSubproject string
)

var addCmd = &cobra.Command{
	Use:   "add [packages...] | .",
	Short: "Add or install dependencies for the current project",
	Long: `Add one or more dependencies or install all dependencies using its package manager.
Works inside a subproject folder or at the project root (prompts if multiple subprojects).

Supports: JavaScript (npm/pnpm/bun), Python (uv/pip/poetry), Go, Rust

Examples:
  pkt add axios                    # JavaScript
  pkt add -s backend gin           # Target subproject from project root
  pkt add requests flask           # Python
  pkt add -D typescript eslint     # Dev dependencies
  pkt add .                        # Install all dependencies (every subproject)
  pkt add -a                       # Install all dependencies`,
	Args: func(cmd *cobra.Command, args []string) error {
		isAll, _ := cmd.Flags().GetBool("all")
		if !isAll && len(args) == 0 {
			return fmt.Errorf("requires at least 1 package to add, or use --all / . to install all dependencies")
		}
		return nil
	},
	RunE: func(cmd *cobra.Command, args []string) error {
		packages := args
		isAll := allFlag
		if len(packages) > 0 && packages[0] == "." {
			isAll = true
			packages = packages[1:]
		}

		if isAll && len(packages) > 0 {
			return fmt.Errorf("cannot specify packages when using --all or the current directory")
		}
		if isAll && aiFlag {
			return fmt.Errorf("--all cannot be combined with --ai")
		}

		cwd, err := os.Getwd()
		if err != nil {
			return fmt.Errorf("failed to get current directory: %w", err)
		}

		project, err := utils.ResolveProjectByCWD(cwd)
		if err != nil {
			return fmt.Errorf("not in a tracked project. Run this command inside a project folder")
		}

		// Installing all dependencies at the root of a multi-subproject repo installs every subproject.
		if isAll && addSubproject == "" {
			subs := utils.LoadOrBuildSubprojects(project)
			if len(subs) > 1 && filepath.Clean(cwd) != filepath.Clean(project.Path) {
				if matched, ok := utils.MatchSubprojectByCWD(project.Path, cwd, subs); ok {
					subs = []utils.Subproject{*matched}
				}
			}
			for _, sub := range subs {
				subPath, err := utils.SubprojectAbsPath(project.Path, sub)
				if err != nil {
					return err
				}
				packageManager, err := pm.Get(sub.Language, sub.PM)
				if err != nil {
					return err
				}
				if len(subs) > 1 {
					fmt.Printf("📦 Installing dependencies for %s (%s/%s)...\n", sub.Name, sub.Language, sub.PM)
				} else {
					fmt.Printf("📦 Installing dependencies using %s for %s project...\n", sub.PM, sub.Language)
				}
				if err := packageManager.Install(subPath); err != nil {
					return fmt.Errorf("failed to install dependencies for %s: %w", sub.Name, err)
				}
				deps, err := utils.ParseDependencies(subPath, sub.Language)
				if err != nil {
					fmt.Printf("⚠️  Warning: failed to parse dependencies for %s: %v\n", sub.Name, err)
				} else if err := db.SyncSubprojectDependencies(project.ID, sub.Path, deps); err != nil {
					fmt.Printf("⚠️  Warning: failed to sync dependencies for %s: %v\n", sub.Name, err)
				} else if len(deps) > 0 {
					fmt.Printf("✓ Synced %d dependencies for %s\n", len(deps), sub.Name)
				}
			}
			fmt.Println("✓ Dependencies installed")
			return nil
		}

		sub, err := utils.ResolveSubproject(project, cwd, addSubproject, true)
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

		if aiFlag {
			if len(packages) == 0 {
				return fmt.Errorf("please provide a description of the package you want when using --ai")
			}
			desc := strings.Join(packages, " ")

			fmt.Println("🤖 Thinking...")
			sysPrompt := fmt.Sprintf("You are a package-manager assistant for a %s project. The user wants to add a dependency based on their description. Return ONLY the exact space-separated module names to install. No explanation, no markdown backticks, no code blocks.", sub.Language)
			resp, err := ai.AskAI(sysPrompt, desc, aiProvider)
			if err != nil {
				return fmt.Errorf("ai error: %w", err)
			}

			resp = strings.TrimSpace(strings.ReplaceAll(resp, "`", ""))
			if resp == "" {
				return fmt.Errorf("AI could not determine packages to add")
			}

			aiPackages := strings.Split(resp, " ")
			var cleanPkgs []string
			for _, p := range aiPackages {
				p = strings.TrimSpace(p)
				if p != "" {
					cleanPkgs = append(cleanPkgs, p)
				}
			}
			if len(cleanPkgs) == 0 {
				return fmt.Errorf("AI could not determine packages to add")
			}

			prompt := &survey.MultiSelect{
				Message: "🤖 AI suggested the following packages. Select the ones you want to install:",
				Options: cleanPkgs,
				Default: cleanPkgs,
			}

			var selected []string
			if err := survey.AskOne(prompt, &selected); err != nil {
				return fmt.Errorf("cancelled: %w", err)
			}
			if len(selected) == 0 {
				fmt.Println("No packages selected. Aborting.")
				return nil
			}
			packages = selected
			fmt.Println()
		}

		if isAll {
			fmt.Printf("📦 Installing dependencies using %s for %s (%s)...\n", sub.PM, sub.Name, sub.Language)
			if err := packageManager.Install(subPath); err != nil {
				return fmt.Errorf("failed to install dependencies: %w", err)
			}
		} else {
			packagesStr := strings.Join(packages, " ")
			if sub.Path != "." {
				fmt.Printf("Adding %s to %s (%s/%s)...\n", packagesStr, sub.Name, sub.Language, sub.PM)
			} else {
				fmt.Printf("Adding %s...\n", packagesStr)
			}
			if err := packageManager.Add(subPath, packages, devFlag); err != nil {
				return fmt.Errorf("failed to add dependencies: %w", err)
			}
		}

		deps, err := utils.ParseDependencies(subPath, sub.Language)
		if err != nil {
			fmt.Printf("⚠️  Warning: failed to parse dependencies: %v\n", err)
		} else if len(deps) > 0 {
			if err := db.SyncSubprojectDependencies(project.ID, sub.Path, deps); err != nil {
				fmt.Printf("⚠️  Warning: failed to sync dependencies: %v\n", err)
			} else if isAll {
				fmt.Printf("✓ Synced %d dependencies to database\n", len(deps))
			}
		}

		if isAll {
			fmt.Println("✓ Dependencies installed")
		} else if len(packages) == 1 {
			fmt.Printf("✓ Added %s\n", packages[0])
		} else {
			fmt.Printf("✓ Added %d packages: %s\n", len(packages), strings.Join(packages, " "))
		}

		return nil
	},
}

func init() {
	addCmd.Flags().BoolVarP(&devFlag, "dev", "D", false, "Add as dev dependency")
	addCmd.Flags().BoolVarP(&allFlag, "all", "a", false, "Install all dependencies")
	addCmd.Flags().BoolVarP(&aiFlag, "ai", "", false, "Use AI to determine and add dependencies based on description")
	addCmd.Flags().StringVarP(&aiProvider, "provider", "p", "", "Specific AI Provider to use with --ai (openai, gemini, groq)")
	addCmd.Flags().StringVarP(&addSubproject, "subproject", "s", "", "Target subproject inside a multi-language project")
	_ = addCmd.RegisterFlagCompletionFunc("subproject", completeSubprojectsForCurrentProject)
}
