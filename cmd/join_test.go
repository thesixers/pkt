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

func TestJoinCommandAppendPreservesExistingSubprojectsAndManifest(t *testing.T) {
	setupCmdTestDB(t)

	cfgDir := t.TempDir()
	wsRoot := filepath.Join(t.TempDir(), "workspace")
	t.Setenv("PKT_CONFIG_DIR", cfgDir)
	if err := config.Save(&config.Config{ProjectsRoot: wsRoot, Initialized: true}); err != nil {
		t.Fatal(err)
	}

	shopDir := filepath.Join(wsRoot, "my-shop")
	if err := os.MkdirAll(filepath.Join(shopDir, "frontend"), 0755); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(shopDir, "frontend", "package.json"), `{"dependencies":{"react":"^18.0.0"}}`)
	// Set a manual PM override (bun) with no lockfile — append must preserve it.
	if err := utils.SavePktManifest(shopDir, &utils.PktManifest{
		Name: "my-shop",
		Subprojects: []utils.Subproject{
			{Name: "frontend", Path: "frontend", Language: "javascript", PM: "bun"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateProject("SHOP-1", "my-shop", shopDir, "javascript", "bun"); err != nil {
		t.Fatal(err)
	}
	if err := db.SyncSubprojectDependencies("SHOP-1", "frontend", map[string]*db.Dependency{
		"react": {Name: "react", Version: "^18.0.0", DepType: "prod"},
	}); err != nil {
		t.Fatal(err)
	}

	workerDir := filepath.Join(t.TempDir(), "worker")
	if err := os.MkdirAll(filepath.Join(workerDir, ".git"), 0755); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(workerDir, "go.mod"), "module example.com/worker\n\nrequire example.com/lib v1.2.3\n")
	if _, err := db.CreateProject("WORK-1", "worker", workerDir, "go", "go"); err != nil {
		t.Fatal(err)
	}

	joinName = ""
	joinAppend = "my-shop"
	joinOpen = false
	joinYes = true
	t.Cleanup(func() {
		joinName = ""
		joinAppend = ""
		joinOpen = false
		joinYes = false
	})

	if err := joinCmd.RunE(joinCmd, []string{"worker"}); err != nil {
		t.Fatalf("join --append failed: %v", err)
	}

	all, err := db.ListAllProjects()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 || all[0].ID != "SHOP-1" {
		t.Fatalf("expected only SHOP-1 to remain, got %+v", all)
	}
	if all[0].Language != "multi" || all[0].PackageManager != "multi" {
		t.Errorf("expected summary multi/multi, got %s/%s", all[0].Language, all[0].PackageManager)
	}

	// Worker moved flat into my-shop/worker with .git intact.
	if _, err := os.Stat(filepath.Join(shopDir, "worker", ".git")); err != nil {
		t.Errorf("expected my-shop/worker/.git preserved: %v", err)
	}

	// Existing frontend manual PM override (bun) preserved alongside worker.
	manifest, err := utils.LoadPktManifest(shopDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(manifest.Subprojects) != 2 {
		t.Fatalf("expected 2 subprojects, got %+v", manifest.Subprojects)
	}
	if manifest.Subprojects[0].Name != "frontend" || manifest.Subprojects[0].PM != "bun" {
		t.Errorf("expected frontend/bun preserved, got %+v", manifest.Subprojects[0])
	}
	if manifest.Subprojects[1].Name != "worker" || manifest.Subprojects[1].Path != "worker" || manifest.Subprojects[1].Language != "go" {
		t.Errorf("unexpected appended subproject: %+v", manifest.Subprojects[1])
	}

	// Both existing and appended deps are present.
	deps, err := db.GetDependencies("SHOP-1")
	if err != nil || len(deps) != 2 {
		t.Fatalf("expected 2 total deps (react + example.com/lib), got (%+v, %v)", deps, err)
	}
}

func TestJoinCommandAppendValidation(t *testing.T) {
	setupCmdTestDB(t)

	cfgDir := t.TempDir()
	wsRoot := filepath.Join(t.TempDir(), "workspace")
	t.Setenv("PKT_CONFIG_DIR", cfgDir)
	if err := config.Save(&config.Config{ProjectsRoot: wsRoot, Initialized: true}); err != nil {
		t.Fatal(err)
	}

	shopDir := filepath.Join(wsRoot, "my-shop")
	if err := os.MkdirAll(filepath.Join(shopDir, "api"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := utils.SavePktManifest(shopDir, &utils.PktManifest{
		Name: "my-shop",
		Subprojects: []utils.Subproject{
			{Name: "api", Path: "api", Language: "go", PM: "go"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	apiDir := filepath.Join(t.TempDir(), "api")
	if err := os.MkdirAll(apiDir, 0755); err != nil {
		t.Fatal(err)
	}
	legacyDir := filepath.Join(t.TempDir(), "legacy")
	if err := os.MkdirAll(legacyDir, 0755); err != nil {
		t.Fatal(err)
	}
	singleDir := filepath.Join(t.TempDir(), "single")
	if err := os.MkdirAll(singleDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := utils.SavePktManifest(singleDir, &utils.PktManifest{
		Name: "single",
		Subprojects: []utils.Subproject{
			{Name: "single", Path: ".", Language: "go", PM: "go"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	monoDir := filepath.Join(t.TempDir(), "mono")
	if err := os.MkdirAll(filepath.Join(monoDir, "web"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := utils.SavePktManifest(monoDir, &utils.PktManifest{
		Name: "mono",
		Subprojects: []utils.Subproject{
			{Name: "root", Path: ".", Language: "go", PM: "go"},
			{Name: "web", Path: "web", Language: "javascript", PM: "npm"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateProject("SHOP-2", "my-shop", shopDir, "go", "go"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateProject("API-2", "api", apiDir, "go", "go"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateProject("LEG-2", "legacy", legacyDir, "go", "go"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateProject("SGL-2", "single", singleDir, "go", "go"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateProject("MONO-2", "mono", monoDir, "multi", "multi"); err != nil {
		t.Fatal(err)
	}

	joinYes = true
	t.Cleanup(func() {
		joinName = ""
		joinAppend = ""
		joinYes = false
	})

	// Reject --name with --append.
	joinAppend = "my-shop"
	joinName = "other"
	if err := joinCmd.RunE(joinCmd, []string{"api"}); err == nil {
		t.Error("expected error when combining --name and --append")
	}

	// Reject appending into itself.
	joinName = ""
	if err := joinCmd.RunE(joinCmd, []string{"my-shop"}); err == nil {
		t.Error("expected error appending project into itself")
	}

	// Reject folder collision inside target.
	if err := joinCmd.RunE(joinCmd, []string{"api"}); err == nil {
		t.Error("expected error when api folder already exists inside my-shop")
	}

	// Reject appending into non-grouped/non-joined projects.
	for _, target := range []string{"legacy", "single", "mono"} {
		joinAppend = target
		if err := joinCmd.RunE(joinCmd, []string{"api"}); err == nil {
			t.Errorf("expected error appending into non-grouped project %q", target)
		}
	}

	// --append completion only suggests grouped/joined projects.
	gotCompletions, _ := completeGroupedProjects(joinCmd, nil, "")
	if len(gotCompletions) != 1 || gotCompletions[0] != "my-shop" {
		t.Errorf("completeGroupedProjects() = %v, want [my-shop]", gotCompletions)
	}
}
