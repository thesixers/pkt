package cmd

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/genesix/pkt/internal/db"
)

func TestCompletePktPathCaseSensitive(t *testing.T) {
	setupCmdTestDB(t)
	projDir := t.TempDir()
	mustWrite(t, filepath.Join(projDir, "main.go"), "package main")

	if _, err := db.CreateProject("CASE01", "MyApp", projDir, "go", "go"); err != nil {
		t.Fatalf("create project: %v", err)
	}

	// Case 1: empty matches all, "My" matches MyApp, "my" does not.
	all, _ := completePktPath(nil, nil, "")
	if !slices.Contains(all, "@MyApp/") {
		t.Errorf("empty completion = %v, want @MyApp/", all)
	}
	upper, _ := completePktPath(nil, nil, "My")
	if !slices.Contains(upper, "@MyApp/") {
		t.Errorf("prefix 'My' = %v, want @MyApp/", upper)
	}
	lower, _ := completePktPath(nil, nil, "my")
	if slices.Contains(lower, "@MyApp/") {
		t.Errorf("prefix 'my' should not match MyApp, got %v", lower)
	}

	// Case 2: "@My" matches MyApp, "@my" does not.
	atUpper, _ := completePktPath(nil, nil, "@My")
	if !slices.Contains(atUpper, "@MyApp/") {
		t.Errorf("'@My' = %v, want @MyApp/", atUpper)
	}
	atLower, _ := completePktPath(nil, nil, "@my")
	if slices.Contains(atLower, "@MyApp/") {
		t.Errorf("'@my' should not match MyApp, got %v", atLower)
	}

	// Case 3: "@myapp/" must NOT expand MyApp's files; "@MyApp/" MUST.
	wrongCase, _ := completePktPath(nil, nil, "@myapp/")
	if len(wrongCase) != 0 {
		t.Errorf("'@myapp/' should not expand MyApp, got %v", wrongCase)
	}
	exactCase, _ := completePktPath(nil, nil, "@MyApp/")
	if !slices.Contains(exactCase, "@MyApp/main.go") {
		t.Errorf("'@MyApp/' = %v, want @MyApp/main.go", exactCase)
	}
}

func TestCompleteConfigKeys(t *testing.T) {
	t.Setenv("PKT_CONFIG_DIR", t.TempDir())

	keys, _ := completeConfigKeys(nil, nil, "")
	if !slices.Contains(keys, "ai") {
		t.Errorf("completeConfigKeys() = %v, want 'ai' included", keys)
	}

	filtered, _ := completeConfigKeys(nil, nil, "a")
	if !slices.Equal(filtered, []string{"ai"}) {
		t.Errorf("completeConfigKeys('a') = %v, want [ai]", filtered)
	}

	providers, _ := completeConfigKeys(nil, []string{"ai"}, "")
	if !slices.Contains(providers, "openai") || !slices.Contains(providers, "groq") {
		t.Errorf("completeConfigKeys([ai]) = %v, want known providers", providers)
	}
}
