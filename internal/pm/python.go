package pm

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// UV implements PackageManager for uv (fast Python package manager)
// UV handles venv automatically
type UV struct{}

func (u *UV) Name() string {
	return "uv"
}

func (u *UV) Language() string {
	return "python"
}

func (u *UV) Add(workDir string, packages []string, dev bool) error {
	args := []string{"add"}
	if dev {
		args = append(args, "--dev")
	}
	args = append(args, packages...)
	return runCommandInteractive("uv", args, workDir)
}

func (u *UV) Remove(workDir string, packages []string) error {
	args := append([]string{"remove"}, packages...)
	return runCommandInteractive("uv", args, workDir)
}

func (u *UV) Install(workDir string) error {
	return runCommandInteractive("uv", []string{"sync"}, workDir)
}

func (u *UV) Init(workDir string) error {
	return runCommand("uv", []string{"init"}, workDir)
}

func (u *UV) Run(workDir string, script string, args []string) error {
	cmdArgs := []string{"run", script}
	cmdArgs = append(cmdArgs, args...)
	return runCommandInteractive("uv", cmdArgs, workDir)
}

func (u *UV) RunFile(workDir string, target string, interpFlags []string, args []string) error {
	cmdArgs := append([]string{"run", "python"}, interpFlags...)
	cmdArgs = append(cmdArgs, target)
	cmdArgs = append(cmdArgs, args...)
	return runCommandInteractive("uv", cmdArgs, workDir)
}

func (u *UV) Update(workDir string, packages []string) error {
	if len(packages) == 0 {
		if err := runCommandInteractive("uv", []string{"lock", "--upgrade"}, workDir); err != nil {
			return err
		}
	} else {
		args := []string{"lock", "--upgrade-package"}
		args = append(args, packages...)
		if err := runCommandInteractive("uv", args, workDir); err != nil {
			return err
		}
	}
	return runCommandInteractive("uv", []string{"sync"}, workDir)
}

func (u *UV) IsAvailable() bool {
	_, err := exec.LookPath("uv")
	return err == nil
}

// Pip implements PackageManager for pip with venv support
type Pip struct{}

func (p *Pip) Name() string {
	return "pip"
}

func (p *Pip) Language() string {
	return "python"
}

// PythonVenvPath returns the path to a project's Python virtual environment.
// It prefers .venv, falls back to an existing legacy venv directory, and
// defaults to .venv when neither exists yet.
func PythonVenvPath(workDir string) string {
	dotVenv := filepath.Join(workDir, ".venv")
	if _, err := os.Stat(dotVenv); err == nil {
		return dotVenv
	}
	legacyVenv := filepath.Join(workDir, "venv")
	if _, err := os.Stat(legacyVenv); err == nil {
		return legacyVenv
	}
	return dotVenv
}

// venvPath returns the path to the venv directory
func (p *Pip) venvPath(workDir string) string {
	return PythonVenvPath(workDir)
}

// venvPip returns the pip executable path inside venv
func (p *Pip) venvPip(workDir string) string {
	if runtime.GOOS == "windows" {
		return filepath.Join(p.venvPath(workDir), "Scripts", "pip.exe")
	}
	return filepath.Join(p.venvPath(workDir), "bin", "pip")
}

// venvPython returns the python executable path inside venv
func (p *Pip) venvPython(workDir string) string {
	if runtime.GOOS == "windows" {
		return filepath.Join(p.venvPath(workDir), "Scripts", "python.exe")
	}
	return filepath.Join(p.venvPath(workDir), "bin", "python")
}

// ensureVenv creates a virtual environment if it doesn't exist
func (p *Pip) ensureVenv(workDir string) error {
	venvDir := p.venvPath(workDir)

	// Check if venv already exists
	if _, err := os.Stat(venvDir); err == nil {
		return nil
	}

	// Create venv using python -m venv
	fmt.Println("Creating virtual environment...")
	cmd := exec.Command("python3", "-m", "venv", ".venv")
	cmd.Dir = workDir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		// Try python instead of python3
		cmd = exec.Command("python", "-m", "venv", ".venv")
		cmd.Dir = workDir
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("failed to create venv: %w", err)
		}
	}
	fmt.Println("✓ Created .venv/")
	return nil
}

func (p *Pip) Add(workDir string, packages []string, dev bool) error {
	// Ensure venv exists
	if err := p.ensureVenv(workDir); err != nil {
		return err
	}

	var beforeFreeze []string
	if dev {
		beforeFreeze, _ = p.pipFreeze(workDir)
	}

	// Install using venv pip
	pip := p.venvPip(workDir)
	args := append([]string{"install"}, packages...)
	if err := runCommandInteractive(pip, args, workDir); err != nil {
		return err
	}

	// Update requirements file
	return p.freezeRequirements(workDir, dev, beforeFreeze, packages)
}

func (p *Pip) pipFreeze(workDir string) ([]string, error) {
	pip := p.venvPip(workDir)
	cmd := exec.Command(pip, "freeze")
	cmd.Dir = workDir
	output, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	return parseRequirementLines(string(output)), nil
}

func (p *Pip) freezeRequirements(workDir string, dev bool, beforeFreeze []string, requested []string) error {
	afterFreeze, err := p.pipFreeze(workDir)
	if err != nil {
		return err
	}

	devPath := filepath.Join(workDir, "requirements-dev.txt")
	existingDev, err := readRequirementLines(devPath)
	if err != nil {
		return err
	}

	if dev {
		updated := mergeDevRequirements(existingDev, beforeFreeze, afterFreeze, requested)
		return writeRequirementLines(devPath, updated)
	}

	reqPath := filepath.Join(workDir, "requirements.txt")
	filtered := filterProdRequirements(afterFreeze, existingDev, requested)
	return writeRequirementLines(reqPath, filtered)
}

func normalizePythonPkgName(spec string) string {
	line := strings.TrimSpace(spec)
	if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "-") {
		return ""
	}
	if idx := strings.Index(line, "#"); idx >= 0 {
		line = strings.TrimSpace(line[:idx])
	}
	if idx := strings.IndexAny(line, "[=<>!~;@ \t"); idx >= 0 {
		line = line[:idx]
	}
	line = strings.ToLower(strings.TrimSpace(line))
	line = strings.ReplaceAll(line, "_", "-")
	line = strings.ReplaceAll(line, ".", "-")
	return line
}

func parseRequirementLines(content string) []string {
	var lines []string
	for _, raw := range strings.Split(content, "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		if line == "" {
			continue
		}
		lines = append(lines, line)
	}
	return lines
}

func readRequirementLines(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	return parseRequirementLines(string(data)), nil
}

func writeRequirementLines(path string, lines []string) error {
	if len(lines) == 0 {
		return os.WriteFile(path, []byte(""), 0644)
	}
	return os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0644)
}

func requirementNames(lines []string) map[string]bool {
	names := make(map[string]bool)
	for _, line := range lines {
		if name := normalizePythonPkgName(line); name != "" {
			names[name] = true
		}
	}
	return names
}

// mergeDevRequirements preserves existing dev entries and merges only newly
// added or updated lines from the post-install freeze (plus requested packages
// that were already present).
func mergeDevRequirements(existingDev, beforeFreeze, afterFreeze, requested []string) []string {
	beforeSet := make(map[string]bool, len(beforeFreeze))
	for _, line := range beforeFreeze {
		beforeSet[line] = true
	}
	requestedSet := requirementNames(requested)

	byName := make(map[string]string)
	var passthrough []string
	for _, line := range existingDev {
		if name := normalizePythonPkgName(line); name != "" {
			byName[name] = line
		} else {
			passthrough = append(passthrough, line)
		}
	}

	for _, line := range afterFreeze {
		name := normalizePythonPkgName(line)
		if name == "" {
			continue
		}
		if !beforeSet[line] || requestedSet[name] {
			byName[name] = line
		}
	}

	names := make([]string, 0, len(byName))
	for name := range byName {
		names = append(names, name)
	}
	sort.Strings(names)

	result := make([]string, 0, len(passthrough)+len(names))
	result = append(result, passthrough...)
	for _, name := range names {
		result = append(result, byName[name])
	}
	return result
}

// filterProdRequirements removes packages tracked only in requirements-dev.txt
// unless explicitly requested as prod dependencies.
func filterProdRequirements(afterFreeze, existingDev, requested []string) []string {
	devNames := requirementNames(existingDev)
	requestedSet := requirementNames(requested)

	var result []string
	for _, line := range afterFreeze {
		name := normalizePythonPkgName(line)
		if name != "" && devNames[name] && !requestedSet[name] {
			continue
		}
		result = append(result, line)
	}
	return result
}

func removePackagesFromRequirements(existing, packages []string) []string {
	toRemove := requirementNames(packages)
	var result []string
	for _, line := range existing {
		if name := normalizePythonPkgName(line); name != "" && toRemove[name] {
			continue
		}
		result = append(result, line)
	}
	return result
}

func (p *Pip) Remove(workDir string, packages []string) error {
	// Ensure venv exists
	if err := p.ensureVenv(workDir); err != nil {
		return err
	}

	pip := p.venvPip(workDir)
	args := append([]string{"uninstall", "-y"}, packages...)
	if err := runCommandInteractive(pip, args, workDir); err != nil {
		return err
	}

	// Update requirements-dev.txt if it exists
	devPath := filepath.Join(workDir, "requirements-dev.txt")
	if _, err := os.Stat(devPath); err == nil {
		existingDev, err := readRequirementLines(devPath)
		if err != nil {
			return err
		}
		updatedDev := removePackagesFromRequirements(existingDev, packages)
		if err := writeRequirementLines(devPath, updatedDev); err != nil {
			return err
		}
	}

	// Update requirements.txt
	return p.freezeRequirements(workDir, false, nil, nil)
}

func (p *Pip) Install(workDir string) error {
	// Ensure venv exists
	if err := p.ensureVenv(workDir); err != nil {
		return err
	}

	reqPath := filepath.Join(workDir, "requirements.txt")
	if _, err := os.Stat(reqPath); err == nil {
		pip := p.venvPip(workDir)
		return runCommandInteractive(pip, []string{"install", "-r", "requirements.txt"}, workDir)
	}
	return nil
}

func (p *Pip) Init(workDir string) error {
	// Create venv
	if err := p.ensureVenv(workDir); err != nil {
		return err
	}

	// Create empty requirements.txt
	reqPath := filepath.Join(workDir, "requirements.txt")
	return os.WriteFile(reqPath, []byte("# Python dependencies\n"), 0644)
}

func (p *Pip) Run(workDir string, script string, args []string) error {
	// Ensure venv exists
	if err := p.ensureVenv(workDir); err != nil {
		return err
	}

	python := p.venvPython(workDir)

	// Handle common scripts
	switch script {
	case "test":
		// Run pytest if available, else python -m pytest
		cmdArgs := []string{"-m", "pytest"}
		cmdArgs = append(cmdArgs, args...)
		return runCommandInteractive(python, cmdArgs, workDir)
	default:
		// Check if it's a Python file that might need special handling
		if strings.HasSuffix(script, ".py") {
			filePath := filepath.Join(workDir, script)
			
			// Check for Streamlit apps
			if isStreamlitApp(filePath) {
				fmt.Println("🎈 Detected Streamlit app, running with streamlit...")
				cmdArgs := []string{"-m", "streamlit", "run", script}
				cmdArgs = append(cmdArgs, args...)
				return runCommandInteractive(python, cmdArgs, workDir)
			}
			
			// Check for ASGI apps (FastAPI, Starlette, Litestar)
			if isASGIApp(filePath) {
				// Run with uvicorn for ASGI apps
				moduleName := strings.TrimSuffix(script, ".py")
				fmt.Println("🚀 Detected ASGI app, running with uvicorn...")
				cmdArgs := []string{"-m", "uvicorn", moduleName + ":app", "--reload"}
				cmdArgs = append(cmdArgs, args...)
				return runCommandInteractive(python, cmdArgs, workDir)
			}
		}
		// Try to run as a Python file
		cmdArgs := []string{script}
		cmdArgs = append(cmdArgs, args...)
		return runCommandInteractive(python, cmdArgs, workDir)
	}
}

func (p *Pip) RunFile(workDir string, target string, interpFlags []string, args []string) error {
	var python string
	
	// Check if venv exists without auto-creating it
	venvDir := p.venvPath(workDir)
	if _, err := os.Stat(venvDir); err == nil {
		python = p.venvPython(workDir)
	} else {
		python = "python3"
		if !checkTool("python3") {
			python = "python"
		}
	}

	cmdArgs := append([]string{}, interpFlags...)
	cmdArgs = append(cmdArgs, target)
	cmdArgs = append(cmdArgs, args...)
	return runCommandInteractive(python, cmdArgs, workDir)
}

// checkTool locally checks if command exists
func checkTool(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// isStreamlitApp checks if a Python file contains Streamlit imports
func isStreamlitApp(filePath string) bool {
	content, err := os.ReadFile(filePath)
	if err != nil {
		return false
	}
	
	fileContent := string(content)
	streamlitPatterns := []string{
		"import streamlit",
		"from streamlit import",
	}
	
	for _, pattern := range streamlitPatterns {
		if strings.Contains(fileContent, pattern) {
			return true
		}
	}
	return false
}

// isASGIApp checks if a Python file contains ASGI framework imports (FastAPI, Starlette, Litestar)
func isASGIApp(filePath string) bool {
	content, err := os.ReadFile(filePath)
	if err != nil {
		return false
	}
	
	fileContent := string(content)
	// Check for common ASGI frameworks
	asgiPatterns := []string{
		"from fastapi import",
		"from fastapi.applications import",
		"import fastapi",
		"FastAPI()",
		"from starlette.applications import",
		"from starlette import",
		"import starlette",
		"Starlette()",
		"from litestar import",
		"import litestar",
		"Litestar(",
	}
	
	for _, pattern := range asgiPatterns {
		if strings.Contains(fileContent, pattern) {
			return true
		}
	}
	return false
}

func (p *Pip) Update(workDir string, packages []string) error {
	// Ensure venv exists
	if err := p.ensureVenv(workDir); err != nil {
		return err
	}

	pip := p.venvPip(workDir)

	if len(packages) == 0 {
		// Update all packages from requirements.txt
		reqPath := filepath.Join(workDir, "requirements.txt")
		if _, err := os.Stat(reqPath); err == nil {
			return runCommandInteractive(pip, []string{"install", "-U", "-r", "requirements.txt"}, workDir)
		}
		return nil
	}

	args := []string{"install", "-U"}
	args = append(args, packages...)
	return runCommandInteractive(pip, args, workDir)
}

func (p *Pip) IsAvailable() bool {
	_, err := exec.LookPath("pip")
	if err != nil {
		_, err = exec.LookPath("pip3")
	}
	return err == nil
}

// Poetry implements PackageManager for poetry
// Poetry handles venv automatically when in-project = true
type Poetry struct{}

func (p *Poetry) Name() string {
	return "poetry"
}

func (p *Poetry) Language() string {
	return "python"
}

func (p *Poetry) Add(workDir string, packages []string, dev bool) error {
	args := []string{"add"}
	if dev {
		args = append(args, "--group", "dev")
	}
	args = append(args, packages...)
	return runCommandInteractive("poetry", args, workDir)
}

func (p *Poetry) Remove(workDir string, packages []string) error {
	args := append([]string{"remove"}, packages...)
	return runCommandInteractive("poetry", args, workDir)
}

func (p *Poetry) Install(workDir string) error {
	return runCommandInteractive("poetry", []string{"install"}, workDir)
}

func (p *Poetry) Init(workDir string) error {
	// Initialize poetry project
	if err := runCommand("poetry", []string{"init", "-n"}, workDir); err != nil {
		return err
	}
	// Configure poetry to create venv in project directory
	return runCommand("poetry", []string{"config", "virtualenvs.in-project", "true", "--local"}, workDir)
}

func (p *Poetry) Run(workDir string, script string, args []string) error {
	cmdArgs := []string{"run", script}
	cmdArgs = append(cmdArgs, args...)
	return runCommandInteractive("poetry", cmdArgs, workDir)
}

func (p *Poetry) RunFile(workDir string, target string, interpFlags []string, args []string) error {
	cmdArgs := append([]string{"run", "python"}, interpFlags...)
	cmdArgs = append(cmdArgs, target)
	cmdArgs = append(cmdArgs, args...)
	return runCommandInteractive("poetry", cmdArgs, workDir)
}

func (p *Poetry) Update(workDir string, packages []string) error {
	args := []string{"update"}
	args = append(args, packages...)
	return runCommandInteractive("poetry", args, workDir)
}

func (p *Poetry) IsAvailable() bool {
	_, err := exec.LookPath("poetry")
	return err == nil
}
