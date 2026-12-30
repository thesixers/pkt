package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/genesix/pkt/internal/config"
	"github.com/genesix/pkt/internal/db"
	"github.com/genesix/pkt/internal/utils"
)

func TestJoinCommandCombinesProjectsAndPreservesGit(t *testing.T) {
	setupCmdTestDB(t)

	cfgDir := t.TempDir()
	wsRoot := filepath.Join(t.TempDir(), "workspace")
	t.Setenv("PKT_CONFIG_DIR", cfgDir)
	if err := config.Save(&config.Config{
		ProjectsRoot:  wsRoot,
		EditorCommand: "code",
		Initialized:   true,
	}); err != nil {
		t.Fatal(err)
	}

	beDir := filepath.Join(t.TempDir(), "backend")
	feDir := filepath.Join(t.TempDir(), "frontend")
	payDir := filepath.Join(t.TempDir(), "payments")
	for _, d := range []string{
		filepath.Join(beDir, ".git"),
		filepath.Join(beDir, "handlers"),
		feDir,
		payDir,
	} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite(t, filepath.Join(beDir, "go.mod"), "module example.com/backend\n")
	mustWrite(t, filepath.Join(feDir, "package.json"), `{"dependencies":{"express":"^4.18.0"}}`)
	mustWrite(t, filepath.Join(payDir, "package.json"), `{"dependencies":{"express":"^4.19.0"}}`)

	if _, err := db.CreateProject("P-BE", "backend", beDir, "go", "go"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateProject("P-FE", "frontend", feDir, "javascript", "pnpm"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateProject("P-PAY", "payments", payDir, "javascript", "npm"); err != nil {
		t.Fatal(err)
	}

	joinName = "my-shop"
	joinOpen = false
	joinYes = true
	t.Cleanup(func() {
		joinName = ""
		joinOpen = false
		joinYes = false
	})

	if err := joinCmd.RunE(joinCmd, []string{"backend", "frontend", "payments"}); err != nil {
		t.Fatalf("joinCmd failed: %v", err)
	}

	all, err := db.ListAllProjects()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 {
		t.Fatalf("expected 1 joined project row, got %d: %+v", len(all), all)
	}
	joined := all[0]
	if joined.Name != "my-shop" || joined.Language != "multi" || joined.PackageManager != "multi" {
		t.Fatalf("unexpected joined project: %+v", joined)
	}

	// .git folder inside backend must remain untouched
	if _, err := os.Stat(filepath.Join(joined.Path, "backend", ".git")); err != nil {
		t.Errorf("expected backend/.git to be preserved, got error: %v", err)
	}

	// pkt.json must contain all 3 subprojects
	manifest, err := utils.LoadPktManifest(joined.Path)
	if err != nil {
		t.Fatalf("LoadPktManifest failed: %v", err)
	}
	if len(manifest.Subprojects) != 3 {
		t.Fatalf("expected 3 subprojects in pkt.json, got %d: %+v", len(manifest.Subprojects), manifest.Subprojects)
	}

	// Both express dependencies must be tracked independently
	deps, err := db.GetDependencies(joined.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(deps) != 2 {
		t.Fatalf("expected 2 overlapping express deps tracked, got %d: %+v", len(deps), deps)
	}

	// Subdirectory resolution works inside backend/handlers
	matched, err := utils.ResolveProjectByCWD(filepath.Join(joined.Path, "backend", "handlers"))
	if err != nil || matched.ID != joined.ID {
		t.Fatalf("ResolveProjectByCWD failed: (%+v, %v)", matched, err)
	}
	sub, err := utils.ResolveSubproject(joined, filepath.Join(joined.Path, "backend", "handlers"), "", false)
	if err != nil || sub.Name != "backend" {
		t.Fatalf("expected subproject backend, got (%+v, %v)", sub, err)
	}

	// Format languages & HasLanguage filter support
	if got := formatProjectLanguages(manifest.Subprojects); got != "go, js" {
		t.Errorf("formatProjectLanguages() = %q, want %q", got, "go, js")
	}
	if !utils.HasLanguage(joined, "go") || !utils.HasLanguage(joined, "javascript") {
		t.Errorf("expected joined project to match both go and javascript filters")
	}
}

func TestJoinCommandRejectsFolderNameCollision(t *testing.T) {
	setupCmdTestDB(t)

	cfgDir := t.TempDir()
	wsRoot := filepath.Join(t.TempDir(), "workspace")
	t.Setenv("PKT_CONFIG_DIR", cfgDir)
	if err := config.Save(&config.Config{ProjectsRoot: wsRoot, Initialized: true}); err != nil {
		t.Fatal(err)
	}

	dir1 := filepath.Join(t.TempDir(), "api")
	dir2 := filepath.Join(t.TempDir(), "api")
	mustMkdir(t, dir1)
	mustMkdir(t, dir2)
	if _, err := db.CreateProject("DUP1", "api-go", dir1, "go", "go"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateProject("DUP2", "api-js", dir2, "javascript", "npm"); err != nil {
		t.Fatal(err)
	}

	joinName = "collision-test"
	joinYes = true
	t.Cleanup(func() {
		joinName = ""
		joinYes = false
	})

	if err := joinCmd.RunE(joinCmd, []string{"api-go", "api-js"}); err == nil {
		t.Fatal("expected collision error, got nil")
	}
	// Original folders must remain untouched
	if _, err := os.Stat(dir1); err != nil {
		t.Errorf("dir1 should still exist: %v", err)
	}
	if _, err := os.Stat(dir2); err != nil {
		t.Errorf("dir2 should still exist: %v", err)
	}
}

func TestJoinCommandRejectsNestedAndDotDotNames(t *testing.T) {
	setupCmdTestDB(t)

	cfgDir := t.TempDir()
	wsRoot := filepath.Join(t.TempDir(), "workspace")
	t.Setenv("PKT_CONFIG_DIR", cfgDir)
	if err := config.Save(&config.Config{ProjectsRoot: wsRoot, Initialized: true}); err != nil {
		t.Fatal(err)
	}

	parent := filepath.Join(t.TempDir(), "parent")
	child := filepath.Join(parent, "child")
	if err := os.MkdirAll(child, 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateProject("NEST1", "parent", parent, "go", "go"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateProject("NEST2", "child", child, "javascript", "npm"); err != nil {
		t.Fatal(err)
	}

	joinYes = true
	t.Cleanup(func() {
		joinName = ""
		joinYes = false
	})

	joinName = "merged"
	if err := joinCmd.RunE(joinCmd, []string{"parent", "child"}); err == nil {
		t.Error("expected error joining nested projects, got nil")
	}

	other := filepath.Join(t.TempDir(), "other")
	if err := os.MkdirAll(other, 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateProject("OTH1", "other", other, "go", "go"); err != nil {
		t.Fatal(err)
	}
	joinName = ".."
	if err := joinCmd.RunE(joinCmd, []string{"parent", "other"}); err == nil {
		t.Error("expected error for '..' joined project name, got nil")
	}
}

func TestBuildCommandLinePOSIXQuoting(t *testing.T) {
	got := buildCommandLine("echo", []string{"hello world", "$(id)", "a'b"}, false)
	want := "echo 'hello world' '$(id)' 'a'\\''b'"
	if got != want {
		t.Errorf("buildCommandLine() = %q, want %q", got, want)
	}
}
