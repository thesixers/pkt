package cmd

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/genesix/pkt/internal/db"
	"github.com/genesix/pkt/internal/utils"
)

func TestRenameSubprojectMovesFolderManifestAndDeps(t *testing.T) {
	setupCmdTestDB(t)

	shopDir := filepath.Join(t.TempDir(), "my-shop")
	for _, sub := range []string{"backend", "frontend", filepath.Join("packages", "ui")} {
		if err := os.MkdirAll(filepath.Join(shopDir, sub), 0755); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite(t, filepath.Join(shopDir, "backend", "go.mod"), "module example.com/backend\n")
	if err := utils.SavePktManifest(shopDir, &utils.PktManifest{
		Name: "my-shop",
		Subprojects: []utils.Subproject{
			{Name: "backend", Path: "backend", Language: "go", PM: "go"},
			{Name: "frontend", Path: "frontend", Language: "javascript", PM: "pnpm"},
			{Name: "packages", Path: "packages", Language: "javascript", PM: "npm"},
			{Name: "ui", Path: "packages/ui", Language: "javascript", PM: "npm"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateProject("SHOP-R1", "my-shop", shopDir, "multi", "multi"); err != nil {
		t.Fatal(err)
	}
	if err := db.SyncSubprojectDependencies("SHOP-R1", "backend", map[string]*db.Dependency{
		"gin": {Name: "gin", Version: "v1.9.0", DepType: "prod"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.SyncSubprojectDependencies("SHOP-R1", "packages", map[string]*db.Dependency{
		"turbo": {Name: "turbo", Version: "^2.0.0", DepType: "dev"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.SyncSubprojectDependencies("SHOP-R1", "packages/ui", map[string]*db.Dependency{
		"react": {Name: "react", Version: "^18.0.0", DepType: "prod"},
	}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { renameSubproject = "" })

	// Rename from inside the project using CWD resolution.
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(shopDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	renameSubproject = "backend"
	if err := renameCmd.RunE(renameCmd, []string{"api"}); err != nil {
		t.Fatalf("rename subproject from cwd failed: %v", err)
	}

	if _, err := os.Stat(filepath.Join(shopDir, "api", "go.mod")); err != nil {
		t.Errorf("expected backend moved to api: %v", err)
	}
	if _, err := os.Stat(filepath.Join(shopDir, "backend")); !os.IsNotExist(err) {
		t.Errorf("expected old backend folder removed, got err=%v", err)
	}
	apiDeps, err := db.GetSubprojectDependencies("SHOP-R1", "api")
	if err != nil || len(apiDeps) != 1 || apiDeps[0].Name != "gin" {
		t.Fatalf("expected gin dep moved to 'api', got (%+v, %v)", apiDeps, err)
	}
	oldDeps, err := db.GetSubprojectDependencies("SHOP-R1", "backend")
	if err != nil || len(oldDeps) != 0 {
		t.Fatalf("expected no deps left under 'backend', got (%+v, %v)", oldDeps, err)
	}

	// Rename a parent directory subproject from outside using explicit project name.
	if err := os.Chdir(origWD); err != nil {
		t.Fatal(err)
	}
	renameSubproject = "packages"
	if err := renameCmd.RunE(renameCmd, []string{"my-shop", "apps"}); err != nil {
		t.Fatalf("rename parent subproject failed: %v", err)
	}

	manifest, err := utils.LoadPktManifest(shopDir)
	if err != nil {
		t.Fatal(err)
	}
	wantSubs := []utils.Subproject{
		{Name: "api", Path: "api", Language: "go", PM: "go"},
		{Name: "frontend", Path: "frontend", Language: "javascript", PM: "pnpm"},
		{Name: "apps", Path: "apps", Language: "javascript", PM: "npm"},
		{Name: "ui", Path: "apps/ui", Language: "javascript", PM: "npm"},
	}
	if !reflect.DeepEqual(manifest.Subprojects, wantSubs) {
		t.Fatalf("manifest subprojects = %+v, want %+v", manifest.Subprojects, wantSubs)
	}

	if _, err := os.Stat(filepath.Join(shopDir, "apps", "ui")); err != nil {
		t.Errorf("expected nested packages/ui moved to apps/ui: %v", err)
	}
	uiDeps, err := db.GetSubprojectDependencies("SHOP-R1", "apps/ui")
	if err != nil || len(uiDeps) != 1 || uiDeps[0].Name != "react" {
		t.Fatalf("expected react dep moved to 'apps/ui', got (%+v, %v)", uiDeps, err)
	}
	appsDeps, err := db.GetSubprojectDependencies("SHOP-R1", "apps")
	if err != nil || len(appsDeps) != 1 || appsDeps[0].Name != "turbo" {
		t.Fatalf("expected turbo dep moved to 'apps', got (%+v, %v)", appsDeps, err)
	}

	// Completion with explicit project argument lists the updated names.
	got, _ := completeRenameSubprojects(renameCmd, []string{"my-shop"}, "a")
	wantComp := []string{"api", "apps"}
	if !reflect.DeepEqual(got, wantComp) {
		t.Errorf("completeRenameSubprojects() = %v, want %v", got, wantComp)
	}
}

func TestRenameSubprojectRootLabelOnlyAndValidation(t *testing.T) {
	setupCmdTestDB(t)

	// Monorepo with root "." + web subfolder.
	monoDir := filepath.Join(t.TempDir(), "mono")
	if err := os.MkdirAll(filepath.Join(monoDir, "web"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(monoDir, "taken"), 0755); err != nil {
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
	if _, err := db.CreateProject("MONO-R1", "mono", monoDir, "multi", "multi"); err != nil {
		t.Fatal(err)
	}
	if err := db.SyncSubprojectDependencies("MONO-R1", ".", map[string]*db.Dependency{
		"cobra": {Name: "cobra", Version: "v1.8.0", DepType: "prod"},
	}); err != nil {
		t.Fatal(err)
	}

	// Single-root project and legacy project without pkt.json.
	singleDir := filepath.Join(t.TempDir(), "single")
	mustMkdir(t, singleDir)
	if err := utils.SavePktManifest(singleDir, &utils.PktManifest{
		Name:        "single",
		Subprojects: []utils.Subproject{{Name: "single", Path: ".", Language: "go", PM: "go"}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateProject("SGL-R1", "single", singleDir, "go", "go"); err != nil {
		t.Fatal(err)
	}
	legacyDir := filepath.Join(t.TempDir(), "legacy")
	mustMkdir(t, legacyDir)
	if _, err := db.CreateProject("LEG-R1", "legacy", legacyDir, "go", "go"); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { renameSubproject = "" })

	// Renaming "." entry updates only its manifest label and keeps root path/deps.
	renameSubproject = "root"
	if err := renameCmd.RunE(renameCmd, []string{"mono", "core"}); err != nil {
		t.Fatalf("rename root label failed: %v", err)
	}
	manifest, err := utils.LoadPktManifest(monoDir)
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Subprojects[0].Name != "core" || manifest.Subprojects[0].Path != "." {
		t.Fatalf("unexpected root subproject after label rename: %+v", manifest.Subprojects[0])
	}
	rootDeps, err := db.GetSubprojectDependencies("MONO-R1", ".")
	if err != nil || len(rootDeps) != 1 || rootDeps[0].Name != "cobra" {
		t.Fatalf("expected cobra dep preserved at '.', got (%+v, %v)", rootDeps, err)
	}

	// Validation cases that must fail.
	cases := []struct {
		name string
		sub  string
		args []string
	}{
		{"invalid slash", "web", []string{"mono", "a/b"}},
		{"invalid dotdot", "web", []string{"mono", ".."}},
		{"missing subproject", "ghost", []string{"mono", "api"}},
		{"name collision", "web", []string{"mono", "core"}},
		{"folder exists on disk", "web", []string{"mono", "taken"}},
		{"same name and path", "web", []string{"mono", "web"}},
		{"single root project", "single", []string{"single", "app"}},
		{"legacy project without manifest", "legacy", []string{"legacy", "app"}},
	}
	for _, tc := range cases {
		renameSubproject = tc.sub
		if err := renameCmd.RunE(renameCmd, tc.args); err == nil {
			t.Errorf("%s: expected error, got nil", tc.name)
		}
	}
}
