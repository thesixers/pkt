package lang

import (
	"os"
	"path/filepath"
	"testing"
)

func mkdirAndWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestDiscoverSubprojectsPolyglot(t *testing.T) {
	root := t.TempDir()
	mkdirAndWrite(t, filepath.Join(root, "backend", "go.mod"), "module example.com/backend\n")
	mkdirAndWrite(t, filepath.Join(root, "backend", "tools", "go.mod"), "module example.com/nested\n")
	mkdirAndWrite(t, filepath.Join(root, "frontend", "package.json"), `{"name":"frontend"}`)
	mkdirAndWrite(t, filepath.Join(root, "frontend", "pnpm-lock.yaml"), "")
	mkdirAndWrite(t, filepath.Join(root, "payments", "package.json"), `{"name":"payments"}`)
	mkdirAndWrite(t, filepath.Join(root, "payments", "package-lock.json"), "{}")
	// Heavy and hidden folders must be skipped
	mkdirAndWrite(t, filepath.Join(root, "node_modules", "pkg", "package.json"), `{}`)
	mkdirAndWrite(t, filepath.Join(root, ".venv", "sub", "requirements.txt"), "")
	mkdirAndWrite(t, filepath.Join(root, "target", "pkg", "Cargo.toml"), "")

	got, err := DiscoverSubprojects(root, MaxDiscoverDepth)
	if err != nil {
		t.Fatalf("DiscoverSubprojects() error = %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("expected 3 subprojects (backend, frontend, payments), got %d: %+v", len(got), got)
	}

	want := []DiscoveredSubproject{
		{Name: "backend", RelPath: "backend", Language: "go", PackageManager: "go"},
		{Name: "frontend", RelPath: "frontend", Language: "javascript", PackageManager: "pnpm"},
		{Name: "payments", RelPath: "payments", Language: "javascript", PackageManager: "npm"},
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("got[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestDiscoverSubprojectsContainers(t *testing.T) {
	root := t.TempDir()
	mkdirAndWrite(t, filepath.Join(root, "apps", "web", "package.json"), `{}`)
	mkdirAndWrite(t, filepath.Join(root, "services", "api", "pyproject.toml"), `[project]`)

	got, err := DiscoverSubprojects(root, MaxDiscoverDepth)
	if err != nil {
		t.Fatalf("DiscoverSubprojects() error = %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 subprojects, got %d: %+v", len(got), got)
	}
	if got[0].RelPath != "apps/web" || got[0].Language != "javascript" {
		t.Errorf("unexpected first subproject: %+v", got[0])
	}
	if got[1].RelPath != "services/api" || got[1].Language != "python" {
		t.Errorf("unexpected second subproject: %+v", got[1])
	}
}

func TestDiscoverSubprojectsEmptyForSingleProject(t *testing.T) {
	root := t.TempDir()
	mkdirAndWrite(t, filepath.Join(root, "go.mod"), "module example.com/solo\n")
	mkdirAndWrite(t, filepath.Join(root, "cmd", "main.go"), "package main\n")

	got, err := DiscoverSubprojects(root, MaxDiscoverDepth)
	if err != nil {
		t.Fatalf("DiscoverSubprojects() error = %v", err)
	}
	if len(got) != 0 {
		t.Errorf("expected no subprojects for single-language repo, got %+v", got)
	}
}
