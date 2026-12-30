package utils

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/genesix/pkt/internal/db"
	"github.com/genesix/pkt/internal/lang"
)

func TestPktManifestRoundTripAndFallback(t *testing.T) {
	dir := t.TempDir()
	m := &PktManifest{
		Name: "my-shop",
		Subprojects: []Subproject{
			{Name: "backend", Path: "backend", Language: "go", PM: "go"},
			{Name: "frontend", Path: "./frontend/", Language: "javascript", PM: "pnpm"},
		},
	}
	if err := SavePktManifest(dir, m); err != nil {
		t.Fatalf("SavePktManifest() error = %v", err)
	}
	loaded, err := LoadPktManifest(dir)
	if err != nil {
		t.Fatalf("LoadPktManifest() error = %v", err)
	}
	if loaded.Name != "my-shop" || len(loaded.Subprojects) != 2 {
		t.Fatalf("unexpected manifest: %+v", loaded)
	}
	if loaded.Subprojects[1].Path != "frontend" {
		t.Errorf("expected normalized path 'frontend', got %q", loaded.Subprojects[1].Path)
	}

	// Legacy project without pkt.json synthesizes single root entry.
	legacy := &db.Project{Name: "legacy", Path: t.TempDir(), Language: "python", PackageManager: "uv"}
	subs := LoadOrBuildSubprojects(legacy)
	want := []Subproject{{Name: "legacy", Path: ".", Language: "python", PM: "uv"}}
	if !reflect.DeepEqual(subs, want) {
		t.Errorf("LoadOrBuildSubprojects(legacy) = %+v, want %+v", subs, want)
	}
}

func TestBuildPktManifestAndSummarize(t *testing.T) {
	// Duplicate basenames disambiguated by relative path
	m := BuildPktManifest("mono", "", "", []lang.DiscoveredSubproject{
		{Name: "api", RelPath: "apps/api", Language: "go", PackageManager: "go"},
		{Name: "api", RelPath: "services/api", Language: "javascript", PackageManager: "npm"},
	})
	if m.Subprojects[0].Name != "apps/api" || m.Subprojects[1].Name != "services/api" {
		t.Errorf("expected disambiguated names, got %+v", m.Subprojects)
	}
	l, pm := SummarizeProjectLanguagePM(m.Subprojects)
	if l != "multi" || pm != "multi" {
		t.Errorf("SummarizeProjectLanguagePM() = (%q, %q), want (multi, multi)", l, pm)
	}

	// Same language, different PMs
	sameLang := []Subproject{
		{Name: "web", Path: "web", Language: "javascript", PM: "pnpm"},
		{Name: "pay", Path: "pay", Language: "javascript", PM: "npm"},
	}
	l, pm = SummarizeProjectLanguagePM(sameLang)
	if l != "javascript" || pm != "multi" {
		t.Errorf("SummarizeProjectLanguagePM(sameLang) = (%q, %q), want (javascript, multi)", l, pm)
	}

	// Root manifest + child subproject
	withRoot := BuildPktManifest("shop", "javascript", "pnpm", []lang.DiscoveredSubproject{
		{Name: "backend", RelPath: "backend", Language: "go", PackageManager: "go"},
	})
	if withRoot.Subprojects[0].Name != "root" || withRoot.Subprojects[0].Path != "." {
		t.Errorf("expected root subproject entry, got %+v", withRoot.Subprojects[0])
	}
}

func TestMatchSubprojectAndResolveSubproject(t *testing.T) {
	setupResolverTestDB(t)
	root := t.TempDir()
	subs := []Subproject{
		{Name: "backend", Path: "backend", Language: "go", PM: "go"},
		{Name: "frontend", Path: "frontend", Language: "javascript", PM: "pnpm"},
	}
	if err := SavePktManifest(root, &PktManifest{Name: "my-shop", Subprojects: subs}); err != nil {
		t.Fatal(err)
	}
	proj, err := db.CreateProject("SHOP01", "my-shop", root, "multi", "multi")
	if err != nil {
		t.Fatal(err)
	}

	// Inside nested subdir matches backend
	sub, err := ResolveSubproject(proj, filepath.Join(root, "backend", "internal", "api"), "", false)
	if err != nil || sub.Name != "backend" {
		t.Fatalf("expected backend, got (%+v, %v)", sub, err)
	}
	// At root with no flag and allowPrompt=false errors cleanly
	if _, err := ResolveSubproject(proj, root, "", false); err == nil {
		t.Fatal("expected error at multi-subproject root without flag")
	}
	// Explicit flag selects frontend from root
	sub, err = ResolveSubproject(proj, root, "frontend", false)
	if err != nil || sub.Name != "frontend" {
		t.Fatalf("expected frontend, got (%+v, %v)", sub, err)
	}
	// Escape path rejected
	if _, err := SubprojectAbsPath(root, Subproject{Name: "bad", Path: "../escape"}); err == nil {
		t.Fatal("expected escape path error")
	}
	// HasLanguage checks subprojects
	if !HasLanguage(proj, "go") || !HasLanguage(proj, "javascript") || HasLanguage(proj, "rust") {
		t.Errorf("unexpected HasLanguage results for multi project")
	}
}

func TestSyncAllSubprojectDependenciesOverlappingNames(t *testing.T) {
	setupResolverTestDB(t)
	root := t.TempDir()
	feDir := filepath.Join(root, "frontend")
	payDir := filepath.Join(root, "payments")
	if err := os.MkdirAll(feDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(payDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(feDir, "package.json"), []byte(`{"dependencies":{"express":"^4.18.0"}}`), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(payDir, "package.json"), []byte(`{"dependencies":{"express":"^4.19.0"}}`), 0644); err != nil {
		t.Fatal(err)
	}
	subs := []Subproject{
		{Name: "frontend", Path: "frontend", Language: "javascript", PM: "pnpm"},
		{Name: "payments", Path: "payments", Language: "javascript", PM: "npm"},
	}
	proj, err := db.CreateProject("SHOP02", "shop", root, "javascript", "multi")
	if err != nil {
		t.Fatal(err)
	}

	count, warnings := SyncAllSubprojectDependencies(proj, subs)
	if len(warnings) > 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	if count != 2 {
		t.Fatalf("expected 2 synced dependencies across subprojects, got %d", count)
	}
	all, err := db.GetDependencies(proj.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 {
		t.Fatalf("expected 2 dependency rows in db, got %d: %+v", len(all), all)
	}
}

func TestLoadPktManifestNormalizesAndValidates(t *testing.T) {
	dir := t.TempDir()
	// Hand-edited short language code normalizes cleanly.
	raw := `{"name":"app","subprojects":[{"name":"web","path":"web","language":"js","pm":"pnpm"}]}`
	if err := os.WriteFile(filepath.Join(dir, PktManifestFile), []byte(raw), 0644); err != nil {
		t.Fatal(err)
	}
	m, err := LoadPktManifest(dir)
	if err != nil {
		t.Fatalf("LoadPktManifest() error = %v", err)
	}
	if m.Subprojects[0].Language != "javascript" {
		t.Errorf("expected normalized language 'javascript', got %q", m.Subprojects[0].Language)
	}

	// Duplicate path rejected.
	dup := `{"name":"app","subprojects":[{"name":"a","path":"web","language":"js","pm":"npm"},{"name":"b","path":"./web","language":"go","pm":"go"}]}`
	if err := os.WriteFile(filepath.Join(dir, PktManifestFile), []byte(dup), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadPktManifest(dir); err == nil {
		t.Error("expected error for duplicate subproject path, got nil")
	}

	// Escaping path rejected.
	esc := `{"name":"app","subprojects":[{"name":"bad","path":"../escape","language":"go","pm":"go"}]}`
	if err := os.WriteFile(filepath.Join(dir, PktManifestFile), []byte(esc), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadPktManifest(dir); err == nil {
		t.Error("expected error for escaping subproject path, got nil")
	}
}
