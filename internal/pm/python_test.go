package pm

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestPythonVenvPath(t *testing.T) {
	t.Run("defaults to .venv when neither exists", func(t *testing.T) {
		dir := t.TempDir()
		want := filepath.Join(dir, ".venv")
		if got := PythonVenvPath(dir); got != want {
			t.Errorf("PythonVenvPath() = %q, want %q", got, want)
		}
	})

	t.Run("falls back to existing legacy venv", func(t *testing.T) {
		dir := t.TempDir()
		legacy := filepath.Join(dir, "venv")
		if err := os.MkdirAll(legacy, 0755); err != nil {
			t.Fatal(err)
		}
		if got := PythonVenvPath(dir); got != legacy {
			t.Errorf("PythonVenvPath() = %q, want %q", got, legacy)
		}
	})

	t.Run("returns .venv when it exists", func(t *testing.T) {
		dir := t.TempDir()
		dotVenv := filepath.Join(dir, ".venv")
		if err := os.MkdirAll(dotVenv, 0755); err != nil {
			t.Fatal(err)
		}
		if got := PythonVenvPath(dir); got != dotVenv {
			t.Errorf("PythonVenvPath() = %q, want %q", got, dotVenv)
		}
	})

	t.Run("prefers .venv when both exist", func(t *testing.T) {
		dir := t.TempDir()
		dotVenv := filepath.Join(dir, ".venv")
		legacy := filepath.Join(dir, "venv")
		if err := os.MkdirAll(dotVenv, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(legacy, 0755); err != nil {
			t.Fatal(err)
		}
		if got := PythonVenvPath(dir); got != dotVenv {
			t.Errorf("PythonVenvPath() = %q, want %q", got, dotVenv)
		}
	})
}

func TestPipNormalizePythonPkgName(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"requests==2.31.0", "requests"},
		{"PyYAML>=6.0", "pyyaml"},
		{"zope.interface==6.0", "zope-interface"},
		{"my_pkg[extra]==1.2.3", "my-pkg"},
		{"pkg @ file:///tmp/pkg", "pkg"},
		{"flask==3.0.0  # web", "flask"},
		{"# comment", ""},
		{"-e .", ""},
		{"", ""},
	}
	for _, tt := range tests {
		if got := normalizePythonPkgName(tt.input); got != tt.want {
			t.Errorf("normalizePythonPkgName(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestRequirementsReadMissingFile(t *testing.T) {
	lines, err := readRequirementLines(filepath.Join(t.TempDir(), "missing.txt"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(lines) != 0 {
		t.Errorf("expected empty slice, got %v", lines)
	}
}

func TestRequirementsMergeDev(t *testing.T) {
	existingDev := []string{"# dev deps", "black==24.0.0"}
	beforeFreeze := []string{"requests==2.31.0", "black==24.0.0"}
	afterFreeze := []string{"requests==2.31.0", "black==24.1.0", "pytest==8.2.0", "pluggy==1.5.0"}

	got := mergeDevRequirements(existingDev, beforeFreeze, afterFreeze, []string{"pytest", "black"})
	want := []string{"# dev deps", "black==24.1.0", "pluggy==1.5.0", "pytest==8.2.0"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("mergeDevRequirements() = %v, want %v", got, want)
	}
}

func TestRequirementsFilterProd(t *testing.T) {
	afterFreeze := []string{"requests==2.31.0", "pytest==8.2.0", "black==24.0.0"}
	existingDev := []string{"pytest==8.2.0", "black==24.0.0"}

	// pytest/black stay out of prod requirements.txt
	got := filterProdRequirements(afterFreeze, existingDev, nil)
	want := []string{"requests==2.31.0"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("filterProdRequirements() = %v, want %v", got, want)
	}

	// explicitly requested package is included even if listed in dev
	gotExplicit := filterProdRequirements(afterFreeze, existingDev, []string{"pytest"})
	wantExplicit := []string{"requests==2.31.0", "pytest==8.2.0"}
	if !reflect.DeepEqual(gotExplicit, wantExplicit) {
		t.Errorf("filterProdRequirements(explicit) = %v, want %v", gotExplicit, wantExplicit)
	}
}

func TestRequirementsRemovePackages(t *testing.T) {
	existing := []string{"# dev", "pytest==8.2.0", "black==24.0.0", "my_tool==1.0.0"}
	got := removePackagesFromRequirements(existing, []string{"pytest", "my-tool"})
	want := []string{"# dev", "black==24.0.0"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("removePackagesFromRequirements() = %v, want %v", got, want)
	}
}
