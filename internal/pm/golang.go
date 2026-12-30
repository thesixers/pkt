package pm

import (
	"os/exec"
	"path/filepath"
	"strings"
)

// GoMod implements PackageManager for Go modules
type GoMod struct{}

func (g *GoMod) Name() string {
	return "go"
}

func (g *GoMod) Language() string {
	return "go"
}

func (g *GoMod) Add(workDir string, packages []string, dev bool) error {
	// Go doesn't distinguish between dev and prod dependencies
	for _, pkg := range packages {
		if err := runCommandInteractive("go", []string{"get", pkg}, workDir); err != nil {
			return err
		}
	}
	return nil
}

func (g *GoMod) Remove(workDir string, packages []string) error {
	for _, pkg := range packages {
		mod := strings.TrimSpace(pkg)
		if idx := strings.Index(mod, "@"); idx >= 0 {
			mod = strings.TrimSpace(mod[:idx])
		}
		if mod == "" {
			continue
		}
		if err := runCommand("go", []string{"mod", "edit", "-droprequire=" + mod}, workDir); err != nil {
			return err
		}
	}
	return runCommandInteractive("go", []string{"mod", "tidy"}, workDir)
}

func (g *GoMod) Install(workDir string) error {
	return runCommandInteractive("go", []string{"mod", "download"}, workDir)
}

func defaultGoModuleName(workDir string) string {
	name := strings.TrimSpace(filepath.Base(workDir))
	if name == "" || name == "." || name == "/" || name == `\` {
		return "project"
	}
	return strings.ReplaceAll(name, " ", "-")
}

func (g *GoMod) Init(workDir string) error {
	return runCommand("go", []string{"mod", "init", defaultGoModuleName(workDir)}, workDir)
}

func (g *GoMod) Run(workDir string, script string, args []string) error {
	switch script {
	case "build":
		return runCommandInteractive("go", []string{"build", "./..."}, workDir)
	case "test":
		cmdArgs := []string{"test", "./..."}
		cmdArgs = append(cmdArgs, args...)
		return runCommandInteractive("go", cmdArgs, workDir)
	case "run":
		cmdArgs := []string{"run", "."}
		cmdArgs = append(cmdArgs, args...)
		return runCommandInteractive("go", cmdArgs, workDir)
	default:
		// Try to run as a go file or command
		cmdArgs := []string{"run", script}
		cmdArgs = append(cmdArgs, args...)
		return runCommandInteractive("go", cmdArgs, workDir)
	}
}

func (g *GoMod) RunFile(workDir string, target string, interpFlags []string, args []string) error {
	cmdArgs := append([]string{"run"}, interpFlags...)
	cmdArgs = append(cmdArgs, target)
	cmdArgs = append(cmdArgs, args...)
	return runCommandInteractive("go", cmdArgs, workDir)
}

func (g *GoMod) Update(workDir string, packages []string) error {
	if len(packages) == 0 {
		// Update all dependencies
		return runCommandInteractive("go", []string{"get", "-u", "./..."}, workDir)
	}
	// Update specific packages
	for _, pkg := range packages {
		if err := runCommandInteractive("go", []string{"get", "-u", pkg}, workDir); err != nil {
			return err
		}
	}
	return nil
}

func (g *GoMod) IsAvailable() bool {
	_, err := exec.LookPath("go")
	return err == nil
}
