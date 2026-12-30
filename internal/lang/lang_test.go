package lang

import (
	"os"
	"path/filepath"
	"testing"
)

func touchFiles(t *testing.T, dir string, names ...string) {
	t.Helper()
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(""), 0644); err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
	}
}

func TestJavaScriptDetectPackageManager(t *testing.T) {
	tests := []struct {
		name  string
		files []string
		want  string
	}{
		{"pnpm wins over bun and npm", []string{"pnpm-lock.yaml", "bun.lockb", "bun.lock", "package-lock.json"}, "pnpm"},
		{"bun.lockb wins over npm", []string{"bun.lockb", "package-lock.json"}, "bun"},
		{"bun.lock wins over npm", []string{"bun.lock", "package-lock.json"}, "bun"},
		{"bun.lock alone", []string{"bun.lock"}, "bun"},
		{"npm when only package-lock.json", []string{"package-lock.json"}, "npm"},
		{"default pnpm when no lockfiles", nil, "pnpm"},
	}

	js := &JavaScript{}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			touchFiles(t, dir, tt.files...)
			// Repeat to ensure deterministic precedence regardless of map randomization
			for i := 0; i < 20; i++ {
				if got := js.DetectPackageManager(dir); got != tt.want {
					t.Fatalf("iteration %d: DetectPackageManager() = %q, want %q", i, got, tt.want)
				}
			}
		})
	}
}

func TestPythonDetectPackageManager(t *testing.T) {
	tests := []struct {
		name  string
		files []string
		want  string
	}{
		{"uv.lock wins over poetry and pipenv", []string{"uv.lock", "poetry.lock", "Pipfile.lock"}, "uv"},
		{"poetry.lock wins over pipenv", []string{"poetry.lock", "Pipfile.lock"}, "poetry"},
		{"Pipfile.lock returns pip", []string{"Pipfile.lock"}, "pip"},
		{"pyproject.toml falls back to uv", []string{"pyproject.toml"}, "uv"},
		{"requirements.txt falls back to pip", []string{"requirements.txt"}, "pip"},
		{"default uv when no indicators", nil, "uv"},
	}

	py := &Python{}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			touchFiles(t, dir, tt.files...)
			for i := 0; i < 20; i++ {
				if got := py.DetectPackageManager(dir); got != tt.want {
					t.Fatalf("iteration %d: DetectPackageManager() = %q, want %q", i, got, tt.want)
				}
			}
		})
	}
}
