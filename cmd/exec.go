package cmd

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/genesix/pkt/internal/pm"
	"github.com/genesix/pkt/internal/utils"
	"github.com/spf13/cobra"
)

var execSubproject string

var execCmd = &cobra.Command{
	Use:   "exec <project> <command> [args...]",
	Short: "Execute a command in a project's context",
	Long: `Execute a command in the context of a project.

This command will:
  - Change to the project (or subproject) directory
  - For Python pip projects/subprojects: Activate the virtual environment
  - Run the specified command

Examples:
  pkt exec my-app "npm run build"
  pkt exec my-shop -s api "pytest -v"
  pkt exec my-go-app go build -o bin/app
  pkt exec my-rs-app cargo build --release`,
	Args: cobra.MinimumNArgs(2),
	ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		if len(args) == 0 {
			return completeProjects(cmd, args, toComplete)
		}
		return nil, cobra.ShellCompDirectiveNoFileComp
	},
	RunE: func(cmd *cobra.Command, args []string) error {
		projectRef := args[0]
		command := args[1]
		cmdArgs := args[2:]

		project, err := utils.ResolveProject(projectRef)
		if err != nil {
			return err
		}

		targetDir := project.Path
		targetLang := project.Language
		targetPM := project.PackageManager
		label := project.Name

		subs := utils.LoadOrBuildSubprojects(project)
		if execSubproject != "" {
			sub, ok := utils.FindSubproject(subs, execSubproject)
			if !ok {
				return fmt.Errorf("subproject %q not found in %s", execSubproject, project.Name)
			}
			targetDir, err = utils.SubprojectAbsPath(project.Path, *sub)
			if err != nil {
				return err
			}
			targetLang = sub.Language
			targetPM = sub.PM
			label = fmt.Sprintf("%s:%s", project.Name, sub.Name)
		} else if len(subs) == 1 {
			if abs, err := utils.SubprojectAbsPath(project.Path, subs[0]); err == nil {
				targetDir = abs
				targetLang = subs[0].Language
				targetPM = subs[0].PM
			}
		}

		fmt.Printf("📂 Executing in %s (%s)...\n\n", label, targetDir)

		var runCmd *exec.Cmd
		if targetLang == "python" && targetPM == "pip" {
			venvDir := pm.PythonVenvPath(targetDir)
			venvPython := filepath.Join(venvDir, "bin", "python")
			if runtime.GOOS == "windows" {
				venvPython = filepath.Join(venvDir, "Scripts", "python.exe")
			}

			if _, err := os.Stat(venvPython); err == nil {
				if runtime.GOOS == "windows" {
					activateScript := filepath.Join(venvDir, "Scripts", "activate.bat")
					fullCmd := fmt.Sprintf("%s && %s", quoteWindowsArg(activateScript), buildCommandLine(command, cmdArgs, true))
					runCmd = exec.Command("cmd", "/c", fullCmd)
				} else {
					activateScript := filepath.Join(venvDir, "bin", "activate")
					fullCmd := fmt.Sprintf("source %s && %s", shellQuotePOSIX(activateScript), buildCommandLine(command, cmdArgs, false))
					runCmd = exec.Command("bash", "-c", fullCmd)
				}
			} else {
				runCmd = exec.Command("bash", "-c", buildCommandLine(command, cmdArgs, false))
			}
		} else {
			if len(cmdArgs) > 0 {
				runCmd = exec.Command(command, cmdArgs...)
			} else {
				runCmd = exec.Command("bash", "-c", command)
			}
		}

		runCmd.Dir = targetDir
		runCmd.Stdout = os.Stdout
		runCmd.Stderr = os.Stderr
		runCmd.Stdin = os.Stdin

		return runCmd.Run()
	},
}

func buildCommandLine(command string, args []string, windows bool) string {
	if len(args) == 0 {
		return command
	}
	parts := make([]string, 0, len(args)+1)
	parts = append(parts, command)
	for _, arg := range args {
		if windows {
			parts = append(parts, quoteWindowsArg(arg))
		} else {
			parts = append(parts, shellQuotePOSIX(arg))
		}
	}
	return strings.Join(parts, " ")
}

func shellQuotePOSIX(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func quoteWindowsArg(s string) string {
	if !strings.ContainsAny(s, " \t\"") {
		return s
	}
	return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
}

func init() {
	execCmd.Flags().StringVarP(&execSubproject, "subproject", "s", "", "Target subproject inside a multi-language project")
	rootCmd.AddCommand(execCmd)
}
