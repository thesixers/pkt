package pm

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGoModDefaultModuleName(t *testing.T) {
	tests := []struct {
		dir  string
		want string
	}{
		{"/home/user/my-app", "my-app"},
		{"/home/user/my sample app", "my-sample-app"},
		{"/home/user/ trimmed ", "trimmed"},
		{"", "project"},
		{".", "project"},
		{"/", "project"},
		{`\`, "project"},
	}
	for _, tt := range tests {
		if got := defaultGoModuleName(tt.dir); got != tt.want {
			t.Errorf("defaultGoModuleName(%q) = %q, want %q", tt.dir, got, tt.want)
		}
	}
}

func TestGoModInit(t *testing.T) {
	if !CheckAvailability("go") {
		t.Skip("go binary not available")
	}

	dir := filepath.Join(t.TempDir(), "my sample app")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}

	g := &GoMod{}
	if err := g.Init(dir); err != nil {
		t.Fatalf("GoMod.Init() error = %v", err)
	}

	data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		t.Fatalf("read go.mod: %v", err)
	}
	content := string(data)
	if !strings.Contains(content, "module my-sample-app") {
		t.Errorf("expected derived module name in go.mod, got:\n%s", content)
	}
	if strings.Contains(content, "example.com/project") {
		t.Errorf("go.mod should not contain hardcoded example.com/project:\n%s", content)
	}
}

func TestGoModRemove(t *testing.T) {
	if !CheckAvailability("go") {
		t.Skip("go binary not available")
	}
	t.Setenv("GOPROXY", "off")

	dir := t.TempDir()
	goModContent := "module example.com/testmod\n\ngo 1.24\n\nrequire (\n\texample.com/unused v1.0.0\n\texample.com/other/v2 v2.0.0\n)\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(goModContent), 0644); err != nil {
		t.Fatal(err)
	}

	g := &GoMod{}
	if err := g.Remove(dir, []string{"", "example.com/unused", "example.com/other/v2@v2.0.0", " @v0.0.0 "}); err != nil {
		t.Fatalf("GoMod.Remove() error = %v", err)
	}

	data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		t.Fatalf("read go.mod: %v", err)
	}
	content := string(data)
	if strings.Contains(content, "example.com/unused") {
		t.Errorf("expected example.com/unused to be removed from go.mod, got:\n%s", content)
	}
	if strings.Contains(content, "example.com/other") {
		t.Errorf("expected example.com/other to be removed from go.mod, got:\n%s", content)
	}
}
